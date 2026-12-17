// Copyright matttrach 2026

//go:build e2e

// Package e2e deploys the bird_photography use-case to the AWS test account and checks the
// running application. It needs AWS credentials and the E2E_* variables the e2e workflow sets
// (see docs/e2e-bootstrap.md), so it only builds with -tags e2e: `make teste2e`.
package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/random"
	"github.com/gruntwork-io/terratest/modules/retry"
	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

const (
	useCase = "bird_photography"
	// namePrefix and the tag keys must match .github/workflows/scripts/e2e-sweep.sh and the
	// permissions boundary in infra/bootstrap/policies/boundary.json.tftpl.
	namePrefix   = "arch-e2e-"
	tagKey       = "arch-e2e"
	runIDTag     = "arch-e2e-run-id"
	createdAtTag = "arch-e2e-created-at"
	defaultPath  = "/arch-e2e/"
)

// TestBirdPhotography applies the bird_photography use-case, which generates the application
// and deploys it, then checks the deployed application and destroys everything.
// Later milestones add their checks as subtests after "health".
func TestBirdPhotography(t *testing.T) {
	region := requireEnv(t, "AWS_REGION")
	boundary := requireEnv(t, "E2E_PERMISSIONS_BOUNDARY_ARN")
	iamPath := os.Getenv("E2E_IAM_PATH")
	if iamPath == "" {
		iamPath = defaultPath
	}
	id := runID()
	name := namePrefix + id
	signer := newUploader(t, id)

	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	if err := util.Setup(t, id, filepath.Join("test", "data")); err != nil {
		t.Fatalf("Error creating test data directories: %s", err)
	}

	// The variables go in a file rather than -var flags, so the workflow's destroy step can
	// reuse them when the test dies before destroying.
	varFile := filepath.Join(testDir, "terraform.tfvars.json")
	vars := map[string]interface{}{
		"target_path":          filepath.Join(testDir, "target"),
		"name":                 name,
		"aws_region":           region,
		"iam_path":             iamPath,
		"permissions_boundary": boundary,
		"tags": map[string]string{
			tagKey:       "true",
			runIDTag:     id,
			createdAtTag: strconv.FormatInt(time.Now().Unix(), 10),
		},
		"uploader": signer,
	}
	// With E2E_DOMAIN set, the site is served on <run id>.<E2E_DOMAIN>, with a certificate for it.
	domain := ""
	if e2eDomain := os.Getenv("E2E_DOMAIN"); e2eDomain != "" {
		domain = id + "." + e2eDomain
		vars["domain"] = domain
		vars["hosted_zone_name"] = requireEnv(t, "E2E_HOSTED_ZONE_NAME")
	}
	if err := writeJSON(varFile, vars); err != nil {
		t.Fatalf("Error writing %s: %s", varFile, err)
	}

	options := util.GetTerraformOptions(t, repoRoot, useCase, testDir, nil)
	options.VarFiles = []string{varFile}
	// IAM is eventually consistent: a role created in the same apply can't be assumed yet.
	options.RetryableTerraformErrors[".*cannot be assumed by Lambda.*"] = "IAM role not propagated yet."
	options.RetryableTerraformErrors[".*role defined for the function cannot be assumed.*"] = "IAM role not propagated yet."
	options.MaxRetries = 3
	options.TimeBetweenRetries = 15 * time.Second

	// util.TearDown deletes the state even when the destroy fails, which would orphan the
	// resources. Here the state is kept for the workflow's destroy step and the sweeper.
	defer func() {
		t.Log("Test complete, destroying...")
		if _, err := terraform.DestroyE(t, options); err != nil {
			t.Errorf("Error destroying %s, keeping %s for a retry: %s", useCase, testDir, err)
			return
		}
		if err := os.RemoveAll(testDir); err != nil {
			t.Logf("Failed to delete test data directory: %v", err)
		}
		_ = os.Remove(filepath.Join(options.TerraformDir, ".terraform.lock.hcl"))
	}()

	if _, err := terraform.InitAndApplyE(t, options); err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	functionURL, err := terraform.OutputE(t, options, "function_url")
	if err != nil {
		t.Fatalf("Error reading the function_url output: %s", err)
	}

	t.Run("health", func(t *testing.T) {
		assertStatus(t, strings.TrimRight(functionURL, "/")+"/health", http.StatusOK)
	})

	uploadsURL, err := terraform.OutputE(t, options, "uploads_url")
	if err != nil {
		t.Fatalf("Error reading the uploads_url output: %s", err)
	}
	clientID, err := terraform.OutputE(t, options, "user_pool_client_id")
	if err != nil {
		t.Fatalf("Error reading the user_pool_client_id output: %s", err)
	}
	table, err := terraform.OutputE(t, options, "photos_table")
	if err != nil {
		t.Fatalf("Error reading the photos_table output: %s", err)
	}
	imagesBucket, err := terraform.OutputE(t, options, "images_bucket")
	if err != nil {
		t.Fatalf("Error reading the images_bucket output: %s", err)
	}
	buildProject, err := terraform.OutputE(t, options, "build_project")
	if err != nil {
		t.Fatalf("Error reading the build_project output: %s", err)
	}
	siteURL, err := terraform.OutputE(t, options, "site_url")
	if err != nil {
		t.Fatalf("Error reading the site_url output: %s", err)
	}

	// The site's pages are then checked on the custom domain, over its certificate.
	t.Run("domain", func(t *testing.T) {
		if domain == "" {
			t.Skip("E2E_DOMAIN isn't set")
		}
		if want := "https://" + domain; siteURL != want {
			t.Errorf("Expected the site_url output to be %s, got %s", want, siteURL)
		}
	})

	userPoolID, err := terraform.OutputE(t, options, "user_pool_id")
	if err != nil {
		t.Fatalf("Error reading the user_pool_id output: %s", err)
	}
	uploadPageURL, err := terraform.OutputE(t, options, "upload_page_url")
	if err != nil {
		t.Fatalf("Error reading the upload_page_url output: %s", err)
	}

	// The apply started a build of the site, with no photos yet. Uploading waits for it: the
	// project runs one build at a time, so the processor couldn't start the upload's build while
	// it runs. Its builds are then left out of the upload's.
	var before map[string]bool
	t.Run("site build", func(t *testing.T) {
		before = testSiteBuild(t, region, buildProject)
		if t.Failed() {
			return
		}
		testEmptySite(t, siteURL, uploadPageURL, userPoolID, clientID, uploadsURL)
	})
	if before == nil {
		t.Fatal("The build started at apply didn't finish, so an upload's build can't be told apart")
	}

	t.Run("upload", func(t *testing.T) {
		t.Run("rejects a request without a token", func(t *testing.T) {
			status, body := postJSON(t, uploadsURL, "", `{"file_name":"horned-lark.jpg","content_type":"image/jpeg"}`)
			if status != http.StatusUnauthorized || !strings.Contains(body, `"kind":"unauthorized"`) {
				t.Errorf("Expected 401 unauthorized, got %d: %s", status, body)
			}
		})
		// The header names a key the user pool doesn't have, so the handler fetches the pool's
		// keys and then rejects the token.
		t.Run("rejects a forged token", func(t *testing.T) {
			forged := "eyJhbGciOiJSUzI1NiIsImtpZCI6ImZvcmdlZCJ9.e30.c2ln"
			status, body := postJSON(t, uploadsURL, forged, `{"file_name":"horned-lark.jpg","content_type":"image/jpeg"}`)
			if status != http.StatusUnauthorized {
				t.Errorf("Expected 401, got %d: %s", status, body)
			}
		})
		t.Run("refuses the password flow", func(t *testing.T) {
			testPasswordFlowRefused(t, region, clientID, signer)
		})
		testSigner(t, uploadsURL, signIn(t, region, userPoolID, clientID, signer))
	})

	// The uploader signs in on the upload page and uploads the JPEG from a browser, straight to
	// the originals bucket.
	uploaded := ""
	t.Run("upload page", func(t *testing.T) {
		uploaded = testUploadPage(t, uploadPageURL, signer)
	})

	// The originals bucket notifies the processor of the upload, which describes it from its
	// metadata, publishes its images and records it.
	var images map[string]string
	t.Run("processing", func(t *testing.T) {
		if uploaded == "" {
			t.Skip("Nothing was uploaded")
		}
		images = testProcessing(t, region, table, uploaded, testTitle)
	})

	// After recording the photo, the processor starts a build of the site. A second photo is
	// uploaded once that build has listed the photos, so the second photo's processor waits for
	// the build to end and starts one more: no photo is left unpublished.
	var second map[string]string
	t.Run("upload during a build", func(t *testing.T) {
		if images == nil {
			t.Skip("Nothing was processed")
		}
		second = testUploadDuringBuild(t, region, buildProject, table, uploadsURL, signIn(t, region, userPoolID, clientID, signer), before)
	})

	t.Run("images", func(t *testing.T) {
		if images == nil {
			t.Skip("Nothing was processed")
		}
		testImages(t, region, imagesBucket, images)
	})

	// The two uploads make exactly two builds, the second after the first.
	built := false
	t.Run("build", func(t *testing.T) {
		if second == nil {
			t.Skip("The second photo wasn't processed")
		}
		testBuild(t, region, buildProject, before, 2)
		built = !t.Failed()
	})

	// The builds published the site's pages, which CloudFront serves with the images.
	t.Run("site", func(t *testing.T) {
		if !built {
			t.Skip("The site wasn't built")
		}
		testSite(t, siteURL, images)
		t.Run("second photo", func(t *testing.T) {
			testSecondPhoto(t, siteURL, second)
		})
	})

	// Later milestones add their checks here.

	t.Run("idempotent", func(t *testing.T) {
		util.AssertEmptyPlan(t, options)
	})
}

// runID is E2E_RUN_ID in CI. Locally it is a random id, prefixed so the sweeper and the AWS
// console tell local runs apart. It is lowercase, since it ends up in S3 bucket names.
func runID() string {
	if id := os.Getenv("E2E_RUN_ID"); id != "" {
		return strings.ToLower(id)
	}
	return "local-" + strings.ToLower(random.UniqueId())
}

func requireEnv(t *testing.T, key string) string {
	t.Helper()
	value := os.Getenv(key)
	if value == "" {
		t.Fatalf("%s must be set; see docs/e2e-bootstrap.md", key)
	}
	return value
}

func writeJSON(path string, value interface{}) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0600)
}

// assertStatus GETs url until it answers with want. A new function URL can answer 403 or
// fail DNS for a little while after it is created.
func assertStatus(t *testing.T, url string, want int) {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second}
	_, err := retry.DoWithRetryE(t, "GET "+url, 30, 10*time.Second, func() (string, error) {
		resp, err := client.Get(url)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode != want {
			return "", fmt.Errorf("got status %d, want %d: %s", resp.StatusCode, want, body)
		}
		return string(body), nil
	})
	if err != nil {
		t.Errorf("GET %s: %s", url, err)
	}
}
