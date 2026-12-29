package automationdiscovery

import (
	"os"
	"os/exec"
	"testing"
)

// Use an empty directory of the test's own. The extra grant applies
// only to future files, which would include the discovery records.
func TestPrivateDir(t *testing.T) {
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(cache, "ma")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	t.Setenv("LOCALAPPDATA", root)
	dir, err := Dir(true)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls", dir, "/grant", "*S-1-5-19:(OI)(IO)R").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}
	if _, err := Dir(false); err == nil {
		t.Fatal("accepted an ACL granting LocalService read access to files")
	}
}
