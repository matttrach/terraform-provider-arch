SHELL := /bin/bash

SIDECAR_DIR := internal/ast/ts_ast/sidecar

default: fmt lint build generate test

fmt:
	gofmt -s -w -e .

lint:
	golangci-lint run

generate:
	cd tools; go generate ./...

# The TypeScript sidecar bundle is go:embed'ed by internal/ast/ts_ast,
# so it must exist before anything in the root module compiles.
sidecar:
	cd $(SIDECAR_DIR) && { [ -d node_modules ] || npm ci; } && npx esbuild index.ts --bundle --platform=node --outfile=dist/bundle.js

# The dev overrides in .dev/terraformrc and test/.terraformrc load the provider from ./bin.
build: sidecar
	go build -o ./bin/ -v ./...

buildrace: sidecar
	go build -race -o ./bin/ -v ./...

install: build
	go install -v ./...

testcompile:
	@if [ -d "./test" ] && [ -f "./test/go.mod" ]; then \
		(cd ./test && go test -tags e2e -run=^$$ ./...); \
	fi

compile: build testcompile

dt: sidecar # run specific unit test
	gotestsum --format standard-verbose -- $(t)

# Unit tests: root module only, test/ is its own module.
test: sidecar
	gotestsum --format standard-verbose --jsonfile report.json --post-run-command "./test/summarize.sh" -- ./... -v -p=10 -timeout=300s -cover

# Acceptance tests: real terraform applying examples/use-cases/* against ./bin.
testacc: build
	export REPO_ROOT="../../../."; \
	pushd ./test; \
	gotestsum --format standard-verbose --jsonfile report.json --post-run-command "./summarize.sh" -- ./... -v -p=1 -timeout=900s; \
	rc=$$?; popd; exit $$rc

# Reserved for the AWS relay tier (//go:build relay), which arrives with the pipeline_aws use-case.
testaccrelay: build
	@echo "No relay tests yet: the relay tier arrives with the pipeline_aws use-case."

# End-to-end tests (//go:build e2e): deploy examples/use-cases/bird_photography to the AWS test
# account and destroy it. Needs AWS credentials and the E2E_* variables (docs/e2e-bootstrap.md).
teste2e: build
	export REPO_ROOT="$(CURDIR)"; \
	pushd ./test; \
	go test -tags e2e ./e2e/... -v -count=1 -p=1 -timeout=70m; \
	rc=$$?; popd; exit $$rc

testracc: buildrace
	export REPO_ROOT="../../../."; \
	pushd ./test; \
	gotestsum --format standard-verbose --jsonfile report.json --post-run-command "./summarize.sh" -- ./... -v -p=100 -timeout=3000s; \
	rc=$$?; popd; exit $$rc

et: build # run specific acceptance test
	export REPO_ROOT="../../../."; \
	pushd ./test; \
	gotestsum --format standard-verbose --jsonfile report.json --post-run-command "./summarize.sh" -- ./... -v -p=1 -timeout=300s -run=$(t); \
	rc=$$?; popd; exit $$rc

rt: buildrace # run specific acceptance test with the race detector
	export REPO_ROOT="../../../."; \
	pushd ./test; \
	gotestsum --format standard-verbose --jsonfile report.json --post-run-command "./summarize.sh" -- ./... -v -p=100 -timeout=3000s -run=$(t); \
	rc=$$?; popd; exit $$rc

unit: test

acc: testacc

test-all: test testacc

.PHONY: default fmt lint generate sidecar build buildrace install testcompile compile dt test testacc testaccrelay teste2e testracc et rt unit acc test-all
