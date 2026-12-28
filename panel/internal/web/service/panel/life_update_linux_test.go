//go:build linux

package panel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLifeTrustedHelperRejectsWritableAncestorAndSymlink(t *testing.T) {
	d := t.TempDir()
	if err := os.Chmod(d, 0777); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, "helper")
	if err := os.WriteFile(f, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	if trustedRootExecutable(f, false) {
		t.Fatal("helper in writable parent was trusted")
	}
	link := filepath.Join(d, "link")
	if err := os.Symlink(f, link); err != nil {
		t.Fatal(err)
	}
	if trustedRootExecutable(link, false) || trustedRootExecutable(link, true) {
		t.Fatal("untrusted symlink accepted")
	}
}
