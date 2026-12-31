// The wiki's own addresses written out in a text, found and hidden: what a
// page's text for strangers (a share link's) may not name.

package mdtext

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// AnotherPage: the words a stranger reads where a page names one they
// can't open: the same whether it is there, hidden or was never written.
const AnotherPage = "(another page)"

// WikiAddresses finds the wiki's own addresses in a text: one with a host
// of the wiki's before it, and a path alone that names a page, a file, a
// space or a task (AddressesOf).
type WikiAddresses struct {
	hosts  map[string]bool // as hostName gives them
	hosted *regexp.Regexp  // up to the host; nil: no host is known, and any may be the wiki's
}

// addressEnders: what ends an address: a blank, what encloses one and a
// table's "|"; a "]" or "}" it didn't open does too (addressStop). A URL may hold less: a name in it written
// as it is ("/page/müller") is part of it.
const addressEnders = " \t\r\n\f\v<>\"|"

// wikiPathRE: the start of a path of the wiki's that says a name after it.
var wikiPathRE = regexp.MustCompile(`(?i)/(?:page|pages|page-preview|edit|view|history|revision|diff|diff-uncommitted|uncommitted|` +
	`folder|move-folder|append|delete|rename|new|read|watch|tell|promote|relink|restore|restore-deleted|uploads|_assets|_tasks|_deleted|` +
	`spaces|groups|tasks|notes|private|users|search)(?:[/?#]|%2f|%3f|%23)`)

// fileExt: a file's extension, not a version's number ("v1.2 offer.pdf").
const fileExt = `\.(?:[A-Za-z][A-Za-z0-9]{1,7}|7z)`

// spacedFileRE: what follows an address of a file whose name goes on after
// a space ("/_assets/Our plan.pdf"), up to its extension. fileExtRE: a name
// that has it already.
var (
	spacedFileRE = regexp.MustCompile(`^ [^\n<>"|]{0,200}?` + fileExt + `\b`)
	fileExtRE    = regexp.MustCompile(fileExt + `(?:[?#].*)?$`)
)

// AddressesOf: the finder for a wiki that answers at hosts, each as a
// request or a setting has it ("wiki:5080", "https://wiki/"): its port and
// scheme don't count, so any of them is the wiki's. An empty one is left
// out. Where none is left, any host may be the wiki's: an address on any
// with a path of the wiki's is taken for one.
func AddressesOf(hosts []string) *WikiAddresses {
	var names []string
	known := map[string]bool{}
	for _, h := range hosts {
		if h = hostName(h); h != "" {
			known[h] = true
			names = append(names, regexp.QuoteMeta(h))
		}
	}
	if len(names) == 0 {
		return &WikiAddresses{}
	}
	host := `(?:` + strings.Join(names, "|") + `)\.?(?::[0-9]{1,5})?`
	return &WikiAddresses{hosts: known, hosted: regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]{0,30}:[/\\]*|[/\\]{2}|%2f%2f)(?:[^\s/@<>"'()\[\]]{0,200}@)?` + host +
		`|` + host + `(?:[/\\?#]|%2f)`)}
}

// hostName: host without scheme, path, trailing dot and port, lowercased.
func hostName(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}
	host, _, _ = strings.Cut(host, "/")
	if strings.HasPrefix(host, "[") { // an IPv6 address, its colons its own
		inside, _, _ := strings.Cut(host, "]")
		return inside + "]"
	}
	host, _, _ = strings.Cut(host, ":")
	return strings.TrimSuffix(host, ".")
}

// Find: where the wiki's addresses are in text, in order, none overlapping
// another; a sentence's marks after one, and a ")" it didn't open, aren't
// its own. What is part of a longer name ("mywiki.example" for the host
// "wiki.example", another site's "/page/x") is none. One inside a URL (a
// translator's "?u=https://…") is all of that URL: the rest would be a link
// to nowhere.
func (a *WikiAddresses) Find(text string) [][2]int {
	var found [][2]int
	hosted, path := &headWalk{re: a.hosted}, &headWalk{re: wikiPathRE}
	for at := 0; ; {
		m := path.from(text, at)
		if h := hosted.from(text, at); h != nil && (m == nil || h[0] <= m[0]) {
			m = h
		}
		if m == nil {
			return found
		}
		start, end := m[0], m[1]
		host := text[start] != '/' || strings.HasPrefix(text[start:], "//") // not a path alone
		if host && (hostBefore(text, start) || hostAfter(text, end)) || !host && a.hosted != nil && nameEndsAt(text, start) {
			at = start + 1 // part of a longer name
			continue
		}
		end = addressStop(text, start, end)
		start = urlStart(text, at, start)
		found = append(found, [2]int{start, end})
		at = end
	}
}

// headWalk: a pattern's matches in a text, asked for from growing places;
// the last one is kept, so the text is read once.
type headWalk struct {
	re   *regexp.Regexp // nil: none
	last []int
	done bool
}

// from: the first match at or after at; nil: none.
func (w *headWalk) from(text string, at int) []int {
	if w.re == nil || w.done || w.last != nil && w.last[0] >= at {
		return w.last
	}
	w.last = w.re.FindStringIndex(text[at:])
	if w.last == nil {
		w.done = true
		return nil
	}
	w.last[0], w.last[1] = w.last[0]+at, w.last[1]+at
	return w.last
}

// urlStart: where the URL that goes on without a blank to start begins, not
// before from; start where there is none.
func urlStart(text string, from, start int) int {
	run := from + strings.LastIndexAny(text[from:start], addressEnders) + 1
	if m := urlStartRE.FindStringIndex(text[run:start]); m != nil {
		return run + m[0]
	}
	return start
}

var urlStartRE = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*(?::|%3a)(?:/|%2f){2}`)

// Path: the path, with its query and fragment, of target where that is a
// web address on a host of the wiki's written plainly; ok false for any
// other, a path alone among them.
func (a *WikiAddresses) Path(target string) (path string, ok bool) {
	scheme, rest, ok := strings.Cut(target, "//")
	if s := strings.ToLower(scheme); !ok || s != "" && s != "http:" && s != "https:" {
		return "", false
	}
	host, path := rest, "/"
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host, path = rest[:i], rest[i:]
	}
	return path, a.hosts[hostName(host)]
}

// hostBefore: the host that starts at start is the end of another's
// ("mywiki.example"), or a name in another site's path. A scheme's or a
// "//"'s start is none: its host decides.
func hostBefore(text string, start int) bool {
	if strings.HasPrefix(text[start:], "//") || strings.HasPrefix(text[start:], `\\`) || text[start] == '%' {
		return false
	}
	before := text[:start]
	if escaped := strings.ToLower(before[max(0, start-3):]); escaped == "%2f" || escaped == "%40" {
		return false
	}
	if path, ok := strings.CutSuffix(before, "/"); ok {
		return nameEndsAt(path, len(path))
	}
	return nameEndsAt(before, start) || before != "" && strings.IndexByte("-._", before[start-1]) >= 0
}

// hostAfter: the host that ends at end is the start of another's ("wiki"
// in "wiki.example"). One a path follows has its end before it.
func hostAfter(text string, end int) bool {
	last := text[end-1]
	if last != '.' && !nameEndsAt(text, end) {
		return false
	}
	rest := text[end:]
	if last != '.' {
		if strings.HasPrefix(rest, "-") {
			return true
		}
		rest = strings.TrimPrefix(rest, ".")
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// nameEndsAt: a name's letter or digit is before at: what starts there goes
// on from it. Quotes, dashes and blanks, ASCII or not, end a name.
func nameEndsAt(text string, at int) bool {
	r, _ := utf8.DecodeLastRuneInString(text[:at])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// addressStop: the end of the address whose start is text[start:end]: past
// what follows without a blank, and the rest of a file's name with spaces
// in it, before the marks of the sentence.
func addressStop(text string, start, end int) int {
	end = runEnd(text, end)
	end = min(end, start+closesAt(text[start:end], '[', ']'), start+closesAt(text[start:end], '{', '}')) // a label's, TeX's
	addr := text[start:end]
	last := addr[strings.LastIndex(addr, "/")+1:]
	if (strings.Contains(addr, "/_assets/") || strings.Contains(addr, "/uploads/")) && !fileExtRE.MatchString(last) {
		if m := spacedFileRE.FindStringIndex(text[end:]); m != nil {
			end = runEnd(text, end+m[1])
		}
	}
	unopened := strings.Count(text[start:end], ")") - strings.Count(text[start:end], "(")
	for end > start+1 {
		r, n := utf8.DecodeLastRuneInString(text[start:end])
		if r == ')' && unopened > 0 {
			unopened--
		} else if !strings.ContainsRune(".,;:!?*_~'`“”‘’«»‹›…–—", r) {
			break
		}
		end -= n
	}
	return end
}

// runEnd: where what goes on without a blank from end stops.
func runEnd(text string, end int) int {
	if n := strings.IndexAny(text[end:], addressEnders); n >= 0 {
		return end + n
	}
	return len(text)
}

// closesAt: where s closes what it didn't open; len(s) where it doesn't.
func closesAt(s string, open, end byte) int {
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case open:
			depth++
		case end:
			if depth--; depth < 0 {
				return i
			}
		}
	}
	return len(s)
}

// Neutral: text, words and no code, without a name of another page's a link
// says: each [[…]] and each of the wiki's addresses as AnotherPage.
func (a *WikiAddresses) Neutral(text string) string {
	var b strings.Builder
	at := 0
	for _, s := range BracketLinks(text) {
		b.WriteString(text[at:s[0]] + AnotherPage)
		at = s[1]
	}
	return a.Hide(b.String() + text[at:])
}

// Hide: text with each of the wiki's addresses as AnotherPage.
func (a *WikiAddresses) Hide(text string) string {
	var b strings.Builder
	at := 0
	for _, s := range a.Find(text) {
		b.WriteString(text[at:s[0]] + AnotherPage)
		at = s[1]
	}
	return b.String() + text[at:]
}
