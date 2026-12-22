//go:build unix

package main

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptLostStart: the wiki at dir taken and its stores read as a start
// does, and why they weren't.
func adoptLostStart(t *testing.T, dir string) (*wiki.Wiki, error) {
	t.Helper()
	wk := wiki.NewWiki()
	wk.Store.Cfg = &store.Config{Data: dir, Caps: storage.Caps{History: true}}
	if err := wk.Store.TakeFolder(wk.Store.Cfg); err != nil {
		t.Fatal(err)
	}
	return wk, takeStores(wk)
}

// An adopt cut off at any point of its switch, dev's folder gone from its
// place or in it and not listed yet, is finished by a rerun though a start
// read the stores in between; dev is one of the wiki's repositories then.
func TestAdoptSwitchFinishedPastAStart(t *testing.T) {
	for _, step := range []string{"rename dev", "rename .zone/adopt/1/repo", "list", "file", "done"} {
		t.Run(step, func(t *testing.T) {
			dir, getenv, head := adoptSwitchWiki(t)
			before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
			adoptSwitchCut(t, dir, getenv, step)
			_, _ = adoptLostStart(t, dir) // its error: dev's repository is no one's before it is listed
			if code, out, errs := adoptStageRun(t, getenv, nil, "dev"); code != 0 {
				t.Fatalf("the rerun: %d %s %s", code, out, errs)
			}
			adoptSwitchAdopted(t, dir, head, before)
			wk, err := adoptLostStart(t, dir)
			if err != nil {
				t.Fatal(err)
			}
			rs, err := wk.Store.Repositories()
			dev := false
			for _, r := range rs {
				dev = dev || r.Key == "dev"
			}
			if err != nil || !dev {
				t.Errorf("the wiki's repositories %v (%v), want dev among them", rs, err)
			}
		})
	}
}
