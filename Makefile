.PHONY: check coverage race bench docs fuzz

PROFILE ?= coverage.txt

coverage:
	go test -count=1 -coverprofile="$(PROFILE)" .
	@awk 'NR > 1 { total += $$2; if ($$3 > 0) covered += $$2; else print } END { print covered "/" total " statements covered"; exit !(total > 0 && total == covered) }' "$(PROFILE)"

check:
	go vet ./...
	@set -eu; profile=$$(mktemp); trap 'rm -f "$$profile"' EXIT; \
	$(MAKE) coverage PROFILE="$$profile"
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
	go test -run '^$$' -fuzz '^FuzzCompletionPrivacy$$' -fuzztime 15s .

docs:
	sh scripts/readme.sh
