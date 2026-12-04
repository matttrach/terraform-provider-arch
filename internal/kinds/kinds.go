// Copyright matttrach 2026

// Package kinds is the registry of adapter kinds. A kind generates a working adapter instead of
// one that only extends the port's Unimplemented<Port>. Each kind declares:
//   - the settings it takes from the adapter's `config`, which the provider checks at plan time,
//   - the environment variables the generated adapter reads at run time, for values that depend on
//     the deployment (a URL, a bucket name), so the infrastructure can set them,
//   - the port methods it implements, with their signatures; the port must declare them the same
//     way, which staging checks by type checking the target.
//
// Kinds are TypeScript only. The code each kind generates lives with the TypeScript generators
// (internal/ast/ts_ast), which have one renderer per kind here.
package kinds

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// HTTPJSON calls a JSON HTTP API with fetch.
const HTTPJSON = "http_json"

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
}

var stringType = ir.FieldType{Kind: ir.KindString}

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
			Check:       intBetween(1, 900000),
		}},
		Env: []EnvVar{{
			Key:         "base_url",
			Description: "The API's base URL. Request paths are appended to it.",
		}},
		Methods: []ir.Method{
			{Name: "Get", Params: []ir.Param{{Name: "path", Type: stringType}}, Returns: &stringType, ReturnsOptional: true},
			{Name: "Post", Params: []ir.Param{{Name: "path", Type: stringType}, {Name: "body", Type: stringType}}, Returns: &stringType},
		},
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

func intBetween(lo, hi int) func(string) error {
	return func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("%q is not a whole number", v)
		}
		if n < lo || n > hi {
			return fmt.Errorf("%d is not between %d and %d", n, lo, hi)
		}
		return nil
	}
}
