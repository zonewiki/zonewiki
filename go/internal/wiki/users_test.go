package wiki_test

import (
	"runtime"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestPasswordHash(t *testing.T) {
	t.Parallel()
	h := wiki.HashPassword("correct horse ✓")
	if !strings.HasPrefix(h, "pbkdf2-sha256:600000:") || strings.Contains(h, "$") {
		t.Fatalf("hash %q", h)
	}
	if !wiki.CheckPassword("correct horse ✓", h) || wiki.CheckPassword("correct horse", h) || wiki.CheckPassword("", h) {
		t.Error("CheckPassword")
	}
	if h == wiki.HashPassword("correct horse ✓") {
		t.Error("no salt")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256:0:AA:AA", "pbkdf2-sha256:1:!!:AA", "bcrypt:1:AA:AA",
		"pbkdf2-sha256:1::AA"} {
		if _, _, _, err := wiki.ParseHash(bad); err == nil {
			t.Errorf("%q parses", bad)
		}
		if wiki.CheckPassword("", bad) {
			t.Errorf("%q checks", bad)
		}
	}
}

func TestAuthenticate(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Settings().Users = map[string]*wiki.User{"alice": {Name: "alice", PasswordHash: wiki.HashPassword("pw")}}
	if u, right := wk.Settings().Authenticate(" Alice ", "pw"); u == nil || u.Name != "alice" || !right {
		t.Error("alice")
	}
	for _, c := range [][2]string{{"alice", "nope"}, {"bob", "pw"}, {"", ""}} {
		if _, right := wk.Settings().Authenticate(c[0], c[1]); right {
			t.Errorf("%q let in", c)
		}
	}
}

// Key derivations run in a few slots at once, wiki-wide: with every slot
// taken a check waits, and goes on once one is free (not refused).
func TestKeyDerivationsWaitForASlot(t *testing.T) {
	hash := wiki.HashPassword("pw")
	for range cap(wiki.KeySlots) {
		wiki.KeySlots <- struct{}{}
	}
	done := make(chan bool, 1)
	go func() { done <- wiki.CheckPassword("pw", hash) }()
	select {
	case <-done:
		t.Fatal("a check ran with every slot taken")
	case <-time.After(200 * time.Millisecond):
	}
	<-wiki.KeySlots
	select {
	case ok := <-done:
		if !ok {
			t.Error("the right password, checked once a slot was free, is wrong")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the check still waits with a slot free")
	}
	for range cap(wiki.KeySlots) - 1 {
		<-wiki.KeySlots
	}
	if cap(wiki.KeySlots) > max(1, runtime.NumCPU()/2) {
		t.Errorf("%d slots on %d cores", cap(wiki.KeySlots), runtime.NumCPU())
	}
}

// An unknown name costs what a wrong password does: the dummy hash it is
// checked against parses, with a real hash's iterations and key length, and
// matches no password, the empty one included.
func TestDummyHash(t *testing.T) {
	t.Parallel()
	iterations, salt, key, err := wiki.ParseHash(wiki.DummyHash)
	if err != nil || iterations != wiki.HashIterations || len(salt) != 16 || len(key) != wiki.HashLen {
		t.Fatalf("DummyHash %q: %d iterations, salt %d, key %d, %v", wiki.DummyHash, iterations, len(salt), len(key), err)
	}
	_, _, realKey, _ := wiki.ParseHash(wiki.HashPassword("pw"))
	if len(realKey) != len(key) {
		t.Errorf("key %d bytes, a real hash's %d", len(key), len(realKey))
	}
	if wiki.CheckPassword("", wiki.DummyHash) || wiki.CheckPassword("pw", wiki.DummyHash) {
		t.Error("the dummy hash matches")
	}
}
