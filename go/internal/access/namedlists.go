// Which lists a commit's message or source names: the one place that
// finds a list's name in a text (NamesList), for every check of whether
// its reader may be told it (access.go, spacelists.go).

package access

import (
	"html"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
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
// page's address (addressNamings of its "list=", its value cleaned as
// that page cleans it: CleanList), and in an embed (embedNamings).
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
		for part := range strings.SplitSeq(html.UnescapeString(query), "&") {
			if value, ok := strings.CutPrefix(part, "list="); ok {
				out = append(out, addressNamings(tasksyntax.CleanList(queryValue(value)))...)
			}
		}
	}
}

// queryValue: value, a query's, as an address is read ("+" and "%20" a
// space); one with a "%" that is no escape keeps its escapes.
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

// namedIn: texts (listTexts) name the list name; cut: the text was cut
// off at its end, where the start of the name is taken for it.
func namedIn(texts []string, name string, cut bool) bool {
	name = strings.ToLower(name)
	for _, text := range texts {
		for _, rest := range listNamings(text) {
			after, whole := strings.CutPrefix(rest, name)
			if whole && !listLetter(after) || cut && rest != "" && strings.HasPrefix(name, rest) {
				return true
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
