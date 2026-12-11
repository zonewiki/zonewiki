package content

// An ended space's uploads, or one whose file can't be read, are served
// to no one.

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// endedUploadsPut: a.png put in garden's uploads, as a file an ended
// space keeps.
func endedUploadsPut(t *testing.T, cn *Content) {
	t.Helper()
	putFile(t, cn, "spaces/garden/_assets/a.png", []byte("png"))
}

// A space whose file can't be read may be ended: its uploads are served
// to no one until it can be read.
func TestAnUnreadableSpacesUploadsAreServedToNoOne(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	endedUploadsPut(t, cn)
	file := cn.StatePath(people.SpaceFilesDir, "garden")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	if _, err := os.ReadFile(file); err == nil {
		t.Skip("the file is read anyway (root with DAC_OVERRIDE)")
	}
	cn.TakeSpacesNow()
	garden := place.Place{Kind: place.OfSpace, Name: "garden"}
	if path, ok := cn.UploadPath(garden, "a.png"); ok {
		t.Errorf("an upload of a space whose file can't be read is served: %s", path)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	if path, ok := cn.UploadPath(garden, "a.png"); !ok || !pagefiles.Exists(filepath.Clean(path)) {
		t.Errorf("once readable, its upload isn't served: %q %v", path, ok)
	}
}
