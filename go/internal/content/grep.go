// Grep over the pages a user sees (GrepPages): git grep given only the
// folders and top pages user may read, or a plain match without git.

package content

import (
	"path/filepath"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// grepSpecs: what git grep is told to read for user (GrepPages), as
// pathspecs: the folders of SeenFolders, Zonewiki's own (_…, .…) left out
// below them too, and at the wiki's top its pages but those user doesn't
// see (UnseenAtTop: with users a page named spaces, private or groups is
// no one's). The pathspecs are patterns (package gitrepo takes paths
// literally): git's, since Zonewiki wrote them, a name escaped.
func (cn *Content) grepSpecs(user access.Asker) []string {
	specs := []string{":(exclude,glob)**/_*/**", ":(exclude,glob)**/.*/**"}
	for _, folder := range cn.SeenFolders(user) {
		if folder == "" {
			specs = append(specs, ":(glob)*.md")
			for _, name := range cn.UnseenAtTop(user) {
				specs = append(specs, ":(exclude,glob)"+history.GlobEscapeRE.ReplaceAllString(name, `\$0`))
			}
		} else {
			specs = append(specs, ":(glob)"+history.GlobEscapeRE.ReplaceAllString(folder, `\$0`)+"/**/*.md")
		}
	}
	return specs
}

// GrepPages: every line of every page user sees matching a regex, in file
// order. git matches (git grep --no-index, so pages not yet committed count
// too) in its own process, which a timeout can kill. Without git, the
// pattern is matched as plain text. A pattern git refuses (bad syntax)
// or that takes too long is a refusal.
//
// The regex never reads a file user may not see: git is given only the
// folders of SeenFolders and the pages at the top user sees (grepSpecs).
// Hits it doesn't return still tell: a pattern that gives up on a line
// holding a word (PCRE's match limit, or the timeout) is an error only
// where that word is, so a search over everything, its hits filtered
// after, read other users' pages a guess at a time.
func (cn *Content) GrepPages(user access.Asker, pattern string, ignoreCase bool) ([]history.GrepHit, error) {
	slugs := cn.VisibleSlugs(user)
	var hits []history.GrepHit
	if !cn.Cfg.GitEnabled {
		needle := pattern
		if ignoreCase {
			needle = strings.ToLower(pattern)
		}
		for _, p := range cn.SortedPages() {
			if !slugs[p.Slug] {
				continue
			}
			text, err := pagefiles.ReadText(p.Path)
			if err != nil {
				continue
			}
			for n, line := range mdtext.SplitLines(strings.ToValidUTF8(text, "\uFFFD")) {
				line = mdtext.LineBody(line)
				hay := line
				if ignoreCase {
					hay = strings.ToLower(line)
				}
				if strings.Contains(hay, needle) {
					hits = append(hits, history.GrepHit{Slug: p.Slug, Number: n + 1, Line: line})
				}
			}
		}
		return hits, nil
	}
	tries := history.GrepTries()
	specs := cn.grepSpecs(user)
	var r store.GitResult
	for _, perl := range tries {
		args := []string{"grep", "--no-index", "--no-color", "-I", "-n", "-z", "-E"}
		if perl {
			args[len(args)-1] = "-P"
		}
		if ignoreCase {
			args = append(args, "-i")
		}
		r = cn.RunGitEnv(history.GrepTimeout, "", []string{"GIT_LITERAL_PATHSPECS=0"}, append(append(args, "-e", pattern, "--"), specs...)...)
		if r.Code == gitrepo.TimedOut {
			return nil, refusal.Refuse(msgGrepTookTooLong, int(history.GrepTimeout.Seconds()))
		}
		if perl && r.Code != 0 && r.Code != 1 && strings.Contains(r.Stderr, "PCRE") {
			continue // this git has no -P: extended regexes instead
		}
		history.GrepFound(perl)
		break
	}
	if r.Code != 0 && r.Code != 1 {
		// What is wrong with the pattern itself is the asker's to hear
		// ("-e option, '(': missing closing parenthesis"); anything else
		// (the regex giving up on a line) only that it failed.
		stderr := strings.TrimSpace(r.Stderr)
		if msg, ok := strings.CutPrefix(stderr, "fatal: -e option, "); ok {
			return nil, refusal.Refuse(msgGrepBadPattern, msg)
		}
		oplog.Logf("git grep failed (%d): %s", r.Code, stderr)
		return nil, refusal.Refuse(msgGrepTooHard)
	}
	for _, row := range mdtext.SplitLines(strings.ToValidUTF8(r.Stdout, "\uFFFD")) {
		parts := strings.SplitN(mdtext.LineBody(row), "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		n, err := strconv.Atoi(parts[1])
		slug, ok := strings.CutSuffix(filepath.ToSlash(parts[0]), ".md")
		if err == nil && ok && slugs[slug] { // pages only: not _assets/, _tasks/, …
			hits = append(hits, history.GrepHit{Slug: slug, Number: n, Line: parts[2]})
		}
	}
	return hits, nil
}
