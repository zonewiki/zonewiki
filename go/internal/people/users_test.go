package people

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// everyone and admins are no new user's name: a member list reads them as
// words. private and main stay users' names.
func TestEveryoneAndAdminsAreNoNewUsersName(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"admins", "everyone", "me", "none"} {
		if !NewUserNameRefused(u) || !strings.Contains(ReservedNameMsg(u).String(), "can't be a user name") {
			t.Errorf("the doors take a new user %s", u)
		}
	}
	for _, u := range []string{"private", "main", "member"} {
		if NewUserNameRefused(u) {
			t.Errorf("%s is refused as a user's name", u)
		}
	}
}

// A new hash, with the real cost: the 600,000 rounds the program gives one
// (the other tests' hashes have few, TestATestsHashHasFewRounds).
func TestPasswordHash(t *testing.T) {
	t.Parallel()
	hash := func(password string) string { return hashPassword(password, iterationsOfANew(false)) }
	h := hash("correct horse ✓")
	if !strings.HasPrefix(h, "pbkdf2-sha256:600000:") || strings.Contains(h, "$") {
		t.Fatalf("hash %q", h)
	}
	if !CheckPassword("correct horse ✓", h) || CheckPassword("correct horse", h) || CheckPassword("", h) {
		t.Error("CheckPassword")
	}
	if h == hash("correct horse ✓") {
		t.Error("no salt")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256:0:AA:AA", "pbkdf2-sha256:1:!!:AA", "bcrypt:1:AA:AA",
		"pbkdf2-sha256:1::AA"} {
		if _, _, _, err := parseHash(bad); err == nil {
			t.Errorf("%q parses", bad)
		}
		if CheckPassword("", bad) {
			t.Errorf("%q checks", bad)
		}
	}
}

// HashPassword in a test binary: few rounds, and a check goes by those in
// the hash. tests/test_password.py holds that the program's own has 600,000.
func TestATestsHashHasFewRounds(t *testing.T) {
	t.Parallel()
	h := HashPassword("pw")
	if !strings.HasPrefix(h, "pbkdf2-sha256:1000:") || !CheckPassword("pw", h) || CheckPassword("nope", h) {
		t.Errorf("hash %q", h)
	}
}

// Key derivations run in a few slots at once, wiki-wide: with every slot
// taken a check waits, and goes on once one is free (not refused).
func TestKeyDerivationsWaitForASlot(t *testing.T) {
	hash := HashPassword("pw")
	for range cap(keySlots) {
		keySlots <- struct{}{}
	}
	done := make(chan bool, 1)
	go func() { done <- CheckPassword("pw", hash) }()
	select {
	case <-done:
		t.Fatal("a check ran with every slot taken")
	case <-time.After(200 * time.Millisecond):
	}
	<-keySlots
	select {
	case ok := <-done:
		if !ok {
			t.Error("the right password, checked once a slot was free, is wrong")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the check still waits with a slot free")
	}
	for range cap(keySlots) - 1 {
		<-keySlots
	}
	if cap(keySlots) > max(1, runtime.NumCPU()/2) {
		t.Errorf("%d slots on %d cores", cap(keySlots), runtime.NumCPU())
	}
}

// An unknown name costs what a wrong password does: the dummy hash it is
// checked against parses, with a new hash's iterations and key length, and
// matches no password, the empty one included. So in a test binary, and
// with the program's 600,000 rounds.
func TestDummyHash(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ dummy, real string }{
		{dummyHash, HashPassword("pw")},
		{dummyHashOf(iterationsOfANew(false)), hashPassword("pw", iterationsOfANew(false))},
	} {
		iterations, salt, key, err := parseHash(c.dummy)
		if err != nil || len(salt) != 16 || len(key) != hashLen {
			t.Fatalf("dummy hash %q: %d iterations, salt %d, key %d, %v", c.dummy, iterations, len(salt), len(key), err)
		}
		realIterations, _, realKey, _ := parseHash(c.real)
		if iterations != realIterations || len(realKey) != len(key) {
			t.Errorf("%d iterations, key %d bytes, a new hash's %d and %d", iterations, len(key), realIterations, len(realKey))
		}
		if CheckPassword("", c.dummy) || CheckPassword("pw", c.dummy) {
			t.Error("the dummy hash matches")
		}
	}
	if iterations, _, _, _ := parseHash(dummyHashOf(iterationsOfANew(false))); iterations != hashIterations {
		t.Errorf("the program's dummy hash has %d iterations", iterations)
	}
}

// Who a task can be assigned to: a user who isn't disabled, pending or a
// viewer, and isn't called by a reserved name.
func TestAssignable(t *testing.T) {
	t.Parallel()
	s := &Settings{Users: map[string]*User{
		"alice": {Name: "alice", Role: RoleAdmin}, "bob": {Name: "bob", Role: RoleEditor}, "ed": {Name: "ed"},
		"carol": {Name: "carol", Role: RoleViewer}, "dan": {Name: "dan", Disabled: true},
		"eve": {Name: "eve", Disabled: true, Pending: true},
	}}
	if got := strings.Join(s.AssignableUsers(), " "); got != "alice bob ed" {
		t.Errorf("AssignableUsers: %q", got)
	}
	for name, why := range map[string]string{"zed": "is not a user", "carol": "is a viewer", "dan": "is disabled",
		"eve": "waiting for an admin"} {
		if s.Assignable(name) || !strings.Contains(s.NotAssignable(name).String(), why) {
			t.Errorf("%s: assignable %v, %q", name, s.Assignable(name), s.NotAssignable(name).String())
		}
	}
	if (&Settings{}).Assignable("alice") || len((&Settings{}).AssignableUsers()) != 0 {
		t.Error("without users no one is assignable")
	}
}

// usersByEmailSettings: two users with confirmed addresses and one whose
// address waits, for the lookup by address.
func usersByEmailSettings(t *testing.T) *Settings {
	t.Helper()
	hash := HashPassword("pw")
	f, err := ParseConfig("[user ann]\npassword = " + hash + "\nemail = Ann@Example.org\n" +
		"[user bo]\npassword = " + hash + "\nemail-pending = bo@example.org\n" +
		"[user cy]\npassword = " + hash + "\nemail = cy@example.org\nemail-pending = new@example.org\n")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A confirmed address names its user, case and spaces aside; one that
// waits, or nothing, names no one.
func TestUserByEmailFindsOnlyAConfirmedAddress(t *testing.T) {
	t.Parallel()
	s := usersByEmailSettings(t)
	for addr, want := range map[string]string{"ann@example.org": "ann", " ANN@example.ORG ": "ann",
		"cy@example.org": "cy", "bo@example.org": "", "new@example.org": "", "": "", " ": "", "ann": ""} {
		got := ""
		if u := s.UserByEmail(addr); u != nil {
			got = u.Name
		}
		if got != want {
			t.Errorf("UserByEmail(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestAuthenticate(t *testing.T) {
	t.Parallel()
	s := &Settings{Users: map[string]*User{"alice": {Name: "alice", PasswordHash: HashPassword("pw")}}}
	if u, right := s.Authenticate(" Alice ", "pw"); u == nil || u.Name != "alice" || !right {
		t.Error("alice")
	}
	for _, c := range [][2]string{{"alice", "nope"}, {"bob", "pw"}, {"", ""}} {
		if _, right := s.Authenticate(c[0], c[1]); right {
			t.Errorf("%q let in", c)
		}
	}
}

// Authenticate takes a confirmed address in place of the name.
func TestAuthenticateByAddress(t *testing.T) {
	t.Parallel()
	s := usersByEmailSettings(t)
	if u, right := s.Authenticate(" Ann@example.org", "pw"); u == nil || u.Name != "ann" || !right {
		t.Errorf("by address: %v %v", u, right)
	}
	if u, right := s.Authenticate("bo@example.org", "pw"); u != nil || right {
		t.Errorf("by an address that waits: %v %v", u, right)
	}
}

// Two users with one confirmed address (case aside) are refused, naming
// the second's line; a pending one equal to another's confirmed is kept.
func TestTheFileGivesAnAddressToOneUser(t *testing.T) {
	t.Parallel()
	hash := HashPassword("pw")
	f, err := ParseConfig("[user ann]\npassword = " + hash + "\nemail = ann@example.org\n" +
		"[user bo]\npassword = " + hash + "\nemail = ANN@example.org\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 6") ||
		!strings.Contains(err.Error(), "bo's email ANN@example.org is ann's already") {
		t.Errorf("a second address: %v", err)
	}
	f, _ = ParseConfig("[user ann]\npassword = " + hash + "\nemail = ann@example.org\n" +
		"[user bo]\npassword = " + hash + "\nemail-pending = ann@example.org\n")
	if _, err := LoadSettings(f); err != nil {
		t.Errorf("a pending one: %v", err)
	}
}

// An address a file from before the ASCII rule holds, non-ASCII but an
// address otherwise, is loaded (the wiki starts, its settings change):
// SameEmail still compares it with every other; only the doors that
// write one take ASCII alone. One that is no address is refused still.
func TestNonASCIIEmailInTheFileIsLoaded(t *testing.T) {
	t.Parallel()
	hash := HashPassword("pw")
	for _, key := range []string{"email", "email-pending"} {
		f, err := ParseConfig("[user jorg]\npassword = " + hash + "\n" + key + " = Jörg@corp.io\n")
		if err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(f)
		if err != nil {
			t.Fatalf("%s: refused: %v", key, err)
		}
		if got := s.Users["jorg"].Email + s.Users["jorg"].EmailPending; got != "jörg@corp.io" {
			t.Errorf("%s: %q", key, got)
		}
		if lines := NonASCIIEmailLines(s); len(lines) != 1 || !strings.Contains(lines[0], "jorg") {
			t.Errorf("%s: warnings %q", key, lines)
		}
	}
	f, err := ParseConfig("[user jorg]\npassword = " + hash + "\nemail = jörg@corp\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "isn't a mail address") {
		t.Errorf("no address loaded: %v", err)
	}
}

// An address is ASCII: lowercasing then compares as case folding does,
// and no look-alike ("alİce", "ſam") names another user's address.
func TestValidEmailTakesASCIIOnly(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"alİce@corp.io", "ſam@corp.io", "jörg@corp.io", "ann@corp.io "} {
		if ValidEmail(addr) {
			t.Errorf("ValidEmail(%q)", addr)
		}
	}
	if !ValidEmail("Ann.O'Neil+wiki@Corp.io") {
		t.Error("an ASCII address is refused")
	}
}
