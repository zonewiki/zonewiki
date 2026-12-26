// Package tasksyntax is the tasks' syntax in page text and the names of
// task lists: [[tasks: …]] embeds, their parameters and settings,
// [[task:<id>]] references, how tags are written; a list's name, its
// address and its references, its place in words, the space list book.
// Pure code on strings and the task store's values: it reads no file and
// asks no wiki, which hands it what it needs (package wiki's tasks and
// lists operations, the web's embeds and the MCP tools' arguments).
//
// This file: the embeds and their params, [[task:<id>]] references, and
// how tags are written.

package tasksyntax

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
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
	// [text](/page/slug): a markdown link to a page, its text and slug.
	MdLinkRE = regexp.MustCompile(`\[([^\]]*)\]\(/page/([^)]+)\)`)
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

// legacyKeys: an embed's params of before format 3 (ParseTasksParams).
var legacyKeys = []string{"labels", "limit"}

// ParseTasksParams reads [[tasks: key=val …]]'s pairs; labels= and limit=,
// of before format 3, are read by nothing (a view's tabs say them now).
func ParseTasksParams(raw string) TasksParams {
	p := TasksParams{M: map[string]string{}}
	for _, token := range strings.Fields(raw) {
		k, v, ok := strings.Cut(token, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if slices.Contains(legacyKeys, k) {
			continue
		}
		if _, seen := p.M[k]; !seen {
			p.Keys = append(p.Keys, k)
		}
		p.M[k] = strings.TrimSpace(v)
	}
	return p
}

var (
	// A part of a filter word, as written: a|b is a and b, a\|b one, a pipe
	// of the tag's own (TasksCore.filterParts, tagPart).
	filterPartRE = regexp.MustCompile(`(?:\\\||[^|])+`)
	embedWordRE  = regexp.MustCompile(mdtext.NonSpaceClass + `+`)
	// A link to /tasks with a query, as a page or a task writes it: on its
	// own or after this wiki's address.
	tasksURLRE = regexp.MustCompile(`(^|[\s(<"'\[]|https?://[^\s/)]+)/tasks\?([^\s)"'\]<>#]*)`)
)

// FilterParts: what the parts of a filter word name: `a|b` a and b, `a\|b`
// the one a|b.
func FilterParts(word string) []string {
	parts := filterPartRE.FindAllString(word, -1)
	for i, p := range parts {
		parts[i] = partName(p)
	}
	return parts
}

func partName(part string) string { return strings.ReplaceAll(part, `\|`, "|") }

// renameInFilter: a tag= or new= value with the tag old (lowercase) renamed;
// a word keeps its "-" or "#", the commas and the pipes between tags stay.
func renameInFilter(raw, old, name string) string {
	words := strings.Split(raw, ",")
	for i, word := range words {
		words[i] = filterPartRE.ReplaceAllStringFunc(word, func(part string) string {
			bare := strings.TrimLeft(part, "-#")
			if strings.ToLower(partName(bare)) == old {
				return part[:len(part)-len(bare)] + strings.ReplaceAll(name, "|", `\|`)
			}
			return part
		})
	}
	return strings.Join(words, ",")
}

// EmbedUsesTag: an embed names the tag old (lowercase) in tag= or new=.
func EmbedUsesTag(p TasksParams, old string) bool {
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

// RenameTagInText: page or task text with the tag old (lowercase) renamed
// in its [[tasks: …]] embeds and its links to /tasks; code stays as written,
// as it does for a page's links.
func RenameTagInText(text, old, name string) string {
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
// that is (new tasks' tags, keep tasks) is its own, the list's, My
// tasks' or All tasks' (onPage). Those of All tasks, which has no filter
// (its tabs' names and limits are its tabs').
// Not list=: which list an embed shows is the page's to say, and a list is
// renamed by RenameListOp. A list's own settings are ListSettingKeys.
// paramOrder: the order new params are written in (SetEmbedArgs), wherever
// they are written: an embed, All tasks', My tasks'.
var (
	EmbedSettingKeys = []string{"tag", "assignee", "view", "group"}
	AllSettingKeys   = []string{"new", "view", "group"}
	paramOrder       = []string{"tag", "assignee", "new", "view", "group"}
	embedValueRE     = regexp.MustCompile(`^[^\[\]` + "`" + `]*$`)
)

// assigneeParamRE: assignee= as the dialog may write it: names, me and
// none, joined as tag= joins tags (a|b, a,-b).
var assigneeParamRE = regexp.MustCompile(`^-?[a-z0-9]+(-[a-z0-9]+)*([|,]-?[a-z0-9]+(-[a-z0-9]+)*)*$`)

// CheckEmbedSettings: set as params the dialog may write, each value
// trimmed; "" takes a param out. keys: those allowed.
//
//zone:complex 22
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
				if v = viewWord(v); v == "" {
					return nil, bad()
				}
			case "group":
				if v = strings.ToLower(v); !slices.Contains(tasksGroups, v) {
					return nil, bad()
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
		if !slices.Contains(keys, k) {
			continue // a key read by nothing (KeepOtherSettings)
		}
		one, err := CheckEmbedSettings(map[string]string{k: set[k]}, keys)
		if err != nil {
			oplog.Logf("%s: %v", where, err)
			continue
		}
		out[k] = one[k]
	}
	return out
}

// KeepOtherSettings: settings, a view's as a save writes them, with those
// of old (as its registry had them) that aren't among keys: a labels or
// limit of before format 3, a key written by hand, which nothing reads and
// a save keeps as it is.
func KeepOtherSettings(settings, old map[string]string, keys []string) map[string]string {
	for k, v := range old {
		if !slices.Contains(keys, k) {
			settings[k] = v
		}
	}
	return settings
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

// The tasks' views, by the names [[tasks: …]] and ?view= use beside the
// tabs' own: open, the Open tab whatever its name; closed, the closed
// tasks. Any other word is a tab's name (today is the tab named Today,
// where there is one).
var tasksViews = []string{"open", "closed"}

// tasksViewsRetired: the views' names of before 2026-11, no view's and no
// tab's: an embed with one opens the default, a registry's is left out.
var tasksViewsRetired = []string{"focus", "plan"}

// viewWord: v (trimmed) as view= keeps it: a view's name lowercase, else a
// tab's name as written (1-30 runes, "_" for a space, as tabText takes
// it), "" for neither.
func viewWord(v string) string {
	v = strings.TrimSpace(v)
	low := strings.ToLower(v)
	switch {
	case slices.Contains(tasksViews, low):
		return low
	case v == "" || slices.Contains(tasksViewsRetired, low) || strings.ContainsFunc(v, unicode.IsSpace) || !tabText(v, 30):
		return ""
	}
	return v
}

// EmbedView: the view an embed opens on: a view's name, or a tab's
// (OpenedTab finds it among the tabs drawn), "" for the default or a word
// that can be neither.
func EmbedView(p TasksParams) string { return viewWord(p.Get("view")) }

// OpenedTab: view (EmbedView) as the box with tabs opens on it: open,
// closed or "" as it is (over a tab of that name), else the name of the
// first filter tab it names ("_" and a space alike, runs of them as one,
// any case), else "", as no view= (the tab the browser tab remembers, else
// the leftmost). A view= no tab has is logged with where (the page or
// list); where "": the reader isn't shown the set it was written for (a
// box of each reader's own tabs, the default drawn in a set's place), so
// a name missing there is no mistake of the page's.
func OpenedTab(view string, tabs []TaskTab, where string) string {
	if view == "" || slices.Contains(tasksViews, view) {
		return view
	}
	key := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(s, "_", " ")), " "))
	}
	for _, t := range tabs {
		if !t.Open && key(t.Name) == key(view) {
			return t.Name
		}
	}
	if where != "" {
		oplog.Logf("%s: view=%s names no tab: it opens as without one", where, view)
	}
	return ""
}

// IsTrue: a yes/no param (keep=1, home=yes).
func IsTrue(v string) bool { return people.Truthy(strings.TrimSpace(v)) }

// TaskTagsLower: t's tags lowercase, as a set: a tag matches whatever its
// case.
func TaskTagsLower(t *taskmodel.Task) map[string]bool {
	out := map[string]bool{}
	for _, tag := range t.Tags {
		out[strings.ToLower(tag)] = true
	}
	return out
}

// Retag: tags with those of add it lacks appended and those of remove taken
// off, case ignored (a tag it has keeps its spelling). One that both name, in
// two spellings, is spelled as in add where tags has it, in its place, and
// not put on where it hasn't; named the same in both, it is taken off.
func Retag(tags, add, remove []string) []string {
	adds, drop, anew, have := map[string]string{}, map[string]bool{}, map[string]string{}, map[string]bool{}
	for _, t := range slices.Backward(add) { // of two spellings the first
		adds[strings.ToLower(t)] = t
	}
	for _, t := range remove {
		k := strings.ToLower(t)
		if to, both := adds[k]; both && to != t {
			anew[k] = to
		} else {
			drop[k] = true
		}
	}
	out := []string{}
	for _, t := range tags {
		k := strings.ToLower(t)
		have[k] = true
		if to, ok := anew[k]; ok {
			t = to
		}
		if !drop[k] {
			out = append(out, t)
		}
	}
	for _, t := range add {
		k := strings.ToLower(t)
		if !have[k] && !drop[k] && anew[k] == "" {
			out = append(out, t)
			have[k] = true
		}
	}
	return out
}

// TagParamMatches: a task passes an embed's tag= (TasksCore.tagParamToQuery):
// `a|b` any of them (FilterParts), else comma-separated tags all there, `-tag` excluding.
func TagParamMatches(t *taskmodel.Task, raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	tags := TaskTagsLower(t)
	if strings.Contains(raw, "|") {
		for _, x := range FilterParts(raw) {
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

// The words of a due date: PlusDaysRE +3, +3d, +2w (days or weeks from
// today); IsoDateRE 2026-12-08.
var (
	PlusDaysRE = regexp.MustCompile(`^\+(\d{1,3})([dw]?)$`)
	IsoDateRE  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// Weekdays: the weekdays' names a due date may be written as, from Monday.
var Weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// IsoDay: the day of t as YYYY-MM-DD, in t's own location: Today's and
// Now's are the wiki's timezone's already, any other time is put in it
// first (t.In(Zone())).
func IsoDay(t time.Time) string { return t.Format("2006-01-02") }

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

// KeySet: m's keys as a set.
func KeySet[V any](m map[string]V) map[string]bool {
	set := make(map[string]bool, len(m))
	for k := range m {
		set[k] = true
	}
	return set
}
