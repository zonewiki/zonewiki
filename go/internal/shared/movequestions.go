// A move to another space, of a page, a task or a list (Who may move a
// page to another space in docs/spec/users.md; A task or list in another
// space in docs/spec/tasks.md): asked first. A page's move asks
// MoveQuestion (Pages.checkReaders): who will see it, who no longer will; a
// task's or a list's asks the same, in the page question's words and with
// the same yes (ConfirmValue), or that the same people see it there. Who
// may move it is asked by the doors' own checks before (CanWrite of both
// ends; CanWriteList, CanManageList, MayPutAt): this file says only
// whether a move crosses spaces, what it asks and whether a yes is to
// that question; where Move to space… offers a page to go is spaces' spacemoves.go's.

package shared

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	saidpkg "zonewiki/internal/said"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// questionOfOneSet: the question of a move by user that names the spaces
// places and their people, worked out of one set of settings (UnderOneSet)
// under which user sees each of them; else refused, never no question,
// which would let the move go on: who was taken off one since the door
// asked is told nothing of it (WriteRefused).
func (sh *Shared) questionOfOneSet(user access.Asker, places []place.Place, question func(s *people.Settings) *AskError) (ask *AskError, err error) {
	sh.UnderOneSet(user, func(s *people.Settings) {
		ask, err = nil, nil
		if i := slices.IndexFunc(places, func(p place.Place) bool { return !sh.Sees(p, user) }); i >= 0 {
			err = refusal.RefuseSaid(refusal.RefusedReadOnly, sh.WriteRefused(user, places[i]))
			return
		}
		ask = question(s)
	})
	return ask, err
}

// spaceMoveQuestion: what user's moving what (a task by its title, a list by its
// name, a list's tasks) out of the place of from into the place of to
// asks first: nil where both are one place. subject: what moves, beyond its words (a task's id, a
// list's address, the ids of the tasks it takes along, where they go),
// which the yes is to as well, so a yes to one move is none to another;
// the facts add who loses and who gains it, by name, and both member
// lists with their roles, as a page's move's do (moveFacts). name: the
// list's address it goes to, which its yes names (AskError.Yes). given:
// whom what moves is given to (a task's assignee, a list's tasks'); those
// of them who only read where it goes are named, as their tasks count as
// no one's there (ReadersAmong; who isn't there at all loses it, and is
// named so). Refused where user doesn't see both places (any more:
// questionOfOneSet).
func (sh *Shared) spaceMoveQuestion(user access.Asker, what said, subject, name string, from, to access.Owner, given []string) (*AskError, error) {
	f, t := sh.OwnerPlace(from), sh.OwnerPlace(to)
	if f == t {
		return nil, nil
	}
	return sh.questionOfOneSet(user, []place.Place{f, t}, func(s *people.Settings) *AskError {
		ask := sh.crossingSaid(f, t, what, false)
		readers := sh.ReadersAmong(s, t, given)
		if len(readers) > 0 {
			title, _, _ := sh.SpaceWords(t)
			ask = msgMoveAskThen.With(ask, msgSpaceMoveReadsOnly.With(title, peopleNamed(readers)))
		}
		return &AskError{
			Said:  ask,
			Facts: fmt.Sprintf("%s\n%s%sreads only %q\n", subject, sh.crossingFacts(f, t), sh.memberFacts(f, t), readers),
			name:  name,
		}
	})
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

// TaskMoveAsked: the task t going to the list to (of its write data), as
// far as that takes it to another space: nil within one; else asked first
// (AskError) until data's
// confirm is the yes to the question of that move (confirmedMove, to the
// list's address), which names given, whom the write gives it to, where
// they only read there (spaceMoveQuestion). Refused first, before any
// question, where user doesn't write where the task is (MayWriteTasksAt:
// its space archived, read alone), which the write would be after the yes.
func (sh *Shared) TaskMoveAsked(user access.Asker, t *access.Task, data jsonobj.Obj, to tasksyntax.ListInfo, given string) error {
	if err := sh.MayWriteTasksAt(user, sh.OwnerPlace(t.Owner)); err != nil {
		return err
	}
	ask, err := sh.spaceMoveQuestion(user, tasklogic.MsgQuoted.With(t.Title), "task "+t.ID+" "+tasksyntax.ListRef(t.Owner, t.List)+" "+to.Ref, to.Ref, t.Owner, to.Owner, []string{given})
	if ask == nil {
		return err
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

// LeavesAsked: a move out of a space that asks ask first (nil: none,
// within one space): ask until yes is its digest. nil: the move may go on.
func (sh *Shared) LeavesAsked(ask *AskError, yes string) error {
	if ask == nil {
		return nil
	}
	if yes != ask.Digest() {
		return ask
	}
	return nil
}

// ListMoveQuestion: what user's moving the list l (of those tasks, its own) to the
// place of to asks first (spaceMoveQuestion; nil within one place): of the
// list by its name, its yes to the list, its address there and the tasks
// it takes along.
func (sh *Shared) ListMoveQuestion(user access.Asker, l tasksyntax.ListInfo, tasks []*access.Task, to access.Owner) (*AskError, error) {
	return sh.spaceMoveQuestion(user, msgListQuoted.With(l.Name), "list "+l.Ref+" "+tasksyntax.ListRef(to, l.Name)+" "+taskIDsOf(tasks, l), tasksyntax.ListRef(to, l.Name), l.Owner, to, assigneesOf(tasks, l))
}

// ListTasksQuestion: what user's moving the tasks of the list l (of those tasks)
// into the list target of another place asks first, as Delete… moves
// them (spaceMoveQuestion; nil within one place).
func (sh *Shared) ListTasksQuestion(user access.Asker, l, target tasksyntax.ListInfo, tasks []*access.Task) (*AskError, error) {
	return sh.spaceMoveQuestion(user, msgListTasksQuoted.With(l.Name), "tasks of "+l.Ref+" to "+target.Ref+" "+taskIDsOf(tasks, l), target.Ref, l.Owner, target.Owner, assigneesOf(tasks, l))
}

// taskIDsOf: the ids of the tasks (of tasks) in the list l, A–Z, by
// commas: what a list's move takes along, for its question's facts.
func taskIDsOf(tasks []*access.Task, l tasksyntax.ListInfo) string {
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
func assigneesOf(tasks []*access.Task, l tasksyntax.ListInfo) []string {
	var names []string
	for _, t := range tasksIn(tasks, l) {
		names = append(names, t.Assignee)
	}
	return names
}

// tasksIn: those of tasks in the list l.
func tasksIn(tasks []*access.Task, l tasksyntax.ListInfo) []*access.Task {
	var in []*access.Task
	for _, t := range tasks {
		if t.List == l.Name && t.Owner == l.Owner {
			in = append(in, t)
		}
	}
	return in
}

// questionDigest: what a yes to a move's question carries of it: the first
// 12 hex digits of the SHA-256 of its text, enough that a yes can't be
// guessed, and one to another question is none (Pages.checkReaders).
func questionDigest(question string) string {
	sum := sha256.Sum256([]byte(question))
	return hex.EncodeToString(sum[:6])
}

// ConfirmValue: the yes a door sends back to the question of a move to the
// name to: the name, # and the question's digest ("dev/plans#3fa1c2d4e5f6").
// A question with facts beyond its words is digested with them
// (AskError.Confirm).
// Open to the doors as a pure function of a question.
//
//zone:door
func ConfirmValue(to, question string) string { return to + "#" + questionDigest(question) }

// SplitConfirm: the name and the digest a yes (ConfirmValue) carries; the
// digest "" when it carries none.
// Open to the doors as a pure function of a question's yes.
//
//zone:door
func SplitConfirm(confirm string) (name, digest string) {
	i := strings.LastIndexByte(confirm, '#')
	if i < 0 {
		return confirm, ""
	}
	return confirm[:i], confirm[i+1:]
}

// ConfirmedDigest: the digest a yes carries when it is to the name to; ""
// for none, or for a yes to another name.
// Open to the doors as a pure function of a question's yes.
//
//zone:door
func ConfirmedDigest(confirm, to string) string {
	if name, digest := SplitConfirm(confirm); name == to && to != "" {
		return digest
	}
	return ""
}

// MoveQuestion: what user's move to another space asks before it is made (nil
// for moves that all stay with the same people, Place.SamePeople): who will no longer see the
// pages and who will see them for the first time, by name (Losers both
// ways), and the space they go to by its title and its member list as
// written (SpaceWords), or that the same people see it there. A folder's
// move asks once, of all its pages: one sentence for each pair of spaces
// its pages leave and enter (by its first page A–Z), each naming its own
// pages and people. Its words name a few where there are many (the first
// page, "12 people", "10 entries") and no roles; its facts (moveFacts)
// name them all, so its yes is to them. copied: the files the move copies
// into the uploads of each place its pages enter, each copy's rel to the
// rel of the file it is copied from (Pages.MoveAsk): after the crossings,
// a sentence for each place they go to names them (copiedSaid), and its
// facts hold them, so a file uploaded since is asked of again. plain:
// the links each moving page's text writes plain where it goes (by its
// slug, as written, in the order of its text; Pages.rebaseLinks): last,
// a sentence for each place they go to names them (plainSaid), and the
// facts hold each (plainFacts), so a yes is to them. gains: the pages an
// open share link would show there and doesn't now (Pages.sharesGained):
// after all that, a sentence for each page or folder such a link leads to
// (gainsSaid), and each link in the facts (gainsFacts), so a yes given
// before a link was made is none. A move that stays
// with the same people asks of these two alone. Refused where user doesn't see
// (any more) a space the question names (questionOfOneSet).
func (sh *Shared) MoveQuestion(user access.Asker, moves map[string]string, copied map[place.Place]map[string]string, plain map[string][]string, gains []ShareGain) (*AskError, error) {
	var named []place.Place // the spaces its words name
	var all []*crossing
	for _, o := range tasksyntax.SortedKeys(moves) {
		from, to := sh.PlaceOf(o), sh.PlaceOf(moves[o])
		if len(plain[o]) > 0 {
			named = append(named, to)
		}
		if from.SamePeople(to) {
			continue
		}
		named = append(named, from, to)
		i := slices.IndexFunc(all, func(c *crossing) bool { return c.from == from && c.to == to })
		if i < 0 {
			i = len(all)
			all = append(all, &crossing{from: from, to: to})
		}
		all[i].pages = append(all[i].pages, o)
	}
	for _, g := range gains {
		for _, o := range g.Pages {
			named = append(named, sh.PlaceOf(moves[o]))
		}
	}
	if len(named) == 0 {
		return nil, nil
	}
	return sh.questionOfOneSet(user, named, func(*people.Settings) *AskError {
		var ask said
		for _, c := range all {
			ask = askThen(ask, sh.crossingQuestion(c.from, c.to, c.pages))
		}
		ask = sh.gainsSaid(sh.plainSaid(sh.copiedSaid(ask, all, copied), moves, plain), gains)
		return &AskError{Said: ask, Facts: sh.moveFacts(moves, all) + copiedFacts(copied) + plainFacts(plain) + gainsFacts(gains)}
	})
}

// ShareGain: an open share link, its Target what it leads to once a move is
// made, and the pages of the move (their old slugs, A–Z) it would show then
// and doesn't now (MoveQuestion).
// Open to pages, which finds them.
//
//zone:door pages
type ShareGain struct {
	Link  access.ShareLink
	Pages []string
}

// gainsSaid: ask with a sentence after it for each page or folder the links
// of gains lead to, in their order: whoever has the address reads the pages
// any of those links gains, until the latest end of them. It names the page or folder the pages
// go to or below, which who moves them there writes in, and no maker.
func (sh *Shared) gainsSaid(ask said, gains []ShareGain) said {
	var done []string
	for _, g := range gains {
		target, until := ShareTargetNamed(g.Link), g.Link.Until
		if slices.Contains(done, target) {
			continue
		}
		done = append(done, target)
		var pages []string // of them all: one may show some already
		for _, o := range gains {
			if ShareTargetNamed(o.Link) != target {
				continue
			}
			pages = append(pages, o.Pages...)
			if o.Link.Until.After(until) {
				until = o.Link.Until
			}
		}
		slices.Sort(pages)
		pages = slices.Compact(pages)
		what := tasklogic.MsgQuoted.With(pages[0])
		if len(pages) > 1 {
			what = msgMovePages.With(len(pages), pages[0])
		}
		ask = askThen(ask, msgMoveAskShared.With(target, what, sh.ShareDay(until)))
	}
	return ask
}

// gainsFacts: the links of gains, a line each with the pages: of a move's
// facts. By its ID, so that a link made anew is another.
func gainsFacts(gains []ShareGain) string {
	var b strings.Builder
	for _, g := range gains {
		fmt.Fprintf(&b, "shared %q %q %q\n", g.Link.ID, ShareTargetNamed(g.Link), g.Pages)
	}
	return b.String()
}

// ShareTargetNamed: what the link l leads to, as it is said to who may know
// it: the page's name, or the folder's with its slash.
// Open to pages, whose line above a page names a folder so.
//
//zone:door pages
func ShareTargetNamed(l access.ShareLink) string {
	if l.Folder {
		return l.Target + "/"
	}
	return l.Target
}

// ShareDay: the day a share link ends, as it is said ("30 January"): none is
// more than 90 days off, so the year goes without saying. In the wiki's time zone.
func (sh *Shared) ShareDay(until time.Time) string { return until.In(sh.Zone()).Format("2 January") }

// askThen: next after ask, a sentence of a question, or next alone where
// ask is none yet (the zero said, which says nothing).
func askThen(ask, next said) said {
	if ask.String() == "" {
		return next
	}
	return msgMoveAskThen.With(ask, next)
}

// plainSaid: ask with a sentence after it for each place the moves take
// pages to whose texts write links plain (plain, MoveQuestion), in the
// order of the pages A–Z: the links on it (one page) or on them, as
// written, each cut at 60 characters, the first eight then how many more,
// to pages not everyone in that space (by its title, SpaceWords) sees.
func (sh *Shared) plainSaid(ask said, moves map[string]string, plain map[string][]string) said {
	var order []place.Place
	links, pages := map[place.Place][]string{}, map[place.Place]int{}
	for _, slug := range tasksyntax.SortedKeys(plain) {
		to := sh.PlaceOf(moves[slug])
		if len(plain[slug]) == 0 {
			continue
		}
		if pages[to] == 0 {
			order = append(order, to)
		}
		pages[to]++
		for _, l := range plain[slug] {
			if !slices.Contains(links[to], l) {
				links[to] = append(links[to], l)
			}
		}
	}
	for _, to := range order {
		title, _, _ := sh.SpaceWords(to)
		ask = plainThen(ask, title, pages[to], links[to])
	}
	return ask
}

// plainThen: ask with plainSaid's sentence after it: links, on one page
// or several (pages), to pages not everyone in the space titled to sees.
func plainThen(ask said, to fmt.Stringer, pages int, links []string) said {
	if pages > 1 {
		return askThen(ask, msgMoveAskPlainMany.With(to, plainNamed(links)))
	}
	return askThen(ask, msgMoveAskPlain.With(to, plainNamed(links)))
}

// plainNamed: links in a row, each cut at 60 characters (…), more than
// eight the first eight and how many more.
func plainNamed(links []string) string {
	shown := links
	if len(links) > 8 {
		shown = links[:8]
	}
	var cut []string
	for _, l := range shown {
		cut = append(cut, tasksyntax.CutRunes(l, 60, "…"))
	}
	if len(shown) < len(links) {
		return msgMoveAskPlainMore.With(strings.Join(cut, ", "), len(links)-len(shown)).String()
	}
	return strings.Join(cut, ", ")
}

// plainFacts: the links a move writes plain (plain, MoveQuestion), a line
// each (the moving page's slug, the link as written), by slug A–Z, each
// page's in the order of its text: of a move's facts.
func plainFacts(plain map[string][]string) string {
	var b strings.Builder
	for _, slug := range tasksyntax.SortedKeys(plain) {
		for _, l := range plain[slug] {
			fmt.Fprintf(&b, "plain %q %q\n", slug, l)
		}
	}
	return b.String()
}

// copiedSaid: ask, a move's question of its crossings (all), with a
// sentence after it for each place they enter, in their order, that the
// move copies files into (copied, MoveQuestion): the files the page shows,
// or the pages, are copied to the space by its title (SpaceWords), each
// file by its name quoted, A–Z by the copy's, a copy under another name
// than its source's with both (“a.png” as “a-2.png”).
func (sh *Shared) copiedSaid(ask said, all []*crossing, copied map[place.Place]map[string]string) said {
	var done []place.Place
	for _, c := range all {
		files := copied[c.to]
		if len(files) == 0 || slices.Contains(done, c.to) {
			continue
		}
		done = append(done, c.to)
		pages := 0
		for _, o := range all {
			if o.to == c.to {
				pages += len(o.pages)
			}
		}
		var names []string
		for _, rel := range tasksyntax.SortedKeys(files) {
			src, name := tasklogic.MsgQuoted.With(path.Base(files[rel])), tasklogic.MsgQuoted.With(path.Base(rel))
			if src.String() == name.String() {
				names = append(names, name.String())
			} else {
				names = append(names, msgMoveCopyAs.With(src, name).String())
			}
		}
		title, _, _ := sh.SpaceWords(c.to)
		if pages > 1 {
			ask = msgMoveAskCopiesMany.With(ask, title, strings.Join(names, ", "))
		} else {
			ask = msgMoveAskCopies.With(ask, title, strings.Join(names, ", "))
		}
	}
	return ask
}

// copiedFacts: the files a move copies (copied, MoveQuestion), a line each
// (the place, the source's rel, the copy's), A–Z: of a move's facts.
func copiedFacts(copied map[place.Place]map[string]string) string {
	var lines []string
	for to, files := range copied {
		for rel, src := range files {
			lines = append(lines, fmt.Sprintf("copy %v %q %q\n", to, src, rel))
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "")
}

// crossing: the pages (A–Z) of a move that leave the place from for to.
type crossing struct {
	from, to place.Place
	pages    []string
}

// moveFacts: what a move's question stands for, written out for its
// digest alone: every move (old → new slug, A–Z); for each crossing, who
// loses its pages and who gains them, every name A–Z; and the member list
// of each place pages leave or enter, every entry with its role. The
// question puts the same in words, short; a change to any of it changes
// its yes.
func (sh *Shared) moveFacts(moves map[string]string, all []*crossing) string {
	var b strings.Builder
	for _, o := range tasksyntax.SortedKeys(moves) {
		fmt.Fprintf(&b, "move %q %q\n", o, moves[o])
	}
	var places []place.Place
	for _, c := range all {
		b.WriteString(sh.crossingFacts(c.from, c.to))
		for _, p := range []place.Place{c.from, c.to} {
			if !slices.Contains(places, p) {
				places = append(places, p)
			}
		}
	}
	b.WriteString(sh.memberFacts(places...))
	return b.String()
}

// crossingFacts: who loses what leaves the place from for to and who gains
// it, every name A–Z, a line: a move's facts (moveFacts, spaceMoveQuestion).
func (sh *Shared) crossingFacts(from, to place.Place) string {
	lose, gain := sh.Losers(from, to), sh.Losers(to, from)
	slices.Sort(lose)
	slices.Sort(gain)
	return fmt.Sprintf("crossing %v %v loses %q gains %q\n", from, to, lose, gain)
}

// memberFacts: the member list of each of places, every entry with its
// role, a line each: a move's facts (moveFacts, spaceMoveQuestion).
func (sh *Shared) memberFacts(places ...place.Place) string {
	var b strings.Builder
	for _, p := range places {
		l, ok := sh.Members(p)
		fmt.Fprintf(&b, "list %v %t", p, ok)
		for _, e := range l.Entries() {
			b.WriteString(" " + e.Fact())
		}
		b.WriteString("\n")
	}
	return b.String()
}

// crossingQuestion: MoveQuestion's sentence of the pages (A–Z) that leave
// the space from for the space to. A sentence of who loses them names the
// space they leave too.
func (sh *Shared) crossingQuestion(from, to place.Place, pages []string) said {
	left, _, _ := sh.SpaceWords(from)
	if len(pages) > 1 {
		return msgMoveAskKeptMany.With(sh.crossingSaid(from, to, msgMovePages.With(len(pages), pages[0]), true), left)
	}
	return msgMoveAskKept.With(sh.crossingSaid(from, to, tasklogic.MsgQuoted.With(pages[0]), true), left)
}

// crossingSaid: the question of what (said) leaving the space from for the
// space to: who loses it, by name, and the space it leaves, or who gains
// it, or that the same people see it there, and the space it goes to by
// its title and its member list (SpaceWords). A page's question (page,
// crossingQuestion) and a task's or a list's (spaceMoveQuestion) differ
// only in what a page's says more to who loses it: that links to it on
// pages they see lead to no page (crossingQuestion adds, for everyone,
// that a page's earlier versions stay with the space it leaves).
func (sh *Shared) crossingSaid(from, to place.Place, what said, page bool) said {
	left, _, now := sh.SpaceWords(from)
	title, list, sees := sh.SpaceWords(to)
	losing, gaining := peopleNamed(sh.Losers(from, to)), peopleNamed(sh.Losers(to, from))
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

// peopleNamed: the people named, each once, A–Z, in a row ("anna, bo and
// carol"), more than eight by their number ("12 people"); nil for none.
func peopleNamed(names []string) fmt.Stringer {
	slices.Sort(names)
	names = slices.Compact(names)
	switch {
	case len(names) == 0:
		return nil
	case len(names) > 8:
		return MsgPeopleCount.With(len(names))
	}
	return access.NamesAnd(names)
}

// AskError: an operation that wants a yes first: what it would do, said;
// the door asks, and calls again confirmed. As an error it says its
// Text. facts: what the question stands for beyond its words, which its
// yes is to as well ("" for none): a move's every page and everyone it
// takes them from and to by name, and the lists it goes between with
// their roles (MoveQuestion), where its words say a few of them.
// Open to the doors, which ask it.
//
//zone:door
type AskError struct {
	saidpkg.Said
	Facts string
	name  string // what a yes to a move names (Yes): where the task or list goes; "" for other questions
}

// Text: the question for the user, the key's text with its values.
func (e *AskError) Text() string { return e.Said.String() }

func (e *AskError) Error() string { return e.Text() }

// Digest: what the yes to the question carries of it: the digest
// (questionDigest) of its text and its facts, so a yes is to the facts
// the question stood for, not only to its words.
func (e *AskError) Digest() string { return questionDigest(e.digested()) }

// Confirm: the yes a door sends back to the question, of a move to the
// name to (ConfirmValue of its text and its facts).
func (e *AskError) Confirm(to string) string { return ConfirmValue(to, e.digested()) }

// Yes: the yes a door sends back to the question of a task's or a list's
// move to another space (spaceMoveQuestion), of the name it goes to: the
// list's address (Confirm of that name).
func (e *AskError) Yes() string { return e.Confirm(e.name) }

// digested: what Digest is of: the text, and its facts after it.
func (e *AskError) digested() string {
	if e.Facts == "" {
		return e.Text()
	}
	return e.Text() + "\n\n" + e.Facts
}
