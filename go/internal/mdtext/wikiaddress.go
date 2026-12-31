// The wiki's own addresses written out in a text, found and hidden: what a
// page's text for strangers (a share link's) may not name.

package mdtext

import (
	"fmt"
	"golang.org/x/text/unicode/norm"
	"regexp"
	"slices"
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
// table's "|"; a "]" or "}" it didn't open does too (addressStop). A
// URL may hold less: a name in it written as it is ("/page/müller") is
// part of it.
const addressEnders = " \t\r\n\f\v<>\"|"

// slash, colon: a "/" and a ":", as they are or percent-encoded, once or
// more often.
const (
	slash = `(?:/|%(?:25)*2f)`
	colon = `(?::|%(?:25)*3a)`
)

// wikiPath: the start of a path of the wiki's that says a name after it.
const wikiPath = slash + `(?:page|pages|page-preview|edit|view|history|revision|diff|diff-uncommitted|uncommitted|` +
	`folder|move-folder|append|delete|rename|new|read|watch|tell|promote|relink|restore|restore-deleted|uploads|_assets|_tasks|_deleted|` +
	`spaces|groups|tasks|notes|private|users|search)(?:[/?#]|%(?:25)*(?:2f|3f|23))`

// localHost: a host that may be the wiki's without its setting saying so, as
// one reached by any address can't list them: an IP address, and a name of
// a home's or an office's own network. bareHost: a name without a dot is
// one only after a "//" or with its port: "src/page/x" is a path.
const (
	localHost = `(?:[0-9]{1,3}(?:\.[0-9]{1,3}){3}|(?:\[|%(?:25)*5b)[0-9a-f.]*` + colon + `[0-9a-z.:%]*(?:\]|%(?:25)*5d)|` +
		`[\p{L}\p{N}_-][\p{L}\p{N}_.-]{0,100}\.(?:internal|local|lan|home\.arpa))\.?`
	bareHost = `[\p{L}\p{N}_-]{1,63}\.?`
	hostUser = `(?:[^\s/@<>"'()\[\]]{0,200}@)?`
	hostPort = `(?:` + colon + `[0-9]*)?`
	unlisted = `(?:(?:[a-z][a-z0-9+.-]{0,30}` + colon + `(?:\\|` + slash + `)+|[/\\]{2}|` + slash + `{2})` + hostUser + `(?:` + localHost + `|` + bareHost + `)` + hostPort +
		`|` + localHost + hostPort + `|` + bareHost + colon + `[0-9]+)` + wikiPath
)

var (
	wikiPathRE  = regexp.MustCompile(`(?i)` + wikiPath)
	unlistedRE  = regexp.MustCompile(`(?i)` + unlisted)
	localHostRE = regexp.MustCompile(`(?i)^(?:` + localHost + `|` + bareHost + `)$`)
	// hostEndedRE: what a pattern matched goes on past the host.
	hostEndedRE = regexp.MustCompile(`(?i)(?:[/\\?#]|%(?:25)*(?:2f|3f|23))$`)
)

// fileExt: a file's extension, not a version's number ("v1.2 offer.pdf").
const fileExt = `\.(?:[A-Za-z][A-Za-z0-9]{1,7}|7z)`

// spacedFileRE: what follows an address of a file whose name goes on after
// a space ("/_assets/Our plan.pdf"), up to its extension. fileExtRE: a name
// that has it already.
var (
	spacedFileRE = regexp.MustCompile(`^ [^\n<>"|]{0,200}?` + fileExt + `(?:_|\b)`)
	fileExtRE    = regexp.MustCompile(fileExt + `(?:[?#].*)?$`)
)

// maxHost: no host's name is longer, in bytes, however it is written (DNS
// allows 253 characters). A request's Host may be a megabyte: slow to decode,
// and more than a pattern can hold.
const maxHost = 1000

// AddressesOf: the finder for a wiki that answers at hosts, each as a
// request or a setting has it ("wiki:5080", "https://wiki/"): its port and
// scheme don't count, so any of them is the wiki's. An empty one is left
// out, and one longer than maxHost. An international one is told in both its
// spellings, whichever is given: as a browser sends it ("xn--…") and as it
// is typed; each is found however a text writes it (hostSpelled). A host nobody has to list (localHost, bareHost) is the wiki's too,
// with a path of the wiki's. Where none is left, any host may be the
// wiki's: an address on any with such a path is taken for one.
func AddressesOf(hosts []string) *WikiAddresses {
	var names []string
	known := map[string]bool{}
	for _, h := range hosts {
		if h = hostName(h); h == "" || len(h) > maxHost {
			continue
		}
		sent := sentHost(h)
		for _, h := range []string{h, typedHost(h), sent, typedHost(sent)} {
			if !known[h] {
				known[h] = true
				names = append(names, h)
			}
		}
	}
	if len(names) == 0 {
		return &WikiAddresses{}
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) }) // "nas.local" before "nas"
	for i, name := range names {
		names[i] = hostSpelled(name)
	}
	host := `(?:` + strings.Join(names, "|") + `)\.?(?::[0-9]*)?`
	return &WikiAddresses{hosts: known, hosted: regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]{0,30}` + colon + `(?:\\|` + slash + `)*|[/\\]{2}|` + slash + `{2})` + hostUser + host +
		`|` + host + `(?:[\\?#]|` + slash + `)`)}
}

// hostDots: what a browser takes for a host's "." (IDNA, RFC 3490 3.1).
const hostDots = ".。．｡"

// hostSpelled: a pattern for the host name as any text may write it that a
// browser reads as name: a character of it percent-encoded, a letter's mark
// as a character of its own ("u\u0308" for "ü"), a dot one of hostDots. For
// use with (?i).
func hostSpelled(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r == '.' {
			b.WriteString(anyOf(hostDots))
			continue
		}
		b.WriteString(`(?:` + anyOf(string(r)))
		if apart := norm.NFD.String(string(r)); apart != string(r) {
			b.WriteString(`|`)
			for _, r := range apart {
				b.WriteString(anyOf(string(r)))
			}
		}
		b.WriteString(`)`)
	}
	return b.String()
}

// anyOf: a pattern for one of chars, as it is or percent-encoded, once or
// more often, a small letter or a capital one.
func anyOf(chars string) string {
	var ways []string
	for _, r := range chars {
		ways = append(ways, regexp.QuoteMeta(string(r)))
	}
	for _, r := range chars {
		for _, r := range slices.Compact([]rune{r, unicode.ToUpper(r)}) {
			code := ""
			for _, c := range []byte(string(r)) {
				code += fmt.Sprintf("%%(?:25)*%02x", c)
			}
			ways = append(ways, code)
		}
	}
	return `(?:` + strings.Join(ways, "|") + `)`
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

// typedHost: host with each part that is in punycode ("xn--mller-kva") as it
// is typed ("müller"); one that is none stays.
func typedHost(host string) string {
	parts := strings.Split(host, ".")
	for i, p := range parts {
		if code, ok := strings.CutPrefix(p, "xn--"); ok {
			if typed, ok := fromPunycode(code); ok {
				parts[i] = typed
			}
		}
	}
	return strings.Join(parts, ".")
}

// sentHost: host with each part typed in other letters than ASCII ("müller")
// as a browser sends it ("xn--mller-kva"), its characters in their usual
// form; one that can't be stays.
func sentHost(host string) string {
	parts := strings.Split(strings.ReplaceAll(strings.ToLower(norm.NFKC.String(host)), "。", "."), ".")
	for i, p := range parts {
		if code, ok := toPunycode(p); ok {
			parts[i] = "xn--" + code
		}
	}
	return strings.Join(parts, ".")
}

// punycodeBias: RFC 3492's bias (its section 6.1) after a character that lay
// delta on, now one of size; first: the text's first.
func punycodeBias(delta, size int, first bool) (bias int) {
	if first {
		delta /= 700
	} else {
		delta /= 2
	}
	delta += delta / size
	for ; delta > 455; bias += 36 {
		delta /= 35
	}
	return bias + 36*delta/(delta+38)
}

// toPunycode: RFC 3492's encoding of text, fromPunycode's other way; ok false
// for one in ASCII alone, which needs none, and for one that isn't UTF-8.
func toPunycode(text string) (code string, ok bool) {
	if strings.ContainsRune(text, utf8.RuneError) { // any byte that is no UTF-8 among them
		return "", false
	}
	runes := []rune(text)
	var out []byte
	for _, r := range runes {
		if r < utf8.RuneSelf {
			out = append(out, byte(r))
		}
	}
	plain := len(out)
	if plain == len(runes) {
		return "", false
	}
	if plain > 0 {
		out = append(out, '-')
	}
	n, delta, bias := rune(utf8.RuneSelf), 0, 72
	for done := plain; done < len(runes); n++ {
		next := rune(unicode.MaxRune)
		for _, r := range runes {
			if r >= n {
				next = min(next, r)
			}
		}
		if delta += int(next-n) * (done + 1); delta > 1<<30 {
			return "", false
		}
		n = next
		for _, r := range runes {
			if r < n {
				delta++
			}
			if r == n {
				out = appendPunycode(out, delta, bias)
				bias = punycodeBias(delta, done+1, done == plain)
				delta = 0
				done++
			}
		}
		delta++
	}
	return string(out), true
}

// punycodeDigits: RFC 3492's digits, by what each is worth.
const punycodeDigits = "abcdefghijklmnopqrstuvwxyz0123456789"

// appendPunycode: out with delta as RFC 3492 writes a number under bias.
func appendPunycode(out []byte, delta, bias int) []byte {
	for k := 36; ; k += 36 {
		t := min(max(k-bias, 1), 26)
		if delta < t {
			return append(out, punycodeDigits[delta])
		}
		out = append(out, punycodeDigits[t+(delta-t)%(36-t)])
		delta = (delta - t) / (36 - t)
	}
}

// fromPunycode: RFC 3492's decoding of code, in small letters, with the
// numbers its section 5 gives; ok false where it is none.
func fromPunycode(code string) (string, bool) {
	var out []rune
	if i := strings.LastIndexByte(code, '-'); i > 0 {
		out, code = []rune(code[:i]), code[i+1:]
	}
	if code == "" {
		return "", false
	}
	n, i, bias := 128, 0, 72
	for first := true; code != ""; first = false {
		was, w := i, 1
		for k := 36; ; k += 36 {
			if code == "" {
				return "", false
			}
			digit := strings.IndexByte(punycodeDigits, code[0])
			code = code[1:]
			t := min(max(k-bias, 1), 26)
			if i += digit * w; digit < 0 || i > 1<<30 {
				return "", false
			}
			if digit < t {
				break
			}
			if w *= 36 - t; w > 1<<24 {
				return "", false
			}
		}
		size := len(out) + 1
		bias = punycodeBias(i-was, size, first)
		if n += i / size; n > unicode.MaxRune {
			return "", false
		}
		i %= size
		out = slices.Insert(out, i, rune(n))
		i++
	}
	return string(out), true
}

// Find: where the wiki's addresses are in text, in order, none overlapping
// another; a sentence's marks after one, and a ")" it didn't open, aren't
// its own. What is part of a longer name ("mywiki.example" for the host
// "wiki.example", another site's "/page/x") is none. One inside a URL (a
// translator's "?u=https://…") is all of that URL: the rest would be a link
// to nowhere.
func (a *WikiAddresses) Find(text string) [][2]int {
	var found [][2]int
	path := &headWalk{re: wikiPathRE}
	hosts := []*headWalk{{re: a.hosted}, {re: unlistedRE, done: a.hosted == nil}}
	for at, past := 0, 0; ; { // past: the end of the last one found
		m, host := path.from(text, at), false
		for _, w := range hosts {
			if h := w.from(text, at); h != nil && (m == nil || h[0] <= m[0]) {
				m, host = h, true
			}
		}
		if m == nil {
			return found
		}
		start, end := m[0], m[1]
		if host && (hostBefore(text, start) || hostAfter(text, start, end)) || !host && a.hosted != nil && (nameEndsAt(text, start) || inOthersPath(text, max(past, start-maxOthersPath), start)) {
			at = start + 1 // part of a longer name
			continue
		}
		end = addressStop(text, start, end)
		start = urlStart(text, at, start)
		found = append(found, [2]int{start, end})
		at, past = end, end
	}
}

// maxOthersPath: how far back another site's URL is looked for: many paths in
// one run would each read all of it.
const maxOthersPath = 300

// inOthersPath: the "/" at start goes on from a name of another site's path
// that ends in a mark ("https://gitlab.example/x/-/edit/y").
func inOthersPath(text string, from, start int) bool {
	return start > from && strings.IndexByte("-_~", text[start-1]) >= 0 && urlStart(text, from, start) < start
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

var urlStartRE = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*(?::|%(?:25)*3a)` + slash + `{2}`)

// Path: the path, with its query and fragment, of target where that is a
// web address of the wiki's (AddressesOf) with its host written plainly; ok false for any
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
	name := hostName(host)
	if at := wikiPathRE.FindStringIndex(path); !a.hosts[name] && (at == nil || at[0] > 0 || !localHostRE.MatchString(name)) {
		return "", false
	}
	return path, true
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

// hostAfter: the host at text[start:end] is the start of another's ("wiki"
// in "wiki.example"). One a path follows has its end before it.
func hostAfter(text string, start, end int) bool {
	last := text[end-1]
	if strings.IndexByte("]:", last) >= 0 || hostEndedRE.MatchString(text[start:end]) {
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

// nameEndsAt: a name's letter or digit, an ASCII one, is before at: what
// starts there goes on from it. Any other character ends a name: Chinese and
// Japanese put no blank between a word and an address. So does a mark's
// percent-encoding ("next%3D").
func nameEndsAt(text string, at int) bool {
	if at == 0 || at >= 3 && markEscapeRE.MatchString(text[at-3:at]) {
		return false
	}
	c := text[at-1]
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// markEscapeRE: a percent-encoded character but a letter or digit.
var markEscapeRE = regexp.MustCompile(`(?i)^%(?:[0189a-f][0-9a-f]|2[0-9a-f]|3[a-f]|[46]0|[57][b-f])$`)

// addressStop: the end of the address whose start is text[start:end]: past
// what follows without a blank, and the rest of a file's name with spaces
// in it, before the marks of the sentence.
func addressStop(text string, start, end int) int {
	end = ownEnd(text, start, end)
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

// ownEnd: runEnd for what starts at start, or before it the "]" (a label's)
// or "}" (TeX's) that it didn't open.
func ownEnd(text string, start, end int) int {
	square, curly := 0, 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '[':
			square++
		case ']':
			square--
		case '{':
			curly++
		case '}':
			curly--
		}
		if square < 0 || curly < 0 || i >= end && strings.IndexByte(addressEnders, text[i]) >= 0 {
			return i
		}
	}
	return len(text)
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
