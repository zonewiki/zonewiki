package content

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// metaStampEnding: a context that ends after its Err was asked left
// times: a listing that hands out pages and then fails as a whole.
type metaStampEnding struct {
	context.Context
	left int
}

// Err: nil left times, then context.Canceled.
func (c *metaStampEnding) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// metaStampWiki: a wiki of n pages in folders of 100, each linking to
// the next, its meta cache filled.
func metaStampWiki(b *testing.B, n int) *Content {
	pages := map[string]string{}
	for i := range n {
		pages[fmt.Sprintf("f%d/p%d", i/100, i)] = fmt.Sprintf("# P%d\n\n[[p%d]]\n", i, i+1)
	}
	cn := testContent(b, pages)
	cn.AllBacklinkCounts(nil)
	return cn
}

// Every page's meta entry, warm, asked as a view asks it: by its file
// (PageMetaEntryOf: a Stat of the store a page) or by the stamp the
// request's listing gave (MetaAt: none). The saving design section 5
// names; measured by alternating runs on a quiet machine, never under
// load.
func BenchmarkPageMetaByStamp(b *testing.B) {
	for _, n := range []int{5000, 20000} {
		cn := metaStampWiki(b, n)
		stats, err := (*shared.Req)(nil).ListedStats(cn.Shared)
		if err != nil {
			b.Fatal(err)
		}
		ctx := context.Background()
		b.Run(fmt.Sprintf("stat/%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, p := range stats {
					cn.PageMetaEntryOf(p.Slug)
				}
			}
		})
		b.Run(fmt.Sprintf("listed/%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, p := range stats {
					cn.MetaAt(ctx, p.Slug, p.At)
				}
			}
		})
	}
}

// metaStampUnread: the wiki's pages, but every Read fails (not "not
// there") after its Stat answered, as for a file without permission, for
// root too.
type metaStampUnread struct{ storage.Pages }

// Read: an error, never the text.
func (metaStampUnread) Read(context.Context, string) (string, storage.Stamp, error) {
	return "", storage.Stamp{}, errors.New("permission denied")
}

// metaStampSwapReads: the wiki's pages, during running in each Read
// before the text is handed back.
type metaStampSwapReads struct {
	storage.Pages
	during func()
}

// Read: the page's text, after during.
func (r metaStampSwapReads) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	r.during()
	return r.Pages.Read(ctx, slug)
}

// fillPageMetaAsking: a context whose first Err (git's walk asks it
// between pages) puts an entry for slug in the meta cache, as a page asked
// for while the fill reads every page.
type fillPageMetaAsking struct {
	context.Context
	cn    *Content
	slug  string
	asked bool
}

// Err: nil; the first time, the entry put first.
func (c *fillPageMetaAsking) Err() error {
	if !c.asked {
		c.asked = true
		c.cn.MetaMu.Lock()
		c.cn.MetaCache[c.slug] = pagefiles.PageMetaEntry{Title: "Asked"}
		c.cn.MetaMu.Unlock()
	}
	return nil
}

// metaEntryTexts: pages with both kinds of the tasks' embeds, in prose, in
// a fenced block, in inline code, a list named with a mark or by nothing,
// for the meta entry's two readers (C7b: the entry read through the kinds).
var metaEntryTexts = map[string]string{
	"both":    "# Both\n\n[[tasks: list=jam]] and [[task:a1b2c3d4]]\n",
	"fenced":  "# Fenced\n\n```\n[[task:a1b2c3d4]]\n[[tasks: list=jam]]\n```\n",
	"inline":  "# Inline\n\n`[[task:a1b2c3d4]]` and `[[tasks: list=jam]]`, [[tasks: list=#Jam view=Soon]]\n",
	"lists":   "# Lists\n\n[[tasks: list=jam]] [[tasks: list=mine]] [[tasks: list=#]] [[TASKS: list=pantry]]\n",
	"tilde":   "# Tilde\n\n~~~\n[[tasks: list=jam]]\n~~~\n[[task:A1B2C3D4-]]\n",
	"nothing": "# Nothing\n\n[[task:abc]] [[tasks]] [Tasks](/tasks?list=jam)\n",
}

// metaEntryWas: what the meta entry said of text before C7b: the lists its
// [[tasks: …]] outside code name, cleaned (EmbedsLists of
// PageTasksEmbeds), and whether it holds a [[task:…]], code included.
func metaEntryWas(text string) (lists []string, taskRefs bool) {
	for _, p := range pagefiles.PageTasksEmbeds(text) {
		if name := tasksyntax.CleanList(p.Get("list")); name != "" {
			lists = append(lists, name)
		}
	}
	return lists, tasksyntax.TaskRefRE.MatchString(text)
}

// ListPages reads a page's lists from its meta entry's refs: a page that
// shows the list in prose, by its name or with a mark, is listed; one
// whose embed of it stands only in code is not, as before.
func TestListPagesReadsTheListsOfTheEntrysRefs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	ref := mustList(t, ph, cn, "alice", "jam", false)
	var files []string
	for name, text := range metaEntryTexts {
		files = append(files, "main/"+name+".md", text)
	}
	moveWriteFiles(t, cn, "Pages", files...)
	var got []string
	pages, unread, err := cn.ListPages(&shared.Req{User: access.AsUser("alice")}, ref)
	if unread != nil || err != nil {
		t.Fatal(unread, err)
	}
	for _, p := range pages {
		got = append(got, p.Slug)
	}
	if want := []string{"main/both", "main/inline", "main/lists"}; !slices.Equal(got, want) {
		t.Errorf("the pages of %s: %q, want %q", ref, got, want)
	}
}

// A [[task:…]] is not a list's embed even when its id's start is a list's
// name: ListPages takes only the refs of the tasks kind.
func TestListPagesTakesOnlyTheListKindOfTheRefs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	ref := mustList(t, ph, cn, "alice", "cafe", false)
	moveWriteFiles(t, cn, "Pages", "main/one.md", "see [[task:cafe]]\n", "main/two.md", "[[tasks: list=cafe]]\n")
	var got []string
	pages, unread, err := cn.ListPages(&shared.Req{User: access.AsUser("alice")}, ref)
	if unread != nil || err != nil {
		t.Fatal(unread, err)
	}
	for _, p := range pages {
		got = append(got, p.Slug)
	}
	if want := []string{"main/two"}; !slices.Equal(got, want) {
		t.Errorf("the pages of %s: %q, want %q", ref, got, want)
	}
}

// The meta entry, read through the kinds (Refs with code masked, ForReaders
// on the text as it is), says of every page what it said before: the
// lists ListPages reads, and the flag visitorSkips reads, a [[task:…]] in
// a code block counted.
func TestTheMetaEntrySaysWhatItSaidOfTheEmbeds(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	for name, text := range metaEntryTexts {
		e := cn.PageMetaOf(name, storage.Stamp{}, text)
		var lists []string
		for _, r := range e.Refs {
			if l := tasksyntax.CleanList(r.Name); r.Kind == "tasks" && l != "" {
				lists = append(lists, l)
			}
		}
		wantLists, wantFlag := metaEntryWas(text)
		if !slices.Equal(lists, wantLists) || e.ForReaders != wantFlag {
			t.Errorf("%s: lists %q, ForReaders %v; before: %q, %v", name, lists, e.ForReaders, wantLists, wantFlag)
		}
	}
}
