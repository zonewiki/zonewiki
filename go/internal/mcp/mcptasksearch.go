// The MCP tool search_tasks: what it was asked, the tasks that match, in
// which order, and the answer's text.

package mcp

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
)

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
