// The wiki's own addresses written out in a text, found and hidden: what a
// page's text for strangers (a share link's) may not name.

package mdtext

import (
	"fmt"
	"golang.org/x/text/unicode/norm"
	"regexp"
	"slices"
	"strconv"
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
	// hostEndedRE: what a pattern matched goes on past the host, or ends it
	// for certain: with its port, an IPv6 address's "]", or a "。", which ends
	// a sentence too.
	hostEndedRE = regexp.MustCompile(`(?i)(?:[/\\?#\]。．｡]|%(?:25)*(?:2f|3f|23|5d)|` + colon + `[0-9]*)$`)
	hostDotRE   = regexp.MustCompile(`(?i)` + hostDot + `$`)
	// hostOpenedRE: a host's start that no name goes on to: a "//", and an
	// IPv6 address's "[".
	hostOpenedRE = regexp.MustCompile(`(?i)^(?://|\\\\|\[|%(?:25)*(?:2f|5b))`)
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

// maxHost: no host's name is longer as a browser sends it (DNS). A request's
// Host may be a megabyte: slow to decode, and more than a pattern can hold.
const maxHost = 253

// AddressesOf: the finder for a wiki that answers at hosts, each as a
// request or a setting has it ("wiki:5080", "https://wiki/"): its port and
// scheme don't count, so any of them is the wiki's. An empty one is left
// out, and one longer than maxHost. An international one is told in both its
// spellings, whichever is given: as a browser sends it ("xn--…") and as it
// is typed; each is found however a text writes it (hostText, hostSpelled).
// A host nobody has to list (localHost, bareHost) is the wiki's too, with a
// path of the wiki's. Where none is left, any host may be the wiki's: an
// address on any with such a path is taken for one.
func AddressesOf(hosts []string) *WikiAddresses {
	var names []string
	known := map[string]bool{}
	for _, h := range hosts {
		if h = hostName(h); h == "" || len(h) > maxHost*utf8.UTFMax { // too long for any spelling
			continue
		}
		sent := sentHost(h)
		if len(sent) > maxHost || asHostText(h).text == "" { // "": of what nobody sees alone
			continue
		}
		for _, h := range []string{h, typedHost(h), sent, typedHost(sent)} {
			if !known[h] {
				known[h] = true
				names = append(names, asHostText(h).text)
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
	host := `(?:` + strings.Join(slices.Compact(names), "|") + `)` + hostDot + `?` + hostPort
	return &WikiAddresses{hosts: known, hosted: regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]{0,30}` + colon + `(?:\\|` + slash + `)*|[/\\]{2}|` + slash + `{2})` + hostUser + host +
		`|` + host + `(?:[\\?#]|` + slash + `)`)}
}

// hostDot: what a browser takes for a host's "." (IDNA, RFC 3490 3.1), in a
// hostText.
const hostDot = `(?:[.。．｡]|%(?:25)*2e)`

// hostSpelled: a pattern for the host name as a hostText may have it: an
// ASCII character as it is or percent-encoded, once or more often, a
// letter's mark as a character of its own ("u\u0308" for "ü"), a dot any
// hostDot. For use with (?i).
func hostSpelled(name string) string {
	var b strings.Builder
	for _, r := range name {
		plain := regexp.QuoteMeta(string(r))
		if r == '.' {
			b.WriteString(hostDot)
		} else if r < utf8.RuneSelf {
			fmt.Fprintf(&b, `(?:%s|%%(?:25)*(?:%02x|%02x))`, plain, r, unicode.ToUpper(r))
		} else if apart := norm.NFD.String(string(r)); apart != string(r) {
			b.WriteString(`(?:` + plain + `|` + hostSpelled(apart) + `)`)
		} else {
			b.WriteString(plain)
		}
	}
	return b.String()
}

// hostText: a text as a browser reads a host in it, for the patterns of
// hosts: a percent-encoded character that isn't ASCII as itself, another form
// of a letter as that letter ("ｗ" as "w"), and what nobody sees in a name
// (a soft hyphen, a zero-width space) left out. from and to: where in the
// text what each of its bytes stands for starts and ends; nil: the two are
// the same.
type hostText struct {
	text     string
	from, to []int32
}

// asHostText: text as a hostText.
func asHostText(text string) hostText {
	var out []byte
	var from, to []int32
	changed := false
	for at := 0; at < len(text); {
		r, n := utf8.DecodeRuneInString(text[at:])
		if r == '%' {
			if coded, size := encodedRune(text[at:]); size > 0 {
				r, n = coded, size
			}
		}
		as := text[at : at+n]
		if r >= utf8.RuneSelf && (r != utf8.RuneError || n > 1) { // no byte that is no UTF-8
			as = inHost(r)
		}
		if !changed && as != text[at:at+n] {
			changed = true
			out = append(make([]byte, 0, len(text)), text[:at]...)
			for i := range at {
				from, to = append(from, int32(i)), append(to, int32(i+1))
			}
		}
		if changed {
			out = append(out, as...)
			for range len(as) {
				from, to = append(from, int32(at)), append(to, int32(at+n))
			}
		}
		at += n
	}
	if !changed {
		return hostText{text: text}
	}
	return hostText{string(out), from, to}
}

// find: the first match of re that starts at or after at, a place in the
// text h is of, as places there.
func (h hostText) find(re *regexp.Regexp, at int) []int {
	if h.from != nil {
		at, _ = slices.BinarySearch(h.from, int32(at))
	}
	m := re.FindStringIndex(h.text[at:])
	if m == nil {
		return nil
	}
	m[0], m[1] = m[0]+at, m[1]+at
	if h.from != nil {
		m[0], m[1] = int(h.from[m[0]]), int(h.to[m[1]-1])
	}
	return m
}

// inHost: what a browser makes of r, no ASCII character, in a host (the URL
// standard's mapping, UTS 46): nothing of one nobody sees, and another form
// of a letter as that letter; any other stays. More are left out here than
// there, where some make the host none: a name with one is better hidden.
func inHost(r rune) string {
	if unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) {
		return ""
	}
	as := norm.NFKC.String(string(r))
	if strings.ContainsFunc(as, func(r rune) bool { return r != '-' && !unicode.In(r, unicode.L, unicode.M, unicode.N) }) {
		return string(r) // a mark or a blank may end an address
	}
	return as
}

// encodedRune: the character, none of ASCII, that text starts with
// percent-encoded, once or more often, and its length there; 0: none.
func encodedRune(text string) (r rune, size int) {
	var coded []byte
	for len(coded) < utf8.UTFMax && strings.HasPrefix(text[size:], "%") {
		at := size + 1
		for strings.HasPrefix(text[at:], "25") {
			at += 2
		}
		if len(text) < at+2 {
			break
		}
		c, err := strconv.ParseUint(text[at:at+2], 16, 8)
		if err != nil || c < utf8.RuneSelf {
			break
		}
		coded, size = append(coded, byte(c)), at+2
		if utf8.FullRune(coded) {
			if r, n := utf8.DecodeRune(coded); n == len(coded) && r != utf8.RuneError {
				return r, size
			}
			break
		}
	}
	return 0, 0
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
	read := asHostText(text)
	path := &headWalk{re: wikiPathRE, text: hostText{text: text}}
	hosts := []*headWalk{{re: a.hosted, text: read}, {re: unlistedRE, text: read, done: a.hosted == nil}}
	for at, past := 0, 0; ; { // past: the end of the last one found
		m, host := path.from(at), false
		for _, w := range hosts {
			if h := w.from(at); h != nil && (m == nil || h[0] <= m[0]) {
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
	text hostText
	last []int
	done bool
}

// from: the first match at or after at; nil: none.
func (w *headWalk) from(at int) []int {
	if w.re == nil || w.done || w.last != nil && w.last[0] >= at {
		return w.last
	}
	w.last = w.text.find(w.re, at)
	w.done = w.last == nil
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
	if hostOpenedRE.MatchString(text[start:]) {
		return false
	}
	before := text[:start]
	if path, ok := strings.CutSuffix(before, "/"); ok {
		return text[start] != '%' && nameEndsAt(path, len(path)) // an encoded start tells no path from "and/or": hidden
	}
	name := strings.TrimRight(before, "-._") // "my-wiki.example"; "_wiki.example/page/x_" goes on from none
	return nameEndsAt(name, len(name))
}

// hostAfter: the host at text[start:end] is the start of another's ("wiki"
// in "wiki.example"). One a path or a port follows has its end before it.
func hostAfter(text string, start, end int) bool {
	host, rest := asHostText(text[start:end]).text, text[end:]
	if hostEndedRE.MatchString(host) {
		return false
	}
	if strings.HasPrefix(rest, "-") {
		return !hostDotRE.MatchString(host)
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// nameEndsAt: a name's letter or digit, an ASCII one, is before at: what
// starts there goes on from it. Any other character ends a name: Chinese and
// Japanese put no blank between a word and an address. So does a mark's
// percent-encoding, once or more often ("next%3D", "next%253D").
func nameEndsAt(text string, at int) bool {
	if at == 0 {
		return false
	}
	if at >= 3 && markCodeRE.MatchString(text[at-2:at]) {
		code := at - 2
		for strings.HasSuffix(text[:code], "25") {
			code -= 2
		}
		if strings.HasSuffix(text[:code], "%") {
			return false
		}
	}
	c := text[at-1]
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// markCodeRE: the code after the "%" of a percent-encoded character but a
// letter or digit.
var markCodeRE = regexp.MustCompile(`(?i)^(?:[0189a-f][0-9a-f]|2[0-9a-f]|3[a-f]|[46]0|[57][b-f])$`)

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
