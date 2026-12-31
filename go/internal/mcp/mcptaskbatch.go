// The MCP tool tasks_batch: many tasks moved or retagged in one write.

package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
)

// More ids than this in one call is likely a mistake (a whole tasks retagged).
const tagTasksMax = 200

// tasksBatchTool: update_task with ids: tags added and taken off, or a
// position in the manual order for them all, in their order (ReorderTasks:
// the first at the position, each next one after it), in one commit; every
// id and the position are checked before.
func (tl *Tools) tasksBatchTool(args jsonobj.Obj, user asker.Asker) (string, error) {
	b, err := tl.tasksBatchAsked(args, user)
	if err != nil {
		return "", err
	}
	found, err := tl.batchTasks(b, user)
	if err != nil {
		return "", err
	}
	if b.pos != nil {
		return tl.moveBatch(args, b, found, user)
	}
	return tl.tagBatch(args, b, found, user)
}

// tasksBatch: what update_task with ids was asked for, read and checked
// (tasksBatchAsked).
type tasksBatch struct {
	ids         []string // as given
	add, remove []string // the tags, without their #
	pos         *wiki.OrderPos
	mine        bool // pos is in the user's own order of My tasks
}

// tasksBatchAsked: update_task's arguments with ids, checked in the order
// an assistant is told of them; the ids aren't looked up yet (batchTasks).
func (tl *Tools) tasksBatchAsked(args jsonobj.Obj, user asker.Asker) (*tasksBatch, error) {
	ids, ok := jsonobj.As[[]json.RawMessage](args["ids"])
	if !ok || len(ids) == 0 {
		return nil, ToolErr("ids must be a non-empty list of task ids")
	}
	b := &tasksBatch{}
	for _, id := range ids {
		raw, ok := jsonobj.As[string](id)
		if !ok {
			return nil, ToolErr("ids must be a non-empty list of task ids")
		}
		b.ids = append(b.ids, raw)
	}
	if len(ids) > tagTasksMax {
		return nil, ToolErr(fmt.Sprintf("At most %d tasks per call", tagTasksMax))
	}
	var err error
	if b.add, err = tagListArg(args, "add_tags"); err != nil {
		return nil, err
	}
	if b.remove, err = tagListArg(args, "remove_tags"); err != nil {
		return nil, err
	}
	// As TagTasks takes them: one with nothing left ("-") is none.
	b.add, b.remove = taskmodel.CleanTags(b.add), taskmodel.CleanTags(b.remove)
	if b.pos, err = tl.positionArg(args, user); err != nil {
		return nil, err
	}
	if b.mine, err = mineArg(args, b.pos); err != nil {
		return nil, err
	}
	tags := len(b.add)+len(b.remove) > 0
	if tags && b.pos != nil {
		return nil, ToolErr("With ids give tags or a position, not both: make two calls, one with add_tags and remove_tags, one with the position; nothing was done")
	}
	if !tags && b.pos == nil {
		return nil, ToolErr("Give add_tags, remove_tags or a position (position, after or before)")
	}
	return b, nil
}

// batchTasks: the tasks b's ids name (tasklogic.RefText), each once, in the order first named;
// an unknown id fails the whole call, and where b moves them so does a
// closed task.
func (tl *Tools) batchTasks(b *tasksBatch, user asker.Asker) ([]string, error) {
	var found []string
	for _, raw := range b.ids {
		t, err := tl.findTask(raw, user)
		if err != nil {
			return nil, err
		}
		if b.pos != nil && !t.IsOpen() {
			return nil, ToolErr("“" + t.Title + "” is closed: only open tasks have a position in the manual order")
		}
		if name := tasklogic.RefText(t); !slices.Contains(found, name) {
			found = append(found, name)
		}
	}
	return found, nil
}

// moveBatch: the tasks found moved to b's position, in the user's own order
// of My tasks or in the lists' manual order, in one commit; what it says.
func (tl *Tools) moveBatch(args jsonobj.Obj, b *tasksBatch, found []string, user asker.Asker) (string, error) {
	if b.mine {
		msg, err := commitMsg(commitwords.MyTasksReordered.Say(), args)
		if err != nil {
			return "", err
		}
		if err := tl.wk.Tasks.PositionMine(user, found, *b.pos, msg); err != nil {
			return "", err
		}
		named, names := tasklogic.ByRef(tl.wk.Access.TaskFiles.Open(user)), tl.wk.Tasks.TaskNames(user)
		lines := []string{fmt.Sprintf("Moved %d %s in the user's own order of My tasks, now in this order:", len(found), history.Plural(len(found), "task"))}
		for _, id := range found {
			if t := named(id); t != nil {
				lines = append(lines, "- "+t.Title+" ("+shortName(names, t)+")")
			}
		}
		return strings.Join(lines, "\n") + unversionedOf(tl.wk.Tasks.GitIgnoredOrder(user)).note(), nil
	}
	msg, err := commitMsg(commitwords.TasksReordered.Say(), args)
	if err != nil {
		return "", err
	}
	moved, err := tl.wk.Tasks.ReorderTasks(user, found, *b.pos, msg)
	if err != nil {
		return "", err
	}
	lines := []string{fmt.Sprintf("Moved %d %s in the manual order, now in this order:", len(moved), history.Plural(len(moved), "task"))}
	names := tl.wk.Tasks.TaskNames(user)
	for _, t := range moved {
		lines = append(lines, "- "+t.Title+" ("+shortName(names, t)+")")
	}
	return strings.Join(lines, "\n") + unversionedOf(tl.wk.Tasks.GitIgnoredTasks(moved...)).note(), nil
}

// tagBatch: b's tags added to and taken off the tasks found, in one commit;
// what it says: on how many the tags changed, how many are gone since they
// were found, and each one's tags now.
func (tl *Tools) tagBatch(args jsonobj.Obj, b *tasksBatch, found []string, user asker.Asker) (string, error) {
	msg, err := commitMsg(commitwords.TasksTagged.Say(), args)
	if err != nil {
		return "", err
	}
	tasks, changed, err := tl.wk.Tasks.TagTasks(user, found, b.add, b.remove, msg, nil)
	if err != nil {
		return "", err
	}
	names := tl.wk.Tasks.TaskNames(user)
	var lines []string
	for _, t := range tasks {
		tags := t.Tags
		shown := "no tags"
		if len(tags) > 0 {
			shown = "#" + strings.Join(tags, " #")
		}
		lines = append(lines, "- "+t.Title+" ("+shortName(names, t)+"): "+shown)
	}
	head := fmt.Sprintf("Tags changed on %d of %d %s", changed, len(found), history.Plural(len(found), "task"))
	if gone := len(found) - len(tasks); gone > 0 {
		head += fmt.Sprintf(" (%d had them so already, %d no longer there)", len(tasks)-changed, gone)
	} else if changed < len(tasks) {
		head += " (the others had them so already)"
	}
	return head + "." + notSpelledAnew(b.add, b.remove, tasks...) + "\n\n" + strings.Join(lines, "\n") + unversionedOf(tl.wk.Tasks.GitIgnoredTasks(tasks...)).note(), nil
}
