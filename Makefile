.PHONY: build install test docs-serve adr-index adr-check board-check openapi-check

build:
	mkdir -p bin
	go build -o bin/zero ./cmd/zero
	go build -o bin/zero-cp ./cmd/zero-cp

install: build
	sudo bin/zero install

test:
	@if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then m=$$(git grep -nE '^(<<<<<<< |>>>>>>> )' -- .); if [ -n "$$m" ]; then echo "leftover merge conflict markers:"; echo "$$m"; exit 1; fi; fi
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	go vet ./...
	go test -count=1 ./...

openapi-check:
	npx -y @redocly/cli@2.99.0 lint docs/api/openapi.yaml

adr-index:
	scripts/adr-index.sh

adr-check:
	scripts/adr-index.sh --check

board-check:
	scripts/board-check.sh

docs-serve:
	hugo server --source docs
