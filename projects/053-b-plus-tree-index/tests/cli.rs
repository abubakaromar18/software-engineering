//! Runs the `bpt` binary the way a shell would.

#![allow(clippy::unwrap_used)]

use std::io::Write;
use std::path::PathBuf;
use std::process::{Command, Output, Stdio};

struct Cli {
    dir: PathBuf,
}

impl Cli {
    fn new(name: &str) -> Self {
        let dir = std::env::temp_dir().join(format!("bpt-cli-{}-{name}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        Cli { dir }
    }

    fn run_with_input(&self, args: &[&str], input: &str) -> Output {
        let mut child = Command::new(env!("CARGO_BIN_EXE_bpt"))
            .args(args)
            .current_dir(&self.dir)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .unwrap();
        // Dropping the handle closes the pipe, which ends the input.
        child
            .stdin
            .take()
            .unwrap()
            .write_all(input.as_bytes())
            .unwrap();
        child.wait_with_output().unwrap()
    }

    fn run(&self, args: &[&str]) -> (i32, String) {
        let output = self.run_with_input(args, "");
        (
            output.status.code().unwrap(),
            String::from_utf8(output.stdout).unwrap(),
        )
    }
}

impl Drop for Cli {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.dir);
    }
}

#[test]
fn put_get_delete() {
    let cli = Cli::new("basic");
    assert_eq!(cli.run(&["put", "i.db", "k", "v"]), (0, String::new()));
    assert_eq!(cli.run(&["get", "i.db", "k"]), (0, "v\n".into()));
    assert_eq!(cli.run(&["del", "i.db", "k"]), (0, String::new()));
    assert_eq!(cli.run(&["del", "i.db", "k"]).0, 1);
    assert_eq!(cli.run(&["get", "i.db", "k"]).0, 1);
}

#[test]
fn load_scan_and_stats() {
    let cli = Cli::new("load");
    let input: String = (0..1000).map(|i| format!("{i:04}\tv{i}\n")).collect();
    assert_eq!(cli.run(&["create", "i.db", "--page-size", "512"]).0, 0);
    let loaded = cli.run_with_input(&["load", "i.db", "--batch", "300"], &input);
    assert!(loaded.status.success());

    let scan = |args: &[&str]| cli.run(&[&["scan", "i.db"], args].concat()).1;
    assert_eq!(scan(&[]), input);
    assert_eq!(
        scan(&["--from", "0010", "--to", "0012"]),
        "0010\tv10\n0011\tv11\n"
    );
    assert_eq!(
        scan(&["--prefix", "05", "--reverse", "--limit", "2"]),
        "0599\tv599\n0598\tv598\n"
    );

    let (status, stats) = cli.run(&["stats", "i.db"]);
    assert_eq!(status, 0);
    assert!(stats.contains("entries         1000"), "{stats}");
    assert!(stats.contains("page size       512"), "{stats}");
}

#[test]
fn mistakes_have_distinct_exit_codes_and_no_side_effects() {
    let cli = Cli::new("errors");
    assert_eq!(cli.run(&[]).0, 2);
    assert_eq!(cli.run(&["scan", "i.db", "--limit", "many"]).0, 2);
    assert_eq!(cli.run(&["get", "typo.db", "k"]).0, 3);
    assert!(!cli.dir.join("typo.db").exists());

    let output = cli.run_with_input(&["load", "i.db", "--batch", "1"], "a\t1\nbroken\n");
    assert_eq!(output.status.code(), Some(3));
    assert!(String::from_utf8_lossy(&output.stderr).contains("line 2"));
    assert_eq!(cli.run(&["get", "i.db", "a"]).1, "1\n");
}
