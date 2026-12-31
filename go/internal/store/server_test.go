package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/pagedisk"
)

// ZONE_DATA unset: the wiki is ~/zonewiki, made at the first start (and
// said so), taken as it is after; one that is set must exist, and nothing
// is made for it.
func TestTheWikiByDefault(t *testing.T) {
	t.Parallel()
	st := New(func(Commit) {}, func(old, s *Settings) {})
	home := t.TempDir()
	env := func(kv ...string) func(string) string {
		m := map[string]string{"HOME": home}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	c, err := st.LoadWiki(env())
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(home); c.Data != filepath.Join(want, "zonewiki") || !pagedisk.IsDir(c.Data) {
		t.Fatalf("the wiki is %s", c.Data)
	}
	os.WriteFile(filepath.Join(c.Data, "index.md"), []byte("# Mine\n"), 0o666)
	if c2, err := st.LoadWiki(env("ZONE_DATA", "")); err != nil || c2.Data != c.Data {
		t.Fatalf("again: %v %v", c2, err)
	}
	if b, _ := os.ReadFile(filepath.Join(c.Data, "index.md")); string(b) != "# Mine\n" {
		t.Errorf("the wiki changed: %q", b)
	}
	// A ZONE_DATA that is set and missing: refused, not made.
	missing := filepath.Join(home, "wkii")
	if _, err := st.LoadWiki(env("ZONE_DATA", missing)); err == nil || !strings.Contains(err.Error(), "no wiki at "+missing) || pagedisk.Exists(missing) {
		t.Errorf("a mistyped ZONE_DATA: %v", err)
	}
	// One that can't be looked at may be there: the reason is said, not to
	// create it.
	loop := filepath.Join(home, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	for _, unseen := range []string{filepath.Join(loop, "wiki"), filepath.Join(home, strings.Repeat("w", 300))} {
		_, why := os.Stat(unseen)
		if _, err := st.LoadWiki(env("ZONE_DATA", unseen)); err == nil || !errors.Is(err, errors.Unwrap(why)) ||
			!strings.Contains(err.Error(), unseen) || strings.Contains(err.Error(), "Create") {
			t.Errorf("a ZONE_DATA that can't be looked at (%v): %v", why, err)
		}
	}
	file := filepath.Join(home, "file")
	if err := os.WriteFile(file, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadWiki(env("ZONE_DATA", file)); err == nil || !strings.Contains(err.Error(), "no wiki at "+file) {
		t.Errorf("a file as ZONE_DATA: %v", err)
	}
	// No home folder to put it in, or a file where it would go: refused.
	if _, err := st.LoadWiki(func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "ZONE_DATA isn't set") {
		t.Errorf("no HOME: %v", err)
	}
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "zonewiki"), nil, 0o666)
	if _, err := st.LoadWiki(func(k string) string { return map[string]string{"HOME": other}[k] }); err == nil ||
		!strings.Contains(err.Error(), "is a file") {
		t.Errorf("a file at ~/zonewiki: %v", err)
	}
	if _, err := st.LoadWiki(func(k string) string { return map[string]string{"HOME": filepath.Join(other, "none")}[k] }); err == nil {
		t.Error("a home folder that isn't there: made")
	}
}

// ZONE_SYNC is on unless it says off (no, 0, false); anything else is
// refused, as a typo shouldn't leave the wiki unsynced.
func TestZoneSyncIsOnUnlessOff(t *testing.T) {
	t.Parallel()
	st := New(func(Commit) {}, func(old, s *Settings) {})
	dir := t.TempDir()
	for v, want := range map[string]bool{"": true, "on": true, "1": true, " Yes ": true, "off": false, "no": false, "0": false, "FALSE": false} {
		c, err := st.LoadWiki(func(k string) string { return map[string]string{"ZONE_DATA": dir, "ZONE_SYNC": v}[k] })
		if err != nil || c.Sync != want {
			t.Errorf("ZONE_SYNC=%q: %v, Sync %v, want %v", v, err, c != nil && c.Sync, want)
		}
	}
	if _, err := st.LoadWiki(func(k string) string { return map[string]string{"ZONE_DATA": dir, "ZONE_SYNC": "of"}[k] }); err == nil ||
		!strings.Contains(err.Error(), "ZONE_SYNC") {
		t.Errorf("ZONE_SYNC=of: %v", err)
	}
}

// ZONE_SHARE_LINKS is off unless it says on; any other word is refused, as
// a start with share links off ends those there are.
func TestZoneShareLinksIsOffUnlessOn(t *testing.T) {
	t.Parallel()
	st := New(func(Commit) {}, func(old, s *Settings) {})
	dir := t.TempDir()
	for v, want := range map[string]bool{"": false, " ": false, "off": false, "no": false, "0": false, "FALSE": false, "on": true, " On ": true, "yes": true, "1": true, "true": true} {
		c, err := st.LoadWiki(func(k string) string { return map[string]string{"ZONE_DATA": dir, "ZONE_SHARE_LINKS": v}[k] })
		if err != nil || c.ShareLinks != want {
			t.Errorf("ZONE_SHARE_LINKS=%q: %v, ShareLinks %v, want %v", v, err, c != nil && c.ShareLinks, want)
		}
	}
	for _, v := range []string{"onn", "of", "view", "2"} {
		if _, err := st.LoadWiki(func(k string) string { return map[string]string{"ZONE_DATA": dir, "ZONE_SHARE_LINKS": v}[k] }); err == nil ||
			!strings.Contains(err.Error(), "ZONE_SHARE_LINKS") {
			t.Errorf("ZONE_SHARE_LINKS=%s: %v, want it refused", v, err)
		}
	}
}

// A git 2.54 on PATH, which runs config-based hooks no setting turns off,
// is refused at the start, in plain words; another version starts.
func TestLoadWikiRefusesGit254(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	st := New(func(Commit) {}, func(old, s *Settings) {})
	data := t.TempDir()
	env := func(k string) string { return map[string]string{"ZONE_DATA": data}[k] }
	for _, version := range []string{"2.54.1", "2.55.0"} {
		bin := t.TempDir()
		script := "#!/bin/sh\n[ \"$1\" = version ] && { echo 'git version " + version + "'; exit 0; }\nexec " + real + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		_, err := st.LoadWiki(env)
		refused := err != nil && strings.Contains(err.Error(), "git 2.54 runs hooks Zonewiki can't turn off")
		if version == "2.54.1" && !refused || version != "2.54.1" && err != nil {
			t.Errorf("git %s: %v", version, err)
		}
	}
}
