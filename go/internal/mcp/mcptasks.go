// The MCP tools for tasks: search_tasks, create_task, update_task (tasks as
// the model reads them, its arguments as the fields of a task write).

package mcp

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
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
	lists := tl.wk.Tasks.TaskLists(user)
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
			base+tl.wk.Tasks.TaskLink(t, tasksyntax.TaskListRef(t, lists)))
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

// taskSearch: what search_tasks was asked for, read and checked
// (taskSearchAsked).
type taskSearch struct {
	q        *textsearch.Query
	want     map[string]bool // the tags, lowercase, each a task must have
	assignee string
	scope    string // the list's ref, InboxRef for the Inbox, "" for all
	status   string // open, closed or all
	updated  bool   // only the tasks with news for the user (status all)
	limit    int
	order    string // deadline or manual
	lists    map[string]wiki.ListInfo
	dates    func(access.Task) bool // the query's by:, start: and due: hold
	part     bool                   // a list or a task the user sees couldn't be read
	today    time.Time              // the wiki's, read once: the answer's and the date words'
}

func (tl *Tools) searchTasks(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	// Before the list asked for is looked up: one that can't be read isn't none.
	rq := &shared.Req{User: user}
	all, err := tl.wk.Search.TaskDocsFor(rq)
	if err != nil {
		return "", searchRefused(err)
	}
	s, err := tl.taskSearchAsked(args, user)
	if err != nil {
		return "", err
	}
	docs := tl.matchingTasks(s, user, all)
	if strings.TrimSpace(s.q.Text) != "" {
		if docs, err = tl.rankTasks(rq, s.q, docs); err != nil {
			return "", err
		}
	} else {
		docs = tl.sortTasks(s, docs, user)
	}
	return tl.taskSearchText(rq, docs, s, base), nil
}

// ownsScope: whether an owner's tasks may be in s's scope: of a list asked
// for its owner's alone, of the Inbox the owner's of user's; nil: all.
func (tl *Tools) ownsScope(s *taskSearch, user asker.Asker) func(access.Owner) bool {
	if s.scope == "" {
		return nil
	}
	of := tl.wk.Tasks.InboxOwner(user)
	if s.scope != tasksyntax.InboxRef {
		of = s.lists[s.scope].Owner
	}
	return func(o access.Owner) bool { return o == of }
}

// taskSearchAsked: search_tasks' arguments, checked in the order an
// assistant is told of them.
//
//zone:complex 18
func (tl *Tools) taskSearchAsked(args jsonobj.Obj, user asker.Asker) (*taskSearch, error) {
	query, err1 := strArg(args, "query", false)
	tag, err2 := strArg(args, "tag", false)
	assignee, err3 := strArg(args, "assignee", false)
	list, err4 := strArg(args, "list", false)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return nil, ToolErr("query, tag, list and assignee must be strings")
	}
	if _, err := queryArg(args, false); err != nil {
		return nil, err
	}
	rq := &shared.Req{User: user}
	s := &taskSearch{assignee: assignee, lists: tl.wk.Tasks.TaskListsFor(rq), today: tl.wk.Tasks.Today()}
	if err := s.scopeTo(list, rq.TasksPart); err != nil {
		return nil, err
	}
	s.status = "open"
	if args.Has("status") {
		s.status, _ = jsonobj.As[string](args["status"])
	}
	// updated: the tasks with news for the user (NewsFor), open or closed.
	s.updated = s.status == "updated"
	if s.updated {
		s.status = "all"
	}
	if s.status != "open" && s.status != "closed" && s.status != "all" {
		return nil, ToolErr("status must be open, closed, all or updated")
	}
	limit, err := mcpInt(args, "limit", 50, 200)
	if err != nil {
		return nil, err
	}
	s.limit = limit
	s.order = "deadline"
	if args.Has("order") {
		s.order, _ = jsonobj.As[string](args["order"])
	}
	if s.order != "deadline" && s.order != "manual" {
		return nil, ToolErr("order must be deadline or manual")
	}
	return s, tl.taskSearchWords(s, tag, query, user)
}

// scopeTo: s asks for the list alone ("": every task). part: some of s's
// lists couldn't be read, which matters where every task is asked for, or a
// list that isn't among them.
func (s *taskSearch) scopeTo(list string, part bool) error {
	list = tasksyntax.CleanList(strings.TrimLeft(strings.TrimSpace(list), "#"))
	if list == "" {
		s.part = part
	} else if l, ok := tasksyntax.ResolveList(list, s.lists); ok {
		s.scope = l.Ref
	} else if tasksyntax.IsInbox(list, s.lists) {
		s.scope = tasksyntax.InboxRef // list "inbox" (or "none"): the Inbox, the tasks in no list
	} else {
		return ToolErr("No list #" + list + " (list_tags shows the lists)" + partNote(part))
	}
	return nil
}

// taskSearchWords: s's tags, the query's date words (DateWords: by:,
// start:, due:, on s.today) and the rest of the query, the
// search's. A date word that names no day would find nothing, so it is
// refused, saying which.
func (tl *Tools) taskSearchWords(s *taskSearch, tag, query string, user asker.Asker) error {
	s.want = map[string]bool{}
	for _, t := range strings.Split(tag, ",") {
		if t = strings.ToLower(strings.TrimLeft(strings.TrimSpace(t), "#")); t != "" {
			s.want[t] = true
		}
	}
	dates, rest, bad := tl.wk.Tasks.DateWords(query, s.today)
	if bad != "" {
		return ToolErr(bad + " names no day: a day is today, tomorrow, a weekday, +3, +2w or YYYY-MM-DD")
	}
	s.dates = func(t access.Task) bool { return dates.Matches(tl.wk.Tasks, &t, user, user) }
	s.q = textsearch.ParseQuery(rest)
	return nil
}

// holds: t has every tag s wants and passes its date words.
func (s *taskSearch) holds(t *access.Task) bool {
	have := tasksyntax.TaskTagsLower(t)
	for w := range s.want {
		if !have[w] {
			return false
		}
	}
	return s.dates(*t) // a copy, or the compiler puts each task asked on the heap
}

// updatedTasks: the tasks the user's Tasks links count (UpdatesFor): of the
// open ones and those closed this month or last. A doc keeps a task's
// record, not its history, so they are asked for by id and owner, and a file
// that can't be read is told here (s.part): their docs may not need it.
func (tl *Tools) updatedTasks(s *taskSearch, user asker.Asker) taskmodel.TaskRefs {
	recent, recentWhole := tl.wk.Tasks.RecentUpdates(user)
	open, openWhole := tl.wk.Access.TaskFiles.OpenWhole(user)
	s.part = s.part || !recentWhole || !openWhole
	news := taskmodel.TaskRefs{}
	for _, t := range tl.wk.Tasks.UpdatesFor(user, open, recent) {
		news[taskmodel.TaskRef{ID: t.ID, Owner: t.Owner, Copy: true}] = true
	}
	return news
}

// matchingTasks: the tasks user sees that s matches, as the wiki's search
// documents (all: Search.TaskDocsFor), in their order there.
func (tl *Tools) matchingTasks(s *taskSearch, user asker.Asker, all []*search.SearchDoc) []*search.SearchDoc {
	q := s.q
	var news taskmodel.TaskRefs
	if s.updated {
		news = tl.updatedTasks(s, user)
	}
	var docs []*search.SearchDoc
	for _, d := range all {
		t := d.Task()
		if !tl.wk.Access.CanSeeTask(user, &t) || s.status != "all" && (s.status == "open") != t.IsOpen() || s.updated && !news.Has(t.ID, t.Owner) {
			continue
		}
		if s.holds(&t) && tasksyntax.InScope(&t, s.scope, s.lists, tl.wk.Tasks.InboxOwner(user)) && tl.wk.Tasks.AssigneeParamMatches(&t, s.assignee, user) && (!q.HasFilters() || tl.wk.Search.AcceptsWhere(q, d) && q.Accepts(d.Text(tl.wk.Search), d.Tags, d.Date(tl.wk.Search)) && !q.HoldsExcluded(d.IndexTokens(tl.wk.Search))) {
			docs = append(docs, d)
		}
	}
	return docs
}

// rankTasks: docs ranked by the index rq searches for q's words, among
// these tasks: it has every task's words in its file, so none is read to
// rank them. The error where the search is refused (PagesListed), whose
// index would hold no task either: never "no matching tasks".
func (tl *Tools) rankTasks(rq *shared.Req, q *textsearch.Query, docs []*search.SearchDoc) ([]*search.SearchDoc, error) {
	if err := tl.wk.Search.PagesListed(rq); err != nil {
		return nil, searchRefused(err)
	}
	x := tl.wk.Search.SearchIndex(rq)
	among := make(map[*search.SearchDoc]bool, len(docs))
	for _, d := range docs {
		among[d] = true
	}
	ranked := x.SearchWhere(q.Text, max(len(docs), 1), func(d *search.SearchDoc) bool { return among[d] })
	if tl.wk.Search.Semantic != nil {
		tl.wk.Search.Semantic.Poke()
		ranked = tl.wk.Search.Hybrid(ranked, search.BySimilarity(tl.wk.Search.TaskHits(q.Text, docs, max(len(docs), 1))), q, x)
	}
	if err := tl.wk.Search.PagesListed(rq); err != nil { // a part that failed since
		return nil, searchRefused(err)
	}
	return ranked, nil
}

// sortTasks: docs without words to rank them by: the open ones in s's
// order, then the closed ones, the last closed first.
func (tl *Tools) sortTasks(s *taskSearch, docs []*search.SearchDoc, user asker.Asker) []*search.SearchDoc {
	var open, done []*search.SearchDoc
	of := make(map[*search.SearchDoc]*access.Task, len(docs)) // each one's task, copied once
	for _, d := range docs {
		t := d.Task()
		of[d] = &t
		if t.IsOpen() {
			open = append(open, d)
		} else {
			done = append(done, d)
		}
	}
	or9 := func(s string) string { return tasklogic.FirstNonEmpty(s, "9999") }
	if s.order == "manual" {
		// My tasks has the user's own order, across lists (MineOrder):
		// its tasks first, as that view shows them (one not yet placed
		// there on top, one no one has at the bottom; update_task's
		// position with mine moves them);
		// then the rest space by space, each in its own order (OpenOrder),
		// as All tasks shows them. One list's tasks are in its order, as
		// its view shows them (update_task's position).
		own := map[string]int{}
		if s.scope == "" {
			for i, id := range tl.wk.Tasks.MineOrder(user) {
				own[id] = i + 1
			}
		}
		before := tasksyntax.OpenOrder(tl.wk.Access.SpaceOrder(user))
		sort.SliceStable(open, func(i, j int) bool {
			a, b := of[open[i]], of[open[j]]
			if x, y := own[a.ID], own[b.ID]; x != 0 || y != 0 {
				return x != 0 && (y == 0 || x < y)
			}
			return before(a, b) < 0
		})
	} else {
		sort.SliceStable(open, func(i, j int) bool {
			a, b := of[open[i]], of[open[j]]
			if x, y := or9(a.DueDate), or9(b.DueDate); x != y {
				return x < y
			}
			if x, y := or9(a.StartDate), or9(b.StartDate); x != y {
				return x < y
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		})
	}
	sort.SliceStable(done, func(i, j int) bool {
		return of[done[i]].ClosedAt > of[done[j]].ClosedAt
	})
	return append(open, done...)
}

// taskSearchText: search_tasks' answer: today, how many tasks match, and
// the first of them, as many as s asks; and that some may be missing, a
// shown one's text too, so asked once they are read.
func (tl *Tools) taskSearchText(rq *shared.Req, docs []*search.SearchDoc, s *taskSearch, base string) string {
	limit := s.limit
	day := tasksyntax.IsoDay(s.today)
	var body []string
	names := tl.wk.Tasks.TaskNames(rq.User)
	for _, d := range docs[:min(limit, len(docs))] {
		body = append(body, tl.mcpTaskText(names, d.WholeTask(), base, rq.User, s.lists))
	}
	s.part = s.part || tl.wk.Search.TasksLeftOut(rq, s.q, tl.ownsScope(s, rq.User))
	if len(docs) == 0 && s.part {
		return "Today is " + day + ". No matching tasks in what could be read." + partUnread
	} else if len(docs) == 0 {
		return "Today is " + day + ". No matching tasks."
	}
	count := fmt.Sprintf("%d matching tasks", len(docs))
	if len(docs) > limit {
		count += fmt.Sprintf(", the first %d shown", limit)
	}
	return "Today is " + day + ". " + count + ":\n\n" + strings.Join(body, "\n\n---\n\n") + partNote(s.part)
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

func splitComma(s string) []string { return strings.Split(s, ",") }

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

func (tl *Tools) createTaskTool(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	args = givenArgs(args)
	if _, err := strArg(args, "title", true); err != nil {
		return "", err
	}
	data, err := tl.taskFields(args)
	if err != nil {
		return "", err
	}
	if err := tl.listReached(fieldList(data), user); err != nil {
		return "", err
	}
	if err := tl.assignedInInbox(data, user); err != nil {
		return "", err
	}
	// A position in the manual order, in the same commit; without, on top,
	// as a new task goes.
	pos, err := tl.positionArg(args, user)
	if err != nil {
		return "", err
	}
	if pos != nil {
		data.Set("position", pos.Field())
	}
	msg, err := commitMsg(commitwords.TaskCreated.Say(), args)
	if err != nil {
		return "", err
	}
	task, err := tl.wk.Tasks.CreateTask(user, data, msg)
	if task == nil {
		return "", err
	}
	// With an error too: the web's handler shows the task only where the
	// store placed it (a commit that failed), so a retry finds it rather
	// than makes it twice; any other error replaces it.
	head := "Created (today is " + tasksyntax.IsoDay(tl.wk.Tasks.Today()) + ")."
	if pos != nil {
		head += " " + tl.positionText(task, user)
	}
	return head + "\n\n" + tl.mcpTaskText(tl.wk.Tasks.TaskNames(user), task, base, user, tl.wk.Tasks.TaskLists(user)) + unversionedOf(tl.wk.Tasks.GitIgnoredTasks(task)).note() + tl.tagHints(task, user), err
}

// assignedInInbox: as c t in the browser: without a list, a new task goes
// into the user's Inbox, which is theirs alone. A task for
// someone else needs a shared list (their own is theirs as it is): say
// which there are rather than refuse with the write's own words.
func (tl *Tools) assignedInInbox(data jsonobj.Obj, user asker.Asker) error {
	if data.Has("assignee") && !data.Null("assignee") && !tl.wk.Tasks.InboxOwner(user).Shared() {
		s, _ := tasklogic.AsStr(data["assignee"], "assignee")
		ref, _ := tasklogic.AsStr(data["list"], "list")
		lists := tl.wk.Tasks.TaskLists(user)
		if name := taskmodel.CleanAssignee(s); name != "" && name != "none" && name != "me" && name != user.Name && (!data.Has("list") || data.Null("list") || tasksyntax.CleanList(ref) == "" || tasksyntax.IsInbox(ref, lists)) {
			return tl.sharedListNeeded(user, lists)
		}
	}
	return nil
}

// sharedListNeeded: the refusal of a task assigned to someone else in the
// Inbox, naming the shared lists of lists the user writes in.
func (tl *Tools) sharedListNeeded(user asker.Asker, lists map[string]wiki.ListInfo) error {
	var shared []string
	read := false // a shared list the user only reads
	for _, r := range tasksyntax.SortedKeys(lists) {
		if l := lists[r]; !l.Private() && tl.wk.Access.CanWriteList(user, l) {
			shared = append(shared, r)
		} else if !l.Private() {
			read = true
		}
	}
	if len(shared) == 0 && read {
		return ToolErr("A task assigned to someone else has to be in a shared list, and of those there is none the user writes in")
	} else if len(shared) == 0 {
		return ToolErr("A task assigned to someone else has to be in a shared list, and this wiki has none: make one with create_task_list, then pass it as list")
	}
	return ToolErr("A task assigned to someone else has to be in a shared list (without one it is in the user's Inbox, which only they see). Pass list: " + strings.Join(shared, ", "))
}

// positionArg: the position in the manual order that position, after or
// before gives (one of them), as the tasks API takes it (tasklogic.PositionField);
// nil for none. after and before name a task as findTask finds it: one the
// user sees, so one they don't is no task here either.
func (tl *Tools) positionArg(args jsonobj.Obj, user asker.Asker) (*wiki.OrderPos, error) {
	var given []string
	for _, k := range []string{"position", "after", "before"} {
		if args.Has(k) && !args.Null(k) {
			given = append(given, k)
		}
	}
	if len(given) == 0 {
		return nil, nil
	}
	if len(given) > 1 {
		return nil, ToolErr("Give one of position, after and before, not " + strings.Join(given, " and "))
	}
	s, err := strArg(args, given[0], true)
	if err != nil {
		return nil, err
	}
	if given[0] == "position" {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "top" && s != "bottom" {
			return nil, ToolErr("position must be top or bottom")
		}
		return &wiki.OrderPos{At: s}, nil
	}
	by, err := tl.findTask(s, user)
	if err != nil {
		return nil, err
	}
	if !by.IsOpen() {
		return nil, ToolErr("“" + by.Title + "” is closed: only open tasks have a position in the manual order")
	}
	return &wiki.OrderPos{At: given[0], Task: tasklogic.RefText(by)}, nil
}

// positionText: where task is now in its list's manual order, as the
// list's view shows it: between which of the list's ranked tasks.
func (tl *Tools) positionText(task *access.Task, user asker.Asker) string {
	var ranked []*access.Task
	for _, t := range tl.wk.Access.TaskFiles.Open(user) {
		if t.SortOrder != nil && t.List == task.List && t.Owner == task.Owner {
			ranked = append(ranked, t)
		}
	}
	slices.SortStableFunc(ranked, func(a, b *access.Task) int { return cmp.Compare(*a.SortOrder, *b.SortOrder) })
	i := slices.IndexFunc(ranked, func(t *access.Task) bool { return t.ID == task.ID })
	if i < 0 {
		return ""
	}
	where := "the Inbox"
	if list := tasksyntax.TaskListRef(task, tl.wk.Tasks.TaskLists(user)); list != "" {
		where = list
	}
	text := "In the manual order of " + where + " it comes "
	switch {
	case len(ranked) == 1:
		return "It is the only ranked task of " + where + "."
	case i == 0:
		text += "first, before “" + ranked[1].Title + "”"
	case i == len(ranked)-1:
		text += "last, after “" + ranked[i-1].Title + "”"
	default:
		text += "after “" + ranked[i-1].Title + "” and before “" + ranked[i+1].Title + "”"
	}
	return text + "."
}

// mineArg: update_task's mine: its position is in the user's own order of
// My tasks (PositionMine), not in the lists'. It goes with a position only.
func mineArg(args jsonobj.Obj, pos *wiki.OrderPos) (bool, error) {
	mine, err := boolArg(args, "mine")
	if err == nil && mine && pos == nil {
		err = ToolErr("mine goes with a position (position, after or before): it puts the task there in the user's own order of My tasks")
	}
	return mine, err
}

// minePositionText: where task is now in the user's own order of My tasks.
func (tl *Tools) minePositionText(task *access.Task, user asker.Asker) string {
	order := tl.wk.Tasks.MineOrder(user)
	i := slices.Index(order, task.ID)
	if i < 0 {
		return ""
	}
	title := map[string]string{}
	for _, t := range tl.wk.Access.TaskFiles.Open(user) {
		title[t.ID] = t.Title
	}
	text := "In the user's own order of My tasks it comes "
	switch {
	case len(order) == 1:
		return "It is the only task in My tasks."
	case i == 0:
		text += "first, before “" + title[order[1]] + "”"
	case i == len(order)-1:
		text += "last, after “" + title[order[i-1]] + "”"
	default:
		text += "after “" + title[order[i-1]] + "” and before “" + title[order[i+1]] + "”"
	}
	return text + "."
}

// taskStatusFields: a status as the tasks API's field and its value.
var taskStatusFields = map[string]struct {
	field string
	value bool
}{"done": {"completed", true}, "open": {"completed", false}, "wont_do": {"wont_do", true}, "skip": {"skip", true}}

// otherArgs: the arguments the client sent besides those named, A–Z (not
// the connection's name callMCPTool adds, ViaArg: no client sent it).
func otherArgs(args jsonobj.Obj, allowed ...string) []string {
	var other []string
	for k := range args {
		if k != ViaArg && !slices.Contains(allowed, k) {
			other = append(other, k)
		}
	}
	sort.Strings(other)
	return other
}

// updateTaskTool: one task's fields, status, comment and position in the
// manual order; ids instead of id tags and moves several tasks
// (tasksBatchTool). A task is never deleted: wont_do closes one undone.
func (tl *Tools) updateTaskTool(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	args = givenArgs(args)
	if args.Has("ids") {
		if args.Has("id") {
			return "", ToolErr("Give id or ids, not both")
		}
		if other := otherArgs(args, "ids", "add_tags", "remove_tags", "position", "after", "before", "mine", "summary"); len(other) > 0 {
			return "", ToolErr("With ids only add_tags and remove_tags or a position (position, after, before) work, not " + strings.Join(other, ", ") +
				"; change the rest one task (id) at a time")
		}
		return tl.tasksBatchTool(args, user)
	}
	u, err := tl.taskUpdateAsked(args, user)
	if err != nil {
		return "", err
	}
	task, err := tl.applyTaskUpdate(u, user)
	if err != nil {
		return "", err
	}
	return tl.taskUpdateText(u, task, base, user) + unversionedOf(tl.wk.Tasks.GitIgnoredTasks(task)).note(), nil
}

// taskUpdate: what update_task with id was asked for, read and checked
// (taskUpdateAsked).
type taskUpdate struct {
	task    *access.Task
	status  string      // as given, "" for none
	comment *string     // nil for none
	data    jsonobj.Obj // the tasks API's fields, the status's among them
	pos     *wiki.OrderPos
	mine    bool // pos is in the user's own order of My tasks
	suffix  commitwords.Subject
}

// taskUpdateAsked: update_task's arguments for one task, checked in the
// order an assistant is told of them; the task is one the user sees.
func (tl *Tools) taskUpdateAsked(args jsonobj.Obj, user asker.Asker) (*taskUpdate, error) {
	raw, err := strArg(args, "id", true)
	if err != nil {
		return nil, err
	}
	u := &taskUpdate{}
	if u.task, err = tl.findTask(raw, user); err != nil {
		return nil, err
	}
	u.status, _ = jsonobj.As[string](args["status"])
	if u.comment, err = commentArg(args); err != nil {
		return nil, err
	}
	if u.data, err = tl.taskFields(args); err != nil {
		return nil, err
	}
	if err := tl.listReached(fieldList(u.data), user); err != nil {
		return nil, err
	}
	if args.Has("status") {
		f, ok := taskStatusFields[u.status]
		if !ok {
			return nil, ToolErr("status must be open, done, wont_do, skip (a task can't be deleted: wont_do closes it undone)")
		}
		u.data.Set(f.field, f.value)
	}
	if u.pos, err = tl.positionArg(args, user); err != nil {
		return nil, err
	}
	if u.mine, err = mineArg(args, u.pos); err != nil {
		return nil, err
	}
	if err := u.oneCommit(); err != nil {
		return nil, err
	}
	if u.suffix, err = msgSuffix(args); err != nil {
		return nil, err
	}
	return u, nil
}

// oneCommit: why u isn't one commit's work: a position in the user's own
// order of My tasks (a commit of their own file) beside anything else, or
// nothing at all.
func (u *taskUpdate) oneCommit() error {
	fields := len(u.data) > 0 || u.comment != nil
	switch {
	case u.mine && fields:
		return ToolErr("A position with mine goes alone, without fields, a status or a comment: make two calls, first one with those, then one with id, the position and mine; nothing was done")
	case !fields && u.pos == nil:
		return ToolErr("Nothing to change: give the fields to set, a status, a comment or a position")
	}
	return nil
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

// applyTaskUpdate: u written, in one commit; the task as it is after. A
// position alone is a move, as a drop in a list's view is, and goes with
// fields or a comment into their commit; one in My tasks' order is the
// user's own, kept apart from the tasks (taskUpdateAsked: it comes alone).
func (tl *Tools) applyTaskUpdate(u *taskUpdate, user asker.Asker) (*access.Task, error) {
	if u.mine {
		return u.task, tl.wk.Tasks.PositionMine(user, []string{tasklogic.RefText(u.task)}, *u.pos, commitwords.MyTasksReordered.Say()+u.suffix)
	}
	if len(u.data) == 0 && u.comment == nil {
		moved, err := tl.wk.Tasks.ReorderTasks(user, []string{tasklogic.RefText(u.task)}, *u.pos, commitwords.TasksReordered.Say()+u.suffix)
		if err != nil {
			return nil, err
		}
		return moved[0], nil
	}
	c := tasklogic.TaskChange{Data: maps.Clone(u.data), Comment: u.comment, Suffix: u.suffix}
	if u.pos != nil {
		c.Data.Set("position", u.pos.Field())
	}
	task, err := tl.wk.Tasks.ChangeTask(user, tasklogic.RefText(u.task), c)
	if err != nil {
		return nil, moveHint(err)
	}
	return task, nil
}

// taskUpdateText: update_task's answer for one task: what was done, where
// it is now in the order it was moved in, the task, and the next
// occurrence a repeating task's done or skip made.
func (tl *Tools) taskUpdateText(u *taskUpdate, task *access.Task, base string, user asker.Asker) string {
	var did []string
	switch {
	case len(u.data) > 0:
		did = append(did, "Updated")
	case u.pos != nil:
		did = append(did, "Moved")
	}
	if u.comment != nil {
		did = append(did, "comment added")
	}
	head := strings.Join(did, ", ")
	head = strings.ToUpper(head[:1]) + head[1:] + "."
	if u.mine {
		head += " " + tl.minePositionText(task, user)
	} else if u.pos != nil {
		head += " " + tl.positionText(task, user)
	}
	if (u.data.Has("rec_interval") || u.data.Has("rec_from")) && !u.data.Has("rec_type") && task.Recurrence == nil {
		head += " It doesn't repeat, so repeat_every and repeat_from changed nothing: give repeat with them."
	}
	add, _ := tasklogic.AsStrList(u.data["add_tags"], "add_tags") // checked by the write
	remove, _ := tasklogic.AsStrList(u.data["remove_tags"], "remove_tags")
	head += notSpelledAnew(add, remove, task)
	lists := tl.wk.Tasks.TaskLists(user)
	names := tl.wk.Tasks.TaskNames(user)
	out := head + "\n\n" + tl.mcpTaskText(names, task, base, user, lists)
	if u.status == "done" || u.status == "skip" {
		if t := nextOccurrence(tl.wk.Access.TaskFiles.Open(user), task); t != nil {
			out += "\n\nNext occurrence:\n\n" + tl.mcpTaskText(names, t, base, user, lists)
		}
	}
	return out
}

// nextOccurrence: the open task of open that closing task made, in its own
// space, as another may have a task of the same id with one of its own; nil
// for none.
func nextOccurrence(open []*access.Task, task *access.Task) *access.Task {
	i := slices.IndexFunc(open, func(t *access.Task) bool {
		return t.SpawnedFrom == task.ID && t.Owner == task.Owner && t.IsOpen()
	})
	if i < 0 {
		return nil
	}
	return open[i]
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

// renameTaskListTool: a list renamed, with its tasks, the pins, and the
// embeds and links on pages that name it (RenameListOp); or, where
// new_name names a space, moved there (moveTaskList).
func (tl *Tools) renameTaskListTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	ref, err := strArg(args, "list", true)
	if err != nil {
		return "", err
	}
	name, err := strArg(args, "new_name", true)
	if err != nil {
		return "", err
	}
	if err := tl.listReached(ref, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	// A new name written with a space is a move there, but in the list's
	// own space, where it is a rename (north/jobs to north/chores).
	if to := tasksyntax.ParseListAddress(name); to.Space != "" {
		owner, found := tl.wk.Tasks.ListSpaceOwner(user, to.Space)
		l, ok := tasksyntax.ResolveList(tasksyntax.CleanList(ref), tl.wk.Tasks.TaskLists(user))
		if !found || !ok || l.Owner != owner {
			return tl.moveTaskList(ph, args, ref, to, base, suffix, user)
		}
		name = to.Name
	}
	done, err := tl.wk.Tasks.RenameListOp(ph, user, ref, name, suffix, func(pages []string) error { return tl.checkGuides(args, pages, user) })
	if err != nil {
		return "", err
	}
	unversioned := tl.unversionedPages(done.Pages...).and(unversionedOf(tl.wk.Tasks.GitIgnoredList(user, done.Ref)))
	out := fmt.Sprintf("Renamed the list %s to %s%s: %d %s", tasksyntax.CleanList(ref), done.Ref, unversioned.commits(", in one commit"), done.Tasks, history.Plural(done.Tasks, "task"))
	if len(done.Pages) > 0 {
		out += fmt.Sprintf(", %d %s (%s)", len(done.Pages), history.Plural(len(done.Pages), "page"), strings.Join(done.Pages, ", "))
	}
	return out + ".\n" + base + tasksyntax.ListHref(done.Ref) + unversioned.note(), nil
}

// moveTaskList: rename_task_list with a new_name that names a space
// ("recipes/todo", "main/todo"): the list ref moved there under its name,
// as Who sees… moves a shared list (SetListPlaceOp) and Make shared… a
// private one (ShareListOp), asked first: confirm is the yes to the
// question the first try was refused with (moveHint), of the list's
// address there. Moved and renamed in one call it isn't, nor into a
// personal space.
func (tl *Tools) moveTaskList(ph shared.PagesHeld, args jsonobj.Obj, ref string, to wiki.ListAddress, base string, suffix commitwords.Subject, user asker.Asker) (string, error) {
	if err := tl.listReached(to.String(), user); err != nil {
		return "", err
	}
	owner, _ := tl.wk.Tasks.ListSpaceOwner(user, to.Space)
	if owner.Personal() {
		return "", ToolErr("A list doesn't move into a personal space: a shared list stays shared")
	}
	l, ok := tasksyntax.ResolveList(tasksyntax.CleanList(ref), tl.wk.Tasks.TaskLists(user))
	if ok && to.Name != l.Name {
		return "", ToolErr("Move the list or rename it, not both in one call: new_name " + strconv.Quote(to.Space+"/"+l.Name) + " moves it")
	}
	confirm, err := strArg(args, "confirm", false)
	if err != nil {
		return "", err
	}
	group, _ := owner.Group()
	yes := shared.ConfirmedDigest(confirm, tasksyntax.ListRef(owner, to.Name))
	var moved string
	guides := func(pages []string) error { return tl.checkGuides(args, pages, user) }
	if ok && l.Private() {
		moved, err = tl.wk.Tasks.ShareListOp(ph, user, ref, group, yes, suffix, guides)
	} else {
		moved, err = tl.wk.Tasks.SetListPlaceOp(ph, user, ref, group, yes, suffix, guides)
	}
	if err != nil {
		return "", moveHint(err)
	}
	return fmt.Sprintf("Moved the list %s to %s, with its tasks.\n", tasksyntax.CleanList(ref), moved) + base + tasksyntax.ListHref(moved) + unversionedOf(tl.wk.Tasks.GitIgnoredList(user, moved)).note(), nil
}

// createTaskListTool: a new task list in the space space names (main,
// private: the user's own, private/<name> one of their private spaces, a
// made space's name; without, the main space
// where the user writes lists there through this connection).
func (tl *Tools) createTaskListTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	name, err := strArg(args, "name", true)
	if err != nil {
		return "", err
	}
	owner, err := tl.newListSpace(args, user)
	if err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	private, group := tasksyntax.NewListPlace(owner)
	ref, err := tl.wk.Tasks.CreateListOp(ph, user, name, private, true, group, suffix)
	if err != nil {
		return "", err
	}
	seen := ""
	if by := tl.wk.Access.ListSeenBy(owner, user); by != "" {
		seen = ", seen with its tasks by " + by
	}
	// The embed names it with its space, so it shows this list on a page of any space.
	embed := tasksyntax.ListRefOnAnyPage(owner, tasksyntax.ParseListAddress(ref).Name)
	shows := " shows it on a page."
	if private {
		// private/<name> names each reader's own list.
		shows = " shows it on a page to the user alone; another reader of the page sees their own list " + embed + " there, not this one."
	}
	return "Created the list " + ref + seen + ". create_task's and update_task's list puts a task in it; " +
		"[[tasks: list=" + embed + "]]" + shows + "\n" + base + tasksyntax.ListHref(ref) + unversionedOf(tl.wk.Tasks.GitIgnoredList(user, ref)).note(), nil
}

// newListSpace: whose create_task_list's list is, by its space: a space
// the user's lists are seen in through this connection (ListSpaceOwner);
// without space the main space, where they write lists there. Any other
// is refused naming the spaces reached, alike for a space there is none
// of, one they aren't in and one the connection wasn't given.
func (tl *Tools) newListSpace(args jsonobj.Obj, user asker.Asker) (owner access.Owner, err error) {
	space, err := strArg(args, "space", false)
	if err != nil {
		return owner, err
	}
	word := strings.ToLower(strings.TrimSpace(space))
	if word == "" {
		owner, ok := tl.wk.Tasks.ListSpaceOwner(user, "main")
		if !ok || tl.wk.Access.MayPutAt(user, owner) != nil {
			return owner, ToolErr("Give space: the main space isn't one the user writes lists in here; " + tl.spacesReached(user))
		}
		return owner, nil
	}
	owner, ok := tl.wk.Tasks.ListSpaceOwner(user, word)
	if !ok {
		return owner, ToolErr(strconv.Quote(strings.TrimSpace(space)) + " is no space reached here; " + tl.spacesReached(user))
	}
	return owner, nil
}

// fieldList: the list a task's fields name ("" for none).
func fieldList(data jsonobj.Obj) string {
	s, _ := jsonobj.As[string](data["list"])
	return s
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
