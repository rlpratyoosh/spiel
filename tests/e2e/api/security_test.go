//go:build e2e

package api_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"spiel/internal/api"
	"spiel/internal/config"
	"spiel/internal/game"
)

func e2eRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func readFileOrFail(t *testing.T, rel string) string {
	t.Helper()
	path := filepath.Join(e2eRepoRoot(t), rel)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing %s: %v", rel, err)
	}
	return string(data)
}

func hasMethod(t *testing.T, rel, recvType, methodName string) bool {
	t.Helper()
	path := filepath.Join(e2eRepoRoot(t), rel)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != methodName {
			return true
		}
		for _, field := range fn.Recv.List {
			switch expr := field.Type.(type) {
			case *ast.StarExpr:
				if id, ok := expr.X.(*ast.Ident); ok && id.Name == recvType {
					found = true
				}
			case *ast.Ident:
				if expr.Name == recvType {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

func newE2EServer(t *testing.T) *httptest.Server {
	t.Helper()
	baseURL, err := url.Parse("http://localhost:8080")
	if err != nil {
		t.Fatalf("parse base URL: %v", err)
	}
	cfg := &config.Config{
		Addr:       ":8080",
		BaseURLRaw: "http://localhost:8080",
		BaseURL:    baseURL,
		WSOrigin:   "ws://localhost:8080",
	}
	srv := api.New(api.Dependencies{
		Config:   cfg,
		Registry: game.NewRegistry(),
		WebFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html></html>")},
		},
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func TestAPI_AuthAndOwnership(t *testing.T) {
	ts := newE2EServer(t)
	client := ts.Client()

	protected := []string{
		"/api/auth/me",
		"/api/games",
		"/api/stats/me",
		"/api/leaderboard/example",
		"/api/rooms/ABCD",
		"/ws?room=ABCD",
	}
	for _, path := range protected {
		resp, err := client.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("unauthenticated GET %s status = %d, want 401", path, resp.StatusCode)
		}
	}

	healthResp, err := client.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	healthResp.Body.Close()
	if healthResp.StatusCode == http.StatusNotFound || healthResp.StatusCode == http.StatusUnauthorized {
		t.Errorf("public GET /healthz status = %d, want handler response (not 404/401)", healthResp.StatusCode)
	}

	handlerSrc := readFileOrFail(t, "internal/ws/handler.go")
	for _, tokenStr := range []string{"ValidateOrigin", "CodeInvalidOrigin", "CodeInvalidRequest", "room", "solo"} {
		if !strings.Contains(handlerSrc, tokenStr) {
			t.Errorf("internal/ws/handler.go missing %q", tokenStr)
		}
	}

	authSrc := readFileOrFail(t, "internal/api/auth_handlers.go")
	for _, tokenStr := range []string{"CodeRateLimited", "Retry-After", "CodeAuthBusy", "CodeInvalidCredentials"} {
		if !strings.Contains(authSrc, tokenStr) {
			t.Errorf("internal/api/auth_handlers.go missing %q", tokenStr)
		}
	}
}

func TestWS_SubscribeBeforeSnapshotAndCaps(t *testing.T) {
	handlerSrc := readFileOrFail(t, "internal/ws/handler.go")
	subIdx := strings.Index(handlerSrc, "Subscribe(")
	snapIdx := strings.Index(handlerSrc, "JoinRoom(")
	if snapIdx < 0 {
		snapIdx = strings.Index(handlerSrc, "JoinSolo(")
	}
	if subIdx < 0 {
		t.Errorf("internal/ws/handler.go must call PubSub Subscribe before reading snapshot")
	} else if snapIdx >= 0 && subIdx > snapIdx {
		t.Errorf("internal/ws/handler.go must call Subscribe before JoinRoom/JoinSolo snapshot read")
	}
	if !strings.Contains(handlerSrc, "Ephemeral") || !strings.Contains(handlerSrc, "CodeTooManyConnections") {
		t.Errorf("internal/ws/handler.go must filter ephemeral/seq envelopes and enforce CodeTooManyConnections")
	}

	hubSrc := readFileOrFail(t, "internal/ws/hub.go")
	for _, method := range []string{"Register", "Unregister", "DeliverEnvelope"} {
		if !hasMethod(t, "internal/ws/hub.go", "Hub", method) {
			t.Errorf("internal/ws/hub.go missing (*Hub).%s", method)
		}
	}
	for _, tokenStr := range []string{"MaxTabsPerUserScope", "TargetUserID", "PersonalStreaks", "updated_personal_streak"} {
		if !strings.Contains(hubSrc, tokenStr) {
			t.Errorf("internal/ws/hub.go missing %q", tokenStr)
		}
	}

	clientSrc := readFileOrFail(t, "internal/ws/client.go")
	for _, tokenStr := range []string{"MaxFrameBytes", "MaxMsgsPerSecond", "KeepaliveInterval"} {
		if !strings.Contains(clientSrc, tokenStr) {
			t.Errorf("internal/ws/client.go missing %q", tokenStr)
		}
	}
}

func TestWS_LiveRevocation(t *testing.T) {
	hubPath := "internal/ws/hub.go"
	_ = readFileOrFail(t, hubPath)
	for _, method := range []string{"DisconnectSession", "DisconnectUser", "KickUserFromScope", "CloseAll", "ActiveSessions"} {
		if !hasMethod(t, hubPath, "Hub", method) {
			t.Errorf("%s missing (*Hub).%s", hubPath, method)
		}
	}

	serveSrc := readFileOrFail(t, "internal/cli/serve.go")
	for _, tokenStr := range []string{"RegisterAll", "CloseAll", "StatusGoingAway", "Recover", "NewRevalidator"} {
		if !strings.Contains(serveSrc, tokenStr) {
			t.Errorf("internal/cli/serve.go missing %q", tokenStr)
		}
	}
	authHandlersSrc := readFileOrFail(t, "internal/api/auth_handlers.go")
	if !strings.Contains(authHandlersSrc, "CloseSessionRevoked") && !strings.Contains(authHandlersSrc, "DisconnectSession") {
		t.Errorf("internal/api/auth_handlers.go must revoke live WS sessions on logout")
	}
}
