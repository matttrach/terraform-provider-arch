// Copyright matttrach 2026

package site

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// photos is a ListPhotos output, as the site's build writes it to photos.json: string maps, with
// the keywords as a JSON array and the sizes as decimal strings.
const photos = `{"photos": [
  {"photo_id": "p2", "title": "Song in flight", "species": "Sky Lark", "species_slug": "sky-lark",
   "keywords": "[\"lark\",\"song\"]", "full_key": "images/p2/full.webp", "full_width": "1600",
   "full_height": "1200", "thumb_key": "images/p2/thumb.webp", "thumb_width": "320", "thumb_height": "240"},
  {"photo_id": "p1", "title": "A lark at dawn", "description": "On a fence post.", "species": "Sky Lark",
   "species_slug": "sky-lark", "keywords": "[\"lark\"]", "full_key": "images/p1/full.webp",
   "full_width": "1600", "full_height": "1067", "thumb_key": "images/p1/thumb.webp",
   "thumb_width": "320", "thumb_height": "213"}
]}`

// render prints what a site's pages and endpoints would, from the galleryPresenter object.
const render = `
import { galleryPresenter } from %q;
const paths = galleryPresenter.photoPages();
const sitemap = await galleryPresenter.sitemapXml().text();
const robots = await galleryPresenter.robotsTxt().text();
console.log(JSON.stringify({ paths, species: galleryPresenter.speciesPages(), home: galleryPresenter.home(), sitemap, robots }));
`

// TestPresenterSite applies the presenter_site use-case to an empty target, checks the generated
// presenter and its spec, runs the presenter with Node against a photos.json as a site's build
// would, then removes the source and checks the fromSource helper and the galleryPresenter object
// are removed.
func TestPresenterSite(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "presenter_site"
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
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path": targetDir,
		"with_source": true,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	presenterFile := filepath.Join(targetDir, "presenters", "GalleryPresenter.ts")
	specFile := filepath.Join(targetDir, "presenters", "GalleryPresenter.spec.ts")

	// 1. The presenter has a method per view, and with a source, fromSource and the
	// galleryPresenter object; its spec describes it.
	src := read(t, presenterFile)
	for _, want := range []string{
		"export class GalleryPresenter",
		"static fromSource(",
		"export const galleryPresenter",
		"home()",
		"speciesPages()",
		"photoPages()",
		"sitemapXml()",
		"robotsTxt()",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", presenterFile, want, src)
		}
	}
	if spec := read(t, specFile); !strings.Contains(spec, `describe("GalleryPresenter"`) {
		t.Errorf("Expected %s to describe GalleryPresenter, got:\n%s", specFile, spec)
	}

	// 2. The presenter owns the class, the object and the spec.
	fragments := terraform.OutputList(t, terraformOptions, "fragments")
	for _, want := range []string{
		"presenters/GalleryPresenter.ts#GalleryPresenter",
		"presenters/GalleryPresenter.ts#galleryPresenter",
		"presenters/GalleryPresenter.spec.ts#GalleryPresenter",
	} {
		if !slices.Contains(fragments, want) {
			t.Errorf("Expected fragments to contain %q, got %v", want, fragments)
		}
	}

	// 3. The generated target passes its own suite, which includes the presenter's spec.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 4. Node runs the presenter as a site's build would: from a directory holding photos.json,
	// with SITE_URL set.
	checkRender(t, testDir, presenterFile)

	// 5. A record missing a required value, or with one that doesn't parse, fails the build,
	// naming the record and the values.
	checkInvalid(t, testDir, presenterFile)

	// 6. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 7. Without a source the presenter keeps its views but loses fromSource and the object, and
	// stops owning the object.
	terraformOptions.Vars["with_source"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without a source: %s", useCase, err)
	}
	src = read(t, presenterFile)
	if strings.Contains(src, "fromSource") || strings.Contains(src, "galleryPresenter") || !strings.Contains(src, "photoPages()") {
		t.Errorf("Expected %s to have its views and no fromSource or galleryPresenter, got:\n%s", presenterFile, src)
	}
	fragments = terraform.OutputList(t, terraformOptions, "fragments")
	if slices.Contains(fragments, "presenters/GalleryPresenter.ts#galleryPresenter") {
		t.Errorf("Expected fragments without the galleryPresenter object, got %v", fragments)
	}
	out, err = util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed without a source: %s\n%s", err, out)
	}
	util.AssertEmptyPlan(t, terraformOptions)

	// 8. Destroy leaves the target empty.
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

// rendered is what the render script prints.
type rendered struct {
	Paths []struct {
		Params map[string]string `json:"params"`
		Props  struct {
			Title       string  `json:"title"`
			Canonical   string  `json:"canonical"`
			ImageSrc    string  `json:"imageSrc"`
			ImageWidth  float64 `json:"imageWidth"`
			ImageHeight float64 `json:"imageHeight"`
			Keywords    string  `json:"keywords"`
			JSONLD      string  `json:"jsonLd"`
		} `json:"props"`
	} `json:"paths"`
	Species []struct {
		Params map[string]string `json:"params"`
		Props  struct {
			Title string `json:"title"`
			Items []struct {
				Href  string `json:"href"`
				Label string `json:"label"`
			} `json:"items"`
		} `json:"props"`
	} `json:"species"`
	Home struct {
		Canonical string `json:"canonical"`
	} `json:"home"`
	Sitemap string `json:"sitemap"`
	Robots  string `json:"robots"`
}

// checkRender writes photos.json to a build directory beside the target, imports the presenter
// from there with Node, and checks what the views return.
func checkRender(t *testing.T, testDir, presenterFile string) {
	t.Helper()
	buildDir := filepath.Join(testDir, "build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("Error creating %s: %s", buildDir, err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "photos.json"), []byte(photos), 0o600); err != nil {
		t.Fatalf("Error writing photos.json: %s", err)
	}
	script := fmt.Sprintf(render, presenterFile)
	cmd := exec.Command("node", "--input-type=module", "-e", script)
	cmd.Dir = buildDir
	cmd.Env = append(os.Environ(), "SITE_URL=https://birds.example/")
	raw, err := cmd.Output()
	if err != nil {
		var stderr string
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		t.Fatalf("Error running the presenter with node: %s\n%s", err, stderr)
	}
	var got rendered
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Error decoding the presenter's views %q: %s", raw, err)
	}

	// Sorted by title, with route params, numbers and joined keywords.
	if len(got.Paths) != 2 || got.Paths[0].Params["photo"] != "p1" || got.Paths[1].Params["photo"] != "p2" {
		t.Fatalf("Expected the photo pages p1 then p2, got %+v", got.Paths)
	}
	p1 := got.Paths[0]
	if p1.Params["species"] != "sky-lark" || p1.Props.Title != "A lark at dawn" ||
		p1.Props.Canonical != "https://birds.example/birds/sky-lark/p1/" || p1.Props.ImageSrc != "/images/p1/full.webp" ||
		p1.Props.ImageWidth != 1600 || p1.Props.ImageHeight != 1067 || p1.Props.Keywords != "lark" {
		t.Errorf("Unexpected photo page p1: %+v", p1)
	}
	if got.Paths[1].Props.Keywords != "lark, song" {
		t.Errorf("Expected p2's keywords %q, got %q", "lark, song", got.Paths[1].Props.Keywords)
	}

	// The structured data is an ImageObject with the caption falling back to the title.
	for i, want := range []string{"On a fence post.", "Song in flight"} {
		var ld map[string]any
		if err := json.Unmarshal([]byte(got.Paths[i].Props.JSONLD), &ld); err != nil {
			t.Fatalf("Error decoding the JSON-LD %q: %s", got.Paths[i].Props.JSONLD, err)
		}
		if ld["@context"] != "https://schema.org" || ld["@type"] != "ImageObject" || ld["caption"] != want {
			t.Errorf("Unexpected JSON-LD for photo %d: %v", i, ld)
		}
	}

	// One species page holding both photos in title order.
	if len(got.Species) != 1 || got.Species[0].Params["species"] != "sky-lark" || got.Species[0].Props.Title != "Sky Lark" ||
		len(got.Species[0].Props.Items) != 2 || got.Species[0].Props.Items[0].Href != "/birds/sky-lark/p1/" {
		t.Errorf("Unexpected species pages: %+v", got.Species)
	}
	if got.Home.Canonical != "https://birds.example/" {
		t.Errorf("Expected the home canonical https://birds.example/, got %q", got.Home.Canonical)
	}

	// The sitemap lists the home page, the species page and the photo pages with their images;
	// robots.txt points at it.
	for _, want := range []string{
		"<loc>https://birds.example/</loc>",
		"<loc>https://birds.example/birds/sky-lark/</loc>",
		"<loc>https://birds.example/birds/sky-lark/p1/</loc>",
		"<image:loc>https://birds.example/images/p1/full.webp</image:loc>",
	} {
		if !strings.Contains(got.Sitemap, want) {
			t.Errorf("Expected the sitemap to contain %q, got:\n%s", want, got.Sitemap)
		}
	}
	if !strings.Contains(got.Robots, "Sitemap: https://birds.example/sitemap.xml") {
		t.Errorf("Expected robots.txt to name the sitemap, got:\n%s", got.Robots)
	}
}

// invalidPhotos is a ListPhotos output whose second record has no species and a full_width
// that isn't a number.
const invalidPhotos = `{"photos": [
  {"photo_id": "p1", "title": "A lark at dawn", "species": "Sky Lark", "species_slug": "sky-lark",
   "keywords": "[\"lark\"]", "full_key": "images/p1/full.webp", "full_width": "1600", "full_height": "1067",
   "thumb_key": "images/p1/thumb.webp", "thumb_width": "320", "thumb_height": "213"},
  {"photo_id": "p2", "title": "Song in flight", "species_slug": "sky-lark",
   "keywords": "[\"lark\"]", "full_key": "images/p2/full.webp", "full_width": "wide", "full_height": "1200",
   "thumb_key": "images/p2/thumb.webp", "thumb_width": "320", "thumb_height": "240"}
]}`

// checkInvalid runs the presenter, as checkRender does, over invalidPhotos, and checks that Node
// fails with the presenter's error.
func checkInvalid(t *testing.T, testDir, presenterFile string) {
	t.Helper()
	buildDir := filepath.Join(testDir, "invalid")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("Error creating %s: %s", buildDir, err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "photos.json"), []byte(invalidPhotos), 0o600); err != nil {
		t.Fatalf("Error writing photos.json: %s", err)
	}
	cmd := exec.Command("node", "--input-type=module", "-e", fmt.Sprintf(render, presenterFile))
	cmd.Dir = buildDir
	out, err := cmd.CombinedOutput()
	want := `GalleryPresenter: record "p2" is not a valid Photo: missing species; invalid full_width`
	if err == nil || !strings.Contains(string(out), want) {
		t.Errorf("Expected node to fail with %q, got err=%v:\n%s", want, err, out)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}
