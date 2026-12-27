.PHONY: all build test race bench demo vet fmt

all: vet test build

build:
	go build -o bin/logpipe ./cmd/logpipe

test:
	go test ./...

race:
	go test -race -count=1 ./...

bench:
	go test -run=^$$ -bench=. -benchtime=20x ./pipeline

vet:
	go vet ./...
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)

demo: build
	./bin/logpipe -lines 5000 -workers 1 -parse-delay 1ms
	./bin/logpipe -lines 5000 -workers 8 -parse-delay 1ms
