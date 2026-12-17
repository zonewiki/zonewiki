// The step to format 3's rules for the text of pages and tasks (The step
// to format 3 in docs/spec/deployment.md): each [[tasks: …]] as format 3
// reads it, its mine=1 a list=mine, its labels= and limit= gone (they are
// its source's tabs now), the tab it opened on said by its name. Worked
// out on text; the step reads and lands the pages and task files
// (tasks.StepToTabs).

package tasksyntax

import (
	"cmp"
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
}

// TabStepHome: what the step reads of the place of a text: whose lists
// a plain list name there is (Lists), and whether every reader of the
// text sees the main space (SeesMain: the main space's own text's do),
// so its tabs may be named there: asked of the text's place, not its
// lists' (the guide's lists are the main space's, its readers everyone).
type TabStepHome struct {
	Lists    taskmodel.Owner
	SeesMain bool
}

// StepTabsText: text, a page's or a task's, read in its place home, with
// each [[tasks: …]] a page renders as an embed as format 3 reads it
// (stepEmbedArgs): as web's renderMd finds them, each TasksRE match past
// the front matter and outside code (an escaped one, one in an indented
// block or an HTML comment too). The rest, and an embed that says nothing
// to change, as written. where: the page or task, for the log ("" none: a
// look whether it changes).
func StepTabsText(text string, home TabStepHome, src TabStepSources, where string) string {
	if !TasksRE.MatchString(text) {
		return text
	}
	head, body := "", text
	if _, b := mdtext.ParseFrontmatter(text); b != text && strings.HasSuffix(text, b) {
		head, body = text[:len(text)-len(b)], b
	}
	masked, stash := mdtext.MaskCode(body)
	changed := false
	stepped := TasksRE.ReplaceAllStringFunc(masked, func(m string) string {
		n, ok := stepEmbed(m, TasksRE.FindStringSubmatchIndex(m), home, src, where)
		changed = changed || ok
		return n
	})
	if !changed {
		return text
	}
	return head + mdtext.UnmaskCode(stepped, stash)
}

// stepEmbed: the embed m (its TasksRE indexes at) as format 3 reads it
// (stepEmbedArgs), and true where that is another text.
func stepEmbed(m string, at []int, home TabStepHome, src TabStepSources, where string) (string, bool) {
	args, ok := stepEmbedArgs(m[at[2]:at[3]], home, src, where)
	if !ok {
		return m, false
	}
	if at[2] > 0 && m[at[2]-1] == ':' && args != "" {
		args = " " + args
	}
	return m[:at[2]] + args + m[at[3]:], true
}

// stepEmbedArgs: an embed's params as format 3 reads them, and true where
// that is another text: mine=1 is list=mine (in the first one's place,
// list= beside it out: mine=1 won over it); labels= and limit= go
// (logged); then the view (stepEmbedView). Each word changed in its place,
// one gone with the space before it, view= added at the end: the other
// words and the spacing, line breaks too, as written.
func stepEmbedArgs(args string, home TabStepHome, src TabStepSources, where string) (string, bool) {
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
func stepEmbedView(words []string, second string, home TabStepHome, src TabStepSources, where string) (string, bool) {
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

// stepAllView: the view= of an All tasks embed without one in the text
// of home, as view= writes it: the tab labels= named second (second),
// where All tasks' set has it, else All tasks' first filter tab; without
// second, so only where Full; "" none. All tasks' set is the main
// space's: named only where its readers all see it (home.SeesMain).
func stepAllView(second string, home TabStepHome, src TabStepSources, where string) string {
	if second == "" && !src.Full || !home.SeesMain {
		return ""
	}
	return viewParam(cmp.Or(OpenedTab(second, src.All, ""), firstFilterTab(src.All)), where)
}

// stepTodayView: what a view of today on the source list= names (list,
// as written) becomes, and true where it changes: the name of the first
// filter tab of the list or All tasks (where that isn't Today itself);
// on the Inbox, which has no such tab, none ("": it goes), and so on a
// list not of home, nor of the main space where home's readers all see
// it (home.SeesMain): its tab isn't named in text one of its readers may not
// see (the list opens where its own view says), and so on one read as
// no one's (the zero Owner), or in text whose lists are no one's: never
// taken for home's. My tasks' stays (its
// set has Today), as does one of a list the step doesn't know, or a tab
// view= can't name.
func stepTodayView(list string, home TabStepHome, src TabStepSources, where string) (string, bool) {
	tabs, owner, known := src.All, taskmodel.SharedOwner(), true
	switch name := CleanList(list); {
	case name == MineRef:
		return "", false
	case name != "" && name != AllRef:
		tabs, owner, known = src.List(list, home.Lists)
		if !known && (name == InboxRef || name == "none") {
			return "", true
		}
	}
	first := firstFilterTab(tabs)
	if !known || first == "" || strings.EqualFold(first, "today") {
		return "", false
	}
	if !home.mayName(owner) {
		return "", true
	}
	v := viewParam(first, where)
	return v, v != ""
}

// mayName: whether text of home may name a tab of a list of owner: the
// main space's where home's readers all see it (SeesMain), else home's
// own lists' alone; never a list of no one's (the zero Owner), nor in
// text whose lists are no one's (two zero Owners are equal).
func (home TabStepHome) mayName(owner taskmodel.Owner) bool {
	switch {
	case owner.Check() != nil:
		return false
	case owner == taskmodel.SharedOwner():
		return home.SeesMain
	}
	return home.Lists.Check() == nil && owner == home.Lists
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
