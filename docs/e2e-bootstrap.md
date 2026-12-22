# E2E test account bootstrap

The e2e workflow ([.github/workflows/e2e.yml](../.github/workflows/e2e.yml)) deploys
`examples/use-cases/bird_photography` to a real AWS account, checks the running application and
destroys everything again. This guide covers the one-time setup it needs. A maintainer with
administrator access to the test account does it by hand. CI never runs it.

You will set up:

1. A GitHub OIDC identity provider in the account, so the workflow uses short-lived credentials
   instead of access keys.
2. An IAM role that only the e2e environments of `matttrach/terraform-provider-arch` can assume.
3. A permissions boundary that caps what the role, and every role the e2e run creates, can do.
4. An AWS Budgets alarm.
5. S3 Block Public Access for the whole account.
6. Two GitHub environments and five repository variables.

```mermaid
flowchart LR
  gh["GitHub Actions job (environment e2e or e2e-nightly)"] -- "OIDC token" --> sts["AWS STS"]
  sts -- "3h credentials" --> role["role /arch-e2e-ci/arch-e2e-github"]
  role -- "capped by" --> boundary["policy /arch-e2e-ci/arch-e2e-boundary"]
  role -- "creates" --> res["arch-e2e-* resources, tagged arch-e2e=true"]
  role -- "creates" --> wrole["roles /arch-e2e/* with the same boundary"]
  sweep["e2e-sweep.sh"] -- "deletes leftovers" --> res
```

> [!IMPORTANT]
> A dedicated AWS account is safest, but a shared account works. Nothing the role can change or
> delete lies outside the e2e footprint:
>
> - resources named `arch-e2e-*`;
> - roles and policies under `/arch-e2e/`;
> - records under the e2e domain.
>
> The sweeper only deletes resources tagged `arch-e2e=true` or named `arch-e2e-*`, and the
> budget only counts costs tagged `arch-e2e=true`. In a shared account:
>
> - Turn off `block_public_s3` if any other bucket serves public content. It applies to every
>   bucket in the account.
> - The role can list and read some account-level metadata, such as IAM roles and bucket names.
> - CloudFront, Cognito and ACM can't be scoped by name. Cognito and ACM are scoped by the
>   `arch-e2e=true` tag. CloudFront supports tag conditions only partly, so the role can manage
>   every CloudFront distribution and origin access control in the account (functions are scoped
>   by name).

The Terraform configuration is in [infra/bootstrap/](../infra/bootstrap/). Its `backend.tf` keeps
the maintainer's state in S3; remove it (Option A) to keep your state locally instead.
[infra/github](../infra/github/) reads the bootstrap's outputs from that state and manages the
GitHub environments and variables of Step 3.

## Prerequisites

- Administrator credentials for the test account in your shell (`aws sts get-caller-identity`
  shows the test account).
- The account's existing public Route53 hosted zone, e.g. `example.com`.
- A domain for the e2e runs: the zone itself or a subdomain of it, e.g. `e2e.example.com`.
  Each run creates its records under `<run id>.<domain>`, and the role can't change any other
  record in the zone.
- AWS CLI v2, `jq`, the GitHub CLI (`gh`) logged in as a repository admin, and Terraform 1.16+
  if you use the Terraform path.
- An email address for the budget alerts.

Choose the region the runs deploy to (the default is `us-west-2`). `us-east-1` is always
allowed too, because CloudFront needs its ACM certificates there.

## Step 1: create the AWS resources

There are two equivalent ways. The Terraform configuration is the reference, and the AWS CLI
commands do the same thing by hand.

### Option A: Terraform

The configuration lives in [infra/bootstrap/](../infra/bootstrap/). Copy it out of the repository
first, so its state never ends up in a commit, and remove its S3 backend, which only the
maintainer's state uses:

```shell
cp -R infra/bootstrap ~/arch-e2e-bootstrap
cd ~/arch-e2e-bootstrap
rm -f backend.tf terraform.tfvars
terraform init
terraform apply \
  -var region=us-west-2 \
  -var hosted_zone_name=example.com \
  -var e2e_domain=e2e.example.com \
  -var budget_email=you@example.com
terraform output github_variables
```

Optional variables:

| Variable                | Default                                                     | Meaning                                                                                                                                       |
| ----------------------- | ----------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `monthly_budget_usd`    | `25`                                                        | Monthly budget for the costs of resources tagged `arch-e2e=true`.                                                                             |
| `github_repository`     | `matttrach/terraform-provider-arch`                         | Repository allowed to assume the role.                                                                                                        |
| `github_subject_prefix` | `repo:matttrach@6484852/terraform-provider-arch@1478231342` | Prefix of the repository's OIDC `sub` claim. Get it with `gh api repos/<owner>/<name>/actions/oidc/customization/sub --jq .sub_claim_prefix`. |
| `create_oidc_provider`  | `true`                                                      | Set to `false` if the account already has a provider for `token.actions.githubusercontent.com`.                                               |
| `max_session_duration`  | `10800`                                                     | Longest session the role allows, in seconds. The workflow asks for 3 hours.                                                                   |
| `block_public_s3`       | `true`                                                      | Turns on S3 Block Public Access for the account. Set to `false` in a shared account with public buckets.                                      |

The state is local. Keep it, for example in a password manager or a private bucket in another
account. You need it to change or remove the bootstrap later. If you lose it, the resources
are easy to find by name (`arch-e2e-*` under the `/arch-e2e-ci/` path) and the tag
`arch-e2e-bootstrap=true`.

### Option B: AWS CLI

Run these from the repository root.

```shell
export AWS_REGION=us-west-2
export HOSTED_ZONE_NAME=example.com
export E2E_DOMAIN=e2e.example.com
export BUDGET_EMAIL=you@example.com
export GITHUB_REPOSITORY=matttrach/terraform-provider-arch
# The prefix of the OIDC sub claim, e.g. repo:owner@<id>/name@<id> with immutable subjects.
export GITHUB_SUBJECT_PREFIX="$(gh api "repos/$GITHUB_REPOSITORY/actions/oidc/customization/sub" --jq .sub_claim_prefix)"
export ACCOUNT_ID="$(aws sts get-caller-identity --query Account --output text)"
export HOSTED_ZONE_ID="$(aws route53 list-hosted-zones-by-name --dns-name "$HOSTED_ZONE_NAME" \
  --query "HostedZones[?Name=='${HOSTED_ZONE_NAME}.' && Config.PrivateZone==\`false\`].Id | [0]" \
  --output text | sed 's|/hostedzone/||')"
export OIDC_PROVIDER_ARN="arn:aws:iam::${ACCOUNT_ID}:oidc-provider/token.actions.githubusercontent.com"
echo "$ACCOUNT_ID $HOSTED_ZONE_ID"
```

1. Create the GitHub OIDC provider. Skip this if
   `aws iam list-open-id-connect-providers` already lists it. AWS verifies GitHub's certificate
   through its own trusted CAs, so no thumbprint is needed.

   ```shell
   aws iam create-open-id-connect-provider \
     --url https://token.actions.githubusercontent.com \
     --client-id-list sts.amazonaws.com \
     --tags Key=arch-e2e-bootstrap,Value=true
   ```

2. Render the two policy templates. They are the same files the Terraform configuration uses.
   The commands work with both GNU and BSD `sed`.

   ```shell
   sed -e 's|${account_id}|'"$ACCOUNT_ID"'|g' \
       -e 's|${region}|'"$AWS_REGION"'|g' \
       -e 's|${hosted_zone_id}|'"$HOSTED_ZONE_ID"'|g' \
       -e 's|${domain}|'"$E2E_DOMAIN"'|g' \
       infra/bootstrap/policies/boundary.json.tftpl > /tmp/arch-e2e-boundary.json
   sed -e 's|${oidc_provider_arn}|'"$OIDC_PROVIDER_ARN"'|g' \
       -e 's|${subject_prefix}|'"$GITHUB_SUBJECT_PREFIX"'|g' \
       infra/bootstrap/policies/trust.json.tftpl > /tmp/arch-e2e-trust.json
   jq -e . /tmp/arch-e2e-boundary.json /tmp/arch-e2e-trust.json > /dev/null && echo valid
   ```

3. Create the boundary policy and the role. The boundary is both the role's permissions
   boundary and its only attached policy.

   ```shell
   aws iam create-policy \
     --policy-name arch-e2e-boundary \
     --path /arch-e2e-ci/ \
     --description "Permissions boundary for the arch e2e CI role and every role it creates." \
     --policy-document file:///tmp/arch-e2e-boundary.json \
     --tags Key=arch-e2e-bootstrap,Value=true
   export BOUNDARY_ARN="arn:aws:iam::${ACCOUNT_ID}:policy/arch-e2e-ci/arch-e2e-boundary"

   aws iam create-role \
     --role-name arch-e2e-github \
     --path /arch-e2e-ci/ \
     --description "Assumed by the e2e workflow of ${GITHUB_REPOSITORY} through GitHub OIDC." \
     --assume-role-policy-document file:///tmp/arch-e2e-trust.json \
     --permissions-boundary "$BOUNDARY_ARN" \
     --max-session-duration 10800 \
     --tags Key=arch-e2e-bootstrap,Value=true
   aws iam attach-role-policy --role-name arch-e2e-github --policy-arn "$BOUNDARY_ARN"
   ```

4. Create the budget. AWS Budgets only sends alerts and never stops spending. The filter limits
   it to costs tagged `arch-e2e=true` (see [Cost](#cost) to activate the tag).

   ```shell
   cat > /tmp/arch-e2e-budget.json <<'EOF'
   {
     "BudgetName": "arch-e2e-monthly",
     "BudgetType": "COST",
     "BudgetLimit": { "Amount": "25", "Unit": "USD" },
     "TimeUnit": "MONTHLY",
     "CostFilters": { "TagKeyValue": ["user:arch-e2e$true"] }
   }
   EOF
   jq -n --arg email "$BUDGET_EMAIL" '
     [ {t: 50, k: "ACTUAL"}, {t: 100, k: "ACTUAL"}, {t: 100, k: "FORECASTED"} ]
     | map({
         Notification: {
           NotificationType: .k, ComparisonOperator: "GREATER_THAN",
           Threshold: .t, ThresholdType: "PERCENTAGE"
         },
         Subscribers: [ { SubscriptionType: "EMAIL", Address: $email } ]
       })' > /tmp/arch-e2e-notifications.json
   aws budgets create-budget \
     --account-id "$ACCOUNT_ID" \
     --budget file:///tmp/arch-e2e-budget.json \
     --notifications-with-subscribers file:///tmp/arch-e2e-notifications.json
   ```

5. Turn on S3 Block Public Access for the account. The application serves its photos through
   CloudFront with origin access control, which works with Block Public Access.

   ```shell
   aws s3control put-public-access-block \
     --account-id "$ACCOUNT_ID" \
     --public-access-block-configuration \
     BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
   ```

6. Print the values for step 3:

   ```shell
   echo "AWS_E2E_ROLE_ARN=arn:aws:iam::${ACCOUNT_ID}:role/arch-e2e-ci/arch-e2e-github"
   echo "AWS_E2E_PERMISSIONS_BOUNDARY_ARN=${BOUNDARY_ARN}"
   ```

## What the policies allow

### Trust policy

[trust.json.tftpl](../infra/bootstrap/policies/trust.json.tftpl) lets only jobs that run in the `e2e`
or `e2e-nightly` environment of the repository assume the role:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "GitHubActionsE2EEnvironments",
      "Effect": "Allow",
      "Principal": {
        "Federated": "${oidc_provider_arn}"
      },
      "Action": "sts:AssumeRoleWithWebIdentity",
      "Condition": {
        "StringEquals": {
          "token.actions.githubusercontent.com:aud": "sts.amazonaws.com",
          "token.actions.githubusercontent.com:sub": [
            "${subject_prefix}:environment:e2e",
            "${subject_prefix}:environment:e2e-nightly"
          ]
        }
      }
    }
  ]
}
```

When a job uses an environment, GitHub puts the environment in the token's `sub` claim instead
of the branch. So the branch and tag restriction is the environments' job: each environment only
allows deployments from `main` (and `e2e` from `v*` tags too). Pull requests, forks and other
branches can't get a token the role accepts.

> [!WARNING]
> The `sub` claim identifies the repository. New repositories use immutable subject claims, which
> hold the owner's and the repository's numeric IDs (`repo:owner@123/name@456`), so a rename
> doesn't break them and a new repository with the old name can't assume the role. Older
> repositories may still use the name (`repo:owner/name`): if such a repository is renamed or
> transferred, update `github_subject_prefix` and re-apply. If the role can't be assumed ("Not
> authorized to perform sts:AssumeRoleWithWebIdentity"), compare `github_subject_prefix` with
> the repository's `sub_claim_prefix`.

### Permissions boundary

[boundary.json.tftpl](../infra/bootstrap/policies/boundary.json.tftpl) is the role's only policy. It
is also the boundary of every role the e2e run creates, so those roles can't do more than the
CI role can. It must stay under IAM's 6,144-character limit for managed policies (it is about
5,350 without whitespace).

| Statement                                                                                          | Effect                                                                                                                                                                                                                                                        |
| -------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `S3E2EBuckets`, `LambdaE2EFunctions`, `DynamoDBE2ETables`, `CodeBuildE2EProjects`, `LogsE2EGroups` | Full access, but only to resources named `arch-e2e-*` (log groups also under `/aws/lambda/` and `/aws/codebuild/`).                                                                                                                                           |
| `CognitoCreateTaggedUserPools`, `CognitoE2EUserPools`                                              | Create user pools only with the tag `arch-e2e=true`, and manage only user pools with it.                                                                                                                                                                      |
| `CloudFrontE2ESite`                                                                                | Full access to every CloudFront distribution and origin access control in the account, and to functions named `arch-e2e-*`. Distribution and origin access control ids are random, and CloudFront supports tag conditions only partly, so they aren't scoped. |
| `ACMRequestTaggedCertificates`, `ACME2ECertificates`                                               | Request certificates only with the tag `arch-e2e=true`, and describe, tag and delete only certificates with it. The site's certificate is validated through DNS records under the e2e domain.                                                                 |
| `AccountLevelReads`                                                                                | List and read calls that don't take a resource, plus `iam:Get*`, `iam:List*` and `sts:GetCallerIdentity`.                                                                                                                                                     |
| `Route53ZoneReads`, `Route53E2ERecords`                                                            | Read the e2e hosted zone, and change records only when every record name is the e2e domain or under it.                                                                                                                                                       |
| `IAMRolesWithBoundary`                                                                             | Create roles and change their policies only under `/arch-e2e/`, and only if the role has this boundary.                                                                                                                                                       |
| `IAMRoleLifecycle`, `IAMPolicies`                                                                  | Delete, update and tag roles under `/arch-e2e/`, and manage customer policies under `/arch-e2e/`.                                                                                                                                                             |
| `IAMPassRoleToWorkloads`                                                                           | Pass `/arch-e2e/` roles to Lambda and CodeBuild only.                                                                                                                                                                                                         |
| `DenyOutsideRegions`                                                                               | Deny regional services outside the chosen region and `us-east-1`.                                                                                                                                                                                             |
| `DenyUntaggedCreates`                                                                              | Deny creating Lambda functions, CodeBuild projects, Cognito user pools, ACM certificates, IAM roles and IAM policies without the tag `arch-e2e=true`.                                                                                                         |
| `DenyRemovingTheE2ETag`                                                                            | Deny removing the `arch-e2e` tag, so nothing can escape the sweeper.                                                                                                                                                                                          |
| `DenyBoundaryAndCIRoleChanges`, `DenyRemovingBoundaries`                                           | The role can't change the boundary, itself, or any permissions boundary.                                                                                                                                                                                      |

S3 buckets and DynamoDB tables aren't in `DenyUntaggedCreates`: they are already limited to
`arch-e2e-*` names, and tag conditions on their create calls depend on account settings. If AWS
doesn't fill in `aws:RequestTag` for one of the denied create actions, every create of that kind
fails with an explicit deny. Remove the action from the list if that happens.

### Naming and tags

Every e2e run has a run id: `gh<run id>-<attempt>` in CI and `local-<random>` for local runs.
The `bird_photography` example applies it everywhere:

- Names start with `arch-e2e-<run id>-`. S3 bucket names must start with `arch-e2e-`.
- IAM roles go under the path `/arch-e2e/` with the boundary attached.
- Tags, through provider `default_tags` on every AWS provider:
  - `arch-e2e=true`
  - `arch-e2e-run-id=<run id>`
  - `arch-e2e-created-at=<unix seconds>`
- DNS records go under `<run id>.<e2e domain>`.

The bootstrap's own resources use the `/arch-e2e-ci/` path and the tag `arch-e2e-bootstrap=true`
instead, so the sweeper never matches them.

## Step 2: Terraform state for the e2e runs

The e2e runs keep their state in a local backend on the runner, under `test/data/<run id>/`.
There is no remote state backend to bootstrap. This is deliberate:

- The `arch_*` resources describe files in a generated target directory that only exists on
  the runner, so the state can't be used anywhere else.
- Each run creates and destroys everything in a single job. The test destroys when it ends, and
  the workflow retries the destroy from the same state if the test didn't finish.
- [e2e-sweep.sh](../.github/workflows/scripts/e2e-sweep.sh) cleans up runs whose runner
  disappeared, using tags and names instead of state. It runs at the end of every e2e job and
  deletes anything older than six hours.
- An S3 backend would be another bootstrap resource, and its state would outlive the runner
  directory it describes.

The cost is that a lost runner leaves resources until the next run's sweep. The budget alarm
covers that window.

## Step 3: configure GitHub

### Environments

| Environment   | Reviewers      | Deployment refs          | Used by                                                                                                             |
| ------------- | -------------- | ------------------------ | ------------------------------------------------------------------------------------------------------------------- |
| `e2e`         | Required (you) | branch `main`, tags `v*` | Manual runs                                                                                                         |
| `e2e-nightly` | None           | branch `main`            | Unattended runs: the schedule every other night, and the release workflow's run of each release pull request update |

The `e2e-nightly` environment has no reviewers because nobody approves a 07:17 UTC run, and the
release pull request is merged automatically when its run passes. It is still only reachable
from `main`: by the schedule, and by the release workflow after a push to `main`.

In the UI: **Settings > Environments > New environment**, then:

- For `e2e`, tick **Required reviewers**, add yourself, and leave **Prevent self-review** off if
  you are the only maintainer.
- For both environments, under **Deployment branches and tags**, choose **Selected branches and
  tags** and add the refs from the table.

With the GitHub CLI:

```shell
REPO=matttrach/terraform-provider-arch
REVIEWER_ID="$(gh api users/matttrach --jq .id)"

jq -n --argjson id "$REVIEWER_ID" '{
  reviewers: [ { type: "User", id: $id } ],
  prevent_self_review: false,
  deployment_branch_policy: { protected_branches: false, custom_branch_policies: true }
}' | gh api -X PUT "repos/$REPO/environments/e2e" --input -
gh api -X POST "repos/$REPO/environments/e2e/deployment-branch-policies" -f name=main -f type=branch
gh api -X POST "repos/$REPO/environments/e2e/deployment-branch-policies" -f name='v*' -f type=tag

jq -n '{
  deployment_branch_policy: { protected_branches: false, custom_branch_policies: true }
}' | gh api -X PUT "repos/$REPO/environments/e2e-nightly" --input -
gh api -X POST "repos/$REPO/environments/e2e-nightly/deployment-branch-policies" -f name=main -f type=branch
```

> [!NOTE]
> Required reviewers are free on public repositories. Private repositories need a paid plan.

### Variables

The workflow uses OIDC, so there are no secrets. Set these repository variables
(**Settings > Secrets and variables > Actions > Variables**), using the Terraform output or the
values printed in step 1:

| Variable                           | Example                                                          |
| ---------------------------------- | ---------------------------------------------------------------- |
| `AWS_E2E_ROLE_ARN`                 | `arn:aws:iam::123456789012:role/arch-e2e-ci/arch-e2e-github`     |
| `AWS_E2E_REGION`                   | `us-west-2`                                                      |
| `AWS_E2E_PERMISSIONS_BOUNDARY_ARN` | `arn:aws:iam::123456789012:policy/arch-e2e-ci/arch-e2e-boundary` |
| `E2E_HOSTED_ZONE_NAME`             | `example.com`                                                    |
| `E2E_DOMAIN`                       | `e2e.example.com`                                                |

```shell
REPO=matttrach/terraform-provider-arch
gh variable set AWS_E2E_ROLE_ARN --repo "$REPO" --body "arn:aws:iam::${ACCOUNT_ID}:role/arch-e2e-ci/arch-e2e-github"
gh variable set AWS_E2E_REGION --repo "$REPO" --body "$AWS_REGION"
gh variable set AWS_E2E_PERMISSIONS_BOUNDARY_ARN --repo "$REPO" --body "arn:aws:iam::${ACCOUNT_ID}:policy/arch-e2e-ci/arch-e2e-boundary"
gh variable set E2E_HOSTED_ZONE_NAME --repo "$REPO" --body "$HOSTED_ZONE_NAME"
gh variable set E2E_DOMAIN --repo "$REPO" --body "$E2E_DOMAIN"
```

The account id and ARNs aren't secret, but if you'd rather not publish them, set the same names
as environment variables on both environments instead. The workflow reads `vars.*` either way.

## Step 4: first run

1. Check the role from your shell: run the sweeper as a dry run with your admin credentials. It
   should find nothing.

   ```shell
   bash .github/workflows/scripts/e2e-sweep.sh --region "$AWS_REGION" \
     --domain "$E2E_DOMAIN" --hosted-zone-name "$HOSTED_ZONE_NAME" --older-than-hours 0
   ```

2. Start the workflow: **Actions > E2E > Run workflow** on `main`, or
   `gh workflow run e2e.yml --ref main`. Approve the deployment when GitHub asks.
3. When it is green, check that nothing is left: run the dry-run sweep again, and look for
   resources tagged `arch-e2e=true` in **Resource Groups & Tag Editor** in the deploy region
   and `us-east-1`.

To run the e2e tests from your machine, assume the role or use admin credentials, then:

```shell
export AWS_REGION=us-west-2
export E2E_PERMISSIONS_BOUNDARY_ARN="arn:aws:iam::${ACCOUNT_ID}:policy/arch-e2e-ci/arch-e2e-boundary"
export E2E_DOMAIN=e2e.example.com E2E_HOSTED_ZONE_NAME=example.com
make teste2e
```

Don't run the sweeper with `--orphans` while a local run is live, because it deletes CloudFront
origin access controls and DNS records that don't belong to its own run id.

## Cost

A run creates a Lambda function, a function URL and log groups. Later milestones add an S3
bucket, a DynamoDB table, a Cognito user pool, two CodeBuild builds, a CloudFront distribution and
an ACM certificate. Everything is on-demand and lives for under an hour, so a run costs
cents. Expect a few dollars a month, mostly CodeBuild minutes and the hosted zone's
$0.50/month. The default budget of $25 leaves room for a leak to show up in the alerts before it
gets expensive.

The budget only counts costs tagged `arch-e2e=true`, so other workloads in the account don't set
it off. Billing only knows a tag after a tagged resource has existed, so after the first e2e run:
in the Billing console open **Cost allocation tags**, select `arch-e2e` under user-defined tags,
and choose **Activate**. Costs show up under the tag about a day later. Until then the budget
reports nothing.

## Hardening options

- **AWS Organizations.** If the account is in an organization, add an SCP or RCP that denies
  `sts:AssumeRole` on `/arch-e2e/*` roles to principals outside the organization
  (`aws:PrincipalOrgID`). The boundary can't stop a CI-created role from trusting another
  account, though that role is still capped by the boundary.
- **More OIDC claims.** Add conditions on `job_workflow_ref` so only `e2e.yml` can assume the
  role. This needs the OIDC subject or claim customization for the repository. Check the current
  GitHub and AWS documentation before relying on it.
- **Tag-scoped CloudFront.** Grant create only with `aws:RequestTag/arch-e2e`, and updates and
  deletes only with `aws:ResourceTag/arch-e2e`, once it is confirmed that CloudFront evaluates
  them for every distribution action (Cognito and ACM already are).

## Removing the bootstrap

Sweep first: `e2e-sweep.sh --apply --older-than-hours 0 --domain ... --hosted-zone-name ...`.
Then run `terraform destroy` in your copy of the configuration, or delete by hand: detach the
boundary from `arch-e2e-github`, delete the role, the policy, the budget, the OIDC provider (if
nothing else uses it) and the account's public access block. Delete both GitHub environments and
the five variables.

## Troubleshooting

| Symptom                                                                 | Likely cause                                                                                                                                          |
| ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Not authorized to perform sts:AssumeRoleWithWebIdentity`               | The job isn't running in `e2e` or `e2e-nightly`, the repository name changed, or the OIDC provider is missing.                                        |
| `... with an explicit deny in a permissions boundary`                   | A resource is missing the `arch-e2e=true` tag (check the provider `default_tags`), is outside the allowed regions, or is a role without the boundary. |
| `... because no permissions boundary allows`                            | The resource name doesn't start with `arch-e2e-`, or the role is not under `/arch-e2e/`.                                                              |
| Route53 `AccessDenied` on `ChangeResourceRecordSets`                    | A record in the change batch is outside the e2e domain.                                                                                               |
| Lambda: `The role defined for the function cannot be assumed by Lambda` | IAM is still propagating. The test retries this.                                                                                                      |
| Function URL returns 403                                                | The function needs both `lambda:InvokeFunctionUrl` and `lambda:InvokeFunction` permissions for a public URL.                                          |
| The sweeper reports a distribution as pending                           | It is still disabling. The next sweep deletes it.                                                                                                     |
| The nightly run stopped                                                 | GitHub turns off scheduled workflows after 60 days without repository activity. Turn it back on under **Actions**.                                    |
