// A search query as typed: cut to length, parsed into words, phrases and
// filters, and whether a document passes them.

package textsearch

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// cutQuery: raw, at most MaxQueryChars long, cut at a space when it is
// longer.
func cutQuery(raw string) string {
	n := 0
	for i := range raw {
		if n == MaxQueryChars {
			raw = raw[:i]
			if j := strings.LastIndexFunc(raw, unicode.IsSpace); j > 0 {
				raw = raw[:j]
			}
			return raw
		}
		n++
	}
	return raw
}

// ---- the query syntax: "phrase", -word, -"phrase", #tag, -#tag, dates, is:, in: ----

// nonSpaceClass: a character that isn't white space (as package mdtext's).
const nonSpaceClass = `[^\s\v\pZ\x{85}]`

var (
	queryPartRE  = regexp.MustCompile(`(-?)(?:"([^"]+)"|(` + nonSpaceClass + `+))`)
	dateFilterRE = regexp.MustCompile(`^(?i)(edited|after|before):(\p{Nd}{4}(?:-\p{Nd}{2}(?:-\p{Nd}{2})?)?)$`)
	kindFilterRE = regexp.MustCompile(`^(?i)is:(page|task|note|open|done)$`)
	// placeFilterRE: in:main, in:private, a space's name (as a group
	// is named: users.go's GroupNameRE, in any case) or private/ and a
	// private space's name.
	placeFilterRE = regexp.MustCompile(`^(?i)in:((?:private/)?[a-z0-9][a-z0-9-]{0,39})$`)
)

// The kinds of docs and the statuses of tasks is: names, and the places
// in: names besides a space.
const (
	KindPage     = "page" // a wiki page that is no note
	KindTask     = "task"
	KindNote     = "note"
	StatusOpen   = "open"    // a task not done
	StatusDone   = "done"    // a task done, or closed as won't do
	PlaceMain    = "main"    // the main space's (and the wiki's guide's)
	PlacePrivate = "private" // one user's personal space; private/<name> another private space of theirs
)

type dateFilter struct{ Kind, Value string }

// Query is search.Query: Text ranks and is marked in excerpts, the rest
// filter.
type Query struct {
	Text           string       `json:"text"`
	Phrases        []string     `json:"phrases"`
	ExcludePhrases []string     `json:"exclude_phrases"`
	ExcludeStems   []string     `json:"exclude_stems"` // sorted
	Tags           []string     `json:"tags"`          // sorted
	ExcludeTags    []string     `json:"exclude_tags"`  // sorted
	Dates          []dateFilter `json:"dates"`
	Kinds          []string     `json:"kinds"`            // is:, sorted
	ExcludeKinds   []string     `json:"exclude_kinds"`    // -is:, sorted
	Places         []string     `json:"places"`           // in:, sorted
	ExcludePlaces  []string     `json:"exclude_places"`   // -in:, sorted
	Statuses       []string     `json:"statuses"`         // is:open, is:done, sorted
	ExcludeStatus  []string     `json:"exclude_statuses"` // -is:open, -is:done, sorted
}

// ParseQuery: the query raw says, of its first MaxQueryChars (cutQuery).
//
//zone:complex 16
func ParseQuery(raw string) *Query {
	raw = cutQuery(raw)
	q := &Query{}
	var ws, phrases []string
	excl, tags, extags := map[string]bool{}, map[string]bool{}, map[string]bool{}
	kinds, exkinds, places, explaces := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	statuses, exstatuses := map[string]bool{}, map[string]bool{}
	for _, m := range queryPartRE.FindAllStringSubmatchIndex(raw, -1) {
		negative := m[3] > m[2]
		if m[4] >= 0 {
			quoted := raw[m[4]:m[5]]
			if strings.TrimSpace(quoted) == "" {
				continue
			}
			if negative {
				q.ExcludePhrases = append(q.ExcludePhrases, Squash(quoted))
			} else {
				q.Phrases = append(q.Phrases, Squash(quoted))
				phrases = append(phrases, strings.TrimSpace(quoted))
			}
			continue
		}
		plain := raw[m[6]:m[7]]
		if d := dateFilterRE.FindStringSubmatch(plain); d != nil {
			kind := strings.ToLower(d[1])
			if negative {
				kind = map[string]string{"after": "before", "before": "after", "edited": "not-edited"}[kind]
			}
			q.Dates = append(q.Dates, dateFilter{kind, d[2]})
		} else if k := kindFilterRE.FindStringSubmatch(plain); k != nil {
			v := strings.ToLower(k[1])
			if v == StatusOpen || v == StatusDone {
				map[bool]map[string]bool{false: statuses, true: exstatuses}[negative][v] = true
			} else {
				map[bool]map[string]bool{false: kinds, true: exkinds}[negative][v] = true
			}
		} else if p := placeFilterRE.FindStringSubmatch(plain); p != nil {
			map[bool]map[string]bool{false: places, true: explaces}[negative][strings.ToLower(p[1])] = true
		} else if strings.HasPrefix(plain, "#") && strings.Trim(plain, "#") != "" {
			tag := strings.ToLower(strings.TrimLeft(plain, "#"))
			if negative {
				extags[tag] = true
			} else {
				tags[tag] = true
			}
		} else if negative {
			for _, t := range Tokenize(plain) {
				excl[t] = true
			}
		} else {
			ws = append(ws, plain)
		}
	}
	q.Text = strings.Join(append(phrases, ws...), " ")
	q.ExcludeStems, q.Tags, q.ExcludeTags = slices.Sorted(maps.Keys(excl)), slices.Sorted(maps.Keys(tags)), slices.Sorted(maps.Keys(extags))
	q.Kinds, q.ExcludeKinds = slices.Sorted(maps.Keys(kinds)), slices.Sorted(maps.Keys(exkinds))
	q.Places, q.ExcludePlaces = slices.Sorted(maps.Keys(places)), slices.Sorted(maps.Keys(explaces))
	q.Statuses, q.ExcludeStatus = slices.Sorted(maps.Keys(statuses)), slices.Sorted(maps.Keys(exstatuses))
	return q
}

// TakeWords: raw without the plain words take takes, its parts read as
// ParseQuery reads them (a "phrase" and a -word are never offered), so a
// caller's own filter words (search_tasks' date words) leave the query
// before the search reads it.
func TakeWords(raw string, take func(w string) bool) string {
	var out strings.Builder
	last := 0
	for _, m := range queryPartRE.FindAllStringSubmatchIndex(raw, -1) {
		if m[6] >= 0 && m[3] == m[2] && take(raw[m[6]:m[7]]) {
			out.WriteString(raw[last:m[0]])
			last = m[1]
		}
	}
	return out.String() + raw[last:]
}

// Phrase: the query's words as one phrase, when there are two or more.
func (q *Query) Phrase() string {
	if len(strings.Fields(q.Text)) >= 2 {
		return Squash(q.Text)
	}
	return ""
}

func (q *Query) HasFilters() bool {
	return len(q.Phrases)+len(q.ExcludePhrases)+len(q.ExcludeStems)+len(q.Tags)+len(q.ExcludeTags)+len(q.Dates) > 0 || q.HasWhere()
}

// HasWhere: the query says which kinds of docs, which places or which
// tasks' statuses it wants (is:, in:).
func (q *Query) HasWhere() bool {
	return len(q.Kinds)+len(q.ExcludeKinds)+len(q.Places)+len(q.ExcludePlaces)+len(q.Statuses)+len(q.ExcludeStatus) > 0
}

// Lists: a query without words that still lists what passes, newest first:
// one with a date, kind, place or status to keep (not only tags, which
// rank, nor only exclusions, which keep nearly everything).
func (q *Query) Lists() bool {
	return len(q.Dates)+len(q.Kinds)+len(q.Places)+len(q.Statuses) > 0
}

// AcceptsWhere: a doc of the kind (KindPage, KindTask, KindNote) kept in
// the place (PlaceMain, PlacePrivate, private/<name>, a space's name; ""
// for no one's), with the status (StatusOpen, StatusDone; "" for a page),
// passes the query's is: and in: filters. Several of one are either
// (is:page is:note: pages and notes); a - one is never. A status is a
// task's: is:open keeps the open tasks alone, -is:done leaves the done
// ones out and pages in. in:private names every private space,
// in:private/<name> one (inPlace).
func (q *Query) AcceptsWhere(kind, place, status string) bool {
	return (len(q.Kinds) == 0 || slices.Contains(q.Kinds, kind)) && !slices.Contains(q.ExcludeKinds, kind) &&
		(len(q.Places) == 0 || inPlace(q.Places, place)) && (place == "" || !inPlace(q.ExcludePlaces, place)) &&
		(len(q.Statuses) == 0 || slices.Contains(q.Statuses, status)) && (status == "" || !slices.Contains(q.ExcludeStatus, status))
}

// inPlace: the place is one of places, a private space's (private/<name>)
// also where they name private, which is every private space.
func inPlace(places []string, place string) bool {
	if rest, ok := strings.CutPrefix(place, PlacePrivate+"/"); ok && rest != "" && slices.Contains(places, PlacePrivate) {
		return true
	}
	return slices.Contains(places, place)
}

// RankingText: the words and phrases, or for only tags the tag words.
func (q *Query) RankingText() string {
	if q.Text != "" {
		return q.Text
	}
	return strings.Join(q.Tags, " ")
}

// Accepts: whether a document passes the filters (its text, tokens, tags,
// date "YYYY-MM-DD"; partial dates compare as prefixes).
func (q *Query) Accepts(text string, docTags []string, date string) bool {
	squashed := ""
	return q.AcceptsWith(func(phrase string) bool {
		if squashed == "" {
			squashed = Squash(text)
		}
		return strings.Contains(squashed, phrase)
	}, docTags, date)
}

// AcceptsWith: Accepts with has telling whether the text, squashed (Squash),
// holds a phrase; asked only for the query's phrase filters.
//
//zone:complex 17
func (q *Query) AcceptsWith(has func(phrase string) bool, docTags []string, date string) bool {
	for _, d := range q.Dates {
		if date == "" {
			return false
		}
		switch {
		case d.Kind == "edited" && !strings.HasPrefix(date, d.Value),
			d.Kind == "not-edited" && strings.HasPrefix(date, d.Value),
			d.Kind == "after" && date < d.Value,
			d.Kind == "before" && date[:min(len(d.Value), len(date))] >= d.Value:
			return false
		}
	}
	have := map[string]bool{}
	for _, t := range docTags {
		have[strings.ToLower(t)] = true
	}
	for _, t := range q.Tags {
		if !have[t] {
			return false
		}
	}
	for _, t := range q.ExcludeTags {
		if have[t] {
			return false
		}
	}
	for _, p := range q.Phrases {
		if !has(p) {
			return false
		}
	}
	for _, p := range q.ExcludePhrases {
		if has(p) {
			return false
		}
	}
	return true
}

// HoldsExcluded: tokens hold a word the query excludes (-word). Apart from
// Accepts, since an index can answer it without the tokens (DocsWith).
func (q *Query) HoldsExcluded(tokens []string) bool {
	for _, t := range tokens {
		if slices.Contains(q.ExcludeStems, t) {
			return true
		}
	}
	return false
}
