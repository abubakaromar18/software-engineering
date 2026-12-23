PYTHON ?= python3

.PHONY: install test typecheck lint check demo

install:
	$(PYTHON) -m pip install -e '.[dev]'

test:
	$(PYTHON) -m pytest

typecheck:
	$(PYTHON) -m mypy

lint:
	$(PYTHON) -m ruff check src tests

check: lint typecheck test

demo:
	PYTHONPATH=src $(PYTHON) -m ddd_contexts
