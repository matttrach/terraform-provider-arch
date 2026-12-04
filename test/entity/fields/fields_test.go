// Copyright matttrach 2026

package fields

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestEntityFields generates two entities with typed fields, one referencing the other, into a
// new project, then adds a field and checks the entity is regenerated in place.
func TestEntityFields(t *testing.T) {
	cases := []struct {
		language string
		ext      string
		// want are snippets each entity's file holds after the first apply.
		want map[string][]string
		// rating is the snippet the Photo file holds once the rating field is added.
		rating string
	}{
		{"go", "go", map[string][]string{
			"Photo": {"TakenAt time.Time `json:\"taken_at\"`", "Caption *string `json:\"caption,omitempty\"`", "func NewPhoto("},
			"Album": {"Photos []Photo `json:\"photos\"`", "Cover *Photo `json:\"cover,omitempty\"`", "func NewAlbum("},
		}, "Rating *int64 `json:\"rating,omitempty\"`"},
		{"typescript", "ts", map[string][]string{
			"Photo": {"takenAt: Date;", "caption?: string | undefined;", "toJSON()", "static fromJSON("},
			"Album": {"photos: Photo[];", "cover?: Photo | undefined;", `from "./Photo.ts"`},
		}, "rating?: number | undefined;"},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			entityFields(t, tc.language, tc.ext, tc.want, tc.rating)
		})
	}
}

func entityFields(t *testing.T, language string, ext string, want map[string][]string, rating string) {
	id := util.GetID()
	useCase := "entity_fields"
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	targetDir := filepath.Join(testDir, "target")

	err = util.Setup(t, id, "test/data")
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating test data directories: %s", err)
	}
	vars := map[string]interface{}{
		"target_path": targetDir,
		"language":    language,
		"with_rating": false,
	}
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, vars)
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. Each entity holds its fields.
	photo := filepath.Join(targetDir, "domain", "catalog", "Photo."+ext)
	for name, snippets := range want {
		assertContains(t, filepath.Join(targetDir, "domain", "catalog", name+"."+ext), snippets...)
	}
	assertNotContains(t, photo, rating)

	// 2. The project passes its own suite, which compiles (type checks) the entities.
	out, err := util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 3. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 4. Adding a field regenerates the entity in place.
	terraformOptions.Vars["with_rating"] = true
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s with a rating: %s", useCase, err)
	}
	assertContains(t, photo, rating)
	out, err = util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed after adding a field: %s\n%s", err, out)
	}
	util.AssertEmptyPlan(t, terraformOptions)

	// 5. Destroy leaves the target empty.
	_, err = terraform.DestroyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error destroying %s: %s", useCase, err)
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		t.Fatalf("Error reading %s: %s", targetDir, err)
	}
	for _, e := range entries {
		t.Errorf("Expected destroy to leave %s empty, found %s", targetDir, e.Name())
	}
}

func assertContains(t *testing.T, path string, snippets ...string) {
	t.Helper()
	content := read(t, path)
	for _, s := range snippets {
		if !strings.Contains(content, s) {
			t.Errorf("Expected %s to contain %q, got:\n%s", path, s, content)
		}
	}
}

func assertNotContains(t *testing.T, path string, snippet string) {
	t.Helper()
	if content := read(t, path); strings.Contains(content, snippet) {
		t.Errorf("Expected %s not to contain %q, got:\n%s", path, snippet, content)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	// Collapse whitespace, as gofmt aligns struct fields in columns, and normalize Windows line endings.
	return strings.Join(strings.Fields(string(b)), " ")
}
