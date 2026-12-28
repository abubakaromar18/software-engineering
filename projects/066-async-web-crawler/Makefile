PYTHON ?= python3
PORT ?= 8000

.PHONY: install test typecheck lint check demo serve

install:
	$(PYTHON) -m pip install -e '.[dev]'

test:
	$(PYTHON) -m pytest

typecheck:
	$(PYTHON) -m mypy

lint:
	$(PYTHON) -m ruff check src tests

check: lint typecheck test

# Start the bundled demo site and crawl it (exits 1: the site has a deliberate broken link).
demo:
	PYTHONPATH=src $(PYTHON) -m crawler demo || true

# Serve the demo site; crawl it from another terminal with
#   PYTHONPATH=src python3 -m crawler crawl http://127.0.0.1:$(PORT)/
serve:
	PYTHONPATH=src $(PYTHON) -m crawler serve --port $(PORT)
