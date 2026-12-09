// Several people on one page (docs/spec/editor.md, Several editors): who
// wrote a page's uncommitted text, so it is committed in their name before
// someone else's write to the page; the texts the editors started from
// (bases), and the three-way merge of a save onto a page that changed.

package content

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// commitOthersDraft: before user writes, moves or deletes the page at path,
// the draft someone else saved there is committed in their name ("Save
// <slug>"), so it is in git under its author whatever user's write does to
// it, and not in user's commit. One person's own drafts stay uncommitted
// (no commit per pause in typing). Without users there is one author. A
// commit that fails stops the write, as keepPending's does.
func (cn *Content) CommitOthersDraft(user access.Asker, slug, path string) error {
	if cn.Settings().Users == nil {
		return nil
	}
	author := cn.DraftAuthor(path)
	rel, ok := cn.WikiRel(path)
	if author == "" || author == user.Name || !ok {
		return nil
	}
	if files, err := cn.GitUncommitted(rel); err != nil || len(files) == 0 {
		return pendingUnknown(err)
	}
	if err := cn.GitCommit(author, commitwords.PageSaved.Say(slug), path); err != nil {
		if !cn.CanSeePath(user, rel) {
			return cn.unseenNotCommitted(err)
		}
		return pagefiles.WriteFailed(fmt.Sprintf("nothing was changed: %s's draft of %s couldn't be committed first", author, slug), err)
	}
	return nil
}

// unseenNotCommitted: what the writer is told when what another left
// uncommitted in a place the writer doesn't see couldn't be committed
// first (commitOthersDraft, CommitOthersDrafts): that nothing was
// changed, not whose it is nor where (git's error, which names the file,
// is for the log alone).
func (cn *Content) unseenNotCommitted(err error) error {
	oplog.Logf("committing another's uncommitted text first: %v", err)
	return pagefiles.WriteFailed("nothing was changed: what another user left uncommitted on a page whose links it would re-point couldn't be committed first", errors.New("see Zonewiki's log"))
}

// othersDrafts: the files (from the wiki's folder, sorted) of the drafts
// Zonewiki knows of other users than user, those the function in takes.
func (cn *Content) othersDrafts(user access.Asker, in func(rel string) bool) []string {
	var rels []string
	for rel, author := range cn.Drafts() {
		if author != user.Name && in(rel) {
			rels = append(rels, rel)
		}
	}
	slices.Sort(rels)
	return rels
}

// CommitOthersDrafts: commitOthersDraft for every page in (a file's path
// from the wiki's folder; nil: every page), before a write that may change
// many (a rename re-pointing links, a folder move, an append): each other
// user's draft committed in their name first. A file the write doesn't
// write is left as it is (writtenBy), in a place it writes in too:
// committing it would be a write where its writer may not write, or of
// what isn't the write's.
func (cn *Content) CommitOthersDrafts(user access.Asker, in func(rel string) bool) error {
	if cn.Settings().Users == nil {
		return nil
	}
	if in == nil {
		in = func(string) bool { return true }
	}
	for _, rel := range cn.othersDrafts(user, in) {
		if err := cn.CommitOthersDraft(user, strings.TrimSuffix(rel, ".md"), filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			return err
		}
	}
	// What Zonewiki didn't see saved (written on disk, or before a restart) has no
	// known author, but in a private folder the folder says whose it is: one
	// commit per owner.
	// In a group's folder it says whose it is not: what a writer who isn't in
	// the group would commit there is committed first, as Zonewiki's (one commit
	// per group), so no one's commit carries text they don't see.
	byOwner, byGroup := map[string][]string{}, map[string][]string{}
	files, err := cn.GitUncommitted(place.SpacesFolder())
	if err != nil {
		return pendingUnknown(err)
	}
	for _, f := range files {
		if !in(f.Filepath) {
			continue
		}
		p := cn.PlaceOf(f.Filepath)
		if owner := p.Author(); owner != "" && owner != user.Name {
			byOwner[owner] = append(byOwner[owner], f.Filepath)
		}
		if p.ForMembers() && !cn.Sees(p, user) {
			byGroup[p.Folder()] = append(byGroup[p.Folder()], f.Filepath)
		}
	}
	for _, folder := range tasksyntax.SortedKeys(byGroup) {
		files := byGroup[folder]
		msg := history.CommitMessage(files[0])
		if len(files) > 1 {
			msg = commitwords.FilesSaved.Say(strconv.Itoa(len(files)), folder)
		}
		paths := make([]string, len(files))
		for i, fp := range files {
			paths[i] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(fp))
		}
		if err := cn.GitCommit("", msg, paths...); err != nil {
			return cn.unseenNotCommitted(err)
		}
	}
	for _, owner := range tasksyntax.SortedKeys(byOwner) {
		files := byOwner[owner]
		msg := history.CommitMessage(files[0])
		if len(files) > 1 {
			msg = commitwords.FilesSaved.Say(strconv.Itoa(len(files)), place.UserFolder(owner))
		}
		paths := make([]string, len(files))
		for i, fp := range files {
			paths[i] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(fp))
		}
		if err := cn.GitCommit(owner, msg, paths...); err != nil {
			if !cn.CanSeePath(user, files[0]) {
				return cn.unseenNotCommitted(err)
			}
			return pagefiles.WriteFailed(fmt.Sprintf("nothing was changed: %s's changes in their private folder couldn't be committed first", owner), err)
		}
	}
	return nil
}

// CommitDrafts commits every draft in its author's name (CommitMessage: "Save <slug>"),
// before Zonewiki exits idle: who wrote an uncommitted text is only in memory,
// and the next Zonewiki would commit it in the name of whoever writes next. A
// commit that fails is said and stops nothing: the text is in its file.
func (cn *Content) CommitDrafts() {
	if cn.Settings().Users == nil {
		return
	}
	cn.PagesMu.Lock()
	defer cn.PagesMu.Unlock()
	authors := cn.Drafts()
	for _, rel := range tasksyntax.SortedKeys(authors) {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if !cn.IsUncommitted(path) {
			continue
		}
		if err := cn.GitCommit(authors[rel], history.CommitMessage(rel), path); err != nil {
			oplog.Logf("%s's draft of %s couldn't be committed before the exit: %v", authors[rel], rel, err)
		}
	}
}

// CommitAuthorOf: whom a commit of path's uncommitted text names: who
// wrote it if Zonewiki knows, else fallback.
func (cn *Content) CommitAuthorOf(path, fallback string) string {
	if author := cn.DraftAuthor(path); author != "" && cn.Settings().Users != nil {
		return author
	}
	return fallback
}

// Bases: the texts behind recent file hashes (mdtext.ContentHash), so a save that
// sends an older hash can be merged from the text it started from. Two
// lists, so a busy page's auto-saves don't push out the text an idle
// editor started from: the texts handed out (/edit, read_page, a
// conflict's answer) and the texts saves wrote. Each in memory, the most
// recent BaseCount, at most BaseBytes; a hash in neither (an old tab, a
// restart) can't be merged.
type BaseList struct {
	mu    sync.Mutex
	Texts map[string]string
	order []string // oldest first
	size  int
}

var (
	// BaseCount: how many bases a merge keeps at most.
	BaseCount = 200
	// BaseBytes: how many bytes of bases a merge keeps at most.
	BaseBytes = 20 << 20
)

// keep: text as a base for later merges; returns its hash.
func (l *BaseList) keep(text string) string {
	hash := mdtext.ContentHash(text)
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.Texts[hash]; ok {
		// The most recent again.
		l.order = append(slices.DeleteFunc(l.order, func(h string) bool { return h == hash }), hash)
		return hash
	}
	l.Texts[hash] = text
	l.order = append(l.order, hash)
	l.size += len(text)
	for len(l.order) > BaseCount || l.size > BaseBytes && len(l.order) > 1 {
		old := l.order[0]
		l.order = l.order[1:]
		l.size -= len(l.Texts[old])
		delete(l.Texts, old)
	}
	return hash
}

func (l *BaseList) get(hash string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	text, ok := l.Texts[hash]
	return text, ok
}

// KeepBase: a text a save wrote; KeepGivenBase: one handed to an editor
// or an assistant. Both return its hash.
func (cn *Content) KeepBase(text string) string { return cn.WrittenBases.keep(text) }

// KeepGivenBase: KeepBase for a text handed out to be changed (the editor's,
// read_page's), so that a save made from it is merged with what was saved
// since (BaseText).
func (cn *Content) KeepGivenBase(text string) string { return cn.GivenBases.keep(text) }

// BaseText: the text behind hash, if Zonewiki still has it.
func (cn *Content) BaseText(hash string) (string, bool) {
	if text, ok := cn.GivenBases.get(hash); ok {
		return text, true
	}
	return cn.WrittenBases.get(hash)
}

// ErrNoMerge: a merge asked of a wiki without git.
var ErrNoMerge = errors.New("no merge without git")

// MergeText merges two texts that both changed base, line by line: mine
// (the save) and theirs (the file as it is now), with git merge-file, as
// git is there anyway. clean: no line changed on both sides; otherwise
// merged has git's conflict markers, mine labelled yours, theirs
// theirName. Without git: errNoMerge.
func (cn *Content) MergeText(base, theirs, mine, theirName string) (merged string, clean bool, err error) {
	if !cn.Cfg.GitEnabled {
		return "", false, ErrNoMerge
	}
	dir := cn.StatePath("tmp")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", false, err
	}
	var files []string
	defer func() {
		for _, f := range files {
			os.Remove(f)
		}
	}()
	for _, text := range []string{mine, base, theirs} {
		f, err := os.CreateTemp(dir, "merge-*")
		if err != nil {
			return "", false, err
		}
		files = append(files, f.Name())
		_, err = f.WriteString(text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return "", false, err
		}
	}
	r := cn.RunGit("merge-file", "-p", "-L", "yours", "-L", "base", "-L", theirName, "--", files[0], files[1], files[2])
	// The exit code is the number of conflicts, whose markers the text then
	// has; anything else (255, a timeout, a git that didn't start) an error.
	if r.Code != 0 && (r.Code > 127 || !strings.Contains(r.Stdout, "<<<<<<< ")) {
		return "", false, errors.New("git merge-file: " + strings.TrimSpace(r.Stderr))
	}
	return r.Stdout, r.Code == 0, nil
}

// EditorSave is what the editor posts: the text, the file's hash as the
// editor loaded it, the section's range (when editing one), and the page's
// text now (nil: no file).
type EditorSave struct {
	Slug, Path, Text, FileHash string
	Start, End                 int
	Section                    bool
	Current                    *string
}

// ChangedSince: the page changed since the editor loaded it (whole-page edits).
func (s *EditorSave) ChangedSince() bool {
	return s.FileHash != "" && s.Current != nil && mdtext.ContentHash(*s.Current) != s.FileHash
}

// MergeOutcome: an editor's save merged with the file as it is now.
type MergeOutcome struct {
	Content    string // the merged file; not clean: with conflict markers
	Clean      bool   // no line changed on both sides
	Start, End int    // a section edit: the section's range in content
	By         string // whose change it met ("": not known, or no users)
	// The save's own text as a whole page (kept as a base) and, for a
	// section, its range there: an editor typed on meanwhile saves from it
	// next, and that save merges again.
	SentHash           string
	SentStart, SentEnd int
}

// MergeSave merges the editor's save s, made from the text at its hash,
// with the file as it is now: a whole page as it is, a section spliced
// into the text it came from first and merged as a whole page, its new
// range then the section whose heading line is the one the editor's text
// starts with. ok false when there is no merge to make: the file gone, the
// base no longer kept (an old tab, a restart), no git, or (clean) the
// section's heading not there exactly once.
func (cn *Content) MergeSave(s *EditorSave, user access.Asker) (m MergeOutcome, ok bool) {
	if s.Current == nil || s.FileHash == "" {
		return m, false
	}
	base, kept := cn.BaseText(s.FileHash)
	if !kept {
		return m, false
	}
	mine := s.Text
	if s.Section {
		var spliced bool
		if mine, _, m.SentStart, m.SentEnd, spliced = mdtext.SpliceSection(&base, s.FileHash, s.Start, s.End, s.Text); !spliced {
			return m, false
		}
	}
	m.By = cn.OtherAuthor(s.Path, user.Name)
	label := m.By
	if label == "" {
		label = "theirs"
	}
	var err error
	if m.Content, m.Clean, err = cn.MergeText(base, *s.Current, mine, label); err != nil {
		return m, false
	}
	if s.Section && m.Clean {
		if _, m.Start, m.End, ok = render.FindSection(m.Content, 0, render.HeadingKey(mdtext.FirstLine(s.Text))); !ok {
			return m, false
		}
	}
	if m.Clean {
		m.SentHash = cn.KeepBase(mine)
	}
	return m, true
}

// OtherAuthor: who other than user changed path last, as far as Zonewiki
// knows: the draft's author, else the last commit's ("": none, or Zonewiki).
func (cn *Content) OtherAuthor(path, user string) string {
	// A public wiki's visitor learns no user's name ("theirs" in a merge).
	if cn.Settings().Users == nil || user == store.Visitor {
		return ""
	}
	if a := cn.DraftAuthor(path); a != "" {
		if a == user {
			return ""
		}
		if a == store.Visitor {
			return people.VisitorAuthor // a public wiki's visitor, as their commits name them
		}
		return a
	}
	log, err := cn.GitLog(path, 1)
	if err != nil {
		oplog.Logf("who changed %s last: %v", path, err) // not known: no name
	}
	if len(log) > 0 && log[0].Author != user {
		return log[0].Author
	}
	return ""
}

// Leaving a page in conflict: the editor's save on pagehide can't show a
// banner, and writing over the other's change would lose it. So its text
// is kept for its user, in .zone/drafts/<user>/<slug>.json (not a page,
// not in git; "_" without users), with the text it started from, and the
// user's next /edit of the page offers the banner's choices. A save of the
// page by the user takes it away; after leftDraftDays it goes on its own.
type leftDraft struct {
	Content string    `json:"content"` // the whole page as the user left it
	Base    string    `json:"base"`    // the text the editor started from ("": not known)
	At      time.Time `json:"at"`
}

const leftDraftDays = 30

// LeftDraftsDir: the folder of the drafts users left (one folder a user,
// a file a page), in Zonewiki's state folder.
func (cn *Content) LeftDraftsDir() string { return cn.StatePath("drafts") }

// leftDraftPath: the file of user's draft of the page at path.
func (cn *Content) leftDraftPath(user, path string) string {
	if user == "" {
		user = "_"
	}
	rel, _ := cn.WikiRel(path)
	return filepath.Join(cn.LeftDraftsDir(), user, filepath.FromSlash(strings.TrimSuffix(rel, ".md")+".json"))
}

// LeaveDraft keeps content, user's unsaved text of the page at path, made
// from the text base, as their draft left behind, which their next edit of
// the page offers (DraftLeft). Not a visitor's. A draft that can't be
// written is lost, and the log says so.
func (cn *Content) LeaveDraft(user, path, content, base string) {
	if user == store.Visitor {
		// Every visitor of a public wiki is the same one: a draft kept for
		// "them" would be shown to the next, and anyone could fill Zonewiki's
		// folder with them (it isn't counted by storage-max).
		return
	}
	p := cn.leftDraftPath(user, path)
	b, _ := json.Marshal(leftDraft{Content: content, Base: base, At: time.Now()})
	err := os.MkdirAll(filepath.Dir(p), 0o700)
	if err == nil {
		err = os.WriteFile(p, b, 0o600)
	}
	if err != nil {
		oplog.Logf("could not keep the draft left in %s: %v", p, err)
	}
}

// DraftLeft: user's draft of the page at path, if there is one (and not
// too old: then it goes).
func (cn *Content) DraftLeft(user, path string) (*leftDraft, bool) {
	if user == store.Visitor {
		return nil, false // none are kept (LeaveDraft)
	}
	p := cn.leftDraftPath(user, path)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var d leftDraft
	if json.Unmarshal(b, &d) != nil || time.Since(d.At) > leftDraftDays*24*time.Hour {
		os.Remove(p)
		return nil, false
	}
	return &d, true
}

// DropDraft: user saved the page at path; a draft they left is done.
func (cn *Content) DropDraft(user, path string) { os.Remove(cn.leftDraftPath(user, path)) }

// CleanLeftDrafts takes out the drafts older than leftDraftDays (at start).
func (cn *Content) CleanLeftDrafts() {
	_ = filepath.WalkDir(cn.LeftDraftsDir(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > leftDraftDays*24*time.Hour {
				os.Remove(p)
			}
		}
		return nil
	})
}

// ConflictBlocks: the conflict markers' blocks of a merged text, nothing
// around them, separated by "…".
func ConflictBlocks(text string) string {
	var blocks []string
	var block []string
	for _, line := range strings.SplitAfter(text, "\n") {
		switch {
		case strings.HasPrefix(line, "<<<<<<< "):
			block = []string{line}
		case block != nil:
			block = append(block, line)
			if strings.HasPrefix(line, ">>>>>>> ") {
				blocks = append(blocks, strings.Join(block, ""))
				block = nil
			}
		}
	}
	return strings.Join(blocks, "…\n")
}
