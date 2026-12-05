// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/codebuild"
	"github.com/aws/aws-sdk-go-v2/service/codebuild/types"
	"github.com/gruntwork-io/terratest/modules/retry"
)

// testBuild checks that processing the upload started exactly one build of the site's CodeBuild
// project, and that it succeeded. The build runs the generated Catalog program and fails unless
// it lists a photo, so success means the build read the uploaded photo's record. The processor
// starts it after recording the photo, so it reads
// the project's builds with the test's AWS credentials, retrying until there is one and every
// build has finished.
func testBuild(t *testing.T, region, project string) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		t.Fatalf("Error loading the AWS configuration: %s", err)
	}
	client := codebuild.NewFromConfig(cfg)
	var builds []types.Build
	_, err = retry.DoWithRetryE(t, "builds of "+project, 60, 10*time.Second, func() (string, error) {
		listed, err := client.ListBuildsForProject(ctx, &codebuild.ListBuildsForProjectInput{ProjectName: &project})
		if err != nil {
			return "", err
		}
		if len(listed.Ids) == 0 {
			return "", fmt.Errorf("no build of %s yet", project)
		}
		got, err := client.BatchGetBuilds(ctx, &codebuild.BatchGetBuildsInput{Ids: listed.Ids})
		if err != nil {
			return "", err
		}
		for _, build := range got.Builds {
			if build.BuildStatus == types.StatusTypeInProgress {
				return "", fmt.Errorf("build %s is in progress, in phase %s", deref(build.Id), deref(build.CurrentPhase))
			}
		}
		builds = got.Builds
		return "", nil
	})
	if err != nil {
		t.Fatalf("Expected a finished build of %s: %s", project, err)
	}
	if len(builds) != 1 {
		ids := make([]string, 0, len(builds))
		for _, build := range builds {
			ids = append(ids, deref(build.Id))
		}
		t.Errorf("Expected exactly one build of %s, got %d: %s", project, len(builds), strings.Join(ids, ", "))
	}
	for _, build := range builds {
		if build.BuildStatus != types.StatusTypeSucceeded {
			t.Errorf("Expected build %s to succeed, got %s: %s", deref(build.Id), build.BuildStatus, failedPhases(build))
		}
	}
}

// failedPhases describes the phases of build that didn't succeed, with their messages.
func failedPhases(build types.Build) string {
	var failed []string
	for _, phase := range build.Phases {
		if phase.PhaseStatus == "" || phase.PhaseStatus == types.StatusTypeSucceeded {
			continue
		}
		messages := make([]string, 0, len(phase.Contexts))
		for _, c := range phase.Contexts {
			messages = append(messages, deref(c.StatusCode)+" "+deref(c.Message))
		}
		failed = append(failed, string(phase.PhaseType)+" "+string(phase.PhaseStatus)+" ("+strings.Join(messages, "; ")+")")
	}
	if len(failed) == 0 {
		return "no failed phase"
	}
	return strings.Join(failed, ", ")
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
