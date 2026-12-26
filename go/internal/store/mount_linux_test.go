package store

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// Two entries of one mount are on it, a link as itself (where it leads
// doesn't count); a mount point (/proc) is another; a path that isn't
// there, or a statx that tells no mount id, is an error, never "the same".
func TestFolderSameMountWithoutStore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sub, file, link := filepath.Join(dir, "sub"), filepath.Join(dir, "f"), filepath.Join(dir, "l")
	if err := os.Mkdir(sub, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/proc", link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{sub, file, link} {
		if same, err := SameMount(p, dir); err != nil || !same {
			t.Errorf("%s on its folder's mount: %v %v", p, same, err)
		}
	}
	if same, err := SameMount("/proc", dir); err != nil || same {
		t.Errorf("/proc, a mount point: %v %v", same, err)
	}
	if _, err := SameMount(dir, filepath.Join(dir, "missing")); err == nil {
		t.Error("a path not there: no error")
	}
	if _, err := SameMount(filepath.Join(dir, "missing"), dir); err == nil {
		t.Error("a first path not there: no error")
	}
	if _, err := mountFrom(dir, &unix.Statx_t{Mask: unix.STATX_BASIC_STATS, Mnt_id: 7}); err == nil {
		t.Error("a statx without the mount id: no error")
	}
	if m, err := mountFrom(dir, &unix.Statx_t{Mask: unix.STATX_MNT_ID, Mnt_id: 7, Dev_major: 8, Dev_minor: 1}); err != nil || m != (mount{7, 8, 1}) {
		t.Errorf("a statx with the mount id: %v %v", m, err)
	}
}
