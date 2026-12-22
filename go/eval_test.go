package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/search"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// zonewiki eval (eval.go): ranks, targets, the report, and that it leaves the
// wiki alone.

// A page target matches any of its sections, a section target only its own.
func TestEvalRank(t *testing.T) {
	wk := wikitest.EvalWiki(t)
	byHeading := map[string]*search.SearchDoc{}
	for _, d := range wikitest.DocsOf(wk.Search.ChunkIndex(nil)) {
		if d.Slug == "main/golf" {
			byHeading[d.Heading(wk.Search)] = d
		}
	}
	results := []*search.SearchDoc{byHeading["Reifen"], byHeading["Werkstatt"]}
	if results[0] == nil || results[1] == nil || results[0].Anchor(wk.Search) != "#reifen" {
		t.Fatalf("golf's sections: %v", byHeading)
	}
	for _, c := range []struct {
		expect []string
		want   int
	}{{[]string{"main/golf"}, 1}, {[]string{"main/golf#werkstatt"}, 2}, {[]string{"main/golf#bremsen", "main/other"}, 0}} {
		if got := rankOf(wk, results, c.expect); got != c.want {
			t.Errorf("%q: rank %d, want %d", c.expect, got, c.want)
		}
	}
	task := &search.SearchDoc{Slug: "main/_tasks", Task: &access.Task{ID: "t1"}}
	if rankOf(wk, []*search.SearchDoc{task}, []string{"task:t1"}) != 1 {
		t.Error("task target")
	}
}

func TestEvalRunRanksByKeywords(t *testing.T) {
	wk := wikitest.EvalWiki(t)
	got := evalRun(wk, []question{{"Mechaniker Termin", []string{"main/golf#werkstatt"}},
		{"Winterreifen", []string{"main/golf#werkstatt"}}, {"push commits", []string{"main/git-remote"}}}, 8)
	if !reflect.DeepEqual(got, []int{1, 0, 1}) {
		t.Errorf("ranks %v", got)
	}
}

func TestEvalUnknownTargets(t *testing.T) {
	wk := wikitest.EvalWiki(t)
	open := wk.Access.TaskFiles.OpenPath(taskmodel.SharedOwner())
	if err := os.MkdirAll(filepath.Dir(open), 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(open, []byte(`[{"id": "t1", "title": "Reifen wechseln", "tags": []}]`), 0o666)
	bad := unknownTargets(wk, []question{{"a", []string{"main/golf", "main/golf#werkstatt", "task:t1"}},
		{"b", []string{"main/golfe", "main/golf#bremsen", "task:nope"}}})
	var first []string
	for _, b := range bad {
		first = append(first, strings.Fields(b)[0])
	}
	if !reflect.DeepEqual(first, []string{"main/golfe", "main/golf#bremsen", "task:nope"}) {
		t.Errorf("unknown %q", bad)
	}
}

func TestEvalReport(t *testing.T) {
	out := evalReport([]question{{Q: "one"}, {Q: "two"}, {Q: "three"}}, []string{"keyword", "hybrid"},
		map[string][]int{"keyword": {1, 3, 0}, "hybrid": {1, 1, 2}}, 8)
	wikitest.ExpectIn(t, out, "hit@1          1/3       2/3", "MRR           0.44      0.83", "       3       1  two", "       -       2  three")
	if strings.Contains(strings.Split(out, "Not first")[1], "one") {
		t.Errorf("a question first in every mode listed:\n%s", out)
	}
}

func TestEvalLoadQuestions(t *testing.T) {
	f := filepath.Join(t.TempDir(), "q.json")
	_ = os.WriteFile(f, []byte(`[{"q": " Bremsen ", "expect": "golf", "note": "x"},
		{"q": "Reifen", "expect": [], "results": ["golf#reifen"]}, {"q": "Öl"}]`), 0o666)
	qs, open, err := loadQuestions(f)
	if err != nil || open != 2 || !reflect.DeepEqual(qs, []question{{"Bremsen", []string{"golf"}}}) {
		t.Errorf("%v %d %v", qs, open, err)
	}
	_ = os.WriteFile(f, []byte(`[{"expect": ["golf"]}]`), 0o666)
	if _, _, err := loadQuestions(f); err == nil || !strings.Contains(err.Error(), "question 1") {
		t.Errorf("no q: %v", err)
	}
}

// Logged queries not in the file yet, newest first, each once.
func TestEvalNewQueries(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "q.json")
	_ = os.WriteFile(f, []byte(`[{"q": "Golf  Bremsen", "expect": ["golf"]}]`), 0o666)
	old, log := filepath.Join(dir, "queries.1.jsonl"), filepath.Join(dir, "queries.jsonl")
	_ = os.WriteFile(old, []byte(`{"at": "2026-10-01T09:00:00", "q": "winter tyres", "results": ["golf#reifen"]}`+"\n"), 0o666)
	_ = os.WriteFile(log, []byte(`{"at": "2026-10-02T09:00:00", "q": "golf bremsen", "results": []}
{"at": "2026-10-03T09:00:00", "q": "Winter tyres", "results": []}
{"at": "2026-10-04T09:00:00", "q": "git push", "results": ["r0", "r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8"]}
not json
`), 0o666)
	stubs, err := newQueries(f, []string{old, log, filepath.Join(dir, "missing.jsonl")})
	if err != nil || len(stubs) != 2 || stubs[1].Q != "Winter tyres" ||
		jsonobj.Text(stubs[0]) != `{"q":"git push","expect":[],"results":["r0","r1","r2","r3","r4"]}` {
		t.Errorf("%v %v", stubs, err)
	}
}

// eval --new: the stubs on stdout, one per line, joined as a JSON list's
// items; none is said on stderr; both are exit code 0, a questions' file
// that isn't JSON 1.
func TestEvalNewQueriesOutput(t *testing.T) {
	wk := wikitest.EvalWiki(t)
	f := filepath.Join(t.TempDir(), "q.json")
	_ = os.WriteFile(f, []byte(`[{"q": "golf bremsen", "expect": ["golf"]}]`), 0o666)
	var out, errOut strings.Builder
	if code := evalNewQueries(wk, f, &out, &errOut); code != 0 || out.Len() != 0 ||
		!strings.HasPrefix(errOut.String(), "No new queries in the log") {
		t.Errorf("no log: %d %q %q", code, out.String(), errOut.String())
	}
	log := wk.Search.QueryLogPath()
	_ = os.MkdirAll(filepath.Dir(log), 0o755)
	_ = os.WriteFile(log, []byte(`{"at": "2026-10-02T09:00:00", "q": "winter tyres", "results": ["golf#reifen"]}
{"at": "2026-10-03T09:00:00", "q": "git push", "results": []}
`), 0o666)
	out.Reset()
	errOut.Reset()
	want := `{"q":"git push","expect":[],"results":[]},` + "\n" + `{"q":"winter tyres","expect":[],"results":["golf#reifen"]}` + "\n"
	if code := evalNewQueries(wk, f, &out, &errOut); code != 0 || out.String() != want || errOut.Len() != 0 {
		t.Errorf("stubs: %d %q %q", code, out.String(), errOut.String())
	}
	_ = os.WriteFile(f, []byte("not json"), 0o666)
	out.Reset()
	errOut.Reset()
	if code := evalNewQueries(wk, f, &out, &errOut); code != 1 || out.Len() != 0 || !strings.HasPrefix(errOut.String(), "Can't read ") {
		t.Errorf("a file that can't be read: %d %q %q", code, out.String(), errOut.String())
	}
}

func TestEvalCommand(t *testing.T) {
	wk := wikitest.EvalWiki(t)
	storetest.GitOn(t, wk.Store) // evalMain configures it as a start on its folder does, with git where it is
	t.Setenv("ZONE_DATA", wk.Store.Cfg.Data)
	t.Setenv("ZONE_SEMANTIC_SEARCH", "")
	f := filepath.Join(t.TempDir(), "q.json")
	_ = os.WriteFile(f, []byte(`[{"q": "Mechaniker", "expect": "main/golf"}, {"q": "push", "expect": "main/nope"}, {"q": "open"}]`), 0o666)
	var out, errOut bytes.Buffer
	if code := evalMain(wk, []string{f, "--k", "3"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	wikitest.ExpectIn(t, out.String(), "           keyword\nhit@1          1/2\nhit@3          1/2\nMRR           0.50\n",
		"1 question(s) without targets skipped.")
	wikitest.ExpectIn(t, errOut.String(), "Not in the wiki:\n  main/nope  (in: push)")
}

func TestEvalFloors(t *testing.T) {
	// Ranks of five questions: first, third, eighth, not found, first.
	byMode := map[string][]int{"keyword": {1, 3, 8, 0, 1}}
	got := evalNumbers(byMode["keyword"], 8)
	if got["hit@1"] != 2 || got["hit@3"] != 3 || got["hit@8"] != 4 || math.Abs(got["MRR"]-(1+1.0/3+1.0/8+1)/5) > 1e-9 {
		t.Errorf("numbers: %v", got)
	}
	if n := evalNumbers([]int{1, 2, 0}, 3); n["hit@1"] != 1 || n["hit@3"] != 2 {
		t.Errorf("with k 3: %v", n)
	}
	for _, c := range []struct {
		floors      evalFloors
		under, over string
	}{
		{evalFloors{"keyword": {"hit@1": 2, "hit@3": 3, "hit@8": 4, "MRR": 0.49}}, "", ""},
		{evalFloors{"keyword": {"hit@1": 3}}, "keyword hit@1: 2, the floor is 3", ""},
		{evalFloors{"keyword": {"hit@1": 1, "MRR": 0.60}}, "keyword MRR: 0.49, the floor is 0.60", "keyword hit@1: 2, the floor is 1"},
		{evalFloors{"keyword": {"hit@5": 1}}, "keyword hit@5: not a measure of this run (hit@1, hit@3, hit@8, MRR)", ""},
		{evalFloors{"hybrid": {"hit@1": 1}}, "hybrid didn't run (semantic search needs ZONE_SEMANTIC_SEARCH and its model)", ""},
	} {
		under, over := c.floors.check([]string{"keyword"}, byMode, 8)
		if strings.Join(under, "; ") != c.under || strings.Join(over, "; ") != c.over {
			t.Errorf("%v:\n under %q\n over  %q", c.floors, under, over)
		}
	}
}

func TestEvalCommandHoldsAFloor(t *testing.T) {
	wk := wikitest.EvalWiki(t)
	storetest.GitOn(t, wk.Store) // evalMain configures it as a start on its folder does, with git where it is
	t.Setenv("ZONE_DATA", wk.Store.Cfg.Data)
	t.Setenv("ZONE_SEMANTIC_SEARCH", "")
	dir := t.TempDir()
	q, floor := filepath.Join(dir, "q.json"), filepath.Join(dir, "floors.json")
	_ = os.WriteFile(q, []byte(`[{"q": "Mechaniker", "expect": "main/golf"}, {"q": "push commits", "expect": "main/git-remote"}]`), 0o666)
	run := func(floors string) (int, string) {
		_ = os.WriteFile(floor, []byte(floors), 0o666)
		var out, errOut bytes.Buffer
		code := evalMain(wk, []string{"--floor", floor, q}, &out, &errOut)
		return code, out.String() + errOut.String()
	}
	if code, out := run(`{"keyword": {"hit@1": 2, "MRR": 1}}`); code != 0 || !strings.Contains(out, "No mode is under its floor.") {
		t.Errorf("at the floor: exit %d\n%s", code, out)
	}
	if code, out := run(`{"keyword": {"hit@1": 1}}`); code != 0 || !strings.Contains(out, "Above the floor (raise it in floors.json, so it is kept):\n  keyword hit@1: 2, the floor is 1") {
		t.Errorf("above the floor: exit %d\n%s", code, out)
	}
	if code, out := run(`{"keyword": {"hit@1": 3}}`); code != 1 || !strings.Contains(out, "Under the floor (floors.json):\n  keyword hit@1: 2, the floor is 3") {
		t.Errorf("under the floor: exit %d\n%s", code, out)
	}
	if code, out := run(`{"keyword": {"hit@1": 2}, "hybrid": {"hit@1": 1}}`); code != 1 || !strings.Contains(out, "hybrid didn't run") {
		t.Errorf("a mode that didn't run: exit %d\n%s", code, out)
	}
	if code, out := run(`[]`); code != 1 || !strings.Contains(out, "expected {") {
		t.Errorf("no floors: exit %d\n%s", code, out)
	}
	// A target that names nothing would lower the numbers unseen: a failure.
	_ = os.WriteFile(q, []byte(`[{"q": "Mechaniker", "expect": "main/golf"}, {"q": "push commits", "expect": "main/nope"}]`), 0o666)
	if code, out := run(`{"keyword": {"hit@1": 1}}`); code != 1 || !strings.Contains(out, "1 target(s) name nothing in the wiki") {
		t.Errorf("an unknown target: exit %d\n%s", code, out)
	}
}

// The sample wiki's floor (tests/retrieval: a household's and a workshop's
// pages and tasks, questions asked in other words than the pages', by id
// and name, in German and English and across the two): search by keywords
// finds what it found when the floor was set. A change to chunking, the
// tokens or the ranking that loses an answer fails here, in ./run.sh test;
// the hybrid ranking's floor needs the model (./run.sh retrieval).
func TestRetrievalHoldsItsFloor(t *testing.T) {
	src := filepath.Join("..", "tests", "retrieval")
	wk := wikitest.New(t, nil)
	b, err := os.ReadFile(filepath.Join(src, "floors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var floors evalFloors
	if err := json.Unmarshal(b, &floors); err != nil || floors["keyword"] == nil || floors["hybrid"] == nil {
		t.Fatalf("floors.json: %v, with keyword and hybrid", err)
	}
	keyword, _ := json.Marshal(evalFloors{"keyword": floors["keyword"]})
	floor := filepath.Join(t.TempDir(), "floors.json")
	_ = os.WriteFile(floor, keyword, 0o666)
	old, oldSettings := wk.Store.Cfg, wk.Store.Settings()
	t.Cleanup(func() { wk.Store.Cfg = old; wk.Store.Current.Store(oldSettings); wikitest.RestartSearch(wk) })
	wikitest.RestartSearch(wk)
	t.Setenv("ZONE_SEMANTIC_SEARCH", "")
	var out, errOut bytes.Buffer
	sample := filepath.Join(src, "wiki")
	code := evalMain(wk, []string{"--sample", sample, "--floor", floor, filepath.Join(src, "questions.json")}, &out, &errOut)
	if code != 0 {
		t.Errorf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	// A copy was made the wiki, and is gone; the checkout's sample is none.
	if _, err := os.Lstat(wk.Store.Cfg.Data); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy %s is left: %v", wk.Store.Cfg.Data, err)
	}
	for _, rel := range []string{people.StateDirName, "main/.git", "main/.gitignore"} {
		if _, err := os.Lstat(filepath.Join(sample, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the sample wiki got %s: %v", rel, err)
		}
	}
	// The floor is what was measured: a ranking that got better raises it, so the gain is kept.
	if strings.Contains(out.String(), "Above the floor") {
		t.Errorf("search by keywords got better than its floor: raise it in tests/retrieval/floors.json\n%s", out.String())
	}
}

// --sample's copy goes on every way out: a sample refused (files at its
// top, a link for its main/, a history in main/), and one measured no
// further (no questions' file). The cache of semantic search:
// TestEvalSemanticCacheGoes. The sample is only read, reached through a link too; a refusal names it, not
// the copy, and no way to start a wiki.
func TestEvalSampleCopyGoesWhereEvalFails(t *testing.T) {
	refused, history, stopped, link := t.TempDir(), t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "sample")
	linked := t.TempDir() // its main/ a link, which the copy would keep
	for _, page := range []string{filepath.Join(refused, "x.md"), filepath.Join(history, "main", ".git", "HEAD"), filepath.Join(stopped, "main", "x.md")} {
		if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(page, []byte("# X\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Symlink(stopped, link), os.Symlink(filepath.Join(stopped, "main"), filepath.Join(linked, "main"))); err != nil {
		t.Skipf("no links here: %v", err)
	}
	t.Setenv("ZONE_SEMANTIC_SEARCH", "")
	for name, c := range map[string]struct{ sample, holds, says string }{
		"refused":        {refused, "x.md", refused + " holds x.md at its top"},
		"main a link":    {linked, "main", linked + " holds main, which is no folder"},
		"a history":      {history, "main/.git/HEAD", history + " holds a git repository in main/"},
		"no questions":   {stopped, "main/x.md", "Can't read"},
		"through a link": {link, "main/x.md", "Can't read"},
	} {
		t.Run(name, func(t *testing.T) {
			wk := wikitest.New(t, nil)
			tmp := evalTemporary(t, wk)
			var out, errOut bytes.Buffer
			if code := evalMain(wk, []string{"--sample", c.sample, filepath.Join(refused, "none.json")}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), c.says) {
				t.Errorf("exit %d, %q, want 1 saying %q", code, errOut.String(), c.says)
			}
			if said := errOut.String(); strings.Contains(said, tmp) || strings.Contains(said, "--init") {
				t.Errorf("%q names the copy or --init", said)
			}
			if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
				t.Errorf("the copy is left: %v, %v", left, err)
			}
			var files []string
			if err := filepath.WalkDir(c.sample+"/", func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(c.sample, p)
					files = append(files, filepath.ToSlash(rel))
				}
				return err
			}); err != nil || strings.Join(files, " ") != c.holds {
				t.Errorf("the sample holds %q, %v, want %q alone", files, err, c.holds)
			}
		})
	}
}

// A sample that holds a .zone is refused before the copy: copied, a .zone
// that is a link still leads out of the copy, and making the wiki would
// write there.
func TestEvalSampleWithAZoneFolderIsRefused(t *testing.T) {
	sample, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(sample, ".zone")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	wk := wikitest.New(t, nil)
	old, oldSettings := wk.Store.Cfg, wk.Store.Settings()
	t.Cleanup(func() { wk.Store.Cfg = old; wk.Store.Current.Store(oldSettings); wikitest.RestartSearch(wk) })
	t.Setenv("TMPDIR", t.TempDir())
	var out, errOut bytes.Buffer
	if code := evalMain(wk, []string{"--sample", sample, filepath.Join(sample, "none.json")}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "holds a .zone") {
		t.Errorf("exit %d, %q, want 1 saying that the sample holds a .zone", code, errOut.String())
	}
	if wrote, err := os.ReadDir(outside); err != nil || len(wrote) != 0 {
		t.Errorf("written through the sample's link: %v, %v", wrote, err)
	}
}

// evalTemporary: wk's settings and search put back after the test, and the
// temporary folders' folder, empty, for eval to make its own in.
func evalTemporary(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	old, oldSettings := wk.Store.Cfg, wk.Store.Settings()
	t.Cleanup(func() { wk.Store.Cfg = old; wk.Store.Current.Store(oldSettings); wikitest.RestartSearch(wk) })
	wikitest.RestartSearch(wk)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	return tmp
}

// A run with semantic search on (its model missing here) leaves nothing
// of its temporary cache.
func TestEvalSemanticCacheGoes(t *testing.T) {
	sample := t.TempDir()
	questions := filepath.Join(t.TempDir(), "questions.json")
	if err := os.CopyFS(filepath.Join(sample, "main"), fstest.MapFS{"golf.md": {Data: []byte("# Golf\n\nThe mechanic.\n")}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(questions, []byte(`[{"q": "mechanic", "expect": "main/golf"}]`), 0o666); err != nil {
		t.Fatal(err)
	}
	wk := wikitest.New(t, nil)
	tmp := evalTemporary(t, wk)
	t.Setenv("ZONE_MODEL_DIR", filepath.Join(questions, "model")) // past a file: no model there, and none downloaded
	t.Setenv("ZONE_SEMANTIC_SEARCH", "on")
	var out, errOut bytes.Buffer
	if code := evalMain(wk, []string{"--sample", sample, questions}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "hybrid") {
		t.Errorf("exit %d, %s%s; want 0, measured hybrid too", code, out.String(), errOut.String())
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("left: %v, %v", left, err)
	}
}
