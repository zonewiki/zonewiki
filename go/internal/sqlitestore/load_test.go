//go:build sqlitestore

package sqlitestore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// sqliteLoadTree: every file of the tree at dir (a wiki's data folder)
// put into s, which must be empty, in one transaction, as the rows a
// version of them would leave: each with its kind (a file no rule knows,
// put there by hand, as kind other), its bytes, its modification time as
// both its times, a stamp of its own, landed and no writer. What lies in a
// folder at the top that the store or the file system keeps for itself
// (.git, .zone, lost+found: storage.CleanRel refuses it) is not the
// wiki's content and is passed over; every other file is kept, whatever
// the rules say of its name, as a tree holds what it holds. A file that
// can't be read, a folder that can't be listed, a link or anything else
// that is no regular file is an error, and nothing is loaded: never a
// file fewer. For tests and measurements (the store's benchmark), not a
// command. The number of files loaded.
func sqliteLoadTree(ctx context.Context, s *Store, dir string) (int, error) {
	var held int
	if err := s.read.QueryRowContext(ctx, "SELECT count(*) FROM entries").Scan(&held); err != nil {
		return 0, err
	}
	if held != 0 {
		return 0, fmt.Errorf("sqliteLoadTree: the store holds %d entries already; it loads into an empty one", held)
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil || p == dir {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir() && !strings.Contains(rel, "/") && !storage.CleanRel(rel):
			return filepath.SkipDir
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is no regular file (%v): the store keeps files alone", rel, d.Type())
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		blob, size, err := putBlob(ctx, tx, b)
		if err != nil {
			return err
		}
		n++
		at := st.ModTime().UnixNano()
		_, err = tx.ExecContext(ctx, `INSERT INTO entries (rel, fold, kind, blob, stamp, modified, created, size, landed) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rel, fold(rel), s.kindOf(rel), blob, n, at, at, size, blob)
		return err
	})
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE meta SET value = ? WHERE key = 'stamp'", n)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return 0, fmt.Errorf("sqliteLoadTree %s: %w", dir, err)
	}
	return n, nil
}

// sqliteLoadWrite: the files (rel to text) written into a tree at dir.
func sqliteLoadWrite(t testing.TB, dir string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// sqliteLoadOpen: a new store under t's folder with the tree at dir
// loaded (sqliteLoadTree), closed when t ends.
func sqliteLoadOpen(t testing.TB, dir string) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "wiki.db"), storagetest.Rules(), Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := sqliteLoadTree(context.Background(), s, dir); err != nil {
		t.Fatal(err)
	}
	return s
}

// sqliteLoadWiki: a tree of every kind a wiki's folder holds: pages at
// the top, in folders and in spaces (one with "\r\n" line ends, one
// empty), uploads (one in chunks), task files, files put there by hand
// (kind other: in a folder with pages, and alone in one), names the rules
// refuse, and the top's .git, .zone and lost+found, which are no content.
var sqliteLoadWiki = map[string]string{
	"index.md":                      "# Home\r\nline\r\n",
	"empty.md":                      "",
	"notes/a.md":                    "# A\n[[b]]\n",
	"notes/deep/b.md":               "# B\n",
	"notes-x/c.md":                  "# C\n",
	layouttest.Space("dev", "d.md"): "# D\n",
	layouttest.Own("alice", "e.md"): "# E\n",
	layouttest.Uploads(layouttest.Main, "logo.png"):     "png",
	"notes/_assets/big.bin":                             strings.Repeat("0123456789abcdef", 1<<17), // 2 MiB: in chunks
	layouttest.TasksFile(layouttest.Main):               "[]",
	layouttest.Tasks(layouttest.Space("dev"), "x.json"): "{}",
	"notes/report.pdf":                                  "a file put there by hand",
	"scan.pdf":                                          "a file put there by hand at the top",
	".obsidian/x.json":                                  "a dot folder at the top that is no store's own",
	"handput/scan.jpeg":                                 "alone in its folder",
	"notes/a.txt":                                       "no page",
	"_x/page.md":                                        "a folder the rules refuse",
	"notes/~x/f.md":                                     "a ~ out of place",
	".git/HEAD":                                         "ref: refs/heads/main\n",
	".git/objects/ab/cdef":                              "history",
	".zone/config":                                      "secret",
	"lost+found/lost.md":                                "the file system's own",
	layouttest.Space("dev", ".git/config.md"):           "a repository below the top: kept, never read",
}

// sqliteLoadSize: the bytes of the files of the tree at dir that are
// the wiki's content (sqliteLoadTree's), counted by a walk of their own.
func sqliteLoadSize(t *testing.T, dir string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel, _ := filepath.Rel(dir, p); d.IsDir() && slices.Contains([]string{".git", ".zone", "lost+found"}, rel) {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			st, err := d.Info()
			if err != nil {
				return err
			}
			total += st.Size()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return total
}

// sqliteLoadReads: what the store's contract reads answer over a tree:
// for each scope the pages Names, List (slug, size, modification time)
// and Texts hand out, sorted, and Folders of every folder they name.
func sqliteLoadReads(t *testing.T, st storage.Pages) map[string][]string {
	t.Helper()
	ctx := context.Background()
	got := map[string][]string{}
	for name, in := range map[string]storage.Scope{
		"Whole": storage.Whole(), "In top": storage.In(""), "Under notes": storage.Under("notes"), "In notes": storage.In("notes"),
		"Under spaces": storage.Under("spaces"), "Under f001": storage.Under("f001"), "Whole but notes": storage.Whole().But("notes"),
	} {
		var names, list, texts []string
		if err := st.Names(ctx, in, func(slug string) bool { names = append(names, slug); return true }); err != nil {
			t.Fatalf("%s: Names: %v", name, err)
		}
		if err := st.List(ctx, in, func(pi storage.PageInfo) bool {
			list = append(list, fmt.Sprintf("%s %d %d", pi.Slug, pi.Size, pi.Modified.UnixNano()))
			return true
		}); err != nil {
			t.Fatalf("%s: List: %v", name, err)
		}
		if err := st.Texts(ctx, in, func(pi storage.PageInfo, text string) bool {
			texts = append(texts, fmt.Sprintf("%s %d %q", pi.Slug, pi.Size, text))
			return true
		}); err != nil {
			t.Fatalf("%s: Texts: %v", name, err)
		}
		got["Names "+name], got["List "+name], got["Texts "+name] = slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(list)), slices.Sorted(slices.Values(texts))
	}
	for todo := []string{""}; len(todo) > 0; todo = todo[1:] {
		folders, err := st.Folders(ctx, todo[0])
		if err != nil {
			t.Fatalf("Folders %q: %v", todo[0], err)
		}
		got["Folders "+todo[0]] = slices.Sorted(slices.Values(folders))
		todo = append(todo, folders...)
	}
	return got
}

// A tree loaded into a SQLite store reads back through the contract's
// reads (Names, List, Texts, Folders) as the git store reads the same
// tree, and its Size is the bytes of the tree's content, every file kind
// other too; .git, .zone and lost+found at the top are no content. Over
// a hand-made tree of every kind, and over the benchmark's.
func TestSqlitestoreLoadsATreeAsTheGitStoreReadsIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, files := range map[string]map[string]string{"every kind": sqliteLoadWiki, "the benchmark's": nil} {
		dir := t.TempDir()
		if files == nil {
			storeBenchTree(t, dir, 230)
		} else {
			sqliteLoadWrite(t, dir, files)
		}
		git, err := gitstore.Open(dir, storagetest.Rules(), gitstore.Options{})
		if err != nil {
			t.Fatal(err)
		}
		s := sqliteLoadOpen(t, dir)
		want, got := sqliteLoadReads(t, git), sqliteLoadReads(t, s)
		if len(want["Names Whole"]) < 7 {
			t.Fatalf("%s: the git store reads %d pages: the comparison would hold nothing", name, len(want["Names Whole"]))
		}
		for _, k := range slices.Sorted(maps.Keys(want)) {
			if !slices.Equal(got[k], want[k]) {
				t.Errorf("%s: %s: the SQLite store reads\n%q\nthe git store\n%q", name, k, got[k], want[k])
			}
		}
		if size, err := s.Size(ctx); err != nil || size != sqliteLoadSize(t, dir) {
			t.Errorf("%s: Size %d, %v; the tree's content is %d bytes", name, size, err, sqliteLoadSize(t, dir))
		}
	}
	s := sqliteLoadOpen(t, t.TempDir())
	if n, err := s.Size(ctx); err != nil || n != 0 {
		t.Errorf("an empty tree: Size %d, %v", n, err)
	}
}

// What the loader keeps: every file of the tree as a row, a hand-put one
// as kind other, nothing of .git, .zone or lost+found at the top.
func TestSqlitestoreLoadsEveryFileWithItsKind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sqliteLoadWrite(t, dir, sqliteLoadWiki)
	s := sqliteLoadOpen(t, dir)
	rows, err := s.read.Query("SELECT rel, kind FROM entries ORDER BY rel")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]int{}
	for rows.Next() {
		var rel string
		var kind int
		if err := rows.Scan(&rel, &kind); err != nil {
			t.Fatal(err)
		}
		got[rel] = kind
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{}
	for rel := range sqliteLoadWiki {
		if top, _, _ := strings.Cut(rel, "/"); top != ".git" && top != ".zone" && top != "lost+found" {
			want[rel] = s.kindOf(rel)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("rows %v, want %v", got, want)
	}
	for rel, kind := range map[string]int{"notes/report.pdf": kindOther, "handput/scan.jpeg": kindOther, "notes/a.md": kindPage,
		"notes/_assets/big.bin": kindUpload, layouttest.TasksFile(layouttest.Main): kindTask, "_x/page.md": kindOther} {
		if got[rel] != kind {
			t.Errorf("%s: kind %d, want %d", rel, got[rel], kind)
		}
	}
	if n := sqliteAsk[int](t, s.read, "SELECT value FROM meta WHERE key = 'stamp'"); n != len(want) {
		t.Errorf("the stamp's counter %d, want %d", n, len(want))
	}
}

// A file the loader can't read or keep (one no one may read, a link, a
// pipe), a folder it can't list, and a store that holds something
// already: each an error, and nothing loaded; never a file fewer.
func TestSqlitestoreLoadsNoTreeInPart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cases := map[string]func(dir string) error{
		"a link":          func(dir string) error { return os.Symlink("notes/a.md", filepath.Join(dir, "link.md")) },
		"a link's folder": func(dir string) error { return os.Symlink("notes", filepath.Join(dir, "linked")) },
		"a pipe":          func(dir string) error { return syscall.Mkfifo(filepath.Join(dir, "notes", "pipe"), 0o644) },
	}
	if modetest.FolderModeHolds(t) { // root reads what no one may
		cases["a file no one may read"] = func(dir string) error { return os.Chmod(filepath.Join(dir, "notes", "a.md"), 0) }
		cases["a folder no one may list"] = func(dir string) error { return os.Chmod(filepath.Join(dir, "notes", "deep"), 0) }
	}
	for name, plant := range cases {
		dir := t.TempDir()
		sqliteLoadWrite(t, dir, map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n", "notes/deep/b.md": "# B\n"})
		if err := plant(dir); err != nil {
			t.Fatal(name, err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Join(dir, "notes", "deep"), 0o755) })
		s, err := Open(ctx, filepath.Join(t.TempDir(), "wiki.db"), storagetest.Rules(), Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if n, err := sqliteLoadTree(ctx, s, dir); err == nil || n != 0 {
			t.Errorf("%s: %d files loaded, %v; want an error", name, n, err)
		}
		if held := sqliteAsk[int](t, s.read, "SELECT count(*) FROM entries"); held != 0 {
			t.Errorf("%s: %d rows left", name, held)
		}
	}
	dir := t.TempDir()
	sqliteLoadWrite(t, dir, map[string]string{"index.md": "# Home\n"})
	s := sqliteLoadOpen(t, dir)
	if n, err := sqliteLoadTree(ctx, s, dir); err == nil || n != 0 {
		t.Errorf("a second load: %d, %v; want an error", n, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	empty, err := Open(ctx, filepath.Join(t.TempDir(), "wiki.db"), storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if n, err := sqliteLoadTree(cancelled, empty, dir); !errors.Is(err, context.Canceled) || n != 0 {
		t.Errorf("an ended context: %d, %v", n, err)
	}
}
