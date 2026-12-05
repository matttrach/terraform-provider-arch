// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/retry"
)

// presignedPost is what the upload signer answers: the URL of the originals bucket and the fields
// of the form that uploads one file to it.
type presignedPost struct {
	URL    string            `json:"url"`
	Fields map[string]string `json:"fields"`
}

// testUpload asks the upload signer for a presigned POST form as the signed-in uploader whose ID
// token is idToken, uploads a JPEG with it the way a browser would, and checks that S3 accepts
// it, and that the signer and S3 reject what the form doesn't allow. It answers the key of the
// uploaded JPEG, or "" if S3 didn't accept it.
func testUpload(t *testing.T, uploadsURL, idToken string) string {
	t.Run("rejects a file that is not a JPEG", func(t *testing.T) {
		status, body := postJSON(t, uploadsURL, idToken, `{"file_name":"horned-lark.png","content_type":"image/png"}`)
		if status != http.StatusBadRequest || !strings.Contains(body, `"kind":"invalid_input"`) {
			t.Errorf("Expected 400 invalid_input, got %d: %s", status, body)
		}
	})

	status, body := postJSON(t, uploadsURL, idToken, `{"file_name":"horned-lark.jpg","content_type":"image/jpeg"}`)
	if status != http.StatusOK {
		t.Fatalf("Expected the upload signer to answer 200, got %d: %s", status, body)
	}
	var form presignedPost
	if err := json.Unmarshal([]byte(body), &form); err != nil {
		t.Fatalf("Error decoding %q: %s", body, err)
	}
	for _, field := range []string{"key", "Policy", "X-Amz-Signature", "X-Amz-Credential", "Content-Type"} {
		if form.Fields[field] == "" {
			t.Fatalf("Expected the field %s in %s", field, body)
		}
	}
	if !strings.HasPrefix(form.Fields["key"], "uploads/") || !strings.HasSuffix(form.Fields["key"], "-horned-lark.jpg") {
		t.Errorf("Expected the key uploads/<timestamp>-horned-lark.jpg, got %q", form.Fields["key"])
	}

	uploaded := ""
	t.Run("S3 accepts the JPEG", func(t *testing.T) {
		status, header, body := postForm(t, form, testJPEG(t))
		if status != http.StatusNoContent || header.Get("ETag") == "" {
			t.Errorf("Expected S3 to answer 204 with an ETag, got %d %v: %s", status, header, body)
			return
		}
		uploaded = form.Fields["key"]
	})

	t.Run("S3 rejects another content type", func(t *testing.T) {
		tampered := presignedPost{URL: form.URL, Fields: map[string]string{}}
		for k, v := range form.Fields {
			tampered.Fields[k] = v
		}
		tampered.Fields["Content-Type"] = "image/png"
		status, _, body := postForm(t, tampered, testJPEG(t))
		if status != http.StatusForbidden {
			t.Errorf("Expected S3 to answer 403 for a content type the policy doesn't allow, got %d: %s", status, body)
		}
	})
	return uploaded
}

// postJSON POSTs body to url, with idToken as a bearer token unless it is empty, retrying while
// a new function URL isn't answering yet.
func postJSON(t *testing.T, url, idToken, body string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 15 * time.Second}
	var status int
	out, err := retry.DoWithRetryE(t, "POST "+url, 30, 10*time.Second, func() (string, error) {
		req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		if idToken != "" {
			req.Header.Set("Authorization", "Bearer "+idToken)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		if resp.StatusCode == http.StatusForbidden {
			return "", fmt.Errorf("got status 403, the function URL may not be ready: %s", b)
		}
		status = resp.StatusCode
		return string(b), nil
	})
	if err != nil {
		t.Fatalf("POST %s: %s", url, err)
	}
	return status, out
}

// postForm posts the form's fields and then the file, as multipart/form-data, which S3 needs the
// file to come last in.
func postForm(t *testing.T, form presignedPost, file []byte) (int, http.Header, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range form.Fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := w.CreateFormFile("file", "horned-lark.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(file); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(form.URL, w.FormDataContentType(), &buf)
	if err != nil {
		t.Fatalf("POST %s: %s", form.URL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, resp.Header, string(body)
}

// testJPEG encodes a gradient of testWidth by testHeight as a JPEG, with the metadata a camera
// and a photographer's catalog write: an EXIF segment with a GPS location, and the IPTC title
// testTitle and keywords testKeywords in a Photoshop APP13 segment, right after the start of
// image. The processor must not publish the location.
func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, testWidth, testHeight))
	for x := range testWidth {
		for y := range testHeight {
			img.Set(x, y, color.RGBA{uint8(x * 255 / testWidth), uint8(y * 255 / testHeight), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	encoded := buf.Bytes()
	var iim []byte
	dataset := func(number byte, value string) {
		iim = append(iim, 0x1c, 2, number, byte(len(value)>>8), byte(len(value)))
		iim = append(iim, value...)
	}
	dataset(5, testTitle)
	for _, keyword := range testKeywords {
		dataset(25, keyword)
	}
	resource := append([]byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00"), byte(len(iim)>>24), byte(len(iim)>>16), byte(len(iim)>>8), byte(len(iim)))
	resource = append(resource, iim...)
	if len(iim)%2 == 1 {
		resource = append(resource, 0)
	}
	segment := append([]byte{0xff, 0xed, byte((len(resource) + 2) >> 8), byte(len(resource) + 2)}, resource...)
	exif := testEXIF()
	out := append([]byte{}, encoded[:2]...)
	out = append(out, 0xff, 0xe1, byte((len(exif)+2)>>8), byte(len(exif)+2))
	out = append(out, exif...)
	out = append(out, segment...)
	return append(out, encoded[2:]...)
}

// testEXIF is an EXIF APP1 payload, little endian, whose IFD0 points to a GPS IFD with the
// latitude reference "N" and the latitude testGPSLatitude.
func testEXIF() []byte {
	le16 := func(b []byte, v int) []byte { return append(b, byte(v), byte(v>>8)) }
	le32 := func(b []byte, v int) []byte { return append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24)) }
	// Offsets are from the start of the TIFF header: IFD0 at 8 (one entry, 18 bytes), the GPS IFD
	// at 26 (two entries, 30 bytes) and the latitude's three rationals at 56.
	tiff := []byte("II*\x00")
	tiff = le32(tiff, 8)
	tiff = le16(tiff, 1)
	tiff = le16(le16(tiff, 0x8825), 4) // GPSInfo, LONG
	tiff = le32(le32(tiff, 1), 26)
	tiff = le32(tiff, 0)
	tiff = le16(tiff, 2)
	tiff = le16(le16(tiff, 0x0001), 2) // GPSLatitudeRef, ASCII
	tiff = append(le32(tiff, 2), 'N', 0, 0, 0)
	tiff = le16(le16(tiff, 0x0002), 5) // GPSLatitude, RATIONAL
	tiff = le32(le32(tiff, 3), 56)
	tiff = le32(tiff, 0)
	for _, part := range testGPSLatitude {
		tiff = le32(le32(tiff, part), 1)
	}
	return append([]byte("Exif\x00\x00"), tiff...)
}

// testTitle and testKeywords are the IPTC metadata of the test JPEG. The processor takes the
// species from the first keyword.
const testTitle = "Horned Lark in Texas"

var testKeywords = []string{"Horned Lark", "lark"}

// testWidth and testHeight are the test JPEG's size, wider than the thumb and medium variants and
// narrower than the full one, which isn't enlarged.
const (
	testWidth  = 1600
	testHeight = 1200
)

// testGPSLatitude is the degrees, minutes and seconds of the test JPEG's GPS location.
var testGPSLatitude = []int{30, 15, 7}
