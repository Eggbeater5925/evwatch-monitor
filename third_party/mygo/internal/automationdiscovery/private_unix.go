//go:build unix

package automationdiscovery

import (
	"os"
	"syscall"
)

func private(_ string, fi os.FileInfo) bool {
	return fi.Mode().Perm() == 0o700 && fi.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}
