# Requires: Go 1.22+. `make generate` also needs protoc plus the two Go plugins
# (installed by `make tools`). Generated code is committed, so build and test
# work without protoc.

PROTO_SRC := proto/inventory/v1/inventory.proto
GOBIN     ?= $(shell go env GOPATH)/bin

.PHONY: all tools generate build test race run-server lint clean

all: build test

tools:
	go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.34.2
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1

generate:
	PATH="$(GOBIN):$$PATH" protoc -I proto \
		--go_out=gen --go_opt=paths=source_relative \
		--go-grpc_out=gen --go-grpc_opt=paths=source_relative \
		$(PROTO_SRC)

build:
	go build -o bin/server ./cmd/server
	go build -o bin/client ./cmd/client

test:
	go test ./...

race:
	go test -race -count=1 ./...

run-server: build
	INVENTORY_TOKENS=dev-token ./bin/server

lint:
	gofmt -l . | (! grep .)
	go vet ./...

clean:
	rm -rf bin
