#!/usr/bin/env bash
# Destroys what an e2e run of examples/use-cases/bird_photography left behind.
#
# The e2e test destroys what it created when it ends, and keeps its state under
# test/data/<run id> when the destroy fails. This retries the destroy for each such directory,
# e.g. after the test timed out. The E2E workflow runs it through nix-run.sh, in the e2e shell of
# .github/workflows/flake.nix, from the repository root.
#
# Requires terraform, the provider built into bin/ (make build) and the AWS credentials of the run.
# Exits 1 if any destroy fails, after trying every directory.

set -euo pipefail
shopt -s nullglob

root="${GITHUB_WORKSPACE:-${PWD}}"
export TF_IN_AUTOMATION=1
# test/.terraformrc points at ../../../bin, relative to the example directory.
export TF_CLI_CONFIG_FILE="${root}/test/.terraformrc"
cd "${root}/examples/use-cases/bird_photography"

rc=0
for d in "${root}"/test/data/*/; do
  d="${d%/}"
  [[ -f "${d}/tfstate" && -f "${d}/terraform.tfvars.json" ]] || continue
  echo "==> Destroying ${d}"
  export TF_DATA_DIR="${d}"
  terraform init -input=false -no-color -backend-config="path=${d}/tfstate" || {
    rc=1
    continue
  }
  terraform destroy -auto-approve -input=false -no-color -var-file="${d}/terraform.tfvars.json" || rc=1
done
exit "${rc}"
