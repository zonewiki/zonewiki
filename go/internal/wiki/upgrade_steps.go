// Part of the upgrade to spaces (the upgrade_*.go files): it runs once per
// wiki, at the start that upgrades it, and is frozen but for fixes.
//
// The move into spaces/'s steps (upgrade_spaces.go says which wiki is moved
// and when): the pages' new texts worked out before anything changes,
// then, each done again by a start that finds the journal, the format on
// disk, the folders moved (whole, or file by file into a place's folder
// there), the tasks' files moved to their tasks' spaces, the move's
// commit, the pages written, the tasks re-pointed and the pins named by
// their lists' addresses, what .zone/ keeps by a page's path followed, the
// commit of the links, and the journal removed once both commits are
// there.

package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// spacesSteps: the move's steps after its journal, in their order, each of
// which a start that finds the journal does again, done or not: the format
// on disk first, then the spaces' files (writeSpaceFiles), the folders,
// the tasks' files, the move's commit (every file as it was, under its new
// name: spacesCommits), the pages, the tasks and the pins (named by their
// lists' addresses: upgrade_listnames.go), .zone/, the commit of the
// links, and the journal removed once both commits are there.
func (wk *Wiki) spacesSteps(m *spacesMove) []func() error {
	return []func() error{
		func() error {
			if _, err := wk.writeWikiFormat(spacesFormat); err != nil {
				return fmt.Errorf("%s can't be written (%v), so nothing is moved into spaces/; mend it and start again", FormatFileName, err)
			}
			return nil
		},
		func() error { return wk.writeSpaceFiles(m) },
		func() error { return wk.renameFormerFolders(m) },
		func() error { return wk.taskFilesToSpaces(m) },
		func() error { return wk.commitSpacesMove(m, movedCommit) },
		func() error { return wk.writeSpacesPages(m) },
		func() error {
			// The tasks' list names first, on the texts as planned; the links
			// re-pointed then, which a start that stops in between does again.
			if err := wk.tasksToAddresses(m.Tasks); err != nil {
				return err
			}
			wk.tasksToSpaces(m)
			_, err := wk.pinsToAddresses(m.Pins)
			return err
		},
		func() error { return wk.stateToSpaces(m) },
		func() error { return wk.commitSpacesMove(m, linksCommit) },
		func() error { return wk.finishSpacesMove(m) },
	}
}

// collisions: the paths (below the folders) that f's old folder and its
// place in spaces/ both hold (an empty folder holds nothing; the place's
// home, while it is the text Zonewiki made, gives way to the old one:
// homeAsMade). With plan (before anything moved), _tasks/ first when both
// hold task files, which Zonewiki doesn't merge; a start that goes on
// with a move asks each file alone, as the plan checked _tasks/ before a
// file of it moved.
func (wk *Wiki) collisions(f folderMove, plan bool) []string {
	from, to := filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To)
	if _, err := os.Lstat(to); err != nil {
		return nil
	}
	var both []string
	tasksBoth := plan && !emptyFolder(filepath.Join(from, taskfiles.DirName)) && IsDir(filepath.Join(from, taskfiles.DirName)) &&
		!emptyFolder(filepath.Join(to, taskfiles.DirName)) && IsDir(filepath.Join(to, taskfiles.DirName))
	if tasksBoth {
		both = append(both, taskfiles.DirName+"/")
	}
	_ = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(from, p)
		switch {
		case err != nil || d.IsDir() && rel == taskfiles.DirName && tasksBoth:
			return filepath.SkipDir
		case d.IsDir(), rel == "index.md" && wk.homeAsMade(f):
			return nil
		}
		if st, err := os.Lstat(filepath.Join(to, rel)); err == nil && !(st.IsDir() && emptyFolder(filepath.Join(to, rel))) {
			both = append(both, filepath.ToSlash(rel))
		}
		return nil
	})
	return both
}

// homeAsMade: f's place in spaces/ has a home (index.md) that still says
// what Zonewiki made it with (a user who opened /private, a member who
// opened the group's home, after the users came), and its old folder has
// one too: the old one is the place's home, and the made one gives way.
func (wk *Wiki) homeAsMade(f folderMove) bool {
	if !Exists(filepath.Join(wk.Cfg.Data, f.From, "index.md")) {
		return false
	}
	text, err := ReadText(filepath.Join(wk.Cfg.Data, f.To, "index.md"))
	if err != nil {
		return false
	}
	if f.User != "" {
		return text == privateHomeText
	}
	return isGroupHomeText(text, strings.TrimPrefix(f.From, FormerGroupsFolder()+"/"))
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
		if f, rest, ok := movedTo(byTo, p.Slug); ok {
			out[f.From+"/"+rest] = p.Slug
		}
	}
	return out
}

// movedTo: the folder of byTo (the moves by their folders in spaces/:
// spaces/<group>, spaces/~/<user>) the path p lies in, and what follows it.
func movedTo(byTo map[string]folderMove, p string) (folderMove, string, bool) {
	parts := strings.Split(p, "/")
	for n := 2; n <= 3 && n < len(parts); n++ {
		if f, ok := byTo[strings.Join(parts[:n], "/")]; ok {
			return f, strings.Join(parts[n:], "/"), true
		}
	}
	return folderMove{}, "", false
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
	// The task lists named by their addresses (upgrade_listnames.go), on the texts
	// with their links re-pointed, each page read in its space after the
	// move; and the pins and the tasks' texts. Only by the upgrade from an
	// earlier format: a wiki in format 2 (a move due, its first users came
	// later) has addresses for names, which the rule before never reads.
	if !m.Upgrade {
		return nil
	}
	names, err := wk.listNamerForMove(m)
	if err != nil {
		return err
	}
	after := func(slug string) string {
		if to, ok := moves[slug]; ok {
			return to
		}
		return slug
	}
	if m.Lists, m.Look, err = names.namedPages(after, m.Pages, m.Before); err != nil {
		return err
	}
	m.Pins, m.pinsN = names.pins()
	var look []string
	if m.Tasks, look, err = names.namedTasks(); err != nil {
		return err
	}
	m.Look = append(m.Look, look...)
	return nil
}

// relativeImageRE: an image's link in a page's text (![alt](target),
// ![alt](<target>)), or a reference's definition ([ref]: target), which a
// link or an image may use (not a footnote's, [^1]: words): group 1 up to
// the target, group 2 the target.
var relativeImageRE = regexp.MustCompile(`(?m)(!\[[^\]\n]*\]\(<?|^ {0,3}\[[^\]\n^][^\]\n]*\]:[ \t]*<?)([^)\s>]+)`)

// imageLinks: text, written by the page source that will be at newSource,
// with its images' and its references' relative links to what moves
// pointed at where it will be, from where the page will be (RebaseLinks
// leaves both alone); code is left alone, and so is raw HTML.
func (m *spacesMove) imageLinks(text, source, newSource string) string {
	if !strings.Contains(text, "![") && !strings.Contains(text, "]:") {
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
// place in spaces/ as an address names it ("/spaces/~alice/_assets/f.png",
// kept in spaces/~/alice/_assets/: FolderAddress); code is left alone,
// as a rename leaves it.
func (m *spacesMove) uploadLinks(text string) string {
	if !strings.Contains(text, "/_assets/") {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	out := FormerUploadRE.ReplaceAllStringFunc(masked, func(s string) string {
		g := FormerUploadRE.FindStringSubmatch(s)
		if to, ok := m.moved(FormerFolder(g[2], g[3]) + "/_assets/x"); ok {
			return g[1] + "/" + strings.TrimSuffix(FolderAddress(to), "x")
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

// uncommittedNow: what git status says is uncommitted in the wiki. The
// error: git status fails, which says neither that nothing is nor what is,
// so the move's commits could take a user's edit as the move's.
func (wk *Wiki) uncommittedNow() ([]UncommittedFile, error) {
	r := wk.RunGit("status", "--porcelain", "-z", "--untracked-files=all")
	if r.Code != 0 {
		return nil, fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: git status fails (%s), so what "+
			"is uncommitted can't be committed first. Mend the repository (git fsck says what is broken) and start Zonewiki again; nothing is moved",
			strings.TrimSpace(r.Stderr))
	}
	return wk.uncommittedOf(r.Stdout), nil
}

// saveUncommitted: what is uncommitted in a file the move's commits would
// take (an auto-save not committed, a file edited or added on disk) is
// committed first, so those commits hold only the move: every file renamed
// as it is, each page's history going on, and a hand edit told as what it
// was and undone apart (uncommittedSaves). In a user's folder, the old one
// and their place in spaces/ that is there already, in their name, as
// Zonewiki commits it before another's write (CommitOthersDrafts); the
// rest (a page whose links are re-pointed, a task file, a group's folder,
// a removed user's) in one commit as Zonewiki's, as the Uncommitted list
// commits what nobody is known to have written ("Save <slug>"). What the
// move doesn't take stays uncommitted, as at any start. One git status
// for it all; one that fails stops the start (uncommittedNow).
func (wk *Wiki) saveUncommitted(m *spacesMove) error {
	if !wk.Cfg.GitEnabled {
		return nil
	}
	files, err := wk.uncommittedNow()
	if err != nil {
		return err
	}
	for _, s := range wk.uncommittedSaves(m, files) {
		paths := make([]string, len(s.files))
		for i, rel := range s.files {
			paths[i] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		}
		if s.user == "" {
			if err := wk.gitCommitQuiet("", s.message(), paths...); err != nil {
				return fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: the %d files changed outside Zonewiki "+
					"that the move would commit can't be committed first (%v); nothing is moved (what was committed before it stays committed)", len(paths), err)
			}
		} else if err := wk.GitCommit(s.user, s.message(), paths...); err != nil {
			return fmt.Errorf("the users' and groups' folders can't move from private/ and groups/ into spaces/: what %s has uncommitted in %s/ can't be committed first (%v); "+
				"nothing is moved (what was committed before it stays committed)", s.user, s.dir, err)
		}
	}
	return nil
}

// uncommittedSave: one of the commits saveUncommitted makes: whose (a
// user's name; "" Zonewiki's), the user's folder it is of, and its files
// (relative to the wiki).
type uncommittedSave struct {
	user, dir string
	files     []string
}

// message: the save's commit message: "Save <slug>" for one page, as the
// Uncommitted list gives it (CommitMessage), else how many files, in the
// user's folder, or before the move.
func (s uncommittedSave) message() string {
	switch {
	case len(s.files) == 1:
		return CommitMessage(s.files[0])
	case s.user != "":
		return filesSaved.Say(strconv.Itoa(len(s.files)), s.dir)
	}
	return savedBeforeMove.Say(strconv.Itoa(len(s.files)))
}

// uncommittedSaves: of the files git status calls changed (status), those
// the move's commits would take (spacesCommits: the folders that move, the
// tasks' files, the pages re-pointed, the task files, the pins; not
// .zone-format, which the move writes), as the commits saveUncommitted
// makes of them: one per user's folder, old and new, then Zonewiki's.
// .zone/ is no commit's, and git status leaves out what git ignores.
func (wk *Wiki) uncommittedSaves(m *spacesMove, status []UncommittedFile) []uncommittedSave {
	taken := map[string]bool{}
	for _, c := range wk.spacesCommits(m) {
		for _, p := range c.paths {
			if rel, ok := wk.WikiRel(p); ok && rel != FormatFileName {
				taken[rel] = true
			}
		}
	}
	var saves []uncommittedSave
	at := map[string]int{} // a user's folder's save, by the folder
	for _, f := range m.Folders {
		if f.User != "" && wk.Settings().Users[f.User] != nil {
			for _, dir := range []string{f.From, f.To} {
				at[dir] = len(saves)
				saves = append(saves, uncommittedSave{user: f.User, dir: dir})
			}
		}
	}
	at[""] = len(saves)
	saves = append(saves, uncommittedSave{})
	for _, file := range status {
		takes, of := false, ""
		for p := file.Filepath; p != "." && p != "/"; p = path.Dir(p) {
			takes = takes || taken[p]
			if _, ok := at[p]; ok && p != "" {
				of = p
			}
		}
		if takes {
			saves[at[of]].files = append(saves[at[of]].files, file.Filepath)
		}
	}
	return slices.DeleteFunc(saves, func(s uncommittedSave) bool { return len(s.files) == 0 })
}

// renameFormerFolders moves each folder of m that isn't moved yet to its
// place in spaces/, whole, or file by file into a place's folder that is
// there (collisions: a path in both stops it), with the task files in it
// (held, as a task write is), noting it as moved by this start (movedNow,
// for the log), and removes private/ and groups/ once they are empty.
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
		m.movedNow = append(m.movedNow, f)
	}
	for _, dir := range []string{FormerUsersFolder(), FormerGroupsFolder()} {
		_ = os.Remove(filepath.Join(wk.Cfg.Data, dir)) // fails when something is left there
	}
	return nil
}

// taskFilesToSpaces moves the files of each task of a folder that moved
// from the main space's _tasks/files/<id>/ to the same place in the
// folder its task went to (TaskFiles), held as a task write is: file by
// file, each copied and then taken away (moveInto), so a start killed on
// the way finds each whole in one of the two and goes on; one moved by the
// start that stopped is there already (taskFilesNow counts the others,
// for the log).
func (wk *Wiki) taskFilesToSpaces(m *spacesMove) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
	defer wk.TaskFiles.Release()
	for _, id := range SortedKeys(m.TaskFiles) {
		from, to := wk.taskFilesMove(id, m.TaskFiles[id])
		if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := moveInto(from, to); err != nil {
			return fmt.Errorf("the files of the task %s can't be moved from %s/ to %s/ (%v). The folders are moved; mend what stops it and start "+
				"Zonewiki again, and it goes on from there (%s says what it moves)", id, TaskFilesFolder(taskmodel.SharedOwner, id),
				path.Join(m.TaskFiles[id], TaskFilesDir, id), err, wk.spacesJournal())
		}
		m.taskFilesNow++
	}
	return nil
}

// taskFilesMove: where the files of the task id are before the move into
// spaces/ (the main space's folder) and where they go, in the folder
// folder of spaces/, as paths on disk.
func (wk *Wiki) taskFilesMove(id, folder string) (from, to string) {
	return filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(taskmodel.SharedOwner, id))),
		filepath.Join(wk.Cfg.Data, filepath.FromSlash(path.Join(folder, TaskFilesDir, id)))
}

// mergeFolder moves the files of f's old folder into its place in spaces/,
// which is there, each where no file is (else an error naming it; a home
// as Zonewiki made it gives way to the old one, homeAsMade), and removes
// the old folder's emptied folders.
func (wk *Wiki) mergeFolder(f folderMove) error {
	if both := wk.collisions(f, false); len(both) > 0 {
		return fmt.Errorf("both hold %s", namesOr(both, 5))
	}
	from, to := filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To)
	if wk.homeAsMade(f) {
		if err := os.Remove(filepath.Join(to, "index.md")); err != nil {
			return err
		}
	}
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

// The move's two commits (spacesCommits), by their order.
const (
	movedCommit = iota
	linksCommit
)

// spacesCommit: one of the move's commits: its message, what it takes
// (paths) and where the journal notes it once made (noted).
type spacesCommit struct {
	message string
	paths   []string
	noted   *string
}

// spacesCommits: the move's two commits, by Zonewiki. First the folders
// moved as they are: both places of every folder, both places of the
// tasks' files that moved, and .zone-format, every file byte for byte
// under its new name, so git pairs each with its old name however many
// of its links the move re-points (a page keeps its versions and isn't
// deleted where it was: GitLog, Deleted Pages). Then the links: every
// page with a new text, every task file of the store (one not changed
// adds nothing) and the pins named by their lists' addresses.
func (wk *Wiki) spacesCommits(m *spacesMove) [2]spacesCommit {
	var moved, links []string
	for _, f := range m.Folders {
		moved = append(moved, filepath.Join(wk.Cfg.Data, f.From), filepath.Join(wk.Cfg.Data, f.To))
	}
	for _, id := range SortedKeys(m.TaskFiles) {
		from, to := wk.taskFilesMove(id, m.TaskFiles[id])
		moved = append(moved, from, to)
	}
	moved = append(moved, wk.formatPath())
	for _, rel := range SortedKeys(m.Pages) {
		if path := wk.SafePath(strings.TrimSuffix(rel, ".md")); path != "" && Exists(path) {
			links = append(links, path)
		}
	}
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		if Exists(f.Path) {
			links = append(links, f.Path)
		}
	}
	for _, u := range SortedKeys(m.Pins) {
		links = append(links, wk.TaskFiles.ListsPath(taskmodel.UserOwner(u)))
	}
	return [2]spacesCommit{{message: spacesMoveMessage, paths: moved, noted: &m.Commit}, {message: spacesLinksMessage, paths: links, noted: &m.Linked}}
}

// commitSpacesMove makes the move's commit i (spacesCommits) where it
// isn't made; one that fails stops the start, the format on disk saying 2
// and the journal kept, and the next start commits.
func (wk *Wiki) commitSpacesMove(m *spacesMove, i int) error {
	if !wk.Cfg.GitEnabled {
		return nil // no history
	}
	if made, err := wk.spacesCommitted(m, i); made || err != nil {
		return err // made by the start that stopped
	}
	c := wk.spacesCommits(m)[i]
	if i == movedCommit {
		// An old folder's files staged as gone, a task's files' too (a git add killed before its
		// commit) are no longer in git's index, where GitCommit looks for a
		// deletion to commit: back in the index as the last commit has them.
		var froms []string
		for _, f := range m.Folders {
			froms = append(froms, f.From)
		}
		for _, id := range SortedKeys(m.TaskFiles) {
			froms = append(froms, TaskFilesFolder(taskmodel.SharedOwner, id))
		}
		wk.runGitPaths(froms, "reset", "-q")
	}
	if err := wk.gitCommitQuiet("", c.message, c.paths...); err != nil {
		if i == linksCommit {
			return fmt.Errorf("the users' and groups' folders are moved from private/ and groups/ into spaces/ and committed, but the links re-pointed "+
				"to them can't be committed (%v). Make git commit again (a stale .git/index.lock, a full disk) and start Zonewiki: it commits them then "+
				"(%s says what it re-points). Where git refuses for good (a hook), commit by hand instead, as one commit, the pages and task files git "+
				"status shows as changed; the next start finds them committed and goes on", err, wk.spacesJournal())
		}
		return fmt.Errorf("the users' and groups' folders are moved from private/ and groups/ into spaces/, but the move can't be committed (%v). "+
			"Make git commit again (a stale .git/index.lock, a full disk) and start Zonewiki: it commits the move then (%s says what it moves). "+
			"Where git refuses for good (a hook), commit it by hand instead, as one commit: what git status shows in %s and %s; "+
			"the next start finds it there and goes on", err, wk.spacesJournal(), wk.spacesFoldersNamed(m), FormatFileName)
	}
	// The commit made is the move's, by its hash: a start killed after it
	// finds it there whatever changed since.
	if head := wk.headCommit(); m.madeBySubject(head, c.message) {
		*c.noted = head.sha
		if err := wk.writeSpacesJournal(m); err != nil {
			Logf("%s can't be written (%v): the next start finds the move's commit by its message", wk.spacesJournal(), err)
		}
	}
	return nil
}

// spacesMoveMessage: the move's first commit's message, the folders moved
// as they are; spacesLinksMessage: its second's, the links re-pointed
// (spacesCommits).
var (
	spacesMoveMessage  = foldersMoved.Say()
	spacesLinksMessage = foldersRepointed.Say()
)

// repointedAtUpgrade: the commit whose subject is subject is the
// upgrade's second (spacesCommits), the links re-pointed to the folders
// moved into spaces/: no undo takes it back, which would point them where
// no page is. By its subject alone: one of a user's own that says just
// that can't be undone either, which loses nothing.
func repointedAtUpgrade(subject string) bool { return subject == spacesLinksMessage }

// madeBySubject: head, the last commit, is the move's commit whose
// message is message by its subject: it says that, and isn't the last
// commit before the move began (Base: an earlier move's, a user's own
// that says the same).
func (m *spacesMove) madeBySubject(head struct{ sha, subject string }, message string) bool {
	return head.subject == message && head.sha != m.Base
}

// headCommit: the last commit's hash and subject ("" for none).
func (wk *Wiki) headCommit() struct{ sha, subject string } {
	sha, subject, _ := strings.Cut(strings.TrimSpace(wk.RunGit("log", "-1", "--format=%H %s").Stdout), " ")
	return struct{ sha, subject string }{sha, subject}
}

// finishSpacesMove: once both of the move's commits are there
// (spacesCommitted), the journal and the mark of a move due go, and the
// log says what this start moved and what stayed (logSpacesMoved).
func (wk *Wiki) finishSpacesMove(m *spacesMove) error {
	if wk.Cfg.GitEnabled {
		if made, err := wk.spacesCommitted(m, linksCommit); err != nil {
			return err
		} else if !made {
			return fmt.Errorf("the users' and groups' folders are moved from private/ and groups/ into spaces/, but the move's commits aren't there: "+
				"git status says what isn't committed; start Zonewiki again to commit it (%s says what it moves)", wk.spacesJournal())
		}
	}
	logListNamesLook(m.Look)
	_ = os.Remove(wk.spacesJournal() + ".before") // first: a kill between leaves the journal, which is read again, not a stray .before
	_ = os.Remove(wk.spacesJournal())
	_ = os.Remove(wk.spacesDue())
	m.logSpacesMoved()
	wk.forgetUsage()
	return nil
}

// logSpacesMoved: the log's lines of what this start moved (movedNow,
// taskFilesNow) and left; and, where a start that stopped began the move,
// that it is finished, the folders that start had moved, and that this
// one moved nothing where it didn't.
func (m *spacesMove) logSpacesMoved() {
	var before []string
	for _, f := range m.Folders {
		if slices.Contains(m.movedNow, f) {
			Logf("moved %s/ to %s/", f.From, f.To)
		} else {
			before = append(before, f.From+"/ to "+f.To+"/")
		}
	}
	for _, l := range m.left {
		Logf("left %s where it is, seen by no one: no user's or group's folder can be named so", l)
	}
	if m.taskFilesNow > 0 {
		Logf("moved the files of %d tasks from %s/ to their tasks' spaces", m.taskFilesNow, TaskFilesDir)
	}
	if !m.resumed {
		return
	}
	nothing := ""
	if len(m.movedNow) == 0 && m.taskFilesNow == 0 {
		nothing = "; nothing moved now"
	}
	if len(before) > 0 {
		Logf("finished the move into spaces/ that a start began: it had moved %s%s", namesOr(before, 10), nothing)
	} else {
		Logf("finished the move into spaces/ that a start began%s", nothing)
	}
}

// spacesCommitted: the move's commit i (spacesCommits) is in the history
// (with git), and no revert took it back since: the last commit says
// format 2 and holds nothing of the old folders (headIsMoved); and it, or
// a later one of the move's, is there by its hash when the journal has it
// (an ancestor of the last commit), or is the last one by its message (a
// start killed between the commit and the journal's note of it), if that
// isn't the last one from before the move (madeBySubject); else,
// the commits before it made, by what lies on disk: git status shows
// nothing of what it commits (spacesCommits: the folders, .zone-format
// and the tasks' files moved; the pages and the task files; what git
// ignores aside), and for the links' each page holds the journal's text
// or is kept (a commit with nothing left to commit: made by hand, or none
// needed). What changed after the move's commits is ordinary work, no
// part of them.
func (wk *Wiki) spacesCommitted(m *spacesMove, i int) (bool, error) {
	if moved, err := wk.headIsMoved(m); !moved || err != nil {
		return false, err
	}
	cs, head := wk.spacesCommits(m), wk.headCommit()
	for _, c := range cs[i:] {
		if *c.noted != "" && wk.RunGit("merge-base", "--is-ancestor", *c.noted, "HEAD").Code == 0 || m.madeBySubject(head, c.message) {
			return true, nil
		}
	}
	if i > movedCommit {
		if before, err := wk.spacesCommitted(m, i-1); !before || err != nil {
			return false, err
		}
	}
	var rels []string
	for _, p := range cs[i].paths {
		if rel, ok := wk.WikiRel(p); ok {
			rels = append(rels, rel)
		}
	}
	if r := wk.runGitShares(rels, "status", "--porcelain", "-z", "--untracked-files=all"); r.Code != 0 || r.Stdout != "" {
		return false, nil
	}
	return i == movedCommit || wk.spacesPagesWritten(m), nil
}

// spacesLinked: the links' commit is in the history and not taken back:
// by its hash, or the last commit by its message (madeBySubject). A start
// that finds it only finishes the move (what changed since is no part of it); without
// it the steps are done again, which a commit with nothing to commit (no
// link re-pointed) or one made by hand leaves as they are.
func (wk *Wiki) spacesLinked(m *spacesMove) (bool, error) {
	if moved, err := wk.headIsMoved(m); !moved || err != nil {
		return false, err
	}
	return m.Linked != "" && wk.RunGit("merge-base", "--is-ancestor", m.Linked, "HEAD").Code == 0 ||
		m.madeBySubject(wk.headCommit(), spacesLinksMessage), nil
}

// spacesPagesWritten: each page with a new text holds it, or is kept.
func (wk *Wiki) spacesPagesWritten(m *spacesMove) bool {
	for rel, text := range m.Pages {
		if path := wk.SafePath(strings.TrimSuffix(rel, ".md")); path != "" && Exists(path) && !slices.Contains(m.Kept, rel) {
			if now, err := ReadText(path); err != nil || now != text {
				return false
			}
		}
	}
	return true
}

// headIsMoved: the last commit says format 2 and holds nothing of the
// folders m moves: no revert took the move back. The error: git can't
// read the last commit, which says neither; a repository without a
// commit yet holds no move.
func (wk *Wiki) headIsMoved(m *spacesMove) (bool, error) {
	if wk.RunGit("rev-parse", "-q", "--verify", "HEAD").Code != 0 {
		return false, nil
	}
	paths := []string{FormatFileName}
	for _, f := range m.Folders {
		paths = append(paths, f.From)
	}
	r := wk.runGitShares(paths, "ls-tree", "-r", "--name-only", "HEAD")
	if r.Code == 0 && strings.TrimSpace(r.Stdout) != FormatFileName {
		return false, nil // no format in it, or an old folder
	}
	if r.Code == 0 {
		r = wk.RunGit("show", "HEAD:"+FormatFileName)
	}
	if r.Code != 0 {
		return false, fmt.Errorf("whether the move into spaces/ is in the last commit can't be told: git can't read it (%s). "+
			"Mend the repository (git fsck says what is broken) and start Zonewiki again: it goes on with the move (%s says what it moves)",
			strings.TrimSpace(r.Stderr), wk.spacesJournal())
	}
	return strings.TrimSpace(r.Stdout) == strconv.Itoa(spacesFormat), nil
}

// spacesFoldersNamed: the move's folders, old and new, as a commit by hand
// names them.
func (wk *Wiki) spacesFoldersNamed(m *spacesMove) string {
	var names []string
	for _, f := range m.Folders {
		names = append(names, f.From+"/", f.To+"/")
	}
	return strings.Join(names, ", ")
}

// stateToSpaces: what .zone/ keeps by a page's path follows the folders
// (watchesToSpaces, draftsToSpaces, indexesToSpaces, noshareToSpaces);
// noshare's folders that can't be said in spaces/ stop the start.
func (wk *Wiki) stateToSpaces(m *spacesMove) error {
	wk.watchesToSpaces(m)
	wk.draftsToSpaces(m)
	wk.indexesToSpaces(m)
	return wk.noshareToSpaces()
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
			if !IsDir(from) {
				continue
			}
			if Exists(to) {
				Logf("moving private/ and groups/ into spaces/: the texts %s left in a conflict stay at %s, as %s is there already", u.Name(), from, to)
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

// noshareAdded: the noshare of s with each folder it names in private/ or
// groups/ named in spaces/ too, by name, whether or not it moved or is
// there (private/alice/x/ is spaces/~/alice/x/ too), and private/ or
// groups/ whole as spaces/ whole too, the users' and the groups' folders
// of now and of later (never fewer than before: noshare can't name all
// users' folders alone); the old names stay, for the history from before
// (pastNoshare). False when nothing is added.
func noshareAdded(s *Settings) (string, bool) {
	var items []string
	for _, tag := range SortedKeys(s.NoshareTags) {
		items = append(items, "#"+tag)
	}
	items = append(items, s.NoshareFolder...)
	added := false
	for _, folder := range s.NoshareFolder {
		now, ok := FormerPathNow(folder + "x")
		now = strings.TrimSuffix(now, "x")
		if folder == FormerUsersFolder()+"/" || folder == FormerGroupsFolder()+"/" {
			now, ok = TopNamesKept()[0]+"/", true
		}
		if ok && !slices.Contains(items, now) {
			items, added = append(items, now), true
		}
	}
	return strings.Join(items, ", "), added
}

// noshareToSpaces: noshareAdded, at start, written into the settings file
// and taken (ChangeSettings), when the wiki comes to format 2; what can't
// be written stops the start, as sharing mode would show what noshare hid.
func (wk *Wiki) noshareToSpaces() error {
	value, added := noshareAdded(wk.Settings())
	if !added {
		return nil
	}
	if err := wk.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("", "noshare", value)
		return nil
	}); err != nil {
		return fmt.Errorf("noshare in %s names folders in private/ and groups/, and their places in spaces/ can't be added (%v), "+
			"so sharing mode would show what it hid: mend that, or set noshare yourself (zonewiki config set noshare %q), and start again", ConfigName(), err, value)
	}
	return nil
}

// noshareInFile: noshareAdded of s, the settings a reload is taking, added
// to f, the file takeSettings read them from, and written, and the
// settings to take instead of s, read back from what was written; s
// itself when nothing is added. errSettingsMoved when the file changed
// since it was read: nothing is written, and the next look takes the
// newest. Called by the reload itself (usersCame, reloadMu held), so it
// writes the file without reloading it: the reload takes what it returns.
func (wk *Wiki) noshareInFile(s *Settings, f *settingsfile.File) (*Settings, error) {
	value, added := noshareAdded(s)
	if !added {
		return s, nil
	}
	f.Set("", "noshare", value)
	st, moved, err := wk.saveConfig(f, "", nil)
	if moved {
		return nil, errSettingsMoved
	}
	if err != nil {
		return nil, fmt.Errorf("noshare's folders in spaces/ can't be added to %s (%v), and without them sharing mode would show what is "+
			"in spaces/ that noshare hid in private/ and groups/", ConfigName(), err)
	}
	wk.lastStat = st                     // what is written is taken here, not by a look at it
	parsed, err := ParseConfig(f.Text()) // as written: f's own values are those it was read with
	if err != nil {
		return nil, err
	}
	return LoadSettings(parsed)
}
