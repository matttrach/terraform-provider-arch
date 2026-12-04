// Copyright matttrach 2026

package ts_ast

import (
	"testing"
	"time"
)

// TestPresignPostFieldsMatchesTheSDK checks the Go signer against a POST that the AWS SDK for
// JavaScript's createPresignedPost (@aws-sdk/s3-presigned-post 3.1185.0) signed for the same inputs.
func TestPresignPostFieldsMatchesTheSDK(t *testing.T) {
	creds := presignCredentials{
		Region:          "us-west-2",
		AccessKeyID:     "AKIDEXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
		SessionToken:    "TOKEN",
	}
	got := presignPostFields(creds, "photos-test", "uploads/a.jpg", "image/jpeg", 100, 900, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	want := map[string]string{
		"Content-Type":         "image/jpeg",
		"bucket":               "photos-test",
		"X-Amz-Algorithm":      "AWS4-HMAC-SHA256",
		"X-Amz-Credential":     "AKIDEXAMPLE/20261204/us-west-2/s3/aws4_request",
		"X-Amz-Date":           "20261204T120000Z",
		"X-Amz-Security-Token": "TOKEN",
		"key":                  "uploads/a.jpg",
		"Policy":               "eyJleHBpcmF0aW9uIjoiMjAyNi0xMi0wNFQxMjoxNTowMFoiLCJjb25kaXRpb25zIjpbWyJjb250ZW50LWxlbmd0aC1yYW5nZSIsMSwxMDBdLHsiQ29udGVudC1UeXBlIjoiaW1hZ2UvanBlZyJ9LHsiYnVja2V0IjoicGhvdG9zLXRlc3QifSx7IlgtQW16LUFsZ29yaXRobSI6IkFXUzQtSE1BQy1TSEEyNTYifSx7IlgtQW16LUNyZWRlbnRpYWwiOiJBS0lERVhBTVBMRS8yMDI2MTIwNC91cy13ZXN0LTIvczMvYXdzNF9yZXF1ZXN0In0seyJYLUFtei1EYXRlIjoiMjAyNjEyMDRUMTIwMDAwWiJ9LHsiWC1BbXotU2VjdXJpdHktVG9rZW4iOiJUT0tFTiJ9LHsia2V5IjoidXBsb2Fkcy9hLmpwZyJ9XX0=",
		"X-Amz-Signature":      "312e2e348ff35cad775df75e3cfe1cd8fabf3d175c7001863b7d4d5546313992",
	}
	if len(got.values) != len(want) || len(got.names) != len(want) {
		t.Errorf("expected %d fields, got %v", len(want), got.names)
	}
	for name, value := range want {
		if got.values[name] != value {
			t.Errorf("%s = %q, want %q", name, got.values[name], value)
		}
	}
	permanent := creds
	permanent.SessionToken = ""
	if got := presignPostFields(permanent, "photos-test", "uploads/a.jpg", "image/jpeg", 100, 900, time.Now()); got.values["X-Amz-Security-Token"] != "" || len(got.names) != len(want)-1 {
		t.Errorf("expected no session token, got %v", got.names)
	}
}
