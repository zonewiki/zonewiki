package wiki_test

import (
	"runtime"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestPasswordHash(t *testing.T) {
	t.Parallel()
	h := people.HashPassword("correct horse ✓")
	if !strings.HasPrefix(h, "pbkdf2-sha256:600000:") || strings.Contains(h, "$") {
		t.Fatalf("hash %q", h)
	}
	if !people.CheckPassword("correct horse ✓", h) || people.CheckPassword("correct horse", h) || people.CheckPassword("", h) {
		t.Error("CheckPassword")
	}
	if h == people.HashPassword("correct horse ✓") {
		t.Error("no salt")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256:0:AA:AA", "pbkdf2-sha256:1:!!:AA", "bcrypt:1:AA:AA",
		"pbkdf2-sha256:1::AA"} {
		if _, _, _, err := people.ParseHash(bad); err == nil {
			t.Errorf("%q parses", bad)
		}
		if people.CheckPassword("", bad) {
			t.Errorf("%q checks", bad)
		}
	}
}

func TestAuthenticate(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Settings().Users = map[string]*wiki.User{"alice": {Name: "alice", PasswordHash: people.HashPassword("pw")}}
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
	hash := people.HashPassword("pw")
	for range cap(people.KeySlots) {
		people.KeySlots <- struct{}{}
	}
	done := make(chan bool, 1)
	go func() { done <- people.CheckPassword("pw", hash) }()
	select {
	case <-done:
		t.Fatal("a check ran with every slot taken")
	case <-time.After(200 * time.Millisecond):
	}
	<-people.KeySlots
	select {
	case ok := <-done:
		if !ok {
			t.Error("the right password, checked once a slot was free, is wrong")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the check still waits with a slot free")
	}
	for range cap(people.KeySlots) - 1 {
		<-people.KeySlots
	}
	if cap(people.KeySlots) > max(1, runtime.NumCPU()/2) {
		t.Errorf("%d slots on %d cores", cap(people.KeySlots), runtime.NumCPU())
	}
}

// An unknown name costs what a wrong password does: the dummy hash it is
// checked against parses, with a real hash's iterations and key length, and
// matches no password, the empty one included.
func TestDummyHash(t *testing.T) {
	t.Parallel()
	iterations, salt, key, err := people.ParseHash(people.DummyHash)
	if err != nil || iterations != people.HashIterations || len(salt) != 16 || len(key) != people.HashLen {
		t.Fatalf("DummyHash %q: %d iterations, salt %d, key %d, %v", people.DummyHash, iterations, len(salt), len(key), err)
	}
	_, _, realKey, _ := people.ParseHash(people.HashPassword("pw"))
	if len(realKey) != len(key) {
		t.Errorf("key %d bytes, a real hash's %d", len(key), len(realKey))
	}
	if people.CheckPassword("", people.DummyHash) || people.CheckPassword("pw", people.DummyHash) {
		t.Error("the dummy hash matches")
	}
}
