.PHONY: check race bench docs fuzz

check:
	go vet ./...
	@set -eu; profile=$$(mktemp); trap 'rm -f "$$profile"' EXIT; \
	go test -count=1 -coverprofile="$$profile" .; \
	awk 'NR > 1 && $$3 == 0 {print; failed=1} END {exit (failed || NR < 2)}' "$$profile"
	go test -count=1 ./examples/...
	cd compatibility && go vet ./... && go test -count=1 ./...
	@set -eu; before=$$(mktemp); trap 'rm -f "$$before"' EXIT; \
	cp README.md "$$before"; sh scripts/readme.sh; cmp "$$before" README.md

race:
	go test -race -count=1 ./...
	cd compatibility && go test -race -count=1 ./...

bench:
	go test -run '^$$' -bench . -benchmem .
	cd compatibility && go test -run '^$$' -bench . -benchmem .

fuzz:
	go test -run '^$$' -fuzz '^FuzzParseTokens$$' -fuzztime 15s .

docs:
	sh scripts/readme.sh
