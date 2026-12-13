// What git does with text for the wiki: a three-way merge of a page's
// texts (GitMerge, the git side's storage.Merger), and which files it
// tracks (TrackedFiles). The grep over its pages is the git store's
// (gitstore.Grep).

package store

import (
	"context"
	"errors"
	"os"
	"strings"
)

// gitSide: the store's git side, with the optional pieces storage asks
// of a store by type (Merge, Point, Upkeep's): reached through GitSide.
type gitSide struct{ st *Store }

// GitSide: the store's git side, to ask storage.MergerOf,
// storage.RemoteOf and storage.UpkeepOf of: what the git store can do beyond Store, asked of
// it as of any store, never by a type assertion.
func (st *Store) GitSide() any { return gitSide{st} }

// Merge: storage.Merger's, the git side's: GitMerge, where git is there
// (Config.Caps.History; a caller without it merges with textmerge).
func (g gitSide) Merge(_ context.Context, mine, base, theirs, theirName string) (string, bool, error) {
	return g.st.GitMerge(mine, base, theirs, theirName)
}

// GitMerge: the three-way merge of mine and theirs from base (git
// merge-file, labelled yours/base/theirName, the texts in temp files in
// .zone/tmp), with conflict markers where both changed a line (clean
// false); an error where git failed.
func (st *Store) GitMerge(mine, base, theirs, theirName string) (merged string, clean bool, err error) {
	dir := st.StatePath("tmp")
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
	r := st.RunGit("merge-file", "-p", "-L", "yours", "-L", "base", "-L", theirName, "--", files[0], files[1], files[2])
	// The exit code is the number of conflicts, whose markers the text then
	// has; anything else (255, a timeout, a git that didn't start) an error.
	if r.Code != 0 && (r.Code > 127 || !strings.Contains(r.Stdout, "<<<<<<< ")) {
		return "", false, errors.New("git merge-file: " + strings.TrimSpace(r.Stderr))
	}
	return r.Stdout, r.Code == 0, nil
}

// TrackedFiles: those of the files rels (relative to the wiki, with "/")
// git tracks, asked in shares that fit a command line (RunGitShares); an
// error where git couldn't say.
func (st *Store) TrackedFiles(rels []string) (map[string]bool, error) {
	tracked := map[string]bool{}
	if len(rels) == 0 {
		return tracked, nil
	}
	r := st.RunGitShares(rels, "--literal-pathspecs", "ls-files", "-z")
	if r.Code != 0 {
		return nil, errors.New(strings.TrimSpace(r.Stderr))
	}
	for _, rel := range strings.Split(r.Stdout, "\x00") {
		if rel != "" {
			tracked[rel] = true
		}
	}
	return tracked, nil
}
