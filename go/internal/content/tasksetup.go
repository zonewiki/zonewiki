// What a start does over every task file (filed by month and list, in
// Zonewiki's format, a shared task in no list put into #general), and the
// mark that lets later starts leave it out (Storage in docs/spec/tasks.md).

package content

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// SetUpTasks: what a start does over the task files: closed tasks filed by
// month, tasks filed by list and files written in Zonewiki's format
// (ArchiveOldClosed), and with users a shared task in no list given the
// list "general" (FileInGeneral). All of that reads and encodes every task
// of the wiki's years, so it is done when something may need it, not at
// every start: when the task files are as a start left them (TasksChecked)
// only what a month's end leaves to file is done (TaskFiles.Unfiled).
func (cn *Content) SetUpTasks() {
	checked := cn.TasksChecked()
	if owners := cn.filedOwners(); !checked || cn.TaskFiles.Unfiled(owners) {
		cn.TaskFiles.ArchiveOldClosed(owners, commitwords.TaskFilesRewritten.Say(), commitwords.TasksArchived.Say())
	}
	// The pins first: whether the main space has a general is asked of the
	// lists as they were, before FileInGeneral may make one, which an old
	// pin of general never named.
	// A start whose renaming fails makes no main general either: the
	// next start would read it as one a pin of general always named.
	ok := true
	if cn.Settings().Users != nil && !pagefiles.Exists(cn.SpaceGeneralPinsPath()) {
		if err := cn.RepinSpaceGenerals(); err != nil {
			ok = false
			oplog.Logf("The pins of a space's #%s couldn't be named with its space (the next start tries again): %v", tasksyntax.GeneralListName, err)
		}
	}
	if !checked && ok {
		if err := cn.FileInGeneral(); err != nil {
			ok = false
			oplog.Logf("The shared tasks without a list couldn't be given the list #%s (the next start tries again): %v", tasksyntax.GeneralListName, err)
		}
	}
	cn.markTasksChecked(ok)
}

// filedOwners: the owners whose task files a start files (EveryOwner):
// not an ended space's, whose lists are closed until it is restored, nor
// one whose space's file can't be read (TasksClosed).
func (cn *Content) filedOwners() []access.Owner {
	s := cn.Settings()
	return slices.DeleteFunc(cn.TaskFiles.EveryOwner(), func(o access.Owner) bool { return s.TasksClosed(cn.OwnerPlace(o)) })
}

// spaceGeneralPinsPath: the mark that a start named the pins of a space's
// general with its space (repinSpaceGenerals), in Zonewiki's folder of the
// wiki (out of git): done once, as a pin of general written since is the
// main space's.
func (cn *Content) SpaceGeneralPinsPath() string { return cn.StatePath("space-general-pins") }

// repinSpaceGenerals: a pin of general a user wrote while a space's general
// was named so (before tasksyntax.GeneralRef) named their space's, when they were in
// a space that had one and had no private list of that name (the first
// such space, A–Z, as their lists had it then; a disabled user's as they
// would be signed in, signedIn): it is renamed to the
// space's ref (dev/general), so it keeps naming that list and not the main
// space's; none while the main space has a general, which a pin of
// general named then too (a list's name was one across the spaces), so a
// start without the mark changes nothing there. In one commit by
// Zonewiki; then the mark. Pages that name
// general are left: they name the main space's.
func (cn *Content) RepinSpaceGenerals() error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	spaceOf := map[string]access.Owner{} // a user's first space with a general
	set := cn.Settings()
	mainHas, spaces, err := cn.spaceGeneralsStrict(set)
	if err != nil {
		return err
	}
	if mainHas {
		// A list's name was one across the spaces: with the main space's
		// general there, a pin of general names it.
		return os.WriteFile(cn.SpaceGeneralPinsPath(), nil, 0o666)
	}
	for _, o := range spaces {
		list, ok := set.MembersIn(cn.OwnerPlace(o))
		for _, name := range tasksyntax.SortedKeys(set.Users) {
			// Asked as if signed in (signedIn): a disabled member's pin
			// follows too, to a list they see once back.
			if _, had := spaceOf[name]; !had && ok {
				if back := cn.SignedIn(set, name); back != nil && list.UserIn(back, name) {
					spaceOf[name] = o
				}
			}
		}
	}
	// Every registry read before one is written: one that can't be read
	// leaves all as they were, for the next start.
	regs := map[string]*taskfiles.Registry{}
	for _, name := range slices.Sorted(maps.Keys(spaceOf)) {
		reg, err := cn.TaskFiles.ReadListsStrict(taskmodel.UserOwner(name))
		if err != nil {
			return err
		}
		if slices.Contains(reg.Pinned, tasksyntax.GeneralListName) && reg.Find(tasksyntax.GeneralListName) == nil {
			regs[name] = reg
		}
	}
	var written []string
	for _, name := range slices.Sorted(maps.Keys(regs)) {
		reg := regs[name]
		for i, ref := range reg.Pinned {
			if ref == tasksyntax.GeneralListName {
				reg.Pinned[i] = tasksyntax.GeneralRef(spaceOf[name])
			}
		}
		paths, err := cn.TaskFiles.WriteListsOf(taskmodel.UserOwner(name), reg)
		written = append(written, paths...)
		if err != nil {
			// What was written is committed, the mark not: the next start
			// renames the rest (a pin renamed is no pin of general).
			return errors.Join(err, cn.CommitLists(access.Asker{}, commitwords.GeneralPinsNamed.Say(tasksyntax.GeneralListName), written))
		}
	}
	if err := cn.CommitLists(access.Asker{}, commitwords.GeneralPinsNamed.Say(tasksyntax.GeneralListName), written); err != nil {
		return err
	}
	return os.WriteFile(cn.SpaceGeneralPinsPath(), nil, 0o666)
}

// signedIn: the settings s as they would be once the user of that name
// can sign in again: s itself for an account that can, else a copy in
// which theirs is disabled or waits for approval no more, their other
// facts (their groups, their role) as they are; nil for a name that is no
// account. Who a member list takes in under them (UserIn, as a place's
// people are: PlaceSeers) is whom a watch follows to the place
// (WatchesMoved): so no more than they see once back, and nothing to who
// isn't on a space's list (an admin too), and a watch doesn't stay on a
// page that is gone, which a page made under that name later would take
// up.
func (cn *Content) SignedIn(s *people.Settings, name string) *people.Settings {
	u := s.Users[name]
	switch {
	case u == nil:
		return nil
	case !u.Disabled && !u.Pending: // as the settings file has it, pending is disabled too
		return s
	}
	cn.SignedInCopies.Add(1)
	them := *u
	them.Disabled, them.Pending = false, false
	back := s.WithUsers(maps.Clone(s.Users))
	back.Users[name] = &them
	return back
}

// spaceGeneralsStrict: whether the main space has a general, and the made
// spaces that have one (A–Z; none asked when the main space has one), for
// repinSpaceGenerals; the registries read
// strictly: one that can't be read is an error, not a place without
// general (which would rename, or keep, pins for good), so that the
// repair leaves all as they were for the next start.
func (cn *Content) spaceGeneralsStrict(set *people.Settings) (mainHas bool, spaces []access.Owner, err error) {
	names, err := cn.MadeSpacesOnDisk()
	if err != nil {
		return false, nil, err
	}
	for _, o := range tasksyntax.SpaceListOwners(names) { // the main space first
		reg, readErr := cn.TaskFiles.ReadListsStrict(o)
		name, _ := o.Group() // "" for the main space, which is no made space
		switch k := set.Spaces().Space(name); {
		case readErr != nil:
			return false, nil, errors.New(cn.TaskFiles.ListsPath(o) + ": " + readErr.Error())
		case reg.Find(tasksyntax.GeneralListName) == nil:
		case o.Shared():
			return true, nil, nil // the spaces' are no matter then
		case k != nil && k.Broken != "":
			return false, nil, errors.New(people.SpaceFileName(k.Name) + ": " + k.Broken)
		default:
			spaces = append(spaces, o)
		}
	}
	return false, spaces, nil
}

// FileInGeneral: with users a shared task is always in a list. One in none
// (a wiki whose users were turned on later, a file edited by hand) goes to
// the shared list "general" (or the one whose name looks the same,
// tasksyntax.GeneralIn), made for it and pinned for the wiki, and is
// filed in its folder, in one commit by Zonewiki. A task file that can't be
// read stops it before anything is written.
func (cn *Content) FileInGeneral() error {
	if cn.Settings().Users == nil {
		return nil
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	type taskFile struct {
		path    string
		tasks   []*access.Task
		changed bool
	}
	var files []*taskFile
	var strays []*access.Task
	for _, f := range cn.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner}) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			return errors.New(f.Path + ": " + err.Error())
		}
		tf := &taskFile{path: f.Path, tasks: tasks}
		for _, t := range tasks {
			if t.List == "" {
				tf.changed, strays = true, append(strays, t)
			}
		}
		files = append(files, tf)
	}
	if len(strays) == 0 {
		return nil
	}
	shared, err := cn.TaskFiles.ReadListsStrict(taskmodel.SharedOwner)
	if err != nil {
		return err
	}
	general, made := tasksyntax.GeneralIn(shared)
	for _, t := range strays {
		t.List = general
	}
	cn.TaskFiles.Hold()
	var written []string
	for _, f := range files {
		if f.changed {
			if err := taskfiles.Write(f.path, f.tasks); err != nil {
				return err
			}
			written = append(written, f.path)
		}
	}
	if made {
		if !slices.Contains(shared.Pinned, tasksyntax.GeneralListName) {
			shared.Pinned, shared.PinsSet = append(shared.Pinned, tasksyntax.GeneralListName), true
		}
		path, err := cn.TaskFiles.WriteListsOf(taskmodel.SharedOwner, shared)
		if err != nil {
			return err
		}
		written = append(written, path...)
	}
	written = append(written, cn.TaskFiles.FileByListLocked([]access.Owner{taskmodel.SharedOwner})...)
	oplog.Logf("lists: %d shared tasks without a list are in #%s", len(strays), general)
	return cn.CommitLists(access.Asker{}, commitwords.GeneralFilled.Say(general), written)
}

// TasksCheckedPath: the mark that the task files are as a start of this
// Zonewiki leaves them, in Zonewiki's folder of the wiki (out of git).
func (cn *Content) TasksCheckedPath() string { return cn.StatePath("tasks-checked") }

// tasksCheckedMark: what the mark says: the layout a start leaves (2: each
// list's tasks in its folder), whether the wiki has users (with users a
// shared task is always in a list, which a start sees to), and the commit
// the repository was at.
func (cn *Content) tasksCheckedMark(head string) string {
	return "2 users=" + strconv.FormatBool(cn.Settings().Users != nil) + " head=" + head + "\n"
}

// taskDirs: the folders of the task files, as git names them: the wiki's
// and each user's that is there.
func (cn *Content) taskDirs() []string {
	var dirs []string
	for _, o := range cn.TaskFiles.EveryOwner() {
		if dir := cn.TaskFiles.Dir(o); pagefiles.IsDir(dir) {
			if rel, ok := cn.WikiRel(dir); ok {
				dirs = append(dirs, rel)
			}
		}
	}
	return dirs
}

// TasksChecked: the task files are as a start of this Zonewiki left them, so
// this start needn't read them all to file tasks by month and list, write
// hand-edited files in Zonewiki's format and give a shared task its list. The
// mark says that a start did all of that, for a wiki with users or without
// as it is now, and names the commit the task files were last Zonewiki's at
// (it follows Zonewiki's own commits of them: NoteTaskCommit); and git says
// that nothing else wrote a task file since: none differs from what is
// committed (a file edited by hand, a write whose commit failed), and no
// commit after the mark's touches one (a commit by hand, one pulled from
// elsewhere). Without git, or without the mark, they are read. What a
// month's end leaves to file is seen without that (TaskFiles.Unfiled).
func (cn *Content) TasksChecked() bool {
	mark, err := os.ReadFile(cn.TasksCheckedPath())
	if err != nil || !cn.Cfg.GitEnabled || !pagefiles.IsDir(filepath.Join(cn.Cfg.Data, ".git")) {
		return false
	}
	head, found := strings.CutPrefix(strings.TrimSpace(string(mark)), strings.TrimSpace(cn.tasksCheckedMark("")))
	if !found || !history.ShaRE.MatchString(head) {
		return false
	}
	dirs := cn.taskDirs()
	if len(dirs) == 0 {
		return true
	}
	r := cn.RunGitShares(dirs, "status", "--porcelain", "--untracked-files=all")
	if r.Code != 0 || strings.TrimSpace(r.Stdout) != "" {
		return false
	}
	// (An error: the mark's commit is no longer there.)
	r = cn.RunGitShares(dirs, "log", "--format=%H", head+"..HEAD")
	return r.Code == 0 && strings.TrimSpace(r.Stdout) == ""
}

// TaskMarkDelay: how long after a commit of task files the mark follows it
// (once for the commits of a burst).
var TaskMarkDelay = 3 * time.Second

// NoteTaskCommit: Zonewiki made the commit sha of these files (as git names
// them). When a task file is among them, the mark moves to that commit
// soon, so that the next start still takes the task files for Zonewiki's own:
// to Zonewiki's commit, not to wherever the repository is by then, so a commit
// by someone else after it is still seen. A Zonewiki that stops before that
// reads them all once at its next start.
func (cn *Content) NoteTaskCommit(changed []string, sha string) {
	touches := false
	for _, f := range changed {
		touches = touches || f == taskfiles.DirName || strings.HasPrefix(f, taskfiles.DirName+"/") ||
			place.InUserFolder(f) && strings.Contains(f, "/"+taskfiles.DirName+"/")
	}
	if !touches {
		return
	}
	cn.TasksSetUp.Lock()
	defer cn.TasksSetUp.Unlock()
	wiki := cn.Cfg.Data
	if cn.TasksSetUp.Wiki != wiki {
		return
	}
	cn.TasksSetUp.commit = sha
	if cn.TasksSetUp.Timer == nil {
		// The mark is written under the lock: once whoever ends the wiki
		// (a test, when its folder goes) has taken the lock and said that
		// no task files are set up any more, nothing is written there.
		cn.TasksSetUp.Timer = time.AfterFunc(TaskMarkDelay, func() {
			cn.TasksSetUp.Lock()
			defer cn.TasksSetUp.Unlock()
			cn.TasksSetUp.Timer = nil
			if cn.TasksSetUp.Wiki == wiki {
				cn.writeTasksMark(cn.TasksSetUp.commit)
			}
		})
	}
}

// EndTasksMark: no mark of the task files follows a commit from now on
// (NoteTaskCommit), and one waiting to be written is not (Settle's part).
func (cn *Content) EndTasksMark() {
	cn.TasksSetUp.Lock()
	cn.TasksSetUp.Wiki = ""
	if cn.TasksSetUp.Timer != nil {
		cn.TasksSetUp.Timer.Stop()
	}
	cn.TasksSetUp.Unlock()
}

// markTasksChecked notes that this start left the task files as it leaves
// them (TasksChecked), at the commit the repository is at; not when it
// couldn't (ok false): the next start reads them again.
func (cn *Content) markTasksChecked(ok bool) {
	if !ok {
		_ = os.Remove(cn.TasksCheckedPath())
		return
	}
	cn.TasksSetUp.Lock()
	cn.TasksSetUp.Wiki = cn.Cfg.Data
	cn.TasksSetUp.Unlock()
	head := ""
	if cn.Cfg.GitEnabled {
		head = strings.TrimSpace(cn.RunGit("rev-parse", "HEAD").Stdout)
	}
	cn.writeTasksMark(head)
}

func (cn *Content) writeTasksMark(commit string) {
	_ = os.MkdirAll(filepath.Dir(cn.TasksCheckedPath()), 0o777)
	_ = os.WriteFile(cn.TasksCheckedPath(), []byte(cn.tasksCheckedMark(commit)), 0o666)
}
