package settingsfile

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/atomicfile"
)

// A settings file's write syncs its folder after the rename, so that a
// crash of the host never brings back the old file (a removed user or a
// signed-out session working again).
func TestWriteSyncsTheFolderAfterTheRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "signed-out")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	folderSynced := false
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		if f != nil && f.Name() == dir {
			b, _ := os.ReadFile(path)
			folderSynced = string(b) == "new\n"
		}
		return nil
	}
	defer func() { atomicfile.SyncFile = was }()
	if err := Write(path, "new\n"); err != nil {
		t.Fatal(err)
	}
	if !folderSynced {
		t.Errorf("the folder wasn't synced after the rename")
	}
}
