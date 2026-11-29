.PHONY: build test fuzz bench vet clean

build:
	go build -o bin/mdiff ./cmd/mdiff

test:
	go test ./...

vet:
	go vet ./...
	test -z "$$(gofmt -l .)"

fuzz:
	go test -run '^$$' -fuzz FuzzDiff -fuzztime 30s ./internal/myers

bench:
	go test -run '^$$' -bench . -benchmem ./internal/myers

clean:
	rm -rf bin
