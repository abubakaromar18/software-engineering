.PHONY: build run test arch vet clean

build:
	go build -o bin/server ./cmd/server
	go build -o bin/archlint ./cmd/archlint

run:
	SEED=true go run ./cmd/server

test:
	go test -race ./...

# Prints the module dependency graph (Mermaid) and fails on boundary violations.
arch:
	go run ./cmd/archlint -mermaid

vet:
	go vet ./...
	test -z "$$(gofmt -l .)"

clean:
	rm -rf bin
