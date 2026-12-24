package smscode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Server 提供验证码 HTTP 中继接口：
//
//	POST /sms            推送短信原文（Body 支持纯文本或 JSON {"text":"..."}/{"body":"..."}/{"content":"..."}）
//	GET  /sms/wait       长轮询等待 after 序号之后的新码（供其它进程/机器等码，无需本机再起端口）
//	GET  /sms/latest     查询当前最新序号与最近一条码（发送前记录起始序号，防拿到旧码）
//	GET  /health         连通性检查
//
// 除 /health 外都要求 Authorization: Bearer <Token> 或 ?token=<Token>。
type Server struct {
	Broker *Broker
	Token  string
}

func NewServer(b *Broker, token string) *Server {
	if b == nil {
		b = NewBroker()
	}
	return &Server{Broker: b, Token: token}
}

func (s *Server) authOK(r *http.Request) bool {
	if s.Token == "" {
		return true
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) == "Bearer "+s.Token {
		return true
	}
	return r.URL.Query().Get("token") == s.Token
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func extractTextFromBody(r *http.Request) string {
	b, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	trim := strings.TrimSpace(string(b))
	if trim == "" {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(b, &m) == nil {
		for _, k := range []string{"text", "body", "content", "message", "sms"} {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
	}
	return trim
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "service": "evwatch-smscode"})
	})
	mux.HandleFunc("/sms", func(w http.ResponseWriter, r *http.Request) {
		if !s.authOK(r) {
			writeJSON(w, 401, map[string]any{"ok": false, "error": "unauthorized (check Bearer token)"})
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"ok": false, "error": "use POST"})
			return
		}
		text := extractTextFromBody(r)
		it, err := s.Broker.Push(text)
		if err != nil {
			writeJSON(w, 422, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "code": it.Code, "seq": it.Seq})
	})
	mux.HandleFunc("/sms/latest", func(w http.ResponseWriter, r *http.Request) {
		if !s.authOK(r) {
			writeJSON(w, 401, map[string]any{"ok": false, "error": "unauthorized"})
			return
		}
		it, has := s.Broker.Latest()
		writeJSON(w, 200, map[string]any{"ok": true, "seq": s.Broker.CurrentSeq(), "has": has, "item": it})
	})
	mux.HandleFunc("/sms/wait", func(w http.ResponseWriter, r *http.Request) {
		if !s.authOK(r) {
			writeJSON(w, 401, map[string]any{"ok": false, "error": "unauthorized"})
			return
		}
		after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		timeoutS, _ := strconv.Atoi(r.URL.Query().Get("timeout"))
		if timeoutS <= 0 || timeoutS > 300 {
			timeoutS = 180
		}
		it, err := s.Broker.Wait(r.Context(), after, time.Duration(timeoutS)*time.Second)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "item": it})
	})
	return mux
}

// Serve 在已有 listener 上服务，ctx 取消时优雅关闭。
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
		close(done)
	}()
	err := srv.Serve(ln)
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// ListenAndServe 监听 addr（如 0.0.0.0:18765），返回实际监听地址供界面展示。
func (s *Server) ListenAndServe(ctx context.Context, addr string) (string, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("验证码服务监听 %s 失败: %w", addr, err)
	}
	go func() { _ = s.Serve(ctx, ln) }()
	return ln.Addr().String(), nil
}
