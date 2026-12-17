// The addresses of tasks and lists: a list's address, its name with its
// space (ListAddress: todo, recipes/todo, private/todo,
// private/journal/todo, main/todo), and the links of the Tasks page: a
// task's (TaskHref) and a list's (ListHref). A task link is turned into a
// task (TaskLinkObj) for the list its address names.

package tasksyntax

import (
	"net/url"
	"strings"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// The words of a list's address that stand for a space but are no space's
// name (SpaceName refuses them): the asker's personal space and the main
// space.
const (
	AddressPrivate = "private"
	AddressMain    = "main"
)

// ListAddress: a list's address taken apart: Space, what comes before the
// list's name ("" for a plain name, which means the list of the space it is
// read in: the page's, the main space where there is no page; "private" the
// asker's personal space, "private/<space>" the asker's private space of
// that name, "main" the main space, else a made space's name), and the
// list's Name. A list's name holds no slash (CheckListName), so the first
// one parts them, but for private/<space>/<name>, whose space is a private
// space's name and whose name holds no slash: strictly three parts.
type ListAddress struct{ Space, Name string }

// ParseListAddress: the address s writes, as a list's name is matched
// (CleanList, so "#Recipes/Todo" is recipes/todo).
func ParseListAddress(s string) ListAddress {
	if space, name, ok := privateSpaceAddress(s); ok {
		return ListAddress{Space: AddressPrivate + "/" + space, Name: name}
	}
	s = CleanList(s)
	if space, name, ok := strings.Cut(s, "/"); ok {
		return ListAddress{Space: space, Name: name}
	}
	return ListAddress{Name: s}
}

// privateSpaceAddress: the private space and the list's name of an address
// s, private/<space>/<name> once cleaned (CleanList); false for any other,
// one with more parts, a space no private space can be named
// (PrivateSpaceName) or one that cleaning changed in more than its ASCII
// case ("my journal" isn't my-journal, a Kelvin sign no k) too.
func privateSpaceAddress(s string) (space, name string, ok bool) {
	rest, private := strings.CutPrefix(CleanList(s), AddressPrivate+"/")
	space, name, cut := strings.Cut(rest, "/")
	head := AddressPrivate + "/" + space + "/"
	typed := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "#"))
	if !private || !cut || !place.PrivateSpaceName(space) || name == "" || strings.Contains(name, "/") ||
		len(typed) < len(head) || !strings.EqualFold(typed[:len(head)], head) {
		return "", "", false
	}
	return space, name, true
}

// String: the address as it is written: the name, after its space and a
// slash where it names one.
func (a ListAddress) String() string {
	if a.Space == "" {
		return a.Name
	}
	return a.Space + "/" + a.Name
}

// addressSpace: the word of an address that names the space of owner, as
// an asker who reads it names it: "" for the main space (a plain name
// where there is no page), "private" for a user's own (only its user sees
// it), "private/<space>" for one of their private spaces, a made space's
// name. The zero Owner (no one's) gets its String, which no space is
// named, so its lists' addresses name no list and never the main space's.
func addressSpace(owner taskmodel.Owner) string {
	if owner.Check() != nil {
		return owner.String()
	}
	if g, ok := owner.Group(); ok {
		return g
	}
	if space, ok := owner.Space(); ok {
		return AddressPrivate + "/" + space
	}
	if owner.Personal() {
		return AddressPrivate
	}
	return ""
}

// ListSpace: the space of a list of owner as its address names it, the
// main space "main" (a plain name where there is no page), a user's own
// "private", a made space by its name, the zero Owner's (no one's) its
// String, no space's: what the browser groups and keys a list's space by.
func ListSpace(owner taskmodel.Owner) string {
	if s := addressSpace(owner); s != "" {
		return s
	}
	return AddressMain
}

// ListRef: the address of the list name of owner where there is no page
// (the Tasks page, the API, a tool, a filter, a pin): the main space's by
// its name, a user's own private/<name> (to that user), a made space's
// <space>/<name>. It is how TaskLists keys a list (ListInfo.Ref).
func ListRef(owner taskmodel.Owner, name string) string {
	return ListAddress{Space: addressSpace(owner), Name: name}.String()
}

// ListRefOn: the address of the list name of owner as a page of the space
// home writes it: by its name alone for a list of that space, the main
// space's from another space's page main/<name>, any other as ListRef.
func ListRefOn(owner taskmodel.Owner, name string, home taskmodel.Owner) string {
	switch {
	case owner == home:
		return name
	case owner.Shared():
		return ListAddress{Space: AddressMain, Name: name}.String()
	}
	return ListRef(owner, name)
}

// ListRefOnAnyPage: the address of the list name of owner that names it on
// a page of any space: always with its space (the main space's
// main/<name>, a user's own private/<name> to that user, a made space's
// <space>/<name>). What an answer hands out to be written into a page whose
// space it doesn't know.
func ListRefOnAnyPage(owner taskmodel.Owner, name string) string {
	if owner.Shared() {
		return ListAddress{Space: AddressMain, Name: name}.String()
	}
	return ListRef(owner, name)
}

// ListRefIn: the address ref, read in the space home (whose list a plain
// name is), as ListRef writes it where there is no page: a plain name
// becomes home's, main/<name> the plain name. So it is a key of TaskLists.
func ListRefIn(ref string, home taskmodel.Owner) string {
	a := ParseListAddress(ref)
	switch a.Space {
	case "":
		return ListRef(home, a.Name)
	case AddressMain:
		return a.Name
	}
	return a.String()
}

// AddressedList: the owner and name of the list ref names, read in the
// space home (a plain name's) by own, an owner of the user whose private/
// and private/<space>/ it reads (their personal space's, or one of their
// private spaces'; an owner that is no user's: none, and false for both);
// false for no name. Whether that private space is there, and theirs to
// see, is the lists' and the places' to say (TaskLists, SeesTasksAt). A
// plain name read in no one's space (the zero home) is none: false.
func AddressedList(ref string, home, own taskmodel.Owner) (taskmodel.Owner, string, bool) {
	a := ParseListAddress(ref)
	user, personal := own.User()
	switch {
	case a.Name == "":
		return home, "", false
	case a.Space == "":
		return home, a.Name, home.Check() == nil
	case a.Space == AddressMain:
		return taskmodel.SharedOwner(), a.Name, true
	case !strings.HasPrefix(a.Space+"/", AddressPrivate+"/"):
		return taskmodel.SpaceOwner(a.Space), a.Name, true
	case !personal:
		return own, a.Name, false
	case a.Space == AddressPrivate:
		return taskmodel.UserOwner(user), a.Name, true
	}
	return taskmodel.PrivateSpaceOwner(user, strings.TrimPrefix(a.Space, AddressPrivate+"/")), a.Name, true
}

// TaskLinkObj is a TaskLink as a task, for TaskListRef.
func TaskLinkObj(t TaskLink) *taskmodel.Task {
	return &taskmodel.Task{ID: t.ID, Title: t.Title, List: t.List, Owner: t.Owner}
}

// TaskHref: the link that opens one task in the tasks on tab; year: the
// Closed year of a task in an earlier year's archive.
func TaskHref(id, tab, list, year string) string {
	q := []string{"task=" + url.QueryEscape(id), "view=" + url.QueryEscape(tab)}
	if list != "" {
		q = append(q, "list="+url.QueryEscape(list))
	}
	if year != "" {
		q = append(q, "year="+url.QueryEscape(year))
	}
	return "/tasks?" + strings.Join(q, "&")
}

// ListHref: the Tasks page of the list at the address ref (ListRef), its
// slash kept as it is, which a query may hold: /tasks?list=recipes/todo.
func ListHref(ref string) string {
	return "/tasks?list=" + strings.ReplaceAll(url.QueryEscape(ref), "%2F", "/")
}
