// The move into spaces/ (The move into spaces/ in docs/spec/deployment.md):
// before spaces/, a user's pages were kept in private/<user>/ and a group's
// in groups/<group>/. A start of a wiki with users in that layout moves
// each such folder to its place in spaces/ (spaces/~<user>/,
// spaces/<group>/) with all that is in it, re-points the links to its
// pages as a rename does and the links to its files, follows it with what
// .zone/ keeps by a page's path, and commits it all in one commit by
// Zonewiki, which holds the new format (spacessteps.go). What a user had
// uncommitted in their folder is committed first, in their name.
//
// Which wiki is in that layout is planSpacesMove's rule, by the format on
// disk: one in format 2 never is, unless its first users came while
// Zonewiki ran and the move was marked as due (usersCame, which writes
// format 2 at once, so nothing is written under spaces/ with users while
// the disk says an earlier format); one in format 1 with users is an
// earlier Zonewiki's; one without .zone-format is one when its spaces/
// holds nothing. Before the first folder moves, a journal in .zone/
// (spacesJournal) holds the folders and the pages' texts before and
// after, and .zone-format says 2 on disk, so a start stopped anywhere goes
// on from there to the same commit and no earlier Zonewiki serves what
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
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
)

// spacesFormat: the format in which, with users, a user's and a group's
// pages are in spaces/ (WikiFormat): the move into spaces/ writes it.
const spacesFormat = 2

// spacesMove: what the move into spaces/ does, as the journal keeps it: the
// folders it moves, each page's text after the move where it changes (by
// its path after the move) and a hash of the text it had (Before), and the
// pages found changed since the move began, kept as they are (Kept). And,
// worked out each time: what it leaves where it is (left: what no user's
// or group's folder can be; stays: what a wiki taken for one in the layout
// of spaces/ has there), why it won't move anything (stops), whether a
// start stopped half-way left it (resumed).
type spacesMove struct {
	Folders []folderMove      `json:"folders"`
	Pages   map[string]string `json:"pages"`
	Before  map[string]string `json:"before"`
	Kept    []string          `json:"kept,omitempty"`
	left    []string
	stays   []string
	stops   []string
	resumed bool
	byFrom  map[string]folderMove
}

// folderMove: a user's or a group's folder, where it was (From,
// "private/alice") and its place in spaces/ (To, "spaces/~alice"); User:
// the name of a user's folder, "" for a group's.
type folderMove struct {
	From string `json:"from"`
	To   string `json:"to"`
	User string `json:"user,omitempty"`
}

// spacesDueMark: what the mark of a move due says: what lay in spaces/ when
// the first users came (Own, by path), which is the wiki's own, as in an
// earlier Zonewiki's wiki all of spaces/ is.
type spacesDueMark struct {
	Own []string `json:"own,omitempty"`
}

// spacesJournal: the file in .zone/ that holds what a move into spaces/
// that has begun does (spacesMove), until its commit is there.
func (wk *Wiki) spacesJournal() string { return wk.StatePath("spaces-move.json") }

// spacesDue: the mark in .zone/ that the move is due in a wiki in format 2:
// its first users came with a change of the settings while private/ or
// groups/ held folders to move (usersCame), or the host asks for the move
// (an empty file). The next start moves them, into what the users put in
// spaces/ meanwhile too.
func (wk *Wiki) spacesDue() string { return wk.StatePath(spacesDueName) }

// readSpacesDue: the mark, and whether there is one; one that can't be
// read is one that names nothing as the wiki's own.
func (wk *Wiki) readSpacesDue() (spacesDueMark, bool) {
	var mark spacesDueMark
	b, err := os.ReadFile(wk.spacesDue())
	if err != nil {
		return mark, false
	}
	_ = json.Unmarshal(b, &mark)
	return mark, true
}

// reservedSpaceName: a name the move into spaces/ won't give a group's
// folder there: private (the route /private opens one's own place, and a
// group's page there would read as one's own), everyone (the shared place,
// noGroupsName), main and admins (names Zonewiki keeps for itself in
// spaces/).
func reservedSpaceName(name string) bool {
	switch name {
	case FormerUsersFolder(), noGroupsName, "main", "admins":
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
// the next start goes on.
func (wk *Wiki) MoveToSpaces(format int) (int, error) {
	journaled := Exists(wk.spacesJournal())
	_, due := wk.readSpacesDue()
	switch {
	case journaled && wk.Settings().Users == nil:
		return format, wk.halfMovedWithoutUsers()
	case !journaled && wk.Settings().Users == nil:
		return format, nil
	case !journaled && !due && format >= spacesFormat:
		return format, nil
	}
	m, err := wk.planSpacesMove(wk.Settings(), format)
	if err != nil {
		return format, err
	}
	if err := m.stopped(); err != nil {
		return format, err
	}
	if !m.resumed && len(m.Folders) == 0 {
		m.logStays()
		_ = os.Remove(wk.spacesDue())
		return wk.noteSpacesFormat(format)
	}
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	if m.resumed && wk.spacesCommitted(m) {
		return spacesFormat, wk.finishSpacesMove(m) // killed after its commit: what changed since is no part of it
	}
	if !m.resumed {
		if err := m.newTexts(wk); err != nil {
			return format, fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: a page can't be read (%v); nothing is changed", err)
		}
		if err := wk.saveFormerDrafts(m); err != nil {
			return format, err
		}
		if err := wk.writeSpacesJournal(m); err != nil {
			return format, fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: %s can't be written (%v); "+
				"nothing is moved", wk.spacesJournal(), err)
		}
	}
	for _, step := range wk.spacesSteps(m) {
		if err := step(); err != nil {
			return format, err
		}
	}
	return spacesFormat, nil
}

// noteSpacesFormat: a wiki with users and nothing to move into spaces/ is
// noted as spacesFormat, in a commit of its own, and noshare's folders in
// private/ and groups/ are said in spaces/ too (noshareToSpaces).
func (wk *Wiki) noteSpacesFormat(format int) (int, error) {
	if format < spacesFormat {
		path, err := wk.writeWikiFormat(spacesFormat)
		if err != nil {
			Logf("%s couldn't be written (the next start tries again): %v", FormatFileName, err)
			return format, nil
		}
		_ = wk.GitCommit("", "Note the format of the wiki's files", path)
	}
	wk.noshareToSpaces()
	return spacesFormat, nil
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
//   - with the mark of a move due (spacesDue: format 2 since its first
//     users came while Zonewiki ran): moved into spaces/ as it is, a
//     place's folder there taking in the old one's files where no path is
//     in both; what lay in spaces/ before the users came (the mark's Own)
//     and what in spaces/ is no place's folder is the wiki's own and stops it;
//   - in format 2 without the mark: never (MoveToSpaces asks no plan);
//   - in format 1: an earlier Zonewiki's wiki, as this one writes 2 for
//     every wiki with users: moved, and all that lies in spaces/ is the
//     wiki's own and stops it; but a spaces/ that holds a user's folder
//     (~<name>, which no earlier Zonewiki made) is the layout of spaces/
//     already, and what is in private/ and groups/ stays (stays);
//   - without .zone-format: moved when spaces/ holds nothing (a wiki from
//     before the format file), else taken for one in the layout of spaces/
//     (stays), which the log says loudly, with how to have them moved.
//
// An empty folder is nothing to move. An error for a journal that can't be
// read.
func (wk *Wiki) planSpacesMove(s *Settings, format int) (*spacesMove, error) {
	m, err := wk.readSpacesJournal()
	if err != nil || m != nil {
		return m, err
	}
	m = &spacesMove{Pages: map[string]string{}, Before: map[string]string{}}
	found := m.topVariants(wk)
	found = append(found, m.scanFormer(wk, FormerUsersFolder(), true)...)
	found = append(found, m.scanFormer(wk, FormerGroupsFolder(), false)...)
	if len(found) == 0 {
		return m, nil
	}
	entries, userFolder := wk.spacesEntries()
	mark, due := wk.readSpacesDue()
	switch {
	case due:
		for _, e := range entries {
			if slices.Contains(mark.Own, e) || !placeShaped(e) {
				m.stops = append(m.stops, ownStop(e))
			}
		}
	case len(entries) == 0:
	case format == 0 || userFolder:
		m.stays, m.Folders, m.stops = found, nil, nil
		return m, nil
	default:
		for _, e := range entries {
			m.stops = append(m.stops, ownStop(e))
		}
	}
	m.pageStops(wk)
	m.groupStops(s)
	m.collisionStops(wk)
	return m, nil
}

// ownStop: what a start says of e, something of the wiki's own in spaces/.
func ownStop(e string) string {
	return fmt.Sprintf("%s is the wiki's own, and with users spaces/ holds the users' and the groups' folders: move it out of spaces/ "+
		"(a shared folder there would be a group's of that name, or no one's)", e)
}

// spacesEntries: what lies in the wiki's spaces/ (in any case), by path
// (spaces/x.md, spaces/vienna; a spaces that is a file itself), and
// whether a user's folder is among it (~<name>).
func (wk *Wiki) spacesEntries() (entries []string, userFolder bool) {
	tops, _ := os.ReadDir(wk.Cfg.Data)
	for _, top := range tops {
		dir := filepath.Join(wk.Cfg.Data, top.Name())
		if !strings.EqualFold(top.Name(), TopNamesKept()[0]) || emptyFolder(dir) {
			continue
		}
		if !top.IsDir() {
			entries = append(entries, top.Name())
			continue
		}
		inside, _ := os.ReadDir(dir)
		for _, e := range inside {
			if emptyFolder(filepath.Join(dir, e.Name())) {
				continue
			}
			entries = append(entries, top.Name()+"/"+e.Name())
			if user, mine := strings.CutPrefix(e.Name(), "~"); mine && e.IsDir() && UserNameRE.MatchString(user) {
				userFolder = true
			}
		}
	}
	return entries, userFolder
}

// placeShaped: e (spaces/<name>) is a folder's path a user's or a group's
// folder can have.
func placeShaped(e string) bool {
	_, name, _ := strings.Cut(e, "/")
	user, mine := strings.CutPrefix(name, "~")
	return mine && UserNameRE.MatchString(user) || !mine && GroupNameRE.MatchString(name)
}

// topVariants: private/ or groups/ spelled in another case at the wiki's
// top (Private/), which the move would leave, and stops it; found is
// what it names. A file named private or groups, or a link of such a name
// (never followed), is left where it is.
func (m *spacesMove) topVariants(wk *Wiki) (found []string) {
	kept := TopNamesKept()[1:] // private, groups
	entries, _ := os.ReadDir(wk.Cfg.Data)
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		switch {
		case !slices.Contains(kept, low):
		case !e.IsDir():
			m.left = append(m.left, name)
		case name != low && !emptyFolder(filepath.Join(wk.Cfg.Data, name)):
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
		if page, isPage := strings.CutSuffix(strings.ToLower(name), ".md"); isPage && slices.Contains(TopNamesKept(), page) {
			m.stops = append(m.stops, fmt.Sprintf("the page %s would be seen by no one, as with users %s is a name no page outside "+
				"a user's or a group's folder has: rename the page", name, page))
		}
	}
}

// groupStops: a group of the settings s whose name spaces/ keeps
// (reservedSpaceName) stops the move.
func (m *spacesMove) groupStops(s *Settings) {
	for _, g := range KnownGroups(s) {
		if reservedSpaceName(g) {
			m.stops = append(m.stops, fmt.Sprintf("the group %s has a name spaces/ keeps for itself (%s, %s, main, admins): "+
				"rename the group (Groups) or take it out of %s", g, FormerUsersFolder(), noGroupsName, ConfigName()))
		}
	}
}

// collisionStops: a folder that moves into a place's folder in spaces/
// that is there already, where a path is in both (or both have task
// files), stops the move, naming the paths and what to do.
func (m *spacesMove) collisionStops(wk *Wiki) {
	for _, f := range m.Folders {
		both := wk.collisions(f, true)
		if len(both) == 0 {
			continue
		}
		if both[0] == taskfiles.DirName+"/" {
			m.stops = append(m.stops, tasksBothStop(f))
			both = both[1:]
		}
		if len(both) > 0 {
			m.stops = append(m.stops, fmt.Sprintf("%s/ and %s/ both hold %s: put what is in one into the other by hand", f.From, f.To, namesOr(both, 5)))
		}
	}
}

// tasksBothStop: what a start says when f's old folder and its place in
// spaces/ both hold task files, which Zonewiki doesn't merge.
func tasksBothStop(f folderMove) string {
	return fmt.Sprintf("%s/_tasks/ and %s/_tasks/ both hold tasks, which Zonewiki doesn't merge: those in %s/ were made since the users "+
		"came, so they are the newer and likely the fewer. Choose a side: move %s/_tasks/ out of the wiki (mv %s/_tasks ../tasks-made-since), "+
		"start Zonewiki, which moves the older ones in, and make the newer ones again in the app from the file set aside (tasks.json is "+
		"readable JSON); or set %s/_tasks/ aside instead, which leaves the older ones out of the app the same way. Either way the "+
		"history keeps both", f.From, f.To, f.To, f.To, f.To, f.From)
}

// scanFormer: the folders in dir (private, users true; or groups) that the
// move takes into spaces/: each one a user's or a group's name, as
// Zonewiki spells it (lowercase); one spelled in another case, or of a
// group's name spaces/ keeps, stops the move; found is all of these. A
// file, a link (never followed, nor dir itself when it is one), and a
// folder no user or group can be named as stay where they are; an empty
// folder is nothing to move.
func (m *spacesMove) scanFormer(wk *Wiki, dir string, users bool) (found []string) {
	if st, err := os.Lstat(filepath.Join(wk.Cfg.Data, dir)); err != nil || !st.IsDir() {
		return nil // none, or a file or a link topVariants leaves
	}
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, dir))
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		where := FormerFolder(dir, name)
		named := users && UserNameRE.MatchString(low) || !users && GroupNameRE.MatchString(low)
		to, user := GroupFolder(name), ""
		if users {
			to, user = UserFolder(name), name
		}
		switch {
		case !e.IsDir() || !named:
			m.left = append(m.left, where)
			continue
		case emptyFolder(filepath.Join(wk.Cfg.Data, where)):
			continue
		case name != low:
			m.stops = append(m.stops, fmt.Sprintf("%s/ is spelled in another case than Zonewiki spells a folder's name: rename it to %s/", where, FormerFolder(dir, low)))
		case !users && reservedSpaceName(name):
			m.stops = append(m.stops, fmt.Sprintf("%s/ would be the folder of a group named %s, a name spaces/ keeps for itself: rename the folder", where, name))
		default:
			m.Folders = append(m.Folders, folderMove{From: where, To: to, User: user})
		}
		found = append(found, where+"/")
	}
	return found
}

// logStays: the log names, loudly, what stays in private/ and groups/ of a
// wiki taken for one in the layout of spaces/, no one's there, and how to
// have it moved.
func (m *spacesMove) logStays() {
	if len(m.stays) > 0 {
		Logf("NOT MOVED: %s stay where they are, seen by no one, as this wiki's spaces/ holds pages already and Zonewiki takes it for one "+
			"kept in spaces/. If they are an earlier Zonewiki's users' and groups' pages, stop Zonewiki, create the file %s "+
			"(touch it) and start it again: it moves them into spaces/ then (zonewiki upgrade --dry-run says what that does)",
			strings.Join(m.stays, ", "), filepath.Join(StateDirName, spacesDueName))
	}
}

// spacesDueName: the mark's name in .zone/ (spacesDue), for what tells the
// host to make it.
const spacesDueName = "spaces-move-due"

// readSpacesJournal: the move a start began and whose commit isn't there
// yet, nil when none did. An error for a journal that can't be read, or
// names what no move into spaces/ does.
func (wk *Wiki) readSpacesJournal() (*spacesMove, error) {
	b, err := os.ReadFile(wk.spacesJournal())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	m := &spacesMove{}
	if err == nil {
		err = json.Unmarshal(b, m)
	}
	for _, f := range m.Folders {
		named := (InUserFolder(f.To) || InGroupFolder(f.To)) && strings.Count(f.To, "/") == 1 && filepath.IsLocal(f.From)
		if err == nil && !named {
			err = fmt.Errorf("it moves %q to %q", f.From, f.To)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s, what a start that moved private/ and groups/ into spaces/ began, can't be read (%v). Remove nothing "+
			"else, and use no git clean or reset: what moved is only on disk. Put each folder of spaces/ that git status shows as new back "+
			"into private/ or groups/ by hand (spaces/~alice is private/alice, spaces/dev is groups/dev), take back the pages it shows "+
			"as changed (git checkout -- PAGE), then remove the file and start again", wk.spacesJournal(), err)
	}
	if m.Pages == nil {
		m.Pages = map[string]string{}
	}
	if m.Before == nil {
		m.Before = map[string]string{}
	}
	m.resumed = true
	return m, nil
}

// writeSpacesJournal writes what the move does into .zone/, readable by
// Zonewiki's user alone (it holds private pages' text).
func (wk *Wiki) writeSpacesJournal(m *spacesMove) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(wk.spacesJournal()), 0o700); err != nil {
		return err
	}
	return atomicfile.WriteOwnerOnly(wk.spacesJournal(), string(b))
}

// usersCame: a change of the settings brings a wiki without users its
// first ones (old names none, s some), in a format before spacesFormat.
// What a start would do is looked at before s is in effect, and the wiki
// is noted as format 2 at once, whatever it finds: with users in effect,
// nothing is written under spaces/ while the disk says an earlier format.
// With folders to move (or what stops it) the move is marked as due, the
// mark naming what lies in spaces/ now as the wiki's own, and the log says
// that the next start moves private/ and groups/ (or won't, and why); until
// then what is in them is no one's, as all of it is with users.
func (wk *Wiki) usersCame(old, s *Settings) {
	if old == nil || old.Users != nil || s.Users == nil {
		return
	}
	format, err := wk.readWikiFormat()
	if err != nil || format >= spacesFormat {
		return
	}
	m, err := wk.planSpacesMove(s, format)
	switch {
	case err != nil:
		Logf("this wiki has users now, and a move of private/ and groups/ into spaces/ that a start began can't go on: %v", err)
	case m.resumed || len(m.Folders) > 0 || len(m.stops) > 0:
		entries, _ := wk.spacesEntries()
		b, _ := json.Marshal(spacesDueMark{Own: entries})
		if err := atomicfile.WriteOwnerOnly(wk.spacesDue(), string(b)); err != nil {
			Logf("%s can't be written: %v", wk.spacesDue(), err)
		}
		if m.stopped() != nil {
			Logf("this wiki has users now, and Zonewiki won't start again until what is named is renamed: %v", m.stopped())
		} else {
			Logf("this wiki has users now: what is in private/ and groups/ is seen by no one until Zonewiki's next start moves " +
				"it into spaces/ (zonewiki upgrade --dry-run says what it moves)")
		}
	default:
		m.logStays()
	}
	_, _ = wk.noteSpacesFormat(format)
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
// (StartSettings).
func (wk *Wiki) SpacesMoveDryRun() (lines []string, stop error) {
	format, err := wk.checkWikiFormat()
	if err != nil {
		return nil, err
	}
	journaled := Exists(wk.spacesJournal())
	_, due := wk.readSpacesDue()
	switch {
	case journaled && wk.Settings().Users == nil:
		return nil, wk.halfMovedWithoutUsers()
	case !journaled && wk.Settings().Users == nil:
		return []string{"The wiki has no users: nothing moves. The start after its first user is added moves private/ and groups/ " +
			"into spaces/ (The move into spaces/ in docs/spec/deployment.md)."}, nil
	case !journaled && !due && format >= spacesFormat:
		return []string{fmt.Sprintf("The wiki's files are in format %d: nothing moves; what lies in private/ and groups/ is seen by no one.", format)}, nil
	}
	m, err := wk.planSpacesMove(wk.Settings(), format)
	if err != nil {
		return nil, err
	}
	if !m.resumed && len(m.Folders) == 0 && len(m.stops) == 0 {
		lines = []string{fmt.Sprintf("Nothing to move: the start notes format %d (%s), in a commit of its own if it isn't.", spacesFormat, FormatFileName)}
		return append(lines, m.leftLines()...), nil
	}
	if m.resumed {
		lines = append(lines, "A start that moved them stopped half-way: the next start goes on from there, and commits it all.")
	} else if err := m.newTexts(wk); err != nil {
		return nil, err
	}
	lines = append(lines, wk.folderLines(m)...)
	lines = append(lines, wk.spacesPagesLines(m)...)
	lines = append(lines, m.leftLines()...)
	lines = append(lines, fmt.Sprintf("All in one commit by Zonewiki, which writes format %d into %s.", spacesFormat, FormatFileName))
	return lines, m.stopped()
}

// folderLines: the dry run's lines of the folders that move, each with
// whose it is then, and what is committed first.
func (wk *Wiki) folderLines(m *spacesMove) []string {
	lines := []string{"The start moves:"}
	for _, f := range m.Folders {
		into := "to"
		if Exists(filepath.Join(wk.Cfg.Data, f.To)) {
			into = "into what is there already in"
		}
		lines = append(lines, fmt.Sprintf("  %s/ %s %s/ (%s)", f.From, into, f.To, wk.whoseMoved(f)))
		if f.User != "" && wk.Settings().Users[f.User] != nil && !m.resumed {
			n := 0
			for _, dir := range []string{f.From, f.To} {
				r := wk.RunGit("--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all", "--", dir)
				n += strings.Count(r.Stdout, "\x00")
			}
			if n > 0 {
				lines = append(lines, fmt.Sprintf("    first committing, in %s's name, the %d files there that aren't committed yet", f.User, n))
			}
		}
	}
	return lines
}

// whoseMoved: whose f's folder is after the move, in the dry run's and the
// log's words.
func (wk *Wiki) whoseMoved(f folderMove) string {
	s := wk.Settings()
	switch g := strings.TrimPrefix(f.From, FormerGroupsFolder()+"/"); {
	case f.User != "" && s.Users[f.User] != nil:
		return f.User + "'s"
	case f.User != "":
		return "no such user: seen by no one until a user named " + f.User + " is added"
	case slices.Contains(KnownGroups(s), g):
		return "the group " + g + "'s, whoever is in it"
	default:
		return "no such group: seen by no one until a group named " + g + " is made"
	}
}

// spacesPagesLines: the dry run's lines of the pages whose links the move
// re-points, the first ones named, and of what follows in tasks and .zone/.
func (wk *Wiki) spacesPagesLines(m *spacesMove) []string {
	var lines []string
	if n := len(m.Pages); n > 0 {
		names := SortedKeys(m.Pages)
		if n > 10 {
			names = append(names[:10], fmt.Sprintf("and %d more", n-10))
		}
		lines = append(lines, fmt.Sprintf("It re-points the links (to the pages and the files that move) on %d pages: %s.", n, strings.Join(names, ", ")))
	}
	return append(lines, "It re-points them in the tasks that link there, and moves along what .zone/ keeps by a page's path "+
		"(what each user watches and was told of, a text left in a conflict; noshare's folders are said in spaces/ too); "+
		"the groups' old search index files are removed.")
}

// leftLines: the dry run's lines of what the start leaves where it is.
func (m *spacesMove) leftLines() []string {
	var lines []string
	if len(m.left) > 0 {
		lines = append(lines, "It leaves where they are, seen by no one (no user's or group's folder can be named so, or a link): "+strings.Join(m.left, ", "))
	}
	if len(m.stays) > 0 {
		lines = append(lines, "NOT MOVED: it leaves where they are, seen by no one, as the wiki's spaces/ holds pages already and it takes it for one "+
			"kept in spaces/: "+strings.Join(m.stays, ", ")+". If they are an earlier Zonewiki's users' and groups' pages, create the file "+
			filepath.Join(StateDirName, spacesDueName)+" before the start, and it moves them.")
	}
	return lines
}
