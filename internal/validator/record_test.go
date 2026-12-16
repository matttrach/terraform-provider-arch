// Copyright matttrach 2026

package validator_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func mustFieldType(t *testing.T, s string) ir.FieldType {
	t.Helper()
	ft, err := ir.ParseFieldType(s)
	if err != nil {
		t.Fatal(err)
	}
	return ft
}

func TestCheckRecord(t *testing.T) {
	entity := ir.Entity{Name: "Photo", Fields: []ir.Field{
		{Name: "title", Type: mustFieldType(t, "string")},
		{Name: "width", Type: mustFieldType(t, "int")},
		{Name: "ratio", Type: mustFieldType(t, "double"), Optional: true},
		{Name: "public", Type: mustFieldType(t, "bool"), Optional: true},
		{Name: "taken_at", Type: mustFieldType(t, "time"), Optional: true},
		{Name: "keywords", Type: mustFieldType(t, "list(string)"), Optional: true},
		{Name: "sizes", Type: mustFieldType(t, "map(int)"), Optional: true},
		{Name: "times", Type: mustFieldType(t, "list(time)"), Optional: true},
		{Name: "camera", Type: mustFieldType(t, "Camera"), Optional: true},
	}, Constraints: []ir.Constraint{
		{Name: "width_positive", CEL: "width > 0"},
		{Name: "id_prefixed", CEL: `id.startsWith("p")`, Message: "the id needs a p"},
	}}
	valid := map[string]string{"pk": "p1", "title": "Robin", "width": "10"}
	with := func(kv ...string) map[string]string {
		r := map[string]string{}
		for k, v := range valid {
			r[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			if kv[i+1] == "<unset>" {
				delete(r, kv[i])
			} else {
				r[kv[i]] = kv[i+1]
			}
		}
		return r
	}
	cases := []struct {
		name   string
		record map[string]string
		want   string
	}{
		{"valid", valid, ""},
		{"all optional fields", with("ratio", "-1.5e3", "public", "false", "taken_at", "2024-02-29T23:59:59.123456789+05:30",
			"keywords", `["a","b"]`, "sizes", `{"s":1,"m":2.0}`, "times", `["2026-01-01T00:00:00Z"]`, "camera", `{"make":"x"}`), ""},
		{"empty optional fields", with("ratio", "", "keywords", ""), ""},
		{"missing", with("pk", "", "title", "<unset>"), "missing pk, title"},
		{"invalid int", with("width", "1.5"), "invalid width"},
		{"unsafe int", with("width", "9007199254740992"), "invalid width"},
		{"signed int", with("width", "+12"), ""},
		{"hex double", with("ratio", "0x10"), "invalid ratio"},
		{"infinite double", with("ratio", "Inf"), "invalid ratio"},
		{"overflowing double", with("ratio", "1e400"), "invalid ratio"},
		{"leading point double", with("ratio", ".5"), ""},
		{"bad bool", with("public", "yes"), "invalid public"},
		{"time without zone", with("taken_at", "2026-01-01T00:00:00"), "invalid taken_at"},
		{"time on no day", with("taken_at", "2026-02-29T00:00:00Z"), "invalid taken_at"},
		{"lowercase time", with("taken_at", "2026-01-01t00:00:00z"), "invalid taken_at"},
		{"bad list item", with("keywords", `["a",1]`), "invalid keywords"},
		{"null list", with("keywords", `null`), "invalid keywords"},
		{"not json", with("keywords", `[`), "invalid keywords"},
		{"fractional map value", with("sizes", `{"s":1.5}`), "invalid sizes"},
		{"bad nested time", with("times", `["yesterday"]`), "invalid times"},
		{"array ref", with("camera", `[]`), "invalid camera"},
		{"missing and invalid", with("title", "", "width", "x", "public", "1"), "missing title; invalid width, public"},
		{"first constraint", with("width", "0", "pk", "q1"), "Photo constraint width_positive does not hold"},
		{"custom message", with("pk", "q1"), "the id needs a p"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validator.CheckRecord(entity, "pk", tc.record)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Errorf("CheckRecord = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckRecordValueObject(t *testing.T) {
	entity := ir.Entity{Name: "Size", ValueObject: true, Fields: []ir.Field{
		{Name: "width", Type: mustFieldType(t, "int")},
	}}
	if err := validator.CheckRecord(entity, "", map[string]string{"width": "3"}); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	err := validator.CheckRecord(entity, "", map[string]string{})
	if err == nil || err.Error() != "missing width" {
		t.Errorf("CheckRecord = %v, want missing width", err)
	}
}

func TestRecordMessage(t *testing.T) {
	if got := validator.RecordMessage(nil, []string{"a"}); got != "invalid a" {
		t.Errorf("RecordMessage = %q", got)
	}
}
