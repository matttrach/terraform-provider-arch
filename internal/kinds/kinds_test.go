// Copyright matttrach 2026

package kinds

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/matttrach/terraform-provider-arch/internal/catalog"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func TestNames(t *testing.T) {
	names := Names()
	if !slices.IsSorted(names) {
		t.Errorf("Names() is not sorted: %v", names)
	}
	if !slices.Contains(names, HTTPJSON) {
		t.Errorf("Names() = %v, want it to contain %q", names, HTTPJSON)
	}
	for _, name := range names {
		kind, ok := Get(name)
		if !ok {
			t.Fatalf("Get(%q) not found", name)
		}
		if kind.Name != name {
			t.Errorf("Get(%q).Name = %q", name, kind.Name)
		}
		if kind.Description == "" {
			t.Errorf("kind %q has no description", name)
		}
		if len(kind.Methods) == 0 {
			t.Errorf("kind %q implements no port methods", name)
		}
		for _, s := range kind.Settings {
			if s.Default != "" && s.Check != nil {
				if err := s.Check(s.Default); err != nil {
					t.Errorf("kind %q setting %q: default %q fails its own check: %v", name, s.Name, s.Default, err)
				}
			}
		}
	}
	if _, ok := Get("nope"); ok {
		t.Error("Get(\"nope\") found a kind")
	}
}

func TestBrowserNames(t *testing.T) {
	names := BrowserNames()
	if !slices.IsSorted(names) {
		t.Errorf("BrowserNames() is not sorted: %v", names)
	}
	if !slices.Contains(names, HTTPJSON) || !slices.Contains(names, AWSCognitoSRP) || !slices.Contains(names, AWSS3PresignedUpload) || slices.Contains(names, AWSS3Presign) {
		t.Errorf("BrowserNames() = %v, want %q, %q and %q but not %q", names, HTTPJSON, AWSCognitoSRP, AWSS3PresignedUpload, AWSS3Presign)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "valid timeout", config: map[string]string{"timeout_ms": "2500"}},
		{name: "unknown key", config: map[string]string{"retries": "3"}, want: []string{`"retries"`, "timeout_ms"}},
		{name: "not a number", config: map[string]string{"timeout_ms": "soon"}, want: []string{"timeout_ms", "whole number"}},
		{name: "too large", config: map[string]string{"timeout_ms": "900001"}, want: []string{"timeout_ms", "900000"}},
		{name: "zero", config: map[string]string{"timeout_ms": "0"}, want: []string{"timeout_ms"}},
	}
	kind, _ := Get(HTTPJSON)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
}

func TestValidateRequired(t *testing.T) {
	kind := Kind{Name: "test", Settings: []Setting{{Name: "bucket", Required: true}}}
	err := kind.Validate(map[string]string{})
	if err == nil || !strings.Contains(err.Error(), `"bucket" is required`) {
		t.Fatalf("Validate() = %v, want a required error", err)
	}
	if err := kind.Validate(map[string]string{"bucket": "b"}); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

func TestResolve(t *testing.T) {
	kind, _ := Get(HTTPJSON)
	if diff := cmp.Diff(map[string]string{"timeout_ms": "10000"}, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]string{"timeout_ms": "5"}, kind.Resolve(map[string]string{"timeout_ms": "5"})); diff != "" {
		t.Errorf("Resolve() mismatch (-want +got):\n%s", diff)
	}
}

func TestEnvironment(t *testing.T) {
	kind, _ := Get(HTTPJSON)
	want := map[string]string{"base_url": "WEATHER_API_BASE_URL"}
	if diff := cmp.Diff(want, kind.Environment("WeatherAPI")); diff != "" {
		t.Errorf("Environment() mismatch (-want +got):\n%s", diff)
	}
}

func TestEnvName(t *testing.T) {
	tests := map[string]string{
		"WeatherApi":   "WEATHER_API_BASE_URL",
		"WeatherAPI":   "WEATHER_API_BASE_URL",
		"S3Uploads":    "S3_UPLOADS_BASE_URL",
		"HTTPClient":   "HTTP_CLIENT_BASE_URL",
		"Photos2Store": "PHOTOS2_STORE_BASE_URL",
		"Api":          "API_BASE_URL",
		"My_Adapter":   "MY_ADAPTER_BASE_URL",
	}
	for adapter, want := range tests {
		if got := EnvName(adapter, "base_url"); got != want {
			t.Errorf("EnvName(%q) = %q, want %q", adapter, got, want)
		}
	}
}

func TestValidateAWSS3Presign(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "all settings", config: map[string]string{
			"content_types": "image/jpeg, image/png", "max_bytes": "5368709120", "expires_seconds": "604800", "key_prefix": "originals/2026_v1.x/",
		}},
		{name: "empty prefix", config: map[string]string{"key_prefix": ""}},
		{name: "uppercase content type", config: map[string]string{"content_types": "image/JPEG"}, want: []string{"content_types", "image/JPEG"}},
		{name: "content type without subtype", config: map[string]string{"content_types": "image/jpeg,image"}, want: []string{`"image"`}},
		{name: "empty content type", config: map[string]string{"content_types": ""}, want: []string{"content_types"}},
		{name: "too large", config: map[string]string{"max_bytes": "5368709121"}, want: []string{"max_bytes", "5368709120"}},
		{name: "expires zero", config: map[string]string{"expires_seconds": "0"}, want: []string{"expires_seconds"}},
		{name: "prefix with a space", config: map[string]string{"key_prefix": "my uploads/"}, want: []string{"key_prefix"}},
		{name: "absolute prefix", config: map[string]string{"key_prefix": "/uploads/"}, want: []string{"key_prefix", "not start with '/'"}},
	}
	kind, ok := Get(AWSS3Presign)
	if !ok {
		t.Fatalf("Get(%q) not found", AWSS3Presign)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
	want := map[string]string{"content_types": "image/jpeg", "max_bytes": "26214400", "expires_seconds": "900", "key_prefix": "uploads/"}
	if diff := cmp.Diff(want, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]string{"bucket": "UPLOAD_SIGNER_BUCKET"}, kind.Environment("UploadSigner")); diff != "" {
		t.Errorf("Environment() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"image/jpeg", "image/png"}, ContentTypes("image/jpeg, image/png")); diff != "" {
		t.Errorf("ContentTypes() mismatch (-want +got):\n%s", diff)
	}
}

func TestValidateAWSCognitoAuth(t *testing.T) {
	kind, ok := Get(AWSCognitoAuth)
	if !ok {
		t.Fatalf("Get(%q) not found", AWSCognitoAuth)
	}
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "access tokens", config: map[string]string{"token_use": "access"}},
		{name: "unknown token use", config: map[string]string{"token_use": "refresh"}, want: []string{"token_use", `"id"`, `"access"`}},
		{name: "unknown setting", config: map[string]string{"audience": "x"}, want: []string{"audience"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
	if diff := cmp.Diff(map[string]string{"token_use": "id"}, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	want := map[string]string{"user_pool_id": "UPLOADER_AUTH_USER_POOL_ID", "client_id": "UPLOADER_AUTH_CLIENT_ID"}
	if diff := cmp.Diff(want, kind.Environment("UploaderAuth")); diff != "" {
		t.Errorf("Environment() mismatch (-want +got):\n%s", diff)
	}
	if len(kind.Methods) != 1 || kind.Methods[0].Name != "Verify" || !kind.Methods[0].ReturnsOptional ||
		kind.Methods[0].Returns == nil || kind.Methods[0].Returns.Kind != ir.KindMap {
		t.Errorf("unexpected methods %+v", kind.Methods)
	}
}

func TestValidateAWSDynamoDBRepository(t *testing.T) {
	kind, ok := Get(AWSDynamoDBRepository)
	if !ok {
		t.Fatalf("Get(%q) not found", AWSDynamoDBRepository)
	}
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "custom key", config: map[string]string{"key": "photo_id"}},
		{name: "key with a space", config: map[string]string{"key": "photo id"}, want: []string{"key", "letters"}},
		{name: "key starting with a digit", config: map[string]string{"key": "1d"}, want: []string{"key"}},
		{name: "empty key", config: map[string]string{"key": ""}, want: []string{"key"}},
		{name: "unknown setting", config: map[string]string{"region": "x"}, want: []string{"region"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
	if diff := cmp.Diff(map[string]string{"key": "id"}, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]string{"table": "PHOTO_TABLE_TABLE"}, kind.Environment("PhotoTable")); diff != "" {
		t.Errorf("Environment() mismatch (-want +got):\n%s", diff)
	}
	var names []string
	for _, m := range kind.Methods {
		names = append(names, m.Name)
	}
	if diff := cmp.Diff([]string{"Put", "Get", "List"}, names); diff != "" {
		t.Errorf("methods mismatch (-want +got):\n%s", diff)
	}
	if got := kind.Methods[2].Returns.String(); got != "list(map(string))" {
		t.Errorf("List returns %s, want list(map(string))", got)
	}
}

func TestValidateAWSS3ImageMetadata(t *testing.T) {
	kind, ok := Get(AWSS3ImageMetadata)
	if !ok {
		t.Fatalf("Get(%q) not found", AWSS3ImageMetadata)
	}
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "custom fallback slug", config: map[string]string{"fallback_slug": "wild-bird-2"}},
		{name: "uppercase slug", config: map[string]string{"fallback_slug": "Bird"}, want: []string{"fallback_slug", "lowercase"}},
		{name: "slug with a trailing dash", config: map[string]string{"fallback_slug": "bird-"}, want: []string{"fallback_slug"}},
		{name: "slug with a quote", config: map[string]string{"fallback_slug": `bird"`}, want: []string{"fallback_slug"}},
		{name: "empty slug", config: map[string]string{"fallback_slug": ""}, want: []string{"fallback_slug"}},
		{name: "too long slug", config: map[string]string{"fallback_slug": strings.Repeat("a", 65)}, want: []string{"fallback_slug", "64"}},
		{name: "unknown setting", config: map[string]string{"bucket": "x"}, want: []string{"bucket"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
	if diff := cmp.Diff(map[string]string{"fallback_slug": "bird"}, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	if env := kind.Environment("PhotoMetadata"); len(env) != 0 {
		t.Errorf("Environment() = %v, want none: the bucket comes with each call", env)
	}
	if len(kind.Methods) != 1 || kind.Methods[0].Name != "Describe" || len(kind.Methods[0].Params) != 2 ||
		kind.Methods[0].ReturnsOptional || kind.Methods[0].Returns.String() != "map(string)" {
		t.Errorf("unexpected methods %+v", kind.Methods)
	}
}

func TestValidateAWSS3ImageTransform(t *testing.T) {
	kind, ok := Get(AWSS3ImageTransform)
	if !ok {
		t.Fatalf("Get(%q) not found", AWSS3ImageTransform)
	}
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "all settings", config: map[string]string{
			"variants": "small:320, large_2x:4096", "quality": "100", "key_prefix": "", "fallback_slug": "wild-bird",
		}},
		{name: "one variant", config: map[string]string{"variants": "only:16383"}},
		{name: "variant without a width", config: map[string]string{"variants": "thumb"}, want: []string{"variants", `"thumb"`}},
		{name: "uppercase variant", config: map[string]string{"variants": "Thumb:400"}, want: []string{"variants", `"Thumb:400"`}},
		{name: "variant with a quote", config: map[string]string{"variants": `thumb":400`}, want: []string{"variants"}},
		{name: "zero width", config: map[string]string{"variants": "thumb:0"}, want: []string{"variants", "16383"}},
		{name: "too wide", config: map[string]string{"variants": "thumb:16384"}, want: []string{"variants", "16383"}},
		{name: "duplicate variant", config: map[string]string{"variants": "thumb:400,thumb:800"}, want: []string{"variants", `"thumb"`, "twice"}},
		{name: "no variants", config: map[string]string{"variants": ""}, want: []string{"variants"}},
		{name: "too many variants", config: map[string]string{"variants": "a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,i:9,j:10,k:11"}, want: []string{"variants", "10"}},
		{name: "quality zero", config: map[string]string{"quality": "0"}, want: []string{"quality", "100"}},
		{name: "absolute prefix", config: map[string]string{"key_prefix": "/images/"}, want: []string{"key_prefix"}},
		{name: "uppercase slug", config: map[string]string{"fallback_slug": "Bird"}, want: []string{"fallback_slug"}},
		{name: "unknown setting", config: map[string]string{"bucket": "x"}, want: []string{"bucket"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
	want := map[string]string{"variants": "thumb:400,medium:1200,full:2400", "quality": "80", "key_prefix": "images/", "fallback_slug": "bird"}
	if diff := cmp.Diff(want, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]string{"bucket": "PHOTO_IMAGES_BUCKET"}, kind.Environment("PhotoImages")); diff != "" {
		t.Errorf("Environment() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]string{"sharp": catalog.Sharp}, kind.Dependencies); diff != "" {
		t.Errorf("Dependencies mismatch (-want +got):\n%s", diff)
	}
	if len(kind.Methods) != 1 || kind.Methods[0].Name != "Transform" || len(kind.Methods[0].Params) != 3 ||
		kind.Methods[0].Params[2].Type.String() != "map(string)" || kind.Methods[0].ReturnsOptional ||
		kind.Methods[0].Returns.String() != "map(string)" {
		t.Errorf("unexpected methods %+v", kind.Methods)
	}
}

func TestValidateAWSCodeBuildTrigger(t *testing.T) {
	kind, ok := Get(AWSCodeBuildTrigger)
	if !ok {
		t.Fatalf("Get(%q) not found", AWSCodeBuildTrigger)
	}
	tests := []struct {
		name   string
		config map[string]string
		want   []string // substrings of the error; nil for none
	}{
		{name: "empty config uses defaults", config: nil},
		{name: "most builds", config: map[string]string{"check_builds": "100"}},
		{name: "one build", config: map[string]string{"check_builds": "1"}},
		{name: "no builds", config: map[string]string{"check_builds": "0"}, want: []string{"check_builds", "100"}},
		{name: "too many builds", config: map[string]string{"check_builds": "101"}, want: []string{"check_builds", "100"}},
		{name: "not a number", config: map[string]string{"check_builds": "5); evil("}, want: []string{"check_builds", "whole number"}},
		{name: "unknown setting", config: map[string]string{"project": "site"}, want: []string{`"project"`, "check_builds"}},
		{name: "waits", config: map[string]string{"read_phase": "BUILD", "wait_seconds": "600"}},
		{name: "longest wait", config: map[string]string{"read_phase": "POST_BUILD", "wait_seconds": "900"}},
		{name: "no wait", config: map[string]string{"wait_seconds": "0"}},
		{name: "wait too long", config: map[string]string{"wait_seconds": "901"}, want: []string{"wait_seconds", "between 0 and 900"}},
		{name: "negative wait", config: map[string]string{"wait_seconds": "-1"}, want: []string{"wait_seconds", "between 0 and 900"}},
		{name: "wait not a number", config: map[string]string{"wait_seconds": "1); evil("}, want: []string{"wait_seconds", "whole number"}},
		{name: "phase before the buildspec", config: map[string]string{"read_phase": "QUEUED"}, want: []string{"read_phase", `"INSTALL"`}},
		{name: "phase not a phase", config: map[string]string{"read_phase": "BUILD\"); evil(\""}, want: []string{"read_phase"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := kind.Validate(tc.config)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %v", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Validate() = %q, want it to contain %q", err, w)
				}
			}
		})
	}
	if diff := cmp.Diff(map[string]string{"check_builds": "5", "read_phase": "INSTALL", "wait_seconds": "0"}, kind.Resolve(nil)); diff != "" {
		t.Errorf("Resolve(nil) mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]string{"project": "SITE_BUILD_PROJECT"}, kind.Environment("SiteBuild")); diff != "" {
		t.Errorf("Environment() mismatch (-want +got):\n%s", diff)
	}
	if len(kind.Methods) != 1 || kind.Methods[0].Name != "Start" || len(kind.Methods[0].Params) != 0 ||
		kind.Methods[0].ReturnsOptional || kind.Methods[0].Returns.String() != "map(string)" {
		t.Errorf("unexpected methods %+v", kind.Methods)
	}
}

func TestVariants(t *testing.T) {
	want := []Variant{{Name: "small", Width: 320}, {Name: "large_2x", Width: 4096}}
	if diff := cmp.Diff(want, Variants(" small:320 ,large_2x:4096")); diff != "" {
		t.Errorf("Variants() mismatch (-want +got):\n%s", diff)
	}
}

func TestDependencies(t *testing.T) {
	for _, name := range Names() {
		kind, _ := Get(name)
		for pkg, version := range kind.Dependencies {
			if err := NpmDependency(pkg, version); err != nil {
				t.Errorf("kind %q: %v", name, err)
			}
		}
		if name != AWSS3ImageTransform && len(kind.Dependencies) != 0 {
			t.Errorf("kind %q has dependencies %v, want none: it runs on Node alone", name, kind.Dependencies)
		}
	}
}

func TestNpmDependency(t *testing.T) {
	for _, ok := range [][2]string{{"sharp", "0.35.6"}, {"@img/sharp-linux-arm64", "1.3.5-rc.1"}, {"lodash.merge", "4.6.2"}} {
		if err := NpmDependency(ok[0], ok[1]); err != nil {
			t.Errorf("NpmDependency(%q, %q) = %v, want nil", ok[0], ok[1], err)
		}
	}
	for _, bad := range [][2]string{
		{"Sharp", "0.35.6"}, {"sharp; rm -rf /", "0.35.6"}, {"", "1.0.0"}, {"@img/", "1.0.0"},
		{"sharp", "^0.35.6"}, {"sharp", "latest"}, {"sharp", "0.35"}, {"sharp", "1.0.0 && evil"},
	} {
		if err := NpmDependency(bad[0], bad[1]); err == nil {
			t.Errorf("NpmDependency(%q, %q) = nil, want an error", bad[0], bad[1])
		}
	}
}
