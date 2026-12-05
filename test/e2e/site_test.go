// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/retry"
)

// testSite checks the pages the site's build published for the uploaded photo, through the
// site's CloudFront distribution: the species page shows the photo's medium image, the photo
// page its full image, and the images themselves are served as WebP. keys are the photo's image
// keys by variant. The build has finished, but its invalidation may still be in progress, so
// each page is retried until it has the image.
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
