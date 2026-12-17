// Copyright matttrach 2026

// Package kinds is the registry of adapter kinds. A kind generates a working adapter instead of
// one that only extends the port's Unimplemented<Port>. Each kind declares:
//   - the settings it takes from the adapter's `config`, which the provider checks at plan time,
//   - the environment variables the generated adapter reads at run time, for values that depend on
//     the deployment (a URL, a bucket name), so the infrastructure can set them,
//   - the port methods it implements, with their signatures; the port must declare them the same
//     way, which staging checks by type checking the target,
//   - whether the generated adapter runs in browsers, so a browser entry can use it.
//
// Kinds are TypeScript only. The code each kind generates lives with the TypeScript generators
// (internal/ast/ts_ast), which have one renderer per kind here.
package kinds

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/matttrach/terraform-provider-arch/internal/catalog"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// HTTPJSON calls a JSON HTTP API with fetch.
const HTTPJSON = "http_json"

// AWSS3Presign signs S3 presigned POSTs with node:crypto.
const AWSS3Presign = "aws_s3_presign"

// AWSS3PresignedUpload uploads a file to Amazon S3 with a presigned POST it asks a signer for, with
// fetch, in browsers too.
const AWSS3PresignedUpload = "aws_s3_presigned_upload"

// AWSCognitoAuth verifies Amazon Cognito JSON Web Tokens with node:crypto.
const AWSCognitoAuth = "aws_cognito_auth"

// AWSCognitoSRP signs users in to an Amazon Cognito user pool with SRP, with fetch and WebCrypto,
// in browsers too.
const AWSCognitoSRP = "aws_cognito_srp"

// AWSDynamoDBRepository stores string maps in an Amazon DynamoDB table with fetch and node:crypto.
const AWSDynamoDBRepository = "aws_dynamodb_repository"

// AWSS3ImageMetadata reads the IPTC, XMP and EXIF metadata of JPEGs in Amazon S3 with fetch and
// node:crypto.
const AWSS3ImageMetadata = "aws_s3_image_metadata"

// AWSS3ImageTransform resizes JPEGs in Amazon S3 into WebP variants with sharp, and stores them in
// Amazon S3 with fetch and node:crypto.
const AWSS3ImageTransform = "aws_s3_image_transform"

// AWSCodeBuildTrigger starts an AWS CodeBuild build, unless one is in progress, with fetch and
// node:crypto.
const AWSCodeBuildTrigger = "aws_codebuild_trigger"

// Setting is one key of an adapter's `config`.
type Setting struct {
	Name        string
	Description string
	Required    bool
	Default     string             // used when the key is missing; "" for none
	Check       func(string) error // nil accepts any value
}

// EnvVar is a value the generated adapter reads from the environment at run time. Its variable
// is named after the adapter and the key (see EnvName).
type EnvVar struct {
	Key         string // snake_case
	Description string
}

// Kind is one adapter kind.
type Kind struct {
	Name        string
	Description string
	Settings    []Setting
	Env         []EnvVar
	Methods     []ir.Method // the port methods the kind implements
	// Dependencies are the npm packages the generated adapter loads at run time, by name, with
	// their exact versions. A bundle leaves them out, so they are installed beside it.
	Dependencies map[string]string
	// Browser reports whether the generated adapter runs in browsers: it imports no node: module,
	// and declares the environment variables it reads in a static environment property, so a
	// browser entry passes them to its constructor instead of letting it read process.env.
	Browser bool
}

var (
	stringType          = ir.FieldType{Kind: ir.KindString}
	stringMapType       = ir.FieldType{Kind: ir.KindMap, Elem: &stringType}
	listOfStringMapType = ir.FieldType{Kind: ir.KindList, Elem: &stringMapType}
)

var registry = map[string]Kind{
	HTTPJSON: {
		Name: HTTPJSON,
		Description: "Calls a JSON HTTP API with `fetch`. `Get(path)` resolves to the response body, or to " +
			"nothing on a 404; `Post(path, body)` sends `body` as JSON and resolves to the response body. Any " +
			"other status that isn't 2xx rejects.",
		Settings: []Setting{{
			Name:        "timeout_ms",
			Description: "How long a request may take, in milliseconds, before it is aborted (1 to 900000).",
			Default:     "10000",
			Check:       intUpTo(900000),
		}},
		Env: []EnvVar{{
			Key:         "base_url",
			Description: "The API's base URL. Request paths are appended to it.",
		}},
		Methods: []ir.Method{
			{Name: "Get", Params: []ir.Param{{Name: "path", Type: stringType}}, Returns: &stringType, ReturnsOptional: true},
			{Name: "Post", Params: []ir.Param{{Name: "path", Type: stringType}, {Name: "body", Type: stringType}}, Returns: &stringType},
		},
		Browser: true,
	},
	AWSS3Presign: {
		Name: AWSS3Presign,
		Description: "Signs S3 presigned POSTs, so a browser uploads a file straight to a bucket. `PostUrl()` resolves to " +
			"the URL to POST the form to; `PresignPost(file_name, content_type)` resolves to the form's fields, with the key " +
			"`<key_prefix><timestamp>-<file_name>` (the file name reduced to letters, digits, `.`, `_` and `-`). The POST " +
			"is limited to one of `content_types` and to `max_bytes`, and `PresignPost` rejects any other content type. It " +
			"signs with the AWS credentials and region of the environment (`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, " +
			"`AWS_SESSION_TOKEN`, `AWS_REGION`), which AWS Lambda sets, or of the container credentials " +
			"endpoint, which CodeBuild and ECS set, using `node:crypto` and no AWS SDK. The " +
			"credentials need `s3:PutObject` on the bucket.",
		Settings: []Setting{
			{
				Name:        "content_types",
				Description: "The content types a POST may upload, separated by commas.",
				Default:     "image/jpeg",
				Check:       contentTypes,
			},
			{
				Name:        "max_bytes",
				Description: "The largest file a POST may upload, in bytes (1 to 5368709120).",
				Default:     "26214400",
				Check:       intUpTo(5368709120),
			},
			{
				Name:        "expires_seconds",
				Description: "How long a presigned POST is valid, in seconds (1 to 604800).",
				Default:     "900",
				Check:       intUpTo(604800),
			},
			{
				Name:        "key_prefix",
				Description: "The prefix of every key, such as a directory (letters, digits, `/`, `.`, `_` and `-`).",
				Default:     "uploads/",
				Check:       keyPrefix,
			},
		},
		Env: []EnvVar{{
			Key:         "bucket",
			Description: "The name of the bucket the POST uploads to.",
		}},
		Methods: []ir.Method{
			{Name: "PostUrl", Returns: &stringType},
			{Name: "PresignPost", Params: []ir.Param{{Name: "file_name", Type: stringType}, {Name: "content_type", Type: stringType}}, Returns: &stringMapType},
		},
	},
	AWSCognitoAuth: {
		Name: AWSCognitoAuth,
		Description: "Verifies the JSON Web Tokens an Amazon Cognito user pool issues. `Verify(token)` resolves to the token's " +
			"claims, each as a string (other values as JSON), or to nothing when the token is malformed, isn't signed " +
			"with one of the user pool's keys (RS256), has expired, or isn't a `token_use` token of the user pool and " +
			"app client. It fetches the user pool's public keys (JWKS) with `fetch` and caches them, and verifies with " +
			"`node:crypto` and no AWS SDK, so it needs no AWS credentials. A `lambda_http` composition root's " +
			"`entry.auth` names such an adapter to require a bearer token.",
		Settings: []Setting{{
			Name:        "token_use",
			Description: "The kind of token to accept: `id` or `access`.",
			Default:     "id",
			Check:       oneOf("id", "access"),
		}},
		Env: []EnvVar{
			{Key: "user_pool_id", Description: "The ID of the user pool, such as `us-west-2_aBc123`."},
			{Key: "client_id", Description: "The ID of the user pool's app client the tokens are issued to."},
		},
		Methods: []ir.Method{
			{Name: "Verify", Params: []ir.Param{{Name: "token", Type: stringType}}, Returns: &stringMapType, ReturnsOptional: true},
		},
	},
	AWSCognitoSRP: {
		Name: AWSCognitoSRP,
		Description: "Signs users in to an Amazon Cognito user pool with the Secure Remote Password protocol " +
			"(`USER_SRP_AUTH`), so the password never leaves the device. `SignIn(username, password)` resolves to the " +
			"user's `token_use` token, or to nothing when the username or password is wrong. It rejects when the user " +
			"pool asks for another step, such as a new password or MFA (\"unsupported challenge\"), and on any other " +
			"error. It calls the user pool's API with `fetch` and computes with `BigInt` and WebCrypto " +
			"(`crypto.subtle`), with no AWS SDK and no npm dependency, so it runs in browsers and needs no AWS " +
			"credentials. The app client needs `ALLOW_USER_SRP_AUTH` and no client secret.",
		Settings: []Setting{{
			Name:        "token_use",
			Description: "The token to resolve to: `id` or `access`.",
			Default:     "id",
			Check:       oneOf("id", "access"),
		}},
		Env: []EnvVar{
			{Key: "user_pool_id", Description: "The ID of the user pool, such as `us-west-2_aBc123`."},
			{Key: "client_id", Description: "The ID of the user pool's app client to sign in with."},
		},
		Methods: []ir.Method{
			{Name: "SignIn", Params: []ir.Param{{Name: "username", Type: stringType}, {Name: "password", Type: stringType}}, Returns: &stringType, ReturnsOptional: true},
		},
		Browser: true,
	},
	AWSDynamoDBRepository: {
		Name: AWSDynamoDBRepository,
		Description: "Stores items in an Amazon DynamoDB table. An item is a map of strings, with the table's hash key " +
			"(`key`) among them. `Put(item)` writes the item, replacing any with the same key; `Get(id)` resolves to " +
			"the item whose key is `id`, or to nothing; `List()` resolves to every item (a paginated scan with strongly consistent reads, so meant " +
			"for small tables). Attributes are stored as strings, and attributes of other types written elsewhere " +
			"read as JSON. It calls the DynamoDB API with `fetch`, signing with the AWS credentials and region of the " +
			"environment (`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`, `AWS_REGION`), which AWS " +
			"Lambda sets, or of the container credentials " +
			"endpoint, which CodeBuild and ECS set, using `node:crypto` and no AWS SDK; `AWS_ENDPOINT_URL_DYNAMODB` overrides the endpoint. The " +
			"credentials need `dynamodb:PutItem`, `dynamodb:GetItem` and `dynamodb:Scan` on the table, as used.",
		Settings: []Setting{{
			Name:        "key",
			Description: "The name of the table's hash key attribute, a string.",
			Default:     "id",
			Check:       attributeName,
		}},
		Env: []EnvVar{{Key: "table", Description: "The name of the table."}},
		Methods: []ir.Method{
			{Name: "Put", Params: []ir.Param{{Name: "item", Type: stringMapType}}},
			{Name: "Get", Params: []ir.Param{{Name: "id", Type: stringType}}, Returns: &stringMapType, ReturnsOptional: true},
			{Name: "List", Returns: &listOfStringMapType},
		},
	},
	AWSS3ImageMetadata: {
		Name: AWSS3ImageMetadata,
		Description: "Reads the metadata of JPEG photos in Amazon S3. `Describe(bucket, key)` gets the object and resolves " +
			"to a map of strings: `photo_id` (the first 12 hex digits of the SHA-1 of the key), `source_key`, `title` " +
			"(IPTC Object Name, then XMP `dc:title`, then EXIF Image Description, then a title made from the file name), " +
			"`description` (IPTC Caption, then XMP `dc:description`, then `Photograph of <title>`), `species` (the first " +
			"keyword, else the title), `species_slug` (the species in lowercase with runs of other characters than " +
			"`a-z` and `0-9` turned into `-`, else `fallback_slug`), `keywords` (a JSON array of the IPTC Keywords, else " +
			"the XMP `dc:subject`, species first and without duplicates), `taken_at` (EXIF Date Time Original, else the " +
			"current time) and, when the photo has them, `camera` (EXIF Make and Model), `lens` (EXIF Lens Model), " +
			"`width` and `height`. A file that isn't a JPEG, or has no metadata, gets the fallbacks. It reads the " +
			"metadata itself, with no image library, and calls S3 with `fetch`, signing with the AWS credentials and " +
			"region of the environment (`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`, " +
			"`AWS_REGION`), which AWS Lambda sets, or of the container credentials " +
			"endpoint, which CodeBuild and ECS set, using `node:crypto` and no AWS SDK; `AWS_ENDPOINT_URL_S3` overrides " +
			"the endpoint, with path-style URLs. The credentials need `s3:GetObject` on the objects.",
		Settings: []Setting{{
			Name:        "fallback_slug",
			Description: "The `species_slug` of a species with no letters or digits from `a-z` and `0-9` (lowercase words of `a-z` and `0-9` joined by `-`).",
			Default:     "bird",
			Check:       slug,
		}},
		Methods: []ir.Method{
			{Name: "Describe", Params: []ir.Param{{Name: "bucket", Type: stringType}, {Name: "key", Type: stringType}}, Returns: &stringMapType},
		},
	},
	AWSS3ImageTransform: {
		Name: AWSS3ImageTransform,
		Description: "Resizes photos in Amazon S3 into WebP variants for the web. `Transform(bucket, key, photo)` gets the " +
			"object, and for each of `variants` turns it upright (from its EXIF orientation), shrinks it to the " +
			"variant's width (never enlarging it), encodes it as WebP at `quality` with no metadata (so no EXIF or GPS " +
			"location is published), and puts it in the destination bucket at " +
			"`<key_prefix><species_slug>/<photo_id>-<variant>.webp`, with `Cache-Control: public, max-age=31536000, " +
			"immutable`. It resolves to `photo` with, for each variant, `<variant>_key`, `<variant>_width` and " +
			"`<variant>_height` added, so a use case can record the result. `photo_id` and `species_slug` come from " +
			"`photo`, such as the record of an `aws_s3_image_metadata` adapter; a missing or unsafe `photo_id` is the " +
			"first 12 hex digits of the SHA-1 of the key, and a missing or unsafe `species_slug` is `fallback_slug`. " +
			"It resizes with sharp, which it loads at run time: install it beside the bundle by giving the adapter's " +
			"`dependencies` to the composition root's `dependencies`. It calls S3 with `fetch`, signing with the AWS " +
			"credentials and region of the environment (`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, " +
			"`AWS_SESSION_TOKEN`, `AWS_REGION`), which AWS Lambda sets, or of the container credentials " +
			"endpoint, which CodeBuild and ECS set, using `node:crypto` and no AWS SDK; " +
			"`AWS_ENDPOINT_URL_S3` overrides the endpoint, with path-style URLs. The credentials need `s3:GetObject` " +
			"on the originals and `s3:PutObject` on the destination bucket. Large photos need memory: give the " +
			"function at least 1024 MB.",
		Settings: []Setting{
			{
				Name:        "variants",
				Description: "The variants to make, separated by commas, each a name (lowercase letters, digits and `_`, starting with a letter) and a width in pixels (1 to 16383), such as `thumb:400`; at most 10.",
				Default:     "thumb:400,medium:1200,full:2400",
				Check:       variants,
			},
			{
				Name:        "quality",
				Description: "The WebP quality (1 to 100).",
				Default:     "80",
				Check:       intUpTo(100),
			},
			{
				Name:        "key_prefix",
				Description: "The prefix of every key, such as a directory (letters, digits, `/`, `.`, `_` and `-`).",
				Default:     "images/",
				Check:       keyPrefix,
			},
			{
				Name:        "fallback_slug",
				Description: "The `species_slug` of a photo without a usable one (lowercase words of `a-z` and `0-9` joined by `-`).",
				Default:     "bird",
				Check:       slug,
			},
		},
		Env: []EnvVar{{
			Key:         "bucket",
			Description: "The name of the bucket the variants are put in.",
		}},
		Methods: []ir.Method{
			{Name: "Transform", Params: []ir.Param{{Name: "bucket", Type: stringType}, {Name: "key", Type: stringType}, {Name: "photo", Type: stringMapType}}, Returns: &stringMapType},
		},
		Dependencies: map[string]string{"sharp": catalog.Sharp},
	},
	AWSCodeBuildTrigger: {
		Name: AWSCodeBuildTrigger,
		Description: "Starts a build of an AWS CodeBuild project, unless one is in progress. `Start()` lists the " +
			"project's latest builds, checks the `check_builds` newest of them, and starts a build only if none is " +
			"in progress (queued or running). It resolves to `started` (`true` or `false`) and `build_id`: the " +
			"build it started, or the one in progress. When the project's concurrent build limit refuses the build, " +
			"it resolves to `started` `false` with an empty `build_id`. So a burst of events starts one build, which " +
			"reads the data when it runs; a change made while a build runs waits for the next `Start()`, unless " +
			"`wait_seconds` is set. Then a build in progress counts only if it hasn't reached `read_phase`, the " +
			"buildspec phase that reads the data, and none of its phases failed, as it will read data written before " +
			"`Start()`. A build at or past `read_phase` may have read the data already, so `Start()` checks every 10 " +
			"seconds until it ends and then starts the next build (or finds the one another caller just started), and " +
			"rejects after `wait_seconds`, so the caller's timeout must be longer. So every change is read by a build " +
			"that starts after it, and a burst during a build starts exactly one more. It calls " +
			"the CodeBuild API with `fetch`, signing with the AWS credentials and region of the environment " +
			"(`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`, `AWS_REGION`), which AWS Lambda " +
			"sets, or of the container credentials " +
			"endpoint, which CodeBuild and ECS set, using `node:crypto` and no AWS SDK; `AWS_ENDPOINT_URL_CODEBUILD` overrides the endpoint. The " +
			"credentials need `codebuild:ListBuildsForProject`, `codebuild:BatchGetBuilds` and " +
			"`codebuild:StartBuild` on the project.",
		Settings: []Setting{
			{
				Name:        "check_builds",
				Description: "How many of the project's newest builds to check for one in progress (1 to 100).",
				Default:     "5",
				Check:       intUpTo(100),
			},
			{
				Name: "read_phase",
				Description: "The buildspec phase whose commands read the data: `INSTALL`, `PRE_BUILD`, `BUILD` or " +
					"`POST_BUILD`. Only used with `wait_seconds`.",
				Default: "INSTALL",
				Check:   oneOf("INSTALL", "PRE_BUILD", "BUILD", "POST_BUILD"),
			},
			{
				Name: "wait_seconds",
				Description: "How long `Start()` may wait for a build past `read_phase` to end, in seconds (0 to 900). " +
					"0 doesn't wait: a build in progress counts, whatever its phase.",
				Default: "0",
				Check:   intBetween(0, 900),
			},
		},
		Env: []EnvVar{{Key: "project", Description: "The name of the CodeBuild project."}},
		Methods: []ir.Method{
			{Name: "Start", Returns: &stringMapType},
		},
	},
	AWSS3PresignedUpload: {
		Name: AWSS3PresignedUpload,
		Description: "Uploads a file to Amazon S3 with a presigned POST, from a browser. `Send(token, file_name, content_type, " +
			"file_url)` POSTs `{\"file_name\", \"content_type\"}` with `Authorization: Bearer <token>` to the signer, such as a " +
			"`lambda_http` composition root whose use case answers an `aws_s3_presign` adapter's `url` and `fields`. It " +
			"resolves to nothing when the signer answers 401, so the use case can treat the token as expired, and rejects " +
			"with the signer's message when it answers 400. It then reads the file from `file_url` (such as a `blob:` URL " +
			"of a file the user picked) and POSTs the form to `url`, with the fields first and the file last, as S3 " +
			"requires. It resolves to the form's `key`, and rejects with S3's code and message on any status but 201 or " +
			"204. It uses `fetch` and `FormData`, with no AWS SDK and no npm dependency, so it runs in browsers and needs " +
			"no AWS credentials. The signer and the bucket must allow the page's origin (CORS).",
		Settings: []Setting{{
			Name:        "timeout_ms",
			Description: "How long a send may take, from asking the signer to S3's answer, in milliseconds, before it is aborted (1 to 900000).",
			Default:     "120000",
			Check:       intUpTo(900000),
		}},
		Env: []EnvVar{{
			Key:         "signer_url",
			Description: "The URL of the signer, which answers a presigned POST's `url` and `fields`.",
		}},
		Methods: []ir.Method{
			{Name: "Send", Params: []ir.Param{
				{Name: "token", Type: stringType},
				{Name: "file_name", Type: stringType},
				{Name: "content_type", Type: stringType},
				{Name: "file_url", Type: stringType},
			}, Returns: &stringType, ReturnsOptional: true},
		},
		Browser: true,
	},
}

// Names lists the kinds, sorted.
func Names() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// BrowserNames lists the kinds whose adapters run in browsers (Kind.Browser), sorted.
func BrowserNames() []string {
	var names []string
	for _, name := range Names() {
		if registry[name].Browser {
			names = append(names, name)
		}
	}
	return names
}

// Get returns the kind called name.
func Get(name string) (Kind, bool) {
	kind, ok := registry[name]
	return kind, ok
}

// Validate checks an adapter's config against the kind's settings: every key must be a setting,
// required settings must be given, and each value must pass its setting's check.
func (k Kind) Validate(config map[string]string) error {
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(config)) {
		s, ok := k.setting(key)
		if !ok {
			errs = append(errs, fmt.Errorf("the %s kind has no setting %q; its settings are: %s", k.Name, key, k.settingNames()))
			continue
		}
		if s.Check != nil {
			if err := s.Check(config[key]); err != nil {
				errs = append(errs, fmt.Errorf("setting %q: %w", key, err))
			}
		}
	}
	for _, s := range k.Settings {
		if _, ok := config[s.Name]; s.Required && !ok {
			errs = append(errs, fmt.Errorf("the %s kind's setting %q is required", k.Name, s.Name))
		}
	}
	return errors.Join(errs...)
}

// Resolve returns config with the defaults of the settings it doesn't give.
func (k Kind) Resolve(config map[string]string) map[string]string {
	resolved := map[string]string{}
	for _, s := range k.Settings {
		if s.Default != "" {
			resolved[s.Name] = s.Default
		}
	}
	for key, value := range config {
		resolved[key] = value
	}
	return resolved
}

// Environment maps each of the kind's env keys to its variable name for the adapter.
func (k Kind) Environment(adapter string) map[string]string {
	env := make(map[string]string, len(k.Env))
	for _, e := range k.Env {
		env[e.Key] = EnvName(adapter, e.Key)
	}
	return env
}

// EnvName is the environment variable an adapter reads key from: the adapter's name and the key in
// SCREAMING_SNAKE_CASE, such as WEATHER_API_BASE_URL for WeatherApi (or WeatherAPI) and base_url.
func EnvName(adapter string, key string) string {
	runes := []rune(adapter)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if prev != '_' && (unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower)) {
				b.WriteRune('_')
			}
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String() + "_" + strings.ToUpper(key)
}

func (k Kind) setting(name string) (Setting, bool) {
	for _, s := range k.Settings {
		if s.Name == name {
			return s, true
		}
	}
	return Setting{}, false
}

func (k Kind) settingNames() string {
	if len(k.Settings) == 0 {
		return "none"
	}
	names := make([]string, 0, len(k.Settings))
	for _, s := range k.Settings {
		names = append(names, s.Name)
	}
	return strings.Join(names, ", ")
}

// intUpTo accepts a whole number from 1 to hi.
func intUpTo(hi int64) func(string) error {
	return intBetween(1, hi)
}

// intBetween accepts a whole number from lo to hi.
func intBetween(lo, hi int64) func(string) error {
	return func(v string) error {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return fmt.Errorf("%q is not a whole number", v)
		}
		if n < lo || n > hi {
			return fmt.Errorf("%d is not between %d and %d", n, lo, hi)
		}
		return nil
	}
}

// oneOf accepts one of values.
func oneOf(values ...string) func(string) error {
	return func(v string) error {
		if slices.Contains(values, v) {
			return nil
		}
		quoted := make([]string, len(values))
		for i, value := range values {
			quoted[i] = strconv.Quote(value)
		}
		return fmt.Errorf("%q is not one of %s", v, strings.Join(quoted, ", "))
	}
}

var (
	contentTypePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9!#$&^_.+-]*/[a-z0-9][a-z0-9!#$&^_.+-]*$`)
	keyPrefixPattern     = regexp.MustCompile(`^[A-Za-z0-9/._-]*$`)
	attributeNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,254}$`)
	slugPattern          = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// slug accepts lowercase words of a-z and 0-9 joined by single dashes, of at most 64 characters.
func slug(v string) error {
	if !slugPattern.MatchString(v) || len(v) > 64 {
		return fmt.Errorf("%q must be lowercase words of a-z and 0-9 joined by '-', such as bird, of at most 64 characters", v)
	}
	return nil
}

// attributeName accepts a DynamoDB attribute name made of letters, digits, '_', '.' and '-', which
// starts with a letter or '_', of at most 255 characters.
func attributeName(v string) error {
	if !attributeNamePattern.MatchString(v) {
		return fmt.Errorf("%q must use only letters, digits, '_', '.' and '-', start with a letter or '_', and be at most 255 characters", v)
	}
	return nil
}

// ContentTypes splits a content_types setting into its content types.
func ContentTypes(v string) []string {
	var types []string
	for _, t := range strings.Split(v, ",") {
		types = append(types, strings.TrimSpace(t))
	}
	return types
}

// contentTypes accepts a comma-separated list of lowercase content types, such as image/jpeg.
func contentTypes(v string) error {
	for _, t := range ContentTypes(v) {
		if !contentTypePattern.MatchString(t) {
			return fmt.Errorf("%q is not a lowercase content type, such as image/jpeg", t)
		}
	}
	return nil
}

// keyPrefix accepts an S3 key prefix made of letters, digits, '/', '.', '_' and '-', which must
// not start with '/'.
func keyPrefix(v string) error {
	if !keyPrefixPattern.MatchString(v) || strings.HasPrefix(v, "/") || len(v) > 512 {
		return fmt.Errorf("%q must use only letters, digits, '/', '.', '_' and '-', not start with '/', and be at most 512 characters", v)
	}
	return nil
}

// Variant is one image variant of a variants setting.
type Variant struct {
	Name  string
	Width int
}

var variantPattern = regexp.MustCompile(`^([a-z][a-z0-9_]{0,31}):([0-9]{1,5})$`)

// Variants parses a variants setting, which variants has checked, such as "thumb:400,full:2400".
func Variants(v string) []Variant {
	var list []Variant
	for _, part := range strings.Split(v, ",") {
		m := variantPattern.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			continue
		}
		width, _ := strconv.Atoi(m[2])
		list = append(list, Variant{Name: m[1], Width: width})
	}
	return list
}

// variants accepts 1 to 10 comma-separated variants, each a distinct name of lowercase letters,
// digits and '_' that starts with a letter, a ':' and a width of 1 to 16383 pixels (WebP's limit).
func variants(v string) error {
	parts := strings.Split(v, ",")
	if len(parts) > 10 {
		return fmt.Errorf("%q has %d variants; at most 10 are allowed", v, len(parts))
	}
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		m := variantPattern.FindStringSubmatch(part)
		if m == nil {
			return fmt.Errorf("%q is not a variant name (lowercase letters, digits and '_', starting with a letter) and a width, such as thumb:400", part)
		}
		if width, _ := strconv.Atoi(m[2]); width < 1 || width > 16383 {
			return fmt.Errorf("the width of %q is not between 1 and 16383", part)
		}
		if seen[m[1]] {
			return fmt.Errorf("the variant %q is given twice", m[1])
		}
		seen[m[1]] = true
	}
	return nil
}

var (
	npmNamePattern    = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
	npmVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
)

// NpmDependency accepts an npm package name, lowercase and maybe scoped, at an exact version, so
// both are safe to write into a command.
func NpmDependency(name, version string) error {
	if !npmNamePattern.MatchString(name) || len(name) > 214 {
		return fmt.Errorf("%q is not an npm package name, such as sharp or @img/sharp-linux-arm64", name)
	}
	if !npmVersionPattern.MatchString(version) {
		return fmt.Errorf("the version %q of %s is not an exact version, such as 0.35.6", version, name)
	}
	return nil
}
