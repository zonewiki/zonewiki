package wiki_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Tries sent at once are checked one by one: after five failures the rest
// are refused unchecked, however many were on their way.
func TestTriesAtOnceAreCountedOneByOne(t *testing.T) {
	wk := wiki.NewWiki()
	th := store.NewThrottle()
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
	if ok, wait := th.Try(wk, "y", "bob", func() bool { return true }); !ok || wait != 0 || th.Fails[store.PairKey("y", "bob")].Count != 0 {
		t.Fatalf("y: %v %v %v", ok, wait, th.Fails[store.PairKey("y", "bob")])
	}
}

func TestLongestWaitIsAnHour(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	th := store.NewThrottle()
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
	th := store.NewThrottle()
	th.Failed(wk, "old", "alice")
	*at = at.Add(25 * time.Hour)
	th.Failed(wk, "new", "alice")
	if _, ok := th.Fails[store.PairKey("old", "alice")]; ok {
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
	th := store.NewThrottle()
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

// What docs/spec/security.md says a guesser gets in its first day, trying
// whenever it may: for one account, and over ever new names (or signing in
// as itself between guesses, which the account's count ignores).
func TestGuessesInADay(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	count := func(next func(i int) string) int {
		at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
		th := store.NewThrottle()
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
	many := count(func(i int) string { return "user" + store.Itoa(i) })
	t.Logf("guesses in a day: %d for one account, %d over many", one, many)
	if one != 33 || many != 49 {
		t.Fatalf("one account %d (want 33), many names %d (want 49): update docs/spec/security.md, Throttling", one, many)
	}
}

func TestSecretKeyIsMadeOnceAndKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := store.SecretKey(dir)
	path := filepath.Join(dir, ".zone", "secret_key")
	b, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if len(key) != 64 || string(b) != string(key) || st.Mode().Perm() != 0o600 {
		t.Fatalf("key %q, file %q, mode %v", key, b, st.Mode())
	}
	if string(store.SecretKey(dir)) != string(key) {
		t.Fatal("a restart doesn't keep it")
	}
}

func TestSecretKeyWithoutAWritableWiki(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".zone"), []byte("not a folder"), 0o666)
	first, second := store.SecretKey(dir), store.SecretKey(dir)
	if len(first) != 64 || len(second) != 64 || string(first) == string(second) {
		t.Fatal("works, not kept")
	}
}

func TestVersionIsSemver(t *testing.T) {
	t.Parallel()
	if !regexp.MustCompile(`^\d+\.\d+\.\d+(-dev)?$`).MatchString(store.Version) {
		t.Errorf("version %q", store.Version)
	}
}

func TestUploadNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"a/b.png": "b.png", "..": "..", "x/": "x", ".": "", "": ""} {
		if got := pagefiles.BaseName(in); got != want {
			t.Errorf("BaseName(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"a.PNG": ".PNG", ".bashrc": "", "a.": ".", "a.tar.gz": ".gz", "a": ""} {
		if got := pagefiles.Suffix(in); got != want {
			t.Errorf("Suffix(%q) = %q", in, got)
		}
	}
	if pagefiles.UploadExt("image/jpeg") != ".jpg" || pagefiles.UploadExt("image/png") != ".png" || pagefiles.UploadExt("x/unknown") != ".bin" {
		t.Error("UploadExt")
	}
}
