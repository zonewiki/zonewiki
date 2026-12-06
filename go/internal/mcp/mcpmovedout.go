// A list's Moved out over MCP (wiki/movedout.go): search_tasks with status
// moved_out lists it, update_task with status restore brings an entry
// back, as the Tasks page's Moved out does.

package mcp

import (
	"strconv"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki"
)

// movedOutTool: search_tasks with status moved_out: the Moved out of the
// list args name, each entry with the id update_task restores it by.
func (tl *Tools) movedOutTool(args jsonobj.Obj, user asker.Asker) (string, error) {
	list, err := strArg(args, "list", true)
	if err != nil {
		return "", ToolErr("status moved_out needs the list (its address) whose Moved out to show")
	}
	entries, err := tl.wk.MovedOut(user, list)
	if _, refused := wiki.RefusalOf(err); refused {
		// Not the address again: an answer of a read repeats no name of a
		// place the asker may not see.
		return "", ToolErr("No list of that address (list_tags shows the lists)")
	} else if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "Nothing moved out of that list is kept.", nil
	}
	var lines []string
	for _, e := range entries {
		line := "- " + e.Line + " (" + e.At + "), id " + e.ID
		if len(e.Tasks) > 1 {
			line += ", with its " + strconv.Itoa(len(e.Tasks)) + " tasks"
		}
		lines = append(lines, line)
	}
	return "Moved out of that list, the latest first:\n" + strings.Join(lines, "\n") +
		"\nupdate_task with that id, this list and status restore brings one back as a task of its own.", nil
}

// restoreMovedTool: update_task with status restore: the entry id of the
// Moved out of the list args name restored.
func (tl *Tools) restoreMovedTool(args jsonobj.Obj, user asker.Asker) (string, error) {
	if other := otherArgs(args, "id", "list", "status", "summary"); len(other) > 0 {
		return "", ToolErr("With status restore only id and list work, not " + strings.Join(other, ", "))
	}
	id, err1 := strArg(args, "id", true)
	list, err2 := strArg(args, "list", true)
	if err1 != nil || err2 != nil {
		return "", ToolErr("status restore needs id, the entry's (search_tasks with status moved_out), and list")
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	// It can make a list in a space again: under PagesMu, as the route is
	// (update_task doesn't take it otherwise), so none lands in a space as
	// it ends.
	tl.wk.PagesMu.Lock()
	defer tl.wk.PagesMu.Unlock()
	tasks, missing, err := tl.wk.RestoreMovedOut(user, list, strings.TrimSpace(id), suffix)
	if err != nil {
		return "", err
	}
	var titles []string
	for _, t := range tasks {
		titles = append(titles, "“"+t.Title+"” (id "+t.ID+")")
	}
	if len(titles) == 0 {
		return "It was restored already.", nil
	}
	text := "Restored into its space as tasks of their own: " + strings.Join(titles, ", ") + ". The task that moved stays where it went."
	if note := wiki.MovedOutMissing(missing); note != "" {
		text += " " + note + "."
	}
	return text, nil
}
