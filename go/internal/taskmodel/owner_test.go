package taskmodel

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// odd: owners as text that no door makes, which an owner still has an
// answer for: what a file's path, a hand-made folder or a test may give.
var odd = []string{"@", "@@x", " alice", "alice ", "Alice", "a/b", "x y", "alice/", "/journal", "a/b/c", "ſ", "@ſ", "@Not_A_Group", "@dev/../alice", "private", "_visitor", "\x00everyone"}

// Each constructor makes the owner its text says, and the text is read back
// as that owner, whatever it is.
func TestOwnerConstructors(t *testing.T) {
	for _, c := range []struct {
		o    Owner
		text string
	}{
		{SharedOwner(), ""},
		{UserOwner("alice"), "alice"},
		{SpaceOwner("dev"), "@dev"},
		{SpaceOwner(""), "@"}, // no group: "@", which names none
		{SpaceOwner("@x"), "@@x"},
		{PrivateSpaceOwner("alice", "journal"), "alice/journal"},
	} {
		if c.o.String() != c.text {
			t.Errorf("%q: written %q", c.text, c.o.String())
		}
		if ParseOwner(c.text) != c.o {
			t.Errorf("%q: read back as %q", c.text, ParseOwner(c.text))
		}
	}
	if UserOwner("") != (Owner{}) || UserOwner("").Check() == nil {
		t.Errorf("an owner of no user is %q's, not the zero Owner", UserOwner(""))
	}
	for _, s := range append([]string{"", "alice", "@dev"}, odd...) {
		if got := ParseOwner(s).String(); got != s {
			t.Errorf("%q is written %q once read", s, got)
		}
		if o := ParseOwner(s); ParseOwner(o.String()) != o {
			t.Errorf("%q: not the same owner once written and read", s)
		}
	}
}

// What each owner answers, the odd ones too: "@" alone is no group's, and
// a user's to User and Personal (where the server keeps it, whose a list
// is) but not Private (whether a task says it is private), as the two
// questions were answered before an owner was a type.
func TestOwnerMethods(t *testing.T) {
	type answers struct {
		shared            bool
		user              string
		isUser            bool
		group             string
		isGroup           bool
		space             string
		isSpace           bool
		personal, private bool
	}
	for s, want := range map[string]answers{
		"":              {shared: true},
		"alice":         {user: "alice", isUser: true, personal: true, private: true},
		"@dev":          {group: "dev", isGroup: true},
		"@":             {user: "@", isUser: true, personal: true},
		"@@x":           {group: "@x", isGroup: true},
		" alice":        {user: " alice", isUser: true, personal: true, private: true},
		"Alice":         {user: "Alice", isUser: true, personal: true, private: true},
		"a/b":           {user: "a", isUser: true, space: "b", isSpace: true, personal: true, private: true},
		"alice/journal": {user: "alice", isUser: true, space: "journal", isSpace: true, personal: true, private: true},
		"a/b/c":         {user: "a", isUser: true, space: "b/c", isSpace: true, personal: true, private: true},
		"alice/":        {user: "alice/", isUser: true, personal: true, private: true},
		"/journal":      {user: "/journal", isUser: true, personal: true, private: true},
		"ſ":             {user: "ſ", isUser: true, personal: true, private: true},
		"@ſ":            {group: "ſ", isGroup: true},
		"@Not_A_Group":  {group: "Not_A_Group", isGroup: true},
		"@dev/../alice": {group: "dev/../alice", isGroup: true},
	} {
		o := ParseOwner(s)
		var got answers
		got.shared = o.Shared()
		got.user, got.isUser = o.User()
		got.group, got.isGroup = o.Group()
		got.space, got.isSpace = o.Space()
		got.personal, got.private = o.Personal(), o.Private()
		if got != want {
			t.Errorf("%q: %+v, want %+v", s, got, want)
		}
		if (&Task{Owner: o}).Private() != want.private {
			t.Errorf("%q: Task.Private isn't Owner.Private", s)
		}
	}
}

// The answers are the ones the owner's text gave before it was a type, for
// every owner: copied as they were (the store's GroupOf, the server's
// privateOwner, Task.Private), so a change to a method shows here. One
// change is made on purpose: a private space's owner (Space) has as its
// user the part before the "/", not the whole text.
func TestOwnerAnswersAsItsTextDid(t *testing.T) {
	wasGroupOf := func(owner string) (string, bool) {
		if g, ok := strings.CutPrefix(owner, "@"); ok && g != "" {
			return g, true
		}
		return "", false
	}
	wasPrivateOwner := func(owner string) bool {
		_, group := wasGroupOf(owner)
		return owner != "" && !group
	}
	wasPrivate := func(owner string) bool { return owner != "" && !strings.HasPrefix(owner, "@") }
	wasUser := func(o Owner, s string) string {
		if _, ok := o.Space(); ok {
			u, _, _ := strings.Cut(s, "/")
			return u
		}
		return s
	}
	for _, s := range append([]string{"", "alice", "@dev", "bob", "@ops"}, odd...) {
		o := ParseOwner(s)
		g, ok := o.Group()
		wg, wok := wasGroupOf(s)
		u, uok := o.User()
		if g != wg || ok != wok || o.Personal() != wasPrivateOwner(s) || o.Private() != wasPrivate(s) || o.Shared() != (s == "") ||
			uok != wasPrivateOwner(s) || uok && u != wasUser(o, s) || !uok && u != "" {
			t.Errorf("%q answers otherwise than its text did", s)
		}
	}
}

// The zero Owner (a field never set) is no owner: not the shared one nor
// anyone's to any question, not written as the shared owner's "" (nor
// read back as it), refused by Check and in JSON, and sorted before every
// owner. Seen failing against a stub where the zero was the shared owner
// (Check nil, String "").
func TestTheZeroOwnerIsNoOnes(t *testing.T) {
	var zero Owner
	if zero == SharedOwner() || zero.Shared() || zero.Personal() || zero.Private() {
		t.Error("the zero owner is taken as the shared one or a user's")
	}
	if _, ok := zero.User(); ok {
		t.Error("the zero owner is a user's")
	}
	if _, ok := zero.Group(); ok {
		t.Error("the zero owner is a group's")
	}
	if _, ok := zero.Space(); ok {
		t.Error("the zero owner is a private space's")
	}
	if zero.String() == "" || ParseOwner(zero.String()) != zero {
		t.Errorf("the zero owner is written %q, read back as %q's", zero.String(), ParseOwner(zero.String()))
	}
	var read Owner
	if err := read.GobDecode([]byte(zero.String())); !errors.Is(err, ErrNoOwner) || read != zero {
		t.Errorf("gob reads the zero owner's text as %q's (%v)", read, err)
	}
	if !errors.Is(zero.Check(), ErrNoOwner) {
		t.Errorf("Check of the zero owner: %v", zero.Check())
	}
	for _, o := range []Owner{SharedOwner(), UserOwner("alice"), SpaceOwner("dev"), PrivateSpaceOwner("a", "b"), ParseOwner("")} {
		if err := o.Check(); err != nil {
			t.Errorf("%q refused: %v", o, err)
		}
		if zero.Compare(o) >= 0 || o.Compare(zero) <= 0 {
			t.Errorf("%q doesn't sort after the zero owner", o)
		}
	}
	if b, err := json.Marshal(map[string]Owner{"o": zero}); err == nil {
		t.Errorf("the zero owner is written in JSON: %s", b)
	}
	if b, err := json.Marshal(map[Owner]bool{zero: true}); err == nil {
		t.Errorf("the zero owner keys JSON: %s", b)
	}
}

// Owners sort, compare and key a map as their text does, and are written in
// JSON as it: what lists, orders or keeps them (the store's owners, a
// registry's, a watched list's key) is as it was.
func TestOwnersOrderAsTheirText(t *testing.T) {
	texts := []string{"@ops", "bob", "", "@dev", "alice", "@", "Alice", " alice"}
	owners := make([]Owner, len(texts))
	for i, s := range texts {
		owners[i] = ParseOwner(s)
	}
	slices.Sort(texts)
	slices.SortFunc(owners, Owner.Compare)
	for i := range texts {
		if owners[i].String() != texts[i] {
			t.Fatalf("sorted: %q, as text %q", owners, texts)
		}
	}
	if b, _ := json.Marshal(map[Owner][]Owner{SpaceOwner("dev"): {SharedOwner(), UserOwner("alice")}}); string(b) != `{"@dev":["","alice"]}` {
		t.Errorf("in JSON: %s", b)
	}
	if UserOwner("dev") == SpaceOwner("dev") || SpaceOwner("dev") != ParseOwner("@dev") {
		t.Error("owners compare otherwise than their text")
	}
}

// A task goes through gob with its owner, as when the owner was a string:
// the search saves an archive's records so (tasks.SaveArchiveDocs), and a
// task gob can't write is no record kept. The
// zero owner, a zero field gob leaves out, comes back as the zero owner. Seen failing before Owner had
// GobEncode (gob: type taskmodel.Owner has no exported fields).
func TestATaskGoesThroughGobWithItsOwner(t *testing.T) {
	for _, o := range []Owner{SharedOwner(), UserOwner("alice"), SpaceOwner("dev"), PrivateSpaceOwner("a", "b")} {
		var b bytes.Buffer
		if err := gob.NewEncoder(&b).Encode([]Task{{ID: "t1", Owner: o}}); err != nil {
			t.Fatalf("%q: %v", o, err)
		}
		var got []Task
		if err := gob.NewDecoder(&b).Decode(&got); err != nil || len(got) != 1 || got[0].Owner != o {
			t.Errorf("%q came back as %v (%v)", o, got, err)
		}
	}
	var b bytes.Buffer
	var got Task
	if err := gob.NewEncoder(&b).Encode(Task{ID: "t1"}); err != nil || gob.NewDecoder(&b).Decode(&got) != nil || got.Owner.Check() == nil {
		t.Errorf("a task of the zero owner came back as %q's (%v)", got.Owner, err)
	}
}
