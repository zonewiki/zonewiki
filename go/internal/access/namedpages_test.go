package access

// Which texts name a page sharing mode hides (Unsaid.Page).

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/store/storetest"
)

// namedPagesAccess: a wiki with the spaces main and dev.
func namedPagesAccess(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	putTestFile(t, ac, "main/_tasks/lists.json", `{"lists": []}`+"\n")
	putTestFile(t, ac, "dev/_tasks/lists.json", `{"lists": []}`+"\n")
	configAccessTake(t, ac, storetest.EntriesUser("alice", "groups = dev\n")+storetest.EntriesUser("bob", ""))
	return ac
}

// namedPagesShows: a door that shows every page but bob's and, not for
// sharing, those of main/secret/ and main/r&d/ (as the setting's folders
// are asked, themselves too) and, by a tag, some pages of main.
func namedPagesShows(rel string) bool {
	for _, folder := range []string{"main/secret", "main/r&d", "~/bob"} {
		if strings.HasPrefix(rel, folder+"/") || rel == folder+".md" {
			return false
		}
	}
	return !slices.Contains([]string{"main/tagged.md", "main/Tagged.md", "main/a&b.md", "main/how to quit.md", "main/r (old) x.md"}, rel)
}

// namedPagesSeen: the files of a commit in main.
var namedPagesSeen = []history.FileChange{{Path: "main/plan.md", Kind: 'M'}}

// namedPagesSaid: want of each text, asked of a commit of files, in sharing
// mode; out of it none is unsaid, and nothing asked.
func namedPagesSaid(t *testing.T, ac *Access, files []string, texts map[string]bool) {
	t.Helper()
	var seen []history.FileChange
	for _, f := range files {
		seen = append(seen, history.FileChange{Path: f, Kind: 'M'})
	}
	on, off := ac.PagesUnsaid(true), ac.PagesUnsaid(false)
	for text, want := range texts {
		if got := on.Page(text, seen, namedPagesShows); got != want {
			t.Errorf("%q is unsaid: %v, want %v", text, got, want)
		}
		if off.Page(text, seen, func(string) bool { t.Error("asked out of sharing mode"); return false }) {
			t.Errorf("%q is unsaid out of sharing mode", text)
		}
	}
}

func TestATextNamesAHiddenPage(t *testing.T) {
	t.Parallel()
	namedPagesSaid(t, namedPagesAccess(t), []string{"main/plan.md"}, map[string]bool{
		"":                                      false,
		"Update main/plan":                      false,
		"Update main/other: read/write, and/or": false,
		"Say more of main/nopage (deleted)":     false,
		"Move main/x/ to main/":                 false,
		"see main/x/.":                          false,
		"see [[plan]], [[/main/plan|a plan]] and [[tasks: list=board]]": false,
		"https://example.org/a/b?c=d":                                   false,
		"https://example.org/page/2":                                    false,
		"https://zone.example/page/main/plan":                           false,
		"main/secrets/plan":                                             false,
		"main/secret/plan":                                              true,
		"/main/secret/plan.md":                                          true,
		"Move main/x to main/secret/":                                   true,
		"the folder main/secret":                                        true,
		"spaces/main/secret/plan":                                       true,
		"MAIN/Secret/plan":                                              true,
		"main//secret/plan":                                             true,
		"main/./secret/plan":                                            true,
		"main/x/../secret/plan":                                         true,
		`main\\secret\\plan`:                                            true,
		"main%2Fsecret%2Fplan":                                          true,
		"main/%73ecret/plan":                                            true,
		"main%25252525252525252Fplan":                                   true, // can't be decoded
		"https://zone.example/page/main/secret/plan":                    true,
		"https://zone.example/page/main/secret/plan?a=b":                true,
		"https://zone.example/page/secret/plan":                         true, // of before the format
		"https://zone.example/page/tagged":                              true,
		"https://main/main/secret/plan":                                 true, // a host called as a space
		"from main/tagged.":                                             true,
		"(main/tagged)":                                                 true,
		"main/tagged.md":                                                true,
		"main/tagged, and more":                                         true,
		"main/Tagged":                                                   true,
		"main/r&d/plan":                                                 true,
		"main/r%26d/plan":                                               true,
		"see (main/r&d/plan).":                                          true,
		"https://z.example/page/main/how%20to%20quit":                   true, // as a browser copies it
		"see <https://z.example/page/main/how%20to%20quit>.":            true,
		"https://z.example/page/main/how%20to%20quit%3Fx":               true,
		"https://z.example/page/how%20to%20quit":                        true,
		"_main/tagged_":                                                 true, // emphasis
		"*_main/tagged_*":                                               true,
		"_main/secret_":                                                 true,
		"https://z.example/page/main/tagged_":                           true,
		"https://example.org/x?u=https://example.org/y":                 false, // an address in another
		"https://web.archive.org/web/2020/https://a.example/b/":         false,
		"a//b and a/../b":                                               false,
		"https://z.example/?next=/page/main/tagged":                     true,
		"see main/a&b?c=d":                                              true,
		"see [x](main/a&b), more":                                       true,
		"main/r&d":                                                      true,
		"[[/main/secret/plan]]":                                         true,
		"[[secret/plan]]":                                               true,
		"[[Secret/The Plan|words]]":                                     true,
		"[[tagged#part]]":                                               true,
		"[[/main/r&d/plan|words]]":                                      true,
		"![[tagged]]":                                                   true,
		"[[tagged":                                                      true,
		"see secret/plan":                                               true, // in the commit's space
		"[words](../secret/plan.md)":                                    true,
		"~/bob/home/x":                                                  true,
		"~/bob":                                                         true,
		"Update main/plan: from main/secret/plan and main/tagged":       true,
		// A name with spaces, whatever words it holds, and a text that goes on.
		"Link to main/how to quit on main/plan":              true,
		"Re-point links to main/how to quit":                 true,
		"main/plan and main/how to quit #12":                 true,
		"Undo 1234567: Update main/how to quit: #12":         true,
		"main/how to quit (MCP)":                             true,
		"Replace \"#main/how to quit\"":                      true,
		"https://zone.example/page/main/how to quit#x":       true,
		"https://zone.example/page/how to quit":              true, // of before the format
		"https://example.org/page/2 and more":                false,
		"Update main/how to quote":                           false,
		"Move the folder main/edited/ in from another space": false,
		// A markdown link from the folder of a file of the commit.
		"see [x](how%20to%20quit.md), more":   true,
		"[x](../main/how to quit.md#part)":    true,
		"[x]( <how to quit.md>)":              true,
		"[a](plan.md) and [x](./tagged.md)":   true,
		"[x](tagged)":                         true,
		"[x](tagged.md":                       true, // cut off
		"[x](r (old) x.md), (more)":           true,
		"[a](plan.md) and [b](x/page.md#c)":   false,
		"[a](https://example.org/tagged?b=c)": false,
		// Cut off, maybe within a name: a searched text, a summary.
		"Replace \"main/how to q…\" (MCP)":                                  true,
		"Replace \"main/how to…\" (MCP): the rest… (MCP)":                   true,
		"Replace 'main/how to q…' on 2 pages (MCP)":                         true, // as before 2026-10-26
		"Replace \"main/plan\": the rest… (MCP)":                            false,
		"Update main/plan: " + strings.Repeat("some word, ", 14) + "(MCP)":  false,
		"Update main/plan: " + strings.Repeat("ü", 191) + " main/how (MCP)": true,
		// A searched text of several lines, quoted.
		`Replace "see\nmain/tagged" (MCP)`:                true,
		`Replace "- a\r\n\tmain/how to quit\nmore" (MCP)`: true,
		`Replace "see\u00a0main/tagged" (MCP)`:            true,
		`Replace "see\nmain/plan\nand \"more\"" (MCP)`:    false,
		// With an anchor.
		"main/secret/plan#part":                             true,
		"main/plan#a, main/secret/plan":                     true,
		"main/plan#%25252525256cayoffs":                     true, // can't be decoded whole
		"https://example.org/%25252525256ca#part":           true,
		"https://zone.example/main/secret/plan#x":           true,
		"https://zone.example/main/secret/#x":               true,
		"https://zone.example/~/bob/home/plan#x":            true,
		"https://zone.example/page/main/r&d/plan#x":         true,
		"https://zone.example/page/main/r%26d/plan#x":       true,
		"https://zone.example/page/main//secret/plan#x":     true,
		"https://zone.example/page/main/./secret/plan#x":    true,
		"https://zone.example/page/main/x/../secret/plan#x": true,
		"https://zone.example/page/main/tagged#x":           true,
		"https://zone.example/page/secret/plan#x":           true,
	})
}

// sourceOfLength: a source of n characters that names no page.
func sourceOfLength(n int) string {
	return "https://example.org/" + strings.Repeat("ü", n-len("https://example.org/"))
}

// A source is asked as a text is, but for one as long as a source may be:
// it may have been cut off within a name. One that names no hidden page is
// said, a list's too.
func TestASourceNamesAHiddenPage(t *testing.T) {
	t.Parallel()
	ac := namedPagesAccess(t)
	on, off := ac.PagesUnsaid(true), ac.PagesUnsaid(false)
	for source, want := range map[string]bool{
		"main/how to quit#x":                       true,
		"main/how to quit":                         true,
		"main/tagged for a bug":                    true,
		"main/secret/plan#part":                    true,
		"from main/how to quit for a bug":          true,
		sourceOfLength(history.SourceMax):          true,
		sourceOfLength(history.SourceMax - 1):      true, // cut off at a space
		sourceOfLength(history.SourceMax - 2):      false,
		"main/my page#x":                           false,
		"main/my%20page#heading-2":                 false,
		"main/page":                                false,
		"/main/page.md#heading":                    false,
		"main/plan#a and more":                     false,
		"https://zone.example/main/page#heading":   false,
		"https://zone.example/page/main/page.md#x": false,
		"https://example.org/a/b?c=d&e=f#L10":      false,
		"main/page#layoffs":                        false,
		"#layoffs":                                 false,
		"/tasks?list=layoffs":                      false,
	} {
		if got := on.Page(source, namedPagesSeen, namedPagesShows); got != want {
			t.Errorf("the source %q is unsaid: %v, want %v", source, got, want)
		}
		if off.Page(source, namedPagesSeen, namedPagesShows) {
			t.Errorf("the source %q is unsaid out of sharing mode", source)
		}
	}
}

// A name with signs in it is read whole where it is the commit's own, and a
// page of main under a name as another space's is main's: Zonewiki's words
// about pages the reader sees are told.
func TestATextNamesItsOwnPages(t *testing.T) {
	t.Parallel()
	ac := namedPagesAccess(t)
	namedPagesSaid(t, ac, []string{"main/tagged, b.md", "main/main/tagged.md", "main/tagged & c/x.md"}, map[string]bool{
		"Update main/tagged, b":               false,
		"Rename main/tagged, b to main/x":     false,
		"Update main/main/tagged":             false,
		"Undo 1234567: Update main/tagged, b": false,
		"Move main/tagged & c/ to main/x/":    false,
		"Update main/tagged, c":               true,
		"Update main/tagged":                  true,
	})
	// But a longer name that starts with it is another page's.
	namedPagesSaid(t, ac, []string{"main/how.md", "main/how to.md"}, map[string]bool{
		"Link to main/how to quit on main/how":  true,
		"Undo 1234567: Update main/how to quit": true,
		"Update main/how: from main/how to":     false,
		"Update main/how to something":          false,
	})
	namedPagesSaid(t, ac, []string{"dev/plan.md"}, map[string]bool{
		"see main/dev/~/bob/x":                      false, // main's path, read from within
		"see main/main/tagged":                      false,
		"see main/x,main/tagged":                    true,
		"see https://zone.example/main/main/tagged": true,  // in a URL, on the safe side
		"see secret/plan and [[secret/plan]]":       false, // dev's
	})
}

// A markdown link is read from the folder of the commit's file.
func TestATextLinksFromItsFilesFolder(t *testing.T) {
	t.Parallel()
	namedPagesSaid(t, namedPagesAccess(t), []string{"main/sub/a.md"}, map[string]bool{
		"[x](../how to quit.md)": true,
		"[x](../tagged.md)":      true,
		"[x](tagged.md)":         false,
	})
}

// Where a space is called page, what follows "page/" is still read as an
// address too.
func TestATextNamesAHiddenPageBesideASpaceCalledPage(t *testing.T) {
	t.Parallel()
	on := namedPagesAccess(t).PagesUnsaid(true)
	kept := on.kept
	on.kept = func(key string) bool { return key == "page" || kept(key) }
	for text, want := range map[string]bool{"/page/main/r&d/plan": true, "/page/main/tagged": true, "/page/plan": false} {
		if got := on.Page(text, nil, namedPagesShows); got != want {
			t.Errorf("%q is unsaid: %v, want %v", text, got, want)
		}
	}
}

// A long address asks no hundreds of questions: past namesAsked it is
// unsaid. An ordinary one is said, its query no part of its names.
func TestATextsQuestionsAreBounded(t *testing.T) {
	t.Parallel()
	on := namedPagesAccess(t).PagesUnsaid(true)
	for text, c := range map[string]struct {
		most int
		want bool
	}{
		"https://github.com/org/repo/pull/12/files?a=b&c=d":                                              {12, false},
		"https://github.com/org/repo/issues?q=is%3Aissue+is%3Aopen+label%3Abug&page=2&sort=updated-desc": {12, false},
		"https://ru.wikipedia.org/wiki/%D0%92%D0%B8%D0%BA%D0%B8%D0%BF%D0%B5%D0%B4%D0%B8%D1%8F":           {12, false},
		"https://example.org/" + strings.Repeat("a/b.c?d=e&f,", 14):                                      {140, false},
		"https://example.org/" + strings.Repeat("a/b.c,d&e/", 17):                                        {140, true},
		"main/" + strings.Repeat("a,", 90):                                                               {140, true},
		"[a](https://example.org/a.b,c)":                                                                 {8, false},  // its address is no link's
		"main/a (b) (c) (d)":                                                                             {14, false}, // the same name before and after a space
	} {
		asked := 0
		got := on.Page(text, namedPagesSeen, func(rel string) bool { asked++; return namedPagesShows(rel) })
		if got != c.want || asked > c.most {
			t.Errorf("%q is unsaid: %v, want %v; asked %d, at most %d", text, got, c.want, asked, c.most)
		}
	}
}
