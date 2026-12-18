// Goon Studio is a dependency-free, loopback-only desktop shell for goon.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var assets embed.FS

const version = "0.1.0"

type project struct {
	Path string `json:"path"`
	Name string `json:"name"`
}
type engine struct {
	HasKey     bool   `json:"hasKey"`
	Receipt    string `json:"receipt"`
	base       string
	provider   string
	Endpoint   string `json:"endpoint"`
	Model      string `json:"model"`
	Configured bool   `json:"configured"`
	HasCLI     bool   `json:"hasCLI"`
}
type state struct {
	Project project `json:"project"`
	Engine  engine  `json:"engine"`
	Picker  bool    `json:"picker"`
	Version string  `json:"version"`
}
type pair struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}
type remoteSession struct {
	Project, Provider string
	History           []pair
}
type server struct {
	host, token, cli string
	mu               sync.Mutex
	project          project
	sessions         map[string]remoteSession
	busy             bool
	shutdown         func()
	seen             time.Time
}

func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, code int, s string) { reply(w, code, map[string]string{"error": s}) }
func parse(w http.ResponseWriter, r *http.Request, v any) bool {
	typ, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || typ != "application/json" {
		fail(w, 415, "Yêu cầu phải dùng JSON.")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "Dữ liệu không hợp lệ hoặc quá dài.")
		return false
	}
	return true
}
func trustedCLI(override string) (string, error) {
	if override != "" && !filepath.IsAbs(override) {
		return "", errors.New("--cli must be an absolute path")
	}
	if override == "" {
		self, e := os.Executable()
		if e != nil {
			return "", e
		}
		name := "goon"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		override = filepath.Join(filepath.Dir(self), name)
	}
	info, e := os.Stat(override)
	if e != nil || !info.Mode().IsRegular() {
		return "", nil
	}
	return override, nil
}
func newProject(path string) (project, error) {
	if path == "" {
		return project{}, nil
	}
	if !localDrive(path) || !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return project{}, errors.New("Chọn một thư mục cục bộ bằng đường dẫn tuyệt đối.")
	}
	real, e := filepath.EvalSymlinks(filepath.Clean(path))
	if e != nil {
		return project{}, errors.New("Không tìm thấy thư mục hoặc không có quyền mở.")
	}
	if !localDrive(real) || strings.HasPrefix(real, `\\`) || strings.HasPrefix(real, "//") {
		return project{}, errors.New("Hãy chọn thư mục trên máy này.")
	}
	st, e := os.Stat(real)
	if e != nil || !st.IsDir() {
		return project{}, errors.New("Đường dẫn này không phải thư mục.")
	}
	return project{real, filepath.Base(real)}, nil
}
func (s *server) current(loadProvider bool) state {
	s.mu.Lock()
	p := s.project
	s.mu.Unlock()
	e := engine{HasCLI: s.cli != ""}
	if loadProvider {
		e = provider(s.cli)
	}
	return state{p, e, runtime.GOOS == "windows", version}
}
func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'none'")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Host != s.host {
		fail(w, 403, "Không phải địa chỉ Studio.")
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		switch name {
		case "index.html", "studio.css", "studio.js", "mark.svg":
		default:
			http.NotFound(w, r)
			return
		}
		content, e := fs.ReadFile(assets, "web/"+name)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
		if r.Method != "HEAD" {
			_, _ = w.Write(content)
		}
		return
	}
	if r.Method != "POST" {
		fail(w, 405, "Chỉ nhận POST.")
		return
	}
	if r.Header.Get("Origin") != "http://"+s.host || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.token)) != 1 {
		fail(w, 403, "Phiên Studio không hợp lệ. Mở lại ứng dụng.")
		return
	}
	s.mu.Lock()
	s.seen = time.Now()
	s.mu.Unlock()
	switch r.URL.Path {
	case "/api/state", "/api/connection":
		var x struct{}
		if parse(w, r, &x) {
			reply(w, 200, s.current(r.URL.Path == "/api/connection"))
		}
	case "/api/workspace", "/api/pick":
		var in struct {
			Path string `json:"path"`
		}
		if !parse(w, r, &in) {
			return
		}
		if r.URL.Path == "/api/pick" {
			var e error
			in.Path, e = chooseFolder()
			if e != nil {
				fail(w, 400, e.Error())
				return
			}
			if in.Path == "" {
				reply(w, 200, s.current(false))
				return
			}
		}
		p, e := newProject(in.Path)
		if e != nil || p.Path == "" {
			fail(w, 400, "Không mở được thư mục. Kiểm tra đường dẫn cục bộ và quyền truy cập.")
			return
		}
		s.mu.Lock()
		if s.busy {
			s.mu.Unlock()
			fail(w, 409, "Hãy dừng lượt đang chạy trước khi đổi thư mục.")
			return
		}
		s.project = p
		s.mu.Unlock()
		reply(w, 200, s.current(false))
	case "/api/run":
		s.run(w, r)
	case "/api/quit":
		var x struct{}
		if !parse(w, r, &x) {
			return
		}
		reply(w, 200, map[string]bool{"closed": true})
		_ = http.NewResponseController(w).Flush()
		s.shutdown()
	default:
		http.NotFound(w, r)
	}
}
func start() error {
	var workspace, cli, urlFile string
	var noOpen, showVersion bool
	flag.StringVar(&workspace, "workspace", "", "initial absolute local workspace directory")
	flag.StringVar(&cli, "cli", "", "trusted absolute goon executable (default: beside this app)")
	flag.BoolVar(&noOpen, "no-open", false, "do not launch a browser")
	flag.StringVar(&urlFile, "url-file", "", "write private startup link to a new file for local automation")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.Parse()
	if showVersion {
		fmt.Println("Goon Studio " + version)
		return nil
	}
	cwd, e := newProject(workspace)
	if e != nil {
		return e
	}
	bin, e := trustedCLI(cli)
	if e != nil {
		return e
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer ln.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	s := &server{host: ln.Addr().String(), token: token(), cli: bin, project: cwd, sessions: map[string]remoteSession{}, seen: time.Now(), shutdown: cancel}
	hs := &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024}
	defer hs.Close()
	url := "http://" + s.host + "/#" + s.token
	if urlFile != "" {
		f, e := os.OpenFile(urlFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = f.WriteString(url + "\n")
		ce := f.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		defer os.Remove(urlFile)
	}
	if !noOpen {
		if e := openApp(url); e != nil {
			return errors.New("Could not open your browser. Start Goon Studio with --no-open in a terminal.")
		}
	} else if urlFile == "" {
		fmt.Println(url)
	}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.mu.Lock()
				idle := !s.busy && time.Since(s.seen) > 15*time.Minute
				s.mu.Unlock()
				if idle {
					cancel()
				}
			}
		}
	}()
	return serveUntilShutdown(ctx, hs, ln, 4*time.Second)
}

// Cancellation first reaches request contexts, so a turn can stop and reap its
// CLI sidecar. Shutdown then waits for the handlers (and their cleanup) before
// the process exits, with a bound for a stalled browser or native folder dialog.
func serveUntilShutdown(ctx context.Context, hs *http.Server, ln net.Listener, grace time.Duration) error {
	hs.BaseContext = func(net.Listener) context.Context { return ctx }
	result := make(chan error, 1)
	go func() { result <- hs.Serve(ln) }()
	var err error
	select {
	case err = <-result:
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		shutdownErr := hs.Shutdown(deadline)
		if shutdownErr != nil {
			_ = hs.Close()
		}
		err = <-result
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func main() {
	if e := start(); e != nil {
		showFailure(e.Error())
		os.Exit(1)
	}
}

// Only browser startup dependencies cross the process boundary. A terminal
// that launched Studio may also contain API keys and unrelated credentials.
func browserEnv(environ []string) []string {
	allow := map[string]bool{"PATH": true, "SYSTEMROOT": true, "WINDIR": true, "HOME": true, "USER": true, "USERNAME": true, "USERPROFILE": true, "LOCALAPPDATA": true, "APPDATA": true, "PROGRAMDATA": true, "PROGRAMFILES": true, "PROGRAMFILES(X86)": true, "HOMEDRIVE": true, "HOMEPATH": true, "TEMP": true, "TMP": true, "TMPDIR": true, "LANG": true, "LC_ALL": true, "DISPLAY": true, "WAYLAND_DISPLAY": true, "XDG_RUNTIME_DIR": true, "XDG_CURRENT_DESKTOP": true, "DBUS_SESSION_BUS_ADDRESS": true, "XAUTHORITY": true, "DESKTOP_SESSION": true}
	out := []string{}
	for _, entry := range environ {
		n, _, ok := strings.Cut(entry, "=")
		if ok && allow[strings.ToUpper(n)] {
			out = append(out, entry)
		}
	}
	return out
}
func launch(cmd *exec.Cmd) error {
	cmd.Env = browserEnv(os.Environ())
	if e := cmd.Start(); e != nil {
		return e
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
func logFailure(msg string) { log.Print(msg) }
