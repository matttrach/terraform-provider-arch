SHELL := /bin/bash

SIDECAR_DIR := internal/ast/ts_ast/sidecar

# The lint and format tools come from the Nix dev shell (.dev), or nix develop ./.github/workflows#lint
# for just the lint tools, which is what CI uses.

# The lint and format targets check the files git would commit: tracked or new, but not
# gitignored (like node_modules, plans/current.md or infra/github's release app tfvars). That
# is what CI's checkout has, so local runs report what CI reports. $(wildcard) drops tracked
# files deleted in the working tree. Prettier and cspell read .gitignore themselves.
GIT_LS_FILES = git ls-files --cached --others --exclude-standard
GIT_FILES = $(wildcard $(shell $(GIT_LS_FILES)))
SH_FILES = $(wildcard $(shell $(GIT_LS_FILES) '*.sh'))
MD_FILES = $(wildcard $(shell $(GIT_LS_FILES) '*.md'))
TF_FILES = $(wildcard $(shell $(GIT_LS_FILES) '*.tf' '*.tfvars' '*.tftest.hcl'))

default: fmt lint build generate test

# Formats everything the lint targets check, so `make fmt` fixes what `make lint` reports.
fmt: fmt-go fmt-shfmt fmt-terraform fmt-markdownlint fmt-prettier

fmt-go:
	gofmt -s -w -e .

fmt-shfmt:
	shfmt -w $(SH_FILES)

fmt-terraform:
	terraform fmt $(TF_FILES)

fmt-markdownlint:
	markdownlint --fix $(MD_FILES)

fmt-prettier:
	prettier --write --log-level warn .

# Every lint suite; CI runs `make -k lint`. node .gemini/skills/code-validation/scripts/lint.js <mode>
# runs one of them through the matching lint-<mode> target.
lint: lint-golangci-lint lint-tests lint-scripts lint-shellcheck lint-shfmt lint-prettier lint-markdownlint lint-terraform lint-actionlint lint-gitleaks lint-cspell lint-flake-lock

# golangci-lint type-checks the root module, which go:embeds the sidecar bundle.
lint-golangci-lint: sidecar
	golangci-lint run

# The acceptance and e2e tests are their own module.
lint-tests:
	cd test && golangci-lint run --build-tags e2e ./...

lint-scripts:
	eslint --max-warnings 0 .

lint-shellcheck:
	shellcheck $(SH_FILES) .envrc

# shfmt reads its options from .editorconfig.
lint-shfmt:
	shfmt -d $(SH_FILES)

lint-prettier:
	prettier --check --log-level warn .

lint-markdownlint:
	markdownlint $(MD_FILES)

lint-terraform:
	terraform fmt -check -diff $(TF_FILES)

lint-actionlint:
	actionlint

# gitleaks can't read .gitignore, so it scans a copy of GIT_FILES, the files CI's checkout has.
# It runs in the copy, so the paths and fingerprints it reports are the repository's.
lint-gitleaks:
	@set -eo pipefail; copy=$$(mktemp -d); trap 'rm -rf "$$copy"' EXIT; \
	printf '%s\n' $(GIT_FILES) | tar -cf - -T - | tar -xf - -C "$$copy"; \
	cd "$$copy"; gitleaks dir --no-banner --redact --verbose \
		--config "$(CURDIR)/.gitleaks.toml" --gitleaks-ignore-path "$(CURDIR)" .

lint-cspell:
	cspell lint --no-progress --dot '**'

# .dev/flake.lock (local dev shells) and .github/workflows/flake.lock (CI shells) must pin the
# same nixpkgs, so local runs and CI use the same tool versions. Update both together.
lint-flake-lock:
	@dev=$$(jq -c .nodes.nixpkgs.locked .dev/flake.lock); \
	ci=$$(jq -c .nodes.nixpkgs.locked .github/workflows/flake.lock); \
	if [ "$$dev" != "$$ci" ]; then \
		echo "nixpkgs differs between .dev/flake.lock and .github/workflows/flake.lock:" >&2; \
		echo "  .dev:              $$dev" >&2; \
		echo "  .github/workflows: $$ci" >&2; \
		exit 1; \
	fi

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

.PHONY: default fmt fmt-go fmt-shfmt fmt-terraform fmt-markdownlint fmt-prettier lint lint-golangci-lint lint-tests lint-scripts lint-shellcheck lint-shfmt lint-prettier lint-markdownlint lint-terraform lint-actionlint lint-gitleaks lint-cspell lint-flake-lock generate sidecar build buildrace install testcompile compile dt test testacc testaccrelay teste2e testracc et rt unit acc test-all
