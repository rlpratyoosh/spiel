package web_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var launchGameSlugs = []string{
	"wordle",
	"krillion",
	"wordbomb",
	"higherlower",
}

func TestWebPlugins_AllFourEmbeddedAndValid(t *testing.T) {
	webDir := requireWebDir(t)

	embedPath := filepath.Join(webDir, "embed.go")
	embedData, err := os.ReadFile(embedPath)
	if err != nil {
		t.Fatalf("missing web/embed.go: %v", err)
	}
	embedSrc := string(embedData)
	if !strings.Contains(embedSrc, "games/*") && !strings.Contains(embedSrc, "games/") {
		t.Errorf("web/embed.go must embed games/* assets")
	}

	exportDefaultRe := regexp.MustCompile(`(?m)\bexport\s+default\s*\{`)
	mountMethodRe := regexp.MustCompile(`\bmount\s*(?:\(|:\s*(?:async\s*)?(?:function\b|\())`)

	for _, slug := range launchGameSlugs {
		t.Run(slug, func(t *testing.T) {
			pluginDir := filepath.Join(webDir, "games", slug)
			gameJSPath := filepath.Join(pluginDir, "game.js")
			themeCSSPath := filepath.Join(pluginDir, "theme.css")

			jsData, err := os.ReadFile(gameJSPath)
			if err != nil {
				t.Fatalf("missing web/games/%s/game.js: %v", slug, err)
			}
			if len(strings.TrimSpace(string(jsData))) == 0 {
				t.Fatalf("web/games/%s/game.js must be non-empty", slug)
			}
			jsSrc := string(jsData)

			if !exportDefaultRe.MatchString(jsSrc) {
				t.Errorf("web/games/%s/game.js must export default object", slug)
			}
			slugRe := regexp.MustCompile(`\bslug\s*:\s*["'\x60]` + regexp.QuoteMeta(slug) + `["'\x60]`)
			if !slugRe.MatchString(jsSrc) {
				t.Errorf("web/games/%s/game.js must declare slug: %q", slug, slug)
			}
			wantThemeClass := "theme-" + slug
			themeClassRe := regexp.MustCompile(`\bthemeClass\s*:\s*["'\x60]` + regexp.QuoteMeta(wantThemeClass) + `["'\x60]`)
			if !themeClassRe.MatchString(jsSrc) {
				t.Errorf("web/games/%s/game.js must declare themeClass: %q", slug, wantThemeClass)
			}
			if !mountMethodRe.MatchString(jsSrc) {
				t.Errorf("web/games/%s/game.js must define a mount(containerEl, ctx) function", slug)
			}
			for _, hook := range []string{"update", "event", "unmount"} {
				hookRe := regexp.MustCompile(`\b` + hook + `\b`)
				if !hookRe.MatchString(jsSrc) {
					t.Errorf("web/games/%s/game.js mount() return value must implement %s", slug, hook)
				}
			}

			cssData, err := os.ReadFile(themeCSSPath)
			if err != nil {
				t.Fatalf("missing web/games/%s/theme.css: %v", slug, err)
			}
			if len(strings.TrimSpace(string(cssData))) == 0 {
				t.Fatalf("web/games/%s/theme.css must be non-empty", slug)
			}
			cssSrc := string(cssData)

			if !strings.Contains(cssSrc, "prefers-reduced-motion") {
				t.Errorf("web/games/%s/theme.css must honor prefers-reduced-motion", slug)
			}
			if !strings.Contains(cssSrc, wantThemeClass) && !strings.Contains(cssSrc, `data-game="`+slug+`"`) && !strings.Contains(cssSrc, `data-game='`+slug+`'`) {
				t.Errorf("web/games/%s/theme.css must scope styles to .%s or [data-game=%q]", slug, wantThemeClass, slug)
			}
		})
	}
}

func TestWebPlugins_SecurityHygiene(t *testing.T) {
	webDir := requireWebDir(t)

	sinkPatterns := []struct {
		name string
		re   *regexp.Regexp
	}{
		{name: "innerHTML", re: regexp.MustCompile(`\binnerHTML\b`)},
		{name: "outerHTML", re: regexp.MustCompile(`\bouterHTML\b`)},
		{name: "insertAdjacentHTML", re: regexp.MustCompile(`\binsertAdjacentHTML\b`)},
		{name: "document.write", re: regexp.MustCompile(`\bdocument\.write\b`)},
		{name: "inline style attribute", re: regexp.MustCompile(`(?i)\bstyle\s*=\s*["']`)},
		{name: "setAttribute style", re: regexp.MustCompile(`(?i)\bsetAttribute\s*\(\s*["'\x60]style["'\x60]`)},
		{name: "style tag", re: regexp.MustCompile(`(?i)<style\b`)},
	}
	externalURLRe := regexp.MustCompile(`(?i)(?:\burl\(\s*["']?https?://|@import\s+(?:url\s*\(\s*)?["']?https?://|\b(?:src|href)\s*=\s*["']?https?://|\bnew\s+Audio\s*\(\s*["'\x60]https?://)`)

	for _, slug := range launchGameSlugs {
		t.Run(slug, func(t *testing.T) {
			pluginDir := filepath.Join(webDir, "games", slug)
			files := walkWebFiles(t, pluginDir, ".js", ".css")
			for _, path := range files {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read %s: %v", path, err)
				}
				content := string(data)
				rel, _ := filepath.Rel(webDir, path)

				if strings.HasSuffix(path, ".js") {
					for _, p := range sinkPatterns {
						if p.re.MatchString(content) {
							t.Errorf("%s violates web security hygiene: contains %s", rel, p.name)
						}
					}
				}
				if externalURLRe.MatchString(content) {
					t.Errorf("%s contains forbidden external http/https asset URL", rel)
				}
			}
		})
	}
}
