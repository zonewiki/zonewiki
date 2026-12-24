//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// adoptKindsRead: the file rel of the wiki at dir, "" where it isn't
// there.
func adoptKindsRead(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// adoptKindsListed fails where .zone/repos of the wiki at dir hasn't
// key's line by adopt with the commit sha.
func adoptKindsListed(t *testing.T, dir, key, sha string) {
	t.Helper()
	if list := adoptKindsRead(t, dir, ".zone/repos"); !strings.Contains(list, key+"\tadopt\t"+sha+"\n") {
		t.Errorf(".zone/repos is %q, want %s by adopt with %s", list, key, sha)
	}
}

// adoptKindsLog: the lines of .zone/spaces.log of the wiki at dir.
func adoptKindsLog(t *testing.T, dir string) []people.SpaceLogLine {
	t.Helper()
	var lines []people.SpaceLogLine
	for line := range strings.Lines(adoptKindsRead(t, dir, ".zone/spaces.log")) {
		var l people.SpaceLogLine
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatalf("spaces.log %q: %v", line, err)
		}
		lines = append(lines, l)
	}
	return lines
}

// adoptKindsAdopt: a real run of the adopt of args in the wiki of
// getenv that must succeed: Zonewiki's commit.
func adoptKindsAdopt(t *testing.T, getenv func(string) string, args ...string) string {
	t.Helper()
	code, out, errs := adoptFrameRun(getenv, append(args, "--json")...)
	if code != 0 {
		t.Fatalf("adopt %v: %d %s %s", args, code, out, errs)
	}
	s := adoptStageSummary(t, out)
	if s.Result != "adopted" || s.Adopted == "" || s.AdoptReport == nil || s.Commits == 0 {
		t.Fatalf("summary %+v, want Zonewiki's commit and the history's facts", s)
	}
	return s.Adopted
}

// TestAdoptMadeSpaceFile: a made space is listed by adopt with
// Zonewiki's commit, and its file says the members and the title, with
// one line in spaces.log by the host.
func TestAdoptMadeSpaceFile(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	sha := adoptKindsAdopt(t, getenv, "SRC", "dev", "+alice:owns", "+bob:reads", "--title", "Dev notes")
	adoptKindsListed(t, dir, "dev", sha)
	file := adoptKindsRead(t, dir, ".zone/spaces/dev")
	if !strings.Contains(file, "members = alice:owns, bob:reads") || !strings.Contains(file, "title = Dev notes") {
		t.Errorf("dev's file: %q", file)
	}
	lines := adoptKindsLog(t, dir)
	if len(lines) != 1 || lines[0].Space != "dev" || lines[0].By != "" || lines[0].Title == nil || *lines[0].Title != "Dev notes" {
		t.Errorf("spaces.log: %+v, want one line of dev by the host", lines)
	}
}

// TestAdoptPrivateSpaceFile: a private space's file has its title, no
// member list but its user's, and no line in spaces.log.
func TestAdoptPrivateSpaceFile(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	sha := adoptKindsAdopt(t, getenv, "SRC", "~/alice/journal", "--title", "Days")
	adoptKindsListed(t, dir, "~/alice/journal", sha)
	if file := adoptKindsRead(t, dir, ".zone/spaces/~alice/journal"); !strings.Contains(file, "Days") || strings.Contains(file, "members") {
		t.Errorf("the private space's file: %q", file)
	}
	if lines := adoptKindsLog(t, dir); len(lines) != 0 {
		t.Errorf("spaces.log: %+v, want none", lines)
	}
}

// TestAdoptPersonalSpaceListedOnly: a personal space is listed and
// nothing more: no space's file, no log line.
func TestAdoptPersonalSpaceListedOnly(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	sha := adoptKindsAdopt(t, getenv, "SRC", "~/alice/home")
	adoptKindsListed(t, dir, "~/alice/home", sha)
	es, err := os.ReadDir(filepath.Join(dir, ".zone", "spaces"))
	if err != nil || len(es) != 1 || es[0].Name() != "main" {
		t.Errorf(".zone/spaces holds %v (%v), want main alone", es, err)
	}
	if lines := adoptKindsLog(t, dir); len(lines) != 0 {
		t.Errorf("spaces.log: %+v, want none", lines)
	}
}

// TestAdoptSecondOfKeyRefused: once dev is adopted, a second adopt of
// dev is refused as taken (exit 3) and changes nothing.
func TestAdoptSecondOfKeyRefused(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	adoptKindsAdopt(t, getenv, "SRC", "dev", "+alice:owns")
	list, file := adoptKindsRead(t, dir, ".zone/repos"), adoptKindsRead(t, dir, ".zone/spaces/dev")
	code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+bob:owns")
	if code != formatExitRefused || !strings.Contains(strings.Join(adoptFrameRefused(errs), " "), "taken") {
		t.Errorf("the second adopt: %d %s, want refused as taken", code, errs)
	}
	if adoptKindsRead(t, dir, ".zone/repos") != list || adoptKindsRead(t, dir, ".zone/spaces/dev") != file {
		t.Error("the second adopt changed the list or the space's file")
	}
	adoptStageLeftNothing(t, dir)
}
