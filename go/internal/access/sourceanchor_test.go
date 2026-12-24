package access

// Which sources sharing mode doesn't say (Unsaid.Source): an address's
// anchor is no list's name, all else is judged as in a message.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// sourceAnchorShows: a door that shows every page but bob's and, not for
// sharing, those of main/secret/ and main/r&d/ (as the setting's folders
// are asked, themselves too) and, by a tag, four pages of main.
func sourceAnchorShows(rel string) bool {
	for _, folder := range []string{"main/secret", "main/r&d", "~/bob"} {
		if strings.HasPrefix(rel, folder+"/") || rel == folder+".md" {
			return false
		}
	}
	return !slices.Contains([]string{"main/tagged.md", "main/Tagged.md", "main/a&b.md", "main/how to quit.md"}, rel)
}

// sourceAnchorSeen: the files of a commit in main.
var sourceAnchorSeen = []history.FileChange{{Path: "main/plan.md", Kind: 'M'}}

func TestASourcesAnchorIsNoListsName(t *testing.T) {
	t.Parallel()
	ac := listsUnsaidAccess(t)
	for _, rel := range []string{"main/page.md", "main/my page.md", "main/secret/plan.md", "main/r&d/plan.md", "main/tagged.md", "main/plan.md", "main/how to quit.md"} {
		putTestFile(t, ac, rel, "# P\n")
	}
	on, off := ac.ListsUnsaid(AsUser("alice"), true), ac.ListsUnsaid(AsUser("alice"), false)
	for source, want := range map[string]bool{
		"main/page":                                 false,
		"main/page#heading":                         false,
		"/main/page.md#heading":                     false,
		"main/my%20page#heading-2":                  false,
		"https://example.org/x#part":                false,
		"https://example.org/a/b?c=d&e=f#L10":       false,
		"https://example.org/tasks/5#part":          true, // may be the Tasks page's: on the safe side
		"https://zone.example/main/page#heading":    false,
		"main/page#board":                           false,
		"/tasks?list=board":                         false,
		"#layoffs":                                  true,
		"#gone":                                     true,
		"for #gone":                                 true,
		"/tasks?list=layoffs":                       true,
		"/tasks?list=layoffs#part":                  true,
		"/tasks?list=gone#part":                     true,
		"/tasks?list=#gone":                         true,
		"/tasks#gone":                               true,
		"/tasks%3Flist%3Dlayoffs#part":              true,
		"https://zone.example/tasks?list=layoffs":   true,
		"https://zone.example/tasks?list=gone#part": true,
		"https://zone.example/tasks?list=%23gone#x": true,
		"https://zone.example/tasks?list=#gone":     true,
		"https://zone.example/tasks#gone":           true,
		"https://zone.example/%74asks?list=#gone":   true,
		"https://example.org/x#/tasks?list=layoffs": true,
		"main/page#layoffs":                         true, // a hidden list's name, on the safe side
		"main/page#LAYOFFS.":                        true,
		"main/page#layoff%73":                       true,
		"https://example.org/x#layoffs":             true,
		"main/page#part #gone":                      true,
		"main/page%23gone":                          true,
		"main/page%23gone#part":                     true,
		"https://example.org/x?a=&#35;layoffs":      true, // the "#" is a character reference's
		"https://example.org/x?a=&#35;gone":         true,
		"main/secret/plan#part":                     true,
		"https://zone.example/main/secret/plan#x":   true,
		"https://zone.example/main/secret/#x":       true,
		"https://zone.example/~/bob/home/plan#x":    true,
		"main/nopage#gone":                          true, // no page: a text that names a list
		"main/page and #gone":                       true,
		"main/page for bug#gone":                    true,
		"see https://example.org/x#gone":            true,
		"nowhere/page#part":                         true,
		"https://example.org/a/b?c=d#part":          false,
		"https://example.org/multitasks#part":       false,
		"https://example.org/x#2.1_a-b":             false,
		"https://example.org/x#layoffs2":            false,
		"https://zone.example/page/main/page#x":     false,
		"https://zone.example/page/main/page.md#x":  false,
		// A hidden list's name anywhere in the anchor (finding 1).
		"main/plan#layoffs-":                      true,
		"main/plan#-layoffs":                      true,
		"main/plan#_layoffs_":                     true,
		"main/plan#(layoffs)":                     true,
		"main/plan#\"layoffs\"":                   true,
		"main/plan#layoffs/":                      true,
		"main/plan#layoffs/x":                     true,
		"main/plan#dev/plans":                     true,
		"main/plan#main/layoffs":                  true,
		"main/plan#layoffs,heading":               true,
		"main/plan#heading,layoffs":               true,
		"main/plan#list=layoffs":                  true,
		"main/plan#tasks?list=layoffs":            true,
		"main/plan#?list=layoffs":                 true,
		"main/plan#layoffs&x=1":                   true,
		"main/plan#layoffs.html":                  true,
		"main/plan#layoffs*":                      true,
		"main/plan#+layoffs":                      true,
		"main/plan#layoffs…":                      true,
		"main/plan#layoffs”":                      true,
		"main/plan#layoffs\u200b":                 true,
		"main/plan#list-layoffs":                  true,
		"main/plan#a-LAYOFFS-b":                   true,
		"main/plan#layoff\u017f":                  true, // folds to it
		"main/plan#the-hr-layoffs":                true, // hr.layoffs, by its heading
		"main/plan#the-q4":                        true, // q4?
		"main/plan#%25252525256cayoffs":           true, // can't be decoded whole
		"https://example.org/%25252525256ca#part": true,
		"main/plan#":                              false, // names nothing
		"main/plan#%20":                           true,
		// Of a place's path the whole of it (finding 2).
		"https://zone.example/page/main/r&d/plan#x":         true,
		"https://zone.example/page/main/r%26d/plan#x":       true,
		"https://zone.example/page/main//secret/plan#x":     true,
		"https://zone.example/page/main/./secret/plan#x":    true,
		"https://zone.example/page/main/x/../secret/plan#x": true,
		"https://zone.example/page/main/tagged#x":           true,
		// Text after the anchor (finding 3).
		"main/plan#a, main/secret/plan":        true,
		"main/how to quit#x":                   true, // a name with a word that ends one in a text
		"https://example.org/x?a=%23gone#part": true,
		"main/plan#a and more":                 true,
		// An address of before the format, or of no page (finding 4).
		"https://zone.example/page/secret/plan#x": true,
		"https://zone.example/page/other/plan#x":  true,
		"https://zone.example/page/main/nopage#x": true,
		"https://zone.example/page/#x":            true,
		// The Tasks page's other addresses (finding 5).
		"https://zone.example/api/tasks/closed?list=layoffs#x": true,
		"https://zone.example/api/tasks/export?list=layoffs#x": true,
		"https://zone.example/tasks;list=gone#x":               true,
		"https://zone.example/tasks/.#gone":                    true,
		"https://zone.example/tasks/#gone":                     true,
		"https://zone.example/?next=/tasks#gone":               true,
		"https://zone.example/?next=/tasks?a=b#gone":           true,
		"https://zone.example/TASKS#gone":                      true,
	} {
		if got := on.Source(source, sourceAnchorSeen, sourceAnchorShows); got != want {
			t.Errorf("the source %q is unsaid: %v, want %v", source, got, want)
		}
		if off.Source(source, sourceAnchorSeen, sourceAnchorShows) {
			t.Errorf("the source %q is unsaid out of sharing mode", source)
		}
	}
	if !on.Text("Update it: main/page#heading") {
		t.Error("a message's word after a \"#\" is said")
	}
	if cut := "https://example.org/x#" + strings.Repeat("a", history.SourceMax); !on.Source(cut[:history.SourceMax], sourceAnchorSeen, sourceAnchorShows) {
		t.Error("the anchor of a source cut off at its end is said")
	}
}

// While a registry can't be read no anchor is told from a hidden list's
// name.
func TestASourcesAnchorWithARegistryUnread(t *testing.T) {
	t.Parallel()
	ac := listsUnsaidAccess(t)
	putTestFile(t, ac, "main/page.md", "# P\n")
	putTestFile(t, ac, "dev/_tasks/lists.json", "{not a registry")
	on := ac.ListsUnsaid(AsUser("alice"), true)
	if !on.Source("main/page#heading", sourceAnchorSeen, sourceAnchorShows) || on.Source("main/page", sourceAnchorSeen, sourceAnchorShows) {
		t.Error("an anchor is said while a registry can't be read, or a source without one isn't")
	}
	if zero := (Unsaid{}); !zero.Text("Create list #board") {
		t.Error("the zero Unsaid says a list")
	}
}

// sourceAnchorFailing: the wiki's pages, whose every Stat fails.
type sourceAnchorFailing struct{ storage.Pages }

func (sourceAnchorFailing) Stat(context.Context, string) (storage.PageInfo, error) {
	return storage.PageInfo{}, errors.New("no answer")
}

// A page the store can't be asked of is not known to be there: its anchor
// is unsaid.
func TestASourcesAnchorOnAPageUnasked(t *testing.T) {
	t.Parallel()
	ac := listsUnsaidAccess(t)
	putTestFile(t, ac, "main/page.md", "# P\n")
	on := ac.ListsUnsaid(AsUser("alice"), true)
	if on.Source("main/page#heading", sourceAnchorSeen, sourceAnchorShows) {
		t.Fatal("the anchor of a page that is there is unsaid")
	}
	on.there = thereIn(sourceAnchorFailing{ac.PageStore()})
	if !on.Source("main/page#heading", sourceAnchorSeen, sourceAnchorShows) {
		t.Error("the anchor of a page the store can't be asked of is said")
	}
}
