// What git does with text for the wiki: grep over its pages (GrepText),
// a three-way merge of a page's texts (GitMerge), and which files it
// tracks (TrackedFiles).

package store

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
)

// GrepError: why GrepText has no answer: its time limit (TimedOut), what git
// says is wrong with the pattern (Pattern, "" for anything else), git's words (Detail).
type GrepError struct {
	TimedOut        bool
	Pattern, Detail string
}

func (e *GrepError) Error() string {
	if e.TimedOut {
		return "git grep took too long"
	}
	return "git grep failed: " + e.Detail
}

// GrepText: the lines of the pages (.md files) matching the regex pattern
// (PCRE where git has it, else extended: history.GrepTries/GrepFound), in
// the folders given ("" the wiki's top, its pages there but those named in
// leftOutAtTop), never in Zonewiki's own (_…, .…) below them; slugs as
// git names the files. git grep --no-index, so pages not yet committed
// count too, in its own process under history.GrepTimeout; attributes of
// the wiki's tree don't count (ownEnv: a committed "*.md binary" would
// make -I skip every page).
// An error *GrepError where git refused or gave up. No folders: no hits,
// git not run (a pathspec of excludes alone is every file to git).
func (st *Store) GrepText(pattern string, ignoreCase bool, folders, leftOutAtTop []string) ([]history.GrepHit, error) {
	if len(folders) == 0 {
		return nil, nil
	}
	specs, env := grepSpecs(folders, leftOutAtTop), append(st.ownEnv(), "GIT_LITERAL_PATHSPECS=0")
	var r GitResult
	for _, perl := range history.GrepTries() {
		args := []string{"grep", "--no-index", "--no-color", "-I", "-n", "-z", "-E"}
		if perl {
			args[len(args)-1] = "-P"
		}
		if ignoreCase {
			args = append(args, "-i")
		}
		r = st.RunGitEnv(history.GrepTimeout, "", env, append(append(args, "-e", pattern, "--"), specs...)...)
		if r.Code == gitrepo.TimedOut {
			return nil, &GrepError{TimedOut: true}
		}
		if perl && r.Code != 0 && r.Code != 1 && strings.Contains(r.Stderr, "PCRE") {
			continue // this git has no -P: extended regexes instead
		}
		history.GrepFound(perl)
		break
	}
	if r.Code != 0 && r.Code != 1 {
		stderr := strings.TrimSpace(r.Stderr)
		e := &GrepError{Detail: "(" + strconv.Itoa(r.Code) + "): " + stderr}
		if msg, ok := strings.CutPrefix(stderr, "fatal: -e option, "); ok {
			e.Pattern = msg
		}
		return nil, e
	}
	return grepHits(r.Stdout), nil
}

// grepSpecs: GrepText's folders and the names left out at the top as
// pathspecs: patterns (package gitrepo takes paths literally), git's,
// since Zonewiki writes them, a name escaped.
func grepSpecs(folders, leftOutAtTop []string) []string {
	specs := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**"}
	for _, folder := range folders {
		if folder == "" {
			specs = append(specs, ":(glob)*.md")
			for _, name := range leftOutAtTop {
				specs = append(specs, ":(exclude,glob)"+history.GlobEscapeRE.ReplaceAllString(name, `\$0`))
			}
		} else {
			specs = append(specs, ":(glob)"+history.GlobEscapeRE.ReplaceAllString(folder, `\$0`)+"/**/*.md")
		}
	}
	return specs
}

// grepHits: git grep -n -z's rows, those of .md files.
func grepHits(out string) []history.GrepHit {
	var hits []history.GrepHit
	for _, row := range mdtext.SplitLines(strings.ToValidUTF8(out, "\uFFFD")) {
		parts := strings.SplitN(mdtext.LineBody(row), "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		n, err := strconv.Atoi(parts[1])
		slug, ok := strings.CutSuffix(filepath.ToSlash(parts[0]), ".md")
		if err == nil && ok {
			hits = append(hits, history.GrepHit{Slug: slug, Number: n, Line: parts[2]})
		}
	}
	return hits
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
