// Package daemonrpc provides a lightweight authenticated localhost HTTP RPC
// channel between the headless `evwatch daemon` engine and `evwatch-gui`.
// When a desktop daemon is running, the GUI delegates polling/auto-stop to it
// and displays live status and daemon logs (just like EasyTier core + GUI).
// On mobile or when no daemon is running, Discover returns nil and GUI falls
// back to its built-in polling loop seamlessly.
package daemonrpc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const infoFileName = "daemon_rpc.json"

type Info struct {
	Addr    string `json:"addr"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
	Version string `json:"version"`
}

type LogEntry struct {
	Seq      int      `json:"seq"`
	Time     string   `json:"time"`
	Tag      string   `json:"tag"`
	Msg      string   `json:"msg"`
	Channels []string `json:"channels,omitempty"`
	PushOK   bool     `json:"push_ok,omitempty"`
}

type Status struct {
	OK         bool   `json:"ok"`
	PID        int    `json:"pid"`
	Version    string `json:"version"`
	Active     bool   `json:"active"`
	PollMode   string `json:"poll_mode,omitempty"`
	LastTickAt int64  `json:"last_tick_at"`
	// SupportsSczx reports that this daemon can poll the 闪充智行 (sczx) BMS
	// source and writes its snapshot for the GUI. Older daemons omit it.
	SupportsScxz bool       `json:"supports_sczx,omitempty"`
	Logs         []LogEntry `json:"logs,omitempty"`
}

type Server struct {
	infoPath  string
	token     string
	version   string
	ln        net.Listener
	srv       *http.Server
	onRefresh func()

	mu         sync.Mutex
	active     bool
	pollMode   string
	lastTickAt int64
	nextSeq    int
	logs       []LogEntry
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NewServer starts the localhost RPC server and writes daemon_rpc.json in dir.
func NewServer(dir, version string, onRefresh func()) (*Server, error) {
	tok, err := randomToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{
		infoPath:  filepath.Join(dir, infoFileName),
		token:     tok,
		version:   version,
		ln:        ln,
		onRefresh: onRefresh,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ping", s.withAuth(s.handlePing))
	mux.HandleFunc("/v1/status", s.withAuth(s.handleStatus))
	mux.HandleFunc("/v1/refresh", s.withAuth(s.handleRefresh))
	s.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	info := Info{
		Addr:    ln.Addr().String(),
		Token:   tok,
		PID:     os.Getpid(),
		Version: version,
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	_ = os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(s.infoPath, b, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	go func() {
		_ = s.srv.Serve(ln)
	}()
	return s, nil
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	want := "Bearer " + s.token
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"pid":     os.Getpid(),
		"version": s.version,
	})
}

func (s *Server) snapshotStatus() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	logs := append([]LogEntry(nil), s.logs...)
	return Status{
		OK:           true,
		PID:          os.Getpid(),
		Version:      s.version,
		Active:       s.active,
		PollMode:     s.pollMode,
		LastTickAt:   s.lastTickAt,
		SupportsScxz: true,
		Logs:         logs,
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.snapshotStatus())
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.onRefresh != nil {
		s.onRefresh()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.snapshotStatus())
}

// AddLog appends a structured log entry (capped at 200 items) for GUI display.
func (s *Server) AddLog(tag, msg string, channels []string, pushOK bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSeq++
	entry := LogEntry{
		Seq:      s.nextSeq,
		Time:     time.Now().Format("15:04:05"),
		Tag:      tag,
		Msg:      msg,
		Channels: append([]string(nil), channels...),
		PushOK:   pushOK,
	}
	s.logs = append(s.logs, entry)
	if len(s.logs) > 200 {
		s.logs = s.logs[len(s.logs)-200:]
	}
}

// SetStatus updates the daemon's latest poll state.
func (s *Server) SetStatus(active bool, pollMode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = active
	s.pollMode = pollMode
	s.lastTickAt = time.Now().Unix()
}

// Close stops the RPC server and removes daemon_rpc.json.
func (s *Server) Close() {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.srv.Shutdown(ctx)
	_ = os.Remove(s.infoPath)
}

// Client talks to a running local evwatch daemon over HTTP.
type Client struct {
	info Info
	hc   *http.Client
}

// Discover reads daemon_rpc.json from dir and verifies the daemon is alive.
// Returns nil if no local daemon is reachable.
func Discover(dir string) *Client {
	b, err := os.ReadFile(filepath.Join(dir, infoFileName))
	if err != nil {
		return nil
	}
	var info Info
	if err := json.Unmarshal(b, &info); err != nil || info.Addr == "" || info.Token == "" {
		return nil
	}
	c := &Client{
		info: info,
		hc:   &http.Client{Timeout: 2 * time.Second},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		return nil
	}
	return c
}

func (c *Client) Info() Info { return c.info }

func (c *Client) doJSON(ctx context.Context, method, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.info.Addr+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.info.Token)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("daemon rpc HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) Ping(ctx context.Context) error {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/v1/ping", &res); err != nil {
		return err
	}
	if !res.OK {
		return errors.New("daemon ping not ok")
	}
	return nil
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var st Status
	err := c.doJSON(ctx, http.MethodGet, "/v1/status", &st)
	return st, err
}

func (c *Client) Refresh(ctx context.Context) (Status, error) {
	var st Status
	err := c.doJSON(ctx, http.MethodPost, "/v1/refresh", &st)
	return st, err
}
