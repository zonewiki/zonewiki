// The task lists named by their addresses at the upgrade to spaces (A
// list's address in docs/spec/tasks.md). Before it a plain name in a pin,
// a /tasks?list= link and an embed on one's own private page meant one's
// own private list of that name, else the shared or group list of it;
// shared/<name> the shared one beside a private one of that name; and an
// embed on any other page the shared or group list of the name, the same
// for everyone (the rule of ListOnPage and ResolveList before addresses:
// oldView). After it a plain name is the list of the page's space (where
// there is no page, the main space's), and shared/ is no address. So the
// upgrade rewrites each name on the pages (an embed's list=, a link's
// /tasks?list=) and in the users' pins to the address that names, to each
// reader, the list it named to them (listNamer.address), in the move's one
// commit (newTexts, the tasks' step of spacesSteps); a name that named
// different lists to different readers, which no one address names to
// all, stays as it is, and its page is named for a look. A wiki an earlier
// start moved without this gets it at its next start, once
// (NameListsByAddress): the mark in .zone/ (listNamesMark) says the
// stored names are addresses, and a wiki that has it is left alone.

package wiki

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// formerSharedRef: how a user named a shared list before addresses where a
// private list of theirs had its name (shared/gifts).
const formerSharedRef = sharedWord + "/"

// listNamesMarkName: the mark in .zone/ that the wiki's stored list names
// are addresses (listNamesMark).
const listNamesMarkName = "list-addresses"

// listNamesMessage: the commit of NameListsByAddress.
const listNamesMessage = "Name the task lists by their addresses"

// listID: one list, by its space's owner in the task store and its name.
type listID struct {
	owner Owner
	name  string
}

// formerList: a list as the rule before addresses named it to one user:
// which list, and whether it is their own private one.
type formerList struct {
	id      listID
	private bool
}

// listNamer: what names the lists before the upgrade and after it, for
// every user of the settings: the registries of every space's owner (regs),
// whose lists each user sees, and each user's names by the earlier rule
// (views, made when first asked).
type listNamer struct {
	wk     *Wiki
	moving bool               // a move into spaces/ is planned: a space's file it writes may not be there yet (seesAt)
	at     func(Owner) string // where each owner's registry is read, beside its task files
	users  []string
	groups []Owner // the made spaces' owners, A–Z: their lists before the shared ones, as the earlier rule had it
	regs   map[Owner]*taskfiles.Registry
	views  map[string]map[string]formerList
}

// newListNamer: the namer of the owners the task store has and those of
// more (the folders a move takes), each owner's registry read from at's
// path; a registry that is there and can't be read is an error, as a page
// that can't be read stops the upgrade before anything is written.
func (wk *Wiki) newListNamer(more []Owner, at func(Owner) string, moving bool) (*listNamer, error) {
	n := &listNamer{wk: wk, moving: moving, at: at, users: SortedKeys(wk.Settings().Users), regs: map[Owner]*taskfiles.Registry{},
		views: map[string]map[string]formerList{}}
	for _, o := range append(wk.TaskFiles.EveryOwner(), more...) {
		if _, done := n.regs[o]; done {
			continue
		}
		reg, err := registryAt(at(o), o)
		if err != nil {
			return nil, err
		}
		n.regs[o] = reg
		if _, ok := o.Group(); ok {
			n.groups = append(n.groups, o)
		}
	}
	slices.Sort(n.groups)
	return n, nil
}

// registryAt: owner's registry in the file at path, its lists marked as
// owner's; none when there is no file, an error when it can't be read.
func registryAt(path string, owner Owner) (*taskfiles.Registry, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &taskfiles.Registry{}, nil
	}
	if err != nil {
		return nil, err
	}
	reg, ok := taskfiles.ParseRegistry(raw)
	if !ok {
		return nil, fmt.Errorf("%s is no list registry", path)
	}
	for _, l := range reg.Lists {
		l.Owner = owner
	}
	return reg, nil
}

// reg: owner's registry as read, an empty one for an owner with none.
func (n *listNamer) reg(owner Owner) *taskfiles.Registry {
	if reg := n.regs[owner]; reg != nil {
		return reg
	}
	return &taskfiles.Registry{}
}

// seesAt: user sees what is kept in the place p, as the upgrade judges it
// (Place.seenAtUpgrade).
func (n *listNamer) seesAt(user string, p Place) bool { return p.seenAtUpgrade(n.wk, user, n.moving) }

// seesList: user sees the lists of owner: their own private ones, and
// those of a space they are in.
func (n *listNamer) seesList(user string, owner Owner) bool {
	if owner.Personal() {
		return owner == taskmodel.UserOwner(user)
	}
	return n.seesAt(user, n.wk.OwnerPlace(owner))
}

// oldView: the lists user saw before addresses, by how they named them
// (TaskLists then): their private lists by name; a group's and the shared
// ones by name too, a group's first, but shared/<name> for one whose name
// a private list of theirs has; a group's general as <group>/general.
func (n *listNamer) oldView(user string) map[string]formerList {
	if v, ok := n.views[user]; ok {
		return v
	}
	out := map[string]formerList{}
	own := taskmodel.UserOwner(user)
	for _, l := range n.reg(own).Lists {
		out[l.Name] = formerList{listID{own, l.Name}, true}
	}
	for _, o := range append(slices.Clone(n.groups), taskmodel.SharedOwner) {
		if !n.seesList(user, o) {
			continue
		}
		for _, l := range n.reg(o).Lists {
			ref := l.Name
			if g, ok := o.Group(); ok && l.Name == GeneralListName {
				ref = g + "/" + GeneralListName
			}
			if have, twin := out[ref]; twin {
				if !have.private {
					continue // a name kept twice: the first counted
				}
				ref = formerSharedRef + l.Name
			}
			if _, taken := out[ref]; !taken {
				out[ref] = formerList{listID{o, l.Name}, false}
			}
		}
	}
	n.views[user] = out
	return out
}

// oldMeaning: the list ref named to user before addresses: in a link or a
// pin (link), on their own private page (own) and as shared/<name> what
// the name was to them (formerResolve); in an embed on any other page the
// shared or group list of the name (formerShared).
func (n *listNamer) oldMeaning(user, ref string, link, own bool) (listID, bool) {
	view := n.oldView(user)
	if link || own || strings.HasPrefix(ref, formerSharedRef) {
		l, ok := formerResolve(view, ref)
		return l.id, ok
	}
	l, ok := formerShared(view, ref)
	return l.id, ok
}

// formerResolve: the list ref named among view (ResolveList before
// addresses); shared/<name> also where no private list had the name.
func formerResolve(view map[string]formerList, ref string) (formerList, bool) {
	if l, ok := view[ref]; ok {
		return l, true
	}
	if name, ok := strings.CutPrefix(ref, formerSharedRef); ok {
		if l, ok := view[name]; ok && !l.private {
			return l, true
		}
	}
	return formerList{}, false
}

// formerShared: the shared or group list named name among view, a private
// one of that name aside (sharedList before addresses).
func formerShared(view map[string]formerList, name string) (formerList, bool) {
	if l, ok := view[formerSharedRef+name]; ok {
		return l, true
	}
	if l, ok := view[name]; ok && !l.private {
		return l, true
	}
	return formerList{}, false
}

// newMeaning: the list the address ref names to user after the upgrade,
// read in the space home (ListRefIn, ResolveListIn): none where they don't
// see its space or it has no list of that name.
func (n *listNamer) newMeaning(user, ref string, home Owner) (listID, bool) {
	owner, name, ok := addressedList(ref, home, taskmodel.UserOwner(user))
	if !ok || !n.seesList(user, owner) {
		return listID{}, false
	}
	if n.reg(owner).Find(name) == nil {
		return listID{}, false
	}
	return listID{owner, name}, true
}

// allIn: every one of readers is in the space the address c names, where
// it names a made space (dev/todo): an address written into a text tells
// its readers the space's name and its list's, so it is written only where
// they all see that space; visitors (of a public wiki, who read it) are
// in none. A plain name, main/ and private/ name no made space.
func (n *listNamer) allIn(c string, readers []string, visitors bool) bool {
	switch a := ParseListAddress(c); a.Space {
	case "", addressMain, addressPrivate:
		return true
	default:
		return !visitors && !slices.ContainsFunc(readers, func(u string) bool { return !n.seesList(u, taskmodel.GroupOwner(a.Space)) })
	}
}

// address: what ref (cleaned, as written) becomes, read in home, for the
// readers of where it is written: ref itself where it names to each of them
// what it named before, else the address of a list it named that names to
// each what it named before (an embed's as its page writes it, ListRefOn; a
// link's or a pin's where there is no page, ListRef) and names no made
// space one of them isn't in (allIn); where none does (it named different
// lists to different readers, or another space's list to some who aren't
// in it), ref as it is, and look.
func (n *listNamer) address(ref string, home Owner, readers []string, visitors, link, own bool) (to string, look bool) {
	type meaning struct {
		id listID
		ok bool
	}
	before := make([]meaning, len(readers))
	var cands []string
	for i, u := range readers {
		id, ok := n.oldMeaning(u, ref, link, own)
		before[i] = meaning{id, ok}
		if !ok {
			continue
		}
		c := ListRef(id.owner, id.name)
		if !link {
			c = ListRefOn(id.owner, id.name, home)
		}
		if !slices.Contains(cands, c) {
			cands = append(cands, c)
		}
	}
	slices.Sort(cands)
	for _, c := range append([]string{ref}, cands...) {
		keeps := c == ref || n.allIn(c, readers, visitors)
		for i, u := range readers {
			if !keeps {
				break
			}
			if id, ok := n.newMeaning(u, c, home); ok != before[i].ok || ok && id != before[i].id {
				keeps = false
				break
			}
		}
		if keeps {
			return c, false
		}
	}
	return ref, true
}

// rewritePage: a page's text, the page at slug after the upgrade, with
// each list name rewritten (address) for the users who read it; look: a
// name stays that no one address keeps.
func (n *listNamer) rewritePage(text, slug string) (string, bool) {
	if !strings.Contains(strings.ToLower(text), "tasks") {
		return text, false
	}
	p := n.wk.PlaceOf(slug)
	var readers []string
	for _, u := range n.users {
		if n.seesAt(u, p) {
			readers = append(readers, u)
		}
	}
	visitors := n.seesAt(Visitor, p)
	look := false
	out := rewriteListRefs(text, n.wk.listsHome(slug), func(ref string, home Owner, link bool) string {
		to, l := n.address(ref, home, readers, visitors, link, p.Personal())
		look = look || l
		return to
	})
	return out, look
}

// pins: each user's pins rewritten (a pin is read where there is no page),
// for those whose pins change, and how many pins change.
func (n *listNamer) pins() (map[string][]string, int) {
	out, changed := map[string][]string{}, 0
	for _, u := range n.users {
		pinned := n.reg(taskmodel.UserOwner(u)).Pinned
		var after []string
		for _, ref := range pinned {
			to, _ := n.address(ref, taskmodel.SharedOwner, []string{u}, false, true, true)
			if to != ref {
				changed++
			}
			if !slices.Contains(after, to) {
				after = append(after, to)
			}
		}
		if !slices.Equal(after, pinned) {
			out[u] = after
		}
	}
	return out, changed
}

// pinsToAddresses writes each user's pins as pins says (the user → their
// pins rewritten), in their registry where it is now; one written already
// is written alike, so a start that stopped does it again. The paths
// written, for the commit.
func (wk *Wiki) pinsToAddresses(pins map[string][]string) ([]string, error) {
	if len(pins) == 0 {
		return nil, nil
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	var paths []string
	for _, u := range SortedKeys(pins) {
		owner := taskmodel.UserOwner(u)
		reg, err := wk.TaskFiles.ReadListsStrict(owner)
		if err != nil {
			return paths, fmt.Errorf("%s can't be read (%v), so %s's pins can't be named by their lists' addresses", wk.TaskFiles.ListsPath(owner), err, u)
		}
		reg.Pinned, reg.PinsSet = pins[u], true
		if _, err := wk.TaskFiles.WriteListsOf(owner, reg); err != nil {
			return paths, fmt.Errorf("%s can't be written (%v), so %s's pins can't be named by their lists' addresses", wk.TaskFiles.ListsPath(owner), err, u)
		}
		paths = append(paths, wk.TaskFiles.ListsPath(owner))
	}
	return paths, nil
}

// listNamesFix: what NameListsByAddress does, as its journal in .zone/
// keeps it until it is done: each page's text after (by its path) where it
// changes and a hash of the text before, each user's pins after where they
// change, and the pages left for a look.
type listNamesFix struct {
	Pages  map[string]string    `json:"pages"`
	Before map[string]string    `json:"before"`
	Pins   map[string][]string  `json:"pins,omitempty"`
	Tasks  map[string]namedText `json:"tasks,omitempty"`
	Look   []string             `json:"look,omitempty"`
	pinsN  int
}

// namedPages: the pages' new texts with the list names rewritten by n,
// each page read where it is and judged at its path after the move (to);
// what changes is put into pages and before (a hash of the text before),
// by the path after. The pages whose names changed and those left for a
// look are returned. A page that can't be read is an error.
func (n *listNamer) namedPages(to func(slug string) string, pages, before map[string]string) (named, look []string, err error) {
	for _, p := range n.wk.IterPages() {
		slug := to(p.Slug)
		text, ok := pages[slug+".md"]
		if !ok {
			if text, err = ReadText(p.Path); err != nil {
				return nil, nil, err
			}
		}
		was := text
		text, l := n.rewritePage(text, slug)
		if l {
			look = append(look, slug+".md")
		}
		if text == was {
			continue
		}
		named = append(named, slug+".md")
		if _, kept := before[slug+".md"]; !kept {
			before[slug+".md"] = textHash(was)
		}
		pages[slug+".md"] = text
	}
	slices.Sort(named)
	slices.Sort(look)
	return named, look, nil
}

// listNamesMark: the mark in .zone/ that the stored list names are
// addresses: written once they are (the move's end, NameListsByAddress),
// and by a start of a wiki whose names are addresses from the start.
func (wk *Wiki) listNamesMark() string { return wk.StatePath(listNamesMarkName) }

// markListNames writes the mark.
func (wk *Wiki) markListNames() error {
	if err := os.MkdirAll(filepath.Dir(wk.listNamesMark()), 0o700); err != nil {
		return err
	}
	return atomicfile.WriteOwnerOnly(wk.listNamesMark(), "The task lists are named by their addresses on the pages and in the pins.\n")
}

// listNamesJournal: NameListsByAddress's journal in .zone/.
func (wk *Wiki) listNamesJournal() string { return wk.StatePath("list-names.json") }

// listNamesDue: a start of a wiki with users of format (as read before
// the move) whose list names are not marked as addresses must name them
// so where its history says an earlier build moved it into spaces/
// without naming them: of Zonewiki's own commits that move the folders
// (spacesMoveMessage) or name the lists (listNamesMessage), the last is a
// move whose message lacks listNamesTrailer, which a move that names them
// writes. So a wiki that lost its mark (an import, .zone/ from an older
// backup) isn't named twice, and no user's commit message counts. Any
// other is marked as it is: one the move took this start named them with
// the move; one of an earlier format with nothing to move had no private
// or group lists, which lay in private/ and groups/, so its names meant
// the main space's lists, as they do now; one made in format 2 has
// addresses from the start; and without git nothing tells.
func (wk *Wiki) listNamesDue(format int) bool {
	if wk.Settings().Users == nil || Exists(wk.listNamesMark()) || format < spacesFormat || !wk.Cfg.GitEnabled {
		return false
	}
	r := wk.RunGit("--no-optional-locks", "log", "--format=%an%x1f%B%x1e", "--fixed-strings", "--grep="+spacesMoveMessage,
		"--grep="+listNamesMessage, "HEAD")
	if r.Code != 0 {
		return false
	}
	for entry := range strings.SplitSeq(r.Stdout, "\x1e") {
		author, message, _ := strings.Cut(strings.TrimLeft(entry, "\n"), "\x1f")
		subject, _, _ := strings.Cut(message, "\n")
		switch {
		case author != AppName:
		case subject == listNamesMessage:
			return false
		case subject == spacesMoveMessage:
			return !strings.Contains(message, listNamesTrailer)
		}
	}
	return false
}

// listNamesTrailer: the line of the move's commit message that says the
// move named the task lists by their addresses (listNamesDue).
const listNamesTrailer = "Lists: named by their addresses"

// planListNames: what NameListsByAddress does, read before anything is
// written: the pages where they are, the registries where the task store
// keeps them.
func (wk *Wiki) planListNames() (*listNamesFix, error) {
	n, err := wk.newListNamer(nil, wk.TaskFiles.ListsPath, false)
	if err != nil {
		return nil, err
	}
	fix := &listNamesFix{Pages: map[string]string{}, Before: map[string]string{}}
	if _, fix.Look, err = n.namedPages(func(s string) string { return s }, fix.Pages, fix.Before); err != nil {
		return nil, err
	}
	fix.Pins, fix.pinsN = n.pins()
	var look []string
	if fix.Tasks, look, err = n.namedTasks(); err != nil {
		return nil, err
	}
	fix.Look = append(fix.Look, look...)
	return fix, nil
}

// readListNamesJournal: the journal of a start that began naming the
// lists and didn't finish, nil for none.
func (wk *Wiki) readListNamesJournal() (*listNamesFix, error) {
	b, err := os.ReadFile(wk.listNamesJournal())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	fix := &listNamesFix{}
	if err == nil {
		err = json.Unmarshal(b, fix)
	}
	if err != nil {
		return nil, fmt.Errorf("%s, what a start that named the task lists by their addresses began, can't be read (%v): mend it (its owner, the disk) "+
			"and start again", wk.listNamesJournal(), err)
	}
	return fix, nil
}

// NameListsByAddress: at start, after the move into spaces/, a wiki with
// users whose list names are due to be named by their addresses
// (listNamesDue; format as read before the move) has them so named on its
// pages and in its pins, in one commit by Zonewiki, and is marked; one not
// due is marked as it is. Like the move it reads every page and registry
// first (one that can't be read stops the start before anything is
// written), commits what users left uncommitted on those pages in their
// name, and writes a journal (listNamesJournal) before the first page, so
// a start stopped anywhere goes on to the same end (listNamesSteps). A
// page changed between two starts keeps its change, and its names, and the
// log says so.
func (wk *Wiki) NameListsByAddress(format int) error {
	if wk.Settings().Users == nil {
		return nil
	}
	fix, err := wk.readListNamesJournal()
	if err != nil || fix == nil && Exists(wk.listNamesMark()) {
		return err
	}
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	if fix == nil {
		if fix, err = wk.beginListNames(format); err != nil || fix == nil {
			return err
		}
	}
	for _, step := range wk.listNamesSteps(fix) {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// beginListNames: what NameListsByAddress does before its steps: the plan
// (none, and the wiki marked, where nothing is due or nothing changes),
// the users' uncommitted text on its pages committed in their name, the
// journal written.
func (wk *Wiki) beginListNames(format int) (*listNamesFix, error) {
	if !wk.listNamesDue(format) {
		return nil, wk.markListNames()
	}
	fix, err := wk.planListNames()
	if err != nil {
		return nil, fmt.Errorf("the task lists can't be named by their addresses: a page or a list's file can't be read (%v); nothing is changed", err)
	}
	logListNamesLook(fix.Look)
	if len(fix.Pages) == 0 && len(fix.Pins) == 0 && len(fix.Tasks) == 0 {
		return nil, wk.markListNames()
	}
	if err := wk.CommitOthersDrafts(Asker{}, func(rel string) bool { _, ok := fix.Pages[rel]; return ok }); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(fix)
	if err := atomicfile.WriteOwnerOnly(wk.listNamesJournal(), string(b)); err != nil {
		return nil, fmt.Errorf("the task lists can't be named by their addresses: %s can't be written (%v); nothing is changed", wk.listNamesJournal(), err)
	}
	return fix, nil
}

// listNamesSteps: NameListsByAddress's steps after its journal, each of
// which a start that finds the journal does again: the pages, the pins,
// the commit, the mark, and the journal removed.
func (wk *Wiki) listNamesSteps(fix *listNamesFix) []func() error {
	return []func() error{
		func() error { return wk.writeNamedPages(fix) },
		func() error { _, err := wk.pinsToAddresses(fix.Pins); return err },
		func() error { return wk.tasksToAddresses(fix.Tasks, true) },
		func() error {
			var paths []string
			for _, rel := range SortedKeys(fix.Pages) {
				if path := wk.SafePath(strings.TrimSuffix(rel, ".md")); path != "" && Exists(path) {
					paths = append(paths, path)
				}
			}
			for _, u := range SortedKeys(fix.Pins) {
				paths = append(paths, wk.TaskFiles.ListsPath(taskmodel.UserOwner(u)))
			}
			if len(fix.Tasks) > 0 {
				for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
					if Exists(f.Path) {
						paths = append(paths, f.Path) // one not changed adds nothing
					}
				}
			}
			if err := wk.GitCommit("", listNamesMessage, paths...); err != nil {
				return fmt.Errorf("the task lists are named by their addresses, but that can't be committed (%v): mend git and start again, "+
					"and it commits it (%s says what it changes)", err, wk.listNamesJournal())
			}
			return nil
		},
		func() error {
			if err := wk.markListNames(); err != nil {
				return fmt.Errorf("%s can't be written (%v): mend it and start again", wk.listNamesMark(), err)
			}
			return nil
		},
		func() error {
			Logf("named the task lists by their addresses on %d pages and in the pins of %d users", len(fix.Pages), len(fix.Pins))
			return os.Remove(wk.listNamesJournal())
		},
	}
}

// writeNamedPages writes each page of fix where it holds the text it had
// (one that holds the new one already, which a start that stopped wrote,
// stays); one changed since (by hand, between two starts) keeps its
// change, and the log says so.
func (wk *Wiki) writeNamedPages(fix *listNamesFix) error {
	for _, rel := range SortedKeys(fix.Pages) {
		path := wk.SafePath(strings.TrimSuffix(rel, ".md"))
		if path == "" || !Exists(path) {
			continue
		}
		text, err := ReadText(path)
		switch {
		case err != nil:
		case text == fix.Pages[rel]:
			continue
		case textHash(text) != fix.Before[rel]:
			Logf("%s changed since the start began naming the task lists by their addresses: it is kept as it is, its names too", rel)
			continue
		default:
			err = WriteText(path, fix.Pages[rel])
		}
		if err != nil {
			return fmt.Errorf("the task lists on %s can't be named by their addresses (%v): mend it and start again, and it goes on "+
				"(%s says what it changes)", rel, err, wk.listNamesJournal())
		}
	}
	return nil
}

// logListNamesLook: the log names the pages whose list names stay as they
// are, as they named another list to each reader.
func logListNamesLook(look []string) {
	if len(look) > 0 {
		Logf("LOOK: %s name a task list that was another one to each reader (their own private list of the name, or another), "+
			"or a space's list to some who aren't in it, which no one address keeps: their names stay as they are; give each the address meant "+
			"(recipes/todo, private/todo, main/todo)",
			strings.Join(look, ", "))
	}
}

// listNameLines: the dry run's lines of the list names on pages (named:
// the pages they change on), the pins (of how many users, how many pins)
// and the pages left for a look.
func listNameLines(named []string, pins map[string][]string, pinsN int, tasks map[string]namedText, look []string) []string {
	var lines []string
	if n := len(named); n > 0 {
		names := slices.Clone(named)
		if n > 10 {
			names = append(names[:10], fmt.Sprintf("and %d more", n-10))
		}
		lines = append(lines, fmt.Sprintf("It names the task lists by their addresses on %d pages: %s.", n, strings.Join(names, ", ")))
	}
	if len(pins) > 0 {
		lines = append(lines, fmt.Sprintf("It names %d pins of %d users by their lists' addresses: %s.", pinsN, len(pins), strings.Join(SortedKeys(pins), ", ")))
	}
	if n := namedTaskCount(tasks); n > 0 {
		lines = append(lines, fmt.Sprintf("It names the task lists by their addresses in the text of %d tasks.", n))
	}
	if len(look) > 0 {
		lines = append(lines, fmt.Sprintf("LOOK: it leaves as they are the list names on %d pages or tasks that named another list to each reader, "+
			"or a space's list to some who aren't in it, which no one address keeps: %s.", len(look), strings.Join(look, ", ")))
	}
	return lines
}

// listNamesDryRun: the dry run's lines of what NameListsByAddress does at
// the next start of a wiki of format (as read) that the move doesn't take.
func (wk *Wiki) listNamesDryRun(format int) ([]string, error) {
	if wk.Settings().Users == nil {
		return nil, nil
	}
	if Exists(wk.listNamesJournal()) {
		return []string{"A start that named the task lists by their addresses stopped half-way: the next start goes on, and commits it."}, nil
	}
	if !wk.listNamesDue(format) {
		return nil, nil
	}
	fix, err := wk.planListNames()
	if err != nil {
		return nil, err
	}
	return listNameLines(SortedKeys(fix.Pages), fix.Pins, fix.pinsN, fix.Tasks, fix.Look), nil
}

// listNamerForMove: the namer of the move m plans, before it moves
// anything: the registry of an owner whose folder moves read in its old
// folder where it is there (private/alice/_tasks/), else where the task
// store keeps it.
func (wk *Wiki) listNamerForMove(m *spacesMove) (*listNamer, error) {
	at := map[Owner]string{}
	var more []Owner
	for _, f := range m.Folders {
		owner := taskmodel.UserOwner(f.User)
		if f.User == "" {
			owner = taskmodel.GroupOwner(strings.TrimPrefix(f.From, FormerGroupsFolder()+"/"))
		}
		more = append(more, owner)
		if p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(f.From), taskfiles.DirName, taskfiles.ListsName); Exists(p) {
			at[owner] = p
		}
	}
	return wk.newListNamer(more, func(o Owner) string {
		if p, ok := at[o]; ok {
			return p
		}
		return wk.TaskFiles.ListsPath(o)
	}, true)
}

// namedText: a task's title or notes before (a hash) and after its lists
// are named by their addresses; by the task's id and the field
// (namedTasks).
type namedText struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// namedTaskCount: how many tasks texts holds a field of.
func namedTaskCount(texts map[string]namedText) int {
	ids := map[string]bool{}
	for key := range texts {
		id, _, _ := strings.Cut(key, "/")
		ids[id] = true
	}
	return len(ids)
}

// namedTasks: the titles and notes of every owner's tasks (open, closed,
// archived, in its task files beside its registry) whose links to
// /tasks?list= change, each read as a link on a page is, by the users who
// see the task's list's space; keyed "<id>/title" and "<id>/notes". Their
// embeds aren't shown, and stay. The tasks left for a look are named.
func (n *listNamer) namedTasks() (map[string]namedText, []string, error) {
	out := map[string]namedText{}
	var look []string
	owners := slices.Sorted(maps.Keys(n.regs))
	for _, o := range owners {
		var readers []string
		for _, u := range n.users {
			if n.seesList(u, o) {
				readers = append(readers, u)
			}
		}
		err := eachTaskFile(filepath.Dir(n.at(o)), func(tasks []*Task) {
			for _, t := range tasks {
				for field, text := range map[string]string{"title": t.Title, "notes": t.Description} {
					if !strings.Contains(text, "/tasks?") {
						continue
					}
					l := false
					after := rewriteListRefs(text, taskmodel.SharedOwner, func(ref string, home Owner, link bool) string {
						if !link {
							return ref
						}
						to, lk := n.address(ref, home, readers, false, true, true) // a visitor sees no task
						l = l || lk
						return to
					})
					if l && !slices.Contains(look, "the task "+t.ID) {
						look = append(look, "the task "+t.ID)
					}
					if after != text {
						out[t.ID+"/"+field] = namedText{textHash(text), after}
					}
				}
			}
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return out, look, nil
}

// eachTaskFile: each task file in the tasks folder dir (its open and
// closed tasks, its lists' folders', its archives; not its tasks' files),
// its tasks read whole; one that can't be read keeps its text, as the
// move's re-pointed links leave it (tasksToSpaces), and tasksToAddresses
// says so in the log. A folder that can't be walked is an error.
func eachTaskFile(dir string, each func([]*Task)) error {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && p == filepath.Join(dir, "files"):
			return filepath.SkipDir
		case d.IsDir():
			return nil
		}
		if name := d.Name(); name == "tasks.json" || name == "closed.json" || taskfiles.IsArchive(name) {
			if tasks, err := taskfiles.ReadStrict(p); err == nil {
				each(tasks)
			}
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// tasksToAddresses writes the tasks' titles and notes texts names (by the
// task's id and field) where each holds the text it had; one that holds
// the new text already (a start that stopped wrote it) or another stays,
// and with tellKept the log says so of the other, changed by hand between
// two starts (in the move it may be the links it re-points after, which a
// start that stopped wrote: not said). In the task files where
// they are now, held as a task write is.
func (wk *Wiki) tasksToAddresses(texts map[string]namedText, tellKept bool) error {
	if len(texts) == 0 {
		return nil
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
	defer wk.TaskFiles.Release()
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		if !Exists(f.Path) {
			continue
		}
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			Logf("%s can't be read (%v): the task lists in its tasks' text keep their names", f.Path, err)
			continue
		}
		changed := false
		for _, t := range tasks {
			for field, text := range map[string]*string{"title": &t.Title, "notes": &t.Description} {
				switch nt, ok := texts[t.ID+"/"+field]; {
				case !ok || *text == nt.After:
				case textHash(*text) == nt.Before:
					*text, changed = nt.After, true
				case tellKept:
					Logf("the task %s changed since the start began naming the task lists by their addresses: its %s is kept as it is, "+
						"its names too", t.ID, field)
				}
			}
		}
		if changed {
			if err := taskfiles.Write(f.Path, tasks); err != nil {
				return fmt.Errorf("%s can't be written (%v), so the task lists in its tasks' text can't be named by their addresses", f.Path, err)
			}
		}
	}
	return nil
}
