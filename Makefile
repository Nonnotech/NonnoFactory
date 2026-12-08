.PHONY: check fmt vet test build demo

check: fmt vet test

fmt:
	@out="$$(gofmt -l cmd internal)"; if [ -n "$$out" ]; then echo "gofmt needed on:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

test:
	go test ./...

build:
	go build -o bin/nonnofactory ./cmd/nonnofactory

demo:
	go run ./cmd/nonnofactory demo
