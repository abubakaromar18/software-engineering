.PHONY: build test lint bench clean

build:
	cargo build --release

test:
	cargo test

lint:
	cargo fmt --check
	cargo clippy --all-targets -- -D warnings

bench:
	cargo run --release --example bench

clean:
	cargo clean
