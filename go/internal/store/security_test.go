package store

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
)

// Guesses sprayed over many names count together: past the client's total
// every try of it waits, whatever name it is for, and a right one doesn't
// clear the total.
func TestNamesSprayedCountTogether(t *testing.T) {
	t.Parallel()
	st := New(func(Commit) {}, func() {}, func(old, s *Settings) {})
	at := clock(t, st, time.Unix(1_000_000, 0))
	th := NewThrottle()
	for i := range 20 {
		if ok, wait := th.Try(st, "x", "user"+Itoa(i), func() bool { return false }); ok || wait != 0 {
			t.Fatalf("try %d: %v %v", i, ok, wait)
		}
	}
	if ok, _ := th.Try(st, "x", "mallory", func() bool { return true }); ok {
		t.Fatal("a try past the client's total was checked")
	}
	if wait := th.Wait(st, "x", "someone-new"); wait != time.Minute {
		t.Fatalf("a new name waits %v, want a minute", wait)
	}
	if wait := th.Wait(st, "y", "someone-new"); wait != 0 {
		t.Fatalf("another client waits %v", wait)
	}
	*at = at.Add(time.Minute)
	if ok, _ := th.Try(st, "x", "mallory", func() bool { return true }); !ok {
		t.Fatal("refused after the wait")
	}
	if th.Total("x", st.Now()) < 19.9 {
		t.Fatalf("a right try lowered the total to %v", th.Total("x", st.Now()))
	}
	// The total drops by one an hour: a day later the client is free again.
	*at = at.Add(21 * time.Hour)
	if wait := th.Wait(st, "x", "someone-new"); wait != 0 {
		t.Fatalf("waits %v a day later", wait)
	}
}

func TestLoadConfig(t *testing.T) {
	t.Parallel()
	st := New(func(Commit) {}, func() {}, func(old, s *Settings) {})
	dir := t.TempDir()
	env := func(kv ...string) func(string) string {
		m := map[string]string{"ZONE_DATA": dir}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	file := func(text string) {
		if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), text); err != nil {
			t.Fatal(err)
		}
	}
	file("hosts = Wiki.Example.org:443, ,leaf.home.arpa\nnoshare = #People,private, Personal/ \n" +
		"base-url = http://x:5000/\n")
	c, s, err := st.LoadConfig(env("ZONE_ALLOW_REMOTE", "yes"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Hosts) != 2 || !s.Hosts["wiki.example.org"] || !c.AllowRemote || s.BaseURL != "http://x:5000" {
		t.Fatalf("%+v %+v", c, s)
	}
	if !s.NoshareTags["people"] || !s.NoshareTags["private"] || len(s.NoshareFolder) != 1 || s.NoshareFolder[0] != "personal/" {
		t.Fatalf("noshare %v %v", s.NoshareTags, s.NoshareFolder)
	}
	if pagefiles.IsDir(filepath.Join(dir, "_assets")) {
		t.Fatal("loading the settings made _assets/: the start makes it, once the folder is checked")
	}
	_, gitErr := exec.LookPath("git")
	git := gitErr == nil
	if want := (storage.Caps{History: git, Remote: git, Transfer: git, Upkeep: true}); c.Caps != want {
		t.Errorf("caps %+v with git on the PATH %v, want %+v", c.Caps, git, want)
	}
	file("")
	if _, s, _ := st.LoadConfig(env()); !s.NoshareTags["noshare"] {
		t.Fatal("noshare's default")
	}
	for _, bad := range []string{"locale = de_AT", "locale = german", "locale = de-AT;x", `locale = "><script>`,
		"date-format = us", "date-format = yyyy-mm-dd", "semantic-min-score = high", "semantic-min-score = 2"} {
		file(bad + "\n")
		if _, _, err := st.LoadConfig(env()); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	file("")
	if _, _, err := st.LoadConfig(env("ZONE_DATA", filepath.Join(dir, "missing"))); err == nil || pagefiles.IsDir(filepath.Join(dir, "missing")) {
		t.Errorf("a missing ZONE_DATA: %v", err)
	}
	file("locale =  de-AT \ndate-format = ISO\nsemantic-min-score = 0.42\n")
	if _, s, err := st.LoadConfig(env()); err != nil || s.Locale != "de-AT" || s.DateFormat != "iso" ||
		*s.SemanticMinScore != 0.42 {
		t.Fatalf("%v %+v", err, s)
	}
	for _, tag := range []string{"en", "zh-Hant-TW", ""} {
		file("locale = " + tag + "\n")
		if _, s, err := st.LoadConfig(env()); err != nil || s.Locale != tag {
			t.Errorf("locale = %s: %v", tag, err)
		}
	}
}

func TestVersionIsSemver(t *testing.T) {
	t.Parallel()
	if !regexp.MustCompile(`^\d+\.\d+\.\d+(-dev)?$`).MatchString(Version) {
		t.Errorf("version %q", Version)
	}
}
