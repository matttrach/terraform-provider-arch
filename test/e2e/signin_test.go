// Copyright matttrach 2026

//go:build e2e

package e2e

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// uploader is the user the deployment creates in the uploaders' user pool, which the test
// signs in as.
type uploader struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// newUploader makes an uploader with a random password that meets the user pool's password
// policy: a lowercase and an uppercase letter, a digit and a symbol, and at least 12 characters.
func newUploader(t *testing.T, id string) uploader {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("Error generating a password: %s", err)
	}
	return uploader{Username: "uploader-" + id, Password: "Aa1!" + hex.EncodeToString(b)}
}

// signIn signs the uploader in to the user pool's client with the password flow, and answers
// the ID token. It calls the Cognito API directly, as a browser would: InitiateAuth needs no
// AWS credentials.
func signIn(t *testing.T, region, clientID string, u uploader) string {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{
		"AuthFlow":       "USER_PASSWORD_AUTH",
		"ClientId":       clientID,
		"AuthParameters": map[string]string{"USERNAME": u.Username, "PASSWORD": u.Password},
	})
	if err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("https://cognito-idp.%s.amazonaws.com/", region)
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "AWSCognitoIdentityProviderService.InitiateAuth")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Error signing in: %s", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Expected Cognito to answer 200 to the sign-in, got %d: %s", resp.StatusCode, out)
	}
	var result struct {
		AuthenticationResult struct {
			IDToken string `json:"IdToken"`
		} `json:"AuthenticationResult"`
		ChallengeName string `json:"ChallengeName"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("Error decoding the sign-in response: %s", err)
	}
	if result.AuthenticationResult.IDToken == "" {
		t.Fatalf("Expected an ID token from the sign-in, got the challenge %q", result.ChallengeName)
	}
	return result.AuthenticationResult.IDToken
}
