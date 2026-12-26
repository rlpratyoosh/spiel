package web_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func requireWebDir(t *testing.T) string {
	t.Helper()
	webDir := filepath.Join(repoRoot(t), "web")
	info, err := os.Stat(webDir)
	if err != nil {
		t.Fatalf("web directory missing: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("web path is not a directory: %s", webDir)
	}
	return webDir
}

func walkWebFiles(t *testing.T, webDir string, exts ...string) []string {
	t.Helper()
	allowed := make(map[string]bool, len(exts))
	for _, ext := range exts {
		allowed[strings.ToLower(ext)] = true
	}
	var files []string
	err := filepath.WalkDir(webDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if allowed[strings.ToLower(filepath.Ext(path))] {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", webDir, err)
	}
	if len(files) == 0 {
		t.Fatalf("no matching files (%v) found in %s", exts, webDir)
	}
	return files
}

func TestWebSecurity_NoUnsafeDOMSinks(t *testing.T) {
	webDir := requireWebDir(t)
	files := walkWebFiles(t, webDir, ".js", ".html")

	sinkPatterns := []struct {
		name string
		re   *regexp.Regexp
	}{
		{name: "innerHTML", re: regexp.MustCompile(`\binnerHTML\b`)},
		{name: "outerHTML", re: regexp.MustCompile(`\bouterHTML\b`)},
		{name: "insertAdjacentHTML", re: regexp.MustCompile(`\binsertAdjacentHTML\b`)},
		{name: "document.write", re: regexp.MustCompile(`\bdocument\.write\b`)},
		{name: "eval", re: regexp.MustCompile(`\beval\s*\(`)},
		{name: "new Function", re: regexp.MustCompile(`\bnew\s+Function\b`)},
		{name: ".style.", re: regexp.MustCompile(`\.style\s*\.`)},
		{name: "cssText", re: regexp.MustCompile(`\bcssText\b`)},
	}
	inlineScriptRe := regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script>`)

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		content := string(data)
		rel, _ := filepath.Rel(webDir, path)

		for _, sink := range sinkPatterns {
			if sink.re.MatchString(content) {
				t.Errorf("%s contains forbidden DOM sink %s", rel, sink.name)
			}
		}

		for _, match := range inlineScriptRe.FindAllStringSubmatch(content, -1) {
			if strings.TrimSpace(match[1]) != "" {
				t.Errorf("%s contains inline <script> tag with body", rel)
			}
		}
	}
}

func TestWebSecurity_NoInlineStylesOrTags(t *testing.T) {
	webDir := requireWebDir(t)
	files := walkWebFiles(t, webDir, ".js", ".html")

	forbidden := []struct {
		name string
		re   *regexp.Regexp
	}{
		{name: "inline style attribute", re: regexp.MustCompile(`(?i)\bstyle\s*=\s*["']`)},
		{name: "setAttribute style", re: regexp.MustCompile(`(?i)\bsetAttribute\s*\(\s*["'\x60]style["'\x60]`)},
		{name: "style tag", re: regexp.MustCompile(`(?i)<style\b`)},
	}

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		content := string(data)
		rel, _ := filepath.Rel(webDir, path)

		for _, rule := range forbidden {
			if rule.re.MatchString(content) {
				t.Errorf("%s violates style-src 'self' with %s", rel, rule.name)
			}
		}
	}
}

func TestWebSecurity_NoExternalAssetURLs(t *testing.T) {
	webDir := requireWebDir(t)
	files := walkWebFiles(t, webDir, ".js", ".html", ".css")

	forbidden := []struct {
		name string
		re   *regexp.Regexp
	}{
		{name: "external src tag", re: regexp.MustCompile(`(?i)<(?:script|img|audio|source)\b[^>]*\bsrc\s*=\s*["']?https?://`)},
		{name: "external link href", re: regexp.MustCompile(`(?i)<link\b[^>]*\bhref\s*=\s*["']?https?://`)},
		{name: "external audio constructor", re: regexp.MustCompile(`(?i)\bnew\s+Audio\s*\(\s*["'\x60]https?://`)},
		{name: "external css url()", re: regexp.MustCompile(`(?i)\burl\(\s*["']?https?://`)},
		{name: "external css @import", re: regexp.MustCompile(`(?i)@import\s+(?:url\s*\(\s*)?["']?https?://`)},
	}

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		content := string(data)
		rel, _ := filepath.Rel(webDir, path)

		for _, rule := range forbidden {
			if rule.re.MatchString(content) {
				t.Errorf("%s contains %s", rel, rule.name)
			}
		}
	}
}

func TestWebSecurity_ResponsiveAndMotionCSS(t *testing.T) {
	webDir := requireWebDir(t)
	cssDir := filepath.Join(webDir, "css")
	files := walkWebFiles(t, cssDir, ".css")

	var combined strings.Builder
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		combined.Write(data)
		combined.WriteByte('\n')
	}

	cssText := combined.String()
	if !strings.Contains(cssText, "100dvh") {
		t.Error("core shell CSS in web/css/ must use 100dvh for mobile viewport height")
	}
	if !strings.Contains(cssText, "prefers-reduced-motion") {
		t.Error("core shell CSS in web/css/ must honor prefers-reduced-motion")
	}
}

func TestWebEmbed_ShellFilesPresent(t *testing.T) {
	webDir := requireWebDir(t)

	embedPath := filepath.Join(webDir, "embed.go")
	embedData, err := os.ReadFile(embedPath)
	if err != nil {
		t.Fatalf("missing web/embed.go: %v", err)
	}
	embedSrc := string(embedData)
	for _, token := range []string{
		"package web",
		"//go:embed",
		"index.html",
		"favicon.svg",
		"css/*",
		"js/*",
		"js/components/*",
		"var FS embed.FS",
	} {
		if !strings.Contains(embedSrc, token) {
			t.Errorf("web/embed.go missing required declaration or pattern %q", token)
		}
	}

	requiredFiles := []string{
		"index.html",
		"favicon.svg",
		"css/tokens.css",
		"css/base.css",
		"css/hub.css",
		"css/lobby.css",
		"js/main.js",
		"js/api.js",
		"js/ws.js",
		"js/router.js",
		"js/store.js",
		"js/audio.js",
		"js/dom.js",
		"js/game_host.js",
		"js/components/config_form.js",
		"js/components/hub.js",
		"js/components/leaderboard.js",
		"js/components/lobby.js",
		"js/components/login.js",
		"js/components/scoreboard.js",
		"js/components/stats.js",
		"js/components/toast.js",
	}

	for _, rel := range requiredFiles {
		full := filepath.Join(webDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			t.Errorf("missing required shell file web/%s: %v", rel, err)
			continue
		}
		if info.IsDir() || info.Size() == 0 {
			t.Errorf("required shell file web/%s must be a non-empty file", rel)
		}
	}
}
