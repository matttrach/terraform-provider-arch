// Copyright matttrach 2026

//go:build e2e

package e2e

// cspell:ignore cognitosrp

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

	cognitosrp "github.com/alexrudd/cognito-srp/v4"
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

// signIn signs the uploader in to the user pool's client with Cognito's SRP flow, as the upload
// page does, so the password never leaves the test, and answers the ID token. It calls the
// Cognito API directly, as a browser would: InitiateAuth and RespondToAuthChallenge need no AWS
// credentials.
func signIn(t *testing.T, region, userPoolID, clientID string, u uploader) string {
	t.Helper()
	srp, err := cognitosrp.NewCognitoSRP(u.Username, u.Password, userPoolID, clientID, nil)
	if err != nil {
		t.Fatalf("Error starting the SRP sign-in: %s", err)
	}
	status, out := callCognito(t, region, "InitiateAuth", map[string]interface{}{
		"AuthFlow":       "USER_SRP_AUTH",
		"ClientId":       clientID,
		"AuthParameters": srp.GetAuthParams(),
	})
	if status != http.StatusOK {
		t.Fatalf("Expected Cognito to answer 200 to the SRP sign-in, got %d: %s", status, out)
	}
	var challenge struct {
		ChallengeName       string            `json:"ChallengeName"`
		ChallengeParameters map[string]string `json:"ChallengeParameters"`
	}
	if err := json.Unmarshal(out, &challenge); err != nil {
		t.Fatalf("Error decoding the SRP sign-in response: %s", err)
	}
	if challenge.ChallengeName != "PASSWORD_VERIFIER" {
		t.Fatalf("Expected the PASSWORD_VERIFIER challenge, got %q", challenge.ChallengeName)
	}
	responses, err := srp.PasswordVerifierChallenge(challenge.ChallengeParameters, time.Now())
	if err != nil {
		t.Fatalf("Error answering the PASSWORD_VERIFIER challenge: %s", err)
	}
	status, out = callCognito(t, region, "RespondToAuthChallenge", map[string]interface{}{
		"ChallengeName":      "PASSWORD_VERIFIER",
		"ClientId":           clientID,
		"ChallengeResponses": responses,
	})
	if status != http.StatusOK {
		t.Fatalf("Expected Cognito to answer 200 to the PASSWORD_VERIFIER challenge, got %d: %s", status, out)
	}
	var result struct {
		AuthenticationResult struct {
			IDToken string `json:"IdToken"`
		} `json:"AuthenticationResult"`
		ChallengeName string `json:"ChallengeName"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("Error decoding the PASSWORD_VERIFIER response: %s", err)
	}
	if result.AuthenticationResult.IDToken == "" {
		t.Fatalf("Expected an ID token from the sign-in, got the challenge %q", result.ChallengeName)
	}
	return result.AuthenticationResult.IDToken
}

// testPasswordFlowRefused checks that the user pool's client refuses Cognito's password flow,
// which would send the uploader's password itself, with InvalidParameterException.
func testPasswordFlowRefused(t *testing.T, region, clientID string, u uploader) {
	t.Helper()
	status, out := callCognito(t, region, "InitiateAuth", map[string]interface{}{
		"AuthFlow":       "USER_PASSWORD_AUTH",
		"ClientId":       clientID,
		"AuthParameters": map[string]string{"USERNAME": u.Username, "PASSWORD": u.Password},
	})
	var failure struct {
		Type string `json:"__type"`
	}
	_ = json.Unmarshal(out, &failure)
	if status != http.StatusBadRequest || failure.Type != "InvalidParameterException" {
		t.Errorf("Expected Cognito to refuse the password flow with 400 InvalidParameterException, got %d: %s", status, out)
	}
}

// callCognito calls a Cognito user pools API action that needs no AWS credentials, and answers
// the response's status and body.
func callCognito(t *testing.T, region, action string, input map[string]interface{}) (int, []byte) {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("https://cognito-idp.%s.amazonaws.com/", region)
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "AWSCognitoIdentityProviderService."+action)
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Error calling Cognito's %s: %s", action, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, out
}
