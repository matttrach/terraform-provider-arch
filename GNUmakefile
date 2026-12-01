default: fmt lint install generate

build:
	go build -v ./...

compile: build

install: build
	go install -v ./...

lint:
	golangci-lint run

generate:
	cd tools; go generate ./...

fmt:
	gofmt -s -w -e .

test:
	go test -v -cover -timeout=120s -parallel=10 ./...

unit: test

testacc:
	TF_ACC=1 go test -v -cover -timeout 120m ./...

acc: testacc

testaccrelay: testacc

test-all: test testacc

.PHONY: fmt lint test unit testacc acc testaccrelay test-all build compile install generate
