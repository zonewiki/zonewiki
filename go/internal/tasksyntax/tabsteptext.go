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
	// All: All tasks' set for everybody; nil: Open alone.
	All []TaskTab
	// List: the set of the list ref names, read in the space home; ok
	// false where it names no list the step knows (another's private/, a
	// list that isn't there).
	List func(ref string, home taskmodel.Owner) (tabs []TaskTab, ok bool)
	// Full: TabStepScope.Full. Without, only what is written in the old
	// words changes: a bare embed of All tasks is left to open where All
	// tasks does now.
	Full bool
}

// StepTabsText: text, a page's or a task's, read in the space home, with
// each [[tasks: …]] outside code as format 3 reads it (stepEmbedArgs);
// the rest, and an embed that says nothing to change, as written. where:
// the page or task, for the log ("" none: a look whether it changes).
func StepTabsText(text string, home taskmodel.Owner, src TabStepSources, where string) string {
	if !TasksRE.MatchString(text) {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	masked = TasksRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := TasksRE.FindStringSubmatchIndex(m) // at[2:4]: the args
		args, ok := stepEmbedArgs(m[at[2]:at[3]], home, src, where)
		if !ok {
			return m
		}
		if at[2] > 0 && m[at[2]-1] == ':' {
			args = " " + args
		}
		return m[:at[2]] + args + m[at[3]:]
	})
	return mdtext.UnmaskCode(masked, stash)
}

// stepEmbedArgs: an embed's params as format 3 reads them, and true where
// that is another text: mine=1 is list=mine (in the first one's place,
// list= beside it out: mine=1 won over it); labels= and limit= go
// (logged); then the view (stepEmbedView). Words that change nothing stay
// as written, one space between them where anything changed.
func stepEmbedArgs(args string, home taskmodel.Owner, src TabStepSources, where string) (string, bool) {
	p := parseEmbedParams(args, true)
	mine := IsTrue(p.Get("mine"))
	var words []string
	changed, listSaid := false, false
	for _, word := range strings.Fields(args) {
		k, v, ok := strings.Cut(word, "=")
		switch key := strings.ToLower(k); {
		case !ok:
		case mine && (key == "mine" || key == "list"):
			changed = true
			if key == "mine" && IsTrue(v) && !listSaid {
				words, listSaid = append(words, "list="+MineRef), true
			}
			continue
		case slices.Contains(legacyKeys, key) && where == "":
			changed = true
			continue
		case slices.Contains(legacyKeys, key):
			oplog.Logf("%s: [[tasks: %s]]: %s dropped, a view's tabs say it now", where, strings.TrimSpace(args), word)
			changed = true
			continue
		}
		words = append(words, word)
	}
	words, viewChanged := stepEmbedView(words, labelsSecond(p.Get("labels")), home, src)
	if !changed && !viewChanged {
		return args, false
	}
	trail := args[len(strings.TrimRight(args, " \t\r\n")):]
	return strings.Join(words, " ") + trail, true
}

// stepEmbedView: an embed's words (after mine= and the old words)
// with the tab it opened on said by its name, and true where it changed.
// All tasks (no list=, nor updates=) without view= opened on its filter
// tab (stepAllView); a view of today on its source's (stepTodayView).
func stepEmbedView(words []string, second string, home taskmodel.Owner, src TabStepSources) ([]string, bool) {
	p := ParseTasksParams(strings.Join(words, " "))
	switch {
	case IsTrue(p.Get("updates")):
		return words, false
	case !p.Has("list") && !p.Has("view"):
		if v := stepAllView(second, src); v != "" {
			return append(words, "view="+v), true
		}
	case strings.EqualFold(p.Get("view"), "today"):
		if v, ok := stepTodayView(p.Get("list"), home, src); ok {
			return setViewWord(words, v), true
		}
	}
	return words, false
}

// stepAllView: the view= of an All tasks embed without one, as view=
// writes it: the tab labels= named second (second), where All tasks'
// set has it, else All tasks' first filter tab; without second, so only
// where Full; "" none.
func stepAllView(second string, src TabStepSources) string {
	if second == "" && !src.Full {
		return ""
	}
	return viewParam(cmp.Or(OpenedTab(second, src.All, ""), firstFilterTab(src.All)))
}

// stepTodayView: what a view of today on the source list= names (list,
// as written) becomes, and true where it changes: the name of the first
// filter tab of the list or All tasks (where that isn't Today itself);
// on the Inbox, which has no such tab, none ("": it goes); My tasks'
// stays (its set has Today), as does one of a list the step doesn't know.
func stepTodayView(list string, home taskmodel.Owner, src TabStepSources) (string, bool) {
	tabs, known := src.All, true
	switch name := CleanList(list); {
	case name == MineRef:
		return "", false
	case name != "" && name != AllRef:
		tabs, known = src.List(list, home)
		if !known && (name == InboxRef || name == "none") {
			return "", true
		}
	}
	first := firstFilterTab(tabs)
	if !known || first == "" || strings.EqualFold(first, "today") {
		return "", false
	}
	v := viewParam(first)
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
// view= can't say it.
func viewParam(name string) string {
	v := strings.ReplaceAll(name, " ", "_")
	if v == "" || viewWord(v) == "" || !embedValueRE.MatchString(v) {
		return ""
	}
	return v
}

// setViewWord: words with every view= set to v, or gone for "".
func setViewWord(words []string, v string) []string {
	var out []string
	for _, word := range words {
		if k, _, ok := strings.Cut(word, "="); ok && strings.ToLower(k) == "view" {
			if v == "" {
				continue
			}
			word = k + "=" + v
		}
		out = append(out, word)
	}
	return out
}
