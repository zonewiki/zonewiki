package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
)

// An import unpacked where storage-max is set and the wiki's size can't
// be told (a folder the server can't read) is refused in CheckRoom's
// words, with no figure for its room: never unpacked as if there were
// room.
func TestUnpackImportRefusesWhereTheSizeCantBeTold(t *testing.T) {
	wk := testWiki(t, map[string]string{"index": "x", "hidden/a": "y"})
	freshUsage(t, wk)
	hidden := filepath.Join(wk.Cfg.Data, "hidden")
	if err := os.Chmod(hidden, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(hidden, 0o755) })
	s := *wk.Settings()
	s.StorageMax = 1 << 30
	wk.Current.Store(&s)
	zip := filepath.Join(t.TempDir(), "v.zip")
	if err := os.WriteFile(zip, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wi := &WaitingImport{User: "alice", Folder: "v"}
	err := wk.UnpackImport(wi, zip, 0, "v")
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedFull || !strings.Contains(pe.Text(), "can't be told") {
		t.Errorf("%v; want refused as full, the size untold", err)
	}
}
