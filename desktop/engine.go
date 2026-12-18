package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Read only non-secret config fields. Never open credentials.json in this process.
func provider(cli string) engine {
	e := engine{HasCLI: cli != "", HasKey: strings.TrimSpace(os.Getenv("GOON_API_KEY")) != ""}
	var cfg struct {
		Base     string `json:"baseUrl"`
		Model    string `json:"model"`
		Provider string `json:"provider"`
	}
	root := os.Getenv("XDG_CONFIG_HOME")
	if root == "" {
		if h, err := os.UserHomeDir(); err == nil {
			root = filepath.Join(h, ".config")
		}
	}
	if filepath.IsAbs(root) {
		if f, err := os.Open(filepath.Join(root, "goon", "config.json")); err == nil {
			_ = json.NewDecoder(io.LimitReader(f, 64*1024)).Decode(&cfg)
			f.Close()
		}
	}
	if v, ok := os.LookupEnv("GOON_PROVIDER"); ok {
		cfg.Provider = v
	}
	if cfg.Provider == "" {
		cfg.Provider = "openai-compatible"
	}
	if v, ok := os.LookupEnv("GOON_BASE_URL"); ok {
		cfg.Base = v
	}
	if v, ok := os.LookupEnv("GOON_MODEL"); ok {
		cfg.Model = v
	}
	u, err := url.Parse(strings.TrimSpace(cfg.Base))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || len(cfg.Base) > 512 {
		return e
	}
	ip := net.ParseIP(u.Hostname())
	local := strings.EqualFold(u.Hostname(), "localhost") || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return e
	}
	// For the browser and transmission receipt, show only the authority. The
	// backend pins the complete path locally; a provider URL path may contain a key.
	m := strings.TrimSpace(cfg.Model)
	if m == "" || len(m) > 160 || strings.IndexFunc(m, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return e
	}
	if cfg.Provider != "openai-compatible" && cfg.Provider != "openai-responses" && cfg.Provider != "anthropic" {
		return e
	}
	e.base = strings.TrimSpace(cfg.Base)
	e.provider = cfg.Provider
	e.Receipt = fmt.Sprintf("%x", sha256.Sum256([]byte(e.base+"\x00"+m+"\x00"+cfg.Provider)))
	e.Endpoint = u.Scheme + "://" + u.Host
	e.Model = m
	e.Configured = true
	return e
}

type reqTurn struct {
	Receipt   string `json:"receipt"`
	Session   string `json:"session"`
	Workspace string `json:"workspace"`
	Mode      string `json:"mode"`
	Action    string `json:"action"`
	Prompt    string `json:"prompt"`
	Endpoint  string `json:"endpoint"`
	Model     string `json:"model"`
}
type packet struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

var sessionPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,100}$`)

func (s *server) run(w http.ResponseWriter, r *http.Request) {
	var in reqTurn
	if !parse(w, r, &in) {
		return
	}
	if !sessionPattern.MatchString(in.Session) || len(in.Prompt) > 16000 {
		fail(w, 400, "Phiên không hợp lệ hoặc lời nhắn quá dài (tối đa 16 KB).")
		return
	}
	pctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	info := s.current(in.Mode == "live")
	p := info.Project
	if p.Path == "" || in.Workspace != p.Path {
		fail(w, 409, "Vui lòng chọn lại thư mục.")
		return
	}
	if in.Mode == "live" {
		if !info.Engine.HasCLI || !info.Engine.HasKey || !info.Engine.Configured || in.Endpoint != info.Engine.Endpoint || in.Model != info.Engine.Model || in.Receipt != info.Engine.Receipt {
			fail(w, 409, "Cấu hình CLI đã thay đổi hoặc chưa sẵn sàng. Kiểm tra lại kết nối.")
			return
		}
		if strings.TrimSpace(in.Prompt) == "" {
			fail(w, 400, "Nhập câu hỏi trước khi gửi.")
			return
		}
	} else if in.Mode != "local" || (in.Action != "overview" && in.Action != "entry" && in.Action != "tests") {
		fail(w, 400, "Chọn một trong ba tác vụ ngoại tuyến hoặc chuyển sang API.")
		return
	}
	s.mu.Lock()
	if s.busy || s.project.Path != p.Path {
		s.mu.Unlock()
		fail(w, 409, "Một lượt khác đang chạy hoặc thư mục đã đổi.")
		return
	}
	old := s.sessions[in.Session]
	if in.Mode == "live" && len(old.History) > 0 && (old.Project != p.Path || old.Provider != in.Receipt) {
		s.mu.Unlock()
		fail(w, 409, "Mở phiên mới sau khi đổi thư mục hoặc API.")
		return
	}
	s.busy = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.busy = false; s.mu.Unlock() }()
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.WriteHeader(200)
	enc := json.NewEncoder(w)
	emit := func(kind, body string) error {
		if err := pctx.Err(); err != nil {
			return err
		}
		if err := enc.Encode(packet{kind, body}); err != nil {
			return err
		}
		return http.NewResponseController(w).Flush()
	}
	if emit("status", "Đang xử lý…") != nil {
		return
	}
	if in.Mode == "local" {
		body, err := localAnswer(pctx, p, in.Action)
		if err != nil {
			_ = emit("error", "Không đọc được thư mục. Kiểm tra quyền truy cập.")
			return
		}
		_ = emit("done", body)
		return
	}
	var answer string
	payload := in.Prompt
	if len(old.History) > 0 {
		b, err := json.Marshal(struct {
			History  []pair `json:"previous_turns"`
			Question string `json:"current_question"`
		}{old.History, in.Prompt})
		if err != nil {
			_ = emit("error", "Không chuẩn bị được ngữ cảnh.")
			return
		}
		payload = "Conversation history and current user question (JSON):\n" + string(b)
	}
	err := cliRun(pctx, s.cli, p, payload, info.Engine, func(kind, txt string) error {
		if kind == "done" {
			answer = txt
		}
		return emit(kind, txt)
	})
	if err != nil {
		if pctx.Err() == nil {
			_ = emit("error", err.Error())
		}
		return
	}
	// The browser cannot supply previous turns or a CLI resume ID. Keep only
	// completed responses from this exact in-memory session + endpoint receipt.
	history := append(old.History, pair{in.Prompt, answer})
	for n := 0; n < len(history); n++ {
		if len(history[n].Answer) > 12000 {
			v := []rune(history[n].Answer)
			if len(v) > 3000 {
				v = v[len(v)-3000:]
			}
			history[n].Answer = string(v)
		}
	}
	for len(history) > 6 {
		history = history[1:]
	}
	for len(history) > 1 {
		b, _ := json.Marshal(history)
		if len(b) <= 40000 {
			break
		}
		history = history[1:]
	}
	s.mu.Lock()
	if _, exists := s.sessions[in.Session]; exists || len(s.sessions) < 128 {
		s.sessions[in.Session] = remoteSession{p.Path, in.Receipt, history}
	}
	s.mu.Unlock()
}

func cliRun(ctx context.Context, bin string, p project, prompt string, st engine, emit func(string, string) error) error {
	// Pin endpoint and model from the local Goon configuration, not browser data.
	// Snapshot once more just before starting in case the user changed configuration.
	fresh := provider(bin)
	if !fresh.Configured || !fresh.HasCLI || !fresh.HasKey || fresh.Receipt != st.Receipt {
		return errors.New("Cấu hình API đã đổi. Hãy kiểm tra kết nối rồi thử lại.")
	}
	base := fresh.base
	args := []string{"--studio", "--json", "--read-only", "--no-mcp", "--no-subagents", "--no-verify", "--no-event-log", "--no-tui", "--cwd", p.Path, "--provider", fresh.provider, "--model", st.Model}
	tmp, err := os.MkdirTemp("", "goon-studio-run-")
	if err != nil {
		return errors.New("Không tạo được thư mục tạm cho phiên.")
	}
	defer os.RemoveAll(tmp)
	job, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(job, bin, args...)
	prepareChild(cmd)
	cmd.Dir = p.Path
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Env = append(browserEnv(os.Environ()), "GOON_API_KEY="+os.Getenv("GOON_API_KEY"), "HOME="+tmp, "USERPROFILE="+tmp, "GOON_ALLOW_NET=0", "GOON_ALLOW_NET_HOSTS=", "GOON_MEMORY_ENABLED=0", "GOON_RAG_ENABLED=0", "GOON_EMBEDDER_PROVIDER=hash", "GOON_NOTIFY=0", "GOON_STUB=0", "GOON_STUDIO_BASE_URL="+base, "XDG_DATA_HOME="+tmp, "TEMP="+tmp, "TMP="+tmp, "TMPDIR="+tmp)
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	if e = cmd.Start(); e != nil {
		return errors.New("Không khởi động được goon. Kiểm tra tệp CLI đi kèm.")
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = cmd.Wait()
		}
	}()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 16384), 1<<20)
	seenDone := false
	var total int
	var terminal string
	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		total += len(scanner.Bytes())
		if total > 8<<20 {
			return errors.New("Đầu ra vượt giới hạn 8 MiB. Hãy thu hẹp câu hỏi.")
		}
		var ev struct {
			Type, Text, Message, Error string
			Denied                     bool
		}
		if e = json.Unmarshal(scanner.Bytes(), &ev); e != nil {
			continue
		}
		switch ev.Type {
		case "text":
			if e = emit("delta", ev.Text); e != nil {
				return e
			}
		case "done":
			if ev.Denied {
				return errors.New("CLI đã từ chối thao tác ở chế độ chỉ đọc.")
			}
			terminal = ev.Text
			seenDone = true
		case "error":
			return publicCLIError(ev.Message)
		}
		if ev.Error != "" {
			return publicCLIError(ev.Error)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if scanner.Err() != nil {
		return errors.New("Không đọc được luồng dữ liệu CLI.")
	}
	e = cmd.Wait()
	waited = true
	if e != nil {
		return errors.New("CLI kết thúc với lỗi. Kiểm tra phiên bản CLI đi kèm, API URL, model và GOON_API_KEY.")
	}
	if !seenDone {
		return errors.New("CLI kết thúc trước khi gửi xong phản hồi.")
	}
	if e = emit("done", terminal); e != nil {
		return e
	}
	return nil
}

// Error text may contain API keys, request bodies, local files, or provider URLs.
// Classify common failures without ever forwarding raw provider/CLI diagnostics.
func publicCLIError(s string) error {
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "missing") && (strings.Contains(l, "key") || strings.Contains(l, "setup")):
		return errors.New("Thiếu GOON_API_KEY. Đặt biến này và mở lại Goon Studio từ cùng terminal.")
	case strings.Contains(l, "401") || strings.Contains(l, "unauthor"):
		return errors.New("API từ chối xác thực. Kiểm tra GOON_API_KEY rồi mở lại Studio.")
	case strings.Contains(l, "429") || strings.Contains(l, "rate limit"):
		return errors.New("API đang giới hạn lượt gọi. Đợi một lúc rồi thử lại.")
	case strings.Contains(l, "timed out") || strings.Contains(l, "timeout"):
		return errors.New("API phản hồi quá chậm. Thử lại với câu hỏi ngắn hơn.")
	default:
		return fmt.Errorf("Không nhận được phản hồi từ CLI. Kiểm tra API URL, model và GOON_API_KEY trong terminal.")
	}
}
