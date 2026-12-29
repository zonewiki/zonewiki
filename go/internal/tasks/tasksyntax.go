// The tasks' syntax in page text: [[tasks: …]] embeds and
// their params, [[task:<id>]] references, and how tags are written.

package tasks

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// AssigneeGone: the shared task's assignee no longer has it
// (TasksCore.assigneeGone): someone who can no longer be given tasks, or
// who doesn't write in its list's space (WritesIn: a space they left, or
// that the list moved to since, or one they only read now). The name
// stays on the task: back among who writes there, it is theirs as before;
// until then it counts as no one's.
func (tk *Tasks) AssigneeGone(t *access.Task) bool { return tk.assigneeGoneIn(tk.Settings(), t) }

// NoOnes: no one has the task: a shared one that is unassigned, or whose
// assignee no longer has it (AssigneeGone).
func (tk *Tasks) NoOnes(t *access.Task) bool {
	return !t.Private() && (t.Assignee == "" || tk.AssigneeGone(t))
}

// assigneeGoneIn: AssigneeGone under the settings s.
func (tk *Tasks) assigneeGoneIn(s *people.Settings, t *access.Task) bool {
	return t.Assignee != "" && (!s.Assignable(t.Assignee) || !tk.WritesIn(s, tk.OwnerPlace(t.Owner), t.Assignee))
}

// AssigneeNote: what an assistant of user is told beside t's assignee: that
// it is the user, or why the task counts as no one's (AssigneeGone); "" for
// one who has it. What the assignee is in the task's space is of one set
// of settings (UnderOneSet) under which user sees it, else not said.
func (tk *Tasks) AssigneeNote(t *access.Task, user access.Asker) (note string) {
	p := tk.OwnerPlace(t.Owner)
	tk.UnderOneSet(user, func(s *people.Settings) {
		switch note = ""; {
		case t.Assignee == user.Name:
			note = " (the user)"
		case !s.Assignable(t.Assignee):
			note = " (who can no longer be given tasks: it counts as no one's)"
		case !tk.SeesTasksAt(user, p) || !tk.assigneeGoneIn(s, t):
		case len(tk.SeersAmong(s, p, []string{t.Assignee})) > 0:
			note = " (who only reads its space now: it counts as no one's)"
		default:
			note = " (who doesn't see its list anymore: it counts as no one's)"
		}
	})
	return note
}

// assigneeIs: t's assignee is what word names, for user: a user's name,
// "me" (user) or "none": no one, or someone who can no longer be given
// tasks (TasksCore.assigneeIs). A private task has no assignee and is its
// user's own, in their personal space or a private space of theirs (its
// place is theirs: Own): it is "me" to them, and not "none".
func (tk *Tasks) assigneeIs(t *access.Task, word string, user access.Asker) bool {
	switch word {
	case "none":
		return tk.NoOnes(t)
	case "me":
		return user.Name != "" && (t.Assignee == user.Name || t.Private() && tk.Own(tk.OwnerPlace(t.Owner), user))
	}
	return t.Assignee == word
}

// AssigneeParamMatches: a task passes an embed's assignee= for user, read
// as tag= is (TagParamMatches): `a|b` either's, else each word must hold,
// `-a` not theirs.
func (tk *Tasks) AssigneeParamMatches(t *access.Task, raw string, user access.Asker) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return true
	}
	word := func(x string) string { return strings.TrimPrefix(strings.TrimSpace(x), "@") }
	if strings.Contains(raw, "|") {
		for _, x := range strings.Split(raw, "|") {
			if word(x) != "" && tk.assigneeIs(t, word(x), user) {
				return true
			}
		}
		return false
	}
	for _, x := range strings.Split(raw, ",") {
		x = strings.TrimSpace(x)
		if strings.HasPrefix(x, "-") {
			if tk.assigneeIs(t, word(x[1:]), user) {
				return false
			}
		} else if word(x) != "" && !tk.assigneeIs(t, word(x), user) {
			return false
		}
	}
	return true
}

// ParseDateWord: a date as quick-add reads one (TasksCore.parseDateWord),
// YYYY-MM-DD, "" when it isn't one: today · tomorrow/tmrw · mon…sun (the
// next one, never today) · +3 / +3d / +2w · 2026-10-03.
func (tk *Tasks) ParseDateWord(word string, today time.Time) string {
	w := strings.ToLower(strings.TrimSpace(word))
	switch w {
	case "today":
		return tasksyntax.IsoDay(today)
	case "tomorrow", "tmrw":
		return tasksyntax.IsoDay(today.AddDate(0, 0, 1))
	}
	if m := tasksyntax.PlusDaysRE.FindStringSubmatch(w); m != nil {
		n, _ := strconv.Atoi(m[1]) // at most three digits
		if m[2] == "w" {
			n *= 7
		}
		return tasksyntax.IsoDay(today.AddDate(0, 0, n))
	}
	if tasksyntax.IsoDateRE.MatchString(w) {
		if d, ok := tk.ParseDay(w); ok {
			return tasksyntax.IsoDay(d)
		}
		return ""
	}
	if len([]rune(w)) >= 3 {
		for i, name := range tasksyntax.Weekdays {
			if strings.HasPrefix(name, w) {
				wd := (int(today.Weekday()) + 6) % 7
				return tasksyntax.IsoDay(today.AddDate(0, 0, (i-wd+6)%7+1))
			}
		}
	}
	return ""
}

// ParseDay reads YYYY-MM-DD (ASCII digits, a real day).
func (tk *Tasks) ParseDay(s string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", s, tk.Zone())
	return t, err == nil
}

// Today is the wiki's date (zone).
func (tk *Tasks) Today() time.Time {
	n := tk.Now().In(tk.Zone())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, tk.Zone())
}

// taskFilter: what the task list's filter field says (TasksCore.parseFilter
// in the browser, whose words these are): the Closed view asks the server
// with it, which answers the tasks it matches, a page of them.
type taskFilter struct {
	text, importance            string
	tagGroups, assigneeGroups   [][]string
	listGroups, fromGroups      [][]string
	excludeTags, excludeLists   []string
	excludeAssignees, excludeBy []string
	updated, following          bool
	dates                       []dateWord
}

// ParseTaskFilter: the filter the words of q make: #tag (#a|b either),
// -#tag, list:address, -list:address (a list's address read in the space
// home, ListRefIn: the main space where there is no page, a page's space
// in its embed; cleaned as a list's name, CleanList: a leading # dropped;
// one that names no list matches nothing; list:inbox the tasks in no list), !high and !low,
// is:updated, is:following, @name and from:name (and their -), the date
// words by:, start: and due: (takeDateWord, read on the wiki's today),
// the rest text.
func (tk *Tasks) ParseTaskFilter(q string, home access.Owner) taskFilter {
	var f taskFilter
	var text []string
	today := tk.Today()
	for _, w := range strings.Fields(q) {
		switch {
		case f.takeSign(w):
		case startsWord(w, "-list:"):
			f.excludeLists = append(f.excludeLists, filterLists(w[len("-list:"):], home)...)
		case startsWord(w, "list:"):
			f.listGroups = append(f.listGroups, filterLists(w[len("list:"):], home))
		case startsWord(w, "-from:"):
			f.excludeBy = append(f.excludeBy, filterNames(w[len("-from:"):], "@")...)
		case startsWord(w, "from:"):
			f.fromGroups = append(f.fromGroups, filterNames(w[len("from:"):], "@"))
		case f.takeDateWord(tk, w, today):
		case strings.HasPrefix(w, "-#"):
			f.excludeTags = append(f.excludeTags, filterNames(w[1:], "#")...)
		case strings.HasPrefix(w, "#"):
			if g := filterNames(w, "#"); len(g) > 0 {
				f.tagGroups = append(f.tagGroups, g)
			}
		case strings.HasPrefix(w, "-@"):
			f.excludeAssignees = append(f.excludeAssignees, filterNames(w[1:], "@")...)
		case strings.HasPrefix(w, "@"):
			if g := filterNames(w, "@"); len(g) > 0 {
				f.assigneeGroups = append(f.assigneeGroups, g)
			}
		default:
			text = append(text, w)
		}
	}
	f.text = strings.ToLower(strings.Join(text, " "))
	return f
}

// takeSign: w is one of the filter's words that name nothing (is:updated,
// is:following, !high or ! alone, !low; any case), which f then holds.
func (f *taskFilter) takeSign(w string) bool {
	switch strings.ToLower(w) {
	case "is:updated":
		f.updated = true
	case "is:following":
		f.following = true
	case "!", "!high":
		f.importance = "high"
	case "!low":
		f.importance = "low"
	default:
		return false
	}
	return true
}

// startsWord: the filter word w is prefix, in any case, with something
// after it.
func startsWord(w, prefix string) bool {
	return len(w) > len(prefix) && strings.EqualFold(w[:len(prefix)], prefix)
}

// filterNames: the tags or users the parts of a filter word name (`a|b`:
// FilterParts), lower case, each without its sigil (# or @).
func filterNames(parts, sigil string) []string {
	var out []string
	for _, p := range tasksyntax.FilterParts(parts) {
		if p = strings.ToLower(strings.TrimPrefix(p, sigil)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// filterLists: the lists the parts of a list: word name (`a|b`), by their
// addresses read in the space home; inbox and none as they are. Each is
// cleaned as a list's name (a # is a tag's, no part of a list's address),
// as the browser's listWord does.
func filterLists(parts string, home access.Owner) []string {
	var out []string
	for _, p := range strings.Split(parts, "|") {
		switch p = tasksyntax.CleanList(p); {
		case p == "":
		case p == tasksyntax.InboxRef || p == "none":
			out = append(out, p)
		default:
			out = append(out, tasksyntax.ListRefIn(p, home))
		}
	}
	return out
}

// Matches: the task passes the filter, for user (TasksCore.matchesFilter).
// is:updated goes by the news for reader: user, or nobody where none may be
// told (sharing mode). t is only read.
func (f taskFilter) Matches(tk *Tasks, t *access.Task, user, reader access.Asker) bool {
	if f.importance != "" && t.Importance != f.importance {
		return false
	}
	if f.updated && tk.NewsFor(t, reader).Kind == "" {
		return false
	}
	if f.following && !tk.FollowedBy(t, user.Name) && tk.ListSince(t, user.Name) == "" {
		return false
	}
	if f.text != "" && !strings.Contains(strings.ToLower(t.Title), f.text) && !strings.Contains(strings.ToLower(t.Description), f.text) {
		return false
	}
	tags := tasksyntax.TaskTagsLower(t)
	return wordsHold(f.excludeTags, f.tagGroups, func(w string) bool { return tags[w] }) &&
		wordsHold(f.excludeAssignees, f.assigneeGroups, func(w string) bool { return tk.assigneeIs(t, w, user) }) &&
		wordsHold(f.excludeBy, f.fromGroups, func(w string) bool { return madeBy(t, w, user) }) &&
		wordsHold(f.excludeLists, f.listGroups, func(w string) bool { return inFilterList(t, w) }) &&
		f.datesHold(t)
}

// wordsHold: a task passes a filter's words of one kind, where is says
// whether a word names it: none of exclude does, and of each group (`a|b`)
// one does. A group of no words passes nothing.
func wordsHold(exclude []string, groups [][]string, is func(string) bool) bool {
	if slices.ContainsFunc(exclude, is) {
		return false
	}
	for _, g := range groups {
		if !slices.ContainsFunc(g, is) {
			return false
		}
	}
	return true
}

// madeBy: word of a from: names who made t, "me" the user; a private task
// that doesn't say is its user's own making.
func madeBy(t *access.Task, word string, user access.Asker) bool {
	maker := t.CreatedBy
	if maker == "" && t.Private() {
		maker = user.Name
	}
	if word == "me" {
		word = user.Name
	}
	return maker != "" && word == maker
}

// inFilterList: t is in the list a list: word names, by its address
// (filterLists); inbox and none: in no list.
func inFilterList(t *access.Task, word string) bool {
	if word == tasksyntax.InboxRef || word == "none" {
		return t.List == ""
	}
	return t.List != "" && strings.ToLower(tasksyntax.ListRef(t.Owner, t.List)) == word
}

// dateWord: a date word of the filter (TasksCore's dateWord): field by,
// start or due; op =, <, <=, >, >= or none (start: and due: alone); day
// the day it names, YYYY-MM-DD, "" for a word that names none, which
// matches nothing.
type dateWord struct{ field, op, day string }

// takeDateWord: w is a date word, which f then holds, its day read on
// today as quick-add reads one (ParseDateWord): by:D today's rule up to
// D (TaskFocus: started or due by then), start:D and due:D that date on
// D, start:<D (<=, >, >=) compared with D, where a task without the date
// doesn't match, start:none and due:none without it. The prefix is of
// any case; a leading - leaves it text.
func (f *taskFilter) takeDateWord(tk *Tasks, w string, today time.Time) bool {
	field, rest, ok := strings.Cut(w, ":")
	field = strings.ToLower(field)
	if !ok || field != "by" && field != "start" && field != "due" {
		return false
	}
	d := dateWord{field: field, op: "="}
	switch {
	case field == "by":
	case strings.EqualFold(rest, "none"):
		d.op = "none"
	case strings.HasPrefix(rest, "<=") || strings.HasPrefix(rest, ">="):
		d.op, rest = rest[:2], rest[2:]
	case strings.HasPrefix(rest, "<") || strings.HasPrefix(rest, ">"):
		d.op, rest = rest[:1], rest[1:]
	}
	if d.op != "none" {
		d.day = tk.ParseDateWord(rest, today)
	}
	f.dates = append(f.dates, d)
	return true
}

// DateWords: the filter's date words in q (takeDateWord: by:, start:,
// due:, read on today) as a filter, the rest of q, and the first date word
// that names no day ("" when each names one), so search_tasks' query
// takes them beside the search's own words and can say which word isn't
// a day. Only the words the search reads as plain ones are offered
// (TakeWords): one in a "phrase" or after a - stays the search's.
func (tk *Tasks) DateWords(q string, today time.Time) (f taskFilter, rest, bad string) {
	rest = textsearch.TakeWords(q, func(w string) bool {
		if !f.takeDateWord(tk, w, today) {
			return false
		}
		if d := f.dates[len(f.dates)-1]; d.day == "" && d.op != "none" && bad == "" {
			bad = w
		}
		return true
	})
	return f, rest, bad
}

// datesHold: t passes every date word of f.
func (f taskFilter) datesHold(t *access.Task) bool {
	for _, d := range f.dates {
		if !d.holds(t) {
			return false
		}
	}
	return true
}

// holds: t passes the date word d (takeDateWord).
func (d dateWord) holds(t *access.Task) bool {
	if d.field == "by" {
		return d.day != "" && tasklogic.TaskFocus(t, d.day)
	}
	v := t.StartDate
	if d.field == "due" {
		v = t.DueDate
	}
	if d.op == "none" || v == "" || d.day == "" {
		return d.op == "none" && v == ""
	}
	switch d.op {
	case "<":
		return v < d.day
	case "<=":
		return v <= d.day
	case ">":
		return v > d.day
	case ">=":
		return v >= d.day
	}
	return v == d.day
}
