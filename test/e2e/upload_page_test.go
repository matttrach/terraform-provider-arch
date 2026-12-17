// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testUploadPage signs in on the upload page as the uploader and uploads the test JPEG from a
// browser, with testdata/upload_page.mjs, which drives headless Chromium with Playwright. The
// script also checks that a wrong password is refused, that a dropped PNG fails in the page
// without a request, and that every request goes to the site, Cognito, the upload signer or the
// originals bucket, and succeeds, which proves their CORS rules let the site's origin in. It
// answers the key the page uploaded the JPEG under. The script needs `npm ci` in testdata and a
// Chromium for its Playwright, which the e2e shell of .github/workflows/flake.nix has; see
// test/README.md.
func testUploadPage(t *testing.T, uploadPageURL string, u uploader) string {
	t.Helper()
	dir := t.TempDir()
	jpegPath := filepath.Join(dir, "horned-lark.jpg")
	pngPath := filepath.Join(dir, "horned-lark.png")
	if err := os.WriteFile(jpegPath, testJPEG(t), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, testPNG(t), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// The script's arguments carry the password, so the command is never logged.
	cmd := exec.CommandContext(ctx, "node", "testdata/upload_page.mjs", uploadPageURL, u.Username, u.Password, jpegPath, pngPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("The upload page failed (%s):\n%s", err, stderr.String())
	}
	var result struct {
		Key      string   `json:"key"`
		Requests []string `json:"requests"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("Expected JSON from upload_page.mjs, got %q: %s", out, err)
	}
	t.Logf("The upload page made these requests:\n%s", strings.Join(result.Requests, "\n"))
	if !strings.HasPrefix(result.Key, "uploads/") || !strings.HasSuffix(result.Key, "-horned-lark.jpg") {
		t.Fatalf("Expected the page to upload under uploads/<timestamp>-horned-lark.jpg, got %q", result.Key)
	}
	return result.Key
}

// testPNG encodes a small PNG, which the upload page must refuse.
func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := range 16 {
		for y := range 16 {
			img.Set(x, y, color.RGBA{uint8(x * 16), uint8(y * 16), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
