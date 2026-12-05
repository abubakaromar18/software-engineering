PYTHON ?= python3

.PHONY: install test run run-demo

install:
	$(PYTHON) -m pip install -e ".[test]"

test:
	$(PYTHON) -m pytest

run:
	PYTHONPATH=src $(PYTHON) -m bookshelf.app

run-demo:
	BOOKSHELF_SEED_DEMO_DATA=true PYTHONPATH=src $(PYTHON) -m bookshelf.app
