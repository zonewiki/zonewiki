// Package layouttest spells where Zonewiki keeps things in a wiki's folder
// for the Go tests, as tests/layout.py does for the Python ones: each path
// built once, from place's and taskfiles' names, so a change of the layout
// changes a function there rather than every test that reads or writes a
// file.
//
// A place's folder: Own(user) for a personal space, Space(name) for a made
// one, Main ("") for the main space, which is the wiki's top. The functions
// for what a place keeps take that folder first. Use it in a test that
// needs a path under spaces/, _tasks/, _assets/ or .zone/spaces/ as a
// fixture or an expectation; a test whose subject is the layout itself (a
// probe table, an upgrade's before and after) spells its paths out. Only
// the tests of packages place doesn't import may use it (not storage,
// mdtext, taskfiles' dependencies): they would cycle.
package layouttest

import (
	"strings"

	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
)

// Main: the main space's folder, the wiki's top.
const Main = ""

// assetsDir: a place's uploads' folder (place has it only inside Uploads).
const assetsDir = "_assets"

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
// spaces/~/alice/diary.
func Own(user string, rest ...string) string {
	return join(append([]string{place.UserFolder(user)}, rest...)...)
}

// Space: a made space's folder, or a path in it: Space("dev", "plans") is
// spaces/dev/plans.
func Space(name string, rest ...string) string {
	return join(append([]string{place.SpaceFolder(name)}, rest...)...)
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

// inList: a list's folder, or the place's tasks' folder with no list.
func inList(folder string, list []string) string {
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
// month (YYYY-MM) or, month "", the latest.
func ClosedFile(folder, month string, list ...string) string {
	name := "closed.json"
	if month != "" {
		name = "closed-" + month + ".json"
	}
	return join(inList(folder, list), name)
}

// TaskFiles: the folder of a task's own files, kept by its place.
func TaskFiles(folder, id string) string { return Tasks(folder, "files", id) }

// TaskUpload: a task's uploads' folder, or one of them (name).
func TaskUpload(folder, id string, name ...string) string {
	return join(append([]string{TaskFiles(folder, id), assetsDir}, name...)...)
}

// MemberList: a space's member list and title (place.MainSpaceFile for the
// main space's).
func MemberList(name string) string { return join(memberDir, name) }
