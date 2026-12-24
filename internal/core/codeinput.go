package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"evwatch/internal/source/xiaoha"
)

// WaitCodeFile polls a plain-text code file until a 4-6 digit code appears.
// (port of login.py's iCloud/shortcut file polling, simplified)
func WaitCodeFile(ctx context.Context, path string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		if b, err := os.ReadFile(path); err == nil {
			if c := xiaoha.ExtractCode(strings.TrimSpace(string(b))); c != "" {
				return c, nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("等验证码超时: %s", path)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// CodeFromCmd runs an external command whose stdout contains the SMS code.
func CodeFromCmd(ctx context.Context, command string) (string, error) {
	out, err := exec.CommandContext(ctx, "sh", "-c", command).Output()
	if err != nil {
		return "", fmt.Errorf("code-cmd: %w", err)
	}
	c := xiaoha.ExtractCode(string(out))
	if c == "" {
		return "", fmt.Errorf("code-cmd 输出里没有验证码: %q", strings.TrimSpace(string(out)))
	}
	return c, nil
}
