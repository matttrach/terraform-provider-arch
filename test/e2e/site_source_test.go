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
// Astro components declare no functions in their frontmatter: they import, loop and print.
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
			problems = siteFrontmatterProblems(string(b))
		}
		for _, p := range problems {
			t.Errorf("%s has logic, which belongs in the presenter: %s", rel, p)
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
}
