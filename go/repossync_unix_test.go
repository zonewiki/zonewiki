//go:build unix

package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A repository adopted is synced whole in its stage, git init's HEAD and
// config too, before it is listed; where one can't be, nothing is listed or
// put in place.
func TestAdoptSyncsTheStagedRepository(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	var synced []string
	broken := true
	transferSyncSeen(t, func(path string) error {
		synced = append(synced, path)
		if broken && strings.HasSuffix(path, "/store/.git/HEAD") {
			return errors.New("the disk refuses")
		}
		return nil
	})
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns"); code != adoptExitStopped {
		t.Errorf("adopted unsynced: %d %s %s", code, out, errs)
	}
	if list := adoptKindsRead(t, dir, ".zone/repos"); list != "" {
		t.Errorf("listed unsynced: %q", list)
	}
	adoptStageLeftNothing(t, dir)
	broken, synced = false, nil
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns"); code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	for _, rel := range []string{"/store/.git/HEAD", "/store/.git/config", "/store/.git/objects", "/store/.git/refs/heads", "/store/page.md", "/store"} {
		if !slices.ContainsFunc(synced, func(p string) bool {
			return strings.HasPrefix(p, filepath.Join(dir, ".zone")) && strings.HasSuffix(p, rel)
		}) {
			t.Errorf("%s isn't synced", rel)
		}
	}
}
