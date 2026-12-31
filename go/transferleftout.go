// What an export's archive is without, or an import of it will be: drafts
// waiting in the editor, what git doesn't hold as it is (changes not
// committed, ignored or marked files, repositories inside a space), files
// committed while it was copied, files too big; told on stderr and listed in
// the archive.

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
)

// leftOutHead: how the archive's list of what it is without begins
// (addLeftOut).
const leftOutHead = "What this export of the wiki left out, or an import of this archive will leave out: the texts and files named below, each as it says there.\n\n"

// leftOutKind: one kind of thing the archive is without: a line for stderr
// (short), which names the first three and counts the rest, and for the
// archive's list, which names each, the sentence they stand under (whole)
// and all their names; untold where something couldn't be read or looked
// into, so that these may not be all.
type leftOutKind struct {
	short, whole string
	names        []string
	untold       bool
}

// asUntold: k, of what couldn't be read or looked into.
func (k leftOutKind) asUntold() leftOutKind { k.untold = true; return k }

// leftOutNames: the kind that says is said of names, with what to do about
// them; more is said after the short form's names alone.
func leftOutNames(says string, names []string, more, todo string) leftOutKind {
	return leftOutKind{short: says + ": " + shownNames(names) + more + ". " + todo, whole: says + ". " + todo, names: names}
}

// addLeftOut: what the archive is without (leftOutKinds), for stderr once
// it is written (report) and, every name of it, as a file in it, for
// whoever gets the archive alone: a hosted wiki's owner, who may delete the
// wiki next. No file where nothing was left out. The file says no path of
// this computer (withoutHostPaths), as the archive doesn't (cloneWiki). It
// isn't cut: git's answer, held whole already, is as long.
func (r *exportRun) addLeftOut(wk *wiki.Wiki) error {
	var err error
	if r.leftOut, err = r.leftOutKinds(wk); err != nil {
		return err
	}
	var list strings.Builder
	for _, left := range r.usersOut { // stderr has it already, as the log
		fmt.Fprintf(&list, "Zonewiki: %s\n", oneLine(withoutHostPaths(wk.Store.Cfg.Data, left)))
	}
	for _, kind := range r.leftOut {
		fmt.Fprintf(&list, "zonewiki export: %s\n", kind.whole)
		for _, name := range kind.names {
			fmt.Fprintf(&list, "  %s\n", oneLine(name))
		}
	}
	if list.Len() == 0 {
		return nil
	}
	if err := atomicfile.WriteOwnerOnly(filepath.Join(r.clone, wikiarchive.LeftOutName), leftOutHead+oplog.Printable(list.String())); err != nil {
		return fmt.Errorf("the archive's list of what isn't in it couldn't be written: %w", err)
	}
	return nil
}

// quotedPathRE: a path from the root as git quotes one in what it says,
// and in it the last name.
var quotedPathRE = regexp.MustCompile(`'/(?:[^']*/)?([^'/]+)/?'`)

// withoutHostPaths: said, an error of git's or of a read, with what is in
// the wiki's folder data named from there, and of any other path git
// quotes (a git store kept elsewhere) the last name alone.
func withoutHostPaths(data, said string) string {
	said = strings.NewReplacer("'"+data+"/", "'", " "+data+"/", " ").Replace(said)
	return quotedPathRE.ReplaceAllString(said, "'$1'")
}

// leftOutKinds: what the archive is without, or an import of it will be:
// none where that is nothing. An error where the copy itself can't be read.
func (r *exportRun) leftOutKinds(wk *wiki.Wiki) ([]leftOutKind, error) {
	// In this order: a draft its user saves meanwhile is a change git is asked
	// about after it, and that one committed meanwhile committedSince's.
	kinds := draftKinds(wk)
	kinds = append(kinds, notInGitKinds(wk, r.stop, r.tmp)...)
	since, err := r.committedSinceKinds(wk)
	if err != nil {
		return nil, err
	}
	kinds = append(kinds, since...)
	if n := len(r.tooBig); n > 0 {
		kinds = append(kinds, leftOutKind{
			short: fmt.Sprintf("%s %s too big to take along, and isn't in the export: copy it by hand.",
				shownNames(r.tooBig), map[bool]string{true: "is", false: "are"}[n == 1]),
			whole: history.Counted(n, "file is", "files are") + " too big to take along, and not in the export. Copy such a file by hand.",
			names: r.tooBig})
	}
	plain := func(before, after string) { // around the archive's word: in the list "this file" would be the list
		kinds = append(kinds, leftOutKind{short: before + " this file " + after, whole: before + " this archive " + after})
	}
	if slices.Contains(r.tooBig, people.SpaceFileName(place.MainSpaceFile)) {
		plain("where", "is imported, the main space is no one's until an admin says who is in it.")
	}
	for _, left := range r.behind {
		plain("an import of", "leaves out "+left+".")
	}
	return kinds, nil
}

// draftKinds: the texts users left in the editor that still wait for them
// (WaitingDrafts), each by its file, its user and its page, and the folders
// of such texts that can't be looked into.
func draftKinds(wk *wiki.Wiki) (kinds []leftOutKind) {
	drafts, unread := wk.WaitingDrafts()
	var names []string
	damaged := false
	for _, d := range drafts {
		says := "of the page " + d.Page
		if d.User != "" {
			says = d.User + "'s, " + says
		}
		if d.Unread != "" {
			says += "; it can't be read: " + d.Unread
			damaged = true
		}
		names = append(names, d.File+" ("+says+")")
	}
	if n := len(names); n > 0 {
		kind := leftOutNames(
			history.Counted(n, "text left unsaved in the editor isn't", "texts left unsaved in the editor aren't")+" in the export", names, "",
			"Whose text it is opens the page's editor, which offers it: Keep mine or Merge by hand puts it into the page, Reload theirs into the page's history. Then export again, or copy the file by hand.")
		kind.untold = damaged
		kinds = append(kinds, kind)
	}
	if len(unread) > 0 {
		kinds = append(kinds, leftOutNames("whether more texts were left unsaved in the editor can't be told, and none of these folders is in the export", unread, "",
			"Make them readable (a link: put what it leads to in its place) and export again, or copy them by hand.").asUntold())
	}
	return kinds
}

// notInGitKinds: which files of the wiki the archive is without, as git
// doesn't hold them (notInGit, which has stop and tmp): those to commit, those whose
// changes git was told not to look at, and those no commit brings along, as
// git ignores them or they are another repository's.
func notInGitKinds(wk *wiki.Wiki, stop *transferStop, tmp string) (kinds []leftOutKind) {
	held, err := notInGit(wk, stop, tmp)
	if err != nil {
		says := "which files git doesn't hold (changes not committed yet, files git ignores), and so aren't in the export, can't all be told"
		kinds = append(kinds, leftOutKind{says + ": " + err.Error(), says + ":", held.untold, true})
	}
	if n := len(held.pending); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file holds changes", "files hold changes")+" that aren't committed yet, and those changes aren't in the export",
			held.pending, "",
			"Zonewiki commits a page's text at Done or at its next change: open and save what should come along, then export again."))
	}
	if n := len(held.marked); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file holds changes", "files hold changes")+" that git was told not to look at (assume-unchanged, skip-worktree), and those changes aren't in the export",
			held.marked, "",
			"To take them along, take the marks off in the space's folder (git update-index --no-assume-unchanged FILE, then git update-index --no-skip-worktree FILE), commit the file and export again, or copy it by hand."))
	}
	if n := len(held.ignored); n > 0 {
		more := ""
		if n > 3 {
			more = " (git status --ignored in a space's folder lists them)"
		}
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file that git ignores (.gitignore) isn't", "files that git ignores (.gitignore) aren't")+" in the export, and committing (Done) won't change that",
			held.ignored, more,
			"To take such a file along, take the line that names it out of .gitignore (git check-ignore -v FILE says which line, and where a rule is kept elsewhere), commit the file and export again, or copy it by hand."))
	}
	if n := len(held.repos); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "git repository is", "git repositories are")+" inside a space's folder, and committing takes none of the files there, so they aren't in the export",
			held.repos, "",
			"Copy such a folder by hand, or move its files to a folder of the space that is no repository, commit them and export again."))
	}
	return kinds
}

// committedSinceKinds: the files committed since the copy was made
// (committedSince), which the archive has as they were then, or not at all.
func (r *exportRun) committedSinceKinds(wk *wiki.Wiki) (kinds []leftOutKind, err error) {
	files, untold, err := r.committedSince(wk.Store.Cfg.Data)
	if err != nil {
		return nil, err
	}
	if len(untold) > 0 {
		kinds = append(kinds, leftOutNames("which files changed while the export was made can't all be told", untold, "", "Export again.").asUntold())
	}
	if n := len(files); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file", "files")+" changed while the export was made, and those changes aren't in it", files, "",
			"Export again to take them along, best when fewer people write in the wiki."))
	}
	return kinds, nil
}

// notHeld: the wiki's files a clone, and so an export, is without, each
// named from the wiki's folder: pending, with changes not committed yet (an
// auto-save, an edit on disk, a new file); ignored, those git ignores and
// doesn't track, of what may be content (ignoredTold); repos, the git
// repositories inside a space's folder, none of whose files a commit takes
// (at most a gitlink, the name of a commit of theirs); marked, with changes
// git was told not to look at (unmarkedIndex); untold, a line for
// each reason why these aren't all, without this computer's paths.
type notHeld struct{ pending, ignored, repos, marked, untold []string }

// notInGit: what of the wiki git doesn't hold as it is, in each of its
// repositories. Read without taking git's locks (no git call does:
// gitrepo), which a running Zonewiki's commits need; an index of its own,
// where it needs one (unmarkedIndex), is in the folder tmp ("": the
// system's for such files) as long as it runs. An error where the
// repositories can't be told, or git couldn't look everywhere, beside the
// files it found: never "none".
func notInGit(wk *wiki.Wiki, stop *transferStop, tmp string) (notHeld, error) {
	var held notHeld
	repos, err := exportRepos(wk)
	if err != nil {
		held.untold = []string{err.Error()}
		return held, err
	}
	var failed []error
	for _, repo := range repos {
		// said: what git said against its answer r to the command.
		said := func(command string, r store.GitResult) {
			why := strings.TrimSpace(r.Stderr)
			if r.Code != 0 && why == "" {
				why = fmt.Sprintf("exit code %d", r.Code)
			}
			if why == "" { // with exit code 0 too: a folder it couldn't open is only a warning
				return
			}
			failed = append(failed, fmt.Errorf("git %s in %s: %s", command, repo.dir, shownNames(strings.Split(why, "\n"))))
			for _, line := range strings.Split(withoutHostPaths(wk.Store.Cfg.Data, why), "\n") {
				held.untold = append(held.untold, fmt.Sprintf("git %s in %s: %s", command, cmp.Or(repo.folder, "the wiki's folder"), line))
			}
		}
		folder := ""
		if repo.folder != "" {
			folder = repo.folder + "/"
		}
		// -z: each name as it is, never git's quoted text ("K\303\274ndigung.md").
		listed := transferGit(stop, gitrepo.Repo{Dir: repo.dir}, "-c", noSparseHint, "ls-files", "--stage", "-v", "-z")
		said("ls-files", listed)
		marked := held.addListed(folder, repo.dir, listed.Stdout)
		asked := gitrepo.Repo{Dir: repo.dir}
		if listed.Code == 0 && slices.Contains(slices.Collect(maps.Values(marked)), true) { // of a list cut short the rest would look deleted
			var index string
			var r store.GitResult
			stop.unlessStopped(func() { index, r = unmarkedIndex(stop.context(), repo.dir, tmp, listed.Stdout) })
			said("update-index", r)
			if r.Code == 0 {
				asked.Env = []string{"GIT_INDEX_FILE=" + index}
				defer os.RemoveAll(filepath.Dir(index))
			}
		}
		// No renames, so each entry is one name; each ignored file, not its folder.
		status := transferGit(stop, asked, "-c", noSparseHint, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames", "--ignored=traditional")
		said("status", status)
		rules := wk.Access.SpaceStoreRules(string(repo.key))
		for _, entry := range strings.Split(status.Stdout, "\x00") {
			if why := unreadMarked(repo.dir, marked, entry); why != nil { // git calls it changed
				line := fmt.Sprintf("%s can't be read (%v), so whether it holds changes isn't known", oneLine(folder+entry[3:]), atomicfile.WithoutPath(why))
				failed, held.untold = append(failed, errors.New(line)), append(held.untold, line)
				continue
			}
			held.addStatus(folder, rules, marked, entry)
		}
	}
	return held, errors.Join(failed...)
}

// noSparseHint: git's setting that keeps its hint on a sparse index read whole
// off stderr, where notInGit takes any word for a part git couldn't look at.
const noSparseHint = "advice.sparseIndexExpanded=false"

// unreadMarked: why the file of the repository dir that an entry of git status
// calls changed can't be read, one git was told not to look at (marked):
// git, which compares its text, says changed of any it can't open. nil for
// one that can be read or isn't a file.
func unreadMarked(dir string, marked map[string]bool, entry string) error {
	if len(entry) <= 3 || entry[:2] != " M" || !marked[entry[3:]] {
		return nil
	}
	path := filepath.Join(dir, filepath.FromSlash(entry[3:]))
	if at, err := os.Lstat(path); err == nil && !at.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// addListed adds the repositories that git ls-files --stage -v names in the
// repository dir at folder ("H 160000 <commit> 0\t<path>": one committed as a
// gitlink is no change to git status). marked: the files git was told not to
// look at, by name; false for one marked skip-worktree that isn't in the
// folder: a sparse checkout's, which the history holds.
func (h *notHeld) addListed(folder, dir, listed string) (marked map[string]bool) {
	marked = map[string]bool{}
	for _, entry := range strings.Split(listed, "\x00") {
		meta, name, ok := strings.Cut(entry, "\t")
		tag, meta, _ := strings.Cut(meta, " ")
		skipped := strings.EqualFold(tag, "S") // skip-worktree; a small letter: assume-unchanged
		switch {
		case !ok:
		case strings.HasPrefix(meta, "160000 "):
			h.repos = append(h.repos, folder+name+"/")
		case skipped || tag != strings.ToUpper(tag):
			_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
			gone := errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
			marked[name] = !skipped || !gone
		}
	}
	return marked
}

// unmarkedIndex: an index of the repository dir, in a folder of its own in
// tmp, with the files listed (git ls-files --stage -v -z) and no mark on any,
// so that git status looks at them all; the repository's own keeps the marks.
// r: git's answer, no index where its Code isn't 0. It writes into tmp, which
// a stop removes: run by unlessStopped, and ended by ctx.
func unmarkedIndex(ctx context.Context, dir, tmp, listed string) (index string, r store.GitResult) {
	own, err := os.MkdirTemp(tmp, "zonewiki-index-")
	if err != nil { // without tmp's path: the archive's list says it too
		return "", store.GitResult{Code: 1, Stderr: "no folder for an index of the export's own: " + atomicfile.WithoutPath(err).Error()}
	}
	index, err = filepath.Abs(filepath.Join(own, "index")) // git runs in dir
	if err != nil {
		os.RemoveAll(own)
		return "", store.GitResult{Code: 1, Stderr: err.Error()}
	}
	var entries strings.Builder
	for _, entry := range strings.SplitAfter(listed, "\x00") {
		_, untagged, _ := strings.Cut(entry, " ")
		entries.WriteString(untagged)
	}
	// An entry put in has no mark, unless the user's settings give it one; nor
	// is a part of the index split off, into the repository.
	r = gitrepo.Repo{Dir: dir, Env: []string{"GIT_INDEX_FILE=" + index}}.Run(ctx,
		gitrepo.Call{Timeout: transferTimeout, Input: entries.String()},
		"-c", "core.ignoreStat=false", "-c", "core.splitIndex=false", "update-index", "-z", "--index-info")
	if r.Code != 0 {
		os.RemoveAll(own)
	}
	return index, r
}

// addStatus adds what an entry of git status names, in a store held to
// rules at folder ("" or ending in "/"), whose files marked git was told not
// to look at (addListed).
func (h *notHeld) addStatus(folder string, rules storage.NameRules, marked map[string]bool, entry string) {
	if len(entry) <= 3 {
		return
	}
	name, isIgnored := entry[3:], entry[0] == '!'
	there, isMarked := marked[name]
	switch {
	case isMarked && !there && entry[:2] == " D": // a sparse checkout's
	case isIgnored && !ignoredTold(rules, name):
	case strings.HasSuffix(name, "/"): // a repository, which git doesn't look into
		h.repos = append(h.repos, folder+name)
	case isIgnored:
		h.ignored = append(h.ignored, folder+name)
	case isMarked:
		h.marked = append(h.marked, folder+name)
	default:
		h.pending = append(h.pending, folder+name)
	}
}

// ignoredTold: the ignored file name of a store held to rules is one an
// export names: a page, an upload or a task file, as the store tells them,
// or a markdown file whose name the wiki refuses as a page's
// (refusedPage), a text all the same; no editor's backup, temp file or
// other file put there by hand. A name that
// ends in "/" is a repository inside the store, which git doesn't look
// into: told as a markdown file in it would be.
func ignoredTold(rules storage.NameRules, name string) bool {
	if strings.HasSuffix(name, "/") {
		name += "page.md"
	}
	kind := storage.KindOf(rules, name)
	return kind == storage.KindPage || kind != storage.KindOther && rules.FileOK(name) || refusedPage(rules, name)
}

// refusedPage: name is a markdown file's, whatever the page rule says of
// it (a folder "_old", a "\" in it, ".MD"), and not in what the store or
// git keeps for itself (CleanRel, which refuses a "\" anywhere too).
func refusedPage(rules storage.NameRules, name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".md") && rules.CleanRel(strings.ReplaceAll(name, `\`, "_"))
}
