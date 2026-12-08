// The tasks' syntax in page text: [[tasks: …]] embeds and
// their params, [[task:<id>]] references, and how tags are written.

package wiki

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
)

var spaceRunRE = regexp.MustCompile(mdtext.SpaceClass + `+`)

// CleanList: a list name as stored and matched: trimmed, lowercase, one
// word, no leading "#"; "" for no list.
func CleanList(name string) string {
	return strings.Trim(spaceRunRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(name), "#"))), "-"), "-")
}

var (
	// [[tasks: …]], with a colon so a link [[Tasks]] stays a link.
	TasksRE = regexp.MustCompile(`(?i)\[\[tasks:` + mdtext.SpaceClass + `*([^\]]*)\]\]`)
	// [[task:…]]: one task, by its id or its first characters, four or more
	// (Zonewiki writes ShortIDLen of them).
	TaskRefRE = regexp.MustCompile(`\[\[task:([0-9a-fA-F][0-9a-fA-F-]{3,35})\]\]`)
	mdLinkRE  = regexp.MustCompile(`\[([^\]]*)\]\(/page/([^)]+)\)`)
)

// TasksParams are an embed's key=value pairs, in order. src: where they are
// written, for the settings dialog (nil: nowhere it can change).
type TasksParams struct {
	Keys []string          // the keys in the order written
	M    map[string]string // each key's value
	Src  *EmbedSrc         // where they are written (nil: nowhere they can be changed)
}

// EmbedSrc: where an embed's params are written: the index-th [[tasks: …]]
// of a page, outside code (-1: the settings of All tasks, allTasksFile),
// and the params as written there.
type EmbedSrc struct {
	Index int
	Raw   string
}

// Get: the value of k, "" where it isn't set.
func (p TasksParams) Get(k string) string { return p.M[k] }

// Has: k is set, to whatever value, the empty one too.
func (p TasksParams) Has(k string) bool { _, ok := p.M[k]; return ok }

// With is a copy with k set (last when new).
func (p TasksParams) With(k, v string) TasksParams {
	c := TasksParams{Keys: append([]string(nil), p.Keys...), M: map[string]string{}, Src: p.Src}
	for key, val := range p.M {
		c.M[key] = val
	}
	if _, ok := c.M[k]; !ok {
		c.Keys = append(c.Keys, k)
	}
	c.M[k] = v
	return c
}

// EmbedArgs: what follows "tasks:" in a TasksRE match.
func EmbedArgs(m []string) string { return m[1] }

// ParseTasksParams reads [[tasks: key=val …]]'s pairs.
func ParseTasksParams(raw string) TasksParams {
	p := TasksParams{M: map[string]string{}}
	for _, token := range strings.Fields(raw) {
		k, v, ok := strings.Cut(token, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if _, seen := p.M[k]; !seen {
			p.Keys = append(p.Keys, k)
		}
		p.M[k] = strings.TrimSpace(v)
	}
	return p
}

var (
	filterWordRE = regexp.MustCompile(`[^,|]+`)
	embedWordRE  = regexp.MustCompile(mdtext.NonSpaceClass + `+`)
	// A link to /tasks with a query, as a page or a task writes it: on its
	// own or after this wiki's address.
	tasksURLRE = regexp.MustCompile(`(^|[\s(<"'\[]|https?://[^\s/)]+)/tasks\?([^\s)"'\]<>#]*)`)
)

// renameInFilter: a tag= or new= value with the tag old (lowercase) renamed;
// a word keeps its "-" or "#", the commas and pipes stay.
func renameInFilter(raw, old, name string) string {
	return filterWordRE.ReplaceAllStringFunc(raw, func(word string) string {
		bare := strings.TrimLeft(word, "-#")
		if strings.ToLower(bare) == old {
			return word[:len(word)-len(bare)] + name
		}
		return word
	})
}

// embedUsesTag: an embed names the tag old (lowercase) in tag= or new=.
func embedUsesTag(p TasksParams, old string) bool {
	return renameInFilter(p.Get("tag"), old, "\x00") != p.Get("tag") ||
		renameInFilter(p.Get("new"), old, "\x00") != p.Get("new")
}

// renameInEmbed: an embed's params with the tag old (lowercase) renamed, the
// other params and the spacing as written.
func renameInEmbed(args, old, name string) string {
	return embedWordRE.ReplaceAllStringFunc(args, func(word string) string {
		k, v, ok := strings.Cut(word, "=")
		switch key := strings.ToLower(k); {
		case !ok:
		case key == "tag" || key == "new":
			return k + "=" + renameInFilter(v, old, name)
		}
		return word
	})
}

// renameInTasksURL: a link's query with the tag old (lowercase) renamed in
// tag=; the other params as written.
func renameInTasksURL(query, old, name string) string {
	parts := strings.Split(query, "&")
	for i, part := range parts {
		k, v, _ := strings.Cut(part, "=")
		value, err := url.QueryUnescape(v)
		if err != nil {
			continue
		}
		renamed := value
		if k == "tag" {
			renamed = renameInFilter(value, old, name)
		}
		if renamed != value {
			parts[i] = k + "=" + url.QueryEscape(renamed)
		}
	}
	return strings.Join(parts, "&")
}

// renameTagInText: page or task text with the tag old (lowercase) renamed
// in its [[tasks: …]] embeds and its links to /tasks; code stays as written,
// as it does for a page's links.
func renameTagInText(text, old, name string) string {
	masked, stash := mdtext.MaskCode(text)
	masked = TasksRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := TasksRE.FindStringSubmatchIndex(m) // at[2:4]: the args
		return m[:at[2]] + renameInEmbed(m[at[2]:at[3]], old, name) + m[at[3]:]
	})
	masked = tasksURLRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := strings.Index(m, "/tasks?") + len("/tasks?")
		return m[:at] + renameInTasksURL(m[at:], old, name)
	})
	return mdtext.UnmaskCode(masked, stash)
}

// The params the settings dialog sets on an embed (js/tasksettings.js): how
// the page looks at what it shows (the tab, the grouping, a filter); what
// that is (its limit, tab names, new tasks' tags) is its own, the list's, My
// tasks' or All tasks' (onPage). Those of All tasks, which has no filter.
// Not list=: which list an embed shows is the page's to say, and a list is
// renamed by RenameListOp. A list's own settings are ListSettingKeys.
// paramOrder: the order new params are written in (SetEmbedArgs), wherever
// they are written: an embed, All tasks', My tasks'.
var (
	EmbedSettingKeys = []string{"tag", "assignee", "view", "group"}
	AllSettingKeys   = []string{"new", "view", "group", "limit", "labels"}
	paramOrder       = []string{"tag", "assignee", "new", "view", "group", "limit", "labels"}
	embedValueRE     = regexp.MustCompile(`^[^\[\]` + "`" + `]*$`)
)

// assigneeParamRE: assignee= as the dialog may write it: names, me and
// none, joined as tag= joins tags (a|b, a,-b).
var assigneeParamRE = regexp.MustCompile(`^-?[a-z0-9]+(-[a-z0-9]+)*([|,]-?[a-z0-9]+(-[a-z0-9]+)*)*$`)

// CheckEmbedSettings: set as params the dialog may write, each value
// trimmed; "" takes a param out. keys: those allowed.
func CheckEmbedSettings(set map[string]string, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range set {
		v = strings.TrimSpace(v)
		bad := func() error { return refusal.Refuse(msgTaskEmbedValueInvalid, k, v) }
		if !slices.Contains(keys, k) {
			return nil, refusal.Refuse(msgTaskEmbedNotSetting, k)
		}
		if len(v) > 300 || !embedValueRE.MatchString(v) || len(strings.Fields(v)) > 1 {
			return nil, bad()
		}
		if v != "" {
			switch k {
			case "view":
				if v = strings.ToLower(v); !slices.Contains(tasksViews, v) {
					return nil, bad()
				}
			case "group":
				if v = strings.ToLower(v); !slices.Contains(tasksGroups, v) {
					return nil, bad()
				}
			case "limit":
				if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 99 {
					return nil, refusal.Refuse(msgTaskEmbedLimitInvalid)
				}
			case "keep", "noshare":
				if !IsTrue(v) {
					return nil, bad()
				}
				v = "1"
			case "home":
				if v = strings.ToLower(v); v != "off" {
					return nil, refusal.Refuse(msgTaskEmbedHomeInvalid)
				}
			case "new":
				v = strings.Join(taskmodel.CleanTags(strings.Split(v, ",")), ",")
			case "assignee":
				if v = strings.ReplaceAll(strings.ToLower(v), "@", ""); !assigneeParamRE.MatchString(v) {
					return nil, refusal.Refuse(msgTaskEmbedAssigneeInvalid)
				}
			}
		}
		out[k] = v
	}
	return out, nil
}

// ValidSettings: of the settings set as a registry holds them, those
// CheckEmbedSettings takes, each on its own: a value that is wrong (a
// registry edited by hand, a name from before) is left out and logged, the
// settings beside it stay. where: the file, for the log.
func ValidSettings(set map[string]string, keys []string, where string) map[string]string {
	out := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		one, err := CheckEmbedSettings(map[string]string{k: set[k]}, keys)
		if err != nil {
			oplog.Logf("%s: %v", where, err)
			continue
		}
		out[k] = one[k]
	}
	return out
}

// SetEmbedArgs: an embed's params as written with those of set changed: a
// param keeps its place, a new one goes last (in EmbedSettingKeys' order),
// one set to "" goes; the others stay as written.
func SetEmbedArgs(args string, set map[string]string) string {
	var out []string
	done := map[string]bool{}
	for _, word := range strings.Fields(args) {
		k, _, ok := strings.Cut(word, "=")
		key := strings.ToLower(k)
		v, changes := set[key]
		switch {
		case !ok || !changes:
			out = append(out, word)
		case !done[key] && v != "":
			out = append(out, key+"="+v)
		}
		done[key] = done[key] || ok && changes
	}
	for _, k := range paramOrder {
		if v := set[k]; v != "" && !done[k] {
			out = append(out, k+"="+v)
		}
	}
	return strings.Join(out, " ")
}

// ErrEmbedChanged: the embed isn't written as the dialog saw it.
var ErrEmbedChanged = refusal.RefuseAs(refusal.RefusedConflict, msgTaskEmbedPageChanged)

// SetEmbedParams: text with the params of its n-th [[tasks: …]] outside
// code changed (SetEmbedArgs); was: the params as the caller saw them, and
// anything else there is ErrEmbedChanged.
func SetEmbedParams(text string, n int, was string, set map[string]string) (string, error) {
	masked, stash := mdtext.MaskCode(text)
	all := TasksRE.FindAllStringSubmatchIndex(masked, -1)
	if n < 0 || n >= len(all) {
		return "", ErrEmbedChanged
	}
	at := all[n]
	from, to := at[2], at[3] // the args
	if masked[from:to] != was {
		return "", ErrEmbedChanged
	}
	args := SetEmbedArgs(was, set)
	if args != "" {
		args = " " + args
	}
	head := strings.TrimRight(masked[:from], " \t")
	return mdtext.UnmaskCode(head+args+masked[to:], stash), nil
}

// What the Open tab shows, by the names group= uses: one list (none), the
// Plan board by start date (day), a section per assignee (person), a
// section per list (list).
var tasksGroups = []string{"none", "day", "person", "list"}

// EmbedGroup: what a view says its Open tab shows: its group=, "" when it
// says none (the board by day then).
func EmbedGroup(p TasksParams) string {
	if v := strings.ToLower(strings.TrimSpace(p.Get("group"))); slices.Contains(tasksGroups, v) {
		return v
	}
	return ""
}

// The tasks' views, by the names [[tasks: view=…]] and ?view= use: which
// tasks a view shows. Today: what is to do now; open: every open task (how,
// group= says); closed: the closed ones.
var tasksViews = []string{"today", "open", "closed"}

// EmbedView: the view an embed opens on, "" for the default or an unknown name.
func EmbedView(p TasksParams) string {
	v := strings.ToLower(strings.TrimSpace(p.Get("view")))
	for _, name := range tasksViews {
		if v == name {
			return v
		}
	}
	return ""
}

// IsTrue: a yes/no param (keep=1, home=yes).
func IsTrue(v string) bool { return people.Truthy(strings.TrimSpace(v)) }

// TaskTagsLower: t's tags lowercase, as a set: a tag matches whatever its
// case.
func TaskTagsLower(t *Task) map[string]bool {
	out := map[string]bool{}
	for _, tag := range t.Tags {
		out[strings.ToLower(tag)] = true
	}
	return out
}

// Retag: tags with those of add it lacks appended and those of remove taken
// off, case ignored (a tag it has keeps its spelling).
func Retag(tags, add, remove []string) []string {
	all := append([]string{}, tags...)
	have := map[string]bool{}
	for _, t := range tags {
		have[strings.ToLower(t)] = true
	}
	for _, t := range add {
		if !have[strings.ToLower(t)] {
			all = append(all, t)
			have[strings.ToLower(t)] = true
		}
	}
	drop := map[string]bool{}
	for _, t := range remove {
		drop[strings.ToLower(t)] = true
	}
	out := []string{}
	for _, t := range all {
		if !drop[strings.ToLower(t)] {
			out = append(out, t)
		}
	}
	return out
}

// TagParamMatches: a task passes an embed's tag= (TasksCore.tagParamToQuery):
// `a|b` any of them, else comma-separated tags all there, `-tag` excluding.
func TagParamMatches(t *Task, raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	tags := TaskTagsLower(t)
	if strings.Contains(raw, "|") {
		for _, x := range strings.Split(raw, "|") {
			if strings.TrimSpace(x) != "" && tags[strings.ToLower(strings.TrimLeft(strings.TrimSpace(x), "#"))] {
				return true
			}
		}
		return false
	}
	for _, x := range strings.Split(raw, ",") {
		x = strings.ToLower(strings.TrimLeft(strings.TrimSpace(x), "#"))
		if strings.HasPrefix(x, "-") {
			if tags[x[1:]] {
				return false
			}
		} else if x != "" && !tags[x] {
			return false
		}
	}
	return true
}

// AssigneeGone: the shared task's assignee no longer has it
// (TasksCore.assigneeGone): someone who can no longer be given tasks, or
// who doesn't write in its list's space (writesIn: a space they left, or
// that the list moved to since, or one they only read now). The name
// stays on the task: back among who writes there, it is theirs as before;
// until then it counts as no one's.
func (wk *Wiki) AssigneeGone(t *Task) bool { return wk.assigneeGoneIn(wk.Settings(), t) }

// assigneeGoneIn: AssigneeGone under the settings s.
func (wk *Wiki) assigneeGoneIn(s *Settings, t *Task) bool {
	return t.Assignee != "" && (!s.Assignable(t.Assignee) || !wk.writesIn(s, wk.OwnerPlace(t.Owner), t.Assignee))
}

// assigneeIs: t's assignee is what word names, for user: a user's name,
// "me" (user) or "none": no one, or someone who can no longer be given
// tasks (TasksCore.assigneeIs). A private task has no assignee and is its
// user's own, in their personal space or a private space of theirs (its
// place is theirs: Own): it is "me" to them, and not "none".
func (wk *Wiki) assigneeIs(t *Task, word string, user Asker) bool {
	switch word {
	case "none":
		return !t.Private() && (t.Assignee == "" || wk.AssigneeGone(t))
	case "me":
		return user.Name != "" && (t.Assignee == user.Name || t.Private() && wk.Own(wk.OwnerPlace(t.Owner), user))
	}
	return t.Assignee == word
}

// AssigneeParamMatches: a task passes an embed's assignee= for user, read
// as tag= is (TagParamMatches): `a|b` either's, else each word must hold,
// `-a` not theirs. Without users every task passes.
func (wk *Wiki) AssigneeParamMatches(t *Task, raw string, user Asker) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || wk.Settings().Users == nil {
		return true
	}
	word := func(x string) string { return strings.TrimPrefix(strings.TrimSpace(x), "@") }
	if strings.Contains(raw, "|") {
		for _, x := range strings.Split(raw, "|") {
			if word(x) != "" && wk.assigneeIs(t, word(x), user) {
				return true
			}
		}
		return false
	}
	for _, x := range strings.Split(raw, ",") {
		x = strings.TrimSpace(x)
		if strings.HasPrefix(x, "-") {
			if wk.assigneeIs(t, word(x[1:]), user) {
				return false
			}
		} else if word(x) != "" && !wk.assigneeIs(t, word(x), user) {
			return false
		}
	}
	return true
}

// NewTaskTags: the tags a new task gets in an embed with these params:
// those of new=, else the single tags of tag= (not an a|b group, not -tag).
// Its list is no tag: the task is in it (Task.List).
func NewTaskTags(p TasksParams) []string {
	if tags := taskmodel.CleanTags(strings.Split(p.Get("new"), ",")); len(tags) > 0 {
		return tags
	}
	var tags []string
	if raw := strings.TrimSpace(p.Get("tag")); raw != "" && !strings.Contains(raw, "|") {
		for _, t := range strings.Split(raw, ",") {
			if t = strings.TrimSpace(t); !strings.HasPrefix(t, "-") {
				tags = append(tags, t)
			}
		}
	}
	return taskmodel.CleanTags(tags)
}

var (
	plusDaysRE = regexp.MustCompile(`^\+(\d{1,3})([dw]?)$`)
	isoDateRE  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

var weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// ParseDateWord: a date as quick-add reads one (TasksCore.parseDateWord),
// YYYY-MM-DD, "" when it isn't one: today · tomorrow/tmrw · mon…sun (the
// next one, never today) · +3 / +3d / +2w · 2026-10-03.
func (wk *Wiki) ParseDateWord(word string, today time.Time) string {
	w := strings.ToLower(strings.TrimSpace(word))
	switch w {
	case "today":
		return IsoDay(today)
	case "tomorrow", "tmrw":
		return IsoDay(today.AddDate(0, 0, 1))
	}
	if m := plusDaysRE.FindStringSubmatch(w); m != nil {
		n, _ := strconv.Atoi(m[1]) // at most three digits
		if m[2] == "w" {
			n *= 7
		}
		return IsoDay(today.AddDate(0, 0, n))
	}
	if isoDateRE.MatchString(w) {
		if d, ok := wk.parseDay(w); ok {
			return IsoDay(d)
		}
		return ""
	}
	if len([]rune(w)) >= 3 {
		for i, name := range weekdays {
			if strings.HasPrefix(name, w) {
				wd := (int(today.Weekday()) + 6) % 7
				return IsoDay(today.AddDate(0, 0, (i-wd+6)%7+1))
			}
		}
	}
	return ""
}

// IsoDay: the day of t as YYYY-MM-DD, in t's own location: Today's and
// Now's are the wiki's timezone's already, any other time is put in it
// first (t.In(Zone())).
func IsoDay(t time.Time) string { return t.Format("2006-01-02") }

// parseDay reads YYYY-MM-DD (ASCII digits, a real day).
func (wk *Wiki) parseDay(s string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", s, wk.Zone())
	return t, err == nil
}

// Today is the wiki's date (zone).
func (wk *Wiki) Today() time.Time {
	n := wk.Now().In(wk.Zone())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, wk.Zone())
}

// ShortIDLen: [[task:…]] names a task by this many characters of its id.
const ShortIDLen = 8

// SortedKeys: m's keys in order, for what must come out the same each time
// (a list, a message, a file).
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// keySet: m's keys as a set.
func keySet[V any](m map[string]V) map[string]bool {
	set := make(map[string]bool, len(m))
	for k := range m {
		set[k] = true
	}
	return set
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
func (wk *Wiki) ParseTaskFilter(q string, home Owner) taskFilter {
	users := wk.Settings().Users != nil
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
			switch p = CleanList(p); {
			case p == "":
			case p == InboxRef || p == "none":
				out = append(out, p)
			default:
				out = append(out, ListRefIn(p, home))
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
func (f taskFilter) Matches(wk *Wiki, t *Task, user Asker) bool {
	if f.importance != "" && t.Importance != f.importance {
		return false
	}
	if f.updated && wk.NewsFor(t, user).Kind == "" {
		return false
	}
	if f.following && !wk.FollowedBy(t, user.Name) && wk.ListSince(t, user.Name) == "" {
		return false
	}
	if f.text != "" && !strings.Contains(strings.ToLower(t.Title), f.text) && !strings.Contains(strings.ToLower(t.Description), f.text) {
		return false
	}
	tags := TaskTagsLower(t)
	for _, tag := range f.excludeTags {
		if tags[tag] {
			return false
		}
	}
	any := func(group []string, is func(string) bool) bool { return slices.ContainsFunc(group, is) }
	assignee := func(w string) bool { return wk.assigneeIs(t, w, user) }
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
		return t.List != "" && strings.ToLower(ListRef(t.Owner, t.List)) == n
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
