// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/codebuild"
	"github.com/aws/aws-sdk-go-v2/service/codebuild/types"
	"github.com/gruntwork-io/terratest/modules/retry"
)

// secondTitle is the IPTC title of the second test JPEG, of the same species as the first. It
// sorts after testTitle, so the species' tile on the home page keeps showing the first photo.
const secondTitle = "Horned Lark in Wyoming"

// codeBuildPhases are the phases of a CodeBuild build, in the order it runs them.
var codeBuildPhases = []string{"SUBMITTED", "QUEUED", "PROVISIONING", "DOWNLOAD_SOURCE", "INSTALL", "PRE_BUILD", "BUILD", "POST_BUILD", "UPLOAD_ARTIFACTS", "FINALIZING", "COMPLETED"}

// testUploadDuringBuild uploads a second test JPEG, titled secondTitle, while the first upload's
// build is in or past the BUILD phase, where the buildspec lists the photos, so that build may
// have listed them before the second photo's record. It waits for a build that isn't in before
// to reach BUILD, then uploads through the signer as the uploader whose ID token is idToken. It
// checks the processor records the photo while that build is still running, so the processor's
// SiteBuild must wait for the build to end and start one more. It returns the second photo's
// image keys by variant, or nil if there is no record.
func testUploadDuringBuild(t *testing.T, region, project, table, uploadsURL, idToken string, before map[string]bool) map[string]string {
	t.Helper()
	ctx := context.Background()
	client := codeBuildClient(t, region)
	first, err := buildInPhase(t, client, project, before, "BUILD")
	if err != nil {
		t.Fatalf("Expected the first upload's build to reach the BUILD phase: %s", err)
	}
	t.Logf("Uploading the second photo while build %s is in phase %s", deref(first.Id), deref(first.CurrentPhase))

	status, body := postJSON(t, uploadsURL, idToken, `{"file_name":"horned-lark-wyoming.jpg","content_type":"image/jpeg"}`)
	if status != http.StatusOK {
		t.Fatalf("Expected the upload signer to answer 200, got %d: %s", status, body)
	}
	var form presignedPost
	if err := json.Unmarshal([]byte(body), &form); err != nil {
		t.Fatalf("Error decoding %q: %s", body, err)
	}
	status, body = postForm(t, form, testJPEGTitled(t, secondTitle))
	if status != http.StatusNoContent {
		t.Fatalf("Expected S3 to answer 204 to the second photo's upload, got %d: %s", status, body)
	}

	images := testProcessing(t, region, table, form.Fields["key"], secondTitle)
	if images == nil {
		return nil
	}
	got, err := client.BatchGetBuilds(ctx, &codebuild.BatchGetBuildsInput{Ids: []string{deref(first.Id)}})
	if err != nil {
		t.Fatalf("Error reading build %s: %s", deref(first.Id), err)
	}
	if len(got.Builds) != 1 || got.Builds[0].BuildStatus != types.StatusTypeInProgress {
		t.Errorf("Expected build %s to still be running when the second photo was recorded, so its processor waits for the build to end; the build ended first: %+v", deref(first.Id), got.Builds)
	}
	return images
}

// buildInPhase reads the project's builds every 2 seconds, for up to 10 minutes, until a build
// that isn't in before is in progress and in phase or a later one, and returns it. It fails at
// once if that build ends first.
func buildInPhase(t *testing.T, client *codebuild.Client, project string, before map[string]bool, phase string) (types.Build, error) {
	t.Helper()
	ctx := context.Background()
	want := slices.Index(codeBuildPhases, phase)
	var found types.Build
	_, err := retry.DoWithRetryE(t, "a build of "+project+" in phase "+phase, 300, 2*time.Second, func() (string, error) {
		listed, err := client.ListBuildsForProject(ctx, &codebuild.ListBuildsForProjectInput{ProjectName: &project})
		if err != nil {
			return "", err
		}
		var ids []string
		for _, id := range listed.Ids {
			if !before[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return "", fmt.Errorf("no build of %s since the upload yet", project)
		}
		got, err := client.BatchGetBuilds(ctx, &codebuild.BatchGetBuildsInput{Ids: ids})
		if err != nil {
			return "", err
		}
		for _, build := range got.Builds {
			if build.BuildStatus != types.StatusTypeInProgress {
				return "", retry.FatalError{Underlying: fmt.Errorf("build %s ended (%s) before the test saw it in phase %s", deref(build.Id), build.BuildStatus, phase)}
			}
			if slices.Index(codeBuildPhases, deref(build.CurrentPhase)) >= want {
				found = build
				return "", nil
			}
		}
		return "", fmt.Errorf("no build of %s in phase %s or later yet", project, phase)
	})
	return found, err
}

// testSecondPhoto checks the follow-up build published the second photo, whose image keys by
// variant are keys: the species page shows its medium image beside the first photo's, and its
// own page shows its full image, both with secondTitle as alt text.
func testSecondPhoto(t *testing.T, siteURL string, keys map[string]string) {
	t.Helper()
	siteURL = strings.TrimRight(siteURL, "/")
	// images/<species_slug>/<photo_id>-<variant>.webp
	photoID := strings.TrimSuffix(keys["full"][strings.LastIndex(keys["full"], "/")+1:], "-full.webp")
	pages := []struct {
		name, path, variant string
	}{
		{"species page", "/birds/horned-lark/", "medium"},
		{"photo page", "/birds/horned-lark/" + photoID + "/", "full"},
	}
	for _, p := range pages {
		t.Run(p.name, func(t *testing.T) {
			want := fmt.Sprintf(`src="/%s"`, keys[p.variant])
			getUntil(t, siteURL+p.path, func(resp *http.Response, body []byte) error {
				if resp.StatusCode != http.StatusOK {
					return fmt.Errorf("got status %d", resp.StatusCode)
				}
				if !strings.Contains(string(body), want) {
					return fmt.Errorf("expected the page to contain %s", want)
				}
				if !strings.Contains(string(body), `alt="`+secondTitle+`"`) {
					return fmt.Errorf("expected the image's alt text to be the title %q", secondTitle)
				}
				return nil
			})
		})
	}
}
