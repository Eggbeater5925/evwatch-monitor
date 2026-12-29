//go:build !unix && !windows

package automationdiscovery

import "os"

// Discovery is available on desktops only.
func private(string, os.FileInfo) bool { return false }
