// The step to format 3's rules for the text of pages and tasks (The step
// to format 3 in docs/spec/deployment.md): each [[tasks: …]] as format 3
// reads it, its mine=1 a list=mine, its labels= and limit= gone (they are
// its source's tabs now), the tab it opened on said by its name. Worked
// out on text; the step reads and lands the pages and task files
// (tasks.StepToTabs).

package tasksyntax

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/taskmodel"
)

// TabStepSources: what the text rules read of the registries as the step
// leaves them (StepRegistryTabs).
type TabStepSources struct {
	// All: All tasks' set for everybody (the main registry's); nil: Open
	// alone.
	All []TaskTab
	// List: the set of the list ref names, read in the space home, and
	// whose list it is; ok false where it names no list the step knows
	// (another's private/, a list that isn't there).
	List func(ref string, home taskmodel.Owner) (tabs []TaskTab, owner taskmodel.Owner, ok bool)
	// Full: TabStepScope.Full. Without, only what is written in the old
	// words changes: a bare embed of All tasks is left to open where All
	// tasks does now.
	Full bool
	// Rendered: the [[…]] of a body that render as a link, by their place
	// among its mdtext.WikilinkRE matches outside code
	// (render.RenderedWikilinks); nil: each one not escaped.
	Rendered func(body string) map[int]string
}

// stepBlankLineRE: a blank line, which no embed holds.
var stepBlankLineRE = regexp.MustCompile(`\n[ \t\r]*\n`)

// StepTabsText: text, a page's or a task's, read in the space home, with
// each [[tasks: …]] that is one as format 3 reads it (stepEmbedArgs): as
// a link is found, outside code and the front matter, not escaped, in no
// indented block (src.Rendered), its words holding no [[ nor a blank
// line. The rest, and an embed that says nothing to change, as written.
// where: the page or task, for the log ("" none: a look whether it
// changes).
func StepTabsText(text string, home taskmodel.Owner, src TabStepSources, where string) string {
	if !TasksRE.MatchString(text) {
		return text
	}
	head, body := "", text
	if _, b := mdtext.ParseFrontmatter(text); b != text && strings.HasSuffix(text, b) {
		head, body = text[:len(text)-len(b)], b
	}
	masked, stash := mdtext.MaskCode(body)
	links := mdtext.WikilinkRE.FindAllStringIndex(masked, -1)
	embed := func(ix []int) []int { return stepEmbedAt(masked, ix) }
	rendered := stepRendered(masked, stash, links, embed, src.Rendered)
	var out strings.Builder
	last := 0
	for i, ix := range links {
		at := embed(ix)
		if at == nil || !rendered(i) {
			continue
		}
		if n, ok := stepEmbed(masked[ix[0]:ix[1]], at, home, src, where); ok {
			out.WriteString(masked[last:ix[0]] + n)
			last = ix[1]
		}
	}
	if last == 0 {
		return text
	}
	out.WriteString(masked[last:])
	return head + mdtext.UnmaskCode(out.String(), stash)
}

// stepEmbedAt: the TasksRE match (its indexes) that the link at ix in
// masked is, nil where it is none: no embed, an escaped one, or one whose
// words hold a blank line.
func stepEmbedAt(masked string, ix []int) []int {
	m := masked[ix[0]:ix[1]]
	at := TasksRE.FindStringSubmatchIndex(m)
	if at == nil || at[0] != 0 || at[1] != len(m) || stepBlankLineRE.MatchString(m) || ix[0] > 0 && masked[ix[0]-1] == '\\' {
		return nil
	}
	return at
}

// stepEmbed: the embed m (its TasksRE indexes at) as format 3 reads it
// (stepEmbedArgs), and true where that is another text.
func stepEmbed(m string, at []int, home taskmodel.Owner, src TabStepSources, where string) (string, bool) {
	args, ok := stepEmbedArgs(m[at[2]:at[3]], home, src, where)
	if !ok {
		return m, false
	}
	if at[2] > 0 && m[at[2]-1] == ':' && args != "" {
		args = " " + args
	}
	return m[:at[2]] + args + m[at[3]:], true
}

// stepRendered: whether the i-th of links (in masked, MaskCode's body
// with stash) renders as a link, as of says (nil: each one does). An
// embed across lines is asked on one line, which render takes for no
// link: its line breaks as spaces, the rest as written.
func stepRendered(masked string, stash []string, links [][]int, embed func([]int) []int, of func(string) map[int]string) func(int) bool {
	if of == nil {
		return func(int) bool { return true }
	}
	flat := []byte(masked)
	for _, ix := range links {
		if embed(ix) != nil {
			for j := ix[0]; j < ix[1]; j++ {
				if flat[j] == '\n' || flat[j] == '\r' {
					flat[j] = ' '
				}
			}
		}
	}
	got := of(mdtext.UnmaskCode(string(flat), stash))
	return func(i int) bool { _, ok := got[i]; return ok }
}

// stepEmbedArgs: an embed's params as format 3 reads them, and true where
// that is another text: mine=1 is list=mine (in the first one's place,
// list= beside it out: mine=1 won over it); labels= and limit= go
// (logged); then the view (stepEmbedView). Each word changed in its place,
// one gone with the space before it, view= added at the end: the other
// words and the spacing, line breaks too, as written.
func stepEmbedArgs(args string, home taskmodel.Owner, src TabStepSources, where string) (string, bool) {
	p := parseEmbedParams(args, true)
	mine := IsTrue(p.Get("mine"))
	ixs := embedWordRE.FindAllStringIndex(args, -1)
	words := make([]string, len(ixs)) // "" for one gone
	changed, listSaid := false, false
	for i, ix := range ixs {
		word := args[ix[0]:ix[1]]
		k, v, ok := strings.Cut(word, "=")
		switch key := strings.ToLower(k); {
		case !ok:
		case mine && (key == "mine" || key == "list"):
			changed, word = true, ""
			if key == "mine" && IsTrue(v) && !listSaid {
				word, listSaid = "list="+MineRef, true
			}
		case slices.Contains(legacyKeys, key):
			if where != "" {
				oplog.Logf("%s: [[tasks: %s]]: %s dropped, a view's tabs say it now", where, strings.TrimSpace(args), word)
			}
			changed, word = true, ""
		}
		words[i] = word
	}
	add, viewChanged := stepEmbedView(words, labelsSecond(p.Get("labels")), home, src, where)
	if !changed && !viewChanged {
		return args, false
	}
	return joinStepWords(args, ixs, words, add), true
}

// joinStepWords: args with each word at ixs as words has it ("" gone,
// with the space before it, or after it where it leads), and add ("" none)
// after the last, before the spaces that end args.
func joinStepWords(args string, ixs [][]int, words []string, add string) string {
	var b strings.Builder
	last, lead, wrote := 0, "", false
	for i, ix := range ixs {
		gap := args[last:ix[0]]
		last = ix[1]
		if i == 0 {
			lead = gap
		}
		if words[i] == "" {
			continue
		}
		if !wrote {
			gap = lead
		}
		b.WriteString(gap + words[i])
		wrote = true
	}
	if add != "" {
		if wrote {
			b.WriteString(" ")
		}
		b.WriteString(add)
	}
	return b.String() + args[last:]
}

// stepEmbedView: in words (an embed's, after mine= and the old words; ""
// one gone) the tab it opened on said by its name: each view= set (or
// gone) in place, or the word to add ("" none); true where it changed.
// All tasks (no list=, nor updates=) without view= opened on its filter
// tab (stepAllView); a view of today on its source's (stepTodayView).
func stepEmbedView(words []string, second string, home taskmodel.Owner, src TabStepSources, where string) (string, bool) {
	p := ParseTasksParams(strings.Join(words, " "))
	switch {
	case IsTrue(p.Get("updates")):
	case !p.Has("list") && !p.Has("view"):
		if v := stepAllView(second, home, src, where); v != "" {
			return "view=" + v, true
		}
	case strings.EqualFold(p.Get("view"), "today"):
		if v, ok := stepTodayView(p.Get("list"), home, src, where); ok {
			for i, word := range words {
				if k, _, ok := strings.Cut(word, "="); ok && strings.ToLower(k) == "view" {
					words[i] = ""
					if v != "" {
						words[i] = k + "=" + v
					}
				}
			}
			return "", true
		}
	}
	return "", false
}

// stepAllView: the view= of an All tasks embed without one, as view=
// writes it: the tab labels= named second (second), where All tasks'
// set has it, else All tasks' first filter tab; without second, so only
// where Full; "" none, and so where home isn't the main space's (another
// place's tab isn't named in its text).
func stepAllView(second string, home taskmodel.Owner, src TabStepSources, where string) string {
	if second == "" && !src.Full || home != taskmodel.SharedOwner {
		return ""
	}
	return viewParam(cmp.Or(OpenedTab(second, src.All, ""), firstFilterTab(src.All)), where)
}

// stepTodayView: what a view of today on the source list= names (list,
// as written) becomes, and true where it changes: the name of the first
// filter tab of the list or All tasks (where that isn't Today itself);
// on the Inbox, which has no such tab, none ("": it goes), and so on a
// list of another place than home (its tab isn't named in home's text:
// the list opens where its own view says). My tasks' stays (its set has
// Today), as does one of a list the step doesn't know, or a tab view=
// can't name.
func stepTodayView(list string, home taskmodel.Owner, src TabStepSources, where string) (string, bool) {
	tabs, owner, known := src.All, taskmodel.SharedOwner, true
	switch name := CleanList(list); {
	case name == MineRef:
		return "", false
	case name != "" && name != AllRef:
		tabs, owner, known = src.List(list, home)
		if !known && (name == InboxRef || name == "none") {
			return "", true
		}
	}
	first := firstFilterTab(tabs)
	if !known || first == "" || strings.EqualFold(first, "today") {
		return "", false
	}
	if owner != home {
		return "", true
	}
	v := viewParam(first, where)
	return v, v != ""
}

// labelsSecond: the name labels= gave the second tab (as legacyTabs reads
// it), "" for none.
func labelsSecond(labels string) string {
	names := strings.Split(labels, ",")
	if len(names) < 2 {
		return ""
	}
	return mdtext.RunePrefix(strings.TrimSpace(strings.ReplaceAll(names[1], "_", " ")), 30)
}

// viewParam: a tab's name as view= writes it ("_" for a space), "" where
// view= can't say it, or reads it as a view's (readsAsView).
func viewParam(name, where string) string {
	v := strings.ReplaceAll(name, " ", "_")
	if v == "" || viewWord(v) == "" || !embedValueRE.MatchString(v) || readsAsView(v, where) {
		return ""
	}
	return v
}
