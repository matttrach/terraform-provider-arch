#!/usr/bin/env bash
# Deletes AWS resources left behind by e2e runs of examples/use-cases/bird_photography.
#
# Every resource an e2e run creates is tagged arch-e2e=true, arch-e2e-run-id=<run id> and
# arch-e2e-created-at=<unix seconds>, and is named arch-e2e-<run id>-*. Normally the test's own
# destroy removes everything; this script is the safety net for runs that died before destroying.
#
# A resource is swept when it is tagged arch-e2e=true and either belongs to --run-id or is older
# than --older-than-hours. Resources that can't be tagged (CloudFront functions and origin access
# controls, Route53 records, auto-created log groups) are matched by name instead.
#
# It is a dry run unless --apply is given. It is idempotent: resources that are already gone are
# skipped, and a CloudFront distribution that is still disabling is deleted by the next sweep.
#
# Requires bash 4+, the AWS CLI v2 and jq.
set -euo pipefail

readonly TAG_KEY="arch-e2e"
readonly TAG_VALUE="true"
readonly RUN_ID_TAG="arch-e2e-run-id"
readonly CREATED_AT_TAG="arch-e2e-created-at"
readonly NAME_PREFIX="arch-e2e-"
readonly IAM_PATH="/arch-e2e/"
# ACM certificates for CloudFront and the CloudFront API itself live in us-east-1.
readonly GLOBAL_REGION="us-east-1"

APPLY=false
RUN_ID=""
OLDER_THAN_HOURS=6
REGION="${AWS_REGION:-${AWS_DEFAULT_REGION:-}}"
DOMAIN=""
HOSTED_ZONE_NAME=""
HOSTED_ZONE_ID=""
ORPHANS=false
CLOUDFRONT_WAIT_SECONDS=1200

NOW="$(date +%s)"
FAILURES=0
PENDING=0
READ_FAILURES_FILE="$(mktemp)"
trap 'rm -f "${READ_FAILURES_FILE}"' EXIT
REGIONS=()
# CloudFront distribution ids disabled by this run, waiting to finish deploying.
DISABLED_DISTRIBUTIONS=()

show_help() {
  cat <<EOF
Usage: e2e-sweep.sh [options]

Deletes leftover e2e resources tagged ${TAG_KEY}=${TAG_VALUE}. Dry run unless --apply is given.

Options:
  --apply                   Delete the resources. Without it, only print what would be deleted.
  --run-id ID               Sweep every resource of this run, whatever its age.
  --older-than-hours N      Sweep resources of any run older than N hours (default ${OLDER_THAN_HOURS}).
                            0 sweeps every e2e resource.
  --region REGION           Region of the e2e runs (default \$AWS_REGION). ${GLOBAL_REGION} is always swept too.
  --domain DOMAIN           E2E domain (E2E_DOMAIN). Enables the Route53 sweep of records under it.
  --hosted-zone-name NAME   Public hosted zone holding DOMAIN (E2E_HOSTED_ZONE_NAME).
  --hosted-zone-id ID       Hosted zone id, instead of looking it up by name.
  --orphans                 Also delete untaggable resources that have no age (Route53 records under
                            DOMAIN, CloudFront origin access controls) when they don't belong to --run-id.
                            Only use it when no other e2e run is live.
  --cloudfront-wait SECONDS How long to wait for disabled distributions before deleting them
                            (default ${CLOUDFRONT_WAIT_SECONDS}). Those still deploying are deleted by the next sweep.
  -h, --help                Show this help message and exit.
EOF
}

log() { echo "==> $*"; }
warn() { echo "WARNING: $*" >&2; }

# try DESCRIPTION COMMAND... runs a mutating AWS call, or prints it in a dry run. A resource that is
# already gone counts as success; any other error is reported and counted, and the sweep goes on.
try() {
  local description="$1"
  shift
  if [[ "${APPLY}" != "true" ]]; then
    echo "[dry-run] ${description}"
    return 0
  fi
  local out
  if out="$("$@" 2>&1)"; then
    echo "${description}: done"
    return 0
  fi
  if grep -qE 'NotFound|NoSuch|ResourceNotFoundException|does not exist|cannot be found' <<<"${out}"; then
    echo "${description}: already gone"
    return 0
  fi
  warn "${description} failed: ${out}"
  FAILURES=$((FAILURES + 1))
  return 1
}

# read_aws COMMAND... runs a read-only AWS call. Errors print nothing and are counted in
# READ_FAILURES_FILE, since read_aws mostly runs in a subshell where FAILURES can't be updated.
read_aws() {
  local out
  if out="$("$@" 2>&1)"; then
    printf '%s\n' "${out}"
    return 0
  fi
  if grep -qE 'NotFound|NoSuch|ResourceNotFoundException' <<<"${out}"; then
    return 0
  fi
  warn "$* failed: ${out}"
  echo "$*" >>"${READ_FAILURES_FILE}"
  return 0
}

# eligible RUN_ID_VALUE CREATED_AT_EPOCH says whether a resource should be swept.
# CREATED_AT_EPOCH may be empty when the age is unknown.
eligible() {
  local run_id="$1" created_at="$2"
  if [[ -n "${RUN_ID}" && "${run_id}" == "${RUN_ID}" ]]; then
    return 0
  fi
  if [[ "${OLDER_THAN_HOURS}" -eq 0 ]]; then
    return 0
  fi
  if [[ ! "${created_at}" =~ ^[0-9]+$ ]]; then
    return 1
  fi
  ((NOW - created_at >= OLDER_THAN_HOURS * 3600))
}

# name_eligible NAME CREATED_AT_EPOCH is eligible for untagged resources, which carry the run id in their name.
name_eligible() {
  local name="$1" created_at="$2"
  if [[ -n "${RUN_ID}" && "${name}" == *"${RUN_ID}"* ]]; then
    return 0
  fi
  eligible "" "${created_at}"
}

# tagged REGION RESOURCE_TYPE prints "ARN|RUN_ID|CREATED_AT" for each e2e resource of the type
# that should be swept, using the Resource Groups Tagging API.
tagged() {
  local region="$1" type="$2" json
  json="$(read_aws aws resourcegroupstaggingapi get-resources --region "${region}" \
    --tag-filters "Key=${TAG_KEY},Values=${TAG_VALUE}" --resource-type-filters "${type}" --output json)"
  [[ -z "${json}" ]] && return 0
  local arn run_id created_at
  while IFS='|' read -r arn run_id created_at; do
    [[ -z "${arn}" ]] && continue
    if eligible "${run_id}" "${created_at}"; then
      printf '%s|%s|%s\n' "${arn}" "${run_id}" "${created_at}"
    fi
  done < <(jq -r --arg run "${RUN_ID_TAG}" --arg created "${CREATED_AT_TAG}" '
    .ResourceTagMappingList[]
    | ((.Tags // []) | from_entries) as $tags
    | [.ResourceARN, ($tags[$run] // ""), ($tags[$created] // "")]
    | join("|")' <<<"${json}")
}

# iso_to_epoch converts the AWS CLI's ISO 8601 timestamps (e.g. 2026-01-02T03:04:05+00:00) to unix seconds.
iso_to_epoch() {
  jq -rn --arg t "$1" '$t | sub("\\.[0-9]+"; "") | sub("(\\+00:00|Z)$"; "Z") | fromdateiso8601' 2>/dev/null || true
}

# --- CloudFront (global, us-east-1): disable, wait for the deployment, then delete. ---

sweep_cloudfront_distributions() {
  log "CloudFront distributions"
  local arn id cfg etag enabled
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    id="${arn##*/}"
    cfg="$(read_aws aws cloudfront get-distribution-config --id "${id}" --output json)"
    [[ -z "${cfg}" ]] && continue
    etag="$(jq -r '.ETag' <<<"${cfg}")"
    enabled="$(jq -r '.DistributionConfig.Enabled' <<<"${cfg}")"
    if [[ "${enabled}" == "true" ]]; then
      local file
      file="$(mktemp)"
      jq '.DistributionConfig | .Enabled = false' <<<"${cfg}" >"${file}"
      try "disable distribution ${id}" \
        aws cloudfront update-distribution --id "${id}" --if-match "${etag}" --distribution-config "file://${file}" || true
      rm -f "${file}"
    fi
    DISABLED_DISTRIBUTIONS+=("${id}")
  done < <(tagged "${GLOBAL_REGION}" "cloudfront:distribution")

  ((${#DISABLED_DISTRIBUTIONS[@]} == 0)) && return 0
  if [[ "${APPLY}" != "true" ]]; then
    for id in "${DISABLED_DISTRIBUTIONS[@]}"; do
      echo "[dry-run] delete distribution ${id} once it is disabled and deployed"
    done
    return 0
  fi

  local deadline=$((NOW + CLOUDFRONT_WAIT_SECONDS)) status
  for id in "${DISABLED_DISTRIBUTIONS[@]}"; do
    while :; do
      status="$(read_aws aws cloudfront get-distribution --id "${id}" --query 'Distribution.Status' --output text)"
      if [[ -z "${status}" ]]; then
        echo "delete distribution ${id}: already gone"
        continue 2
      fi
      [[ "${status}" == "Deployed" ]] && break
      if (($(date +%s) >= deadline)); then
        warn "distribution ${id} is still ${status}; the next sweep deletes it"
        PENDING=$((PENDING + 1))
        continue 2
      fi
      sleep 30
    done
    etag="$(read_aws aws cloudfront get-distribution --id "${id}" --query 'ETag' --output text)"
    [[ -z "${etag}" ]] && continue
    try "delete distribution ${id}" aws cloudfront delete-distribution --id "${id}" --if-match "${etag}" || true
  done
}

# CloudFront functions and origin access controls can't be tagged, so they are matched by name.
# Deleting one that a distribution still uses fails, which protects a live run.
sweep_cloudfront_untaggable() {
  log "CloudFront functions and origin access controls"
  local name created etag
  while IFS='|' read -r name created; do
    [[ -z "${name}" ]] && continue
    name_eligible "${name}" "$(iso_to_epoch "${created}")" || continue
    etag="$(read_aws aws cloudfront describe-function --name "${name}" --query 'ETag' --output text)"
    [[ -z "${etag}" ]] && continue
    try "delete CloudFront function ${name}" aws cloudfront delete-function --name "${name}" --if-match "${etag}" || true
  done < <(read_aws aws cloudfront list-functions --output json \
    | jq -r --arg p "${NAME_PREFIX}" '(.FunctionList.Items // [])
      | map(select(.Name | startswith($p))) | unique_by(.Name)[]
      | [.Name, .FunctionMetadata.CreatedTime] | join("|")')

  # Origin access controls have neither tags nor a creation time, like Route53 records.
  local id
  while IFS='|' read -r id name; do
    [[ -z "${id}" ]] && continue
    if [[ "${ORPHANS}" != "true" ]] && [[ -z "${RUN_ID}" || "${name}" != *"${RUN_ID}"* ]]; then
      continue
    fi
    etag="$(read_aws aws cloudfront get-origin-access-control --id "${id}" --query 'ETag' --output text)"
    [[ -z "${etag}" ]] && continue
    try "delete origin access control ${name} (${id})" \
      aws cloudfront delete-origin-access-control --id "${id}" --if-match "${etag}" || true
  done < <(read_aws aws cloudfront list-origin-access-controls --output json \
    | jq -r --arg p "${NAME_PREFIX}" '(.OriginAccessControlList.Items // [])[]
      | select(.Name | startswith($p)) | [.Id, .Name] | join("|")')
}

# --- Regional services. ---

sweep_lambda() {
  local region="$1" arn
  log "Lambda functions (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    try "delete function ${arn##*:}" aws lambda delete-function --region "${region}" --function-name "${arn}" || true
  done < <(tagged "${region}" "lambda:function")
}

sweep_codebuild() {
  local region="$1" arn
  log "CodeBuild projects (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    try "delete project ${arn##*/}" aws codebuild delete-project --region "${region}" --name "${arn##*/}" || true
  done < <(tagged "${region}" "codebuild:project")
}

sweep_cognito() {
  local region="$1" arn pool desc domain custom_domain protection
  log "Cognito user pools (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    pool="${arn##*/}"
    desc="$(read_aws aws cognito-idp describe-user-pool --region "${region}" --user-pool-id "${pool}" --output json)"
    [[ -z "${desc}" ]] && continue
    domain="$(jq -r '.UserPool.Domain // empty' <<<"${desc}")"
    custom_domain="$(jq -r '.UserPool.CustomDomain // empty' <<<"${desc}")"
    protection="$(jq -r '.UserPool.DeletionProtection // "INACTIVE"' <<<"${desc}")"
    local domains=()
    [[ -n "${domain}" ]] && domains+=("${domain}")
    [[ -n "${custom_domain}" ]] && domains+=("${custom_domain}")
    for d in "${domains[@]}"; do
      try "delete user pool domain ${d}" \
        aws cognito-idp delete-user-pool-domain --region "${region}" --user-pool-id "${pool}" --domain "${d}" || true
    done
    if [[ "${protection}" == "ACTIVE" ]]; then
      # update-user-pool resets every setting it isn't given, which doesn't matter for a pool about to be deleted.
      try "turn off deletion protection of user pool ${pool}" \
        aws cognito-idp update-user-pool --region "${region}" --user-pool-id "${pool}" --deletion-protection INACTIVE || true
    fi
    try "delete user pool ${pool}" aws cognito-idp delete-user-pool --region "${region}" --user-pool-id "${pool}" || true
  done < <(tagged "${region}" "cognito-idp:userpool")
}

sweep_dynamodb() {
  local region="$1" arn table protection
  log "DynamoDB tables (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    table="${arn##*/}"
    protection="$(read_aws aws dynamodb describe-table --region "${region}" --table-name "${table}" \
      --query 'Table.DeletionProtectionEnabled' --output text)"
    [[ -z "${protection}" ]] && continue
    if [[ "${protection}" == "True" ]]; then
      try "turn off deletion protection of table ${table}" \
        aws dynamodb update-table --region "${region}" --table-name "${table}" --no-deletion-protection-enabled || true
    fi
    try "delete table ${table}" aws dynamodb delete-table --region "${region}" --table-name "${table}" || true
  done < <(tagged "${region}" "dynamodb:table")
}

# empty_bucket deletes every object version and delete marker, 1000 at a time.
empty_bucket() {
  local bucket="$1" region="$2" page file count
  file="$(mktemp)"
  while :; do
    page="$(read_aws aws s3api list-object-versions --region "${region}" --bucket "${bucket}" --max-items 1000 --output json)"
    [[ -z "${page}" ]] && break
    jq '{Objects: ([(.Versions // [])[], (.DeleteMarkers // [])[]] | map({Key, VersionId}) | .[0:1000]), Quiet: true}' \
      <<<"${page}" >"${file}"
    count="$(jq '.Objects | length' "${file}")"
    ((count == 0)) && break
    try "delete ${count} object versions from ${bucket}" \
      aws s3api delete-objects --region "${region}" --bucket "${bucket}" --delete "file://${file}" || break
  done
  rm -f "${file}"
}

SWEPT_BUCKETS=" "
sweep_s3() {
  local region="$1" arn bucket bucket_region
  log "S3 buckets (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    bucket="${arn##*:}"
    [[ "${SWEPT_BUCKETS}" == *" ${bucket} "* ]] && continue
    SWEPT_BUCKETS+="${bucket} "
    bucket_region="$(read_aws aws s3api get-bucket-location --bucket "${bucket}" --query 'LocationConstraint' --output text)"
    [[ -z "${bucket_region}" ]] && continue
    [[ "${bucket_region}" == "None" || "${bucket_region}" == "null" ]] && bucket_region="us-east-1"
    if [[ "${APPLY}" == "true" ]]; then
      empty_bucket "${bucket}" "${bucket_region}"
    else
      echo "[dry-run] empty bucket ${bucket}"
    fi
    try "delete bucket ${bucket}" aws s3api delete-bucket --region "${bucket_region}" --bucket "${bucket}" || true
  done < <(tagged "${region}" "s3")
}

sweep_acm() {
  local region="$1" arn
  log "ACM certificates (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    # A certificate still attached to a distribution that is disabling fails with ResourceInUse;
    # the next sweep deletes it.
    try "delete certificate ${arn##*/}" aws acm delete-certificate --region "${region}" --certificate-arn "${arn}" || true
  done < <(tagged "${region}" "acm:certificate")
}

sweep_logs() {
  local region="$1" arn name created
  log "CloudWatch log groups (${region})"
  while IFS='|' read -r arn _ _; do
    [[ -z "${arn}" ]] && continue
    name="${arn#*:log-group:}"
    name="${name%:\*}"
    try "delete log group ${name}" aws logs delete-log-group --region "${region}" --log-group-name "${name}" || true
  done < <(tagged "${region}" "logs:log-group")

  # Lambda and CodeBuild create their log groups themselves, untagged, if Terraform didn't create them first.
  local prefix
  for prefix in "/aws/lambda/${NAME_PREFIX}" "/aws/codebuild/${NAME_PREFIX}"; do
    while IFS='|' read -r name created; do
      [[ -z "${name}" ]] && continue
      name_eligible "${name}" "$((created / 1000))" || continue
      try "delete log group ${name}" aws logs delete-log-group --region "${region}" --log-group-name "${name}" || true
    done < <(read_aws aws logs describe-log-groups --region "${region}" --log-group-name-prefix "${prefix}" --output json \
      | jq -r '(.logGroups // [])[] | [.logGroupName, (.creationTime | tostring)] | join("|")')
  done
}

# --- Route53: records under the e2e domain (they can't be tagged). ---

sweep_route53() {
  if [[ -z "${DOMAIN}" ]]; then
    log "Route53 records: skipped (no --domain)"
    return 0
  fi
  local domain="${DOMAIN%.}"
  domain="${domain,,}"
  if [[ -z "${HOSTED_ZONE_ID}" ]]; then
    if [[ -z "${HOSTED_ZONE_NAME}" ]]; then
      warn "--domain needs --hosted-zone-name or --hosted-zone-id; skipping Route53"
      FAILURES=$((FAILURES + 1))
      return 0
    fi
    local zone="${HOSTED_ZONE_NAME%.}."
    HOSTED_ZONE_ID="$(read_aws aws route53 list-hosted-zones-by-name --dns-name "${zone}" --output json \
      | jq -r --arg z "${zone,,}" '[.HostedZones[] | select((.Name | ascii_downcase) == $z and (.Config.PrivateZone | not))][0].Id // empty')"
    HOSTED_ZONE_ID="${HOSTED_ZONE_ID##*/}"
    if [[ -z "${HOSTED_ZONE_ID}" ]]; then
      warn "public hosted zone ${zone} not found; skipping Route53"
      FAILURES=$((FAILURES + 1))
      return 0
    fi
  fi
  log "Route53 records under ${domain} (zone ${HOSTED_ZONE_ID})"
  if [[ -z "${RUN_ID}" && "${ORPHANS}" != "true" ]]; then
    echo "No --run-id and no --orphans: records have no tags or age, so none are swept."
    return 0
  fi

  local record name file
  file="$(mktemp)"
  while IFS= read -r record; do
    [[ -z "${record}" ]] && continue
    name="$(jq -r '.Name | ascii_downcase | rtrimstr(".")' <<<"${record}")"
    # Records of a run are <run-id>.<domain> and names below it (ACM validation records).
    if [[ "${ORPHANS}" != "true" && "${name}" != "${RUN_ID}.${domain}" && "${name}" != *".${RUN_ID}.${domain}" ]]; then
      continue
    fi
    jq '{Changes: [{Action: "DELETE", ResourceRecordSet: .}]}' <<<"${record}" >"${file}"
    try "delete $(jq -r '.Type' <<<"${record}") record ${name}" \
      aws route53 change-resource-record-sets --hosted-zone-id "${HOSTED_ZONE_ID}" --change-batch "file://${file}" || true
  done < <(read_aws aws route53 list-resource-record-sets --hosted-zone-id "${HOSTED_ZONE_ID}" --output json \
    | jq -c --arg d ".${domain}." '.ResourceRecordSets[]
      | select(.Type != "NS" and .Type != "SOA")
      | select(.Name | ascii_downcase | endswith($d))')
  rm -f "${file}"
}

# --- IAM (global): roles and policies under /arch-e2e/. The CI role and its boundary live under
# /arch-e2e-ci/, which this path prefix doesn't match. ---

iam_tag_values() {
  # Prints "RUN_ID|CREATED_AT|E2E_TAG" from a tags JSON document.
  jq -r --arg run "${RUN_ID_TAG}" --arg created "${CREATED_AT_TAG}" --arg key "${TAG_KEY}" '
    ((.Tags // []) | from_entries) as $tags
    | [($tags[$run] // ""), ($tags[$created] // ""), ($tags[$key] // "")] | join("|")'
}

sweep_iam() {
  log "IAM roles under ${IAM_PATH}"
  local role created run_id created_at e2e policy profile
  while IFS='|' read -r role created; do
    [[ -z "${role}" ]] && continue
    run_id="" created_at="" e2e=""
    IFS='|' read -r run_id created_at e2e < <(read_aws aws iam list-role-tags --role-name "${role}" --output json | iam_tag_values) || true
    [[ "${e2e:-}" == "${TAG_VALUE}" ]] || continue
    eligible "${run_id:-}" "${created_at:-$(iso_to_epoch "${created}")}" || continue
    while IFS= read -r policy; do
      [[ -z "${policy}" ]] && continue
      try "detach ${policy##*/} from role ${role}" aws iam detach-role-policy --role-name "${role}" --policy-arn "${policy}" || true
    done < <(read_aws aws iam list-attached-role-policies --role-name "${role}" --query 'AttachedPolicies[].PolicyArn' --output json | jq -r '.[]?')
    while IFS= read -r policy; do
      [[ -z "${policy}" ]] && continue
      try "delete inline policy ${policy} of role ${role}" aws iam delete-role-policy --role-name "${role}" --policy-name "${policy}" || true
    done < <(read_aws aws iam list-role-policies --role-name "${role}" --query 'PolicyNames' --output json | jq -r '.[]?')
    while IFS= read -r profile; do
      [[ -z "${profile}" ]] && continue
      try "remove role ${role} from instance profile ${profile}" \
        aws iam remove-role-from-instance-profile --role-name "${role}" --instance-profile-name "${profile}" || true
    done < <(read_aws aws iam list-instance-profiles-for-role --role-name "${role}" --query 'InstanceProfiles[].InstanceProfileName' --output json | jq -r '.[]?')
    try "delete role ${role}" aws iam delete-role --role-name "${role}" || true
  done < <(read_aws aws iam list-roles --path-prefix "${IAM_PATH}" --output json | jq -r '.Roles[] | [.RoleName, .CreateDate] | join("|")')

  log "IAM policies under ${IAM_PATH}"
  local arn entity version
  while IFS='|' read -r arn created; do
    [[ -z "${arn}" ]] && continue
    run_id="" created_at="" e2e=""
    IFS='|' read -r run_id created_at e2e < <(read_aws aws iam list-policy-tags --policy-arn "${arn}" --output json | iam_tag_values) || true
    [[ "${e2e:-}" == "${TAG_VALUE}" ]] || continue
    eligible "${run_id:-}" "${created_at:-$(iso_to_epoch "${created}")}" || continue
    while IFS= read -r entity; do
      [[ -z "${entity}" ]] && continue
      try "detach ${arn##*/} from role ${entity}" aws iam detach-role-policy --role-name "${entity}" --policy-arn "${arn}" || true
    done < <(read_aws aws iam list-entities-for-policy --policy-arn "${arn}" --query 'PolicyRoles[].RoleName' --output json | jq -r '.[]?')
    while IFS= read -r version; do
      [[ -z "${version}" ]] && continue
      try "delete version ${version} of ${arn##*/}" aws iam delete-policy-version --policy-arn "${arn}" --version-id "${version}" || true
    done < <(read_aws aws iam list-policy-versions --policy-arn "${arn}" --output json | jq -r '.Versions[]? | select(.IsDefaultVersion | not) | .VersionId')
    try "delete policy ${arn##*/}" aws iam delete-policy --policy-arn "${arn}" || true
  done < <(read_aws aws iam list-policies --scope Local --path-prefix "${IAM_PATH}" --output json | jq -r '.Policies[] | [.Arn, .CreateDate] | join("|")')
}

parse_args() {
  while (($# > 0)); do
    case "$1" in
      --apply) APPLY=true ;;
      --run-id)
        RUN_ID="${2:?--run-id needs a value}"
        shift
        ;;
      --older-than-hours)
        OLDER_THAN_HOURS="${2:?--older-than-hours needs a value}"
        shift
        ;;
      --region)
        REGION="${2:?--region needs a value}"
        shift
        ;;
      --domain)
        DOMAIN="${2:?--domain needs a value}"
        shift
        ;;
      --hosted-zone-name)
        HOSTED_ZONE_NAME="${2:?--hosted-zone-name needs a value}"
        shift
        ;;
      --hosted-zone-id)
        HOSTED_ZONE_ID="${2:?--hosted-zone-id needs a value}"
        shift
        ;;
      --orphans) ORPHANS=true ;;
      --cloudfront-wait)
        CLOUDFRONT_WAIT_SECONDS="${2:?--cloudfront-wait needs a value}"
        shift
        ;;
      -h | --help)
        show_help
        exit 0
        ;;
      *)
        echo "Error: unknown option: $1" >&2
        show_help >&2
        exit 2
        ;;
    esac
    shift
  done
  if [[ ! "${OLDER_THAN_HOURS}" =~ ^[0-9]+$ ]]; then
    echo "Error: --older-than-hours must be a whole number of hours" >&2
    exit 2
  fi
  if [[ ! "${CLOUDFRONT_WAIT_SECONDS}" =~ ^[0-9]+$ ]]; then
    echo "Error: --cloudfront-wait must be a whole number of seconds" >&2
    exit 2
  fi
  if [[ -z "${REGION}" ]]; then
    echo "Error: no region: pass --region or set AWS_REGION" >&2
    exit 2
  fi
  RUN_ID="${RUN_ID,,}"
  REGIONS=("${REGION}")
  [[ "${REGION}" != "${GLOBAL_REGION}" ]] && REGIONS+=("${GLOBAL_REGION}")
  return 0
}

main() {
  parse_args "$@"
  for tool in aws jq; do
    if ! command -v "${tool}" >/dev/null 2>&1; then
      echo "Error: ${tool} is required" >&2
      exit 2
    fi
  done

  local mode="dry run"
  [[ "${APPLY}" == "true" ]] && mode="apply"
  log "e2e sweep (${mode}): run id '${RUN_ID:-none}', older than ${OLDER_THAN_HOURS}h, regions ${REGIONS[*]}"
  read_aws aws sts get-caller-identity --query 'Arn' --output text

  # Dependency order: the distributions go first, since they hold the certificates, functions and
  # origin access controls; compute goes before its log groups; IAM goes last.
  sweep_cloudfront_distributions
  sweep_cloudfront_untaggable
  local region
  for region in "${REGIONS[@]}"; do
    sweep_lambda "${region}"
    sweep_codebuild "${region}"
    sweep_cognito "${region}"
    sweep_dynamodb "${region}"
    sweep_s3 "${region}"
    sweep_acm "${region}"
    sweep_logs "${region}"
  done
  sweep_route53
  sweep_iam

  log "Done: ${FAILURES} failed deletion(s), $(wc -l <"${READ_FAILURES_FILE}" | tr -d ' ') failed lookup(s), ${PENDING} distribution(s) left for the next sweep."
  ((FAILURES == 0)) && [[ ! -s "${READ_FAILURES_FILE}" ]]
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  main "${@}"
fi
