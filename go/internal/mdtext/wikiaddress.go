// The wiki's own addresses written out in a text, found and hidden: what a
// page's text for strangers (a share link's) may not name.

package mdtext

import (
	"regexp"
	"strings"
)

// AnotherPage: the words a stranger reads where a page names one they
// can't open: the same whether it is there, hidden or was never written.
const AnotherPage = "(another page)"

// WikiAddresses finds the wiki's own addresses in a text: one with a host
// of the wiki's before it, and a path alone that names a page, a file, a
// space or a task (AddressesOf).
type WikiAddresses struct {
	hosts  map[string]bool // as hostName gives them
	hosted *regexp.Regexp  // up to the host; nil: no host is known
}

// addressEnders: what ends an address: a blank, what encloses one, a
// label's "]" and a table's "|". A URL may hold less: a name in it written
// as it is ("/page/müller") is part of it.
const addressEnders = " \t\r\n\f\v<>\"]|"

// wikiPathRE: the start of a path of the wiki's that says a name after it.
var wikiPathRE = regexp.MustCompile(`(?i)/(?:page|edit|view|history|revision|diff|folder|uploads|_assets|_tasks|spaces|groups|tasks)(?:/|%2f)`)

// spacedFileRE: what follows an address of a file whose name goes on after
// a space ("/_assets/Our plan.pdf"), up to its extension.
var spacedFileRE = regexp.MustCompile(`^ [^\n<>"\]|]{0,200}?\.[A-Za-z0-9]{1,8}\b`)

// AddressesOf: the finder for a wiki that answers at hosts, each as a
// request or a setting has it ("wiki:5080", "https://wiki/"): its port and
// scheme don't count, so any of them is the wiki's. An empty one is left
// out.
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
// "wiki.example", another site's "/page/x") is none.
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
		if joinedBefore(text, start) || end < len(text) && nameByte(text[end]) && nameByte(text[end-1]) || goesOn(text, end) {
			at = start + 1 // part of a longer name
			continue
		}
		end = addressStop(text, start, end)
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

// goesOn: the host that ends at end is the start of another's name
// ("wiki" in "wiki.example"): a "." and more of a name around end.
func goesOn(text string, end int) bool {
	if end >= len(text) {
		return false
	}
	if text[end-1] == '.' {
		return nameByte(text[end])
	}
	return text[end] == '.' && nameByte(text[end-1]) && end+1 < len(text) && nameByte(text[end+1])
}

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

// joinedBefore: what starts at start goes on from a name before it. A
// scheme's or a "//"'s start does so harmlessly: its host decides.
func joinedBefore(text string, start int) bool {
	if start == 0 || strings.HasPrefix(text[start:], "//") || strings.HasPrefix(text[start:], `\\`) || text[start] == '%' {
		return false
	}
	before := strings.ToLower(text[max(0, start-3):start])
	if before == "%2f" || before == "%40" {
		return false
	}
	c := text[start-1]
	return nameByte(c) || c == '.' || c == '@' || c == '/' || c == '~'
}

// nameByte: a byte a host's or a path's name goes on with.
func nameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c >= 0x80
}

// addressStop: the end of the address whose start is text[start:end]: past
// what follows without a blank, and the rest of a file's name with spaces
// in it, before the marks of the sentence.
func addressStop(text string, start, end int) int {
	if n := strings.IndexAny(text[end:], addressEnders); n >= 0 {
		end += n
	} else {
		end = len(text)
	}
	if n := strings.IndexByte(text[start:end], '}'); n >= 0 && !strings.Contains(text[start:start+n], "{") {
		end = start + n // TeX's: \href{address}{words}
	}
	addr := text[start:end]
	last := addr[strings.LastIndex(addr, "/")+1:]
	if (strings.Contains(addr, "/_assets/") || strings.Contains(addr, "/uploads/")) && !strings.Contains(last, ".") {
		if m := spacedFileRE.FindStringIndex(text[end:]); m != nil {
			end += m[1]
		}
	}
	unopened := strings.Count(text[start:end], ")") - strings.Count(text[start:end], "(")
	for ; end > start+1; end-- {
		c := text[end-1]
		if c == ')' && unopened > 0 {
			unopened--
		} else if !strings.ContainsRune(".,;:!?*_~'`", rune(c)) {
			break
		}
	}
	return end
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
