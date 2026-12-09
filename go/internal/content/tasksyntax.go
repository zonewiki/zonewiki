// The tasks' syntax in page text: [[tasks: …]] embeds and
// their params, [[task:<id>]] references, and how tags are written.

package content

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"
)

// AssigneeGone: the shared task's assignee no longer has it
// (TasksCore.assigneeGone): someone who can no longer be given tasks, or
// who doesn't write in its list's space (WritesIn: a space they left, or
// that the list moved to since, or one they only read now). The name
// stays on the task: back among who writes there, it is theirs as before;
// until then it counts as no one's.
func (cn *Content) AssigneeGone(t *access.Task) bool { return cn.assigneeGoneIn(cn.Settings(), t) }

// assigneeGoneIn: AssigneeGone under the settings s.
func (cn *Content) assigneeGoneIn(s *people.Settings, t *access.Task) bool {
	return t.Assignee != "" && (!s.Assignable(t.Assignee) || !cn.WritesIn(s, cn.OwnerPlace(t.Owner), t.Assignee))
}

// assigneeIs: t's assignee is what word names, for user: a user's name,
// "me" (user) or "none": no one, or someone who can no longer be given
// tasks (TasksCore.assigneeIs). A private task has no assignee and is its
// user's own, in their personal space or a private space of theirs (its
// place is theirs: Own): it is "me" to them, and not "none".
func (cn *Content) assigneeIs(t *access.Task, word string, user access.Asker) bool {
	switch word {
	case "none":
		return !t.Private() && (t.Assignee == "" || cn.AssigneeGone(t))
	case "me":
		return user.Name != "" && (t.Assignee == user.Name || t.Private() && cn.Own(cn.OwnerPlace(t.Owner), user))
	}
	return t.Assignee == word
}

// AssigneeParamMatches: a task passes an embed's assignee= for user, read
// as tag= is (TagParamMatches): `a|b` either's, else each word must hold,
// `-a` not theirs. Without users every task passes.
func (cn *Content) AssigneeParamMatches(t *access.Task, raw string, user access.Asker) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || cn.Settings().Users == nil {
		return true
	}
	word := func(x string) string { return strings.TrimPrefix(strings.TrimSpace(x), "@") }
	if strings.Contains(raw, "|") {
		for _, x := range strings.Split(raw, "|") {
			if word(x) != "" && cn.assigneeIs(t, word(x), user) {
				return true
			}
		}
		return false
	}
	for _, x := range strings.Split(raw, ",") {
		x = strings.TrimSpace(x)
		if strings.HasPrefix(x, "-") {
			if cn.assigneeIs(t, word(x[1:]), user) {
				return false
			}
		} else if word(x) != "" && !cn.assigneeIs(t, word(x), user) {
			return false
		}
	}
	return true
}

// ParseDateWord: a date as quick-add reads one (TasksCore.parseDateWord),
// YYYY-MM-DD, "" when it isn't one: today · tomorrow/tmrw · mon…sun (the
// next one, never today) · +3 / +3d / +2w · 2026-10-03.
func (cn *Content) ParseDateWord(word string, today time.Time) string {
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
		if d, ok := cn.parseDay(w); ok {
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

// parseDay reads YYYY-MM-DD (ASCII digits, a real day).
func (cn *Content) parseDay(s string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", s, cn.Zone())
	return t, err == nil
}

// Today is the wiki's date (zone).
func (cn *Content) Today() time.Time {
	n := cn.Now().In(cn.Zone())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, cn.Zone())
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
}

// ParseTaskFilter: the filter the words of q make: #tag (#a|b either),
// -#tag, list:address, -list:address (a list's address read in the space
// home, ListRefIn: the main space where there is no page, a page's space
// in its embed; cleaned as a list's name, CleanList: a leading # dropped;
// one that names no list matches nothing; list:inbox the tasks in no list), !high and !low,
// is:updated, is:following, with users @name and from:name (and their -),
// the rest text.
func (cn *Content) ParseTaskFilter(q string, home access.Owner) taskFilter {
	users := cn.Settings().Users != nil
	var f taskFilter
	var text []string
	parts := func(w, sigil string) []string {
		var out []string
		for _, p := range strings.Split(w, "|") {
			if p = strings.ToLower(strings.TrimPrefix(p, sigil)); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	lists := func(w string) []string {
		var out []string
		for _, p := range strings.Split(w[len("list:"):], "|") {
			// Cleaned as a list's name (a # is a tag's, no part of a list's
			// address), as the browser's listWord does.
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
	from := func(w string) []string {
		var out []string
		for _, p := range strings.Split(w[len("from:"):], "|") {
			if p = strings.ToLower(strings.TrimPrefix(p, "@")); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	has := func(w, prefix string) bool {
		return len(w) > len(prefix) && strings.EqualFold(w[:len(prefix)], prefix)
	}
	for _, w := range strings.Fields(q) {
		low := strings.ToLower(w)
		switch {
		case low == "is:updated":
			f.updated = true
		case low == "is:following":
			f.following = true
		case low == "!" || low == "!high":
			f.importance = "high"
		case low == "!low":
			f.importance = "low"
		case has(w, "-list:"):
			f.excludeLists = append(f.excludeLists, lists(w[1:])...)
		case has(w, "list:"):
			f.listGroups = append(f.listGroups, lists(w))
		case users && has(w, "-from:"):
			f.excludeBy = append(f.excludeBy, from(w[1:])...)
		case users && has(w, "from:"):
			f.fromGroups = append(f.fromGroups, from(w))
		case strings.HasPrefix(w, "-#"):
			f.excludeTags = append(f.excludeTags, parts(w[1:], "#")...)
		case strings.HasPrefix(w, "#"):
			if g := parts(w, "#"); len(g) > 0 {
				f.tagGroups = append(f.tagGroups, g)
			}
		case users && strings.HasPrefix(w, "-@"):
			f.excludeAssignees = append(f.excludeAssignees, parts(w[1:], "@")...)
		case users && strings.HasPrefix(w, "@"):
			if g := parts(w, "@"); len(g) > 0 {
				f.assigneeGroups = append(f.assigneeGroups, g)
			}
		default:
			text = append(text, w)
		}
	}
	f.text = strings.ToLower(strings.Join(text, " "))
	return f
}

// Matches: the task passes the filter, for user (TasksCore.matchesFilter).
// t is only read.
func (f taskFilter) Matches(cn *Content, t *access.Task, user access.Asker) bool {
	if f.importance != "" && t.Importance != f.importance {
		return false
	}
	if f.updated && cn.NewsFor(t, user).Kind == "" {
		return false
	}
	if f.following && !cn.FollowedBy(t, user.Name) && cn.ListSince(t, user.Name) == "" {
		return false
	}
	if f.text != "" && !strings.Contains(strings.ToLower(t.Title), f.text) && !strings.Contains(strings.ToLower(t.Description), f.text) {
		return false
	}
	tags := tasksyntax.TaskTagsLower(t)
	for _, tag := range f.excludeTags {
		if tags[tag] {
			return false
		}
	}
	any := func(group []string, is func(string) bool) bool { return slices.ContainsFunc(group, is) }
	assignee := func(w string) bool { return cn.assigneeIs(t, w, user) }
	if any(f.excludeAssignees, assignee) {
		return false
	}
	for _, g := range f.assigneeGroups {
		if !any(g, assignee) {
			return false
		}
	}
	// Who made it: a private task is its user's own making.
	maker := t.CreatedBy
	if maker == "" && t.Private() {
		maker = user.Name
	}
	by := func(w string) bool {
		if w == "me" {
			w = user.Name
		}
		return maker != "" && w == maker
	}
	if any(f.excludeBy, by) {
		return false
	}
	for _, g := range f.fromGroups {
		if !any(g, by) {
			return false
		}
	}
	inList := func(n string) bool {
		if n == "inbox" || n == "none" {
			return t.List == ""
		}
		return t.List != "" && strings.ToLower(tasksyntax.ListRef(t.Owner, t.List)) == n
	}
	if any(f.excludeLists, inList) {
		return false
	}
	for _, g := range f.listGroups {
		if !any(g, inList) {
			return false
		}
	}
	for _, g := range f.tagGroups {
		if !any(g, func(tag string) bool { return tags[tag] }) {
			return false
		}
	}
	return true
}
