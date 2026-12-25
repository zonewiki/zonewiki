// Which lists a commit's message or source names: the one place that
// finds a list's name in a text (NamesList), for every check of whether
// its reader may be told it (hidenames.go, spacelists.go).

package access

import (
	"context"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// NamesList: msg names the list name, as a whole word ("#hiring-2" is
// another list), in any letter case: as commit messages do ("#hiring"),
// its "#" written as an address or HTML has it too ("%23hiring",
// "&#35;hiring"), by the address of its page ("/tasks?list=hiring",
// "/tasks?list=dev/hiring"), or in an embed ("[[tasks: list=dev/hiring]]").
func NamesList(msg, name string) bool { return namedIn(listTexts(msg), name, false) }

// listTexts: msg as a list's name is looked for in it, in small letters:
// as written, and with its escapes decoded where it has any.
func listTexts(msg string) []string {
	texts := []string{strings.ToLower(msg)}
	if strings.ContainsAny(msg, "%&") {
		if decoded, _ := place.PercentDecoded(msg); decoded != msg {
			texts = append(texts, strings.ToLower(decoded))
		}
	}
	return texts
}

// listNamings: where in text (one of listTexts') a list may be named,
// each the text from there on: after a "#", in a query of the Tasks
// page's address (queryNamings, of it as written and as HTML has it: an
// "&eth=1" is a parameter in the one, a letter in the other), its value
// cleaned as that page cleans it (CleanList), and in an embed
// (embedNamings).
func listNamings(text string) []string {
	var out []string
	for rest := text; ; {
		_, after, ok := strings.Cut(rest, commitwords.ListMark)
		if !ok {
			break
		}
		out, rest = append(out, after), after
	}
	for rest := text; ; {
		_, after, ok := strings.Cut(rest, "/tasks?")
		if !ok {
			return append(out, embedNamings(text)...)
		}
		rest = after
		query := after
		if end := strings.IndexFunc(after, unicode.IsSpace); end >= 0 {
			query = after[:end]
		}
		out = append(out, queryNamings(query)...)
		if read := html.UnescapeString(query); read != query {
			out = append(out, queryNamings(read)...)
		}
	}
}

// queryNamings: where a query of the Tasks page's address may name a
// list: the value of each "list=" of it.
func queryNamings(query string) []string {
	var out []string
	for part := range strings.SplitSeq(query, "&") {
		if key, value, ok := strings.Cut(part, "="); ok && queryValue(key) == "list" {
			out = append(out, addressNamings(tasksyntax.CleanList(queryValue(value)))...)
		}
	}
	return out
}

// queryValue: value, a query's or its key, as an address is read ("+" and
// "%20" a space); one with a "%" that is no escape keeps its escapes.
func queryValue(value string) string {
	if read, err := url.QueryUnescape(value); err == nil {
		return read
	}
	return strings.ReplaceAll(value, "+", " ")
}

// addressNamings: where in value, a list's address, the list may be
// named: after each "/", or in it all where it has none, but for a
// space's part of it.
func addressNamings(value string) []string {
	var out []string
	for {
		_, inner, more := strings.Cut(value, "/")
		if !more || inner == "" {
			break
		}
		out = append(out, inner) // a name that starts with no letter too
		if !listLetter(inner) {
			break
		}
		value = inner
	}
	return append(out, value)
}

// embedNamings: where the embeds in text ("[[tasks: …]]") may name a
// list: each "list=" of one, its value cleaned as the embed's reader
// cleans it (tasksyntax.ParseTasksParams, CleanList) and closed by its
// "]", so that only the text's end cuts a name off. An embed with no end
// counts too: a source may have been cut off in it.
func embedNamings(text string) []string {
	var out []string
	for rest := text; ; {
		_, after, ok := strings.Cut(rest, "[[tasks:")
		if !ok {
			return out
		}
		args, _, closed := strings.Cut(after, "]")
		rest = after
		for word := range strings.FieldsSeq(args) {
			value, ok := strings.CutPrefix(word, "list=")
			if !ok {
				continue
			}
			end := "]"
			if !closed && strings.HasSuffix(args, word) {
				end = ""
			}
			out = append(out, addressNamings(tasksyntax.CleanList(value)+end)...)
		}
	}
}

// mayNameList: msg may name a list (listNamings): only then are the
// lists' names asked for, and hidden where they can't be told.
func mayNameList(msg string) bool {
	for _, text := range listTexts(msg) {
		if len(listNamings(text)) > 0 {
			return true
		}
	}
	return false
}

// Unsaid: which texts of a commit sharing mode doesn't let its reader's
// screen say, as they name a list hidden there (ListsUnsaid; Text) or a
// page (Page): a message is asked both, a source Source. The zero value
// says none that names a list, and is asked of no page.
type Unsaid struct {
	off    bool                  // out of sharing mode: every text is said
	unread bool                  // a registry can't be read: no list is said
	shown  map[string]bool       // the lists' names in small letters: whether each is shown
	kept   func(key string) bool // a key is one of the wiki's places (storeOrSpace)
	there  func(rel string) bool // the wiki has the page rel now
}

// ListsUnsaid: Unsaid of user's screen, by the registries as they are now,
// read once: of the lists a text names (listNamings) any but one user sees
// and none of whose name they see is set to Hide when sharing. A name no
// list has now (renamed or deleted since) is unsaid, and so is every list
// while a registry can't be read. Out of sharing mode none is.
func (ac *Access) ListsUnsaid(user Asker, sharing bool) Unsaid {
	if !sharing {
		return Unsaid{off: true}
	}
	u := Unsaid{shown: map[string]bool{}, kept: ac.historyKeeps(), there: thereIn(ac.PageStore())}
	for _, owner := range ac.TaskFiles.Owners(user) {
		reg, err := ac.TaskFiles.ReadListsStrict(owner)
		if err != nil {
			u.unread = true
			return u
		}
		for _, l := range reg.Lists {
			name := strings.ToLower(l.Name)
			was, known := u.shown[name]
			u.shown[name] = (was || !known) && !tasksyntax.IsTrue(l.Settings["noshare"]) && ac.SeesTasksAt(user, ac.OwnerPlace(owner))
		}
	}
	return u
}

// thereIn: whether pages has the page rel; not where it can't say.
func thereIn(pages storage.Pages) func(rel string) bool {
	return func(rel string) bool {
		there, err := storage.Exists(context.Background(), pages, rel)
		return there && err == nil
	}
}

// historyKeeps: whether a key names one of the wiki's places
// (storeOrSpace, of the stores as they are now).
func (ac *Access) historyKeeps() func(key string) bool {
	keeps := sync.OnceValue(func() func(string) bool {
		stores := map[storage.StoreKey]bool{}
		for _, k := range ac.HistoryKeys() {
			stores[k] = true
		}
		return ac.storeOrSpace(stores)
	})
	return func(key string) bool { return keeps()(key) }
}

// Text: text names a list that isn't said.
func (u Unsaid) Text(text string) bool {
	switch {
	case u.off:
		return false
	case u.unread:
		return mayNameList(text)
	}
	return slices.ContainsFunc(listTexts(text), func(text string) bool {
		return slices.ContainsFunc(listNamings(text), func(rest string) bool {
			hidden, known := u.word(rest)
			return hidden || !known
		})
	})
}

// word: whether the word rest starts with may mean a hidden list, and
// whether it means one at all (an empty one means none, and is known).
func (u Unsaid) word(rest string) (hidden, known bool) {
	// The whole word: a name may hold what ends one elsewhere (listLetter),
	// "hr.layoffs" beside a list "hr".
	word := rest
	if end := strings.IndexFunc(rest, unicode.IsSpace); end >= 0 {
		word = rest[:end]
	}
	// A name may end as a sentence does ("q4?"): the word may mean a list
	// called as it is or as any cut of its closing marks, and none of these
	// may hide.
	known = word == ""
	for cut := word; cut != ""; cut = cut[:len(cut)-1] {
		shown, is := u.shown[cut]
		if is && !shown {
			return true, true
		}
		known = known || is
		if !strings.ContainsRune(".,:;!?)]\"'", rune(cut[len(cut)-1])) {
			break
		}
	}
	return false, known
}

// Source: source, where a commit's text is from, isn't said: it names a
// page the door doesn't show (Page, whose seen and shows these are) or a
// list, as Text has it. But the anchor of an address (anchorOf) is no
// list's name where it is a single heading's (headingRE) and none of a
// hidden list stands in it (namesHidden); any other "#", or that of a
// source cut off at its end (history.SourceMax), is judged as in a text.
func (u Unsaid) Source(source string, seen []history.FileChange, shows func(rel string) bool) bool {
	if u.Page(source, seen, shows) {
		return true
	}
	if !u.Text(source) {
		return false
	}
	address, anchor, _ := strings.Cut(source, commitwords.ListMark)
	read, _ := place.PercentDecoded(anchor) // Page refused one it can't decode
	return u.unread || !headingRE.MatchString(read) || utf8.RuneCountInString(source) >= history.SourceMax ||
		u.namesHidden(read) || u.Text(address) || !u.anchorOf(address, shows)
}

// headingRE: a heading's anchor, decoded.
var headingRE = regexp.MustCompile(`^[\p{L}\p{N}_.-]+$`)

// namesHidden: a hidden list's name stands in anchor, bounded by no letter
// or digit, its other signs read as any an anchor may have for them
// ("hr-layoffs" is the list "hr.layoffs", "q4" the list "q4?").
func (u Unsaid) namesHidden(anchor string) bool {
	words := func(s string) string {
		return "-" + strings.Join(strings.FieldsFunc(place.FoldName(strings.ToLower(s)), notNameRune), "-") + "-"
	}
	in := words(anchor)
	for name, shown := range u.shown {
		if w := words(name); !shown && w != "--" && strings.Contains(in, w) {
			return true
		}
	}
	return false
}

// notNameRune: r is no letter and no digit.
func notNameRune(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }

// webAddressRE: a whole web address, what follows its scheme.
var webAddressRE = regexp.MustCompile(`(?i)^https?://(\S+)$`)

// tasksWordRE: "tasks" as a word: a web address with one may be of the
// Tasks page or its API, whose lists a "#" may name.
var tasksWordRE = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])tasks(?:$|[^\p{L}\p{N}])`)

// pagePathRE: what follows "/page/" in a web address's path.
var pagePathRE = regexp.MustCompile(`(?i)^[^?]*?/page/([^?]*)`)

// anchorOf: a "#" after address starts an anchor: address, which names no
// page the door doesn't show (Page), is a page the wiki has and the door
// shows, or a web address without "tasks" as a word whose path, where it
// goes on after "/page/", is such a page there (one of before the wiki's
// format is not). One that ends in "&" (the "#" is an HTML character
// reference's) is none.
func (u Unsaid) anchorOf(address string, shows func(rel string) bool) bool {
	read, _ := place.PercentDecoded(address)
	if strings.HasSuffix(address, "&") || strings.HasSuffix(read, "&") {
		return false
	}
	isPage := func(rel string) bool {
		rel = strings.TrimSuffix(rel, ".md")
		_, _, ok := place.CleanStoreOf(rel)
		return ok && u.there(rel) && shows(rel+".md")
	}
	web := webAddressRE.FindStringSubmatch(read)
	if web == nil {
		return isPage(strings.TrimPrefix(read, "/"))
	}
	if tasksWordRE.MatchString(web[1]) {
		return false
	}
	page := pagePathRE.FindStringSubmatch(strings.ReplaceAll(web[1], `\`, "/"))
	return page == nil || isPage(path.Clean(page[1]))
}

// cutEscapeRE: what a cut leaves of an escape at a text's end ("caf%C3%A",
// decoded in part to U+FFFD).
var cutEscapeRE = regexp.MustCompile(`\x{FFFD}*(?:%[0-9a-f]?)?$`)

// namedIn: texts (listTexts) name the list name; cut: the text was cut
// off at its end, where the start of the name is taken for it, before
// what the cut left of an escape too. A "-" that ends the name is no
// letter of it, as CleanList has it ("#hiring-, …").
func namedIn(texts []string, name string, cut bool) bool {
	name = strings.ToLower(name)
	for _, text := range texts {
		for _, rest := range listNamings(text) {
			after, whole := strings.CutPrefix(rest, name)
			if whole && !listLetter(strings.TrimLeft(after, "-")) {
				return true
			}
			if cut {
				start := cutEscapeRE.ReplaceAllString(rest, "")
				if start != "" && strings.HasPrefix(name, start) {
					return true
				}
			}
		}
	}
	return false
}

// listLetter: rest starts with a letter a list's name may go on with.
func listLetter(rest string) bool {
	r, _ := utf8.DecodeRuneInString(rest)
	return rest != "" && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_')
}
