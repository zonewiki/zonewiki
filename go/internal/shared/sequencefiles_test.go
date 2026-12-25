// LandFiles with FileWrites.Sequence (placelanding.go) where the
// files are one space's: the landing as without it, Say never asked, no intent made.

package shared

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Files of one space: LandFiles with a Sequence lands what it lands
// without one, byte for byte: the same files written, commit message
// and tree as a twin's with a nil Sequence; Say is never asked, and no
// .zone/sequences folder is made.
func TestLandFilesWithSequenceInOneSpace(t *testing.T) {
	seq := &store.Sequence{Kind: store.SequenceMove, Say: func(store.SequencePart) commitwords.Subject { t.Error("Say asked for one store"); return "x" }}
	land := func(sh *Shared, seq *store.Sequence) []string {
		var written []string
		var err error
		sh.WithPagesLocked(func(ph PagesHeld) {
			written, _, err = sh.LandFiles(ph, access.Asker{}, []FileLand{
				{Path: filepath.Join(sh.Cfg.Data, "main", "a.md"), Text: plaintest.TextPtr("# A\n")},
				{Path: filepath.Join(sh.Cfg.Data, "main", "notes", "b.md"), Text: plaintest.TextPtr("# B\n")},
			}, FileWrites{Asked: true, Sequence: seq}, store.Landing{User: "alice", Message: "Add a and b"})
		})
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range written {
			written[i], _ = filepath.Rel(sh.Cfg.Data, p)
		}
		return written
	}
	sh, twin := importOpContent(t), importOpContent(t)
	got, want := land(sh, seq), land(twin, nil)
	if !slices.Equal(got, want) {
		t.Errorf("written %v, twin's %v", got, want)
	}
	for _, args := range [][]string{{"log", "-1", "--format=%B"}, {"rev-parse", "HEAD^{tree}"}} {
		if g, w := storetest.GitIn(t, sh.Store, "main", args...).Stdout, storetest.GitIn(t, twin.Store, "main", args...).Stdout; g != w || g == "" {
			t.Errorf("git %v: %q, twin's %q", args, g, w)
		}
	}
	if _, err := os.Stat(sh.StatePath("sequences")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".zone/sequences: %v, want none", err)
	}
}
