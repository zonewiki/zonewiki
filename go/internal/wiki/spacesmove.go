// The move into spaces/ (The move into spaces/ in docs/spec/deployment.md):
// before spaces/, a user's pages were kept in private/<user>/ and a group's
// in groups/<group>/. The first start of a wiki with users in that layout
// moves each such folder to its place in spaces/ (spaces/~<user>/,
// spaces/<group>/) with all that is in it, re-points the links to its
// pages as a rename does (RebaseLinks on the pages, rewriteLinksSeenBy in
// the tasks) and the links to its uploads, follows it with what .zone/
// keeps by a page's path (watches, drafts left in a conflict, noshare's
// folders, the groups' old index), and commits it all in one commit by
// Zonewiki, which holds the new format. What a user had uncommitted in
// their folder is committed first, in their name.
//
// Which wiki is in that layout, and which in the layout of spaces/ already
// whatever lies in private/ and groups/ beside it, is planSpacesMove's
// rule. Before the first folder moves, a journal in .zone/ (spacesJournal)
// holds the folders, the pages' texts before and after, and .zone-format
// says spacesFormat on disk, so that no Zonewiki that knows only the
// earlier layout serves what lies in spaces/ then, and a start stopped
// anywhere goes on from there to the same commit; the journal goes once
// that commit is there. What would make the move wrong stops the start
// with what to rename, before anything is changed; zonewiki upgrade
// --dry-run says it all beforehand (SpacesMoveDryRun). Without users
// nothing moves: the start that finds the first users moves the folders
// then, and a change of the settings that brings them notes the format at
// once when there is nothing to move, or marks the move as due
// (usersCame).

package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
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
// or group's folder can be; stays: what a wiki in the layout of spaces/
// has there), why it won't move anything (stops), whether a start stopped
// half-way left it (resumed).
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

// spacesJournal: the file in .zone/ that holds what a move into spaces/
// that has begun does (spacesMove), until its commit is there.
func (wk *Wiki) spacesJournal() string { return wk.StatePath("spaces-move.json") }

// spacesDue: the mark in .zone/ that the first users came with a change of
// the settings while private/ or groups/ held folders to move (usersCame):
// the next start moves them, also into a spaces/ the users have begun to
// fill meanwhile.
func (wk *Wiki) spacesDue() string { return wk.StatePath("spaces-move-due") }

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
// returned. Nothing to do without users or in spacesFormat (no journal);
// with nothing to move the format is only noted. An error stops the start:
// what to rename, or what went wrong and that the next start goes on.
func (wk *Wiki) MoveToSpaces(format int) (int, error) {
	journaled := Exists(wk.spacesJournal())
	switch {
	case journaled && wk.Settings().Users == nil:
		return format, wk.halfMovedWithoutUsers()
	case !journaled && format >= spacesFormat:
		_ = os.Remove(wk.spacesDue())
		return format, nil
	case !journaled && wk.Settings().Users == nil:
		return format, nil
	}
	m, err := wk.planSpacesMove(wk.Settings())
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

// spacesSteps: the move's steps after its journal, in their order, each of
// which a start that finds the journal does again, done or not: the format
// on disk first, then the folders, the pages, the tasks, .zone/, the
// commit, and the journal removed once the commit is there.
func (wk *Wiki) spacesSteps(m *spacesMove) []func() error {
	return []func() error{
		func() error {
			if _, err := wk.writeWikiFormat(spacesFormat); err != nil {
				return fmt.Errorf("%s can't be written (%v), so nothing is moved into spaces/; mend it and start again", FormatFileName, err)
			}
			return nil
		},
		func() error { return wk.renameFormerFolders(m) },
		func() error { return wk.writeSpacesPages(m) },
		func() error { wk.tasksToSpaces(m); return nil },
		func() error { wk.stateToSpaces(m); return nil },
		func() error { return wk.commitSpacesMove(m) },
		func() error { return wk.finishSpacesMove(m) },
	}
}

// noteSpacesFormat: a wiki with users and nothing to move into spaces/ (a
// new one, or one in the layout of spaces/ already) is noted as
// spacesFormat, in a commit of its own.
func (wk *Wiki) noteSpacesFormat(format int) (int, error) {
	path, err := wk.writeWikiFormat(spacesFormat)
	if err != nil {
		Logf("%s couldn't be written (the next start tries again): %v", FormatFileName, err)
		return format, nil
	}
	_ = wk.GitCommit("", "Note the format of the wiki's files", path)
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

// planSpacesMove: what the move into spaces/ does with the settings s: the
// journal's folders and texts when a start stopped half-way (resumed),
// else the folders in private/ and groups/ the move would take (found),
// with what would stop it and what it leaves.
//
// The rule for what is in spaces/ already: an earlier Zonewiki never made
// spaces/, so a wiki whose spaces/ holds something is in the layout of
// spaces/ (a new wiki filled before its first start, a wiki without users
// that has a spaces/ and gets users), and what lies in private/ and
// groups/ beside it stays there, no one's; unless something shows that its
// users' pages were kept in those folders: a commit by a user there (as
// Zonewiki makes every write of theirs), or the mark that the first users
// came with a change of the settings while the folders were there
// (spacesDue). Then the folders move, into spaces/ as it is: a place's
// folder there takes in the old one's files where no path is in both (two
// _tasks/ are a collision: task files aren't merged), and what isn't a
// place's folder in spaces/ (a page in it, a folder no user or group can
// be named as) is the wiki's own and stops the move. With nothing found
// nothing stops either. An error for a journal that can't be read.
func (wk *Wiki) planSpacesMove(s *Settings) (*spacesMove, error) {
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
	foreign, holds := wk.spacesContent()
	if holds && !wk.formerLayoutShown() {
		m.stays, m.Folders, m.stops = found, nil, nil
		return m, nil
	}
	for _, f := range foreign {
		m.stops = append(m.stops, fmt.Sprintf("the wiki has %s in spaces/ of its own, and with users spaces/ holds the users' and the "+
			"groups' folders: move it out of spaces/", f))
	}
	m.pageStops(wk)
	m.groupStops(s)
	m.collisionStops(wk)
	return m, nil
}

// formerLayoutShown: something shows that the wiki kept its users' pages
// in private/ and groups/: a commit by a user there (Zonewiki commits a
// user's write as "name <name@zone>"), or the mark of the first users that
// came with a change of the settings (spacesDue).
func (wk *Wiki) formerLayoutShown() bool {
	if Exists(wk.spacesDue()) {
		return true
	}
	return wk.Cfg.GitEnabled && IsDir(filepath.Join(wk.Cfg.Data, ".git")) &&
		strings.TrimSpace(wk.RunGit("log", "-1", "--format=%H", "--author=@zone>", "--", FormerUsersFolder(), FormerGroupsFolder()).Stdout) != ""
}

// spacesContent: whether the wiki's spaces/ (in any case) holds anything,
// and what in it isn't a place's folder (a file, a folder no user or group
// can be named as), by its path.
func (wk *Wiki) spacesContent() (foreign []string, holds bool) {
	tops, _ := os.ReadDir(wk.Cfg.Data)
	for _, top := range tops {
		dir := filepath.Join(wk.Cfg.Data, top.Name())
		if !strings.EqualFold(top.Name(), TopNamesKept()[0]) || emptyFolder(dir) {
			continue
		}
		holds = true
		if !top.IsDir() {
			foreign = append(foreign, top.Name())
			continue
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			user, mine := strings.CutPrefix(e.Name(), "~")
			place := mine && UserNameRE.MatchString(user) || !mine && GroupNameRE.MatchString(e.Name())
			if !e.IsDir() || !place {
				foreign = append(foreign, top.Name()+"/"+e.Name())
			}
		}
	}
	return foreign, holds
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
// that is there already, where a path is in both (or both have _tasks/),
// stops the move, naming the paths.
func (m *spacesMove) collisionStops(wk *Wiki) {
	for _, f := range m.Folders {
		if both := wk.collisions(f); len(both) > 0 {
			m.stops = append(m.stops, fmt.Sprintf("%s/ and %s/ both hold %s: put what is in one into the other by hand", f.From, f.To, namesOr(both, 5)))
		}
	}
}

// collisions: the paths (below the folders) that f's old folder and its
// place in spaces/ both hold, and _tasks/ when both have one.
func (wk *Wiki) collisions(f folderMove) []string {
	from, to := filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To)
	if _, err := os.Lstat(to); err != nil {
		return nil
	}
	var both []string
	if IsDir(filepath.Join(from, taskfiles.DirName)) && IsDir(filepath.Join(to, taskfiles.DirName)) {
		both = append(both, taskfiles.DirName+"/")
	}
	_ = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(from, p)
		switch {
		case err != nil || d.IsDir() && rel == taskfiles.DirName && len(both) > 0 && both[0] == taskfiles.DirName+"/":
			return filepath.SkipDir
		case d.IsDir():
			return nil
		}
		if _, err := os.Lstat(filepath.Join(to, rel)); err == nil {
			both = append(both, filepath.ToSlash(rel))
		}
		return nil
	})
	return both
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

// logStays: the log names what stays in private/ and groups/ of a wiki in
// the layout of spaces/, no one's there.
func (m *spacesMove) logStays() {
	if len(m.stays) > 0 {
		Logf("%s stay where they are, seen by no one: this wiki's spaces/ holds pages already and nothing shows that it kept its "+
			"users' pages in private/ and groups/; move what is a user's or a group's into spaces/ by hand", strings.Join(m.stays, ", "))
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
// the text it has (and a hash of the one it has): its links re-pointed as
// a rename's are (RebaseLinks: to the pages and the files that move, and a
// moved page's own from where it will be), its images' relative links,
// which a rename's leave (imageLinks), and its links to the moving
// folders' uploads by their routes (uploadLinks); by the page's path after
// the move. Read before anything is changed.
func (m *spacesMove) newTexts(wk *Wiki) error {
	moves := m.moves(wk)
	links := maps.Clone(moves)
	for _, f := range m.Folders {
		from := filepath.Join(wk.Cfg.Data, f.From)
		_ = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !strings.HasSuffix(p, ".md") {
				rel, _ := filepath.Rel(from, p)
				links[f.From+"/"+filepath.ToSlash(rel)] = f.To + "/" + filepath.ToSlash(rel)
			}
			return nil
		})
	}
	for _, p := range wk.IterPages() {
		to, moved := moves[p.Slug]
		if !moved {
			to = p.Slug
		}
		text, err := ReadText(p.Path)
		if err != nil {
			return err
		}
		if n := m.uploadLinks(m.imageLinks(wk.RebaseLinks(text, p.Slug, to, links), p.Slug, to)); n != text {
			m.Pages[to+".md"], m.Before[to+".md"] = n, textHash(text)
		}
	}
	return nil
}

// relativeImageRE: an image's link in a page's text (![alt](target)):
// group 1 up to the target, group 2 the target.
var relativeImageRE = regexp.MustCompile(`(!\[[^\]\n]*\]\()([^)\s]+)`)

// imageLinks: text, written by the page source that will be at newSource,
// with its images' relative links to a file of a folder that moves pointed
// at where it will be, from where the page will be (RebaseLinks leaves
// images alone); code is left alone.
func (m *spacesMove) imageLinks(text, source, newSource string) string {
	if !strings.Contains(text, "![") {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	out := relativeImageRE.ReplaceAllStringFunc(masked, func(s string) string {
		g := relativeImageRE.FindStringSubmatch(s)
		if hasAnyPrefix(g[2], "http://", "https://", "//", "/", "#") || strings.Contains(g[2], ":") {
			return s
		}
		target := resolveRelativeLink(g[2], source)
		if to, ok := m.moved(target); ok {
			target = to
		} else if source == newSource {
			return s
		}
		return g[1] + relPath(target, posixDir(newSource))
	})
	if out == masked {
		return text
	}
	return mdtext.UnmaskCode(out, stash)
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
		return nil, fmt.Errorf("%s, what a start that moved private/ and groups/ into spaces/ began, can't be read (%v). "+
			"Take the wiki back to its last commit (git status says what changed) and remove the file, and the next start moves them again", wk.spacesJournal(), err)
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
				"nothing is moved (what was committed before it stays committed)", f.User, f.From, err)
		}
	}
	return nil
}

// renameFormerFolders moves each folder of m that isn't moved yet to its
// place in spaces/, whole, or file by file into a place's folder that is
// there (collisions: a path in both stops it), with the task files in it
// (held, as a task write is), and removes private/ and groups/ once they
// are empty.
func (wk *Wiki) renameFormerFolders(m *spacesMove) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
	defer wk.TaskFiles.Release()
	for _, f := range m.Folders {
		from, to := filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To)
		if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
			continue // moved by the start that stopped
		}
		err := os.MkdirAll(filepath.Dir(to), 0o777)
		if _, there := os.Lstat(to); err == nil && there != nil {
			err = os.Rename(from, to)
		} else if err == nil {
			err = wk.mergeFolder(f)
		}
		if err != nil {
			return fmt.Errorf("%s/ can't be moved to %s/ (%v). %s says 2 and the folders before it are moved; mend what stops it and start "+
				"Zonewiki again, and it goes on from there (%s says what it moves)", f.From, f.To, err, FormatFileName, wk.spacesJournal())
		}
	}
	for _, dir := range []string{FormerUsersFolder(), FormerGroupsFolder()} {
		_ = os.Remove(filepath.Join(wk.Cfg.Data, dir)) // fails when something is left there
	}
	return nil
}

// mergeFolder moves the files of f's old folder into its place in spaces/,
// which is there, each where no file is (else an error naming it), and
// removes the old folder's emptied folders.
func (wk *Wiki) mergeFolder(f folderMove) error {
	if both := wk.collisions(f); len(both) > 0 {
		return fmt.Errorf("both hold %s", namesOr(both, 5))
	}
	from, to := filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To)
	var dirs []string
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		rel, _ := filepath.Rel(from, p)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(to, rel)), 0o777); err != nil {
			return err
		}
		return os.Rename(p, filepath.Join(to, rel))
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	return err
}

// writeSpacesPages writes each page's new text (newTexts) where it is now:
// where it holds the text it had before the move (or the new one, which a
// start that stopped wrote). One changed since the move began (by hand,
// between two starts) stops the start the first time, naming it, and is
// kept as it is from then on (Kept), its links as they are.
func (wk *Wiki) writeSpacesPages(m *spacesMove) error {
	var changed []string
	for _, rel := range SortedKeys(m.Pages) {
		path := wk.SafePath(strings.TrimSuffix(rel, ".md"))
		if path == "" || !Exists(path) || slices.Contains(m.Kept, rel) {
			continue // no page there now, or kept: nothing to re-point
		}
		text, err := ReadText(path)
		switch {
		case err == nil && text == m.Pages[rel]:
			continue
		case err == nil && m.Before[rel] != "" && textHash(text) != m.Before[rel]:
			changed = append(changed, rel)
			continue
		}
		if err := WriteText(path, m.Pages[rel]); err != nil {
			return fmt.Errorf("the links on %s can't be re-pointed (%v). The folders are moved; mend what stops it and start "+
				"Zonewiki again, and it goes on from there (%s says what it moves)", rel, err, wk.spacesJournal())
		}
	}
	if len(changed) == 0 {
		return nil
	}
	m.Kept = append(m.Kept, changed...)
	if err := wk.writeSpacesJournal(m); err != nil {
		return fmt.Errorf("%s can't be written: %v", wk.spacesJournal(), err)
	}
	return fmt.Errorf("%s changed since the move into spaces/ began, so their links to private/ and groups/ aren't re-pointed: "+
		"the next start keeps them as they are and finishes the move (re-point their links by hand then); to have them re-pointed instead, "+
		"take the change back first (git diff says it)", namesOr(changed, 5))
}

// tasksToSpaces re-points the links in the tasks (titles and notes) to the
// pages that moved as a rename does (RenamePageRefs, rewriteLinksSeenBy),
// and those to the moved folders' uploads. A file that can't be read is
// said in the log and keeps its links.
func (wk *Wiki) tasksToSpaces(m *spacesMove) {
	moves := m.moves(wk)
	byFolder := map[string][]string{}
	for _, o := range SortedKeys(moves) {
		parts := strings.SplitN(o, "/", 3)
		byFolder[parts[0]+"/"+parts[1]] = append(byFolder[parts[0]+"/"+parts[1]], o)
	}
	_, err := wk.RenamePageRefs(func(owner Owner, text string) string {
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
}

// spacesCommitPaths: what the move's commit takes: both places of every folder,
// every page with a new text, every task file of the store (one not
// changed adds nothing), and .zone-format.
func (wk *Wiki) spacesCommitPaths(m *spacesMove) []string {
	var paths []string
	for _, f := range m.Folders {
		paths = append(paths, filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To))
	}
	for _, rel := range SortedKeys(m.Pages) {
		if path := wk.SafePath(strings.TrimSuffix(rel, ".md")); path != "" && Exists(path) {
			paths = append(paths, path)
		}
	}
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		if Exists(f.Path) {
			paths = append(paths, f.Path)
		}
	}
	return append(paths, wk.formatPath())
}

// commitSpacesMove makes the move's one commit; one that fails stops the
// start, the format on disk saying 2 and the journal kept, and the next
// start commits.
func (wk *Wiki) commitSpacesMove(m *spacesMove) error {
	// An old folder's files staged as gone (a git add killed before its
	// commit) are no longer in git's index, where GitCommit looks for a
	// deletion to commit: back in the index as the last commit has them.
	if wk.Cfg.GitEnabled {
		args := []string{"reset", "-q", "--"}
		for _, f := range m.Folders {
			args = append(args, f.From)
		}
		wk.RunGit(args...)
	}
	if err := wk.gitCommitQuiet("", "Move the users' and the groups' folders into spaces/", wk.spacesCommitPaths(m)...); err != nil {
		return fmt.Errorf("the users' and groups' folders are moved from private/ and groups/ into spaces/, but the move can't be committed (%v). "+
			"Make git commit again (a stale .git/index.lock, a full disk, a hook) and start Zonewiki: it commits the move then (%s says what it moves)", err, wk.spacesJournal())
	}
	return nil
}

// finishSpacesMove: once the move's commit is there (spacesCommitted), the
// journal and the mark of a move due go, and the log says what moved and
// what stayed.
func (wk *Wiki) finishSpacesMove(m *spacesMove) error {
	if !wk.spacesCommitted(m) {
		return fmt.Errorf("the users' and groups' folders are moved from private/ and groups/ into spaces/, but the move's commit isn't there: "+
			"git status says what isn't committed; start Zonewiki again to commit it (%s says what it moves)", wk.spacesJournal())
	}
	_ = os.Remove(wk.spacesJournal())
	_ = os.Remove(wk.spacesDue())
	for _, f := range m.Folders {
		Logf("moved %s/ to %s/", f.From, f.To)
	}
	for _, l := range m.left {
		Logf("left %s where it is, seen by no one: no user's or group's folder can be named so", l)
	}
	wk.forgetUsage()
	return nil
}

// spacesCommitted: the move's commit is there: the last commit's
// .zone-format says spacesFormat and nothing the commit takes
// (spacesCommitPaths) differs from it. Without git there is no commit to wait
// for.
func (wk *Wiki) spacesCommitted(m *spacesMove) bool {
	if !wk.Cfg.GitEnabled {
		return true
	}
	if strings.TrimSpace(wk.RunGit("show", "HEAD:"+FormatFileName).Stdout) != strconv.Itoa(spacesFormat) {
		return false
	}
	var rels []string
	for _, p := range wk.spacesCommitPaths(m) {
		if rel, ok := wk.WikiRel(p); ok {
			rels = append(rels, rel)
		}
	}
	r := wk.RunGit(append([]string{"--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all", "--"}, rels...)...)
	return r.Code == 0 && r.Stdout == ""
}

// stateToSpaces: what .zone/ keeps by a page's path follows the folders
// (watchesToSpaces, draftsToSpaces, indexesToSpaces, noshareToSpaces).
func (wk *Wiki) stateToSpaces(m *spacesMove) {
	wk.watchesToSpaces(m)
	wk.draftsToSpaces(m)
	wk.indexesToSpaces(m)
	wk.noshareToSpaces(m)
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
// sharing mode left out it still does; private/ or groups/ whole becomes
// spaces/ whole, the users' and the groups' folders of now and of later
// (never fewer than before, as noshare can't name all users' folders
// alone).
func (wk *Wiki) noshareToSpaces(m *spacesMove) {
	s := wk.Settings()
	var items []string
	changed := false
	for _, tag := range SortedKeys(s.NoshareTags) {
		items = append(items, "#"+tag)
	}
	for _, folder := range s.NoshareFolder {
		if folder == FormerUsersFolder()+"/" || folder == FormerGroupsFolder()+"/" {
			folder, changed = TopNamesKept()[0]+"/", true
		} else if to, ok := m.moved(folder); ok {
			folder, changed = to, true
		}
		if !slices.Contains(items, folder) {
			items = append(items, folder)
		}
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
// group's folder in spaces/: with nothing to move (or a wiki in the layout
// of spaces/ already) and nothing that stops it, the wiki is noted as
// spacesFormat at once; else the move is marked as due (spacesDue: the
// next start moves the folders, into what the users put in spaces/
// meanwhile too) and the log says so, or that the next start won't, and
// why. Until the start, what is in private/ and groups/ is no one's, as all
// of it is with users.
func (wk *Wiki) usersCame(old, s *Settings) {
	if old == nil || old.Users != nil || s.Users == nil {
		return
	}
	format, err := wk.readWikiFormat()
	if err != nil || format >= spacesFormat {
		return
	}
	m, err := wk.planSpacesMove(s)
	switch {
	case err != nil:
		Logf("this wiki has users now, and its next start moves private/ and groups/ into spaces/, but: %v", err)
	case m.stopped() != nil:
		Logf("this wiki has users now, and Zonewiki won't start again until what is named is renamed: %v", m.stopped())
	case m.resumed || len(m.Folders) > 0:
		if err := atomicfile.WriteOwnerOnly(wk.spacesDue(), wk.Now().UTC().Format(time.RFC3339)+"\n"); err != nil {
			Logf("%s can't be written: %v", wk.spacesDue(), err)
		}
		Logf("this wiki has users now: what is in private/ and groups/ is seen by no one until Zonewiki's next start moves " +
			"it into spaces/ (zonewiki upgrade --dry-run says what it moves)")
	default:
		m.logStays()
		_, _ = wk.noteSpacesFormat(format)
	}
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
	switch {
	case journaled && wk.Settings().Users == nil:
		return nil, wk.halfMovedWithoutUsers()
	case !journaled && format >= spacesFormat:
		return []string{fmt.Sprintf("The wiki's files are in format %d already: nothing moves.", format)}, nil
	case !journaled && wk.Settings().Users == nil:
		return []string{"The wiki has no users: nothing moves. The start after its first user is added moves private/ and groups/ " +
			"into spaces/ (The move into spaces/ in docs/spec/deployment.md)."}, nil
	}
	m, err := wk.planSpacesMove(wk.Settings())
	if err != nil {
		return nil, err
	}
	if !m.resumed && len(m.Folders) == 0 && len(m.stops) == 0 {
		lines = []string{fmt.Sprintf("Nothing to move: the start notes format %d (%s) in a commit of its own.", spacesFormat, FormatFileName)}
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
	s := wk.Settings()
	for _, f := range m.Folders {
		whose := "the group " + strings.TrimPrefix(f.From, FormerGroupsFolder()+"/") + "'s, whoever is in it"
		switch {
		case f.User != "" && s.Users[f.User] != nil:
			whose = f.User + "'s"
		case f.User != "":
			whose = "no user's: seen by no one, and by a user named " + f.User + " if one is added"
		}
		into := "to"
		if Exists(filepath.Join(wk.Cfg.Data, f.To)) {
			into = "into what is there already in"
		}
		lines = append(lines, fmt.Sprintf("  %s/ %s %s/ (%s)", f.From, into, f.To, whose))
		if f.User != "" && s.Users[f.User] != nil && !m.resumed {
			r := wk.RunGit("--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all", "--", f.From)
			if n := strings.Count(r.Stdout, "\x00"); n > 0 {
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

// leftLines: the dry run's lines of what the start leaves where it is.
func (m *spacesMove) leftLines() []string {
	var lines []string
	if len(m.left) > 0 {
		lines = append(lines, "It leaves where they are, seen by no one (no user's or group's folder can be named so, or a link): "+strings.Join(m.left, ", "))
	}
	if len(m.stays) > 0 {
		lines = append(lines, "It leaves where they are, seen by no one (the wiki's spaces/ holds pages already, and nothing shows that "+
			"it kept its users' pages in private/ and groups/): "+strings.Join(m.stays, ", "))
	}
	return lines
}
