package wiki

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h := HashPassword("correct horse ✓")
	if !strings.HasPrefix(h, "pbkdf2-sha256:600000:") || strings.Contains(h, "$") {
		t.Fatalf("hash %q", h)
	}
	if !CheckPassword("correct horse ✓", h) || CheckPassword("correct horse", h) || CheckPassword("", h) {
		t.Error("CheckPassword")
	}
	if h == HashPassword("correct horse ✓") {
		t.Error("no salt")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256:0:AA:AA", "pbkdf2-sha256:1:!!:AA", "bcrypt:1:AA:AA",
		"pbkdf2-sha256:1::AA"} {
		if _, _, _, err := ParseHash(bad); err == nil {
			t.Errorf("%q parses", bad)
		}
		if CheckPassword("", bad) {
			t.Errorf("%q checks", bad)
		}
	}
}

func TestAuthenticate(t *testing.T) {
	wk := testWiki(t, nil)
	wk.Settings().Users = map[string]*User{"alice": {Name: "alice", PasswordHash: HashPassword("pw")}}
	if u, right := wk.Authenticate(" Alice ", "pw"); u == nil || u.Name != "alice" || !right {
		t.Error("alice")
	}
	for _, c := range [][2]string{{"alice", "nope"}, {"bob", "pw"}, {"", ""}} {
		if _, right := wk.Authenticate(c[0], c[1]); right {
			t.Errorf("%q let in", c)
		}
	}
}

// Key derivations run in a few slots at once, wiki-wide: with every slot
// taken a check waits, and goes on once one is free (not refused).
func TestKeyDerivationsWaitForASlot(t *testing.T) {
	hash := HashPassword("pw")
	for range cap(KeySlots) {
		KeySlots <- struct{}{}
	}
	done := make(chan bool, 1)
	go func() { done <- CheckPassword("pw", hash) }()
	select {
	case <-done:
		t.Fatal("a check ran with every slot taken")
	case <-time.After(200 * time.Millisecond):
	}
	<-KeySlots
	select {
	case ok := <-done:
		if !ok {
			t.Error("the right password, checked once a slot was free, is wrong")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the check still waits with a slot free")
	}
	for range cap(KeySlots) - 1 {
		<-KeySlots
	}
	if cap(KeySlots) > max(1, runtime.NumCPU()/2) {
		t.Errorf("%d slots on %d cores", cap(KeySlots), runtime.NumCPU())
	}
}

// An unknown name costs what a wrong password does: the dummy hash it is
// checked against parses, with a real hash's iterations and key length, and
// matches no password, the empty one included.
func TestDummyHash(t *testing.T) {
	iterations, salt, key, err := ParseHash(DummyHash)
	if err != nil || iterations != HashIterations || len(salt) != 16 || len(key) != HashLen {
		t.Fatalf("DummyHash %q: %d iterations, salt %d, key %d, %v", DummyHash, iterations, len(salt), len(key), err)
	}
	_, _, realKey, _ := ParseHash(HashPassword("pw"))
	if len(realKey) != len(key) {
		t.Errorf("key %d bytes, a real hash's %d", len(key), len(realKey))
	}
	if CheckPassword("", DummyHash) || CheckPassword("pw", DummyHash) {
		t.Error("the dummy hash matches")
	}
}
