package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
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

// A login checks one password, whoever it names: an unknown name, a
// wrong or right password, a disabled or a waiting user's (whose login
// said so with a second check, which told by its time which names are
// disabled).
func TestOneCheckATry(t *testing.T) {
	wk := testWiki(t, nil)
	hash := HashPassword("pw")
	s := wk.Settings()
	s.Users = map[string]*User{"alice": {Name: "alice", PasswordHash: hash},
		"dora": {Name: "dora", PasswordHash: hash, Disabled: true},
		"pat":  {Name: "pat", PasswordHash: hash, Disabled: true, Pending: true}}
	for _, c := range []struct{ name, password, says string }{
		{"nobody", "pw", "Incorrect user name"}, {"alice", "nope", "Incorrect user name"}, {"alice", "pw", ""},
		{"dora", "nope", "Incorrect user name"}, {"dora", "pw", "is disabled"}, {"pat", "nope", "Incorrect user name"},
		{"pat", "pw", "waits for an admin"},
	} {
		form := url.Values{"username": {c.name}, "password": {c.password}}
		r := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = "203.0.113." + Itoa(len(c.name)+len(c.password)) + ":1"
		w := httptest.NewRecorder()
		before := KeysDerived.Load()
		web(wk).login(w, r)
		if n := KeysDerived.Load() - before; n != 1 {
			t.Errorf("%s/%s: %d checks", c.name, c.password, n)
		}
		if c.says == "" && w.Code != http.StatusFound || c.says != "" && !strings.Contains(w.Body.String(), c.says) {
			t.Errorf("%s/%s: %d %q", c.name, c.password, w.Code, w.Body.String())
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
