// Which lists a commit's message or source names: the one place that
// finds a list's name in a text (NamesList), for every check of whether
// its reader may be told it (access.go, spacelists.go).

package access

import (
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
)

// NamesList: msg names the list name, as a whole word ("#hiring-2" is
// another list), in any letter case: as commit messages do ("#hiring"),
// its "#" written as an address or HTML has it too ("%23hiring",
// "&#35;hiring"), or by the address of its page ("/tasks?list=hiring",
// "/tasks?list=dev/hiring").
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
// each the text from there on: after a "#", and in a query of the Tasks
// page's address after "list=" and each "/" of its value, but for a
// space's part of it.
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
			return out
		}
		rest = after
		query := after
		if end := strings.IndexFunc(after, unicode.IsSpace); end >= 0 {
			query = after[:end]
		}
		for part := range strings.SplitSeq(query, "&") {
			value, ok := strings.CutPrefix(part, "list=")
			if !ok {
				continue
			}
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
			out = append(out, value)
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
