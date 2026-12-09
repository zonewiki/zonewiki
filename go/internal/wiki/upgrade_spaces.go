// Part of the upgrade to spaces (the upgrade_*.go files): it runs once per
// wiki, at the start that upgrades it, and is frozen but for fixes.
//
// The move into spaces/ (The move into spaces/ in docs/spec/deployment.md):
// before spaces/, a user's pages were kept in private/<user>/ and a group's
// in groups/<group>/. A start of a wiki with users in that layout moves
// each such folder to its place in spaces/ (spaces/~/<user>/,
// spaces/<group>/) with all that is in it, re-points the links to its
// pages as a rename does and the links to its files, follows it with what
// .zone/ keeps by a page's path, and commits it in two commits by
// Zonewiki: the folders as they were, with the new format, then the links
// (upgrade_steps.go). What is uncommitted in a file those commits would
// take is committed first: a user's folder's in their name, the rest as
// Zonewiki's (saveUncommitted).
//
// Which wiki is in that layout is planSpacesMove's rule, by the format on
// disk: one in format 2 never is (first users that come while Zonewiki
// runs with folders to move wait for the next start: usersCame); one in
// format 1 with users is an earlier Zonewiki's; one without .zone-format is one when its spaces/
// holds nothing. Before the first folder moves, a journal in .zone/
// (spacesJournal) holds the folders and the pages' texts before and
// after, and .zone-format says 2 on disk, so a start stopped anywhere goes
// on from there to the same commits and no earlier Zonewiki serves what
// lies in spaces/ meanwhile. What would make the move wrong stops the
// start with what to rename, before anything is changed; zonewiki upgrade
// --dry-run says it all beforehand (SpacesMoveDryRun).

package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/content"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// spacesMove: what the move into spaces/ does, as the journal keeps it: the
// folders it moves, each page's text after the move where it changes (by
// its path after the move) and a hash of the text it had (Before), and the
// pages found changed since the move began, kept as they are (Kept), the
// member list each moved group's space's file gets where it has none
// (Spaces: the space's name → its entries as written; upgrade_spacefiles.go),
// the tasks of the folders that move whose files lie in the main space's
// _tasks/files/ (TaskFiles: the task's id → the folder in spaces/ its
// files go to, with its task: taskFilesToSpaces), and the move's two
// commits once each is made (Commit, the folders moved; Linked, the links:
// spacesCommits), and the last commit before it began (Base). And,
// worked out each time: what it leaves where it is (left: what no user's
// or group's folder can be; stays: what a wiki taken for one in the layout
// of spaces/ has there; becomes: whose what lies in such a wiki's spaces/
// is from then on), how many folders of _tasks/files/ are no task's
// (filesLeft: they stay, no one's), the spaces' files there already that
// it keeps (filesKept), why it won't move anything (stops), whether a start
// stopped half-way left it (resumed); and what this start moved itself
// (movedNow, taskFilesNow), for the log.
type spacesMove struct {
	Folders      []folderMove         `json:"folders"`
	Pages        map[string]string    `json:"pages"`
	Before       map[string]string    `json:"before"`
	Kept         []string             `json:"kept,omitempty"`
	Spaces       map[string][]string  `json:"spaces"`
	Commit       string               `json:"commit,omitempty"`
	Linked       string               `json:"linked,omitempty"`  // the second commit, the links re-pointed (spacesCommits)
	Base         string               `json:"base,omitempty"`    // the last commit before the move began: none of its commits (madeBySubject)
	Upgrade      bool                 `json:"upgrade,omitempty"` // begun by a start that read a format before store.SpacesFormat
	TaskFiles    map[string]string    `json:"task_files,omitempty"`
	Lists        []string             `json:"lists,omitempty"`       // the pages whose list names it names by their addresses (upgrade_listnames.go)
	Pins         map[string][]string  `json:"pins,omitempty"`        // each user's pins named by their lists' addresses, where they change
	Tasks        map[string]namedText `json:"named_tasks,omitempty"` // the tasks' texts whose links name lists by their addresses
	Look         []string             `json:"look,omitempty"`        // the pages and tasks whose list names stay, for a look
	pinsN        int
	filesLeft    int
	movedNow     []folderMove // the folders this start moved (renameFormerFolders)
	taskFilesNow int          // the tasks whose files this start moved (taskFilesToSpaces)
	left         []string
	filesKept    []string
	stays        []string
	becomes      []string
	stops        []string
	resumed      bool
	byFrom       map[string]folderMove
}

// folderMove: a user's or a group's folder, where it was (From,
// "private/alice") and its place in spaces/ (To, "spaces/~/alice"); User:

// the name of a user's folder, "" for a group's.
type folderMove struct {
	From string `json:"from"`
	To   string `json:"to"`
	User string `json:"user,omitempty"`
}

// spacesJournal: the file in .zone/ that holds what a move into spaces/
// that has begun does (spacesMove), until its commit is there.
func (wk *Wiki) spacesJournal() string { return wk.StatePath("spaces-move.json") }

// reservedSpaceName: a name the move into spaces/ won't give a group's
// folder there: private (the route /private opens one's own place, and a
// group's page there would read as one's own), everyone (the shared place,
// NoGroupsWord), main and admins (names Zonewiki keeps for itself in
// spaces/), shared (once the word of the main space's lists, SharedWord).
func reservedSpaceName(name string) bool {
	switch name {
	case place.FormerUsersFolder(), people.NoGroupsWord, "main", "admins", place.SharedWord:
		return true
	}
	return false
}

// textHash: what the journal keeps of a page's text before the move.
func textHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// MoveToSpaces: at start, a wiki with users in the earlier layout has its
// users' and groups' folders moved into spaces/ (the file's comment), from
// where a start stopped if one did, and the format it is in then is
// returned. With nothing to move a wiki with users is noted as format 2.
// An error stops the start: what to rename, or what went wrong and that
// the next start goes on. With users it never returns without an error
// while the disk says a format before 2. A journal whose move's commit was
// taken back (a revert) is dropped first, and the wiki judged afresh; and
// before that, what a write of the format a kill cut off left beside it
// (DropFormatTemps).
func (wk *Wiki) MoveToSpaces(format int) (int, error) {
	wk.DropFormatTemps()
	wk.dropCutOffJournal()
	format, err := wk.dropTakenBack(format)
	if err != nil {
		return format, err
	}
	if format, err = wk.moveToSpaces(format); err != nil || wk.Settings().Users == nil {
		return format, err
	}
	if now, err := wk.ReadWikiFormat(); err != nil || now < store.SpacesFormat {
		return format, fmt.Errorf("%s says format %d on disk (%v) with users, which needs %d: mend it and start again", store.FormatFileName, now, err, store.SpacesFormat)
	}
	return format, nil
}

// dropCutOffJournal: an empty journal with none before it, where nothing
// has moved (journalCutOff), is a start's first write of it cut off (a
// kill, before writes were whole): it goes, and the move starts over. One
// where something may have moved stays, and reading it stops the start
// with what to mend (readSpacesJournal). A .before without its journal is
// one a kill left as the move finished (finishSpacesMove): it goes too.
// Both said.
func (wk *Wiki) dropCutOffJournal() {
	j := wk.spacesJournal()
	if wk.journalCutOff() {
		oplog.Logf("%s is empty, as a write of it cut off leaves it, and nothing had moved: it is removed, and the move starts over", j)
		_ = os.Remove(j)
	}
	if !pagefiles.Exists(j) && pagefiles.Exists(j+".before") {
		oplog.Logf("%s.before is left from a move into spaces/ that is finished: it is removed", j)
		_ = os.Remove(j + ".before")
	}
}

// journalCutOff: the journal is there and empty, with no .before, and the
// wiki shows that nothing moved: its format on disk is still before
// store.SpacesFormat (the move's first step writes it, before any folder moves),
// and git says nothing in the kept folders is
// gone and nothing changed but in private/ and groups/ (the users' own
// edits there), so nothing in spaces/. Nothing moves before the journal
// is written (moveToSpaces: before it only the spaces' files and the
// commits of what was uncommitted, saveUncommitted). Without git that can't be seen, and an empty
// journal is never taken as cut off.
func (wk *Wiki) journalCutOff() bool {
	j := wk.spacesJournal()
	b, err := os.ReadFile(j)
	if err != nil || strings.TrimSpace(string(b)) != "" || pagefiles.Exists(j+".before") || !wk.Cfg.GitEnabled {
		return false
	}
	if format, err := wk.ReadWikiFormat(); err != nil || format >= store.SpacesFormat {
		return false
	}
	// -z: each path as it is, not quoted (a name not in ASCII), one entry
	// to a NUL; a rename's second entry is never read, as a rename stops it.
	// Without git's optional locks: the dry run asks it too, and changes
	// nothing, not even git's index.
	r := wk.RunGit(append([]string{"status", "--porcelain", "-z", "--untracked-files=all", "--"}, place.TopNamesKept()...)...)
	if r.Code != 0 {
		return false
	}
	for entry := range strings.SplitSeq(r.Stdout, "\x00") {
		if entry == "" {
			continue
		}
		if len(entry) < 4 || strings.ContainsAny(entry[:2], "DRC") {
			return false
		}
		if p := entry[3:]; !strings.HasPrefix(p, place.FormerUsersFolder()+"/") && !strings.HasPrefix(p, place.FormerGroupsFolder()+"/") {
			return false // in spaces/: something moved there
		}
	}
	return true
}

// spacesJournaled: a journal is there (one cut off is none).
func (wk *Wiki) spacesJournaled() bool {
	return pagefiles.Exists(wk.spacesJournal()) && !wk.journalCutOff()
}

// dropTakenBack: a journal whose move's commit is in the history but taken
// back since (the last commit says an older format, or holds the old
// folders again: a revert) is stale against the tree as it is: it goes,
// and the format on disk is read again, by which the wiki is judged as if
// no move had begun (as a revert without a journal is).
func (wk *Wiki) dropTakenBack(format int) (int, error) {
	m, err := wk.readSpacesJournal()
	if err != nil || m == nil || !wk.Cfg.GitEnabled || m.Commit == "" ||
		wk.RunGit("merge-base", "--is-ancestor", m.Commit, "HEAD").Code != 0 {
		return format, nil
	}
	if moved, err := wk.headIsMoved(m); moved || err != nil {
		return format, err
	}
	oplog.Logf("the move into spaces/ was committed (%s) and taken back since: %s is dropped, and the wiki judged by its format again", m.Commit, wk.spacesJournal())
	_ = os.Remove(wk.spacesJournal())
	_ = os.Remove(wk.spacesJournal() + ".before")
	return wk.ReadWikiFormat()
}

// moveToSpaces: MoveToSpaces' work.
func (wk *Wiki) moveToSpaces(format int) (int, error) {
	if skip, err := wk.spacesMoveSkipped(format); skip {
		return format, err
	}
	m, err := wk.planSpacesMove(wk.Settings(), format)
	if err != nil {
		return format, err
	}
	if err := m.stopped(); err != nil {
		return format, err
	}
	if !m.resumed && len(m.Folders) == 0 {
		return wk.nothingToMove(m, format)
	}
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	if m.resumed && wk.Cfg.GitEnabled {
		if linked, err := wk.spacesLinked(m); err != nil {
			return format, err
		} else if linked {
			return store.SpacesFormat, wk.finishSpacesMove(m) // killed after its commits: what changed since is no part of them
		}
	}
	if !m.resumed {
		if err := wk.beginSpacesMove(m); err != nil {
			return format, err
		}
	}
	for _, step := range wk.spacesSteps(m) {
		if err := step(); err != nil {
			return format, err
		}
	}
	return store.SpacesFormat, nil
}

// spacesMoveSkipped: moveToSpaces has nothing to do, a wiki without users
// or in store.SpacesFormat with no journal, or can't (half moved, its users gone:
// the error).
func (wk *Wiki) spacesMoveSkipped(format int) (bool, error) {
	journaled := wk.spacesJournaled()
	switch {
	case journaled && wk.Settings().Users == nil:
		return true, wk.halfMovedWithoutUsers()
	case !journaled && wk.Settings().Users == nil:
		return true, nil
	case !journaled && format >= store.SpacesFormat:
		return true, nil
	}
	return false, nil
}

// nothingToMove: moveToSpaces of a wiki with no folder to move (m): the
// main space's file, the format noted and #noshare made spaces.
func (wk *Wiki) nothingToMove(m *spacesMove, format int) (int, error) {
	m.logStays()
	if err := wk.mainSpaceAtUpgrade(format); err != nil {
		return format, err
	}
	if err := wk.noteSpacesFormat(format); err != nil {
		return format, err
	}
	return store.SpacesFormat, wk.noshareToSpaces()
}

// beginSpacesMove: what a move (m) not resumed writes before its steps: the
// spaces' files, the pages' new texts, the uncommitted saved and the
// journal.
func (wk *Wiki) beginSpacesMove(m *spacesMove) error {
	// The spaces' files first, a space's before its folder, and in
	// effect for the pages' new texts: a wikilink to a page of the
	// group's space keeps its words where its reader isn't in it.
	if err := wk.writeSpaceFiles(m); err != nil {
		return err
	}
	if err := m.newTexts(wk); err != nil {
		return fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: a page or a list's file can't be read (%v); "+
			"nothing is moved", err)
	}
	if err := wk.saveUncommitted(m); err != nil {
		return err
	}
	m.Base = wk.headCommit().sha
	if err := wk.writeSpacesJournal(m); err != nil {
		return fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: %s can't be written (%v); "+
			"nothing is moved", wk.spacesJournal(), err)
	}
	return nil
}

// mainSpaceAtUpgrade: a wiki with users in a format before store.SpacesFormat
// with nothing to move gets the main space's first list where it has no
// file, as the move's step writes it (writeSpaceFiles); one that can't be
// written stops the start, which writes it next time.
func (wk *Wiki) mainSpaceAtUpgrade(format int) error {
	if format >= store.SpacesFormat {
		return nil
	}
	if err := wk.WriteMainSpaceAtStart("", true); err != nil {
		return fmt.Errorf("%s can't be written (%v), and the wiki's upgrade to spaces writes it: mend it (the folder, its owner, the disk) "+
			"and start again", people.SpaceFileName(place.MainSpaceFile), err)
	}
	return nil
}

// noteSpacesFormat: a wiki with users and nothing to move into spaces/ is
// noted as store.SpacesFormat on disk, and in a commit of its own. With users
// format 2 on disk is a condition (what is written under spaces/ an
// earlier Zonewiki would serve to everyone), so a file that can't be
// written is an error; a commit that fails leaves the file written, in the
// Uncommitted list, and the next commit of it (Commit all, a start's)
// takes it.
func (wk *Wiki) noteSpacesFormat(format int) error {
	if format >= store.SpacesFormat {
		return nil
	}
	path, err := wk.WriteWikiFormat(store.SpacesFormat)
	if err != nil {
		return fmt.Errorf("%s can't be written (%v), and with users the wiki's files must say format %d before anything is written "+
			"in spaces/: mend that (the file's folder, its owner, the disk) and start again", store.FormatFileName, err, store.SpacesFormat)
	}
	_ = wk.GitCommit("", commitwords.FormatNoted.Say(), path)
	return nil
}

// stopped: why the move won't be made, all of it in one error, nil when it
// will.
func (m *spacesMove) stopped() error {
	if len(m.stops) == 0 {
		return nil
	}
	return fmt.Errorf("this wiki keeps its users' and groups' pages in private/ and groups/, which this Zonewiki moves into spaces/, "+
		"and it can't: %s. Rename what is named and start again; zonewiki upgrade --dry-run says what the start does", strings.Join(m.stops, "; "))
}

// planSpacesMove: what the move into spaces/ does with the settings s in a
// wiki of format: the journal's folders and texts when a start stopped
// half-way (resumed), else the folders in private/ and groups/ the move
// would take (found), what would stop it and what it leaves. Which wiki is
// moved, with folders found:
//
//   - in format 2: never (MoveToSpaces asks no plan);
//   - in format 1: an earlier Zonewiki's wiki, as this one writes 2 for
//     every wiki with users: moved, and all that lies in spaces/ is the
//     wiki's own and stops it, whatever its name (an earlier Zonewiki
//     took "~" in a page's name too);
//   - without .zone-format: moved when spaces/ holds nothing (a wiki from
//     before the format file), else taken for one in the layout of spaces/
//     (stays), which the log says loudly, with whose what lies in spaces/
//     is from then on (becomes) and how to have them moved.
//
// An empty folder is nothing to move. An error for a journal that can't be
// read.
func (wk *Wiki) planSpacesMove(s *Settings, format int) (*spacesMove, error) {
	m, err := wk.readSpacesJournal()
	if err != nil || m != nil {
		return m, err
	}
	m = &spacesMove{Pages: map[string]string{}, Before: map[string]string{}, Upgrade: format < store.SpacesFormat}
	found := m.topVariants(wk)
	for _, dir := range []string{place.FormerUsersFolder(), place.FormerGroupsFolder()} {
		more, err := m.scanFormer(wk, dir, dir == place.FormerUsersFolder())
		if err != nil {
			return nil, err
		}
		found = append(found, more...)
	}
	if len(found) == 0 {
		return m, nil
	}
	entries := wk.spacesEntries()
	switch {
	case len(entries) == 0:
	case format == 0:
		m.stays, m.Folders, m.stops = found, nil, nil
		for _, e := range entries {
			m.becomes = append(m.becomes, e+" "+wk.whoseNow(s, e))
		}
		return m, nil
	default:
		for _, e := range entries {
			m.stops = append(m.stops, ownStop(e))
		}
	}
	m.pageStops(wk)
	m.groupStops(s)
	m.planSpaceFiles(wk, s)
	return m, m.planTaskFiles(wk)
}

// planTaskFiles: the tasks of the folders that move whose files lie in
// the main space's _tasks/files/ (where every task's were kept before
// spaces/), each with the folder in spaces/ its task goes to (TaskFiles),
// and how many folders there are no task's at all, neither one of those
// nor one of the main space's (filesLeft: a task deleted for good, a new
// task's that was never saved), which stay where they are, no one's.
// The error: _tasks/files/ is there but can't be read, which stops the
// start before anything moves (its tasks' files would stay behind).
func (m *spacesMove) planTaskFiles(wk *Wiki) error {
	dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.TaskFilesDir))
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: %s can't be read (%v); "+
			"nothing is moved", place.TaskFilesDir, err)
	}
	if len(entries) == 0 {
		return nil
	}
	goes := map[string]string{}
	for _, f := range m.Folders {
		for id := range taskIDsIn(filepath.Join(wk.Cfg.Data, f.From, taskfiles.DirName)) {
			goes[id] = f.To
		}
	}
	main := taskIDsIn(filepath.Join(wk.Cfg.Data, taskfiles.DirName))
	m.TaskFiles = map[string]string{}
	for _, e := range entries {
		switch to, ok := goes[e.Name()]; {
		case !e.IsDir() || !place.TaskFolderRE.MatchString(e.Name()):
		case ok:
			m.TaskFiles[e.Name()] = to
		case !main[e.Name()]:
			m.filesLeft++
		}
	}
	return nil
}

// taskIDsIn: the ids of the tasks in the task files of the folder dir (an
// owner's _tasks/: its open and closed tasks, its lists' folders'), not
// those of its tasks' files (files/), which hold any file at all. A file
// that can't be read holds none.
func taskIDsIn(dir string) map[string]bool {
	ids := map[string]bool{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case d.IsDir() && p == filepath.Join(dir, "files"):
			return filepath.SkipDir
		case d.IsDir():
			return nil
		}
		if name := d.Name(); name == "tasks.json" || name == "closed.json" || taskfiles.IsArchive(name) {
			for _, t := range taskfiles.ReadLenient(p) {
				ids[t.ID] = true
			}
		}
		return nil
	})
	return ids
}

// ownStop: what a start says of e, something of the wiki's own in spaces/.
func ownStop(e string) string {
	return fmt.Sprintf("%s is the wiki's own, and with users spaces/ holds the users' and the groups' folders: move it out of spaces/ "+
		"(a shared folder there would be a group's of that name, or no one's)", e)
}

// spacesEntries: what lies in the wiki's spaces/ (in any case), by path
// (spaces/x.md, spaces/vienna; a spaces that is a file itself).
func (wk *Wiki) spacesEntries() (entries []string) {
	tops, _ := os.ReadDir(wk.Cfg.Data)
	for _, top := range tops {
		dir := filepath.Join(wk.Cfg.Data, top.Name())
		if !strings.EqualFold(top.Name(), place.TopNamesKept()[0]) || content.IsEmptyFolder(dir) {
			continue
		}
		if !top.IsDir() {
			entries = append(entries, top.Name())
			continue
		}
		inside, _ := os.ReadDir(dir)
		for _, e := range inside {
			switch {
			case content.IsEmptyFolder(filepath.Join(dir, e.Name())):
			case e.IsDir() && access.HoldsFolders(top.Name()+"/"+e.Name()):
				users, _ := os.ReadDir(filepath.Join(dir, e.Name()))
				for _, u := range users {
					if !content.IsEmptyFolder(filepath.Join(dir, e.Name(), u.Name())) {
						entries = append(entries, top.Name()+"/"+e.Name()+"/"+u.Name())
					}
				}
			default:
				entries = append(entries, top.Name()+"/"+e.Name())
			}
		}
	}
	return entries
}

// whoseNow: whose what lies at e in spaces/ is with the settings s (those
// coming, at a reload), by its name as PlaceOf reads it, in the log's
// words: a user's folder its user's, a space's folder the space's whose
// file is there, and nothing else anyone's: no list is guessed from a
// group's name, as a folder in spaces/ without a file is no one's.
func (wk *Wiki) whoseNow(s *Settings, e string) string {
	low := strings.ToLower(e)
	user, mine := access.FolderUser(low)
	_, name, _ := strings.Cut(low, "/")
	switch made := !mine && place.SpaceName(name); {
	case mine && s.Users[user] != nil:
		return "(" + user + "'s)"
	case made && pagefiles.Exists(wk.StatePath(people.SpaceFilesDir, name)):
		return "(the space " + name + "'s, whom " + people.SpaceFileName(name) + " takes in)"
	case made:
		return "(no space's file: seen by no one until an admin says who is in it)"
	}
	return "(seen by no one)"
}

// topVariants: private/ or groups/ spelled in another case at the wiki's
// top (Private/), which the move would leave, and stops it; found is
// what it names. A file named private or groups, or a link of such a name
// (never followed), is left where it is.
func (m *spacesMove) topVariants(wk *Wiki) (found []string) {
	kept := place.TopNamesKept()[1:] // private, groups
	entries, _ := os.ReadDir(wk.Cfg.Data)
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		switch {
		case !slices.Contains(kept, low):
		case !e.IsDir():
			m.left = append(m.left, name)
		case name != low && !content.IsEmptyFolder(filepath.Join(wk.Cfg.Data, name)):
			m.stops = append(m.stops, fmt.Sprintf("%s is %s in another case: rename it to %s", name, low, low))
			found = append(found, name+"/")
		}
	}
	return found
}

// pageStops: a page named spaces, private or groups at the wiki's top,
// which with users would be no one's where it was the wiki's, stops a
// move that has folders to take.
func (m *spacesMove) pageStops(wk *Wiki) {
	entries, _ := os.ReadDir(wk.Cfg.Data)
	for _, e := range entries {
		name := e.Name()
		if page, isPage := strings.CutSuffix(strings.ToLower(name), ".md"); isPage && slices.Contains(place.TopNamesKept(), page) {
			m.stops = append(m.stops, fmt.Sprintf("the page %s would be seen by no one, as with users %s is a name no page outside "+
				"a user's or a group's folder has: rename the page", name, page))
		}
	}
}

// groupStops: a group of the settings s whose name spaces/ keeps
// (reservedSpaceName) stops the move.
func (m *spacesMove) groupStops(s *Settings) {
	for _, g := range access.KnownGroups(s) {
		if reservedSpaceName(g) {
			m.stops = append(m.stops, fmt.Sprintf("the group %s has a name spaces/ keeps for itself (%s, %s, main, admins, shared): "+
				"rename the group (Groups) or take it out of %s", g, place.FormerUsersFolder(), people.NoGroupsWord, people.ConfigName()))
		}
	}
}

// scanFormer: the folders in dir (private, users true; or groups) that the
// move takes into spaces/: each one a user's or a group's name, as
// Zonewiki spells it (lowercase); one spelled in another case, or of a
// group's name spaces/ keeps, stops the move; found is all of these. A
// file, a link (never followed, nor dir itself when it is one), and a
// folder no user or group can be named as stay where they are; an empty
// folder is nothing to move. The error: dir is there and can't be read,
// which would leave its folders behind, no one's, with format 2 noted.
func (m *spacesMove) scanFormer(wk *Wiki, dir string, users bool) (found []string, err error) {
	st, err := os.Lstat(filepath.Join(wk.Cfg.Data, dir))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !st.IsDir() {
		return nil, nil // none, or a file or a link topVariants leaves
	}
	var entries []os.DirEntry
	if err == nil {
		entries, err = os.ReadDir(filepath.Join(wk.Cfg.Data, dir))
	}
	if err != nil {
		return nil, fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: %s/ can't be read (%v); "+
			"give Zonewiki the right to read it and start again; nothing is moved", dir, err)
	}
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		where := place.FormerFolder(dir, name)
		named := users && place.UserNameRE.MatchString(low) || !users && place.GroupNameRE.MatchString(low)
		to, user := place.SpaceFolder(name), ""
		if users {
			to, user = place.UserFolder(name), name
		}
		switch {
		case !e.IsDir() || !named:
			m.left = append(m.left, where)
			continue
		case content.IsEmptyFolder(filepath.Join(wk.Cfg.Data, where)):
			continue
		case name != low:
			m.stops = append(m.stops, fmt.Sprintf("%s/ is spelled in another case than Zonewiki spells a folder's name: rename it to %s/", where, place.FormerFolder(dir, low)))
		case !users && reservedSpaceName(name):
			m.stops = append(m.stops, fmt.Sprintf("%s/ would be the folder of a group named %s, a name spaces/ keeps for itself: rename the folder", where, name))
		default:
			m.Folders = append(m.Folders, folderMove{From: where, To: to, User: user})
		}
		found = append(found, where+"/")
	}
	return found, nil
}

// logStays: the log names, loudly, what stays in private/ and groups/ of a
// wiki taken for one in the layout of spaces/, no one's there, and how to
// have it moved.
func (m *spacesMove) logStays() {
	if len(m.stays) > 0 {
		oplog.Logf("NOT MOVED: %s stay where they are, seen by no one, as this wiki has no %s, its spaces/ holds pages already and Zonewiki "+
			"takes it for one kept in spaces/, where from now on %s. %s", strings.Join(m.stays, ", "), store.FormatFileName, strings.Join(m.becomes, ", "),
			notMovedHow())
	}
}

// notMovedHow: what the log and the dry run tell the host to do to have
// the folders of a wiki taken for one in the layout of spaces/ moved
// after all: spaces/ set aside out of the wiki's folder (anywhere inside
// it, its spaces' pages would be the main space's, every user's), format 1,
// a start, then each page set aside put back into its space by hand.
func notMovedHow() string {
	return "If they are an earlier Zonewiki's users' and groups' pages: stop Zonewiki, move spaces/ out of the wiki's folder " +
		"(mv spaces ../spaces-aside, then git add -A spaces and commit it; not into another folder of the wiki, where its spaces' " +
		"pages would be the main space's, read by every user), write 1 into " + store.FormatFileName + " and start it again: " +
		"it moves private/ and groups/ into spaces/ (zonewiki upgrade --dry-run says what). Then put each page set aside back into its " +
		"space's folder in spaces/ by hand."
}

// readSpacesJournal: the move a start began and whose commit isn't there
// yet, nil when none did. An error for a journal that can't be read, or
// names what no move into spaces/ does.
func (wk *Wiki) readSpacesJournal() (*spacesMove, error) {
	m, err := wk.readJournalFile(wk.spacesJournal())
	if errors.Is(err, fs.ErrNotExist) || err != nil && wk.journalCutOff() {
		return nil, nil
	}
	if err != nil {
		if before, err2 := wk.readJournalFile(wk.spacesJournal() + ".before"); err2 == nil {
			oplog.Logf("%s can't be read (%v): the move goes on from the one before it", wk.spacesJournal(), err)
			m, err = before, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s, what a start that moved private/ and groups/ into spaces/ began, can't be read (%v), nor the one before it. "+
			"Copy the wiki's folder first (cp -a), and use no git clean, reset or checkout: what moved is only on disk. Then, for each file git status "+
			"lists as deleted in private/<user>/ or groups/<group>/, move it back from the same path below "+place.UserFolder("<user>")+"/ or "+place.SpaceFolder("<group>")+"/ "+
			"(what the users had there before stays: git doesn't list it as deleted); for each page git status shows as changed, git diff shows "+
			"the move's re-pointed links beside anyone's edits: take back the move's lines alone. Then remove the file and start again", wk.spacesJournal(), err)
	}
	m.resumed = true
	return m, nil
}

// readJournalFile: a journal from the file at path, its folders checked;
// fs.ErrNotExist when there is none.
func (wk *Wiki) readJournalFile(path string) (*spacesMove, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := &spacesMove{}
	err = json.Unmarshal(b, m)
	for _, f := range m.Folders {
		o, placed := place.FolderOwner(f.To) // a user's folder or a made space's, as the task store reads one back
		_, below := o.Space()                // not a private space's, which the move never made
		named := placed && !below && filepath.IsLocal(f.From)
		if err == nil && !named {
			err = fmt.Errorf("it moves %q to %q", f.From, f.To)
		}
	}
	for id, to := range m.TaskFiles {
		folder := slices.ContainsFunc(m.Folders, func(f folderMove) bool { return f.To == to })
		if err == nil && (!place.TaskFolderRE.MatchString(id) || !folder) {
			err = fmt.Errorf("it moves the files of the task %q to %q", id, to)
		}
	}
	if err != nil {
		return nil, err
	}
	if m.Pages == nil {
		m.Pages = map[string]string{}
	}
	if m.Before == nil {
		m.Before = map[string]string{}
	}
	return m, nil
}

// writeSpacesJournal writes what the move does into .zone/, readable by
// Zonewiki's user alone (it holds private pages' text), whole (a reader
// never finds half of it: atomicfile), keeping the one before it beside it
// (.before), which a start takes when the journal can't be read.
func (wk *Wiki) writeSpacesJournal(m *spacesMove) error {
	// What the journal records as done (a commit, a page kept) is on disk
	// before it: a start that reads it doesn't do it again.
	if err := atomicfile.SyncAll(); err != nil {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(wk.spacesJournal()), 0o700); err != nil {
		return err
	}
	if was, err := os.ReadFile(wk.spacesJournal()); err == nil && json.Valid(was) {
		if err := atomicfile.WriteDurable(wk.spacesJournal()+".before", string(was), 0o600); err != nil {
			return err
		}
	}
	return atomicfile.WriteDurable(wk.spacesJournal(), string(b), 0o600)
}

// usersCame: a change of the settings brings a wiki without users its
// first ones (old names none, s some): the settings to put in effect
// instead of s, or why s can't be (ReloadSettings keeps those before). In
// a format before store.SpacesFormat, what a start would do is looked at before
// s is in effect (firstUsersPlan): with folders in private/ or groups/ to
// move, what would stop the move, or what it would take that can't be
// read, s is refused (errUsersAtStart), nothing written: the next start
// takes the users and moves the folders (or stops, saying why). Else the
// wiki is noted as format 2 at once: with users in effect, nothing is
// written under spaces/ while the disk says an earlier format, so a format
// that can't be read or written keeps the users out. And noshare's
// folders in private/ and groups/ are said in spaces/ too, in the settings
// file f that s was read from and in what is put in effect
// (noshareInFile), from s: what this change sets.
func (wk *Wiki) usersCame(old, s *Settings, f *settingsfile.File) (*Settings, error) {
	if old == nil || old.Users != nil || s.Users == nil {
		return s, nil
	}
	format, m, err := wk.firstUsersPlan(s)
	if err != nil {
		return nil, err
	}
	if m != nil {
		m.logStays()
		if err := wk.noteSpacesFormat(format); err != nil {
			return nil, err
		}
	}
	if err := wk.WriteMainSpaceUntaken("", false); err != nil {
		oplog.Logf("%s can't be written (%v): the main space is no one's until it is", people.SpaceFileName(place.MainSpaceFile), err)
	}
	return wk.noshareInFile(s, f)
}

// errUsersAtStart: the first users came while Zonewiki ran, where the move
// into spaces/ would take folders (or would stop, or can't be planned):
// they are taken at the next start, which moves them (usersCame).
var errUsersAtStart = errors.New("Zonewiki takes the first users only at its next start, which moves private/ and groups/ into spaces/; " +
	"until then it runs on its settings from before, without a login where it had none (open to whoever reaches it, the wiki's own " +
	"MCP token still working where it had one): restart Zonewiki now")

// firstUsersPlan: the wiki's format as the first users of the settings s
// come while Zonewiki runs, and in a format before store.SpacesFormat the plan
// of the move, which has nothing to move (nil in store.SpacesFormat); else why
// they wait for the next start (errUsersAtStart), or why the format can't
// be read.
func (wk *Wiki) firstUsersPlan(s *Settings) (int, *spacesMove, error) {
	format, err := wk.ReadWikiFormat()
	if err != nil {
		return format, nil, fmt.Errorf("%s names users now, and %s can't be read (%v): with users it must say format %d first",
			people.ConfigName(), store.FormatFileName, err, store.SpacesFormat)
	}
	if format >= store.SpacesFormat {
		return format, nil, nil
	}
	m, err := wk.planSpacesMove(s, format)
	switch {
	case err != nil:
		return format, nil, fmt.Errorf("%s names users now, and what the move into spaces/ would take can't be read (%v): %w, "+
			"which stops until it is mended", people.ConfigName(), err, errUsersAtStart)
	case m.resumed || len(m.Folders) > 0 || len(m.stops) > 0:
		return format, nil, fmt.Errorf("%s names users now, and private/ or groups/ hold folders that move into spaces/ with users (zonewiki "+
			"upgrade --dry-run says what): %w", people.ConfigName(), errUsersAtStart)
	}
	return format, m, nil
}

// FirstUsersWait: why a running Zonewiki without users won't take the
// settings s, which bring its first users, until its next start
// (firstUsersPlan), nil when it takes them as they come; for zonewiki user
// add.
func (wk *Wiki) FirstUsersWait(s *Settings) error {
	_, _, err := wk.firstUsersPlan(s)
	return err
}

// halfMovedWithoutUsers: why a start with a journal and no users won't go
// on.
func (wk *Wiki) halfMovedWithoutUsers() error {
	return fmt.Errorf("a start that moved private/ and groups/ into spaces/ stopped half-way (%s says what it "+
		"moves), and the settings file names no users now. Start Zonewiki with the users the wiki had, and it finishes the move", wk.spacesJournal())
}

// SpacesMoveDryRun: what the next start does to move the users' and the
// groups' folders into spaces/ (MoveToSpaces), judged as it judges, as
// lines for zonewiki upgrade --dry-run, and what would stop it, in the
// start's own words; nothing is changed (git is asked without its optional
// locks, so not even its index is refreshed). With the settings in effect
// (StartSettings). And, whatever it says, what has a "~" in its name where
// no page's name may (StrayMarks), which the move takes along as it is:
// where it moves, by its path after the move too.
func (wk *Wiki) SpacesMoveDryRun() (lines []string, stop error) {
	lines, folders, stop := wk.spacesMoveDryRun()
	if lines == nil {
		return nil, stop
	}
	marks := wk.StrayMarks()
	for i, p := range marks {
		for _, f := range folders {
			if rest, ok := strings.CutPrefix(p, f.From+"/"); ok {
				marks[i] = fmt.Sprintf("%s (%s/%s after the move)", p, f.To, rest)
			}
		}
	}
	if line := wk.StrayMarksLine(marks); line != "" {
		lines = append(lines, line)
	}
	return lines, stop
}

// spacesMoveDryRun: SpacesMoveDryRun's lines of the move, and the folders
// it moves.
func (wk *Wiki) spacesMoveDryRun() (lines []string, folders []folderMove, stop error) {
	format, err := wk.CheckWikiFormat()
	if err != nil {
		return nil, nil, err
	}
	journaled := wk.spacesJournaled()
	switch {
	case journaled && wk.Settings().Users == nil:
		return nil, nil, wk.halfMovedWithoutUsers()
	case !journaled && wk.Settings().Users == nil:
		return []string{"The wiki has no users: nothing moves. The start after its first user is added moves private/ and groups/ " +
			"into spaces/ (The move into spaces/ in docs/spec/deployment.md)."}, nil, nil
	case !journaled && format >= store.SpacesFormat:
		return []string{fmt.Sprintf("The wiki's files are in format %d: nothing moves; what lies in private/ and groups/ is seen by no one.", format)}, nil, nil
	}
	m, err := wk.planSpacesMove(wk.Settings(), format)
	if err != nil {
		return nil, nil, err
	}
	if !m.resumed && len(m.Folders) == 0 && len(m.stops) == 0 {
		lines = []string{fmt.Sprintf("Nothing to move: the start notes format %d (%s), in a commit of its own if it isn't.", store.SpacesFormat, store.FormatFileName)}
		if format < store.SpacesFormat && !wk.MainSpaceFileThere() {
			lines = append(lines, fmt.Sprintf("It writes the main space's member list, %s: members = %s.", people.SpaceFileName(place.MainSpaceFile),
				strings.Join(access.EntryWords(people.MainFirstList()), ", ")))
		}
		return append(lines, m.leftLines()...), nil, nil
	}
	if m.resumed {
		lines = append(lines, "A start that moved them stopped half-way: the next start goes on from there, and commits it all.")
	} else if err := m.newTexts(wk); err != nil {
		return nil, nil, err
	}
	lines = append(lines, wk.spaceFileLines(m)...)
	moving, err := wk.folderLines(m)
	if err != nil {
		return nil, nil, err
	}
	lines = append(lines, moving...)
	lines = append(lines, wk.spacesPagesLines(m)...)
	if !m.resumed {
		lines = append(lines, listNameLines(m.Lists, m.Pins, m.pinsN, m.Tasks, m.Look)...)
	}
	lines = append(lines, m.taskFilesLines()...)
	lines = append(lines, m.leftLines()...)
	lines = append(lines, fmt.Sprintf("In two commits by Zonewiki: the folders moved as they are, with format %d written into %s, then the links re-pointed.",
		store.SpacesFormat, store.FormatFileName))
	return lines, m.Folders, m.stopped()
}

// folderLines: the dry run's lines of the folders that move, each with
// whose it is then, and what is committed first (uncommittedSaves, of one
// git status without its optional locks): in a user's folder in their
// name, how many files elsewhere as Zonewiki's. The error: git status
// fails (uncommittedNow), as the start stops.
func (wk *Wiki) folderLines(m *spacesMove) ([]string, error) {
	var saves []uncommittedSave
	if !m.resumed && wk.Cfg.GitEnabled {
		files, err := wk.uncommittedNow()
		if err != nil {
			return nil, err
		}
		saves = wk.uncommittedSaves(m, files)
	}
	lines := []string{"The start moves:"}
	for _, f := range m.Folders {
		into := "to"
		if pagefiles.Exists(filepath.Join(wk.Cfg.Data, f.To)) {
			into = "into what is there already in"
		}
		lines = append(lines, fmt.Sprintf("  %s/ %s %s/ (%s)", f.From, into, f.To, wk.whoseMoved(m, f)))
		n := 0
		for _, s := range saves {
			if s.user != "" && s.user == f.User && (s.dir == f.From || s.dir == f.To) {
				n += len(s.files)
			}
		}
		if n > 0 {
			lines = append(lines, fmt.Sprintf("    first committing, in %s's name, the %d files there that aren't committed yet", f.User, n))
		}
	}
	if i := slices.IndexFunc(saves, func(s uncommittedSave) bool { return s.user == "" }); i >= 0 {
		files := fmt.Sprintf("the %d files elsewhere that aren't", len(saves[i].files))
		if len(saves[i].files) == 1 {
			files = "the 1 file elsewhere that isn't"
		}
		lines = append(lines, "  first committing, as Zonewiki's, in a commit of its own, "+files+" committed yet and that the move would commit "+
			"(changed outside Zonewiki: a page or a task file edited by hand)")
	}
	return lines, nil
}

// whoseMoved: whose f's folder is after the move, in the dry run's and the
// log's words.
func (wk *Wiki) whoseMoved(m *spacesMove, f folderMove) string {
	s := wk.Settings()
	switch g := strings.TrimPrefix(f.From, place.FormerGroupsFolder()+"/"); {
	case f.User != "" && s.Users[f.User] != nil:
		return f.User + "'s"
	case f.User != "":
		return "no such user: seen by no one until a user named " + f.User + " is added"
	case !slices.Contains(access.KnownGroups(s), g) && pagefiles.Exists(wk.StatePath(people.SpaceFilesDir, g)):
		return "no such group, and " + people.SpaceFileName(g) + " is there: the start stops until it is removed or the group added"
	case slices.Contains(m.filesKept, g):
		return "the space " + g + "'s, whom " + people.SpaceFileName(g) + " takes in, kept as it is"
	case slices.Contains(access.KnownGroups(s), g):
		var owners []string
		for _, w := range m.Spaces[g] {
			if o, ok := strings.CutSuffix(w, ":owns"); ok {
				owners = append(owners, o)
			}
		}
		if len(owners) == 0 {
			return "the group " + g + "'s, whoever is in it; no owner: an admin's to hand on"
		}
		return "the group " + g + "'s, whoever is in it, and its owners " + strings.Join(owners, ", ") + ", who manage it"
	default:
		return "no such group: no space's file is written for it, so it is seen by no one until an admin says who is in it"
	}
}

// spacesPagesLines: the dry run's lines of the pages whose links the move
// re-points, the first ones named, and of what follows in tasks and .zone/.
func (wk *Wiki) spacesPagesLines(m *spacesMove) []string {
	var lines []string
	if n := len(m.Pages); n > 0 {
		names := tasksyntax.SortedKeys(m.Pages)
		if n > 10 {
			names = append(names[:10], fmt.Sprintf("and %d more", n-10))
		}
		lines = append(lines, fmt.Sprintf("It re-points the links (to the pages and the files that move) on %d pages: %s.", n, strings.Join(names, ", ")))
	}
	return append(lines, "It re-points them in the tasks that link there, and moves along what .zone/ keeps by a page's path "+
		"(what each user watches and was told of, a text left in a conflict; noshare's folders are said in spaces/ too); "+
		"the groups' old search index files are removed.")
}

// taskFilesLines: the dry run's lines of the tasks' files that go to
// their tasks' spaces, counted by the space, and of those that stay
// (filesLeft).
func (m *spacesMove) taskFilesLines() []string {
	var lines []string
	if len(m.TaskFiles) > 0 {
		by := map[string]int{}
		for _, to := range m.TaskFiles {
			by[to]++
		}
		var each []string
		for _, to := range tasksyntax.SortedKeys(by) {
			each = append(each, fmt.Sprintf("%s/%s/ (%d)", to, place.TaskFilesDir, by[to]))
		}
		lines = append(lines, fmt.Sprintf("It moves the files of %d tasks from %s/ to their tasks' spaces: %s.", len(m.TaskFiles), place.TaskFilesDir,
			strings.Join(each, ", ")))
	}
	if m.filesLeft > 0 {
		lines = append(lines, fmt.Sprintf("It leaves where they are, seen by no one, %d folders in %s/ that are no task's (a task deleted for good, "+
			"or a new one never saved).", m.filesLeft, place.TaskFilesDir))
	}
	return lines
}

// leftLines: the dry run's lines of what the start leaves where it is.
func (m *spacesMove) leftLines() []string {
	var lines []string
	if len(m.left) > 0 {
		lines = append(lines, "It leaves where they are, seen by no one (no user's or group's folder can be named so, or a link): "+strings.Join(m.left, ", "))
	}
	if len(m.stays) > 0 {
		lines = append(lines, "NOT MOVED: it leaves where they are, seen by no one, as the wiki has no "+store.FormatFileName+", its spaces/ holds pages "+
			"already and it takes it for one kept in spaces/, where from now on "+strings.Join(m.becomes, ", ")+": "+strings.Join(m.stays, ", ")+
			". "+notMovedHow())
	}
	return lines
}
