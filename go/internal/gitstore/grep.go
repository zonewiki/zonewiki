// The git store's grep (storage.Grepper): git grep --no-index over the
// files of a scope's pages, told as pathspecs (grepPathspecs), so that it
// never reads a page outside the scope; its answer read back (grepRead):
// a hit kept only where the rules and the scope take its page, a warning
// of a folder it couldn't open and its error of a page it couldn't read a
// storage.Skipped, any other word of git's a failure.

package gitstore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// grepPerl: whether this git has Perl-style patterns (grep -P, built with
// PCRE); else Grep uses extended regexes (-E). Found out on the first
// grep (grepTries, grepFound).
var grepPerl struct {
	sync.Mutex
	known, perl bool
}

// grepTries: the kinds of pattern a grep tries in turn, Perl-style (true)
// first, until one has found out which this git has (grepFound).
func grepTries() []bool {
	grepPerl.Lock()
	defer grepPerl.Unlock()
	if grepPerl.known {
		return []bool{grepPerl.perl}
	}
	return []bool{true, false}
}

// grepFound: a grep found out whether this git has Perl-style patterns.
func grepFound(perl bool) {
	grepPerl.Lock()
	grepPerl.known, grepPerl.perl = true, perl
	grepPerl.Unlock()
}

// Grep: storage.Grepper's, by git grep --no-index (pages not yet
// committed count too) with PCRE where git has it, else extended
// regexes, in its own process under clientregex.Timeout; the attributes
// of no tree (ownTextEnv: a committed "*.md binary" would make -I skip
// every page), none where the wiki has no repository, as git then
// refuses the variable. git's words in the C locale, so that they are read the same
// everywhere (grepRead).
func (s *Store) Grep(ctx context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	if ask.In.Empty() {
		return nil, nil
	}
	if err := ask.In.Valid(s.rules, storage.PagesOnly); err != nil {
		return nil, err
	}
	specs, err := grepPathspecs(ask.In)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, &storage.GrepError{TimedOut: true}
	}
	env, err := s.grepEnv(ctx)
	if err != nil {
		return nil, err
	}
	var r gitrepo.Result
	for _, perl := range grepTries() {
		args := []string{"grep", "--no-index", "--no-color", "-I", "-n", "-z", "-E"}
		if perl {
			args[len(args)-1] = "-P"
		}
		if ask.IgnoreCase {
			args = append(args, "-i")
		}
		call := gitrepo.Call{Timeout: clientregex.Timeout, Env: env}
		r = gitrepo.Repo{Dir: s.root}.Run(ctx, call, append(append(args, "-e", ask.Pattern, "--"), specs...)...)
		if r.Code == gitrepo.TimedOut {
			return nil, &storage.GrepError{TimedOut: true}
		}
		if perl && r.Code != 0 && r.Code != 1 && strings.Contains(r.Stderr, "PCRE") {
			continue // this git has no -P: extended regexes instead
		}
		grepFound(perl)
		break
	}
	return s.grepRead(r, ask.In)
}

// grepEnv: the environment of Grep's git: pathspecs with magic, git's
// words in the C locale, and the attributes of no tree (ownTextEnv)
// where the wiki has a .git git opens as a repository (git 2.56 refuses
// the variable in a .git folder that is none, as every git does without
// a .git); an error where that can't be told.
func (s *Store) grepEnv(ctx context.Context) ([]string, error) {
	env := []string{"GIT_LITERAL_PATHSPECS=0", "LC_ALL=C"}
	if _, err := os.Lstat(filepath.Join(s.root, ".git")); errors.Is(err, fs.ErrNotExist) {
		return env, nil
	} else if err != nil {
		return nil, fmt.Errorf("gitstore: the wiki's repository: %v", err)
	}
	r := gitrepo.Repo{Dir: s.root}.Run(ctx, gitrepo.Call{Timeout: clientregex.Timeout, Env: env}, "rev-parse", "--git-dir")
	if r.Code == gitrepo.TimedOut {
		return nil, &storage.GrepError{TimedOut: true}
	} else if r.Code == 128 && strings.HasPrefix(r.Stderr, "fatal: not a git repository") {
		return env, nil
	} else if r.Code != 0 {
		return nil, gitFailed("rev-parse", r)
	}
	attrs, err := s.ownTextEnv(ctx)
	if err != nil {
		return nil, err
	}
	return append(env, attrs...), nil
}

// grepPathspecs: git's pathspecs for the pages of in (glob magic, git's:
// package gitrepo takes paths literally; a name escaped, globEscape): a
// part deep its folder's .md files at every depth, one flat those
// directly in it, each rel an In part leaves out as its page's file
// excluded; never what is below Zonewiki's own folders (_…, .…).
// ErrBadScope for a deep part that leaves something out (git's excludes
// can't say "but below this folder": an unseen top page "spaces" would
// hide all of spaces/). An exclude is the whole command's, so a rel one
// part leaves out is left out of every part: fewer hits, never more.
func grepPathspecs(in storage.Scope) ([]string, error) {
	specs := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**"}
	for _, f := range in.Folders() {
		dir := ""
		if f.Folder != "" {
			dir = globEscape(f.Folder) + "/"
		}
		switch {
		case f.Deep && len(f.But) > 0:
			return nil, fmt.Errorf("%w: a grep leaves nothing out of a folder with all below it (%q of %q)", storage.ErrBadScope, f.But, f.Folder)
		case f.Deep:
			specs = append(specs, ":(glob)"+dir+"**/*.md")
		default:
			specs = append(specs, ":(glob)"+dir+"*.md")
		}
		for _, rel := range f.But {
			specs = append(specs, ":(exclude,glob)"+globEscape(rel)+".md")
		}
	}
	return specs, nil
}

// grepWarned: the folder git's warning line names as one it couldn't
// open (in the C locale: "warning: could not open directory '<path>/':
// <why>", the line cut short where the path is too long to say whole:
// the path then as far as it goes, in the same folders); false for any
// other line.
func grepWarned(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "warning: could not open directory '")
	if !ok {
		return "", false
	}
	if i := strings.LastIndex(rest, "': "); i >= 0 {
		rest = rest[:i]
	}
	return strings.TrimSuffix(rest, "/"), rest != ""
}

// grepUnreadRE: git's line for a file it couldn't read (in the C locale:
// "error: failed to stat '<path>': <why>", "error: '<path>': short read").
var grepUnreadRE = regexp.MustCompile(`^error: (?:failed to \w+ )?'(.+)\.md': .`)

// grepSkipped: what git's words on its stderr say it passed over in in, as
// a storage.Skipped (nil none): the folders it couldn't open (grepWarned)
// and the pages it couldn't read (grepUnreadRE), each once, though git
// says some twice; ok false where it says anything else.
func (s *Store) grepSkipped(stderr string, in storage.Scope) (sk *storage.Skipped, ok bool) {
	sk = &storage.Skipped{}
	for _, line := range strings.Split(stderr, "\n") {
		if dir, warned := grepWarned(line); warned {
			if in.Enters(dir) {
				sk.Entries, sk.Folders = append(sk.Entries, line), append(sk.Folders, dir)
			}
		} else if m := grepUnreadRE.FindStringSubmatch(line); m != nil {
			slug := filepath.ToSlash(m[1])
			if s.rules.PageOK(slug) && in.Covers(slug) && !slices.Contains(sk.Unread, slug) {
				sk.Entries, sk.Pages, sk.Unread = append(sk.Entries, line), append(sk.Pages, slug), append(sk.Unread, slug)
			}
		} else if line != "" {
			return nil, false
		}
	}
	if sk.Entries == nil {
		return nil, true
	}
	return sk, true
}

// grepRead: the hits of git grep -n -z's answer r, by slug then line,
// those of pages the rules and in take (git walks every folder, and
// matches the pathspecs as globs, not as the rules do). git grep doesn't
// stop at a folder it can't open or a page it can't read: its word of
// that is a storage.Skipped where in goes into the folder or holds the
// page (else nothing of in was in it), the hits kept (grepSkipped);
// any other word on its stderr, or an exit but 0 (hits) and 1 (none), a
// *storage.GrepError and no hits (Pattern: what git says is wrong with
// the pattern).
func (s *Store) grepRead(r gitrepo.Result, in storage.Scope) ([]storage.GrepHit, error) {
	stderr := strings.TrimSpace(r.Stderr)
	failed := &storage.GrepError{Detail: "(" + strconv.Itoa(r.Code) + "): " + stderr}
	if r.Code != 0 && r.Code != 1 {
		if msg, ok := strings.CutPrefix(stderr, "fatal: -e option, "); ok {
			failed.Pattern = msg
		}
		return nil, failed
	}
	skipped, ok := s.grepSkipped(stderr, in)
	if !ok {
		return nil, failed
	}
	var hits []storage.GrepHit
	// Each hit is its file's name, a NUL, the number, a NUL, the line and a
	// line end: read in that order, as a name may hold a line end itself
	// ("x\nnotes/b.md" is no page's, never read as notes/b's hit).
	for rest := strings.ToValidUTF8(r.Stdout, "\uFFFD"); rest != ""; {
		var name, number, line string
		name, rest, _ = strings.Cut(rest, "\x00")
		number, rest, _ = strings.Cut(rest, "\x00")
		line, rest, _ = strings.Cut(rest, "\n")
		n, err := strconv.Atoi(number)
		slug, ok := strings.CutSuffix(filepath.ToSlash(name), ".md")
		if err == nil && ok && s.rules.PageOK(slug) && in.Covers(slug) {
			hits = append(hits, storage.GrepHit{Slug: slug, Number: n, Line: line})
		}
	}
	slices.SortStableFunc(hits, func(a, b storage.GrepHit) int {
		return cmp.Or(strings.Compare(a.Slug, b.Slug), cmp.Compare(a.Number, b.Number))
	})
	if skipped != nil {
		return hits, skipped
	}
	return hits, nil
}
