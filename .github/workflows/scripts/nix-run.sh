#!/usr/bin/env bash
#
# Helper: nix-run.sh
# Description: Executes a command inside the Nix development environment safely with a clean git tree and retry mechanisms.
# Conforms to shell-scripts.instructions.md guidelines.

set -euo pipefail

# Global variable for temporary script tracking to ensure safe cleanup on EXIT.
# Keeps the variable permanently in scope for the global EXIT trap under 'set -u'.
SCRIPT_FILE=""

show_help() {
  cat <<EOF
Usage: nix-run.sh [command] [args...]

Executes a command inside the Nix development environment safely with a clean git tree and retry mechanisms.

Environment:
  NIX_FLAKE_DIR  The flake directory, relative to the repository root (default: .dev),
                 for example .github/workflows for the CI job shells.
  NIX_DEV_SHELL  The flake's dev shell to use (default: ci), for example lint.
EOF
}

setup_ssl() {
  if [[ -z "${NIX_SSL_CERT_FILE:-}" ]]; then
    for cert in /etc/ssl/certs/ca-certificates.crt \
      /etc/ssl/certs/ca-bundle.crt \
      /etc/pki/tls/certs/ca-bundle.crt \
      /etc/ssl/ca-bundle.pem \
      /var/lib/ca-certificates/ca-bundle.pem; do
      if [[ -f "${cert}" ]]; then
        export NIX_SSL_CERT_FILE="${cert}"
        break
      fi
    done
  fi

  export SSL_CERT_FILE="${NIX_SSL_CERT_FILE:-}"
  export CURL_CA_BUNDLE="${NIX_SSL_CERT_FILE:-}"
}

main() {
  if [[ $# -eq 0 || "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
    show_help
    exit 0
  fi

  setup_ssl

  # Anti-nested Nix shell optimization
  if [[ -n "${IN_NIX_SHELL:-}" ]]; then
    echo "Already in a Nix shell environment (IN_NIX_SHELL=${IN_NIX_SHELL}). Executing command directly..." >&2
    exec "$@"
  fi

  # Securely create an atomic, non-guessable temp file path using mktemp
  # to completely eliminate symlink races and stale collisions.
  SCRIPT_FILE=$(mktemp /tmp/nix-script.XXXXXX.sh)

  trap 'if [[ -n "${SCRIPT_FILE:-}" ]]; then rm -f "${SCRIPT_FILE}"; SCRIPT_FILE=""; fi' EXIT

  # Securely write static command execution shell logic with absolute "$@"-aware argument quoting.
  # This completely eliminates shell parsing and command injection vulnerabilities.
  cat <<'EOF' >"${SCRIPT_FILE}"
#!/usr/bin/env bash
set -euo pipefail
git config --global --add safe.directory "$1"
shift
exec "$@"
EOF

  # Keep permissions restricted and strictly chown to suse to prevent world-readable leaks.
  chown suse:suse "${SCRIPT_FILE}" 2>/dev/null || true
  chmod 700 "${SCRIPT_FILE}" 2>/dev/null || true

  # Ensure the suse user can read/write the current directory
  chown -R suse:suse . || true

  # Ensure parent directories are traversable by the suse user
  local p="$PWD"
  while [[ "${p}" != "/" && -n "${p}" ]]; do
    chmod a+rx "${p}" 2>/dev/null || true
    p="$(dirname "${p}")"
  done

  # NIX_FLAKE_DIR picks the flake (default: .dev, the dev shells) and NIX_DEV_SHELL picks its
  # shell (default: ci). The CI jobs use .github/workflows, whose shells (lint, test, acc-tf-*)
  # have only what each job needs.
  local flake_dir="${NIX_FLAKE_DIR:-.dev}"
  if [[ ! "${flake_dir}" =~ ^[A-Za-z0-9_.][A-Za-z0-9_./-]*$ || "${flake_dir}" =~ (^|/)\.\.(/|$) ]]; then
    echo "Error: NIX_FLAKE_DIR must be a directory inside the repository, got '${flake_dir}'." >&2
    exit 1
  fi
  if [[ -n "${NIX_FLAKE_DIR:-}" && ! -f "${PWD}/${flake_dir}/flake.nix" ]]; then
    echo "Error: NIX_FLAKE_DIR has no flake.nix: '${flake_dir}'." >&2
    exit 1
  fi

  local dev_shell="${NIX_DEV_SHELL:-ci}"
  if [[ ! "${dev_shell}" =~ ^[A-Za-z0-9_-]+$ ]]; then
    echo "Error: NIX_DEV_SHELL must be a flake shell name, got '${dev_shell}'." >&2
    exit 1
  fi

  local flake_target="."
  if [[ -f "${PWD}/${flake_dir}/flake.nix" ]]; then
    flake_target="${PWD}/${flake_dir}#${dev_shell}"
  fi

  local nix_develop=(
    sudo -E -u suse /home/suse/.nix-profile/bin/nix develop "${flake_target}"
    --extra-experimental-features nix-command
    --extra-experimental-features flakes
  )

  # This intentionally differs from rancher/terraform-provider-file's copy, which retries the
  # whole command: there a real lint or test failure runs five times before the job fails.
  # Here only the environment step retries, with an automated retry loop (up to 5 attempts) and
  # geometric backoff (starting at 5s, doubling on each attempt) to smoothly handle any upstream
  # Nix network glitches or 503 outages. Then the command runs once, and its exit code is ours.
  local max_attempts=5
  local attempt=1
  local success=false

  while [[ ${attempt} -le ${max_attempts} ]]; do
    echo "Preparing the Nix shell ${flake_target} (Attempt ${attempt}/${max_attempts})..." >&2
    if "${nix_develop[@]}" --command true; then
      success=true
      break
    else
      echo "Warning: nix develop failed to prepare the shell (Attempt ${attempt}/${max_attempts})." >&2
      if [[ ${attempt} -lt ${max_attempts} ]]; then
        # Geometric backoff delay (5s, 10s, 20s, 40s)
        local delay
        delay=$((5 * (2 ** (attempt - 1))))
        echo "Retrying in ${delay} seconds..." >&2
        sleep "${delay}"
      fi
      attempt=$((attempt + 1))
    fi
  done

  if [[ "${success}" == "false" ]]; then
    echo "Error: nix develop failed after ${max_attempts} attempts." >&2
    exit 1
  fi

  # Not exec: the EXIT trap still has to remove SCRIPT_FILE.
  local rc=0
  "${nix_develop[@]}" --command bash -e "${SCRIPT_FILE}" "$PWD" "$@" || rc=$?
  exit "${rc}"
}

main "$@"
