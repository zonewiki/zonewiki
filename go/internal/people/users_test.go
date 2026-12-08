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

func TestPasswordHash(t *testing.T) {
	t.Parallel()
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
		if _, _, _, err := parseHash(bad); err == nil {
			t.Errorf("%q parses", bad)
		}
		if CheckPassword("", bad) {
			t.Errorf("%q checks", bad)
		}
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
// checked against parses, with a real hash's iterations and key length, and
// matches no password, the empty one included.
func TestDummyHash(t *testing.T) {
	t.Parallel()
	iterations, salt, key, err := parseHash(dummyHash)
	if err != nil || iterations != hashIterations || len(salt) != 16 || len(key) != hashLen {
		t.Fatalf("dummyHash %q: %d iterations, salt %d, key %d, %v", dummyHash, iterations, len(salt), len(key), err)
	}
	_, _, realKey, _ := parseHash(HashPassword("pw"))
	if len(realKey) != len(key) {
		t.Errorf("key %d bytes, a real hash's %d", len(key), len(realKey))
	}
	if CheckPassword("", dummyHash) || CheckPassword("pw", dummyHash) {
		t.Error("the dummy hash matches")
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
