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
	wk := testWiki(t, map[string]string{"main/index": "x", "main/hidden/a": "y"})
	freshUsage(t, wk)
	hidden := filepath.Join(wk.Store.Cfg.Data, "main", "hidden")
	if err := os.Chmod(hidden, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(hidden, 0o755) })
	s := *wk.Store.Settings()
	s.StorageMax = 1 << 30
	wk.Store.Current.Store(&s)
	zip := filepath.Join(t.TempDir(), "v.zip")
	if err := os.WriteFile(zip, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wi := &WaitingImport{User: "alice", Folder: "v"}
	err := wk.UnpackImport(wi, zip, 0, "v", nil)
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedFull || !strings.Contains(pe.Text(), "can't be told") {
		t.Errorf("%v; want refused as full, the size untold", err)
	}
}

// An import whose room was found none, then some by CheckRoom (room made
// meanwhile) is refused as changed, try again, with no figure of room
// and no word of unpacking (it is found before anything is unpacked);
// one with room goes on, one CheckRoom refuses in its words.
func TestNoImportRoomSaysTheRoomChanged(t *testing.T) {
	err := noImportRoom(0, func(int64) error { return nil })
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedConflict || !strings.Contains(pe.Text(), "try again") || strings.Contains(pe.Text(), "bytes") || strings.Contains(pe.Text(), "unpacked") {
		t.Errorf("%v; want refused as changed, try again, no figure, nothing said unpacked (it runs before)", err)
	}
	full := refusal.RefuseAs(refusal.RefusedFull, msgImportNoRoom, "1 KB")
	if err := noImportRoom(0, func(int64) error { return full }); err != full {
		t.Errorf("%v; want CheckRoom's refusal", err)
	}
	if err := noImportRoom(1, func(int64) error { return full }); err != nil {
		t.Errorf("%v; want room", err)
	}
}

// A zip of a DokuWiki's data/ folder is named after the zip (DokuWiki
// when the zip is called data too); another one folder after itself.
func TestAZippedDataFolderIsNamedAfterTheZip(t *testing.T) {
	for _, c := range []struct {
		root, zip string
		doku      bool
		want      string
	}{
		{"data", "team", true, "team"},
		{"data", "Data", true, "DokuWiki"},
		{"data", "team", false, "data"},
		{"vault", "team", true, "vault"},
	} {
		if got := importName(c.root, c.zip, c.doku); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
