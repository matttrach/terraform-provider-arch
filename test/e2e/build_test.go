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

// testSiteBuild checks the build terraform_data.site_build started at apply, before any photo:
// it waits for the project's builds to finish, then checks there is exactly one and that it
// succeeded, so the site and its upload page are published with no photos. Builds CodeBuild
// refused before they ran, while IAM propagated the role's policy, are left out, since
// start-site-build.sh started another after each (see deniedBeforeRunning). It returns the IDs
// of all the builds so far, which testBuild leaves out.
func testSiteBuild(t *testing.T, region, project string) map[string]bool {
	t.Helper()
	// The build installs the site's packages and builds it, which takes a few minutes; the
	// project's build_timeout is 10.
	builds, err := finishedBuilds(t, region, project, 90)
	if err != nil {
		t.Fatalf("Expected the build started at apply to finish within 15 minutes: %s", err)
	}
	ran := make([]types.Build, 0, len(builds))
	for _, build := range builds {
		if deniedBeforeRunning(build) {
			t.Logf("Leaving out build %s, which CodeBuild refused before it ran: %s", deref(build.Id), failedPhases(build))
			continue
		}
		ran = append(ran, build)
	}
	checkOneSucceeded(t, project, ran)
	ids := make(map[string]bool, len(builds))
	for _, build := range builds {
		ids[deref(build.Id)] = true
	}
	return ids
}

// testBuild checks that processing the upload started exactly one more build of the site's
// CodeBuild project than the builds in before, and that it succeeded. The build lists the photos
// with the generated Catalog program, builds the site from them and publishes it. The processor
// starts it after recording the photo, so testBuild waits until there is a new build and every
// build has finished.
func testBuild(t *testing.T, region, project string, before map[string]bool) {
	t.Helper()
	builds, err := finishedBuilds(t, region, project, 60, func(builds []types.Build) error {
		if len(newBuilds(builds, before)) == 0 {
			return fmt.Errorf("no build of %s since the upload yet", project)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Expected a finished build of %s since the upload: %s", project, err)
	}
	checkOneSucceeded(t, project, newBuilds(builds, before))
}

// finishedBuilds reads the project's builds with the test's AWS credentials every 10 seconds,
// up to tries times, until there is at least one, none is in progress, and every ready check
// accepts them.
func finishedBuilds(t *testing.T, region, project string, tries int, ready ...func([]types.Build) error) ([]types.Build, error) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		t.Fatalf("Error loading the AWS configuration: %s", err)
	}
	client := codebuild.NewFromConfig(cfg)
	var builds []types.Build
	_, err = retry.DoWithRetryE(t, "builds of "+project, tries, 10*time.Second, func() (string, error) {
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
		for _, check := range ready {
			if err := check(got.Builds); err != nil {
				return "", err
			}
		}
		builds = got.Builds
		return "", nil
	})
	return builds, err
}

// newBuilds returns the builds whose IDs aren't in before.
func newBuilds(builds []types.Build, before map[string]bool) []types.Build {
	var fresh []types.Build
	for _, build := range builds {
		if !before[deref(build.Id)] {
			fresh = append(fresh, build)
		}
	}
	return fresh
}

// checkOneSucceeded checks builds is exactly one build of project, and that it succeeded.
func checkOneSucceeded(t *testing.T, project string, builds []types.Build) {
	t.Helper()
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
