# Repository settings

This Terraform configuration manages the GitHub settings of
[matttrach/terraform-provider-arch](https://github.com/matttrach/terraform-provider-arch). It is
the reference for those settings: change them here, not in the GitHub UI.

[modules/repository](modules/repository) holds the resources, and this directory holds the
values for this repository.

## What it manages

| Resource | Settings |
| --- | --- |
| Repository | Features (issues, projects, wiki and discussions off), squash merges only, auto-merge, branch updates, deleting merged branches, web commit sign-off, secret scanning with push protection. |
| Ruleset `protect-main` | On the default branch: no deletion or force push, linear history, signed commits, pull requests merged by squash. No approvals are required. |
| Actions permissions | All actions are allowed. The default `GITHUB_TOKEN` is read-only and can't approve pull requests. |
| Environment `e2e` | Manual and release e2e runs. Needs approval from `e2e_reviewers`, and only `main` and `v*` tags can deploy. Admins can't bypass it. |
| Environment `e2e-nightly` | The nightly e2e schedule. No reviewers, and only `main` can deploy. |
| Actions variables | The five variables the e2e workflow reads: `AWS_E2E_ROLE_ARN`, `AWS_E2E_REGION`, `AWS_E2E_PERMISSIONS_BOUNDARY_ARN`, `E2E_HOSTED_ZONE_NAME` and `E2E_DOMAIN`. |

The environments and variables replace the manual GitHub step of the e2e bootstrap guide
(`docs/e2e-bootstrap.md`). The AWS role trusts only these two environments, so their reviewers
and ref restrictions are what keep other branches and pull requests out of AWS.

The repository and the ruleset already existed, so [imports.tf](imports.tf) adopts them on the
first apply. The repository has `prevent_destroy`, and `archive_on_destroy` as a second guard:
this configuration never deletes it.

## Inputs

| Variable | Default | Meaning |
| --- | --- | --- |
| `owner` | `matttrach` | Owner of the repository. |
| `repository` | `terraform-provider-arch` | Name of the repository. |
| `bootstrap_output_path` | `../../bootstrap-output.json` | The `terraform output -json` of the AWS bootstrap. Its `github_variables` output becomes the Actions variables. |
| `e2e_reviewers` | `["matttrach"]` | Usernames that approve runs in the `e2e` environment. |

`bootstrap-output.json` is gitignored. It holds the account id, which doesn't need to be in a
public repository. After changing the AWS bootstrap, write the file again from the repository
root and apply:

```shell
terraform -chdir=<bootstrap directory> output -json > bootstrap-output.json
```

## Usage

You need Terraform 1.7 or later, and a token with admin access to the repository. The provider
uses `GITHUB_TOKEN`, or the GitHub CLI login when `GITHUB_TOKEN` is unset.

> [!WARNING]
> The provider gives `GITHUB_OWNER` from the environment precedence over the `owner` setting.
> If it is set to anything other than `matttrach`, the import fails with "Cannot import
> non-existent remote object". Unset it first.

Add a backend for the state, for example a `backend.tf` with an S3 backend, then:

```shell
cd infra/github
unset GITHUB_OWNER
terraform init
terraform plan
terraform apply
```

The first plan imports two resources, creates the environments, deployment policies, variables
and Actions permissions, and updates the repository in place. That update only records
`archive_on_destroy` in the state: the repository settings already match. Every plan after that
should be empty. A non-empty plan means someone changed a setting in the UI.

The lock file covers macOS and Linux on amd64 and arm64. After a provider upgrade, refresh it
with:

```shell
terraform providers lock -platform=darwin_arm64 -platform=darwin_amd64 \
  -platform=linux_amd64 -platform=linux_arm64
```
