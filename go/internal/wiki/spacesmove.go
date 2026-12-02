// The move into spaces/ (The move into spaces/ in docs/spec/deployment.md):
// before spaces/, a user's pages were kept in private/<user>/ and a group's
// in groups/<group>/. The first start of a wiki with users whose format is
// older than spacesFormat moves each such folder to its place in spaces/
// (spaces/~<user>/, spaces/<group>/) with all that is in it, re-points
// the links to its pages as a rename does (RebaseLinks on the pages,
// rewriteLinksSeenBy in the tasks) and the links to its uploads, follows
// it with what .zone/ keeps by a page's path (watches, drafts left in a
// conflict, noshare's folders, the groups' old index), and commits it all
// in one commit by Zonewiki, which writes the new format. What a user had
// uncommitted in their folder is committed first, in their name.
//
// Before the first folder moves, a journal in .zone/ (spacesJournal) holds
// the folders and the pages' new texts, so a start stopped half-way goes
// on from there to the same commit. What would make the move wrong (a
// spaces/ of the wiki's own, a page named so at the top, a group's name
// spaces/ keeps, a name in another case) stops the start with what to
// rename, before anything is changed; zonewiki upgrade --dry-run says it
// all beforehand (SpacesMoveDryRun). Without users nothing moves: the
// wiki is noted as the first format, and the start that finds its first
// users moves its folders then (MoveToSpaces), or a change of the settings
// that brings them, when there is nothing to move (usersCame).

package wiki

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
)

// spacesFormat: the format in which, with users, a user's and a group's
// pages are in spaces/ (WikiFormat): the move into spaces/ writes it.
const spacesFormat = 2

// spacesMove: what the move into spaces/ does: the folders it moves, the
// pages whose text changes (by their path after the move, with that text)
// and the task files whose links it re-pointed (once it has), as the
// journal keeps them; and, worked out each time, what it leaves where it
// is (no one's), why it won't move anything (stops), and whether a start
// stopped half-way left it (resumed).
type spacesMove struct {
	Folders []folderMove      `json:"folders"`
	Pages   map[string]string `json:"pages"`
	Tasks   []string          `json:"tasks,omitempty"`
	left    []string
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

// spacesJournal: the file in .zone/ that holds what a move into spaces/
// that has begun does (spacesMove), until its commit is made.
func (wk *Wiki) spacesJournal() string { return wk.StatePath("spaces-move.json") }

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

// MoveToSpaces: at start, a wiki with users in a format before
// spacesFormat has its users' and groups' folders moved into spaces/ (the
// file's comment), and the format it is in then is returned. Nothing to
// do without users or in that format already; with nothing to move the
// format is only noted. An error stops the start: what to rename, or what
// went wrong and that the next start goes on from there.
func (wk *Wiki) MoveToSpaces(format int) (int, error) {
	journal := wk.spacesJournal()
	switch {
	case format >= spacesFormat:
		_ = os.Remove(journal) // its commit is made
		return format, nil
	case wk.Settings().Users == nil && Exists(journal):
		return format, fmt.Errorf("a start that moved private/ and groups/ into spaces/ stopped half-way (%s says what it "+
			"moves), and the settings file names no users now. Start Zonewiki with the users the wiki had, and it finishes the move", journal)
	case wk.Settings().Users == nil:
		return format, nil
	}
	m, err := wk.planSpacesMove(wk.Settings(), format)
	if err != nil {
		return format, err
	}
	if err := m.stopped(); err != nil {
		return format, err
	}
	if len(m.Folders) == 0 {
		return wk.noteSpacesFormat(format)
	}
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	if !m.resumed {
		if err := wk.saveFormerDrafts(m); err != nil {
			return format, err
		}
		if err := m.newTexts(wk); err != nil {
			return format, fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: a page can't be read (%v); nothing is changed", err)
		}
		if err := wk.writeSpacesJournal(m); err != nil {
			return format, fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: %s can't be written (%v); nothing is changed", journal, err)
		}
	}
	return wk.moveIntoSpaces(m, format)
}

// noteSpacesFormat: a wiki with users and nothing to move into spaces/ (a
// new one, or one whose users came while it had no such folders) is
// noted as spacesFormat, in a commit of its own.
func (wk *Wiki) noteSpacesFormat(format int) (int, error) {
	path, err := wk.writeWikiFormat(spacesFormat)
	if err != nil {
		Logf("%s couldn't be written (the next start tries again): %v", FormatFileName, err)
		return format, nil
	}
	_ = wk.GitCommit("", "Note the format of the wiki's files", path)
	return spacesFormat, nil
}

// moveIntoSpaces does the move m plans, from where a start stopped if one
// did: the folders renamed, the pages' new texts written, the tasks' links
// re-pointed, .zone/ followed, and the commit with the format in it. The
// journal goes once the commit is made.
func (wk *Wiki) moveIntoSpaces(m *spacesMove, format int) (int, error) {
	paths, err := wk.renameFormerFolders(m)
	if err != nil {
		return format, err
	}
	written, err := wk.writeSpacesPages(m)
	if err != nil {
		return format, err
	}
	paths = append(paths, written...)
	paths = append(paths, wk.tasksToSpaces(m, m.moves(wk))...)
	wk.watchesToSpaces(m)
	wk.draftsToSpaces(m)
	wk.indexesToSpaces(m)
	wk.noshareToSpaces(m)
	formatPath, err := wk.writeWikiFormat(spacesFormat)
	if err == nil {
		err = wk.gitCommitQuiet("", "Move the users' and the groups' folders into spaces/", append(paths, formatPath)...)
	}
	if err != nil {
		wk.formatBack(format)
		return format, fmt.Errorf("the users' and groups' folders are moved from private/ and groups/ into spaces/, but the move can't be committed (%v). "+
			"Make git commit again (a stale .git/index.lock, a full disk) and start Zonewiki: it commits the move then (%s says what it moves)", err, wk.spacesJournal())
	}
	_ = os.Remove(wk.spacesJournal())
	for _, f := range m.Folders {
		Logf("moved %s/ to %s/", f.From, f.To)
	}
	for _, l := range m.left {
		Logf("left %s where it is, seen by no one: no user's or group's folder can be named so", l)
	}
	wk.forgetUsage()
	return spacesFormat, nil
}

// formatBack writes back the format the wiki was in (none: the file goes),
// after a move whose commit failed: so the next start goes on with it.
func (wk *Wiki) formatBack(format int) {
	if format == 0 {
		_ = os.Remove(wk.formatPath())
		return
	}
	_, _ = wk.writeWikiFormat(format)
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

// planSpacesMove: what the move into spaces/ does with the settings s in
// a wiki of format: the journal's folders and texts when a start stopped
// half-way (resumed), else the folders found in private/ and groups/, with
// what would stop it and what it leaves. A wiki in the layout of spaces/
// already is left as it is, whatever lies in private/ and groups/ beside
// it (no one's there): one with nothing in those folders the move could
// take, and one without .zone-format whose spaces/ holds something (an
// earlier Zonewiki, which served wikis without the file, never made
// spaces/). An error for a journal that can't be read.
func (wk *Wiki) planSpacesMove(s *Settings, format int) (*spacesMove, error) {
	m, err := wk.readSpacesJournal()
	if err != nil {
		return nil, err
	}
	if m != nil {
		m.resumed = true
		for _, f := range m.Folders {
			if Exists(filepath.Join(wk.Cfg.Data, f.From)) && Exists(filepath.Join(wk.Cfg.Data, f.To)) {
				m.stops = append(m.stops, fmt.Sprintf("%s/ is there and so is %s/, where it was being moved: put what is in one into the other by hand", f.From, f.To))
			}
		}
		m.groupStops(s)
		return m, nil
	}
	m = &spacesMove{Pages: map[string]string{}}
	m.topVariants(wk)
	m.scanFormer(wk, FormerUsersFolder(), true)
	m.scanFormer(wk, FormerGroupsFolder(), false)
	switch {
	case len(m.Folders) == 0 && len(m.stops) == 0:
	case format == 0 && spacesHolds(wk):
		m.Folders, m.stops, m.left = nil, nil, nil
	default:
		m.layoutStops(wk)
		m.groupStops(s)
	}
	return m, nil
}

// spacesHolds: the wiki has a folder spaces (in any case) with something
// in it.
func spacesHolds(wk *Wiki) bool {
	entries, _ := os.ReadDir(wk.Cfg.Data)
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return strings.EqualFold(e.Name(), TopNamesKept()[0]) && !emptyFolder(filepath.Join(wk.Cfg.Data, e.Name()))
	})
}

// topVariants: private/ or groups/ spelled in another case at the wiki's
// top (Private/), which the move would leave and stops it; a file named
// private or groups is left where it is.
func (m *spacesMove) topVariants(wk *Wiki) {
	kept := TopNamesKept()[1:] // private, groups
	entries, _ := os.ReadDir(wk.Cfg.Data)
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		switch {
		case slices.Contains(kept, low) && name != low:
			m.stops = append(m.stops, fmt.Sprintf("%s is %s in another case: rename it to %s", name, low, low))
		case slices.Contains(kept, low) && !e.IsDir():
			m.left = append(m.left, name)
		}
	}
}

// layoutStops: what at the wiki's top stops a move that has folders to
// take: a folder spaces of the wiki's own with something in it (the move
// would put the folders among what isn't theirs), a page named spaces,
// private or groups (no one's with users, where it was the wiki's).
func (m *spacesMove) layoutStops(wk *Wiki) {
	kept := TopNamesKept() // spaces first
	entries, _ := os.ReadDir(wk.Cfg.Data)
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		page, isPage := strings.CutSuffix(low, ".md")
		switch {
		case isPage && slices.Contains(kept, page):
			m.stops = append(m.stops, fmt.Sprintf("the page %s would be seen by no one, as with users %s is a name no page outside "+
				"a user's or a group's folder has: rename the page", name, page))
		case low == kept[0] && !emptyFolder(filepath.Join(wk.Cfg.Data, name)):
			m.stops = append(m.stops, fmt.Sprintf("the wiki has a folder %s of its own, and with users %s/ holds the users' and the "+
				"groups' folders: rename it (git mv %s %s-old, or in the browser)", name, kept[0], name, kept[0]))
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

// scanFormer: the folders in dir (private, users true; or groups) that
// move into spaces/: each one a user's or a group's name, as Zonewiki
// spells it (lowercase); one spelled in another case, or of a group's name
// spaces/ keeps, or whose place in spaces/ is taken, stops the move; a file
// and a folder no user or group can be named as stay where they are.
func (m *spacesMove) scanFormer(wk *Wiki, dir string, users bool) {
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
		case name != low:
			m.stops = append(m.stops, fmt.Sprintf("%s/ is spelled in another case than Zonewiki spells a folder's name: rename it to %s/", where, FormerFolder(dir, low)))
		case !users && reservedSpaceName(name):
			m.stops = append(m.stops, fmt.Sprintf("%s/ would be the folder of a group named %s, a name spaces/ keeps for itself: rename the folder", where, name))
		case Exists(filepath.Join(wk.Cfg.Data, to)):
			m.stops = append(m.stops, fmt.Sprintf("%s/ is there already, and so is %s/: put what is in one into the other by hand", to, where))
		default:
			m.Folders = append(m.Folders, folderMove{From: where, To: to, User: user})
		}
	}
}

// moved: where the path p (relative to the wiki, slash-separated; a
// folder's watch key ends in "/") is after the move: under the new folder
// for a path in a folder that moves, false for any other.
func (m *spacesMove) moved(p string) (string, bool) {
	if m.byFrom == nil {
		m.byFrom = map[string]folderMove{}
		for _, f := range m.Folders {
			m.byFrom[f.From] = f
		}
	}
	parts := strings.SplitN(p, "/", 3)
	if len(parts) < 3 {
		return "", false
	}
	f, ok := m.byFrom[parts[0]+"/"+parts[1]]
	if !ok {
		return "", false
	}
	return f.To + "/" + parts[2], true
}

// moves: the pages of the folders that move, from where each was to where
// it goes (still in the old folder) or went (in the new one).
func (m *spacesMove) moves(wk *Wiki) map[string]string {
	byTo := map[string]folderMove{}
	for _, f := range m.Folders {
		byTo[f.To] = f
	}
	out := map[string]string{}
	for _, p := range wk.IterPages() {
		if to, ok := m.moved(p.Slug); ok {
			out[p.Slug] = to
			continue
		}
		if parts := strings.SplitN(p.Slug, "/", 3); len(parts) == 3 {
			if f, ok := byTo[parts[0]+"/"+parts[1]]; ok {
				out[f.From+"/"+parts[2]] = p.Slug
			}
		}
	}
	return out
}

// newTexts: the text each page will have after the move, where it is not
// the text it has: its links re-pointed as a rename's are (RebaseLinks:
// to the pages that move, and a moved page's own from where it will be)
// and its links to the moving folders' uploads too (uploadLinks); by the
// page's path after the move.
func (m *spacesMove) newTexts(wk *Wiki) error {
	moves := m.moves(wk)
	for _, p := range wk.IterPages() {
		to, moved := moves[p.Slug]
		if !moved {
			to = p.Slug
		}
		text, err := ReadText(p.Path)
		if err != nil {
			return err
		}
		if n := m.uploadLinks(wk.RebaseLinks(text, p.Slug, to, moves)); n != text {
			m.Pages[to+".md"] = n
		}
	}
	return nil
}

// uploadLinks: text with its links to an upload of a folder that moves
// ("/private/alice/_assets/f.png", FormerUploadRE) pointed at the folder's
// place in spaces/ ("/spaces/~alice/_assets/f.png"); code is left alone,
// as a rename leaves it.
func (m *spacesMove) uploadLinks(text string) string {
	if !strings.Contains(text, "/_assets/") {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	out := FormerUploadRE.ReplaceAllStringFunc(masked, func(s string) string {
		g := FormerUploadRE.FindStringSubmatch(s)
		if to, ok := m.moved(FormerFolder(g[2], g[3]) + "/_assets/x"); ok {
			return g[1] + "/" + strings.TrimSuffix(to, "x")
		}
		return s
	})
	if out == masked {
		return text
	}
	return mdtext.UnmaskCode(out, stash)
}

// namesFormer: text may link to a folder that moves (any case, as a
// wikilink may be written): what a task's text is looked at for first.
func (m *spacesMove) namesFormer(text string) bool {
	low := strings.ToLower(text)
	return slices.ContainsFunc(m.Folders, func(f folderMove) bool { return strings.Contains(low, f.From+"/") })
}

// readSpacesJournal: the move a start began and didn't commit, nil when
// none did. An error for a journal that can't be read, or names what no
// move into spaces/ does.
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
		return nil, fmt.Errorf("%s, what a start that moved private/ and groups/ into spaces/ began, can't be read (%v). "+
			"Take the wiki back to its last commit (git status says what changed) and remove the file, and the next start moves them again", wk.spacesJournal(), err)
	}
	if m.Pages == nil {
		m.Pages = map[string]string{}
	}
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

// saveFormerDrafts: what a user has uncommitted in their folder (an
// auto-save not committed, a file edited on disk) is committed first, in
// their name, as Zonewiki commits it before another's write
// (CommitOthersDrafts): so the move's commit carries no text of theirs. In
// a group's folder, or a removed user's, it goes with the move, as
// Zonewiki's.
func (wk *Wiki) saveFormerDrafts(m *spacesMove) error {
	for _, f := range m.Folders {
		if f.User == "" || wk.Settings().Users[f.User] == nil {
			continue
		}
		files := wk.GitUncommittedFiles(f.From)
		if len(files) == 0 {
			continue
		}
		msg := CommitMessage(files[0].Filepath)
		if len(files) > 1 {
			msg = "Save " + strconv.Itoa(len(files)) + " files in " + f.From
		}
		paths := make([]string, len(files))
		for i, file := range files {
			paths[i] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(file.Filepath))
		}
		if err := wk.GitCommit(f.User, msg, paths...); err != nil {
			return fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: what %s has uncommitted in %s/ can't be committed first (%v); "+
				"nothing is moved", f.User, f.From, err)
		}
	}
	return nil
}

// renameFormerFolders moves each folder of m that isn't moved yet to its
// place in spaces/, whole, with the task files in it (held, as a task
// write is), and removes private/ and groups/ once they are empty. It
// returns every folder's two paths, for the commit.
func (wk *Wiki) renameFormerFolders(m *spacesMove) ([]string, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
	defer wk.TaskFiles.Release()
	var paths []string
	for _, f := range m.Folders {
		from, to := filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To)
		paths = append(paths, from, to)
		if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
			continue // moved by the start that stopped
		}
		err := os.MkdirAll(filepath.Dir(to), 0o777)
		if err == nil {
			err = os.Rename(from, to)
		}
		if err != nil {
			return nil, fmt.Errorf("%s/ can't be moved to %s/ (%v). The folders before it are moved; mend what stops it and start "+
				"Zonewiki again, and it goes on from there (%s says what it moves)", f.From, f.To, err, wk.spacesJournal())
		}
	}
	for _, dir := range []string{FormerUsersFolder(), FormerGroupsFolder()} {
		_ = os.Remove(filepath.Join(wk.Cfg.Data, dir)) // fails when something is left there
	}
	return paths, nil
}

// writeSpacesPages writes each page's new text (newTexts) where it is now,
// unless it has it already (a start that stopped wrote it); returns the
// pages written.
func (wk *Wiki) writeSpacesPages(m *spacesMove) ([]string, error) {
	var written []string
	for _, rel := range SortedKeys(m.Pages) {
		path := wk.SafePath(strings.TrimSuffix(rel, ".md"))
		if path == "" || !Exists(path) {
			continue // no page there now: nothing to re-point
		}
		if text, err := ReadText(path); err == nil && text == m.Pages[rel] {
			written = append(written, path)
			continue
		}
		if err := WriteText(path, m.Pages[rel]); err != nil {
			return nil, fmt.Errorf("the links on %s can't be re-pointed (%v). The folders are moved; mend what stops it and start "+
				"Zonewiki again, and it goes on from there (%s says what it moves)", rel, err, wk.spacesJournal())
		}
		written = append(written, path)
	}
	return written, nil
}

// tasksToSpaces re-points the links in the tasks (titles and notes) to the
// pages that moved (moves) as a rename does (RenamePageRefs,
// rewriteLinksSeenBy), and those to the moved folders' uploads; returns
// the task files that changed, now or in a start that stopped. A file that
// can't be read is said in the log and keeps its links.
func (wk *Wiki) tasksToSpaces(m *spacesMove, moves map[string]string) []string {
	byFolder := map[string][]string{}
	for _, o := range SortedKeys(moves) {
		parts := strings.SplitN(o, "/", 3)
		byFolder[parts[0]+"/"+parts[1]] = append(byFolder[parts[0]+"/"+parts[1]], o)
	}
	files, err := wk.RenamePageRefs(func(owner Owner, text string) string {
		if !m.namesFormer(text) {
			return text
		}
		readers, low := wk.TaskReaders(owner), strings.ToLower(text)
		for _, f := range m.Folders {
			if strings.Contains(low, f.From+"/") {
				for _, o := range byFolder[f.From] {
					text = wk.rewriteLinksSeenBy(text, o, moves[o], "", "", readers)
				}
			}
		}
		return m.uploadLinks(text)
	})
	if err != nil {
		Logf("moving private/ and groups/ into spaces/: the links in a task file can't be re-pointed: %v", err)
	}
	// Kept in the journal: a start after a commit that failed finds them
	// re-pointed already, and commits them all the same.
	for _, f := range files {
		if rel, ok := wk.WikiRel(f); ok && !slices.Contains(m.Tasks, rel) {
			m.Tasks = append(m.Tasks, rel)
		}
	}
	if len(files) > 0 {
		if err := wk.writeSpacesJournal(m); err != nil {
			Logf("moving private/ and groups/ into spaces/: %s can't be written: %v", wk.spacesJournal(), err)
		}
	}
	changed := make([]string, len(m.Tasks))
	for i, rel := range m.Tasks {
		changed[i] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	}
	return changed
}

// watchesToSpaces: every user's watches of what moved, what they have seen
// of it and the mentions on its pages follow it, as a group's folder's do
// when it is renamed (WatchesMoved), each key under its new path.
func (wk *Wiki) watchesToSpaces(m *spacesMove) {
	for _, user := range wk.watchers() {
		wk.changeWatches(user, func(w *Watched) bool {
			changed := moveKeys(w.Watch, m.moved)
			changed = moveKeys(w.Seen, m.moved) || changed
			changed = moveKeys(w.Mentions, m.moved) || changed
			if w.Read != nil {
				changed = moveKeys(w.Read.Mentions, m.moved) || changed
				changed = moveKeys(w.Read.Seen, m.moved) || changed
			}
			return changed
		})
	}
}

// draftsToSpaces: the texts left in a conflict (.zone/drafts/<user>/, by
// the page's path) of the pages that moved go with them.
func (wk *Wiki) draftsToSpaces(m *spacesMove) {
	users, _ := os.ReadDir(wk.leftDraftsDir())
	for _, u := range users {
		if !u.IsDir() {
			continue
		}
		base := filepath.Join(wk.leftDraftsDir(), u.Name())
		for _, f := range m.Folders {
			from, to := filepath.Join(base, filepath.FromSlash(f.From)), filepath.Join(base, filepath.FromSlash(f.To))
			if !IsDir(from) || Exists(to) {
				continue
			}
			err := os.MkdirAll(filepath.Dir(to), 0o700)
			if err == nil {
				err = os.Rename(from, to)
			}
			if err != nil {
				Logf("moving private/ and groups/ into spaces/: the texts %s left in a conflict in %s/ stay by the old path: %v", u.Name(), f.From, err)
			}
		}
		for _, dir := range []string{FormerUsersFolder(), FormerGroupsFolder()} {
			_ = os.Remove(filepath.Join(base, dir))
		}
	}
}

// indexesToSpaces removes the search's files kept by the folders' old
// paths: the groups' index files in .zone/index/groups/ (nothing reads
// them now: a group's are in .zone/index/spaces/, made again when first
// searched), and the saved docs of each closed tasks' archive that moved
// (made again by its new path).
func (wk *Wiki) indexesToSpaces(m *spacesMove) {
	_ = os.RemoveAll(wk.StatePath("index", FormerIndexFolder()))
	for _, f := range m.Folders {
		to := filepath.Join(wk.Cfg.Data, f.To)
		_ = filepath.WalkDir(filepath.Join(to, taskfiles.DirName), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && taskfiles.IsArchive(p) {
				rel, _ := filepath.Rel(to, p)
				if file := wk.ArchiveDocsPath(filepath.Join(wk.Cfg.Data, f.From, rel)); file != "" {
					_ = os.Remove(file)
				}
			}
			return nil
		})
	}
}

// noshareToSpaces: a folder that noshare names (left out in sharing mode)
// and that moved is named by its new path in the settings file, so what
// sharing mode left out it still does.
func (wk *Wiki) noshareToSpaces(m *spacesMove) {
	s := wk.Settings()
	var items []string
	changed := false
	for _, tag := range SortedKeys(s.NoshareTags) {
		items = append(items, "#"+tag)
	}
	for _, folder := range s.NoshareFolder {
		if to, ok := m.moved(folder); ok {
			folder, changed = to, true
		}
		items = append(items, folder)
	}
	if !changed {
		return
	}
	if err := wk.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("", "noshare", strings.Join(items, ", "))
		return nil
	}); err != nil {
		Logf("moving private/ and groups/ into spaces/: noshare in %s still names their old folders, and sharing mode shows "+
			"what is in them: set it again (zonewiki config set noshare …): %v", ConfigName(), err)
	}
}

// usersCame: a change of the settings brings a wiki without users its
// first ones (old names none, s some). What the move into spaces/ would do
// is looked at before s is in effect, while no request makes a user's or a
// group's folder in spaces/: with nothing to move and nothing that stops
// it, the wiki is noted as spacesFormat at once (so spaces/ is the
// users' and groups' from now on); else the log says that the next start
// moves private/ and groups/ (or stops, and why), and until then what is in
// them is no one's, as all of private/ and groups/ is with users.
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
		Logf("this wiki has users now, and its next start moves private/ and groups/ into spaces/, but: %v", err)
	case m.stopped() != nil:
		Logf("this wiki has users now, and Zonewiki won't start again until what is named is renamed: %v", m.stopped())
	case len(m.Folders) > 0:
		Logf("this wiki has users now: what is in private/ and groups/ is seen by no one until Zonewiki's next start moves " +
			"it into spaces/ (zonewiki upgrade --dry-run says what it moves)")
	default:
		_, _ = wk.noteSpacesFormat(format)
	}
}

// SpacesMoveDryRun: what the next start does to move the users' and the
// groups' folders into spaces/ (MoveToSpaces), as lines for zonewiki
// upgrade --dry-run, and what would stop it, in the start's own words;
// nothing is changed. With the settings in effect (StartSettings).
func (wk *Wiki) SpacesMoveDryRun() (lines []string, stop error) {
	format, err := wk.checkWikiFormat()
	if err != nil {
		return nil, err
	}
	switch {
	case format >= spacesFormat:
		return []string{fmt.Sprintf("The wiki's files are in format %d already: nothing moves.", format)}, nil
	case wk.Settings().Users == nil && Exists(wk.spacesJournal()):
		_, err := wk.MoveToSpaces(format) // only says why it won't
		return nil, err
	case wk.Settings().Users == nil:
		return []string{"The wiki has no users: nothing moves. The start after its first user is added moves private/ and groups/ " +
			"into spaces/, and stops if the wiki has a folder spaces/ of its own."}, nil
	}
	m, err := wk.planSpacesMove(wk.Settings(), format)
	if err != nil {
		return nil, err
	}
	if len(m.Folders) == 0 && len(m.stops) == 0 {
		return append([]string{fmt.Sprintf("Nothing to move: the start notes format %d (%s) in a commit of its own.", spacesFormat, FormatFileName)},
			m.leftLines()...), nil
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
	s := wk.Settings()
	for _, f := range m.Folders {
		whose := "the group " + strings.TrimPrefix(f.From, FormerGroupsFolder()+"/") + "'s, whoever is in it"
		switch {
		case f.User != "" && s.Users[f.User] != nil:
			whose = f.User + "'s"
		case f.User != "":
			whose = "no user's: seen by no one, and by a user named " + f.User + " if one is added"
		}
		lines = append(lines, fmt.Sprintf("  %s/ to %s/ (%s)", f.From, f.To, whose))
		if f.User != "" && s.Users[f.User] != nil && !m.resumed {
			if n := len(wk.GitUncommittedFiles(f.From)); n > 0 {
				lines = append(lines, fmt.Sprintf("    first committing, in %s's name, the %d files there that aren't committed yet", f.User, n))
			}
		}
	}
	return lines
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
		lines = append(lines, fmt.Sprintf("It re-points the links (to the pages and the uploads that move) on %d pages: %s.", n, strings.Join(names, ", ")))
	}
	return append(lines, "It re-points them in the tasks that link there, and moves along what .zone/ keeps by a page's path "+
		"(what each user watches and was told of, a text left in a conflict, noshare's folders); "+
		"the groups' old search index files are removed.")
}

// leftLines: the dry run's lines of what the move leaves where it is.
func (m *spacesMove) leftLines() []string {
	if len(m.left) == 0 {
		return nil
	}
	return []string{"It leaves where they are, seen by no one (no user's or group's folder can be named so): " + strings.Join(m.left, ", ")}
}
