#!/usr/bin/env bash
set -euo pipefail

run_compile_check() {
  echo "==> Running compile check on tests..."
  if [[ ! -d "test" ]]; then
    echo "No 'test' directory found, skipping compile check."
    return 0
  fi
  if [[ ! -f "test/go.mod" ]]; then
    echo "No go.mod found in 'test' directory, skipping compile check."
    return 0
  fi
  make compile
}

run_unit_tests() {
  echo "==> Running unit tests..."
  if [[ ! -f "GNUmakefile" ]]; then
    echo "No Makefile found."
    return 1
  fi
  if [[ ! -f "go.mod" ]]; then
    echo "No go.mod found in root directory, skipping unit tests."
    return 0
  fi
  ensure_gotestsum
  make test
}

run_acc_tests() {
  echo "==> Running acceptance tests..."
  if [[ ! -f "GNUmakefile" ]]; then
    echo "No Makefile found"
    return 1
  fi
  ensure_gotestsum
  make testacc
}

ensure_gotestsum() {
  if ! command -v gotestsum >/dev/null 2>&1; then
    # https://github.com/gotestyourself/gotestsum/releases
    go install gotest.tools/gotestsum@c4a0df2e75a225d979a444342dd3db752b53619f # v1.13.0
  fi
}

run_all_tests() {
  run_compile_check
  run_unit_tests
}

show_help() {
  cat <<EOF
Usage: test.sh [mode]

Options:
  -h, --help    Show this help message and exit.

Modes:
  compile           Build the provider and compile the acceptance tests
  unit              Run unit tests
  acc               Run acceptance tests
  all               Run compile and unit tests

Default mode is 'unit'.
EOF
}

main() {
  local mode="${1:-unit}"

  if [[ "${mode}" == "-h" || "${mode}" == "--help" ]]; then
    show_help
    exit 0
  fi

  # Defensive check: if Go files exist but no go.mod is present anywhere, fail early to prevent silent skipped tests
  # No `| head -n 1`: under pipefail, head closing the pipe early fails the producer with
  # SIGPIPE (exit 141) once its output outgrows one write, which git ls-files does here.
  local go_files
  go_files=$(git ls-files "*.go" 2>/dev/null || true)
  local go_mods
  go_mods=$(find . -name "go.mod" -not -path "*/.terraform/*" -print -quit)
  if [[ -n "${go_files}" && -z "${go_mods}" ]]; then
    echo "Error: Go source files were found, but no go.mod is present!" >&2
    exit 1
  fi

  case "${mode}" in
    compile)
      run_compile_check
      ;;
    unit)
      run_unit_tests
      ;;
    acc)
      run_acc_tests
      ;;
    all)
      run_all_tests
      ;;
    *)
      echo "Error: Unknown test mode: ${mode}" >&2
      show_help >&2
      exit 1
      ;;
  esac
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  main "${@}"
fi
