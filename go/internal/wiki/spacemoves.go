// A move to another space, of a page, a task or a list (Who may move a
// page to another space in docs/spec/users.md; A task or list in another
// space in docs/spec/tasks.md): asked first. A page's move asks
// moveQuestion (checkReaders): who will see it, who no longer will; a
// task's or a list's asks the same, in the page question's words and with
// the same yes (ConfirmValue), or that the same people see it there. Who
// may move it is asked by the doors' own checks before (CanWrite of both
// ends; CanWriteList, CanManageList, MayPutAt): this file says only
// whether a move crosses spaces, what it asks and whether a yes is to
// that question, and where Share… offers a page to go (ShareTargets).

package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// spaceMoveQuestion: what moving what (a task by its title, a list by its
// name, a list's tasks) out of the place of from into the place of to
// asks first: nil where both are one place, and so without users, where
// there is one. subject: what moves, beyond its words (a task's id, a
// list's address, the ids of the tasks it takes along, where they go),
// which the yes is to as well, so a yes to one move is none to another;
// the facts add who loses and who gains it, by name, and both member
// lists with their roles, as a page's move's do (moveFacts). name: the
// list's address it goes to, which its yes names (AskError.Yes). given:
// whom what moves is given to (a task's assignee, a list's tasks'); those
// of them who only read where it goes are named, as their tasks count as
// no one's there (ReadersAmong; who isn't there at all loses it, and is
// named so).
func (wk *Wiki) spaceMoveQuestion(what said, subject, name string, from, to access.Owner, given []string) *AskError {
	s := wk.Settings()
	if s.Users == nil {
		return nil
	}
	f, t := wk.OwnerPlace(from), wk.OwnerPlace(to)
	if f == t {
		return nil
	}
	ask := wk.crossingSaid(f, t, what, false)
	readers := wk.ReadersAmong(s, t, given)
	if len(readers) > 0 {
		title, _, _ := wk.SpaceWords(t)
		ask = msgMoveAskThen.With(ask, msgSpaceMoveReadsOnly.With(title, peopleNamed(readers)))
	}
	return &AskError{
		said:  ask,
		facts: fmt.Sprintf("%s\n%s%sreads only %q\n", subject, wk.crossingFacts(f, t), wk.memberFacts(f, t), readers),
		name:  name,
	}
}

// confirmedMove: nil where the move asks nothing (ask nil) or confirm is
// the yes to its question of a move to the name to (ConfirmValue: the
// name, # and the digest of the question and its facts); else the
// question, asked (again). A yes to another name, or to a question that
// changed since (a member list, a role, the tasks a list takes along), is
// none.
func confirmedMove(ask *AskError, confirm, to string) error {
	if ask == nil {
		return nil
	}
	if name, digest := SplitConfirm(confirm); tasksyntax.CleanList(name) == to && digest == ask.Digest() {
		return nil
	}
	return ask
}

// taskMoveAsked: the task t going to the list to (of its write data), as
// far as that takes it to another space: nil within one; else refused
// where the same write changes its comments (a move is a write of its
// own, so the space's history holds the task as it was there, unchanged
// by the write that takes it out), and asked first (AskError) until data's
// confirm is the yes to the question of that move (confirmedMove, to the
// list's address), which names given, whom the write gives it to, where
// they only read there (spaceMoveQuestion). Refused first, before any
// question, where user doesn't write where the task is (MayWriteTasksAt:
// its space archived, read alone), which the write would be after the yes.
func (wk *Wiki) taskMoveAsked(user access.Asker, t *access.Task, data JSONObj, to ListInfo, given string) error {
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(t.Owner)); err != nil {
		return err
	}
	ask := wk.spaceMoveQuestion(tasklogic.MsgQuoted.With(t.Title), "task "+t.ID+" "+tasksyntax.ListRef(t.Owner, t.List)+" "+to.Ref, to.Ref, t.Owner, to.Owner, []string{given})
	if ask == nil {
		return nil
	}
	if data.Has("comments") {
		return refusal.Refuse(msgTaskMoveAlone)
	}
	confirm := ""
	if data.Has("confirm") && !data.Null("confirm") {
		s, err := tasklogic.AsStr(data["confirm"], "confirm")
		if err != nil {
			return err
		}
		confirm = s
	}
	return confirmedMove(ask, confirm, to.Ref)
}

// leavesAsked: a move out of a space that asks ask first (nil: none,
// within one space): ask until yes is its digest. nil: the move may go on.
func (wk *Wiki) leavesAsked(ask *AskError, yes string) error {
	if ask == nil {
		return nil
	}
	if yes != ask.Digest() {
		return ask
	}
	return nil
}

// listMoveQuestion: what moving the list l (of those tasks, its own) to the
// place of to asks first (spaceMoveQuestion; nil within one place): of the
// list by its name, its yes to the list, its address there and the tasks
// it takes along.
func (wk *Wiki) listMoveQuestion(l ListInfo, tasks []*access.Task, to access.Owner) *AskError {
	return wk.spaceMoveQuestion(msgListQuoted.With(l.Name), "list "+l.Ref+" "+tasksyntax.ListRef(to, l.Name)+" "+taskIDsOf(tasks, l), tasksyntax.ListRef(to, l.Name), l.Owner, to, assigneesOf(tasks, l))
}

// listTasksQuestion: what moving the tasks of the list l (of those tasks)
// into the list target of another place asks first, as Delete… moves
// them (spaceMoveQuestion; nil within one place).
func (wk *Wiki) listTasksQuestion(l, target ListInfo, tasks []*access.Task) *AskError {
	return wk.spaceMoveQuestion(msgListTasksQuoted.With(l.Name), "tasks of "+l.Ref+" to "+target.Ref+" "+taskIDsOf(tasks, l), target.Ref, l.Owner, target.Owner, assigneesOf(tasks, l))
}

// taskIDsOf: the ids of the tasks (of tasks) in the list l, A–Z, by
// commas: what a list's move takes along, for its question's facts.
func taskIDsOf(tasks []*access.Task, l ListInfo) string {
	var ids []string
	for _, t := range tasksIn(tasks, l) {
		ids = append(ids, t.ID)
	}
	slices.Sort(ids)
	return strings.Join(ids, ",")
}

// assigneesOf: whom the tasks (of tasks) in the list l are given to: who
// a list's move takes tasks from where they only read there after
// (spaceMoveQuestion).
func assigneesOf(tasks []*access.Task, l ListInfo) []string {
	var names []string
	for _, t := range tasksIn(tasks, l) {
		names = append(names, t.Assignee)
	}
	return names
}

// tasksIn: those of tasks in the list l.
func tasksIn(tasks []*access.Task, l ListInfo) []*access.Task {
	var in []*access.Task
	for _, t := range tasks {
		if t.List == l.Name && t.Owner == l.Owner {
			in = append(in, t)
		}
	}
	return in
}

// checkReaders: the moves (old → new slug) as far as they take pages to
// another space (docs/spec/users.md, Who may move a page to another space):
// a move inside one space asks nothing; one between two is made only once
// the door has put the question (moveQuestion) and been told yes to it:
// yes, the digest of the question it put (AskError.Digest), "" for none.
// A question that is no longer the one asked (a member list changed, a
// role on it, a page put into the folder since) is asked again, even
// where its words stay the same, so a yes moves nothing it wasn't asked.
// Who may make it the door's own checks ask before, of both ends: whoever
// writes in the space the page leaves and in the one it enters (CanWrite of
// the old slug and of the new), with no further rule for a move to fewer
// people, an admin's too. So the question names nothing the asker doesn't
// see. One rule for a rename, a folder's move, Share…, a note's Move to wiki
// and an assistant's rename_page and file_note.
func (wk *Wiki) checkReaders(moves map[string]string, yes string) error {
	if ask := wk.moveQuestion(moves); ask != nil && yes != ask.Digest() {
		return ask
	}
	return nil
}

// QuestionDigest: what a yes to a move's question carries of it: the first
// 12 hex digits of the SHA-256 of its text, enough that a yes can't be
// guessed, and one to another question is none (checkReaders).
func QuestionDigest(question string) string {
	sum := sha256.Sum256([]byte(question))
	return hex.EncodeToString(sum[:6])
}

// ConfirmValue: the yes a door sends back to the question of a move to the
// name to: the name, # and the question's digest ("spaces/dev/plans#3fa1c2d4e5f6").
// A question with facts beyond its words is digested with them
// (AskError.Confirm).
func ConfirmValue(to, question string) string { return to + "#" + QuestionDigest(question) }

// SplitConfirm: the name and the digest a yes (ConfirmValue) carries; the
// digest "" when it carries none.
func SplitConfirm(confirm string) (name, digest string) {
	i := strings.LastIndexByte(confirm, '#')
	if i < 0 {
		return confirm, ""
	}
	return confirm[:i], confirm[i+1:]
}

// ConfirmedDigest: the digest a yes carries when it is to the name to; ""
// for none, or for a yes to another name.
func ConfirmedDigest(confirm, to string) string {
	if name, digest := SplitConfirm(confirm); name == to && to != "" {
		return digest
	}
	return ""
}

// moveQuestion: what a move to another space asks before it is made (nil
// for moves that all stay with the same people, Place.SamePeople): who will no longer see the
// pages and who will see them for the first time, by name (Losers both
// ways), and the space they go to by its title and its member list as
// written (SpaceWords), or that the same people see it there. A folder's
// move asks once, of all its pages: one sentence for each pair of spaces
// its pages leave and enter (by its first page A–Z), each naming its own
// pages and people. Its words name a few where there are many (the first
// page, "12 people", "10 entries") and no roles; its facts (moveFacts)
// name them all, so its yes is to them.
func (wk *Wiki) moveQuestion(moves map[string]string) *AskError {
	var all []*crossing
	for _, o := range tasksyntax.SortedKeys(moves) {
		from, to := wk.PlaceOf(o), wk.PlaceOf(moves[o])
		if from.SamePeople(to) {
			continue
		}
		i := slices.IndexFunc(all, func(c *crossing) bool { return c.from == from && c.to == to })
		if i < 0 {
			i = len(all)
			all = append(all, &crossing{from: from, to: to})
		}
		all[i].pages = append(all[i].pages, o)
	}
	if len(all) == 0 {
		return nil
	}
	ask := wk.crossingQuestion(all[0].from, all[0].to, all[0].pages)
	for _, c := range all[1:] {
		ask = msgMoveAskThen.With(ask, wk.crossingQuestion(c.from, c.to, c.pages))
	}
	return &AskError{said: ask, facts: wk.moveFacts(moves, all)}
}

// crossing: the pages (A–Z) of a move that leave the place from for to.
type crossing struct {
	from, to Place
	pages    []string
}

// moveFacts: what a move's question stands for, written out for its
// digest alone: every move (old → new slug, A–Z); for each crossing, who
// loses its pages and who gains them, every name A–Z; and the member list
// of each place pages leave or enter, every entry with its role. The
// question puts the same in words, short; a change to any of it changes
// its yes.
func (wk *Wiki) moveFacts(moves map[string]string, all []*crossing) string {
	var b strings.Builder
	for _, o := range tasksyntax.SortedKeys(moves) {
		fmt.Fprintf(&b, "move %q %q\n", o, moves[o])
	}
	var places []Place
	for _, c := range all {
		b.WriteString(wk.crossingFacts(c.from, c.to))
		for _, p := range []Place{c.from, c.to} {
			if !slices.Contains(places, p) {
				places = append(places, p)
			}
		}
	}
	b.WriteString(wk.memberFacts(places...))
	return b.String()
}

// crossingFacts: who loses what leaves the place from for to and who gains
// it, every name A–Z, a line: a move's facts (moveFacts, spaceMoveQuestion).
func (wk *Wiki) crossingFacts(from, to Place) string {
	lose, gain := wk.Losers(from, to), wk.Losers(to, from)
	slices.Sort(lose)
	slices.Sort(gain)
	return fmt.Sprintf("crossing %v %v loses %q gains %q\n", from, to, lose, gain)
}

// memberFacts: the member list of each of places, every entry with its
// role, a line each: a move's facts (moveFacts, spaceMoveQuestion).
func (wk *Wiki) memberFacts(places ...Place) string {
	var b strings.Builder
	for _, p := range places {
		l, ok := wk.Members(p)
		fmt.Fprintf(&b, "list %v %t", p, ok)
		for _, e := range l.Entries() {
			b.WriteString(" " + e.Fact())
		}
		b.WriteString("\n")
	}
	return b.String()
}

// crossingQuestion: moveQuestion's sentence of the pages (A–Z) that leave
// the space from for the space to. A sentence of who loses them names the
// space they leave too, so a folder's pages that leave several spaces for
// one are told apart.
func (wk *Wiki) crossingQuestion(from, to Place, pages []string) said {
	left, _, _ := wk.SpaceWords(from)
	if len(pages) > 1 {
		return msgMoveAskKeptMany.With(wk.crossingSaid(from, to, msgMovePages.With(len(pages), pages[0]), true), left)
	}
	return msgMoveAskKept.With(wk.crossingSaid(from, to, tasklogic.MsgQuoted.With(pages[0]), true), left)
}

// crossingSaid: the question of what (said) leaving the space from for the
// space to: who loses it, by name, and the space it leaves, or who gains
// it, or that the same people see it there, and the space it goes to by
// its title and its member list (SpaceWords). A page's question (page,
// crossingQuestion) and a task's or a list's (spaceMoveQuestion) differ
// only in what a page's says more to who loses it: that links to it on
// pages they see lead to no page (crossingQuestion adds, for everyone,
// that a page's earlier versions stay with the space it leaves).
func (wk *Wiki) crossingSaid(from, to Place, what said, page bool) said {
	left, _, now := wk.SpaceWords(from)
	title, list, sees := wk.SpaceWords(to)
	losing, gaining := peopleNamed(wk.Losers(from, to)), peopleNamed(wk.Losers(to, from))
	switch {
	case losing != nil && gaining != nil:
		return msgSpaceMoveBoth.With(losing, what, left, gaining, title, sees)
	case losing != nil && page:
		return msgMoveAskLose.With(losing, what, left, title, sees)
	case losing != nil:
		return msgSpaceMoveLose.With(losing, what, left, title, sees)
	case gaining != nil:
		return msgMoveAskGain.With(what, list, title, now, gaining)
	}
	return msgMoveAskSame.With(what, title, sees, now)
}

// pagesSaid: how many pages, "1 page" for one ("12 pages"), the value of
// a text's %s: what an end of a space asks of its pages (endAsk), and
// what narrowing the main space says goes dark (sightSaid).
func pagesSaid(n int) said {
	if n == 1 {
		return msgOnePage.With()
	}
	return msgPagesCount.With(n)
}

// peopleNamed: the people named, each once, A–Z, in a row ("anna, bo and
// carol"), more than eight by their number ("12 people"); nil for none.
func peopleNamed(names []string) fmt.Stringer {
	slices.Sort(names)
	names = slices.Compact(names)
	switch {
	case len(names) == 0:
		return nil
	case len(names) > 8:
		return msgPeopleCount.With(len(names))
	}
	return access.NamesAnd(names)
}

// ShareTarget: a space a page can go to by Share…, as the page menu's
// dialog offers it: the name it would have there, the space's title, and
// the move's question (moveQuestion), which the dialog shows beside it, so
// that choosing it is the yes.
type ShareTarget struct {
	Slug  string // where the page goes ("spaces/dev/notes/x", "notes/x")
	Title string // the space's title, a made one's with its name ("Dev (dev)", "the main space")
	Ask   string // what the move asks: who will see it, who no longer will
	// Confirm: the yes to that question (AskError.Confirm), which choosing it
	// sends: a question changed since is asked again.
	Confirm string
}

// ShareTargets: where the page menu's Share… would move slug for user
// (docs/spec/users.md, Who may move a page to another space): the spaces
// they write in but the page's own (the made spaces they are in, their
// private ones, the main space where they write there), each time the
// same path below the space's folder, each with its question (none
// between two of their private spaces, Place.SamePeople). A move to
// another space is one rule whichever way it goes, so the page may be
// shared or taken back alike; none where there is no page to move: no
// users, a page user may not write, a home, or a note, which Move to wiki
// takes out of the folder. A new page is made where it belongs from the
// start (SharedNewOffer).
func (wk *Wiki) ShareTargets(user access.Asker, slug string) []ShareTarget {
	s := wk.Settings()
	from := wk.PlaceOf(slug)
	if s.Users[user.Name] == nil || wk.IsProtected(slug) || wk.IsQuicknote(slug) || !wk.CanWrite(user, slug) {
		return nil
	}
	rest := slug
	if f := from.Folder(); f != "" {
		if rest = strings.TrimPrefix(slug, f+"/"); rest == slug || rest == "" {
			return nil
		}
	}
	var folders []string
	for _, p := range append(wk.SpacePlaces(user), wk.PrivatePlaces(user)...) {
		folders = append(folders, p.Folder())
	}
	var out []ShareTarget
	for _, t := range append(access.Prefixed(folders, rest), rest) {
		to := wk.PlaceOf(t)
		// Not onto a page that is there, nor where they may not write (a guide's
		// name), nor into a space a page's path inside its folder names.
		if p := wk.SafePath(t); to == from || p == "" || pagefiles.Exists(p) || !wk.CanWrite(user, t) ||
			(t == rest) != to.Shared() {
			continue
		}
		out = append(out, wk.shareTarget(slug, t, to))
	}
	return out
}

// shareTarget: Share… of slug to t in the place to, with the move's
// question and its yes; between two private spaces of one user it asks
// nothing (Place.SamePeople), and the yes is the name alone.
func (wk *Wiki) shareTarget(slug, t string, to Place) ShareTarget {
	target := ShareTarget{t, wk.OfferedTitle(to), "", t}
	if ask := wk.moveQuestion(map[string]string{slug: t}); ask != nil {
		target.Ask, target.Confirm = ask.Text(), ask.Confirm(t)
	}
	return target
}
