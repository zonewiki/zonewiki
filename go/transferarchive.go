// What an import takes from the archive: unpacked, its repositories' places,
// format, settings file and branches judged, and each history fetched into a
// repository of the import's own and checked out, within --max-size.

package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wikiarchive"
)

// tooBig: the refusal of a wiki bigger than --max-size.
func (r *importRun) tooBig() error {
	return fmt.Errorf("the wiki in the archive takes more than %s (--max-size).", store.FormatSize(r.max))
}

// historyError: the refusal of a history git couldn't read.
func historyError(res store.GitResult) error {
	return fmt.Errorf("the archive's history can't be read: %s", strings.TrimSpace(res.Stderr))
}

// unpack: the archive unpacked, its repositories at a wiki's places
// (archivePlaces), and the branch each had checked out. With the one at
// the top the users' files are those at wiki/.zone/ (readUserFiles).
func (r *importRun) unpack(in io.Reader) error {
	found, err := wikiarchive.Read(in, r.unpacked, r.max)
	if errors.Is(err, wikiarchive.ErrTooBig) && r.max > 0 {
		return r.tooBig()
	} else if err != nil {
		return err
	}
	r.found = found
	if err := archivePlaces(found.Repos); err != nil {
		return err
	}
	r.src = filepath.Join(r.unpacked, wikiarchive.Top)
	r.branches = map[string]string{}
	for _, folder := range found.Repos {
		branch, err := archiveBranch(filepath.Join(r.src, filepath.FromSlash(folder), ".git", "HEAD"))
		if err != nil {
			return inArchiveRepo(folder, err)
		}
		r.branches[folder] = branch
	}
	return nil
}

// archivePlaces: the archive's repositories are where a wiki keeps
// them: one at its top (a wiki kept whole), or each at a store's place
// (place.IsStoreKey: main, a space's name, ~/<user>/<space>) in a
// wiki kept in a store per space. Any other is refused: a repository
// beside the top's, or at no store's place, would land where no store
// reads it, and the wiki would be imported without it.
func archivePlaces(folders []string) error {
	if slices.Equal(folders, []string{""}) {
		return nil
	}
	var shown []string
	for _, folder := range folders {
		shown = append(shown, cmp.Or(folder, "its top"))
	}
	for i, folder := range folders {
		if !place.IsStoreKey(folder) {
			return fmt.Errorf("the wiki in the archive is kept in %s (%s), and %s is no place a wiki keeps a repository at "+
				"(main, a space's name and ~/<user>/<space>): no Zonewiki (%s) would read it there.",
				history.Counted(len(folders), "git repository", "git repositories"), shownNames(shown), shown[i], store.Version)
		}
	}
	return nil
}

// inArchiveRepo: err of the archive's repository in folder, which it
// names where the archive has repositories a space ("": the top's).
func inArchiveRepo(folder string, err error) error {
	if folder == "" {
		return err
	}
	return fmt.Errorf("%s: %w", folder, err)
}

// repoDir: where the repository of the archive in folder is made in the
// stage.
func (r *importRun) repoDir(folder string) string {
	return filepath.Join(r.wiki, filepath.FromSlash(folder))
}

// readSettings: the archive's settings file as the import writes it, and
// what the users kept beside the wiki.
func (r *importRun) readSettings() error {
	if r.found.Config {
		b, err := os.ReadFile(filepath.Join(r.src, people.StateDirName, "config"))
		if err != nil {
			return err
		}
		if r.config, r.users, r.left, err = importedSettings(string(b), r.usersOnly); err != nil {
			return fmt.Errorf("the archive's settings file: %v", err)
		}
	}
	// What the users kept beside the wiki, read now (the unpacked archive
	// goes before the wiki's files come) and written with the settings.
	r.theirs = readUserFiles(r.src, r.users)
	r.spaces = readSpaceFiles(r.src, r.config)
	return nil
}

// archiveFormat: the format of the archive's wiki, judged before
// anything is fetched. One above what this Zonewiki knows a newer Zonewiki
// wrote: refused. Kept in a store per space it is ReposFormat, the one
// format that keeps a repository a space: a list of format 2, from before
// the list said it, is of that one; a list saying another is refused. Kept
// whole, one repository at its top, it is an older wiki's, refused
// (olderWikiError). A format file in the archive's .zone refuses
// (formatFileInState).
func (r *importRun) archiveFormat() error {
	if err := r.formatFileInState(); err != nil {
		return err
	}
	switch n := r.found.WikiFormat; {
	case n > store.WikiFormat:
		return newerFormatError(n, "its list of repositories")
	case slices.Equal(r.found.Repos, []string{""}):
		return r.olderWikiError()
	case r.found.HasWikiFormat && n != store.ReposFormat:
		return fmt.Errorf("the archive says the wiki's files are in format %d, and keeps them in a repository per space, "+
			"which only format %d does: it can't be read as either. Export the wiki again.", n, store.ReposFormat)
	}
	return nil
}

// formatFileInState: the archive's .zone/format (wikiarchive's
// StateFormat), which an export never writes there (its list says the
// format), refused with the format it says, never passed by (one that
// can't be read Read refused).
func (r *importRun) formatFileInState() error {
	name := ".zone/" + wikiarchive.StateFormatName
	switch n := r.found.StateFormat; {
	case n == 0:
		return nil
	case n > store.WikiFormat:
		return newerFormatError(n, name)
	default:
		return fmt.Errorf("the archive holds %s (format %d), which zonewiki export doesn't write there: "+
			"export the wiki again.", name, n)
	}
}

// olderWikiError: why the archive of a wiki kept whole, one repository at
// its top, isn't imported: its format is before ReposFormat, or its list
// says ReposFormat, which no such wiki is in.
func (r *importRun) olderWikiError() error {
	switch n := r.found.WikiFormat; {
	case n == store.ReposFormat:
		return fmt.Errorf("the archive says the wiki's files are in format %d, and keeps them in one repository, "+
			"which only older formats do: it can't be read as either. Export the wiki again.", n)
	case n > 0:
		return fmt.Errorf("the wiki in the archive is in format %d, and this Zonewiki imports format %d only: %s.", n, store.ReposFormat, store.GoUp)
	}
	return fmt.Errorf("the wiki in the archive is in a format before %d, and this Zonewiki imports format %d only: %s.", store.ReposFormat, store.ReposFormat, store.GoUp)
}

// newerFormatError: an archive's wiki in format n, which a newer Zonewiki
// wrote, as where (in the archive) says.
func newerFormatError(n int, where string) error {
	return fmt.Errorf("the wiki in the archive is in format %d (%s), which a newer Zonewiki wrote; this one (%s) knows format %d "+
		"and would misread it. Import it with the newer Zonewiki.", n, where, store.Version, store.WikiFormat)
}

// checkRepoOwners: each of the archive's repositories is one its settings
// and spaces' files list, and none of those files leaves untold whether
// its space is closed (spaceFiles.reposKnown).
func (r *importRun) checkRepoOwners() error { return r.spaces.reposKnown(r.found.Repos, r.users) }

// fetchHistory: each repository's history fetched into one made here
// at its folder (fetchRepo). The size of all of them is checked before
// any files are checked out, and the unpacked archive in the stage goes
// after. A failure in any leaves the stage, which giveUp removes whole:
// never some repositories of the wiki without the rest.
func (r *importRun) fetchHistory() error {
	r.wiki = filepath.Join(r.stage, wikiarchive.Top)
	if err := os.Mkdir(r.wiki, 0o777); err != nil {
		return err
	}
	var files int64
	for _, folder := range r.found.Repos {
		if err := r.fetchRepo(folder); err != nil {
			return inArchiveRepo(folder, err)
		}
		if r.max == 0 {
			continue
		}
		n, err := checkedOutSize(r.stop, r.repoDir(folder))
		if err != nil {
			return inArchiveRepo(folder, err)
		}
		if files += n; r.found.Bytes+files > r.max {
			return r.tooBig()
		}
	}
	for _, folder := range r.found.Repos {
		if res := transferGit(r.stop, gitrepo.Repo{Dir: r.repoDir(folder)}, "reset", "--hard", "--quiet"); res.Code != 0 {
			return inArchiveRepo(folder, historyError(res))
		}
	}
	if r.work == "" {
		_ = os.RemoveAll(r.unpacked) // its room, before the wiki's own files take theirs
	}
	return nil
}

// fetchRepo: the history of the archive's repository in folder fetched
// into one made here, at its folder in the stage: what git runs and reads
// is this one's config, never the archive's.
func (r *importRun) fetchRepo(folder string) error {
	dir, branch := r.repoDir(folder), r.branches[folder]
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	for _, step := range [][]string{
		{"init", "--quiet"},
		// A link in the history is checked out as a file that names its
		// target: nothing in the wiki's folder points out of it.
		{"config", "core.symlinks", "false"},
		{"check-ref-format", branch},
		{"-c", "transfer.fsckObjects=true", "fetch", "--quiet", "--no-tags", "--update-head-ok",
			filepath.Join(r.src, filepath.FromSlash(folder), ".git"), "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*"},
		{"rev-parse", "--verify", "--quiet", branch + "^{commit}"},
		{"symbolic-ref", "HEAD", branch},
	} {
		if res := transferGit(r.stop, gitrepo.Repo{Dir: dir}, step...); res.Code != 0 {
			if step[0] == "rev-parse" {
				return fmt.Errorf("the archive's repository has no commit on its branch %s.", strings.TrimPrefix(branch, "refs/heads/"))
			}
			return historyError(res)
		}
	}
	// Before the checkout: a .gitattributes in the history does nothing,
	// so a file takes the room checkedOutSize counts, and no filter of the
	// host's git config runs on it.
	return history.KeepFilesAsStored(dir, false)
}

// headRE: what .git/HEAD says when a branch is checked out.
var headRE = regexp.MustCompile(`^ref: (refs/heads/[^\s]+)\s*$`)

// archiveBranch: the branch the archive's repository had checked out, as a
// ref: the one whose files become the wiki's.
func archiveBranch(head string) (string, error) {
	b, err := os.ReadFile(head)
	if err != nil {
		return "", err
	}
	m := headRE.FindStringSubmatch(string(b))
	if m == nil || len(b) > 1024 {
		return "", errors.New("the archive's repository has no branch checked out (its HEAD names none)")
	}
	return m[1], nil
}

// checkedOutSize: how many bytes the files of the commit at HEAD take once
// they are checked out, asked before they are: a history compresses, so a
// small one can hold files far bigger than itself.
func checkedOutSize(stop *transferStop, wiki string) (int64, error) {
	r := transferGit(stop, gitrepo.Repo{Dir: wiki}, "ls-tree", "-r", "-l", "HEAD")
	if r.Code != 0 {
		return 0, fmt.Errorf("the archive's history can't be read: %s", strings.TrimSpace(r.Stderr))
	}
	var total int64
	for _, line := range strings.Split(r.Stdout, "\n") {
		// "<mode> blob <sha> <size>\t<path>"; a submodule's line has "-".
		meta, _, _ := strings.Cut(line, "\t")
		if f := strings.Fields(meta); len(f) == 4 {
			if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
				total += n
			}
		}
	}
	return total, nil
}
