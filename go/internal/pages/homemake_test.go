package pages

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// homeMakeLooks: the wiki's pages, each Stat answered by stat (whether a
// home is there, as MakeHomeOp looks).
type homeMakeLooks struct {
	storage.Pages
	stat func(ctx context.Context, slug string) (storage.PageInfo, error)
}

func (h homeMakeLooks) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	return h.stat(ctx, slug)
}

// A home whose look fails (a stat the disk refuses) is not made: the
// look's error, never "not there, go ahead".
func TestAHomeIsNotMadeWhereItsLookFails(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	refused := homeMakeLooks{cn.PageStore(), func(context.Context, string) (storage.PageInfo, error) {
		return storage.PageInfo{}, &fs.PathError{Op: "lstat", Path: "main/notes.md", Err: syscall.EACCES}
	}}
	made, err := cn.makeHomeIn(ph, access.AsUser("alice"), "main/notes", "# Notes\n", refused, false)
	if made || !errors.Is(err, syscall.EACCES) {
		t.Errorf("made %v, %v: want the look's error, nothing made", made, err)
	}
	if _, err := os.Lstat(filepath.Join(cn.Cfg.Data, "main", "notes.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("notes.md made: %v", err)
	}
}

// A home made by hand after the look found none is not written over (the
// write's zero Expect): refused as there, the hand's text kept; a home
// there is left as it is, nothing said.
func TestAHomeMadeByHandAfterItsLookIsLeft(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	const hand = "# Notes\n\nMine, by hand.\n"
	late := homeMakeLooks{cn.PageStore(), func(ctx context.Context, slug string) (storage.PageInfo, error) {
		pi, err := cn.PageStore().Stat(ctx, slug)
		landFilesWrite(t, cn, "main/notes.md", hand)
		return pi, err
	}}
	made, err := cn.makeHomeIn(ph, access.AsUser("alice"), "main/notes", "# Notes\n", late, false)
	if r, ok := refusal.RefusalOf(err); made || !ok || r.Kind != refusal.RefusedExists || pagefiles.WrittenAnyway(err) {
		t.Errorf("made %v, %v: want notes refused as there", made, err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != hand {
		t.Errorf("notes.md holds %q, want the hand's %q", got, hand)
	}
	if made, err := cn.MakeHomeOp(ph, access.AsUser("alice"), "main/notes", "# Notes\n"); made || err != nil {
		t.Errorf("a home there: made %v, %v", made, err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != hand {
		t.Errorf("notes.md holds %q, want the hand's %q", got, hand)
	}
}

// A home a visit ensures (EnsureHomeOp), made by hand after the look
// found none, is the home to open: no refusal, the hand's text kept.
func TestAnEnsuredHomeMadeByHandAfterItsLookIsOpened(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	const hand = "# Notes\n\nMine, by hand.\n"
	late := homeMakeLooks{cn.PageStore(), func(ctx context.Context, slug string) (storage.PageInfo, error) {
		pi, err := cn.PageStore().Stat(ctx, slug)
		landFilesWrite(t, cn, "main/notes.md", hand)
		return pi, err
	}}
	if made, err := cn.makeHomeIn(ph, access.AsUser("alice"), "main/notes", "# Notes\n", late, true); made || err != nil {
		t.Errorf("made %v, %v: want the home there, no refusal", made, err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != hand {
		t.Errorf("notes.md holds %q, want the hand's %q", got, hand)
	}
}
