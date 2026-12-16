#!/usr/bin/env bash
# Installs the lint binaries `make lint` needs on a linux amd64 runner, at pinned versions
# checked against their sha256, into a directory it adds to GITHUB_PATH.
# The Node tools (prettier, eslint, cspell, markdownlint) are pinned in package.json instead,
# and Terraform comes from hashicorp/setup-terraform.
set -euo pipefail

BIN_DIR="${RUNNER_TEMP:-/tmp}/lint-bin"
WORK_DIR="$(mktemp -d)"
trap 'rm -rf "${WORK_DIR}"' EXIT
mkdir -p "${BIN_DIR}"

# fetch <url> <sha256> <file>: downloads url to WORK_DIR/file and checks its sha256.
fetch() {
  local url="$1" sum="$2" file="$3"
  curl -fsSL --retry 3 -o "${WORK_DIR}/${file}" "${url}"
  echo "${sum}  ${WORK_DIR}/${file}" | sha256sum -c -
}

SHFMT_VERSION="3.14.1"
fetch "https://github.com/mvdan/sh/releases/download/v${SHFMT_VERSION}/shfmt_v${SHFMT_VERSION}_linux_amd64" \
  "76e77641faa025814b77f153b29796b8e6fa2fca03e0c76a691608b86c7ea7bf" shfmt
install -m 0755 "${WORK_DIR}/shfmt" "${BIN_DIR}/shfmt"

ACTIONLINT_VERSION="1.7.12"
fetch "https://github.com/rhysd/actionlint/releases/download/v${ACTIONLINT_VERSION}/actionlint_${ACTIONLINT_VERSION}_linux_amd64.tar.gz" \
  "8aca8db96f1b94770f1b0d72b6dddcb1ebb8123cb3712530b08cc387b349a3d8" actionlint.tar.gz
tar -xzf "${WORK_DIR}/actionlint.tar.gz" -C "${WORK_DIR}" actionlint
install -m 0755 "${WORK_DIR}/actionlint" "${BIN_DIR}/actionlint"

GITLEAKS_VERSION="8.30.1"
fetch "https://github.com/gitleaks/gitleaks/releases/download/v${GITLEAKS_VERSION}/gitleaks_${GITLEAKS_VERSION}_linux_x64.tar.gz" \
  "551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb" gitleaks.tar.gz
tar -xzf "${WORK_DIR}/gitleaks.tar.gz" -C "${WORK_DIR}" gitleaks
install -m 0755 "${WORK_DIR}/gitleaks" "${BIN_DIR}/gitleaks"

SHELLCHECK_VERSION="0.11.0"
fetch "https://github.com/koalaman/shellcheck/releases/download/v${SHELLCHECK_VERSION}/shellcheck-v${SHELLCHECK_VERSION}.linux.x86_64.tar.xz" \
  "8c3be12b05d5c177a04c29e3c78ce89ac86f1595681cab149b65b97c4e227198" shellcheck.tar.xz
tar -xJf "${WORK_DIR}/shellcheck.tar.xz" -C "${WORK_DIR}"
install -m 0755 "${WORK_DIR}/shellcheck-v${SHELLCHECK_VERSION}/shellcheck" "${BIN_DIR}/shellcheck"

GOLANGCI_LINT_VERSION="2.15.0"
fetch "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/golangci-lint-${GOLANGCI_LINT_VERSION}-linux-amd64.tar.gz" \
  "9b7fe6a6bf6334b98decf8d86b11415ea7889afdabdd1959fdce23af2a9ebcea" golangci-lint.tar.gz
tar -xzf "${WORK_DIR}/golangci-lint.tar.gz" -C "${WORK_DIR}"
install -m 0755 "${WORK_DIR}/golangci-lint-${GOLANGCI_LINT_VERSION}-linux-amd64/golangci-lint" "${BIN_DIR}/golangci-lint"

if [[ -n "${GITHUB_PATH:-}" ]]; then
  echo "${BIN_DIR}" >>"${GITHUB_PATH}"
fi
echo "Installed shfmt, actionlint, gitleaks, shellcheck and golangci-lint into ${BIN_DIR}"
