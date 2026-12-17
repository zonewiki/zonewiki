// Owner: whose tasks and lists are, the one place that knows how an owner is
// written (its text is unexported, so nothing else can spell one).

package taskmodel

import (
	"cmp"
	"errors"
	"strings"
)

// Owner: whose tasks and lists are, which is where their files are kept
// (Task.Owner, a list's registry): everyone's (SharedOwner), one user's
// (UserOwner, their private tasks and lists), one of a user's private
// spaces' (PrivateSpaceOwner, that user's too) or a made space's
// (SpaceOwner, its members'). Who sees an owner's tasks is the server's to say, from
// the place it keeps them in.
//
// An owner is written as text in one way, its String: "" the shared one,
// a user's name, "<user>/<space>" a private space's, "@<group>" a group's
// (no user's name starts with "@" or holds "/").
// ParseOwner makes an owner of that text, and it is the only text there is
// of an owner: the task files don't hold it (whose a task is is whose folder
// it is in), the API says it as a task's "private" (Private), and a
// watched list's key starts with it. Outside this file an owner is made
// by the constructors here and asked by its methods: the text is
// unexported, so the compiler holds that nothing else spells one.
//
// The zero Owner (Owner{}, a field never set) is no owner: not everyone's
// (Shared is false for it, as is every other question), and the store and
// the access code refuse it (Check) where an owner is stored or asked.
type Owner struct {
	s   string
	set bool // made by a constructor here: false only for the zero Owner
}

// noOwner: what the zero Owner writes (String), a text no constructor
// gives a door and no user's name is, so it can't be read back as the
// shared owner's "" or anyone's (ParseOwner reads it back as the zero
// Owner, GobDecode refuses it).
const noOwner = "<no owner>"

// ErrNoOwner: the owner is the zero Owner, which is no one's (Check).
var ErrNoOwner = errors.New("taskmodel: no owner (the zero Owner)")

// SharedOwner: everyone's: the shared tasks and lists, in _tasks/ at the
// wiki's top.
func SharedOwner() Owner { return Owner{set: true} }

// UserOwner: the user name's own tasks and lists, their private ones. A
// name is taken as it is: "" (no user) is the zero Owner, no one's (an
// anonymous asker or a failed lookup is never everyone's), a name that
// starts with "@" and goes on is read as a
// group's ("@dev"), and "@" alone is a user's to User and Personal but not
// to Private (Personal says why).
func UserOwner(name string) Owner {
	if name == "" {
		return Owner{}
	}
	return Owner{s: name, set: true}
}

// SpaceOwner: the made space's tasks and lists, its members': "@dev". A
// name is taken as it is: "" makes "@", which is no space's (Group).
func SpaceOwner(group string) Owner { return Owner{s: "@" + group, set: true} }

// PrivateSpaceOwner: the tasks and lists of the user's private space space
// ("alice/journal"), the user's alone as their own are (User, Personal and
// Private answer as for UserOwner(user)), kept apart in the space's folder
// (Space). Names taken as they are; the server checks them where it
// reads a folder back (FolderOwner).
func PrivateSpaceOwner(user, space string) Owner {
	return Owner{s: user + "/" + space, set: true}
}

// ParseOwner: the owner s writes (String), whatever s is: every text is
// some owner's but the zero Owner's own (noOwner), which is read back as
// the zero Owner, no one's. It is the way back from String for code that
// reads an owner from text: GobDecode alone, as no file holds one (the
// store has an owner from the folder it reads). There is no UnmarshalText:
// nothing reads an owner from JSON, and such a read fails rather than
// make one.
func ParseOwner(s string) Owner {
	if s == noOwner {
		return Owner{}
	}
	return Owner{s: s, set: true}
}

// String: the owner as text (ParseOwner makes it an owner again): "" the
// shared one, a user's name, "@<group>" a group's; the zero Owner's is
// noOwner, never "". For a key (a watched list's) or a message; no path
// is made of it (where an owner's files are is the server's OwnerFolder,
// from User and Group).
func (o Owner) String() string {
	if !o.set {
		return noOwner
	}
	return o.s
}

// MarshalText: the owner as JSON writes it, its String, as when an owner
// was a string (a key of a map of owners, a value); the zero Owner is
// refused (ErrNoOwner), never written as anyone's.
func (o Owner) MarshalText() ([]byte, error) {
	if err := o.Check(); err != nil {
		return nil, err
	}
	return []byte(o.s), nil
}

// GobEncode and GobDecode: the owner as gob writes and reads it, its
// text as when an owner was a string (gob takes no unexported field, and
// the search saves a task archive's records with it); the zero Owner is
// refused as in MarshalText.
func (o Owner) GobEncode() ([]byte, error) { return o.MarshalText() }

// GobDecode: GobEncode's way back (ParseOwner); the zero Owner's text is
// refused (ErrNoOwner), as GobEncode refuses to write it.
func (o *Owner) GobDecode(b []byte) error {
	*o = ParseOwner(string(b))
	return o.Check()
}

// Check: nil for an owner a constructor made, ErrNoOwner for the zero
// Owner. Whoever stores an owner or answers by one asks it first, so a
// field never set is refused rather than taken as someone's.
func (o Owner) Check() error {
	if !o.set {
		return ErrNoOwner
	}
	return nil
}

// Compare: the owners in the order of their text (String), -1, 0 or +1,
// for a sort (slices.SortFunc(owners, Owner.Compare)); the zero Owner
// before every other.
func (o Owner) Compare(p Owner) int {
	if c := cmp.Compare(btoi(o.set), btoi(p.set)); c != 0 {
		return c
	}
	return strings.Compare(o.s, p.s)
}

// btoi: 1 for true, 0 for false (Compare's order of the zero Owner).
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Shared: the tasks and lists are everyone's.
func (o Owner) Shared() bool { return o == SharedOwner() }

// Group: the group whose tasks and lists they are ("@dev": dev); false for
// the shared owner, a user's, "@" alone, which names no group, and the
// zero Owner.
func (o Owner) Group() (string, bool) {
	if g, ok := strings.CutPrefix(o.s, "@"); ok && g != "" && o.set {
		return g, true
	}
	return "", false
}

// User: the user whose own tasks and lists they are: any owner that is
// neither shared nor a group's (Group), "@" alone too, as the server files
// it (a user's folder, a user's place, whose a list is); of a private
// space's (Space) the user before the "/"; false for the others. Whoever
// files by User asks Space first, or a private space's tasks would go to
// the user's own folder. False for the zero Owner, which is no one's.
func (o Owner) User() (string, bool) {
	if _, group := o.Group(); !o.set || o.Shared() || group {
		return "", false
	}
	if user, _, ok := o.privateSpace(); ok {
		return user, true
	}
	return o.s, true
}

// Space: the private space whose tasks and lists they are
// (PrivateSpaceOwner: "alice/journal": journal); false for every other
// owner, a text with an empty part around its "/" ("alice/") too.
func (o Owner) Space() (string, bool) {
	_, space, ok := o.privateSpace()
	return space, ok
}

// PrivateSpace: the user and space of a private space's owner, cut at the
// first "/"; false for a group's, the shared one, a text without "/" or
// with an empty part.
func (o Owner) privateSpace() (user, space string, ok bool) {
	if _, group := o.Group(); group || !o.set {
		return "", "", false
	}
	user, space, ok = strings.Cut(o.s, "/")
	if !ok || user == "" || space == "" {
		return "", "", false
	}
	return user, space, true
}

// Personal: the tasks and lists are one user's own (User), as a list's
// privacy goes by it (ListInfo.Private is Personal). It and Private
// answer alike for every owner but "@" alone, which is Personal and not
// Private, as the rules they replace answered it (the lists' and the
// folders' one way, a task's "private" the other). No door makes that
// owner; still, neither stands in for the other: ListInfo.Private built on
// Private, or Task.Private on Personal, would change an answer.
func (o Owner) Personal() bool {
	_, ok := o.User()
	return ok
}

// Private: a task of this owner is private, as a task says so
// (Task.Private is Private, the API's "private"): one user's (Personal) by
// a name that doesn't start with "@". So "@" alone, Personal as it is, is
// not Private: the one owner the two answer differently for (Personal says
// why both stay).
func (o Owner) Private() bool { return o.Personal() && !strings.HasPrefix(o.s, "@") }
