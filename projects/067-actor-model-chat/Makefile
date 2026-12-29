.PHONY: test run fmt check
test:
	mix test
run:
	mix run --no-halt
fmt:
	mix format
check:
	mix format --check-formatted && mix compile --warnings-as-errors && mix test
