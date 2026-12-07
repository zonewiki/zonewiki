// Owner: whose tasks and lists are, the one place that knows how an owner is
// written (go/owner_guard_test.go counts an owner treated as text elsewhere).

package taskmodel

import "strings"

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
// by the constructors here and asked by its methods, never compared with a
// string, taken apart or put together as one (TestAnOwnerIsAskedNotSpelled
// in go/owner_guard_test.go counts every place that does).
type Owner string

// SharedOwner: everyone's: the shared tasks and lists, in _tasks/ at the
// wiki's top, and all the tasks of a wiki without users.
const SharedOwner Owner = ""

// UserOwner: the user name's own tasks and lists, their private ones. A
// name is taken as it is: "" (no user, as in a wiki without users) is the
// shared owner, a name that starts with "@" and goes on is read as a
// group's ("@dev"), and "@" alone is a user's to User and Personal but not
// to Private (Personal says why).
func UserOwner(name string) Owner { return Owner(name) }

// SpaceOwner: the made space's tasks and lists, its members': "@dev". A
// name is taken as it is: "" makes "@", which is no space's (Group).
func SpaceOwner(group string) Owner { return Owner("@" + group) }

// PrivateSpaceOwner: the tasks and lists of the user's private space space
// ("alice/journal"), the user's alone as their own are (User, Personal and
// Private answer as for UserOwner(user)), kept apart in the space's folder
// (Space). Names taken as they are; the server checks them where it
// reads a folder back (FolderOwner).
func PrivateSpaceOwner(user, space string) Owner { return Owner(user + "/" + space) }

// ParseOwner: the owner s writes (String), whatever s is: every text is
// some owner's, so nothing here is refused. It is the way back from String
// for code that reads an owner from text; none does now, as no file holds
// one (the store has an owner from the folder it reads).
func ParseOwner(s string) Owner { return Owner(s) }

// String: the owner as text (ParseOwner makes it an owner again): "" the
// shared one, a user's name, "@<group>" a group's. For a key (a watched
// list's) or a message; no path is made of it (where an owner's files are
// is the server's OwnerFolder, from User and Group).
func (o Owner) String() string { return string(o) }

// Shared: the tasks and lists are everyone's.
func (o Owner) Shared() bool { return o == SharedOwner }

// Group: the group whose tasks and lists they are ("@dev": dev); false for
// the shared owner, a user's, and "@" alone, which names no group.
func (o Owner) Group() (string, bool) {
	if g, ok := strings.CutPrefix(string(o), "@"); ok && g != "" {
		return g, true
	}
	return "", false
}

// User: the user whose own tasks and lists they are: any owner that is
// neither shared nor a group's (Group), "@" alone too, as the server files
// it (a user's folder, a user's place, whose a list is); of a private
// space's (Space) the user before the "/"; false for the others. Whoever
// files by User asks Space first, or a private space's tasks would go to
// the user's own folder.
func (o Owner) User() (string, bool) {
	if _, group := o.Group(); o.Shared() || group {
		return "", false
	}
	if user, _, ok := o.privateSpace(); ok {
		return user, true
	}
	return string(o), true
}

// Space: the private space whose tasks and lists they are
// (PrivateSpaceOwner: "alice/journal": journal); false for every other
// owner, a text with an empty part around its "/" ("alice/") too.
func (o Owner) Space() (string, bool) {
	_, space, ok := o.privateSpace()
	return space, ok
}

// privateSpace: the user and space of a private space's owner, cut at the
// first "/"; false for a group's, the shared one, a text without "/" or
// with an empty part.
func (o Owner) privateSpace() (user, space string, ok bool) {
	if _, group := o.Group(); group {
		return "", "", false
	}
	user, space, ok = strings.Cut(string(o), "/")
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
func (o Owner) Private() bool { return o.Personal() && !strings.HasPrefix(string(o), "@") }
