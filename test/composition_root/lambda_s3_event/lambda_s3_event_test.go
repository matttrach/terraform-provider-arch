// Copyright matttrach 2026

package lambda_s3_event

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// driverJS calls the handler exported by the file in its first argument with the event in its
// second argument (JSON), and prints {"ok": true} or {"error": message} on its last line.
const driverJS = `import { pathToFileURL } from "node:url";
const [file, event] = process.argv.slice(2);
const { handler } = await import(pathToFileURL(file).href);
try {
    await handler(JSON.parse(event));
    console.log(JSON.stringify({ ok: true }));
} catch (err) {
    console.log(JSON.stringify({ error: err.message }));
}
`

type result struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// putItem is a DynamoDB PutItem request the fake received.
type putItem struct {
	Target        string
	Authorization string
	TableName     string                       `json:"TableName"`
	Item          map[string]map[string]string `json:"Item"`
}

// fakeDynamoDB records the PutItem requests it receives, and fails those whose photo_id contains
// "fail" with a 500.
type fakeDynamoDB struct {
	mu   sync.Mutex
	puts []putItem
}

func (f *fakeDynamoDB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var p putItem
	if err := json.Unmarshal(body, &p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p.Target = r.Header.Get("X-Amz-Target")
	p.Authorization = r.Header.Get("Authorization")
	f.mu.Lock()
	f.puts = append(f.puts, p)
	f.mu.Unlock()
	if strings.Contains(p.Item["photo_id"]["S"], "fail") {
		http.Error(w, `{"__type":"InternalServerError"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	_, _ = w.Write([]byte("{}"))
}

func (f *fakeDynamoDB) take() []putItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	puts := f.puts
	f.puts = nil
	return puts
}

// TestCompositionRootLambdaS3Event applies the composition_root_lambda_s3_event use-case to an
// empty target, drives the generated handler and its bundle with S3 event notifications against a
// fake DynamoDB, and checks the items the PhotoTable adapter writes.
func TestCompositionRootLambdaS3Event(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "composition_root_lambda_s3_event"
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
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	rootFile := filepath.Join(targetDir, "app", "Processor.ts")
	driver := filepath.Join(testDir, "drive.mjs")
	if err := os.WriteFile(driver, []byte(driverJS), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", driver, err)
	}

	// 1. The composition root exports a handler, and the use case puts a map literal.
	src := read(t, rootFile)
	if !strings.Contains(src, "export async function handler(event: {") || !strings.Contains(src, "Records?:") {
		t.Errorf("Expected %s to export an S3 event handler, got:\n%s", rootFile, src)
	}
	useCaseFile := filepath.Join(targetDir, "application", "ProcessPhoto.ts")
	if s := read(t, useCaseFile); !strings.Contains(s, `await this.table.put({ "photo_id": input.key, "source_key": input.key, "bucket": input.bucket });`) {
		t.Errorf("Expected %s to put a map literal, got:\n%s", useCaseFile, s)
	}

	// 2. The environment output names the variable the adapter reads the table from.
	raw, err := terraform.OutputJsonE(t, terraformOptions, "environment")
	if err != nil {
		t.Fatalf("Error reading the environment output: %s", err)
	}
	var environment map[string]string
	if err := json.Unmarshal([]byte(raw), &environment); err != nil || environment["table"] != "PHOTO_TABLE_TABLE" {
		t.Fatalf("Expected the environment output {table = PHOTO_TABLE_TABLE}, got %s (%v)", raw, err)
	}

	fake := &fakeDynamoDB{}
	server := httptest.NewServer(fake)
	defer server.Close()
	env := append(os.Environ(),
		"AWS_ENDPOINT_URL_DYNAMODB="+server.URL+"/",
		"AWS_REGION=us-east-1",
		"AWS_ACCESS_KEY_ID=AKIDEXAMPLE",
		"AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
		"AWS_SESSION_TOKEN=",
		"PHOTO_TABLE_TABLE=arch-test-photos",
	)

	// 3. The handler runs ProcessPhoto for each record, with the key URL decoded. A record that
	// fails an invariant is logged and skipped; one whose write fails makes the handler throw
	// after the last record.
	check := func(label string, nodeFlags []string, file string) {
		t.Helper()
		got := drive(t, targetDir, env, nodeFlags, driver, file, event("uploads/horned+lark%2C1.jpg", "horned-lark.jpg"))
		if !got.OK {
			t.Errorf("%s: expected the handler to succeed, got %+v", label, got)
		}
		puts := fake.take()
		if len(puts) != 1 {
			t.Fatalf("%s: expected 1 PutItem, got %+v", label, puts)
		}
		p := puts[0]
		wantItem := map[string]string{"photo_id": "uploads/horned lark,1.jpg", "source_key": "uploads/horned lark,1.jpg", "bucket": "originals"}
		if p.Target != "DynamoDB_20120810.PutItem" || p.TableName != "arch-test-photos" || !strings.HasPrefix(p.Authorization, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") {
			t.Errorf("%s: expected a signed PutItem on arch-test-photos, got %+v", label, p)
		}
		if len(p.Item) != len(wantItem) {
			t.Errorf("%s: expected the item %v, got %v", label, wantItem, p.Item)
		}
		for k, v := range wantItem {
			if p.Item[k]["S"] != v {
				t.Errorf("%s: expected item.%s %q, got %v", label, k, v, p.Item[k])
			}
		}

		got = drive(t, targetDir, env, nodeFlags, driver, file, event("uploads/fail.jpg", "uploads/ok.jpg"))
		if got.Error != "1 of 2 records failed" {
			t.Errorf("%s: expected the handler to throw \"1 of 2 records failed\", got %+v", label, got)
		}
		if puts := fake.take(); len(puts) != 2 {
			t.Errorf("%s: expected the handler to go on after a failed record, got %+v", label, puts)
		}
	}
	check("handler", []string{"--experimental-transform-types", "--no-warnings"}, rootFile)

	// 4. The bundle attribute's command bundles the handler into one ES module that plain node
	// runs.
	bundle := outputBundle(t, terraformOptions)
	if bundle["out_file"] != "dist/Processor/index.mjs" || bundle["handler"] != "index.handler" {
		t.Errorf("Expected the bundle of dist/Processor/index.mjs with index.handler, got %v", bundle)
	}
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/c"
	}
	cmd := exec.Command(shell, flag, bundle["command"])
	cmd.Dir = targetDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Error running the bundle command %q: %s\n%s", bundle["command"], err, out)
	}
	check("bundle", nil, filepath.Join(targetDir, filepath.FromSlash(bundle["out_file"])))
	// dist/ isn't managed by Terraform.
	if err := os.RemoveAll(filepath.Join(targetDir, "dist")); err != nil {
		t.Fatalf("Error removing dist: %s", err)
	}

	// 5. The generated target passes its own suite, including the adapter's spec.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 6. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 7. Destroy leaves the target empty.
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

// event is an S3 event notification with a record for each URL encoded key in the originals
// bucket.
func event(keys ...string) map[string]any {
	records := []map[string]any{}
	for _, key := range keys {
		records = append(records, map[string]any{
			"eventTime": "2026-12-04T00:00:00.000Z",
			"s3": map[string]any{
				"bucket": map[string]string{"name": "originals"},
				"object": map[string]any{"key": key, "size": 1024, "eTag": "abc"},
			},
		})
	}
	return map[string]any{"Records": records}
}

// drive runs the driver with node in dir, calling the handler of file with event.
func drive(t *testing.T, dir string, env, nodeFlags []string, driver, file string, event map[string]any) result {
	t.Helper()
	b, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	args := append(append([]string{}, nodeFlags...), driver, file, string(b))
	cmd := exec.Command("node", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("Error driving %s: %s\n%s", file, err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	var got result
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &got); err != nil {
		t.Fatalf("Error decoding the result %q: %s", stdout.String(), err)
	}
	return got
}

// outputBundle reads the bundle output.
func outputBundle(t *testing.T, options *terraform.Options) map[string]string {
	t.Helper()
	raw, err := terraform.OutputJsonE(t, options, "bundle")
	if err != nil {
		t.Fatalf("Error reading the bundle output: %s", err)
	}
	var bundle map[string]string
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		t.Fatalf("Error decoding the bundle output %q: %s", raw, err)
	}
	return bundle
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}
