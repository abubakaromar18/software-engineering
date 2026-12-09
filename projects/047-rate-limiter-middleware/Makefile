# Requires: Go 1.22+. No third-party dependencies.

.PHONY: all build test race bench run lint clean

all: lint build test

build:
	go build -o bin/ratelimitd ./cmd/ratelimitd

test:
	go test ./...

race:
	go test -race -count=1 ./...

bench:
	go test -run '^$$' -bench . -benchmem ./limiter

run: build
	./bin/ratelimitd -limit 1 -period 2s -burst 3

lint:
	gofmt -l . | (! grep .)
	go vet ./...

clean:
	rm -rf bin
