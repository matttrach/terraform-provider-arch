// Copyright matttrach 2026

package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestTSMethodName(t *testing.T) {
	for in, want := range map[string]string{
		"Save":     "save",
		"FindByID": "findByID",
		"URLFor":   "urlFor",
		"ID":       "id",
		"X":        "x",
		"HTTPGet":  "httpGet",
		"Get2":     "get2",
	} {
		if got := TSMethodName(in); got != want {
			t.Errorf("TSMethodName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMethodParamName(t *testing.T) {
	for in, want := range map[string]string{
		"photo_id": "photoId",
		"id":       "id",
		"type":     "type_",
		"ctx":      "ctx_",
		"fake":     "fake_",
		"fn":       "fn_",
	} {
		if got := MethodParamName(in); got != want {
			t.Errorf("MethodParamName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateMethods(t *testing.T) {
	str := FieldType{Kind: KindString}
	cases := []struct {
		name    string
		methods []Method
		err     string
	}{
		{"valid", []Method{{Name: "Save", Params: []Param{{Name: "photo_id", Type: str}}}, {Name: "FindByID"}}, ""},
		{"none", nil, ""},
		{"not exported", []Method{{Name: "save"}}, "exported identifier"},
		{"twice", []Method{{Name: "Save"}, {Name: "Save"}}, "declared twice"},
		{"clashes with a fake member", []Method{{Name: "Save"}, {Name: "SaveFunc"}}, "clash"},
		{"clashes in typescript", []Method{{Name: "URLFor"}, {Name: "UrlFor"}}, "clash"},
		{"constructor", []Method{{Name: "Constructor"}}, "reserved"},
		{"calls", []Method{{Name: "Calls"}}, "reserved"},
		{"bad param", []Method{{Name: "Save", Params: []Param{{Name: "PhotoID", Type: str}}}}, "snake_case"},
		{"duplicate param", []Method{{Name: "Save", Params: []Param{{Name: "a", Type: str}, {Name: "a", Type: str}}}}, "clash"},
		{"params clash in Go", []Method{{Name: "Save", Params: []Param{{Name: "photo_id", Type: str}, {Name: "photo_i_d", Type: str}}}}, "clash"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateMethods(tc.methods)
			if tc.err == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("expected an error containing %q, got %v", tc.err, err)
			}
		})
	}
}

func TestMethodRefsAndUses(t *testing.T) {
	photo := FieldType{Kind: KindRef, Ref: "Photo"}
	album := FieldType{Kind: KindList, Elem: &FieldType{Kind: KindRef, Ref: "Album"}}
	when := FieldType{Kind: KindTime}
	methods := []Method{
		{Name: "Save", Params: []Param{{Name: "photo", Type: photo}, {Name: "at", Type: when}}},
		{Name: "Albums", Returns: &album},
		{Name: "Find", Returns: &photo, ReturnsOptional: true},
	}
	if got := MethodRefs(methods); !slices.Equal(got, []string{"Album", "Photo"}) {
		t.Errorf("MethodRefs = %v", got)
	}
	if !MethodsUse(methods, KindTime) || MethodsUse(methods, KindMap) {
		t.Errorf("MethodsUse is wrong")
	}
	if !methods[1].HasResult() || methods[0].HasResult() {
		t.Errorf("HasResult is wrong")
	}
	if FakeName("PhotoRepository") != "FakePhotoRepository" {
		t.Errorf("FakeName is wrong")
	}
}
