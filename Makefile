.PHONY: check fmt vet test build demo evidence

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

# Attest the last commit against its parent, using this repository's policy.
evidence:
	go run ./cmd/nonnofactory attest --base HEAD~1 --candidate HEAD
