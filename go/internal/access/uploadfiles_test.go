package access

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The uploads Make private's end deletes are the files of the place's
// _assets/, below it too, by paths in the wiki, and a part of it that
// can't be read; a link is left out (removed alone), though it counts as
// a file kept closed with an ended space (UploadsKept).
func TestUploadFilesLeaveLinksOutAndNameWhatCantBeRead(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"spaces/garden/beds": "# Beds\n"})
	dir := filepath.Join(ac.Cfg.Data, "spaces", "garden", "_assets")
	if got := ac.UploadFiles("spaces/garden"); got != nil || ac.UploadsKept("spaces/garden") {
		t.Fatalf("no uploads folder: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if got := ac.UploadFiles("spaces/garden"); got != nil || !ac.UploadsKept("spaces/garden") {
		t.Errorf("a link alone: %q, kept %v", got, ac.UploadsKept("spaces/garden"))
	}
	for _, f := range []string{"a.png", "x/b.pdf"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f)), []byte("f"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"spaces/garden/_assets/a.png", "spaces/garden/_assets/x/b.pdf"}
	if got := ac.UploadFiles("spaces/garden"); !slices.Equal(got, want) {
		t.Errorf("uploads %q, not %q", got, want)
	}
	if err := os.Chmod(filepath.Join(dir, "x"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "x"), 0o755) })
	if _, err := os.ReadDir(filepath.Join(dir, "x")); err == nil {
		t.Skip("the folder is read anyway (root with DAC_OVERRIDE)")
	}
	want = []string{"spaces/garden/_assets/a.png", "spaces/garden/_assets/x"}
	if got := ac.UploadFiles("spaces/garden"); !slices.Equal(got, want) {
		t.Errorf("a folder that can't be read: %q, not %q", got, want)
	}
}
