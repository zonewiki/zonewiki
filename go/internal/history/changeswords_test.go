package history

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/taskmodel"
)

// Who a commit is by is followed by the assistant it came through, by its
// client's name; a token's or a nameless client's say "an assistant", and
// no one's says nothing.
func TestThroughNamesTheClientNeverTheToken(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		m    CommitMark
		want string
	}{
		{CommitMark{}, ""},
		{CommitMark{Assistant: "Claude"}, " through Claude"},
		{CommitMark{Assistant: TokenVia}, " through an assistant"},
		{CommitMark{Assistant: NoClientName}, " through an assistant"},
	} {
		if got := c.m.Through(); got != c.want {
			t.Errorf("%+v.Through() = %q, want %q", c.m, got, c.want)
		}
	}
}

// A token is never shown as a client's name, nor a client as a token: only
// a write with no client (via "") carries the token's mark, and what a
// reader is shown of any commit (Through, Via) never says the token's name.
func TestATokensMarkIsNeverAClientsName(t *testing.T) {
	t.Parallel()
	if got := CommitTrailers("", ""); !strings.Contains(got, "Assistant: "+TokenVia) {
		t.Errorf("a token's write: %q", got)
	}
	for _, name := range []string{TokenVia, "mcp token", " MCP\tToken ", "MCP\ntoken"} {
		trailers := CommitTrailers(name, "")
		mark := CommitMarkOf(strings.TrimPrefix(trailers, "\n\nAssistant: "), "", "", "", "")
		for _, out := range []string{ClientName(name), trailers, mark.Via(), mark.Through()} {
			if strings.Contains(strings.ToLower(out), strings.ToLower(TokenVia)) {
				t.Errorf("client %q shown as the token: %q", name, out)
			}
		}
		if !mark.ByAssistant() {
			t.Errorf("client %q: not an assistant's", name)
		}
	}
	tok := CommitMarkOf(TokenVia, "", "", "", "")
	if tok.Via() != "" || strings.Contains(tok.Through(), TokenVia) || tok.Through() == "" {
		t.Errorf("a token's commit: via %q, through %q", tok.Via(), tok.Through())
	}
	if m := CommitMarkOf("Claude", "", "", "", ""); m.Via() != "Claude" {
		t.Errorf("a client's commit: via %q", m.Via())
	}
}

func TestFromWhere(t *testing.T) {
	t.Parallel()
	if got := FromWhere(""); got != "" {
		t.Errorf("none: %q", got)
	}
	if got := FromWhere("https://example.org/a"); got != "; from https://example.org/a" {
		t.Errorf("a source: %q", got)
	}
}

func TestCommonFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		slugs []string
		want  string
	}{
		{[]string{"a/b/c"}, "a/b/"},
		{[]string{"a/b/c", "a/b/d"}, "a/b/"},
		{[]string{"a/b/c", "a/bc/d"}, "a/"},
		{[]string{"a/b/c", "a/x"}, "a/"},
		{[]string{"a/b", "c"}, ""},
		{[]string{"x", "y"}, ""},
	} {
		if got := commonFolder(c.slugs); got != c.want {
			t.Errorf("commonFolder(%q) = %q, want %q", c.slugs, got, c.want)
		}
	}
}

// Pages moved out of the reader's sight are told by their common folder
// when more than one, by name when one.
func TestMovesOutAreToldByTheirFolder(t *testing.T) {
	t.Parallel()
	moves := map[string]string{"a/x.md": "b/x.md", "a/y.md": "b/y.md"}
	got := SortMoves([]string{"a/x.md", "a/y.md"}, nil, moves, map[string]bool{}).Said()
	if !reflect.DeepEqual(got, []string{"Moved “a/” out of this space"}) {
		t.Errorf("two out: %q", got)
	}
	got = SortMoves([]string{"a/x.md"}, nil, map[string]string{"a/x.md": "b/x.md"}, map[string]bool{}).Said()
	if !reflect.DeepEqual(got, []string{"Moved “a/x” out of this space"}) {
		t.Errorf("one out: %q", got)
	}
}

func TestFewOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		names []string
		want  string
	}{
		{nil, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "b", "c"}, "a, b, c"},
		{[]string{"a", "b", "c", "d"}, "a, b, c and 1 more"},
		{[]string{"a", "b", "c", "d", "e", "f"}, "a, b, c and 3 more"},
	} {
		if got := fewOf(c.names); got != c.want {
			t.Errorf("fewOf(%q) = %q, want %q", c.names, got, c.want)
		}
	}
}

// An undo says what it put back, what it took away and which tasks it
// brought back, a few of each by name and the rest counted.
func TestUndoneSays(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		u    Undone
		want string
	}{
		{Undone{Back: []string{"a"}}, "Undone: a as before."},
		{Undone{Gone: []string{"b", "c", "d", "e", "f"}}, "Undone: b, c, d and 2 more deleted again."},
		{Undone{Back: []string{"a"}, FilesBack: []string{"x.png", "y.png"}, FilesGone: []string{"z.pdf"}},
			"Undone: a as before; the files x.png, y.png as before; the file z.pdf deleted again."},
		{Undone{TasksBack: []string{`"t1"`}, TasksGone: []string{`"t2"`, `"t3"`}, TasksReturned: []string{`"t4"`}},
			`Undone: the task "t1" as before; the tasks "t2", "t3" deleted again; the task "t4" back.`},
		{Undone{TasksBack: []string{`"t1"`}, Settings: 1}, `Undone: the task "t1" as before; 1 filter tab or setting for new tasks as before.`},
		{Undone{Settings: 3}, "Undone: 3 filter tabs or settings for new tasks as before."},
		{Undone{Back: []string{"dev/b"}, Rest: UndoRestLeft, Left: []string{"main/a", `the task "t1"`}},
			`Undone: dev/b as before. Not undone, as a file in another space changed meanwhile: main/a, the task "t1".`},
		{Undone{Back: []string{"dev/b"}, Rest: UndoRestLeft},
			"Undone: dev/b as before. A change in another space was left as it was, as a file there changed meanwhile."},
		{Undone{Back: []string{"dev/b", "main/a"}, Rest: UndoRestUnsure},
			"Undone: dev/b, main/a as before. What it wrote in another space isn't committed and may not be safely on the disk: check it there."},
		{Undone{Back: []string{"dev/b", "main/a"}, Rest: UndoRestUnsure, Left: []string{"main/c"}},
			"Undone: dev/b, main/a as before. What it wrote in another space isn't committed and may not be safely on the disk: check it there. Not undone: main/c."},
		{Undone{Back: []string{"dev/b"}, Rest: UndoRestUnfinished},
			"Undone: dev/b as before. Its part in another space isn't finished yet: Zonewiki finishes it at its next start."},
	} {
		if got := UndoneSays(&c.u); got != c.want {
			t.Errorf("UndoneSays(%+v) = %q, want %q", c.u, got, c.want)
		}
	}
}

func TestUndonePages(t *testing.T) {
	t.Parallel()
	u := &Undone{Back: []string{"a", "b"}, Gone: []string{"c"}, FilesBack: []string{"x.png"}}
	if got := u.Pages(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("Pages() = %q", got)
	}
	got := u.Pages()
	got[0] = "changed"
	if u.Back[0] != "a" {
		t.Error("Pages shares its slice with Back")
	}
	if got := (&Undone{}).Pages(); len(got) != 0 {
		t.Errorf("none: %q", got)
	}
}

func TestTaskLabel(t *testing.T) {
	t.Parallel()
	if got := TaskLabel(&taskmodel.Task{Title: "Buy milk"}); got != "Buy milk" {
		t.Errorf("a title: %q", got)
	}
	if got := TaskLabel(&taskmodel.Task{}); got != "a task" {
		t.Errorf("none: %q", got)
	}
	long := strings.Repeat("x", 100)
	if got := TaskLabel(&taskmodel.Task{Title: long}); got != strings.Repeat("x", 80)+"…" {
		t.Errorf("a long title: %q", got)
	}
}

func TestPluralAndCounted(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{0: "page", 1: "page", 2: "pages", 30: "pages"} {
		if got := Plural(n, "page"); got != want {
			t.Errorf("Plural(%d) = %q, want %q", n, got, want)
		}
	}
	for _, c := range []struct {
		pages, files int
		want         string
	}{
		{1, 0, "1 page"}, {0, 0, "0 pages"}, {0, 12, "12 files"}, {20, 1, "20 pages and 1 file"},
	} {
		if got := MovedSaid(c.pages, c.files); got != c.want {
			t.Errorf("MovedSaid(%d, %d) = %q, want %q", c.pages, c.files, got, c.want)
		}
	}
}

// historyP7Repo: a git repository in a temp folder with one commit.
func historyP7Repo(t *testing.T) gitrepo.Repo {
	t.Helper()
	dir := t.TempDir()
	repo := gitrepo.Repo{Dir: dir}
	ctx := context.Background()
	call := gitrepo.Call{Timeout: time.Minute}
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("# a\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "a.md"},
		{"-c", "user.name=t", "-c", "user.email=t@zone", "commit", "-q", "-m", "a"},
	} {
		if r := repo.Run(ctx, call, args...); r.Code != 0 {
			t.Fatalf("git %v: %s %s", args, r.Stderr, r.Stdout)
		}
	}
	return repo
}

// WriteGraph writes the commit-graph of a repository; where git can't (no
// repository there), it leaves none and the history is read without one.
func TestWriteGraph(t *testing.T) {
	t.Parallel()
	repo := historyP7Repo(t)
	if repo.HasGraph() {
		t.Fatal("a graph before WriteGraph")
	}
	WriteGraph(repo)
	if !repo.HasGraph() {
		t.Error("no graph after WriteGraph")
	}
	none := gitrepo.Repo{Dir: filepath.Join(t.TempDir(), "missing")}
	WriteGraph(none)
	if none.HasGraph() {
		t.Error("a graph where there is no repository")
	}
}

// An address's undo_rest is taken only as one of the known rests.
func TestUndoRestNamed(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]UndoRest{"left": UndoRestLeft, "unsure": UndoRestUnsure, "unfinished": UndoRestUnfinished, "": "", "Left": "", "<b>": ""} {
		if got := UndoRestNamed(in); got != want {
			t.Errorf("UndoRestNamed(%q) = %q, want %q", in, got, want)
		}
	}
}
