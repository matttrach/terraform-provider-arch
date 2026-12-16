# Repository settings

This Terraform configuration manages the GitHub settings of
[matttrach/terraform-provider-arch](https://github.com/matttrach/terraform-provider-arch). It is
the reference for those settings: change them here, not in the GitHub UI.

[modules/repository](modules/repository) holds the resources, and this directory holds the
values for this repository.

## What it manages

| Resource                                              | Settings                                                                                                                                                                                                                                                                                                                                                      |
| ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Repository                                            | Features (issues, projects, wiki and discussions off), squash merges only, auto-merge, branch updates, deleting merged branches, web commit sign-off, secret scanning with push protection.                                                                                                                                                                   |
| Ruleset `protect-main`                                | On the default branch: no deletion or force push, linear history, signed commits, pull requests merged by squash, and the Tests workflow's `CI` check must pass (from GitHub Actions; the branch needn't be up to date). No approvals are required, so with the auto-merge workflow (`.github/workflows/auto-merge.yml`), pull requests merge when CI passes. |
| Actions permissions                                   | All actions are allowed. The default `GITHUB_TOKEN` is read-only. It can create and approve pull requests, so release-please can open its release pull request (the release workflow grants the write permissions it needs).                                                                                                                                  |
| Environment `e2e`                                     | Manual e2e runs. Needs approval from `e2e_reviewers`, and only `main` and `v*` tags can deploy. Admins can't bypass it.                                                                                                                                                                                                                                       |
| Environment `e2e-nightly`                             | Unattended e2e runs: the nightly schedule and the release workflow's run of each release pull request update. No reviewers, and only `main` can deploy.                                                                                                                                                                                                       |
| Actions variables                                     | The five variables the e2e workflow reads: `AWS_E2E_ROLE_ARN`, `AWS_E2E_REGION`, `AWS_E2E_PERMISSIONS_BOUNDARY_ARN`, `E2E_HOSTED_ZONE_NAME` and `E2E_DOMAIN`. With `release_app` set, also `RELEASE_APP_CLIENT_ID`.                                                                                                                                           |
| Release App access ([release_app.tf](release_app.tf)) | With `release_app` set: its private key as the Actions secret `RELEASE_APP_PRIVATE_KEY` and, when its Dependabot copy is set, as the Dependabot secret of the same name, so the auto-merge workflow also works on Dependabot's pull requests. Its installation on the repository is made in the browser, not here (see [The release App](#the-release-app)).  |

The environments and variables replace the manual GitHub step of the e2e bootstrap guide
(`docs/e2e-bootstrap.md`). The AWS role trusts only these two environments, so their reviewers
and ref restrictions are what keep other branches and pull requests out of AWS.

The repository and the ruleset already existed, so [imports.tf](imports.tf) adopts them on the
first apply. The repository has `prevent_destroy`, and `archive_on_destroy` as a second guard:
this configuration never deletes it.

## Inputs

| Variable          | Default                                           | Meaning                                                                                                                                                                                                                          |
| ----------------- | ------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `owner`           | `matttrach`                                       | Owner of the repository.                                                                                                                                                                                                         |
| `repository`      | `terraform-provider-arch`                         | Name of the repository.                                                                                                                                                                                                          |
| `bootstrap_state` | the S3 backend of [infra/bootstrap](../bootstrap) | Where the AWS bootstrap keeps its state. Its `github_variables` output becomes the Actions variables.                                                                                                                            |
| `e2e_reviewers`   | `["matttrach"]`                                   | Usernames that approve runs in the `e2e` environment.                                                                                                                                                                            |
| `release_app`     | `null`                                            | The release App's client id, installation id (recorded, not managed) and encrypted private key, for Actions and optionally for Dependabot. Written by `scripts/create-release-app.mjs`; see [The release App](#the-release-app). |

The variables come straight from the bootstrap's state, so no output file is committed: they
hold the AWS account id. After changing the AWS bootstrap, apply it, then apply this
configuration.

## Usage

You need Terraform 1.7 or later, a token with admin access to the repository, and AWS
credentials that can read the bootstrap's state bucket. The GitHub provider uses
`GITHUB_TOKEN`, or the GitHub CLI login when `GITHUB_TOKEN` is unset.

> [!WARNING]
> The provider gives `GITHUB_OWNER` from the environment precedence over the `owner` setting.
> If it is set to anything other than `matttrach`, the import fails with "Cannot import
> non-existent remote object". Unset it first.

The state lives in the S3 backend in [backend.tf](backend.tf), in the same bucket as the
bootstrap's state, under the key `github.tfstate`. Then:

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

## The release App

The release workflow opens and merges the release pull request with a GitHub App's token (see
[RELEASING.md](../../RELEASING.md#the-release-app)). GitHub doesn't let Terraform or its API create
Apps; they are created through the [manifest flow](https://docs.github.com/en/apps/sharing-github-apps/registering-a-github-app-from-a-manifest),
which needs a browser. [scripts/release-app.json](scripts/release-app.json) is the App's manifest:
no webhook, private, and read and write access to contents, pull requests and issues (for
release-please's labels). [scripts/create-release-app.mjs](scripts/create-release-app.mjs) runs
the flow:

```shell
node infra/github/scripts/create-release-app.mjs
```

1. It opens a local page that posts the manifest to GitHub. Confirm the App's creation there;
   it is named `matttrach-arch-release` unless you pass `--name`.
2. GitHub redirects back to the script, which saves the private key to
   `~/.config/terraform-provider-arch/<app>.private-key.pem` (`--key-dir` to change it), and sends
   you on to install the App. Choose **Only select repositories** and this repository.
3. The script waits for the installation, encrypts the private key with the repository's Actions
   public key and, separately, with its Dependabot public key (`gh secret set --no-store`), and
   writes `release_app.auto.tfvars.json` here. The file is gitignored; it only holds the client
   id, the installation id and the encrypted keys, which only GitHub can decrypt.

Then review the file and run `terraform plan` and `terraform apply`. The plan adds the
`RELEASE_APP_CLIENT_ID` variable, the `RELEASE_APP_PRIVATE_KEY` Actions secret and the
`RELEASE_APP_PRIVATE_KEY` Dependabot secret. The App's access to
the repository comes from its installation in step 2, which Terraform doesn't manage: the GitHub
provider can only read an installation's repositories with a GitHub App user access token, not
a personal access token or the GitHub CLI's login. To check or change it, open the App's
installation under **Settings > Applications** on GitHub. After the apply you can delete the key file, or keep it somewhere safe.

### Re-encrypting the key

Workflows that Dependabot starts only get Dependabot secrets, not Actions secrets, so the
auto-merge workflow needs the Dependabot copy of the key to turn on auto-merge for Dependabot's
pull requests. The two kinds of secret have different public keys, so the key is encrypted once
for each. To add the Dependabot copy to an App created before it existed, or after generating a
new private key on the App's settings page, run:

```shell
node infra/github/scripts/encrypt-release-app-key.mjs --key <path to the .pem>
```

It rewrites the four `*private_key*` values in `release_app.auto.tfvars.json`, keeping the
client id and installation id, and changes nothing on GitHub until you apply. If you no longer
have the `.pem`, generate a new private key on the App's settings page, run the script with it,
apply, then delete the old key there.

The lock file covers macOS and Linux on amd64 and arm64. After a provider upgrade, refresh it
with:

```shell
terraform providers lock -platform=darwin_arm64 -platform=darwin_amd64 \
  -platform=linux_amd64 -platform=linux_arm64
```
