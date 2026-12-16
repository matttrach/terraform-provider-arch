// Copyright matttrach 2026

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/git"
)

// This file has no build tag: the guard runs with the acceptance tests, without AWS.

// siteScriptLine matches the lines a script in the site's source may have besides comments and
// blank lines: imports, and exports of what it imports, such as
// `export const GET = sitePresenter.sitemapXml;`.
var siteScriptLine = regexp.MustCompile(`^(import\s.*;|export const \w+ = [\w.]+;)$`)

// functionKeyword matches the function keyword.
var functionKeyword = regexp.MustCompile(`\bfunction\b`)

// clientImportLine matches the import lines a client script may have: named imports from a
// relative .mjs file, which is generated, never an npm package.
var clientImportLine = regexp.MustCompile(`^import\s*\{\s*(\w+(?:\s*,\s*\w+)*)\s*\}\s*from\s*"\.{1,2}/[\w./-]+\.mjs";$`)

// clientCallLine matches the one call a client script makes: an imported name called with
// string or number literals, such as `mount();`.
var clientCallLine = regexp.MustCompile(`^(\w+)\(((?:\s*(?:"[^"]*"|\d+)\s*,?)*)\);$`)

// clientScript is a <script> element of an Astro component: its attributes and its body.
type clientScript struct {
	attrs string
	body  string
}

// clientScripts returns the <script> elements in the template of an Astro component, after its
// frontmatter. A tag ends at the first > outside quotes and braces, so an expression attribute
// such as set:html={jsonLd} is part of it, and a tag ending in /> has no body.
func clientScripts(src string) []clientScript {
	if parts := strings.SplitN(src, "---", 3); len(parts) == 3 && strings.TrimSpace(parts[0]) == "" {
		src = parts[2]
	}
	var scripts []clientScript
	for {
		start := strings.Index(src, "<script")
		if start < 0 {
			return scripts
		}
		src = src[start+len("<script"):]
		end, depth, quote := -1, 0, rune(0)
		for i, r := range src {
			switch {
			case quote != 0:
				if r == quote {
					quote = 0
				}
			case r == '"' || r == '\'':
				quote = r
			case r == '{':
				depth++
			case r == '}':
				depth--
			case r == '>' && depth == 0:
				end = i
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			return append(scripts, clientScript{attrs: src})
		}
		attrs := src[:end]
		src = src[end+1:]
		if strings.HasSuffix(attrs, "/") {
			scripts = append(scripts, clientScript{attrs: strings.TrimSpace(strings.TrimSuffix(attrs, "/"))})
			continue
		}
		body, rest, found := strings.Cut(src, "</script>")
		scripts = append(scripts, clientScript{attrs: strings.TrimSpace(attrs), body: body})
		if !found {
			return scripts
		}
		src = rest
	}
}

// codeLines returns the lines of a script that aren't blank or comments, trimmed.
func codeLines(src string) []string {
	var lines []string
	inComment := false
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case inComment:
			inComment = !strings.Contains(line, "*/")
		case strings.HasPrefix(line, "/*"):
			inComment = !strings.Contains(line, "*/")
		case line == "", strings.HasPrefix(line, "//"):
		default:
			lines = append(lines, line)
		}
	}
	return lines
}

// hasAttr reports whether a tag's attributes have the given one, as a whole word.
func hasAttr(attrs, name string) bool {
	return regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(name) + `(\s|=|$)`).MatchString(attrs)
}

// siteClientScriptProblems returns the <script> elements of an Astro component that are logic.
// A script may be inline JSON-LD (is:inline, type="application/ld+json", set:html and no body),
// an inline script loaded from a file (is:inline, src and no body), or a script that Astro
// bundles whose body is only named imports from relative .mjs files and exactly one call of an
// imported name with literal arguments, such as `mount();`. So the only code the browser runs
// is generated.
func siteClientScriptProblems(src string) []string {
	var problems []string
	for _, script := range clientScripts(src) {
		tag := "<script " + script.attrs + ">"
		lines := codeLines(script.body)
		switch {
		case hasAttr(script.attrs, "is:inline"):
			jsonLD := strings.Contains(script.attrs, `type="application/ld+json"`) && hasAttr(script.attrs, "set:html")
			if (!jsonLD && !hasAttr(script.attrs, "src")) || len(lines) > 0 {
				problems = append(problems, tag+" is an inline script with code")
			}
		case script.attrs != "":
			// Astro doesn't bundle a script with attributes: it is inline.
			problems = append(problems, tag+" has attributes, so it is inline")
		default:
			imported := map[string]bool{}
			calls := 0
			for _, line := range lines {
				if m := clientImportLine.FindStringSubmatch(line); m != nil {
					for _, name := range strings.Split(m[1], ",") {
						imported[strings.TrimSpace(name)] = true
					}
					continue
				}
				if m := clientCallLine.FindStringSubmatch(line); m != nil && imported[m[1]] && calls == 0 {
					calls++
					continue
				}
				problems = append(problems, "client script: "+line)
			}
			if calls == 0 && len(lines) > 0 && len(problems) == 0 {
				problems = append(problems, "client script makes no call")
			}
		}
	}
	return problems
}

// siteScriptProblems returns the lines of a script that are logic: anything but comments, blank
// lines, imports and exports of an imported value.
func siteScriptProblems(src string) []string {
	var problems []string
	inComment := false
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case inComment:
			inComment = !strings.Contains(line, "*/")
		case strings.HasPrefix(line, "/*"):
			inComment = !strings.Contains(line, "*/")
		case line == "", strings.HasPrefix(line, "//"), siteScriptLine.MatchString(line):
		default:
			problems = append(problems, line)
		}
	}
	return problems
}

// siteFrontmatterProblems returns the lines of an Astro component's frontmatter that declare a
// function, with the function keyword or an arrow.
func siteFrontmatterProblems(src string) []string {
	parts := strings.SplitN(src, "---", 3)
	if len(parts) < 3 || strings.TrimSpace(parts[0]) != "" {
		return nil
	}
	var problems []string
	for _, line := range strings.Split(parts[1], "\n") {
		code, _, _ := strings.Cut(line, "//")
		if functionKeyword.MatchString(code) || strings.Contains(code, "=>") {
			problems = append(problems, strings.TrimSpace(line))
		}
	}
	return problems
}

// TestBirdSiteSourceHasNoLogic guards the bird photography site's source: the generated
// SitePresenter computes what the site prints, so its scripts only import and re-export, and its
// Astro components declare no functions in their frontmatter: they import, loop and print. Their
// client scripts only import generated code and call it once.
func TestBirdSiteSourceHasNoLogic(t *testing.T) {
	t.Parallel()

	// Ask git, not util.GetRepoRoot: make testacc sets REPO_ROOT relative to the use-case
	// packages, three directories under the root, and this package is two.
	repoRoot, err := filepath.Abs(git.GetRepoRoot(t))
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	src := filepath.Join(repoRoot, "examples", "use-cases", "bird_photography", "modules", "application", "site", "src")
	files := 0
	err = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		var problems []string
		switch filepath.Ext(path) {
		case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".jsx", ".tsx":
			problems = siteScriptProblems(string(b))
		case ".astro":
			problems = append(siteFrontmatterProblems(string(b)), siteClientScriptProblems(string(b))...)
		}
		for _, p := range problems {
			t.Errorf("%s has logic, which belongs in generated code: %s", rel, p)
		}
		files++
		return nil
	})
	if err != nil {
		t.Fatalf("Error reading %s: %s", src, err)
	}
	if files == 0 {
		t.Fatalf("Expected site source files in %s", src)
	}
}

// TestSiteSourceGuard checks the guard catches what the site used to have.
func TestSiteSourceGuard(t *testing.T) {
	t.Parallel()

	scripts := map[string]bool{
		"// A comment.\nimport { sitePresenter } from \"../presenter.mjs\";\n\nexport const GET = sitePresenter.sitemapXml;\n": true,
		"/*\n * A block comment.\n */\nexport const GET = sitePresenter.robotsTxt;\n":                                          true,
		"export function GET({ site }) {\n  return new Response(\"\");\n}\n":                                                   false,
		"export const photos = JSON.parse(readFileSync(\"photos.json\", \"utf8\"));\n":                                         false,
		"export const GET = () => sitePresenter.sitemapXml();\n":                                                               false,
	}
	for src, clean := range scripts {
		if got := len(siteScriptProblems(src)) == 0; got != clean {
			t.Errorf("Expected clean=%v for script:\n%s", clean, src)
		}
	}
	components := map[string]bool{
		"---\n// The home page.\nimport Layout from \"../Layout.astro\";\nconst { title } = sitePresenter.home();\n---\n\n{tiles.map((tile) => <li />)}\n": true,
		"---\nexport const getStaticPaths = sitePresenter.photoPages;\n---\n":                                                                              true,
		"---\nexport function getStaticPaths() {\n  return [];\n}\n---\n":                                                                                  false,
		"---\nconst tags = keywords.map((k) => k.trim());\n---\n":                                                                                          false,
	}
	for src, clean := range components {
		if got := len(siteFrontmatterProblems(src)) == 0; got != clean {
			t.Errorf("Expected clean=%v for component:\n%s", clean, src)
		}
	}
	page := "---\nimport { attributes } from \"../../upload.mjs\";\nconst root = attributes(process.env);\n---\n<div {...root}></div>\n"
	clientScripts := []struct {
		name   string
		script string
		clean  bool
	}{
		{"an import and one call", "<script>\n  // Mount the page.\n  import { mount } from \"../../upload.mjs\";\n  mount();\n</script>\n", true},
		{"a call with literals", "<script>\n  import { mount, other } from \"./upload.mjs\";\n  mount(\"UploadPage\", 2);\n</script>\n", true},
		{"inline JSON-LD", "<script slot=\"head\" type=\"application/ld+json\" is:inline set:html={jsonLd} />\n", true},
		{"an inline script from a file", "<script is:inline type=\"module\" src=\"/pagefind/pagefind-component-ui.js\"></script>\n", true},
		{"an inline module with code", "<script is:inline type=\"module\">\n  console.log(\"hi\");\n</script>\n", false},
		{"inline JSON-LD with a body", "<script type=\"application/ld+json\" is:inline>{\"@type\": \"ImageObject\"}</script>\n", false},
		{"a module script with attributes", "<script type=\"module\">\n  import { mount } from \"../../upload.mjs\";\n  mount();\n</script>\n", false},
		{"two calls", "<script>\n  import { mount } from \"../../upload.mjs\";\n  mount();\n  mount();\n</script>\n", false},
		{"two statements on a line", "<script>\n  import { mount } from \"../../upload.mjs\";\n  mount(); mount();\n</script>\n", false},
		{"an arrow", "<script>\n  import { mount } from \"../../upload.mjs\";\n  window.onload = () => mount();\n</script>\n", false},
		{"a DOM query", "<script>\n  import { mount } from \"../../upload.mjs\";\n  mount(document.querySelector(\"div\"));\n</script>\n", false},
		{"a listener", "<script>\n  import { mount } from \"../../upload.mjs\";\n  addEventListener(\"load\", mount);\n</script>\n", false},
		{"a fetch", "<script>\n  import { mount } from \"../../upload.mjs\";\n  fetch(\"/x\");\n</script>\n", false},
		{"an npm import", "<script>\n  import { mount } from \"some-npm-pkg\";\n  mount();\n</script>\n", false},
		{"a default import", "<script>\n  import mount from \"../../upload.mjs\";\n  mount();\n</script>\n", false},
		{"a .js import", "<script>\n  import { mount } from \"../../upload.js\";\n  mount();\n</script>\n", false},
		{"a call of a name it doesn't import", "<script>\n  import { mount } from \"../../upload.mjs\";\n  alert();\n</script>\n", false},
		{"a top-level await", "<script>\n  import { mount } from \"../../upload.mjs\";\n  await mount();\n</script>\n", false},
		{"a function", "<script>\n  import { mount } from \"../../upload.mjs\";\n  function go() {}\n  mount();\n</script>\n", false},
		{"only imports", "<script>\n  import { mount } from \"../../upload.mjs\";\n</script>\n", false},
		{"a variable argument", "<script>\n  import { mount } from \"../../upload.mjs\";\n  mount(root);\n</script>\n", false},
	}
	for _, tc := range clientScripts {
		t.Run(tc.name, func(t *testing.T) {
			problems := siteClientScriptProblems(page + tc.script)
			if got := len(problems) == 0; got != tc.clean {
				t.Errorf("Expected clean=%v, got problems %q for:\n%s", tc.clean, problems, tc.script)
			}
		})
	}
}
