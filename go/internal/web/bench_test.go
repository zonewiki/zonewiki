package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// How Zonewiki's requests grow with the wiki: a page view walks the wiki's
// folders and looks at every page's links (for the backlinks) and every
// open task (for the linked tasks), and the tasks API reads the task files
// whole. The numbers that came out are in docs/spec/deployment.md (How big
// a wiki can be); to measure again:
//
//	go test -run '^$' -bench . -benchtime 20x

// benchPaths: the address each benchmark asks for, by its name;
// TestBenchmarkAddresses asks for every one, as nothing runs the benchmarks.
var benchPaths = map[string]string{
	"PageView":      "/page/main/f000/p7",
	"PageViewTasks": "/page/main/f000/p7",
	"TasksAPI":      "/api/tasks",
	"PageList":      "/api/pages-list",
	"NewPageEditor": "/edit/main/f007/sub/new-page",
}

// benchWiki: a wiki of n pages in folders of 100, each linking two others,
// with open and closed tasks, a tenth of the open ones linking a page.
func benchWiki(t testing.TB, pages, open, closed int) (*wiki.Wiki, http.Handler) {
	t.Helper()
	texts := map[string]string{"main/index": "# Home\n\n[[main/f000/p0]]\n"}
	for i := range pages {
		texts[fmt.Sprintf("main/f%03d/p%d", i/100, i)] = fmt.Sprintf("---\ntags: [bench, t%d]\n---\n# Page %d\n\nSome text about page %d, with a link to [[main/f%03d/p%d]] "+
			"and one to [another](/page/main/f%03d/p%d).\n\n## Details\n\n- [ ] an item\n- a point\n\nMore text here, long enough to be a paragraph "+
			"that a reader would read and a search would index.\n", i%50, i, i, ((i+1)%pages)/100, (i+1)%pages, ((i*7)%pages)/100, (i*7)%pages)
	}
	wk := wikitest.New(t, texts)
	mk := func(n int, done bool) []*access.Task {
		out := make([]*access.Task, n)
		for i := range out {
			task := &access.Task{ID: fmt.Sprintf("%08d-0000-4000-8000-%012d", i, n), Title: fmt.Sprintf("Task %d", i),
				Description: "Notes of the task, a line or two.", Tags: []string{"bench"}, CreatedAt: "2026-01-02T10:00:00"}
			if i%10 == 0 {
				task.Title += fmt.Sprintf(" for [[main/f%03d/p%d]]", (i%pages)/100, i%pages)
			}
			if done {
				task.ClosedAt = "2026-02-03T10:00:00"
			}
			out[i] = task
		}
		return out
	}
	for path, tasks := range map[string][]*access.Task{wk.Access.TaskFiles.OpenPath(taskmodel.SharedOwner()): mk(open, false), wk.Access.TaskFiles.ClosedPath(taskmodel.SharedOwner()): mk(closed, true)} {
		text, err := taskmodel.Encode(tasks)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Dir(path), 0o777)
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return wk, gateSignedIn(t, wk) // past the first-run gate, signed in
}

// benchAsk: one request for the address of the benchmark name.
func benchAsk(t testing.TB, h http.Handler, name string) {
	t.Helper()
	path := benchPaths[name]
	if path == "" {
		t.Fatalf("benchPaths has no address for %q", name)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path, nil)
	r.Host = "localhost:5000"
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
	}
}

func benchGet(b *testing.B, h http.Handler, name string) {
	b.Helper()
	benchAsk(b, h, name) // the first view fills the per-page caches
	b.ResetTimer()
	for range b.N {
		benchAsk(b, h, name)
	}
}

// Each benchmark's address answers 200 in the wiki benchWiki builds.
func TestBenchmarkAddresses(t *testing.T) {
	_, h := benchWiki(t, 20, 20, 20)
	for name := range benchPaths {
		t.Run(name, func(t *testing.T) { benchAsk(t, h, name) })
	}
}

func BenchmarkPageView(b *testing.B) {
	for _, pages := range []int{1000, 5000, 20000} {
		b.Run(fmt.Sprintf("pages=%d", pages), func(b *testing.B) {
			_, h := benchWiki(b, pages, 500, 2000)
			benchGet(b, h, "PageView")
		})
	}
}

func BenchmarkPageViewTasks(b *testing.B) {
	for _, open := range []int{500, 5000} {
		b.Run(fmt.Sprintf("open=%d", open), func(b *testing.B) {
			_, h := benchWiki(b, 1000, open, 4*open)
			benchGet(b, h, "PageViewTasks")
		})
	}
}

func BenchmarkTasksAPI(b *testing.B) {
	for _, open := range []int{500, 5000} {
		b.Run(fmt.Sprintf("open=%d", open), func(b *testing.B) {
			_, h := benchWiki(b, 100, open, 4*open)
			benchGet(b, h, "TasksAPI")
		})
	}
}

func BenchmarkPageList(b *testing.B) {
	for _, pages := range []int{1000, 20000} {
		b.Run(fmt.Sprintf("pages=%d", pages), func(b *testing.B) {
			_, h := benchWiki(b, pages, 500, 2000)
			benchGet(b, h, "PageList")
		})
	}
}

// BenchmarkNewPageEditor: the editor of a page not made yet, in a folder
// that holds pages, its crumbs asking which of its folders hold one.
func BenchmarkNewPageEditor(b *testing.B) {
	_, h := benchWiki(b, 30000, 500, 2000)
	benchGet(b, h, "NewPageEditor")
}
