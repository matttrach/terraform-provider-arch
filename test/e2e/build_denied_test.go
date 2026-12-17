// Copyright matttrach 2026

package e2e

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/codebuild/types"
)

// deniedBeforeRunning reports whether CodeBuild refused build before it ran, as it does while
// IAM hasn't yet propagated the policy of a new project's role: the build's first phase that
// didn't succeed is SUBMITTED, QUEUED or PROVISIONING, with the status CLIENT_ERROR or the code
// ACCESS_DENIED. The bird example's start-site-build.sh starts another build after such a
// build, so the apply can leave some behind. Keep the two rules in sync. The function is in a
// file without the e2e tag, so the acceptance tier runs TestDeniedBeforeRunning.
func deniedBeforeRunning(build types.Build) bool {
	if build.BuildStatus == types.StatusTypeInProgress || build.BuildStatus == types.StatusTypeSucceeded {
		return false
	}
	for _, phase := range build.Phases {
		if phase.PhaseStatus == "" || phase.PhaseStatus == types.StatusTypeSucceeded {
			continue
		}
		switch phase.PhaseType {
		case types.BuildPhaseTypeSubmitted, types.BuildPhaseTypeQueued, types.BuildPhaseTypeProvisioning:
		default:
			return false
		}
		code := ""
		if len(phase.Contexts) > 0 {
			code = aws.ToString(phase.Contexts[0].StatusCode)
		}
		// CodeBuild reports CLIENT_ERROR as a phase status, which the SDK doesn't enumerate.
		return phase.PhaseStatus == "CLIENT_ERROR" || code == "ACCESS_DENIED"
	}
	return false
}

func TestDeniedBeforeRunning(t *testing.T) {
	succeeded := func(phase types.BuildPhaseType) types.BuildPhase {
		return types.BuildPhase{PhaseType: phase, PhaseStatus: types.StatusTypeSucceeded}
	}
	failed := func(phase types.BuildPhaseType, status types.StatusType, code string) types.BuildPhase {
		return types.BuildPhase{PhaseType: phase, PhaseStatus: status, Contexts: []types.PhaseContext{{
			StatusCode: aws.String(code),
			Message:    aws.String("Service role does not allow AWS CodeBuild to create Amazon CloudWatch Logs log streams"),
		}}}
	}
	completed := types.BuildPhase{PhaseType: types.BuildPhaseTypeCompleted}
	for name, tc := range map[string]struct {
		build types.Build
		want  bool
	}{
		"Denied while queued, as in the e2e run": {
			types.Build{BuildStatus: types.StatusTypeFailed, Phases: []types.BuildPhase{
				succeeded(types.BuildPhaseTypeSubmitted),
				failed(types.BuildPhaseTypeQueued, "CLIENT_ERROR", "ACCESS_DENIED"),
				completed,
			}},
			true,
		},
		"A client error while provisioning": {
			types.Build{BuildStatus: types.StatusTypeFailed, Phases: []types.BuildPhase{
				succeeded(types.BuildPhaseTypeSubmitted),
				succeeded(types.BuildPhaseTypeQueued),
				failed(types.BuildPhaseTypeProvisioning, "CLIENT_ERROR", "CLIENT_ERROR"),
				completed,
			}},
			true,
		},
		"Access denied with another status": {
			types.Build{BuildStatus: types.StatusTypeFault, Phases: []types.BuildPhase{
				failed(types.BuildPhaseTypeSubmitted, types.StatusTypeFault, "ACCESS_DENIED"),
				completed,
			}},
			true,
		},
		"A fault while provisioning": {
			types.Build{BuildStatus: types.StatusTypeFault, Phases: []types.BuildPhase{
				succeeded(types.BuildPhaseTypeSubmitted),
				succeeded(types.BuildPhaseTypeQueued),
				failed(types.BuildPhaseTypeProvisioning, types.StatusTypeFault, "BUILD_CONTAINER_UNABLE_TO_PULL_IMAGE"),
				completed,
			}},
			false,
		},
		"Access denied after it ran": {
			types.Build{BuildStatus: types.StatusTypeFailed, Phases: []types.BuildPhase{
				succeeded(types.BuildPhaseTypeSubmitted),
				succeeded(types.BuildPhaseTypeQueued),
				succeeded(types.BuildPhaseTypeProvisioning),
				failed(types.BuildPhaseTypeBuild, "CLIENT_ERROR", "ACCESS_DENIED"),
				completed,
			}},
			false,
		},
		"Succeeded": {
			types.Build{BuildStatus: types.StatusTypeSucceeded, Phases: []types.BuildPhase{
				succeeded(types.BuildPhaseTypeSubmitted),
				succeeded(types.BuildPhaseTypeBuild),
				completed,
			}},
			false,
		},
		"Still queued": {
			types.Build{BuildStatus: types.StatusTypeInProgress, Phases: []types.BuildPhase{
				succeeded(types.BuildPhaseTypeSubmitted),
				{PhaseType: types.BuildPhaseTypeQueued},
			}},
			false,
		},
		"Failed with no phases": {
			types.Build{BuildStatus: types.StatusTypeFailed},
			false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := deniedBeforeRunning(tc.build); got != tc.want {
				t.Errorf("Expected %t, got %t", tc.want, got)
			}
		})
	}
}
