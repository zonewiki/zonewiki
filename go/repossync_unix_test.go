//go:build unix

package main

import (
	"errors"
	"os"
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
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns"); code != formatExitStaged {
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

// The format's commit of what was left uncommitted is on disk before it
// goes on: a run stopped before the switch leaves that repository the
// wiki's. Where that sync failed, the next run, which finds nothing left to
// commit, syncs it; a dry run between them doesn't.
func TestFormatSyncsItsCommitOfTheLeftovers(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "left.md", "# Left\n")
	head := filepath.Join(dir, ".git", "refs", "heads")
	broken, seen := true, 0
	transferSyncSeen(t, func(path string) error {
		if path != head {
			return nil
		}
		seen++
		if broken {
			return errors.New("the disk refuses")
		}
		return nil
	})
	code, _, errs := formatStageRun(t, getenv, nil)
	if code == 0 || !strings.Contains(errs, "can't be synced to disk") {
		t.Errorf("exit %d: %s", code, errs)
	}
	if _, err := os.Lstat(head); err != nil {
		t.Errorf("the wiki isn't as it was: %v", err)
	}
	broken, seen = false, 0
	if code, _, errs := formatStageRun(t, getenv, nil, "--dry-run"); code != 0 || seen != 0 {
		t.Errorf("the dry run: exit %d, synced %d times: %s", code, seen, errs)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 || seen == 0 {
		t.Errorf("the next run: exit %d, synced %d times: %s", code, seen, errs)
	}
}
