package wiki_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Tries sent at once are checked one by one: after five failures the rest
// are refused unchecked, however many were on their way.
func TestTriesAtOnceAreCountedOneByOne(t *testing.T) {
	wk := wiki.NewWiki()
	th := wiki.NewThrottle()
	var checked atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			th.Try(wk, "x", "alice", func() bool {
				checked.Add(1)
				time.Sleep(time.Millisecond)
				return false
			})
		}()
	}
	wg.Wait()
	if n := checked.Load(); n != 5 {
		t.Fatalf("%d tries were checked, want 5", n)
	}
	if len(th.Trying) != 0 {
		t.Fatalf("locks left: %d", len(th.Trying))
	}
	// Another client isn't held up, and a right try clears its failures.
	th.Failed(wk, "y", "bob")
	if ok, wait := th.Try(wk, "y", "bob", func() bool { return true }); !ok || wait != 0 || th.Fails[wiki.PairKey("y", "bob")].Count != 0 {
		t.Fatalf("y: %v %v %v", ok, wait, th.Fails[wiki.PairKey("y", "bob")])
	}
}

func TestLongestWaitIsAnHour(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	th := wiki.NewThrottle()
	for range 30 {
		th.Failed(wk, "x", "alice")
	}
	if w := th.Wait(wk, "x", "alice"); w <= 3500*time.Second || w > time.Hour {
		t.Fatalf("wait %v", w)
	}
}

func TestQuietClientsAreForgotten(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	th := wiki.NewThrottle()
	th.Failed(wk, "old", "alice")
	*at = at.Add(25 * time.Hour)
	th.Failed(wk, "new", "alice")
	if _, ok := th.Fails[wiki.PairKey("old", "alice")]; ok {
		t.Fatal("a client quiet for a day is kept")
	}
	if _, ok := th.Totals["old"]; ok {
		t.Fatal("a client's total is kept after it dropped to none")
	}
}

// A right try clears its own account's count and nothing else: signing in
// as oneself between guesses at someone else's password forgets none of
// them (it used to clear the client: unlimited guesses for any user).
func TestARightTryClearsOnlyItsAccount(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	th := wiki.NewThrottle()
	guesses := 0
	for range 10 {
		for range 4 {
			if ok, wait := th.Try(wk, "x", "alice", func() bool { return false }); !ok && wait == 0 {
				guesses++
			}
		}
		if ok, _ := th.Try(wk, "x", "mallory", func() bool { return true }); !ok {
			t.Fatal("mallory's own password refused")
		}
	}
	if guesses != 5 {
		t.Fatalf("%d guesses at alice's password checked, want 5", guesses)
	}
	// alice herself, elsewhere, isn't held up by it.
	if wait := th.Wait(wk, "y", "alice"); wait != 0 {
		t.Fatalf("another client waits %v for alice", wait)
	}
}

// Guesses sprayed over many names count together: past the client's total
// every try of it waits, whatever name it is for, and a right one doesn't
// clear the total.
func TestNamesSprayedCountTogether(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	th := wiki.NewThrottle()
	for i := range 20 {
		if ok, wait := th.Try(wk, "x", "user"+wiki.Itoa(i), func() bool { return false }); ok || wait != 0 {
			t.Fatalf("try %d: %v %v", i, ok, wait)
		}
	}
	if ok, _ := th.Try(wk, "x", "mallory", func() bool { return true }); ok {
		t.Fatal("a try past the client's total was checked")
	}
	if wait := th.Wait(wk, "x", "someone-new"); wait != time.Minute {
		t.Fatalf("a new name waits %v, want a minute", wait)
	}
	if wait := th.Wait(wk, "y", "someone-new"); wait != 0 {
		t.Fatalf("another client waits %v", wait)
	}
	*at = at.Add(time.Minute)
	if ok, _ := th.Try(wk, "x", "mallory", func() bool { return true }); !ok {
		t.Fatal("refused after the wait")
	}
	if th.Total("x", wk.Now()) < 19.9 {
		t.Fatalf("a right try lowered the total to %v", th.Total("x", wk.Now()))
	}
	// The total drops by one an hour: a day later the client is free again.
	*at = at.Add(21 * time.Hour)
	if wait := th.Wait(wk, "x", "someone-new"); wait != 0 {
		t.Fatalf("waits %v a day later", wait)
	}
}

// What docs/spec/security.md says a guesser gets in its first day, trying
// whenever it may: for one account, and over ever new names (or signing in
// as itself between guesses, which the account's count ignores).
func TestGuessesInADay(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	count := func(next func(i int) string) int {
		at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
		th := wiki.NewThrottle()
		end, n := at.Add(24*time.Hour), 0
		for at.Before(end) {
			account := next(n)
			if wait := th.Wait(wk, "x", account); wait > 0 {
				*at = at.Add(wait)
				continue
			}
			th.Failed(wk, "x", account)
			n++
		}
		return n
	}
	one := count(func(int) string { return "alice" })
	many := count(func(i int) string { return "user" + wiki.Itoa(i) })
	t.Logf("guesses in a day: %d for one account, %d over many", one, many)
	if one != 33 || many != 49 {
		t.Fatalf("one account %d (want 33), many names %d (want 49): update docs/spec/security.md, Throttling", one, many)
	}
}

func TestHostName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Wiki.Example.org:443": "wiki.example.org", "[::1]:5000": "[::1]", "leaf.home.arpa": "leaf.home.arpa",
	} {
		if got := people.HostName(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestSecretKeyIsMadeOnceAndKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := wiki.SecretKey(dir)
	path := filepath.Join(dir, ".zone", "secret_key")
	b, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if len(key) != 64 || string(b) != string(key) || st.Mode().Perm() != 0o600 {
		t.Fatalf("key %q, file %q, mode %v", key, b, st.Mode())
	}
	if string(wiki.SecretKey(dir)) != string(key) {
		t.Fatal("a restart doesn't keep it")
	}
}

func TestSecretKeyWithoutAWritableWiki(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".zone"), []byte("not a folder"), 0o666)
	first, second := wiki.SecretKey(dir), wiki.SecretKey(dir)
	if len(first) != 64 || len(second) != 64 || string(first) == string(second) {
		t.Fatal("works, not kept")
	}
}

func TestLoadConfig(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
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
	c, s, err := wk.LoadConfig(env("ZONE_ALLOW_REMOTE", "yes"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Hosts) != 2 || !s.Hosts["wiki.example.org"] || !c.AllowRemote || s.BaseURL != "http://x:5000" {
		t.Fatalf("%+v %+v", c, s)
	}
	if !s.NoshareTags["people"] || !s.NoshareTags["private"] || len(s.NoshareFolder) != 1 || s.NoshareFolder[0] != "personal/" {
		t.Fatalf("noshare %v %v", s.NoshareTags, s.NoshareFolder)
	}
	if wiki.IsDir(filepath.Join(dir, "_assets")) {
		t.Fatal("loading the settings made _assets/: the start makes it, once the folder is checked")
	}
	file("")
	if _, s, _ := wk.LoadConfig(env()); !s.NoshareTags["noshare"] {
		t.Fatal("noshare's default")
	}
	for _, bad := range []string{"locale = de_AT", "locale = german", "locale = de-AT;x", `locale = "><script>`,
		"date-format = us", "date-format = yyyy-mm-dd", "semantic-min-score = high", "semantic-min-score = 2"} {
		file(bad + "\n")
		if _, _, err := wk.LoadConfig(env()); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	file("")
	if _, _, err := wk.LoadConfig(env("ZONE_DATA", filepath.Join(dir, "missing"))); err == nil || wiki.IsDir(filepath.Join(dir, "missing")) {
		t.Errorf("a missing ZONE_DATA: %v", err)
	}
	file("locale =  de-AT \ndate-format = ISO\nsemantic-min-score = 0.42\n")
	if _, s, err := wk.LoadConfig(env()); err != nil || s.Locale != "de-AT" || s.DateFormat != "iso" ||
		*s.SemanticMinScore != 0.42 {
		t.Fatalf("%v %+v", err, s)
	}
	for _, tag := range []string{"en", "zh-Hant-TW", ""} {
		file("locale = " + tag + "\n")
		if _, s, err := wk.LoadConfig(env()); err != nil || s.Locale != tag {
			t.Errorf("locale = %s: %v", tag, err)
		}
	}
}

func TestVersionIsSemver(t *testing.T) {
	t.Parallel()
	if !regexp.MustCompile(`^\d+\.\d+\.\d+(-dev)?$`).MatchString(wiki.Version) {
		t.Errorf("version %q", wiki.Version)
	}
}

func TestUploadNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"a/b.png": "b.png", "..": "..", "x/": "x", ".": "", "": ""} {
		if got := wiki.BaseName(in); got != want {
			t.Errorf("BaseName(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"a.PNG": ".PNG", ".bashrc": "", "a.": ".", "a.tar.gz": ".gz", "a": ""} {
		if got := wiki.Suffix(in); got != want {
			t.Errorf("Suffix(%q) = %q", in, got)
		}
	}
	if wiki.UploadExt("image/jpeg") != ".jpg" || wiki.UploadExt("image/png") != ".png" || wiki.UploadExt("x/unknown") != ".bin" {
		t.Error("UploadExt")
	}
}
