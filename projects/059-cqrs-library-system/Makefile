.PHONY: build test test-offline demo clean

build:
	dotnet build src/Library.Cli

test:
	./run-tests.sh

test-offline:
	./run-tests.sh --offline

demo:
	dotnet run --project src/Library.Cli

clean:
	dotnet clean CqrsLibrary.sln
