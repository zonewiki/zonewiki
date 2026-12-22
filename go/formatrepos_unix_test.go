//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// formatReposList: the list of the repositories Zonewiki made in the
// wiki's folder dir, as its file holds it.
func formatReposList(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".zone", store.ReposListName))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The switch puts every space's repository on the list of those Zonewiki
// made (format, its first commit), the list made whole: a line the old
// .zone carried in (one nobody made) doesn't stay. A run stopped in the
// switch before or after the list is written, run again, ends with the
// same list as a run never stopped.
func TestFormatSwitchWritesRepos(t *testing.T) {
	template, _ := formatSwitchWiki(t, true)
	formatFrameWrite(t, template, ".zone/"+store.ReposListName, "ops\tformat\t\n")
	ref, getenv := formatSwitchCopy(t, template)
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	want := formatReposList(t, ref)
	for _, key := range []string{"main", "dev", "~/alice/home"} {
		first, err := exec.Command("git", "-C", filepath.Join(ref, filepath.FromSlash(key)), "rev-list", "--max-parents=0", "HEAD").Output()
		if line := key + "\tformat\t" + strings.TrimSpace(string(first)) + "\n"; err != nil || !strings.Contains(want, line) {
			t.Errorf("list %q, want the line %q (%v)", want, line, err)
		}
	}
	if strings.Contains(want, "ops") {
		t.Errorf("list %q keeps the line the old .zone carried in", want)
	}
	for _, step := range []string{formatIndexDir, "repos list", "about"} {
		dir, getenv := formatSwitchCopy(t, template)
		if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt(step)); code != formatExitSwitch {
			t.Fatalf("at %s: exit %d: %s", step, code, errs)
		}
		if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Fatalf("after %s: exit %d: %s %s", step, code, out, errs)
		}
		if got := formatReposList(t, dir); got != want {
			t.Errorf("after a stop at %s the list is %q, want %q", step, got, want)
		}
	}
}

// A space closed for good (ended = private, the first commit an older
// version wrote beside it) that still holds files comes through the format
// as it was: its files are kept on disk, read by nobody, its owner, a
// member and an admin neither, its name stays taken and nobody reopens it,
// while the space beside it is read as ever.
func TestFormatKeepsASpaceClosedForGood(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	config := filepath.Join(dir, ".zone", "config")
	users, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, more := range []string{"[user bob]\n", "[user dana]\nrole = admin\n"} {
		users = append(users, "\n"+more+"password = "+people.HashPassword("p")+"\n"...)
	}
	if err := os.WriteFile(config, users, 0o600); err != nil {
		t.Fatal(err)
	}
	const file = "title = The shed\nmembers = alice:owns, bob:writes\nended = private\nrepo = 0123456789abcdef0123456789abcdef01234567\n"
	left := map[string]string{"old.md": "# Old\n", "_assets/a.txt": "left\n"}
	formatFrameWrite(t, dir, ".zone/spaces/shed", file)
	for rel, text := range left {
		formatFrameWrite(t, dir, "spaces/shed/"+rel, text)
	}
	formatFrameCommit(t, dir)
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	for rel, text := range left {
		if b, err := os.ReadFile(filepath.Join(dir, "shed", rel)); err != nil || string(b) != text {
			t.Errorf("%s after the format: %q, %v", rel, b, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".zone", "spaces", "shed")); err != nil || string(b) != file {
		t.Errorf("the space's file after the format: %q, %v", b, err)
	}
	wk := cutRunning(t, dir)
	if !wk.Spaces.SpaceNameTaken("shed") {
		t.Error("its name is free")
	}
	for who, told := range map[string]bool{"alice": true, "dana": true, "bob": false} {
		u := access.AsUser(who)
		for _, page := range []string{"shed/old", "shed/_assets/a.txt"} {
			if wk.Access.CanSee(u, page) || wk.Access.CanFind(u, page) || wk.Access.CanSeePath(u, page) || wk.Access.CanSeePath(u, page+".md") {
				t.Errorf("%s reads %s", who, page)
			}
		}
		if wk.Spaces.RestoresSpace(u, "shed") {
			t.Errorf("%s may reopen it", who)
		}
		var err error
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.Spaces.RestoreSpaceOp(ph, u, "shed", "") })
		if err == nil || strings.Contains(err.Error(), "The shed is closed for good") != told {
			t.Errorf("%s reopens it: %v", who, err)
		}
	}
	if !wk.Access.CanSee(access.AsUser("alice"), "dev/b") || wk.Access.CanSee(access.AsUser("bob"), "dev/b") {
		t.Error("the space beside it isn't read as before")
	}
}
