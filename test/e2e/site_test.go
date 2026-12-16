// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/retry"
)

// testSite checks the pages the site's build published for the uploaded photo, through the
// site's CloudFront distribution: the species page shows the photo's medium image, the photo
// page its full image, and the images themselves are served as WebP. keys are the photo's image
// keys by variant. The build has finished, but its invalidation may still be in progress, so
// each page is retried until it has the image. Then testSEO checks the structured data, the
// sitemap, robots.txt and the search index.
func testSite(t *testing.T, siteURL string, keys map[string]string) {
	t.Helper()
	siteURL = strings.TrimRight(siteURL, "/")
	// images/<species_slug>/<photo_id>-<variant>.webp
	photoID := strings.TrimSuffix(keys["full"][strings.LastIndex(keys["full"], "/")+1:], "-full.webp")
	pages := []struct {
		name, path, variant string
	}{
		{"species page", "/birds/horned-lark/", "medium"},
		{"species page without a trailing slash", "/birds/horned-lark", "medium"},
		{"photo page", "/birds/horned-lark/" + photoID + "/", "full"},
		{"home page", "/", "thumb"},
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
				if !strings.Contains(string(body), `alt="`+testTitle+`"`) {
					return fmt.Errorf("expected the image's alt text to be the title %q", testTitle)
				}
				return nil
			})
		})
	}
	for _, v := range testVariants {
		t.Run(v.name+" image", func(t *testing.T) {
			getUntil(t, siteURL+"/"+keys[v.name], func(resp *http.Response, body []byte) error {
				if resp.StatusCode != http.StatusOK {
					return fmt.Errorf("got status %d", resp.StatusCode)
				}
				if got := resp.Header.Get("Content-Type"); got != "image/webp" {
					return fmt.Errorf("expected Content-Type image/webp, got %q", got)
				}
				if _, _, _, err := webpInfo(body); err != nil {
					return fmt.Errorf("expected a WebP: %w", err)
				}
				return nil
			})
		})
	}
	testSEO(t, siteURL, "/birds/horned-lark/"+photoID+"/", keys)
}

// testSEO checks what search engines and the search bar find: the photo page's ImageObject
// structured data, the sitemap listing the photo page and its image, robots.txt pointing to the
// sitemap, and the Pagefind index finding the photo page for "lark". photoPath is the photo
// page's path.
func testSEO(t *testing.T, siteURL, photoPath string, keys map[string]string) {
	t.Helper()
	photoURL := siteURL + photoPath
	t.Run("structured data", func(t *testing.T) {
		getUntil(t, photoURL, func(resp *http.Response, body []byte) error {
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("got status %d", resp.StatusCode)
			}
			object, err := imageObject(body)
			if err != nil {
				return err
			}
			want := map[string]any{
				"@context":     "https://schema.org",
				"@type":        "ImageObject",
				"name":         testTitle,
				"contentUrl":   siteURL + "/" + keys["full"],
				"thumbnailUrl": siteURL + "/" + keys["thumb"],
				"url":          photoURL,
			}
			for field, value := range want {
				if object[field] != value {
					return fmt.Errorf("expected the ImageObject's %s to be %q, got %v", field, value, object[field])
				}
			}
			for _, field := range []string{"width", "height"} {
				if n, ok := object[field].(float64); !ok || n <= 0 {
					return fmt.Errorf("expected the ImageObject's %s to be a positive number, got %v", field, object[field])
				}
			}
			if k, _ := object["keywords"].(string); !strings.Contains(k, "lark") {
				return fmt.Errorf("expected the ImageObject's keywords to include lark, got %q", k)
			}
			return nil
		})
	})
	t.Run("sitemap", func(t *testing.T) {
		getUntil(t, siteURL+"/sitemap.xml", func(resp *http.Response, body []byte) error {
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("got status %d", resp.StatusCode)
			}
			var sitemap struct {
				URLs []struct {
					Loc    string `xml:"loc"`
					Images []struct {
						Loc string `xml:"loc"`
					} `xml:"image"`
				} `xml:"url"`
			}
			if err := xml.Unmarshal(body, &sitemap); err != nil {
				return fmt.Errorf("expected XML: %w", err)
			}
			for _, u := range sitemap.URLs {
				if u.Loc != photoURL {
					continue
				}
				if len(u.Images) != 1 || u.Images[0].Loc != siteURL+"/"+keys["full"] {
					return fmt.Errorf("expected the sitemap to list the photo page's full image, got %+v", u.Images)
				}
				return nil
			}
			return fmt.Errorf("expected the sitemap to list %s", photoURL)
		})
	})
	t.Run("robots.txt", func(t *testing.T) {
		getUntil(t, siteURL+"/robots.txt", func(resp *http.Response, body []byte) error {
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("got status %d", resp.StatusCode)
			}
			if want := "Sitemap: " + siteURL + "/sitemap.xml"; !strings.Contains(string(body), want) {
				return fmt.Errorf("expected robots.txt to contain %q", want)
			}
			return nil
		})
	})
	t.Run("search", func(t *testing.T) {
		_, err := retry.DoWithRetryE(t, "search for lark", 30, 10*time.Second, func() (string, error) {
			out, err := exec.Command("node", "testdata/pagefind_search.mjs", siteURL, "lark").Output()
			if err != nil {
				var exit *exec.ExitError
				if errors.As(err, &exit) {
					return "", fmt.Errorf("%w: %s", err, exit.Stderr)
				}
				return "", err
			}
			var pages []struct{ URL, Title string }
			if err := json.Unmarshal(out, &pages); err != nil {
				return "", fmt.Errorf("expected JSON, got %q: %w", out, err)
			}
			for _, p := range pages {
				if p.URL == photoURL && p.Title == testTitle {
					return "", nil
				}
			}
			return "", fmt.Errorf("expected the search to find %s, got %+v", photoURL, pages)
		})
		if err != nil {
			t.Error(err)
		}
	})
}

// imageObject returns the ImageObject in a page's JSON-LD script.
func imageObject(page []byte) (map[string]any, error) {
	const open = `<script type="application/ld+json">`
	start := bytes.Index(page, []byte(open))
	if start < 0 {
		return nil, fmt.Errorf("expected the page to have a JSON-LD script")
	}
	rest := page[start+len(open):]
	end := bytes.Index(rest, []byte("</script>"))
	if end < 0 {
		return nil, fmt.Errorf("expected the JSON-LD script to end")
	}
	var object map[string]any
	if err := json.Unmarshal(rest[:end], &object); err != nil {
		return nil, fmt.Errorf("expected valid JSON-LD: %w", err)
	}
	return object, nil
}

// getUntil GETs url until check accepts the response, for up to 5 minutes.
func getUntil(t *testing.T, url string, check func(resp *http.Response, body []byte) error) {
	t.Helper()
	client := &http.Client{Timeout: 30 * time.Second}
	_, err := retry.DoWithRetryE(t, "GET "+url, 30, 10*time.Second, func() (string, error) {
		resp, err := client.Get(url)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return "", err
		}
		return "", check(resp, body)
	})
	if err != nil {
		t.Errorf("GET %s: %s", url, err)
	}
}

// testEmptySite checks the pages the build started at apply published, before any photo: the
// home page has no photo, and the upload page carries the public settings UploadPage's adapters
// read in the browser (the user pool, its client and the upload signer's URL), stays out of
// search engines, and loads its script.
func testEmptySite(t *testing.T, siteURL, uploadPageURL, userPoolID, clientID, uploadsURL string) {
	t.Helper()
	siteURL = strings.TrimRight(siteURL, "/")
	if want := siteURL + "/upload/"; uploadPageURL != want {
		t.Errorf("Expected the upload_page_url output to be %s, got %s", want, uploadPageURL)
	}
	t.Run("home page", func(t *testing.T) {
		getUntil(t, siteURL+"/", func(resp *http.Response, body []byte) error {
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("got status %d", resp.StatusCode)
			}
			if bytes.Contains(body, []byte("<img")) {
				return errors.New("expected no photo before the first upload")
			}
			return nil
		})
	})
	t.Run("upload page", func(t *testing.T) {
		wants := []string{
			`data-arch-root="UploadPage"`,
			`data-env-uploader_srp_user_pool_id="` + userPoolID + `"`,
			`data-env-uploader_srp_client_id="` + clientID + `"`,
			`data-env-originals_sender_signer_url="` + uploadsURL + `"`,
			`<meta name="robots" content="noindex">`,
			`<script type="module" src="/_astro/`,
		}
		getUntil(t, uploadPageURL, func(resp *http.Response, body []byte) error {
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("got status %d", resp.StatusCode)
			}
			for _, want := range wants {
				if !bytes.Contains(body, []byte(want)) {
					return fmt.Errorf("expected the page to contain %s", want)
				}
			}
			if bytes.Contains(body, []byte("data-pagefind-body")) {
				return errors.New("expected the page to stay out of the search index")
			}
			return nil
		})
	})
}
