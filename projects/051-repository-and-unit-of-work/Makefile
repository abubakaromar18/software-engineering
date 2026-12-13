.PHONY: build test test-offline demo clean

build:
	dotnet build RepositoryUnitOfWork.sln

test:
	./run-tests.sh

test-offline:
	./run-tests.sh --offline

demo:
	dotnet run --project src/Shop.Cli

clean:
	dotnet clean RepositoryUnitOfWork.sln
	rm -f shop.db src/Shop.Cli/shop.db
