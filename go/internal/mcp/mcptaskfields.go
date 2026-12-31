// The MCP task tools' arguments as the fields of a task write, and what an
// answer says about them: the fields set, the tags of tasks like it.

package mcp

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// dateArg: a date argument, YYYY-MM-DD or a word quick-add knows
// ("tomorrow", "fri", "+3d"), resolved with Zonewiki's today; "" for none.
func (tl *Tools) dateArg(args jsonobj.Obj, name string) (string, error) {
	s, err := strArg(args, name, false)
	if err != nil || strings.TrimSpace(s) == "" {
		return "", err
	}
	day := tl.wk.Tasks.ParseDateWord(strings.TrimSpace(s), tl.wk.Tasks.Today())
	if day == "" {
		return "", ToolErr(name + " must be a date: YYYY-MM-DD, today, tomorrow, a weekday or +3d/+2w")
	}
	return day, nil
}

// tagListArg: a list-of-tags argument (a comma-separated string works too),
// each without its leading #.
func tagListArg(args jsonobj.Obj, name string) ([]string, error) {
	l, err := listArg(args, name, name+" must be a list of tags", splitComma)
	var out []string
	for _, s := range l {
		if s = strings.TrimLeft(strings.TrimSpace(s), "#"); s != "" {
			out = append(out, s)
		}
	}
	return out, err
}

// taskFields: the tasks API's fields from the tools' arguments (only those
// given), none of them worked out from the task: it may have changed by
// the time it is written.
//
//zone:complex 25
func (tl *Tools) taskFields(args jsonobj.Obj) (jsonobj.Obj, error) {
	data := jsonobj.Obj{}
	for _, f := range []string{"title", "description"} {
		if args.Has(f) {
			s, err := strArg(args, f, false)
			if err != nil {
				return nil, err
			}
			data.Set(f, strings.TrimSpace(s))
		}
	}
	for _, f := range [][2]string{{"due", "due_date"}, {"start", "start_date"}} {
		if args.Has(f[0]) {
			day, err := tl.dateArg(args, f[0])
			if err != nil {
				return nil, err
			}
			data.Set(f[1], jsonobj.Nullable(day))
		}
	}
	if title, _ := jsonobj.As[string](data["title"]); data.Has("title") && title == "" {
		return nil, ToolErr("title must be a non-empty string")
	}
	// The API reads the name: a user's, "me", or none ("", "none").
	if args.Has("assignee") {
		s, err := strArg(args, "assignee", false)
		if err != nil {
			return nil, err
		}
		data.Set("assignee", s)
	}
	if args.Has("list") {
		s, err := strArg(args, "list", false)
		if err != nil {
			return nil, err
		}
		data.Set("list", strings.TrimLeft(strings.TrimSpace(s), "#"))
	}
	if args.Has("confirm") {
		s, err := strArg(args, "confirm", false)
		if err != nil {
			return nil, err
		}
		data.Set("confirm", s)
	}
	for _, f := range []string{"keep", "follow"} {
		if args.Has(f) {
			b, ok := jsonobj.As[bool](args[f])
			if !ok {
				return nil, ToolErr(f + " must be true or false")
			}
			data.Set(f, b)
		}
	}
	if args.Has("importance") {
		s, ok := jsonobj.As[string](args["importance"])
		if s = strings.ToLower(strings.TrimSpace(s)); !ok || s != "high" && s != "normal" && s != "low" {
			return nil, ToolErr("importance must be high, normal or low")
		}
		data.Set("importance", s)
	}
	if err := tagFields(args, data); err != nil {
		return nil, err
	}
	if err := repeatFields(args, data); err != nil {
		return nil, err
	}
	return data, nil
}

// tagFields: tags, or add_tags and remove_tags, into data. The two are
// applied to the tags the task has as the write reads it (applyText in
// package tasks), never here to those of an earlier read; beside tags,
// which replaces them all, they are refused.
func tagFields(args, data jsonobj.Obj) error {
	changes := args.Has("add_tags") || args.Has("remove_tags")
	if args.Has("tags") {
		if changes {
			return ToolErr("Give tags (the whole list, which replaces the task's tags) or add_tags and remove_tags (which change the tags it has), not both; nothing was done")
		}
		data["tags"] = args["tags"]
	}
	for _, f := range []string{"add_tags", "remove_tags"} {
		if args.Has(f) {
			tags, err := tagListArg(args, f)
			if err != nil {
				return err
			}
			data.Set(f, append([]string{}, tags...))
		}
	}
	return nil
}

// repeatFields: those given of repeat, repeat_every and repeat_from as the
// tasks API's rec_type, rec_interval and rec_from, into data; what isn't
// given is the task's own as the write reads it (tasklogic.ApplyRecurrence).
func repeatFields(args, data jsonobj.Obj) error {
	if args.Has("repeat") {
		switch repeat, _ := jsonobj.As[string](args["repeat"]); repeat {
		case "daily", "weekly", "monthly", "yearly":
			data.Set("rec_type", repeat)
		case "none":
			data.Set("rec_type", nil)
		default:
			return ToolErr("repeat must be daily, weekly, monthly, yearly or none")
		}
	}
	if args.Has("repeat_every") {
		data["rec_interval"] = args["repeat_every"]
	}
	if args.Has("repeat_from") {
		from, _ := jsonobj.As[string](args["repeat_from"])
		if from != "due" && from != "completion" {
			return ToolErr("repeat_from must be due or completion")
		}
		data.Set("rec_from", from)
	}
	return nil
}

// The tasks closest to a new one whose tags are suggested, and how many.
const (
	similarTasks  = 10
	tagsSuggested = 5
)

// tagHints: for a task just created, the tags on the tasks most like it
// (by its title and notes; open and done ones), most common first, which
// it lacks, so the model can offer them; and its tags no other task or page
// uses, which may be near-duplicates of existing ones.
func (tl *Tools) tagHints(task *access.Task, user asker.Asker) string {
	// The other tasks the user sees, by the wiki's search index (no task is
	// read to find the ones like this one).
	other := func(d *search.SearchDoc) bool {
		if !d.IsTask() {
			return false
		}
		t := d.Task()
		return t.ID != task.ID && tl.wk.Access.CanSeeTask(user, &t)
	}
	rq := &shared.Req{User: user}
	have := tasksyntax.TaskTagsLower(task)
	text := textsearch.ParseQuery(task.Title + " " + task.Description).Text
	counts := map[string]int{}
	var order []string
	if strings.TrimSpace(text) != "" {
		for _, d := range tl.wk.Search.SearchIndex(rq).SearchWhere(text, similarTasks, other) {
			for _, tag := range d.Task().Tags {
				tag = strings.ToLower(tag)
				if have[tag] {
					continue
				}
				if counts[tag] == 0 {
					order = append(order, tag)
				}
				counts[tag]++
				have[tag] = true // once per task
			}
			have = tasksyntax.TaskTagsLower(task)
		}
	}
	out := ""
	if len(order) > 0 {
		// Most common first; ties: the order the closest tasks named them.
		sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
		var hints []string
		for _, t := range order[:min(len(order), tagsSuggested)] {
			hints = append(hints, fmt.Sprintf("#%s (%d)", t, counts[t]))
		}
		out += "\n\nTags on similar tasks (offer the fitting ones; update_task's add_tags adds them): " +
			strings.Join(hints, ", ")
	}
	return out + tl.newTagsHint(rq, have, other)
}

// newTagsHint: tagHints' second half: which of the tags have nothing else
// rq's user sees uses, a task other takes or a page; "" where that can't be
// told, as a page or task they see can't be read. The pages' tags are those
// of the search index's docs: no page is read for it.
func (tl *Tools) newTagsHint(rq *shared.Req, have map[string]bool, other func(*search.SearchDoc) bool) string {
	if len(have) == 0 {
		return ""
	}
	all, err := tl.wk.Search.TaskDocsFor(rq)
	if err != nil {
		return ""
	}
	pages, err := tl.wk.Search.PageDocsFor(rq)
	if err != nil || tl.wk.Tasks.SeesUnreadTasks(rq.User) {
		return ""
	}
	used := map[string]bool{}
	for _, d := range all {
		if !other(d) {
			continue
		}
		task := d.Task()
		for t := range tasksyntax.TaskTagsLower(&task) {
			used[t] = true
		}
	}
	for _, d := range pages {
		for _, t := range d.Tags {
			used[t] = true
		}
	}
	var fresh []string
	for t := range have {
		if !used[t] {
			fresh = append(fresh, "#"+t)
		}
	}
	sort.Strings(fresh)
	if len(fresh) > 0 && len(used) > 0 {
		return "\n\nNew tags, used nowhere else yet: " + strings.Join(fresh, ", ") +
			". If one means an existing tag (list_tags), use that instead."
	}
	return ""
}

// commentArg: the comment as it would be stored, nil for none; one that
// would be refused is refused here, before the fields of the same call are
// written.
func commentArg(args jsonobj.Obj) (*string, error) {
	if !args.Has("comment") {
		return nil, nil
	}
	c, err := strArg(args, "comment", true)
	if err == nil {
		c, err = tasklogic.CommentText(c)
	}
	return &c, err
}

// notSpelledAnew: which tags add and remove name in two spellings, to be
// spelled as in add (tasksyntax.Retag), that one of the tasks written doesn't
// have, so there it wasn't put on; "" for none.
func notSpelledAnew(add, remove []string, written ...*access.Task) string {
	add, remove = taskmodel.CleanTags(add), taskmodel.CleanTags(remove)
	var missed []string
	for _, a := range add {
		same := func(t string) bool { return strings.ToLower(t) == strings.ToLower(a) }
		lacks := func(t *access.Task) bool { return !slices.ContainsFunc(t.Tags, same) }
		if !slices.Contains(remove, a) && slices.ContainsFunc(remove, same) && slices.ContainsFunc(written, lacks) {
			missed = append(missed, "#"+a)
		}
	}
	if missed == nil {
		return ""
	}
	return " " + strings.Join(missed, ", ") + " wasn't put on where the task has no such tag: one named in add_tags and remove_tags is only spelled anew."
}

// fieldList: the list a task's fields name ("" for none).
func fieldList(data jsonobj.Obj) string {
	s, _ := jsonobj.As[string](data["list"])
	return s
}
