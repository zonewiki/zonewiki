// The tasks' two kinds of embed in page text, [[tasks: …]] (a list's view)
// and [[task:…]] (one task), as the registry of package embeds takes them
// (TaskKinds), which New hands to the pages (Pages.Kinds): what an
// embed names, its words for search, and a moved page's lists (listsKept).

package tasks

import (
	"regexp"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// TaskKinds: the tasks' kinds of embed, in the order their views run:
// [[tasks: …]], then [[task:…]].
func (tk *Tasks) TaskKinds() []embeds.Kind {
	return []embeds.Kind{tasksKind{tk}, taskKind{tk}}
}

// tasksKind: [[tasks: …]], a list's view. It names the list list= names,
// as written; a move of a page keeps the lists it showed (listsKept); its
// words are the text as it is (search keeps the embed as written).
type tasksKind struct{ cn *Tasks }

// Name: "tasks", what stands before the colon.
func (tasksKind) Name() string { return "tasks" }

// Pattern: one [[tasks: …]] (tasksyntax.TasksRE), its args in group 1.
func (tasksKind) Pattern() *regexp.Regexp { return tasksyntax.TasksRE }

// ForReaders: false: what a list's view shows is worked out for its reader
// when the page is rendered, its words are the embed as written.
func (tasksKind) ForReaders() bool { return false }

// Inline: false: a list's view stands in a page, not in a task's notes.
func (tasksKind) Inline() bool { return false }

// Refs: the list list= names, as written; none where it names none.
func (tasksKind) Refs(args string) []embeds.Ref {
	if list := tasksyntax.ParseTasksParams(args).Get("list"); list != "" {
		return []embeds.Ref{{Kind: "tasks", Name: list}}
	}
	return nil
}

// Rewrite: the text of the page m.Slug, which moves to m.NewSlug (or of
// a note appended to it), with its lists kept (listsKept); a text that
// sees a space's store renamed whole (m.Space) with the lists it names of
// the space's renamed (spaceListsRenamed).
func (k tasksKind) Rewrite(text string, m embeds.Move) string {
	if m.Space != nil {
		return spaceListsRenamed(text, *m.Space)
	}
	return k.cn.listsKept(text, m.Slug, m.NewSlug)
}

// Words: the text unchanged: search keeps a [[tasks: …]] as written.
func (tasksKind) Words(_ embeds.Site, text string) string { return text }

// taskKind: [[task:…]], one task by its id or its id's start. It names
// that start; a move leaves it as it is (an id doesn't move); its words
// are the task's title where every reader of the page sees the task.
type taskKind struct{ cn *Tasks }

// Name: "task", what stands before the colon.
func (taskKind) Name() string { return "task" }

// Pattern: one [[task:…]] (tasksyntax.TaskRefRE), the id's start in group 1.
func (taskKind) Pattern() *regexp.Regexp { return tasksyntax.TaskRefRE }

// ForReaders: true: its words are a task's title, which only the task's
// readers may see.
func (taskKind) ForReaders() bool { return true }

// Inline: true: a [[task:…]] is read in a task's notes and comments too.
func (taskKind) Inline() bool { return true }

// Refs: the task's id, or its start, as written.
func (taskKind) Refs(args string) []embeds.Ref {
	return []embeds.Ref{{Kind: "task", Name: args}}
}

// Rewrite: the text unchanged: a task's id doesn't move with a page.
func (taskKind) Rewrite(text string, _ embeds.Move) string { return text }

// Words: text with each [[task:…]] replaced by its task's title
// (mdtext.PlainTaskTitle), code included, where every reader of the page
// at sees the task (TasksEveryReaderSees), else by ""; with no page, by ""
// for every task. Search reads a page's text through it (SearchText, SemanticText).
func (k taskKind) Words(at embeds.Site, text string) string {
	ms := tasksyntax.TaskRefRE.FindAllStringSubmatch(text, -1)
	if ms == nil {
		return text
	}
	var tasks map[string]*access.Task
	if at.Slug != "" {
		refs := make([]string, len(ms))
		for i, m := range ms {
			refs[i] = strings.ToLower(m[1])
		}
		tasks = k.cn.TasksEveryReaderSees(k.cn.PlaceOf(at.Slug), refs)
	}
	return tasksyntax.TaskRefRE.ReplaceAllStringFunc(text, func(s string) string {
		if t := tasks[strings.ToLower(tasksyntax.TaskRefRE.FindStringSubmatch(s)[1])]; t != nil {
			return mdtext.PlainTaskTitle(t.Title)
		}
		return ""
	})
}

// listsKept: the text of a page that moves from slug to newSlug (or of a
// note appended to the page newSlug), so that it shows the lists it
// showed: where the space whose lists a plain name means changes
// (ListsHome), an embed's plain name ([[tasks: list=todo]]) that named a
// list of the space it leaves becomes that list's address as the space it
// enters writes it (ListRefOn: main/todo, dev/todo), where every reader of
// newSlug sees that space (Within). Elsewhere it stays plain: an address
// would name a space to readers outside it, or (private/) a list of each
// reader's own. A name that named no list, an address with its space
// (read alike in every space) and a link's (read where there is no page)
// stay, and so does code (tasksyntax.RewriteListRefs).
func (tk *Tasks) listsKept(text, slug, newSlug string) string {
	from, to := tk.ListsHome(slug), tk.ListsHome(newSlug)
	if from == to || !tk.Within(tk.PlaceOf(newSlug), tk.OwnerPlace(from)) {
		return text
	}
	reg := tk.TaskFiles.ReadLists(from)
	return tasksyntax.RewriteListRefs(text, from, func(ref string, _ access.Owner, link bool) string {
		a := tasksyntax.ParseListAddress(ref)
		if link || a.Space != "" || reg.Find(a.Name) == nil {
			return ref
		}
		return tasksyntax.ListRefOn(from, a.Name, to)
	})
}

// spaceListsRenamed: text, whose plain list names are read in r.Home's
// space, with every list's address it names of r.From's (an embed's, a
// /tasks?list= link's: tasksyntax.RenameListInText) naming the list of the
// same name of r.To, as the space it is read in writes it (ListRefOn; a
// text read in From's space is read in To's now); any other stays, and
// so does code. Computed from r alone, so a second run changes nothing.
func spaceListsRenamed(text string, r embeds.SpaceRename) string {
	from, to, own := taskmodel.ParseOwner(r.From), taskmodel.ParseOwner(r.To), taskmodel.ParseOwner(r.Home)
	return tasksyntax.RenameListInText(text, own, func(ref string, home access.Owner) string {
		owner, name, ok := tasksyntax.AddressedList(ref, home, own)
		if !ok || owner != from {
			return ref
		}
		if home == from {
			home = to
		}
		return tasksyntax.ListRefOn(to, name, home)
	})
}
