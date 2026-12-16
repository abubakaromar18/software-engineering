.PHONY: build test race cover crash fuzz bench vet fmt clean

build:
	go build -o bin/lsmkv ./cmd/lsmkv

test:
	go test ./...

# The concurrency tests are most useful under the race detector.
race:
	go test -race -count=1 ./...

cover:
	go test -coverpkg=./... -coverprofile=cover.out .
	go tool cover -func=cover.out | tail -1

# Cut the power at every single file-system operation.
crash:
	go test -count=1 -v -run='Crash|WriteFailure|BitRot' .

fuzz:
	go test -run='^$$' -fuzz=FuzzReplay -fuzztime=30s ./internal/record
	go test -run='^$$' -fuzz=FuzzBlockIter -fuzztime=30s ./internal/sstable

bench:
	go test -run='^$$' -bench=. -benchmem .

vet:
	go vet ./...

fmt:
	gofmt -l -w .

clean:
	rm -rf bin cover.out
