.PHONY: build test race chaos demo vet fmt clean

build:
	go build -o bin/raftsim ./cmd/raftsim

test:
	go test ./...

race:
	go test -race -count=1 ./...

# Run the randomized fault-injection suite across many more seeds.
chaos:
	RAFT_CHAOS_SEEDS=200 go test -count=1 -run=Chaos -v ./sim

demo:
	go run ./cmd/raftsim -scenario=partition

vet:
	go vet ./...

fmt:
	gofmt -l -w .

clean:
	rm -rf bin
