//go:build !windows

package autostart

func decodeCmdOutput(b []byte) string {
	return string(b)
}
