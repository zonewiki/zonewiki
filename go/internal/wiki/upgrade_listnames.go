// Part of the upgrade to spaces (the upgrade_*.go files): it runs once per
// wiki, at the start that upgrades it, and is frozen but for fixes.
//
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
// reader, the list it named to them (listNamer.address), and so the links
// in the tasks' texts, in the move's commit of the links (newTexts, the tasks' step
// of spacesSteps); a name that named different lists to different readers,
// which no one address names to all, stays as it is, and its page is named
// for a look. Only the move from an earlier format does it (spacesMove's
// Upgrade), and nothing else ever: a wiki in format 2 has addresses for
// names, whatever made it.

package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// formerSharedRef: how a user named a shared list before addresses where a
// private list of theirs had its name (shared/gifts).
const formerSharedRef = place.SharedWord + "/"

// listID: one list, by its space's owner in the task store and its name.
type listID struct {
	owner access.Owner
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
	at     func(access.Owner) string // where each owner's registry is read, beside its task files
	users  []string
	groups []access.Owner // the made spaces' owners, A–Z: their lists before the shared ones, as the earlier rule had it
	regs   map[access.Owner]*taskfiles.Registry
	views  map[string]map[string]formerList
}

// newListNamer: the namer of the owners the task store has and those of
// more (the folders a move takes), each owner's registry read from at's
// path; a registry that is there and can't be read is an error, as a page
// that can't be read stops the upgrade before anything is written.
func (wk *Wiki) newListNamer(more []access.Owner, at func(access.Owner) string) (*listNamer, error) {
	n := &listNamer{wk: wk, at: at, users: tasksyntax.SortedKeys(wk.Settings().Users), regs: map[access.Owner]*taskfiles.Registry{},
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
func registryAt(path string, owner access.Owner) (*taskfiles.Registry, error) {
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
func (n *listNamer) reg(owner access.Owner) *taskfiles.Registry {
	if reg := n.regs[owner]; reg != nil {
		return reg
	}
	return &taskfiles.Registry{}
}

// seesAt: user sees what is kept in the place p, as the upgrade judges it
// (SeenAtUpgrade).
func (n *listNamer) seesAt(user string, p Place) bool { return n.wk.SeenAtUpgrade(p, user) }

// seesList: user sees the lists of owner: their own private ones, and
// those of a space they are in.
func (n *listNamer) seesList(user string, owner access.Owner) bool {
	if owner.Personal() {
		return owner == taskmodel.UserOwner(user)
	}
	return n.seesAt(user, n.wk.OwnerPlace(owner))
}

// sawList: user saw the lists of owner before the upgrade, by the rule
// before spaces (SeenBeforeUpgrade): a group's to who is in the
// group, not to its owner who isn't in it, whom the move makes an owner
// of its space.
func (n *listNamer) sawList(user string, owner access.Owner) bool {
	return n.wk.SeenBeforeUpgrade(n.wk.OwnerPlace(owner), user)
}

// oldView: the lists user saw before addresses (sawList), by how they
// named them (TaskLists then, in the release before spaces): their private
// lists by name; a group's and the shared ones by name too, a group's
// first, but shared/<name> for one whose name a private list of theirs
// has; a group's general as general too, which so named it, not the shared
// one, to its members.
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
		if !n.sawList(user, o) {
			continue
		}
		for _, l := range n.reg(o).Lists {
			ref := l.Name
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
func (n *listNamer) newMeaning(user, ref string, home access.Owner) (listID, bool) {
	owner, name, ok := tasksyntax.AddressedList(ref, home, taskmodel.UserOwner(user))
	if !ok || !n.seesList(user, owner) {
		return listID{}, false
	}
	if n.reg(owner).Find(name) == nil {
		return listID{}, false
	}
	return listID{owner, name}, true
}

// madeSpace: the made space the address c names (dev for dev/todo), ""
// for a plain name, main/ and private/.
func madeSpace(c string) string {
	switch a := tasksyntax.ParseListAddress(c); a.Space {
	case "", tasksyntax.AddressMain, tasksyntax.AddressPrivate:
		return ""
	default:
		return a.Space
	}
}

// address: what ref (cleaned, as written) becomes, read in home, for the
// readers of where it is written: ref itself where it names to each of them
// what it named before, else the address of a list it named that names to
// each what it named before (an embed's as its page writes it, ListRefOn; a
// link's or a pin's where there is no page, ListRef) and whose made space,
// where it names one, mayName takes; where none does (it named different
// lists to different readers, or a made space's list where its name may
// not be written), ref as it is, and look. A made space's address is
// written only into that space's own texts and into the pin of a user in
// it: a space's name written elsewhere would tell whoever reads the text
// later (a user who comes, one who leaves the space, a visitor once the
// wiki is public) of the space and its list.
func (n *listNamer) address(ref string, home access.Owner, readers []string, mayName func(space string) bool, link, own bool) (to string, look bool) {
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
		c := tasksyntax.ListRef(id.owner, id.name)
		if !link {
			c = tasksyntax.ListRefOn(id.owner, id.name, home)
		}
		if !slices.Contains(cands, c) {
			cands = append(cands, c)
		}
	}
	slices.Sort(cands)
	for _, c := range append([]string{ref}, cands...) {
		keeps := c == ref || madeSpace(c) == "" || mayName(madeSpace(c))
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
	own := n.wk.ListsHome(slug)
	inOwn := func(space string) bool { return own == taskmodel.SpaceOwner(space) }
	look := false
	out := tasksyntax.RewriteListRefs(text, own, func(ref string, home access.Owner, link bool) string {
		to, l := n.address(ref, home, readers, inOwn, link, p.Personal())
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
			in := func(space string) bool { return n.seesList(u, taskmodel.SpaceOwner(space)) }
			to, _ := n.address(ref, taskmodel.SharedOwner, []string{u}, in, true, true)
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
	for _, u := range tasksyntax.SortedKeys(pins) {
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
			if text, err = pagefiles.ReadText(p.Path); err != nil {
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

// logListNamesLook: the log names the pages whose list names stay as they
// are, as they named another list to each reader.
func logListNamesLook(look []string) {
	if len(look) > 0 {
		oplog.Logf("LOOK: %s name a task list that was another one to each reader (their own private list of the name, or another), "+
			"or a made space's list outside that space, where its address isn't written: their names stay as they are; give each the address meant "+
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
		lines = append(lines, fmt.Sprintf("It names %d pins of %d users by their lists' addresses: %s.", pinsN, len(pins), strings.Join(tasksyntax.SortedKeys(pins), ", ")))
	}
	if n := namedTaskCount(tasks); n > 0 {
		lines = append(lines, fmt.Sprintf("It names the task lists by their addresses in the text of %d tasks.", n))
	}
	if len(look) > 0 {
		lines = append(lines, fmt.Sprintf("LOOK: it leaves as they are the list names on %d pages or tasks that named another list to each reader, "+
			"or a made space's list outside that space, where its address isn't written: %s.", len(look), strings.Join(look, ", ")))
	}
	return lines
}

// listNamerForMove: the namer of the move m plans, before it moves
// anything: the registry and the task files of an owner whose folder
// moves read in its old folder (private/alice/_tasks/; none there is an
// empty registry, a user's whose tasks are all in their Inbox), any other
// owner's where the task store keeps them.
func (wk *Wiki) listNamerForMove(m *spacesMove) (*listNamer, error) {
	at := map[access.Owner]string{}
	var more []access.Owner
	for _, f := range m.Folders {
		owner := taskmodel.UserOwner(f.User)
		if f.User == "" {
			owner = taskmodel.SpaceOwner(strings.TrimPrefix(f.From, place.FormerGroupsFolder()+"/"))
		}
		more = append(more, owner)
		at[owner] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(f.From), taskfiles.DirName, taskfiles.ListsName)
	}
	return wk.newListNamer(more, func(o access.Owner) string {
		if p, ok := at[o]; ok {
			return p
		}
		return wk.TaskFiles.ListsPath(o)
	})
}

// namedText: a task's title or notes before (a hash) and after its lists
// are named by their addresses; by the task's id, the field and the
// owner whose file holds it (namedTextKey).
type namedText struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// namedTextKey: the key of a task's field in owner's files among the
// named texts ("<id>/notes@<owner>"): a task a move between two spaces
// that stopped left in both is named in each by its own space's rule.
func namedTextKey(id, field string, owner access.Owner) string {
	return id + "/" + field + "@" + owner.String()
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
// see the task's list's space; keyed by namedTextKey. Their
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
		inOwn := func(space string) bool { return o == taskmodel.SpaceOwner(space) }
		err := eachTaskFile(filepath.Dir(n.at(o)), func(tasks []*access.Task) {
			for _, t := range tasks {
				for field, text := range map[string]string{"title": t.Title, "notes": t.Description} {
					if !strings.Contains(text, "/tasks?") {
						continue
					}
					l := false
					after := tasksyntax.RewriteListRefs(text, taskmodel.SharedOwner, func(ref string, home access.Owner, link bool) string {
						if !link {
							return ref
						}
						to, lk := n.address(ref, home, readers, inOwn, true, true)
						l = l || lk
						return to
					})
					if l && !slices.Contains(look, "the task "+t.ID) {
						look = append(look, "the task "+t.ID)
					}
					if after != text {
						out[namedTextKey(t.ID, field, o)] = namedText{textHash(text), after}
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
func eachTaskFile(dir string, each func([]*access.Task)) error {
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
// task's id, field and owner: namedTextKey) where each holds the text it
// had; one that holds
// the new text already (a start that stopped wrote it) or another (the
// links the move re-points after it, which a start that stopped wrote)
// stays. In the task files where they are now, held as a task write is.
func (wk *Wiki) tasksToAddresses(texts map[string]namedText) error {
	if len(texts) == 0 {
		return nil
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
	defer wk.TaskFiles.Release()
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		if !pagefiles.Exists(f.Path) {
			continue
		}
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			oplog.Logf("%s can't be read (%v): the task lists in its tasks' text keep their names", f.Path, err)
			continue
		}
		changed := false
		for _, t := range tasks {
			for field, text := range map[string]*string{"title": &t.Title, "notes": &t.Description} {
				switch nt, ok := texts[namedTextKey(t.ID, field, f.Owner)]; {
				case !ok || *text == nt.After:
				case textHash(*text) == nt.Before:
					*text, changed = nt.After, true
				}
			}
		}
		if changed {
			if err := taskfiles.Write(f.Path, tasks, wk.Cfg.Sync); err != nil {
				return fmt.Errorf("%s can't be written (%v), so the task lists in its tasks' text can't be named by their addresses", f.Path, err)
			}
		}
	}
	return nil
}
