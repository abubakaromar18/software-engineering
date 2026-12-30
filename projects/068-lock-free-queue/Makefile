# Convenience targets. `make check` runs everything that gates a change.
LOOM_FLAGS := --cfg loom

.PHONY: build test loom lint bench stress check clean

build:
	cargo build --release

test:
	cargo test --release

# Exhaustively explores thread interleavings of the models in tests/loom.rs.
loom:
	RUSTFLAGS="$(LOOM_FLAGS)" LOOM_MAX_PREEMPTIONS=3 cargo test --release --test loom

lint:
	cargo fmt --check
	cargo clippy --all-targets -- -D warnings

bench:
	cargo bench --bench throughput

stress:
	cargo run --release --example stress -- --producers 4 --consumers 4 --items 250000

check: lint test loom

clean:
	cargo clean
