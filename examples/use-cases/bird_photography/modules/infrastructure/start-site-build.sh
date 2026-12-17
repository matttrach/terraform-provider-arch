#!/usr/bin/env bash
# Starts a build of the site's CodeBuild project and waits until it gets past provisioning, but not
# for the build itself. Run by terraform_data.site_build with PROJECT and REGION set.
#
# Right after the apply creates the project's role and its inline policy, IAM may not have
# propagated the policy yet, and CodeBuild fails the build while queued with CLIENT_ERROR
# ACCESS_DENIED (it can't create the log stream). Such a build never ran, so this starts another,
# backing off, for up to three minutes. A build still queued at the end, behind another build of
# the project, is left to run. Any other failure before the build runs fails the apply. The e2e
# test's deniedBeforeRunning (test/e2e/build_denied_test.go) leaves out the builds this retries
# after; keep the two rules in sync.
set -euo pipefail

: "${PROJECT:?PROJECT must be set}"
: "${REGION:?REGION must be set}"
export AWS_PAGER=""

deadline=$((SECONDS + 180))
delay=5
# The first phase that didn't succeed, with its first context's code and message.
failed_phase="builds[0].phases[?phaseStatus && phaseStatus != 'SUCCEEDED'] | [0].[phaseType, phaseStatus, contexts[0].statusCode, contexts[0].message]"

while true; do
  id=$(aws codebuild start-build --project-name "$PROJECT" --region "$REGION" --output text --query build.id)
  echo "Started build $id"

  # Waits while the build is queued or provisioning.
  while true; do
    read -r status phase <<<"$(aws codebuild batch-get-builds --ids "$id" --region "$REGION" --output text \
      --query 'builds[0].[buildStatus, currentPhase]')"
    if [[ $status != IN_PROGRESS ]]; then
      break
    fi
    case $phase in
      SUBMITTED | QUEUED | PROVISIONING) ;;
      *)
        echo "Build $id is running ($phase)"
        exit 0
        ;;
    esac
    if ((SECONDS >= deadline)); then
      echo "Build $id is still $phase, probably behind another build; not waiting for it"
      exit 0
    fi
    sleep 5
  done

  # The build ended. It only failed to get going if it failed before it ran.
  read -r type phase_status code message <<<"$(aws codebuild batch-get-builds --ids "$id" --region "$REGION" \
    --output text --query "$failed_phase")"
  case $type in
    SUBMITTED | QUEUED | PROVISIONING) ;;
    *)
      echo "Build $id ran and ended $status"
      exit 0
      ;;
  esac
  reason="$type $phase_status: $code: $message"
  if [[ $phase_status != CLIENT_ERROR && $code != ACCESS_DENIED ]]; then
    echo "Build $id of $PROJECT failed before it ran ($reason)" >&2
    exit 1
  fi
  if ((SECONDS + delay >= deadline)); then
    echo "Build $id of $PROJECT failed before it ran ($reason), and so did every retry for three minutes" >&2
    exit 1
  fi
  echo "Build $id failed before it ran ($reason), probably because the role's policy hasn't propagated yet; retrying in ${delay}s"
  sleep "$delay"
  delay=$((delay * 2 > 30 ? 30 : delay * 2))
done
