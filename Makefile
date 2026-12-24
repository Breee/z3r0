.PHONY: build install test docs-serve

build:
	mkdir -p bin
	go build -o bin/zero ./cmd/zero
	go build -o bin/zero-cp ./cmd/zero-cp

install: build
	sudo bin/zero install

test:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	go vet ./...
	go test -count=1 ./...

docs-serve:
	hugo server --source docs
