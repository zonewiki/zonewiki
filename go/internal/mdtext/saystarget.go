// Whether a link's words are its author's, or only the name of what it
// leads to.

package mdtext

import (
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// SaysTarget: words, a link's, are only the name of the page or file at its
// target, or the end of its path, as the editor writes a file's name there:
// both decoded, without case, with ".md" or not.
func SaysTarget(words, target string) bool {
	if scheme, rest, ok := strings.Cut(target, "//"); ok && (scheme == "" || strings.HasSuffix(scheme, ":")) {
		_, target, _ = strings.Cut(rest, "/")
	}
	says := plainPath(words)
	if says == "" {
		return false
	}
	path := target
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		path = target[:i]
	}
	return strings.HasSuffix("/"+plainPath(path), "/"+says) || strings.HasSuffix("/"+plainPath(target), "/"+says)
}

var (
	escapedMarkRE = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	climbRE       = regexp.MustCompile(`^(?:\.{0,2}/)+`)
	// plainMarks: the marks the render makes nicer, each before what was typed.
	plainMarks = []string{"‘", "'", "’", "'", "“", `"`, "”", `"`, "–", "--", "—", "---", "…", "..."}
)

// plainPath: s, a path or a name in a text, in one spelling, without the
// marks of its style and what leads up from the page.
func plainPath(s string) string {
	s = escapedMarkRE.ReplaceAllString(s, "$1")
	if plain, err := url.PathUnescape(s); err == nil {
		s = plain
	}
	s = strings.ToLower(norm.NFC.String(strings.NewReplacer(plainMarks...).Replace(s)))
	s = strings.Trim(strings.Join(strings.Fields(s), " "), " *_`~\"'")
	return strings.TrimSpace(strings.TrimSuffix(strings.Trim(climbRE.ReplaceAllString(s, ""), "/"), ".md"))
}
