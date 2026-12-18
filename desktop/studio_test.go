package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderRequiresExplicitLocalChoice(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GOON_PROVIDER", "openai-compatible")
	t.Setenv("GOON_MODEL", "fixture")
	for _, bad := range []string{"", "https://user:p@fixture.test/v1", "https://fixture.test/v1?key=fake", "http://example.test/v1", "file:///tmp/data"} {
		t.Setenv("GOON_BASE_URL", bad)
		if provider("/trusted/goon").Configured {
			t.Errorf("accepted invalid URL %q", bad)
		}
	}
	t.Setenv("GOON_BASE_URL", "http://127.0.0.1:12345/fixture-secret")
	s := provider("/trusted/goon")
	j, _ := json.Marshal(s)
	if !s.Configured || s.Receipt == "" || strings.Contains(string(j), "fixture-secret") {
		t.Fatal("unexpected provider state")
	}
	t.Setenv("GOON_BASE_URL", "http://127.0.0.1:12345/a-different-path")
	if provider("/trusted/goon").Receipt == s.Receipt {
		t.Fatal("changed URL must invalidate receipt")
	}
}
func TestInventoryOnlyVisibleBoundedNames(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"src", "tests", ".git", "node_modules"} {
		if e := os.Mkdir(filepath.Join(dir, n), 0700); e != nil {
			t.Fatal(e)
		}
	}
	for _, n := range []string{"README.md", "src/main.rs", "tests/sample_test.go", "sample.key", ".git/private.go", "node_modules/index.js"} {
		if e := os.WriteFile(filepath.Join(dir, n), []byte("fixture-contents-never-in-report"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	_ = os.Symlink(t.TempDir(), filepath.Join(dir, "linked-away"))
	p := project{dir, "fixture"}
	x, e := scanProject(context.Background(), p)
	if e != nil || x.files != 3 || x.dirs != 2 {
		t.Fatalf("counts = %d/%d, err=%v", x.files, x.dirs, e)
	}
	for _, action := range []string{"overview", "entry", "tests"} {
		s, e := localAnswer(context.Background(), p, action)
		if e != nil || s == "" || strings.Contains(s, "fixture-contents") || strings.Contains(s, ".key") || strings.Contains(s, "linked-away") {
			t.Fatalf("%s: %q / %v", action, s, e)
		}
	}
}
func testServer(t *testing.T) *server {
	dir := t.TempDir()
	return &server{host: "127.0.0.1:43210", token: "fixture-local-token", project: project{dir, filepath.Base(dir)}, sessions: map[string]remoteSession{}, shutdown: func() {}}
}
func post(s *server, path, origin, host, key, ct, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://"+s.host+path, strings.NewReader(body))
	r.Host = host
	r.Header.Set("Origin", origin)
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	s.serve(w, r)
	return w
}
func localRequest(s *server, path, body string) *httptest.ResponseRecorder {
	return post(s, path, "http://"+s.host, s.host, s.token, "application/json", body)
}
func TestAPIOriginAndTokenRequired(t *testing.T) {
	s := testServer(t)
	for _, mt := range []struct{ origin, host, key string }{{"http://other.invalid", s.host, s.token}, {"", s.host, s.token}, {"http://" + s.host, "other.invalid", s.token}, {"http://" + s.host, s.host, "wrong"}} {
		w := post(s, "/api/state", mt.origin, mt.host, mt.key, "application/json", "{}")
		if w.Code != 403 {
			t.Errorf("unexpected status: %d", w.Code)
		}
	}
	good := localRequest(s, "/api/state", "{}")
	if good.Code != 200 || good.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("local state failed")
	}
	if w := post(s, "/api/state", "http://"+s.host, s.host, s.token, "text/plain", "{}"); w.Code != 415 {
		t.Fatal("expected JSON-only requests")
	}
	if w := localRequest(s, "/api/workspace", `{"path":"relative"}`); w.Code != 400 {
		t.Fatal("relative folder accepted")
	}
}
func TestOfflineAfterLiveSessionAndProviderPrivacy(t *testing.T) {
	s := testServer(t)
	t.Setenv("GOON_BASE_URL", "https://fixture.invalid/v1")
	t.Setenv("GOON_MODEL", "fixture")
	s.sessions["session-local"] = remoteSession{s.project.Path, "old", []pair{{"q", "a"}}}
	fields := reqTurn{Session: "session-local", Workspace: s.project.Path, Mode: "local", Action: "entry"}
	b, _ := json.Marshal(fields)
	if w := localRequest(s, "/api/run", string(b)); w.Code != 200 || !strings.Contains(w.Body.String(), `"type":"done"`) {
		t.Fatalf("local after live: %d %s", w.Code, w.Body.String())
	}
	if w := localRequest(s, "/api/state", "{}"); strings.Contains(w.Body.String(), "fixture.invalid") {
		t.Fatal("offline state exposes provider")
	}
	if w := localRequest(s, "/api/connection", "{}"); !strings.Contains(w.Body.String(), "fixture.invalid") {
		t.Fatal("explicit connection display missing provider")
	}
}
func TestCLIErrorOnlyShowsSafeCategories(t *testing.T) {
	for _, err := range []string{"401 secret-fake-token", "Oops https://invalid/secret-fake-token", "Missing X_KEY/secret-fake-token", "429 secret-fake-token"} {
		if strings.Contains(publicCLIError(err).Error(), "secret-fake-token") {
			t.Fatal("unsafe diagnostic")
		}
	}
}
func TestRealSidecarLocalProvider(t *testing.T) {
	bin := os.Getenv("GOON_TEST_CLI")
	if bin == "" {
		t.Skip("set GOON_TEST_CLI to the scoped Rust CLI for local-only integration")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("GOON_PROVIDER", "openai-compatible")
	t.Setenv("GOON_MODEL", "fixture")
	t.Setenv("GOON_KEY_ENV", "GOON_STUDIO_TEST_TOKEN")
	t.Setenv("GOON_API_KEY", "not-a-real-key-local-fixture")
	// These explicitly planted fake markers must not enter the provider request.
	for _, file := range []string{filepath.Join(home, "data", "goon", "memories.json"), filepath.Join(home, "repo", "AGENTS.md"), filepath.Join(home, "repo", "project", "AGENTS.md")} {
		if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(file, []byte(`[{"text":"DO_NOT_SEND_SCOPE_MARKER"}]`), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Mkdir(filepath.Join(home, "repo", ".git"), 0700); e != nil {
		t.Fatal(e)
	}
	p := project{filepath.Join(home, "repo", "project"), "project"}
	calls := make(chan string, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		msg, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		calls <- string(msg)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"id\":\"fixture\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Chào từ fixture\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	t.Setenv("GOON_BASE_URL", upstream.URL+"/v1")
	s := testServer(t)
	s.project = p
	s.cli = bin
	pr := provider(bin)
	for i, q := range []string{"Question A", "Question B"} {
		in := reqTurn{Session: "fixtureA123", Workspace: p.Path, Mode: "live", Prompt: q, Endpoint: pr.Endpoint, Model: pr.Model, Receipt: pr.Receipt}
		body, _ := json.Marshal(in)
		w := localRequest(s, "/api/run", string(body))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"type":"done"`) || !strings.Contains(w.Body.String(), "Chào từ fixture") {
			t.Fatalf("real sidecar response: %d %s", w.Code, w.Body.String())
		}
		select {
		case request := <-calls:
			if strings.Contains(request, "DO_NOT_SEND_SCOPE_MARKER") || !strings.Contains(request, q) || i == 1 && !strings.Contains(request, "Question A") {
				t.Fatal("unexpected context in provider request")
			}
		default:
			t.Fatal("real sidecar did not contact local fixture")
		}
	}
}

func TestBrowserLauncherDoesNotReceiveCredentials(t *testing.T) {
	env := browserEnv([]string{"PATH=/bin", "Display=:0", "GOON_API_KEY=not-a-real-key", "OPENAI_API_KEY=not-a-real-key", "CUSTOM_TOKEN=not-a-real-key"})
	if len(env) != 2 || strings.Contains(strings.Join(env, ";"), "not-a-real-key") {
		t.Fatalf("unexpected browser environment keys")
	}
}
