// Whether a link's words are its author's, or only the name of what it
// leads to.

package mdtext

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// SaysTarget: words, a link's, are only the name of the page or file at its
// target, or the end of its path, as the editor writes a file's name there
// and an author a page's: both as plainPath has them, with a sign beside the
// name or not ("📄 Offer.pdf"). A folder's index has the folder's name, too.
func SaysTarget(words, target string) bool {
	if scheme, rest, ok := strings.Cut(target, "//"); ok && (scheme == "" || strings.HasSuffix(scheme, ":")) {
		_, target, _ = strings.Cut(rest, "/")
	}
	path := target
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		path = target[:i]
	}
	name, whole := "/"+plainPath(path), "/"+plainPath(target)
	for _, says := range []string{plainPath(words), plainPath(strings.TrimFunc(words, isSign))} {
		if says = "/" + says; says != "/" && (strings.HasSuffix(name, says) || strings.HasSuffix(strings.TrimSuffix(name, "/index"), says) || strings.HasSuffix(whole, says)) {
			return true
		}
	}
	return false
}

var (
	escapedMarkRE = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	lastExtRE     = regexp.MustCompile(fileExt + `$`)
)

// plainPath: s, a path or a name in a text, in one spelling: decoded, in
// lower case, without its extension and what leads up from the page, and
// with one blank for the marks and blanks between two words, as a page
// "our-plan" is called "Our Plan" (SlugDisplayName).
func plainPath(s string) string {
	s = escapedMarkRE.ReplaceAllString(s, "$1")
	if plain, err := url.PathUnescape(s); err == nil {
		s = plain
	}
	s = strings.TrimFunc(strings.ToLower(norm.NFC.String(s)), isMark)
	var parts []string
	for _, part := range strings.Split(lastExtRE.ReplaceAllString(s, ""), "/") {
		if part = strings.Join(strings.FieldsFunc(part, isMark), " "); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/")
}

// isMark: r is a blank or a mark, of punctuation or of a text's style.
func isMark(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsPunct(r) || r == '`' || r == '~'
}

// isSign: r is a mark or a picture, no part of a word.
func isSign(r rune) bool { return isMark(r) || unicode.IsSymbol(r) || r == '\ufe0f' }
