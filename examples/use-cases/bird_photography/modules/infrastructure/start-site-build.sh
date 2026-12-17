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
#
# currentPhase alone can't tell whether the build ran: CodeBuild reports a build it refused while
# queued as IN_PROGRESS in COMPLETED for a moment before it reports it FAILED. So this decides from
# the phases first, and only treats the build as running once it's in progress in a phase after
# provisioning and before finalizing.
set -euo pipefail

: "${PROJECT:?PROJECT must be set}"
: "${REGION:?REGION must be set}"
export AWS_PAGER=""

deadline=$((SECONDS + 180))
delay=5
# The build's status and current phase, then the first phase that didn't succeed, with its first
# context's code and message (all None while every phase so far succeeded).
failed="phases[?phaseStatus && phaseStatus != 'SUCCEEDED'] | [0]"
state="builds[0].[buildStatus, currentPhase, $failed.phaseType, $failed.phaseStatus, $failed.contexts[0].statusCode, $failed.contexts[0].message]"

while true; do
  id=$(aws codebuild start-build --project-name "$PROJECT" --region "$REGION" --output text --query build.id)
  echo "Started build $id"

  # Waits while the build is queued, provisioning or ending without a failed phase yet.
  while true; do
    read -r status phase type phase_status code message <<<"$(aws codebuild batch-get-builds --ids "$id" \
      --region "$REGION" --output text --query "$state")"
    case $type in
      # It failed before it ran; whether to retry is decided below.
      SUBMITTED | QUEUED | PROVISIONING) break ;;
      None) ;;
      *)
        echo "Build $id ran and failed in $type ($phase_status)"
        exit 0
        ;;
    esac
    case $status in
      SUCCEEDED)
        echo "Build $id succeeded"
        exit 0
        ;;
      IN_PROGRESS) ;;
      *)
        echo "Build $id of $PROJECT ended $status in $phase without a failed phase" >&2
        exit 1
        ;;
    esac
    case $phase in
      SUBMITTED | QUEUED | PROVISIONING | FINALIZING | COMPLETED) ;;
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
