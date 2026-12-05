// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// testImages checks the images the processor published to bucket, by variant: each is a WebP of
// the variant's width, upright, with the cache headers of an immutable asset, and has no EXIF, so
// the test JPEG's GPS location isn't published. It reads them with the test's AWS credentials.
func testImages(t *testing.T, region, bucket string, keys map[string]string) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		t.Fatalf("Error loading the AWS configuration: %s", err)
	}
	client := s3.NewFromConfig(cfg)
	for _, v := range testVariants {
		t.Run(v.name, func(t *testing.T) {
			key := keys[v.name]
			out, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
			if err != nil {
				t.Fatalf("Error getting %s from %s: %s", key, bucket, err)
			}
			defer func() { _ = out.Body.Close() }()
			body, err := io.ReadAll(io.LimitReader(out.Body, 32<<20))
			if err != nil {
				t.Fatalf("Error reading %s: %s", key, err)
			}
			if got := aws.ToString(out.ContentType); got != "image/webp" {
				t.Errorf("Expected %s's Content-Type to be image/webp, got %q", key, got)
			}
			if got := aws.ToString(out.CacheControl); got != "public, max-age=31536000, immutable" {
				t.Errorf("Expected %s's Cache-Control to be immutable, got %q", key, got)
			}
			width, height, chunks, err := webpInfo(body)
			if err != nil {
				t.Fatalf("Expected %s to be a WebP: %s", key, err)
			}
			if wantHeight := v.width * testHeight / testWidth; width != v.width || height != wantHeight {
				t.Errorf("Expected %s to be %dx%d, got %dx%d", key, v.width, wantHeight, width, height)
			}
			for _, chunk := range chunks {
				if chunk == "EXIF" || chunk == "XMP " {
					t.Errorf("Expected %s to have no metadata, found a %q chunk", key, chunk)
				}
			}
			if bytes.Contains(body, []byte("Exif\x00\x00")) {
				t.Errorf("Expected %s to have no EXIF", key)
			}
		})
	}
}

// webpInfo reads a WebP's canvas size and the names of its chunks.
func webpInfo(b []byte) (width, height int, chunks []string, err error) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, nil, fmt.Errorf("no RIFF WEBP header")
	}
	for at := 12; at+8 <= len(b); {
		name := string(b[at : at+4])
		size := int(binary.LittleEndian.Uint32(b[at+4 : at+8]))
		data := b[at+8 : min(len(b), at+8+size)]
		chunks = append(chunks, name)
		switch {
		case name == "VP8X" && len(data) >= 10:
			width = 1 + (int(data[4]) | int(data[5])<<8 | int(data[6])<<16)
			height = 1 + (int(data[7]) | int(data[8])<<8 | int(data[9])<<16)
		case name == "VP8 " && len(data) >= 10 && width == 0:
			width = int(binary.LittleEndian.Uint16(data[6:8]) & 0x3fff)
			height = int(binary.LittleEndian.Uint16(data[8:10]) & 0x3fff)
		case name == "VP8L" && len(data) >= 5 && width == 0:
			bits := binary.LittleEndian.Uint32(data[1:5])
			width = int(bits&0x3fff) + 1
			height = int(bits>>14&0x3fff) + 1
		}
		at += 8 + size + size%2
	}
	if width == 0 || height == 0 {
		return 0, 0, chunks, fmt.Errorf("no image chunk among %v", chunks)
	}
	return width, height, chunks, nil
}
