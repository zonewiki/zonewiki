// What the MCP tools for tasks share: a task as the model reads it, and
// finding the tasks, lists and spaces a call reaches.

package mcp

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/search"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

var recurrenceUnits = map[string]string{"daily": "day", "weekly": "week", "monthly": "month", "yearly": "year"}

func shortID(id string) string { return mdtext.RunePrefix(id, tasksyntax.ShortIDLen) }

// shortName: shortID of t, with its space where its reader sees that id in two
// places (wiki.TaskNames).
func shortName(names wiki.TaskNames, t *access.Task) string {
	return names.Start(t, tasksyntax.ShortIDLen)
}

// mcpTaskText: one task for user's LLM: title, a line of facts (what it
// is, who it is of, what is planned, list: of lists, the lists user
// sees, TaskLists, read once for all the tasks of an answer), its link in
// the tasks, for one called by its copy's name where its files are (the links
// in its texts, by the id alone, may open the other's), its notes and comments.
func (tl *Tools) mcpTaskText(names wiki.TaskNames, t *access.Task, base string, user asker.Asker, lists map[string]wiki.ListInfo) string {
	facts := slices.Concat(taskStateFacts(t), tl.taskPeopleFacts(t, user), taskPlanFacts(t))
	list := tasksyntax.TaskListRef(t, lists)
	if list != "" {
		facts = append(facts, "list: "+list)
	}
	text := "Task: " + t.Title + "\n" + strings.Join(facts, " · ") +
		"\nid: " + shortName(names, t) + "\nurl: " + base + tl.wk.Tasks.TaskLinkNamed(names, t, list)
	if at := pagefiles.UploadAddressURL(place.PlaceOfTask(t.ID, t.Owner), ""); at != "" && names.Of(t) != t.ID {
		text += "\nfiles: " + base + at + "NAME (this task's; a link in its text may open the file of another task of this id)"
	}
	if notes := strings.TrimSpace(t.Description); notes != "" {
		text += "\n\n" + notes
	}
	return text + taskCommentsText(t)
}

// taskStateFacts: the first of mcpTaskText's facts, what the task is: its
// status, private, its tags.
func taskStateFacts(t *access.Task) []string {
	status := search.TaskStatus(t)
	fact := "status: " + status
	if status != "open" {
		fact += " " + mdtext.RunePrefix(t.ClosedAt, 10)
	}
	facts := []string{fact}
	if t.Private() {
		facts = append(facts, "private")
	}
	if len(t.Tags) > 0 {
		var tags []string
		for _, tag := range t.Tags {
			tags = append(tags, "#"+tag)
		}
		facts = append(facts, "tags: "+strings.Join(tags, " "))
	}
	return facts
}

// taskPeopleFacts: mcpTaskText's facts of who has to do with the task, as
// user sees them: who it is assigned to, its news for user, whether they
// follow it, who made it.
func (tl *Tools) taskPeopleFacts(t *access.Task, user asker.Asker) []string {
	var facts []string
	if t.Assignee != "" {
		facts = append(facts, "assigned to: "+t.Assignee+tl.wk.Tasks.AssigneeNote(t, user))
	}
	// What it has for the user that they haven't seen. Reading it here
	// doesn't see it for them: their own look does.
	// All of it since their last look, the oldest first, with the time of
	// the latest (tasklogic.NewsText: what its card in Updates says).
	if all := tl.wk.Tasks.NewsAll(t, user); len(all) > 0 {
		facts = append(facts, "update: "+tasklogic.NewsText(all, "the user", ", ")+" ("+strings.Replace(all[len(all)-1].At, "T", " ", 1)+")")
	}
	if tl.wk.Tasks.FollowedBy(t, user.Name) {
		facts = append(facts, "the user follows it")
	} else if tl.wk.Tasks.ListSince(t, user.Name) != "" {
		facts = append(facts, "the user follows it with its list")
	}
	if maker := t.CreatedBy; maker != "" && maker != t.Assignee {
		if maker == user.Name {
			maker += " (the user)"
		}
		facts = append(facts, "from: "+maker)
	}
	return facts
}

// taskPlanFacts: mcpTaskText's facts of what is planned: the task's
// importance, its dates, how it repeats, whether it is kept when done.
func taskPlanFacts(t *access.Task) []string {
	var facts []string
	if t.Importance != "" {
		facts = append(facts, "importance: "+t.Importance)
	}
	if t.StartDate != "" {
		facts = append(facts, "start: "+t.StartDate)
	}
	if t.DueDate != "" {
		facts = append(facts, "due: "+t.DueDate)
	}
	if every := repeatsEvery(t.Recurrence); every != "" {
		facts = append(facts, "repeats "+every)
	}
	if t.Keep {
		keep := "keep task (back to the list when done"
		if t.LastDone != "" {
			keep += ", last done " + t.LastDone
		}
		facts = append(facts, keep+")")
	}
	return facts
}

// repeatsEvery: how a task with rec repeats ("weekly", "every 2 weeks
// after completion"), "" where it doesn't, or in no way Zonewiki knows.
func repeatsEvery(rec *taskmodel.Recurrence) string {
	if rec == nil {
		return ""
	}
	unit, ok := recurrenceUnits[rec.Type]
	if !ok {
		return ""
	}
	every := rec.Type
	if rec.Interval != 1 {
		every = "every " + strconv.Itoa(rec.Interval) + " " + unit + "s"
	}
	if rec.From == "completion" {
		every += " after completion"
	}
	return every
}

// taskCommentsText: the part of mcpTaskText under its notes: the task's
// comments (markdown), oldest first, each with its time and who wrote it,
// as far as it has them; "" for none.
func taskCommentsText(t *access.Task) string {
	var comments []string
	for _, c := range t.Comments {
		if c.Text != "" {
			at := strings.ReplaceAll(mdtext.RunePrefix(c.At, 16), "T", " ")
			if c.By != "" {
				at += " (" + c.By + ")"
			}
			if at = strings.TrimSpace(at); at != "" {
				at += ": "
			}
			// A comment of several lines: the next ones under its first.
			comments = append(comments, "- "+at+strings.ReplaceAll(c.Text, "\n", "\n  "))
		}
	}
	if len(comments) == 0 {
		return ""
	}
	return "\n\nComments:\n" + strings.Join(comments, "\n")
}

// mcpTaskRefs: for read_page, what each [[task:…]] on the page stands for,
// since the raw markdown holds only the id.
func (tl *Tools) mcpTaskRefs(content, base string, user asker.Asker) string {
	masked, _ := mdtext.MaskCode(content)
	var refs []string
	seen := map[string]bool{}
	for _, m := range tasksyntax.TaskRefRE.FindAllStringSubmatch(masked, -1) {
		if ref := strings.ToLower(m[1]); !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return ""
	}
	tasks := tl.wk.Tasks.ResolveTaskRefs(user, refs)
	lists, names := tl.wk.Tasks.TaskLists(user), tl.wk.Tasks.TaskNames(user)
	var lines []string
	for _, ref := range refs {
		t := tasks[ref]
		if t == nil {
			lines = append(lines, "- [[task:"+ref+"]]: no such task (deleted)")
			continue
		}
		facts := []string{search.TaskStatus(t)}
		if t.StartDate != "" {
			facts = append(facts, "start "+t.StartDate)
		}
		if t.DueDate != "" {
			facts = append(facts, "due "+t.DueDate)
		}
		lines = append(lines, "- [[task:"+ref+"]]: "+t.Title+" ("+strings.Join(facts, ", ")+") "+
			base+tl.wk.Tasks.TaskLinkNamed(names, t, tasksyntax.TaskListRef(t, lists)))
	}
	return "\n\n---\nTasks referenced on this page ([[task:…]]):\n" + strings.Join(lines, "\n")
}

// mcpLinkedTasks: for read_page, the open tasks that link to the page or
// to one of its sections, as the page view's Linked tasks has them (those
// user sees, without the ones the page shows inline, which mcpTaskRefs
// lists): what was raised on the page and isn't settled, so the model
// knows a section is in question before it relies on it or rewrites it.
// The whole page's, whatever section is read: each says its own.
func (tl *Tools) mcpLinkedTasks(slug, content, base string, user asker.Asker) string {
	inline := tl.wk.Tasks.PageTaskRefs(user, content)
	sections := map[string]string{}
	for _, h := range render.PageHeadings(content) {
		if h.StartsSection() {
			sections[render.SectionAnchor(h.Text)] = mdtext.PlainHeading(h.Text)
		}
	}
	lists, names := tl.wk.Tasks.TaskLists(user), tl.wk.Tasks.TaskNames(user)
	var lines []string
	ownerFrom := func(t *taskmodel.Task) place.From { return place.FromOwner(t.Owner) }
	for _, t := range tasklogic.FindTaskBacklinks(tl.wk.Access.TaskFiles.Open(user), slug, ownerFrom, func(l string) bool { return tl.wk.Pages.Kinds.IsEmbed(l, true) }) {
		if inline.Has(t.ID, t.Owner) {
			continue
		}
		facts := []string{"open"}
		if name, ok := sections[t.Anchor]; ok && t.Anchor != "" {
			facts = append(facts, "on the section "+strconv.Quote(name))
		}
		switch {
		case t.Comments == 1:
			facts = append(facts, "1 comment")
		case t.Comments > 1:
			facts = append(facts, fmt.Sprintf("%d comments", t.Comments))
		}
		task := tasksyntax.TaskLinkObj(t)
		// [[task:…]] means the first of two tasks of one id: which this is, for the task tools.
		if name := shortName(names, task); name != shortID(t.ID) {
			facts = append(facts, "id: "+name)
		}
		lines = append(lines, "- [[task:"+shortID(t.ID)+"]]: "+mdtext.PlainTaskTitle(t.Title)+" ("+strings.Join(facts, ", ")+") "+
			base+tl.wk.Tasks.TaskLinkNamed(names, task, tasksyntax.TaskListRef(task, lists)))
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\n---\nOpen tasks that link to this page (points raised on it, not settled yet):\n" + strings.Join(lines, "\n")
}

var (
	taskLinkRE = regexp.MustCompile(`task[:=]([0-9a-f-]{4,36}(?:(?:@|%40)[^\s&#|\]]+)?)`)
	// TaskIDRE: a task's id or the start of one, as findTask takes it.
	TaskIDRE = regexp.MustCompile(`^[0-9a-f][0-9a-f-]{3,35}$`)
)

// findTask: the task a reference names: its id or a prefix of it (the
// 8-character short id the tools show), either with @ and its space, as they
// show it where user sees the id in two places, a [[task:…]] reference or a
// /tasks?task=… link; of the tasks user sees.
func (tl *Tools) findTask(raw string, user asker.Asker) (*access.Task, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	ref := taskRefIn(raw)
	if !TaskIDRE.MatchString(place.ParseTaskRef(ref).ID) {
		return nil, ToolErr(strconv.Quote(raw) + " is not a task id; search_tasks shows each task's id")
	}
	found := tl.wk.Tasks.FindTasks(user, ref)
	if len(found) == 0 {
		return nil, ToolErr("No task with id " + strconv.Quote(ref) + ". search_tasks shows each task's id.")
	}
	if len(found) > 1 {
		return nil, ToolErr("Several tasks have ids starting with " + strconv.Quote(ref) + "; give more of the id")
	}
	return found[0], nil
}

// taskRefIn: the reference in raw (lower case) as place.ParseTaskRef reads it:
// a [[task:…]] reference's or a /tasks?task=… link's, or raw itself.
func taskRefIn(raw string) string {
	m := taskLinkRE.FindStringSubmatch(raw)
	if m == nil {
		return raw
	}
	if plain, err := url.QueryUnescape(m[1]); err == nil {
		return plain
	}
	return m[1]
}

// listReached: nil where the list raw (an address read where there is no
// page) is in a space whose lists user
// sees through this connection, is the Inbox, or isn't given; else the
// refusal of a write aimed at it, which names the spaces reached, alike
// for a space there is none of, one they aren't in and one the connection
// wasn't given. A list missing from a space reached is the write's own
// "No list".
func (tl *Tools) listReached(raw string, user asker.Asker) error {
	ref := tasksyntax.CleanList(raw)
	if ref == "" || tasksyntax.IsInbox(ref, tl.wk.Tasks.TaskLists(user)) {
		return nil
	}
	a := tasksyntax.ParseListAddress(ref)
	if _, ok := tl.wk.Tasks.ListSpaceOwner(user, a.Space); ok {
		return nil
	}
	where := a.Space + " is no space reached here"
	switch a.Space {
	case "":
		where = "a list named without its space is the main space's, which isn't reached here"
	case "main":
		where = "the main space isn't reached here"
	case "private":
		where = "the user's own lists aren't reached here"
	}
	return ToolErr(strconv.Quote(ref) + ": " + where + "; " + tl.spacesReached(user))
}

// spacesReached: the spaces whose lists user sees through this connection
// (ListSpacesReached), as a refusal of a write aimed at another names them:
// those they put lists and tasks in (MayPutAt) first, then those they only
// read, said so.
func (tl *Tools) spacesReached(user asker.Asker) string {
	var writes, reads []string
	for _, name := range tl.wk.Access.ListSpacesReached(user) {
		if owner, _ := tl.wk.Tasks.ListSpaceOwner(user, name); tl.wk.Access.MayPutAt(user, owner) == nil {
			writes = append(writes, name)
		} else {
			reads = append(reads, name)
		}
	}
	switch {
	case len(writes) == 0 && len(reads) == 0:
		return "no space is reached here: only the wiki's guide is read"
	case len(reads) == 0:
		return "the spaces reached are " + strings.Join(writes, ", ")
	case len(writes) == 0:
		return "the spaces reached are " + strings.Join(reads, ", ") + ", to read only"
	}
	return "the spaces reached are " + strings.Join(writes, ", ") + ", and to read only " + strings.Join(reads, ", ")
}
