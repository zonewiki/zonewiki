// Package layouttest spells where Zonewiki keeps things in a wiki's folder
// for the Go tests, as tests/layout.py does for the Python ones: each path
// built once, from place's and taskfiles' names, so a change of the layout
// changes a function there rather than every test that reads or writes a
// file.
//
// The layout is a repository per space (place.SpaceStores), each space's
// folder its store's: Own(user) for a personal space (~/alice/home),
// Private(user, name) for a private one (~/alice/journal), Space(name) for
// a made one (dev), Main (main) for the main space. The functions for what
// a place keeps take that folder first. Use it in a test that needs a
// path in a space's folder (its pages, _tasks/, _assets/) or under
// .zone/spaces/ as a fixture or an expectation; a test whose subject is
// the layout itself (a probe table, an upgrade's before and after, the
// layout before a repository per space) spells its paths out.
//
// A URL path is "/" before the folder's path:
// "/"+Uploads(Space("dev"), "a.png").
//
// Only the tests of packages layouttest doesn't import may use it, or they
// would cycle: not asker, atomicfile, jsonobj, oplog, storage, mdtext,
// taskmodel, taskfiles or place (go list -deps ./internal/layouttest). Their
// tests keep their literal paths; for taskfiles, whose tests spell most of
// the task paths, the task layout is its own subject as well.
package layouttest

import (
	"strings"

	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
)

// Main: the main space's folder (place.SpaceStores.MainFolder()).
const Main = place.MainSpaceName

// assetsDir: a place's uploads' folder (place has it only inside Uploads).
const assetsDir = "_assets"

// Latest: ClosedFile's month for the latest closed tasks, not a month's.
const Latest = ""

// memberDir: where a space's member list is kept, in the wiki's .zone/.
const memberDir = ".zone/spaces"

func join(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "/")
}

// Own: a personal space's folder, or a path in it: Own("alice", "diary") is
// ~/alice/home/diary.
func Own(user string, rest ...string) string {
	return join(append([]string{place.SpaceStores.UserFolder(user)}, rest...)...)
}

// Private: a user's private space's folder, or a path in it:
// Private("alice", "journal", "x") is ~/alice/journal/x. A name that is no
// private space's store (home, "", one with a "/") is a test's mistake.
func Private(user, name string, rest ...string) string {
	folder, ok := place.SpaceStores.PrivateSpaceFolder(user, name)
	if !ok || name == "" {
		panic("layouttest: no private space's folder: " + user + ", " + name)
	}
	return join(append([]string{folder}, rest...)...)
}

// Addressed: the folder of the space an address names (place's
// AddressedFolder): Addressed("~alice") is ~/alice/home,
// Addressed("~alice/journal") ~/alice/journal, Addressed("dev") dev. An
// address of no space's store (main, "~alice/home") is a test's mistake.
func Addressed(name string) string {
	folder, ok := place.SpaceStores.AddressedFolder(name)
	if !ok {
		panic("layouttest: no space's address: " + name)
	}
	return folder
}

// Space: a made space's folder, or a path in it: Space("dev", "plans") is
// dev/plans.
func Space(name string, rest ...string) string {
	return join(append([]string{place.SpaceStores.SpaceFolder(name)}, rest...)...)
}

// Uploads: a place's uploads' folder, or one of them (name).
func Uploads(folder string, name ...string) string {
	return join(append([]string{folder, assetsDir}, name...)...)
}

// Tasks: a place's task files' folder, or a path in it.
func Tasks(folder string, rest ...string) string {
	return join(append([]string{folder, taskfiles.DirName}, rest...)...)
}

// ListsFile: a place's lists and their settings (lists.json).
func ListsFile(folder string) string { return Tasks(folder, taskfiles.ListsName) }

// ListDir: a list's folder in a place.
func ListDir(folder, name string) string { return Tasks(folder, taskfiles.ListsDirName, name) }

// ListsDir: the folder of a place's lists.
func ListsDir(folder string) string { return Tasks(folder, taskfiles.ListsDirName) }

// inList: a list's folder, or the place's tasks' folder with no list; more
// than one list is a test's mistake.
func inList(folder string, list []string) string {
	if len(list) > 1 {
		panic("layouttest: more than one list: " + strings.Join(list, ", "))
	}
	if len(list) > 0 {
		return ListDir(folder, list[0])
	}
	return Tasks(folder)
}

// TasksFile: the open tasks of a list, or of a place's tasks in no list.
func TasksFile(folder string, list ...string) string {
	return join(inList(folder, list), "tasks.json")
}

// ClosedFile: the closed tasks of a list (or of a place in no list), of a
// month (YYYY-MM) or, month Latest, the latest.
func ClosedFile(folder, month string, list ...string) string {
	name := "closed.json"
	if month != Latest {
		name = "closed-" + month + ".json"
	}
	return join(inList(folder, list), name)
}

// TaskFiles: the folder of a task's own files, kept by its place.
func TaskFiles(folder, id string) string { return join(folder, place.TaskFilesDir, id) }

// TaskUpload: a task's uploads' folder, or one of them (name).
func TaskUpload(folder, id string, name ...string) string {
	return join(append([]string{TaskFiles(folder, id), assetsDir}, name...)...)
}

// MemberList: a space's member list and title, by the space's name as its
// folder below spaces/ has it: MemberList("dev"), MemberList("~alice/shed")
// for alice's space shed (place.MainSpaceFile for the main space's).
func MemberList(name string) string { return join(memberDir, name) }
