//! `bpt`: a command-line front end for index files.

use std::io::{self, BufRead, BufWriter, Write};
use std::ops::Bound;
use std::path::Path;
use std::process::ExitCode;

use bptree::{BTree, Error, Options, Scan};

const USAGE: &str = "\
Usage: bpt <command> <index> [arguments]

Commands:
  create <index> [--page-size BYTES]   Create an empty index
  put    <index> <key> <value>         Insert or replace an entry
  get    <index> <key>                 Print a value; exit status 1 if absent
  del    <index> <key>                 Delete an entry; exit status 1 if absent
  load   <index> [--batch N]           Insert 'key<TAB>value' lines from stdin,
                                       committing every N lines (default 10000)
  scan   <index> [--from KEY] [--to KEY] [--prefix P] [--limit N] [--reverse]
                                       Print entries in order; --to is exclusive
  stats  <index>                       Verify the index and describe its shape

Keys and values are limited to about a quarter of a page in total.";

/// Why the program did not succeed.
enum Failure {
    /// The command line made no sense.
    Usage(String),
    /// The requested key does not exist.
    NotFound,
    /// The operation itself failed.
    Failed(String),
}

impl From<Error> for Failure {
    fn from(e: Error) -> Self {
        Failure::Failed(e.to_string())
    }
}

impl From<io::Error> for Failure {
    fn from(e: io::Error) -> Self {
        Error::from(e).into()
    }
}

type Outcome = Result<(), Failure>;

fn main() -> ExitCode {
    let args: Vec<String> = match std::env::args_os()
        .skip(1)
        .map(|arg| arg.into_string())
        .collect()
    {
        Ok(args) => args,
        Err(arg) => {
            eprintln!("bpt: argument is not valid UTF-8: {}", arg.display());
            return ExitCode::from(2);
        }
    };
    match run(&args) {
        Ok(()) => ExitCode::SUCCESS,
        Err(Failure::NotFound) => ExitCode::from(1),
        Err(Failure::Usage(message)) => {
            eprintln!("bpt: {message}\n\n{USAGE}");
            ExitCode::from(2)
        }
        Err(Failure::Failed(message)) => {
            eprintln!("bpt: {message}");
            ExitCode::from(3)
        }
    }
}

fn run(args: &[String]) -> Outcome {
    let args: Vec<&str> = args.iter().map(String::as_str).collect();
    match args.as_slice() {
        ["help" | "--help" | "-h"] => {
            println!("{USAGE}");
            Ok(())
        }
        ["create", index, flags @ ..] => create(index, flags),
        ["put", index, key, value] => {
            let mut tree = open_or_create(index)?;
            tree.insert(key.as_bytes(), value.as_bytes())?;
            Ok(tree.commit()?)
        }
        ["get", index, key] => {
            let value = open_existing(index)?
                .get(key.as_bytes())?
                .ok_or(Failure::NotFound)?;
            print_line(&[&value])
        }
        ["del", index, key] => {
            let mut tree = open_existing(index)?;
            tree.remove(key.as_bytes())?.ok_or(Failure::NotFound)?;
            Ok(tree.commit()?)
        }
        ["load", index, flags @ ..] => load(index, flags),
        ["scan", index, flags @ ..] => scan(index, flags),
        ["stats", index] => stats(index),
        [] => Err(Failure::Usage("missing command".into())),
        [command, ..] => Err(Failure::Usage(format!(
            "unknown command or wrong number of arguments: {command}"
        ))),
    }
}

// --- commands -------------------------------------------------------------

fn create(index: &str, flags: &[&str]) -> Outcome {
    let mut options = Options::default();
    let mut flags = Flags(flags.iter());
    while let Some(flag) = flags.next() {
        match flag {
            "--page-size" => options.page_size = flags.number(flag)?,
            _ => return Err(unknown_flag(flag)),
        }
    }
    if Path::new(index).exists() {
        return Err(Failure::Failed(format!("{index} already exists")));
    }
    BTree::open(index, options)?;
    Ok(())
}

fn load(index: &str, flags: &[&str]) -> Outcome {
    let mut batch = 10_000;
    let mut flags = Flags(flags.iter());
    while let Some(flag) = flags.next() {
        match flag {
            "--batch" => batch = flags.number(flag)?.max(1),
            _ => return Err(unknown_flag(flag)),
        }
    }

    let mut tree = open_or_create(index)?;
    let mut loaded = 0;
    for line in io::stdin().lock().split(b'\n') {
        let line = line?;
        let Some(tab) = line.iter().position(|byte| *byte == b'\t') else {
            return Err(Failure::Failed(format!(
                "line {} has no tab; {} earlier lines are committed",
                loaded + 1,
                loaded - loaded % batch
            )));
        };
        tree.insert(&line[..tab], &line[tab + 1..])?;
        loaded += 1;
        if loaded % batch == 0 {
            tree.commit()?;
        }
    }
    tree.commit()?;
    eprintln!("loaded {loaded} lines, {} entries in total", tree.len());
    Ok(())
}

fn scan(index: &str, flags: &[&str]) -> Outcome {
    let (mut from, mut to, mut prefix) = (None, None, None);
    let mut limit = usize::MAX;
    let mut reverse = false;
    let mut flags = Flags(flags.iter());
    while let Some(flag) = flags.next() {
        match flag {
            "--from" => from = Some(flags.value(flag)?),
            "--to" => to = Some(flags.value(flag)?),
            "--prefix" => prefix = Some(flags.value(flag)?),
            "--limit" => limit = flags.number(flag)?,
            "--reverse" => reverse = true,
            _ => return Err(unknown_flag(flag)),
        }
    }

    let tree = open_existing(index)?;
    let entries: Scan<'_> = match prefix {
        Some(_) if from.is_some() || to.is_some() => {
            return Err(Failure::Usage(
                "--prefix cannot be combined with --from or --to".into(),
            ));
        }
        Some(prefix) => tree.scan_prefix(prefix.as_bytes())?,
        None => tree.range::<str, _>((
            from.map_or(Bound::Unbounded, Bound::Included),
            to.map_or(Bound::Unbounded, Bound::Excluded),
        ))?,
    };
    if reverse {
        print_entries(entries.rev().take(limit))
    } else {
        print_entries(entries.take(limit))
    }
}

fn stats(index: &str) -> Outcome {
    let stats = open_existing(index)?.verify()?;
    let pages = 1 + stats.leaf_pages + stats.internal_pages + stats.free_pages;
    let text = format!(
        "structure       ok\n\
         entries         {}\n\
         height          {}\n\
         page size       {}\n\
         pages           {pages} ({} leaf, {} internal, {} free, 1 meta)\n\
         leaf fill       {:.1}%",
        stats.entries,
        stats.height,
        stats.page_size,
        stats.leaf_pages,
        stats.internal_pages,
        stats.free_pages,
        stats.leaf_fill * 100.0,
    );
    print_line(&[text.as_bytes()])
}

// --- helpers --------------------------------------------------------------

/// Cursor over the arguments that follow the index name.
struct Flags<'a>(std::slice::Iter<'a, &'a str>);

impl<'a> Flags<'a> {
    fn next(&mut self) -> Option<&'a str> {
        self.0.next().copied()
    }

    fn value(&mut self, flag: &str) -> Result<&'a str, Failure> {
        self.next()
            .ok_or_else(|| Failure::Usage(format!("{flag} needs a value")))
    }

    fn number(&mut self, flag: &str) -> Result<usize, Failure> {
        let text = self.value(flag)?;
        text.parse()
            .map_err(|_| Failure::Usage(format!("{flag} needs a number, not '{text}'")))
    }
}

fn unknown_flag(flag: &str) -> Failure {
    Failure::Usage(format!("unknown option {flag}"))
}

fn open_or_create(index: &str) -> Result<BTree, Failure> {
    Ok(BTree::open(index, Options::default())?)
}

/// Reading commands must not leave an empty index behind after a typo.
fn open_existing(index: &str) -> Result<BTree, Failure> {
    if Path::new(index).exists() {
        open_or_create(index)
    } else {
        Err(Failure::Failed(format!("{index} does not exist")))
    }
}

fn print_entries(entries: impl Iterator<Item = bptree::Result<bptree::Entry>>) -> Outcome {
    let mut out = BufWriter::new(io::stdout().lock());
    for entry in entries {
        let (key, value) = entry?;
        if !still_open(write_fields(&mut out, &[&key, &value]))? {
            return Ok(());
        }
    }
    still_open(out.flush())?;
    Ok(())
}

fn print_line(fields: &[&[u8]]) -> Outcome {
    still_open(write_fields(&mut io::stdout().lock(), fields))?;
    Ok(())
}

/// Keys and values are arbitrary bytes, so they bypass string formatting.
fn write_fields(out: &mut impl Write, fields: &[&[u8]]) -> io::Result<()> {
    out.write_all(&fields.join(&b'\t'))?;
    out.write_all(b"\n")
}

/// A reader that went away, as in `bpt scan … | head`, is not an error.
fn still_open(result: io::Result<()>) -> io::Result<bool> {
    match result {
        Ok(()) => Ok(true),
        Err(e) if e.kind() == io::ErrorKind::BrokenPipe => Ok(false),
        Err(e) => Err(e),
    }
}
