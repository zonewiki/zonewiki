// The files' contract (contractFiles, a part of RunStore): the File rule
// on Open, Stat and List (an upload's rel taken, _x/y, .zone/… and a
// temp file in _assets not), every rel but CleanRel's own in Entries with
// its kind, a file read and sought whole (one larger than a chunk too),
// a folder with nothing in it no rows and no error, and a file the store
// can't read (Failing) or a folder it can't list (Unlistable) an error
// from every method, never "not there" or fewer.

package storagetest

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// Failing: in st, a store its StoreMaker made, the file rel (made where
// it isn't there) that the store can neither read nor look at, in the
// store's own way (a disk's folder it may not read, a database's broken
// row): what the contract's failed reads are made with.
type Failing func(t *testing.T, st storage.Pages, rel string)

// filesStore: what the files' contract asks of a store.
type filesStore interface {
	storage.Pages
	Files() storage.Files
}

// filesWiki: what each of the files' contract tests starts from: files
// the File rule takes (filesThere) and files it refuses, each of a kind,
// in a store of the wiki's folder under a repository per space: main's in
// main/, the others' at the top.
var filesWiki = map[string]string{
	"main/index.md":         "# Home\n",
	"main/notes/x.pdf":      "a file put in a page's folder by hand",
	"main/_assets/logo.png": "png",
	place.SpaceStores.SpaceFolder("dev") + "/_assets/plan.pdf":              "dev's plan",
	alice + "/_assets/up.png":                                               "alice's",
	privateNotes + "/_assets/n.png":                                         "in a private space's uploads",
	"main/_tasks/files/t1/_assets/f.txt":                                    "a task's file",
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/t2/_assets/g.txt": "a space's task's file",
	"main/_x/hand.pdf":                                                      "in a folder the rules refuse",
	"main/.x/y":                                                             "in a hidden folder",
	".zone/config":                                                          "secret",
	"main/_assets/.up.png.tmp-1":                                            "an upload's temp file",
	"main/_tasks/open.json":                                                 "[]",
	"main/notes/_assets/z.png":                                              "in no uploads' folder",
	"lost+found/l.txt":                                                      "the file system's own",
	usersAssets + "/x.png":                                                  "no one's uploads",
	tildeAlice + "/_assets/old.png":                                         "a ~ that is no user's folder",
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/_t/_assets/h.txt": "a task's id with a leading _",
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/-t/_assets/k.txt": "a task's id with a leading -",
	place0 + "/_assets/q.png": "a space's name with a ':'",
}

// privateNotes: alice's private space "notes".
var privateNotes = mustPrivate("alice", "notes")

func mustPrivate(user, space string) string {
	folder, ok := place.SpaceStores.PrivateSpaceFolder(user, space)
	if !ok {
		panic("no private space " + space + " of " + user)
	}
	return folder
}

// usersAssets: an uploads' folder in the users' folder, no user's: no one's.
const usersAssets = place.UserMark + "/_assets"

// place0: a space's folder whose name no page's folder may have.
const place0 = "a:b"

// filesThere: the files of filesWiki the File rule takes.
var filesThere = []string{"main/index.md", "main/notes/x.pdf", "main/_assets/logo.png", place.SpaceStores.SpaceFolder("dev") + "/_assets/plan.pdf", alice + "/_assets/up.png",
	privateNotes + "/_assets/n.png", "main/_tasks/files/t1/_assets/f.txt", place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/t2/_assets/g.txt"}

// filesRefused: rels no Open, Stat or List reaches a file by (each a file
// of filesWiki, or naming one but for its spelling).
var filesRefused = []string{"", "..", "../main/index.md", "/main/index.md", "main/notes/../index.md", "main/notes//x.pdf", "./main/index.md", `main/notes\x.pdf`,
	"main/_x/hand.pdf", "main/.x/y", ".zone/config", ".git/HEAD", "main/_assets/.up.png.tmp-1", "main/_tasks/open.json", "main/notes/_assets/z.png",
	"lost+found/l.txt", usersAssets + "/x.png", tildeAlice + "/_assets/old.png", place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/_t/_assets/h.txt",
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/-t/_assets/k.txt", place0 + "/_assets/q.png", "main/_ASSETS/logo.png"}

// filesKinds: the kind Entries hands out for each of filesWiki's rels it
// hands out (all but CleanRel's own).
var filesKinds = map[string]storage.Kind{
	"main/index.md": storage.KindPage, "main/notes/x.pdf": storage.KindOther, "main/_assets/logo.png": storage.KindUpload,
	place.SpaceStores.SpaceFolder("dev") + "/_assets/plan.pdf": storage.KindUpload, alice + "/_assets/up.png": storage.KindUpload,
	privateNotes + "/_assets/n.png": storage.KindUpload, "main/_tasks/files/t1/_assets/f.txt": storage.KindTask,
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/t2/_assets/g.txt": storage.KindTask, "main/_x/hand.pdf": storage.KindOther, "main/.x/y": storage.KindOther,
	"main/_assets/.up.png.tmp-1": storage.KindUpload, "main/_tasks/open.json": storage.KindTask, "main/notes/_assets/z.png": storage.KindUpload,
	usersAssets + "/x.png": storage.KindUpload, tildeAlice + "/_assets/old.png": storage.KindUpload,
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/_t/_assets/h.txt": storage.KindTask, place0 + "/_assets/q.png": storage.KindUpload,
	place.SpaceStores.SpaceFolder("dev") + "/_tasks/files/-t/_assets/k.txt": storage.KindTask,
}

// filesOpen: a new store of filesWiki, as a filesStore.
func filesOpen(t *testing.T, make StoreMaker) filesStore {
	return make(t, Rules(), storage.Hooks{}, maps.Clone(filesWiki)).(filesStore)
}

// contractFiles: the files' contract, a subtest each.
func contractFiles(t *testing.T, make StoreMaker, unlistable Unlistable, failing Failing) {
	for name, f := range map[string]func(t *testing.T, ctx context.Context, st filesStore){
		"Open reads and seeks":                                                    filesOpenReads,
		"Open and Stat hold the File rule":                                        filesRule,
		"List lists a folder's files":                                             filesList,
		"Entries hands out every rel":                                             filesEntries,
		"an ended context fails every method":                                     filesEnded,
		"a folder at a file's name is an error to Stat and Open, never not there": filesFolderAtAFile,
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); f(t, context.Background(), filesOpen(t, make)) })
	}
	t.Run("a sibling sharing a file's name as its prefix makes no folder at it", func(t *testing.T) {
		t.Parallel()
		filesPrefixSibling(t, context.Background(), make)
	})
	t.Run("a larger file is read in parts", func(t *testing.T) {
		t.Parallel()
		filesLarge(t, context.Background(), make(t, Rules(), storage.Hooks{}, nil).(filesStore))
	})
	t.Run("a file it can't read fails every method", func(t *testing.T) {
		t.Parallel()
		st := filesOpen(t, make)
		failing(t, st, place.SpaceStores.SpaceFolder("dev")+"/_assets/locked.png")
		filesFailed(t, st, place.SpaceStores.SpaceFolder("dev")+"/_assets/locked.png")
	})
	t.Run("a folder it can't list fails Entries", func(t *testing.T) {
		t.Parallel()
		st := filesOpen(t, make)
		unlistable(t, st, place.SpaceStores.SpaceFolder("dev")+"/_assets/deep")
		var got []string
		err := st.Files().Entries(context.Background(), storage.Under(place.SpaceStores.SpaceFolder("dev")), func(e storage.Entry) bool { got = append(got, e.Rel); return true })
		if err == nil {
			t.Fatalf("no error, handed out %q: a folder that can't be listed read as one holding nothing", got)
		}
	})
}

// filesReadAll: the file's bytes, read through to its end.
func filesReadAll(t *testing.T, f storage.File) string {
	t.Helper()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// filesOpenReads: each file the rule takes reads as it was put, its Info
// Stat's, and reads from where it is sought to.
func filesOpenReads(t *testing.T, ctx context.Context, st filesStore) {
	for _, rel := range filesThere {
		f, err := st.Files().Open(ctx, rel)
		if err != nil {
			t.Errorf("Open %s: %v", rel, err)
			continue
		}
		want := filesWiki[rel]
		if got := filesReadAll(t, f); got != want {
			t.Errorf("%s reads %q, want %q", rel, got, want)
		}
		info, err := st.Files().Stat(ctx, rel)
		if err != nil || f.Info() != info || info.Rel != rel || info.At.IsZero() || info.Size != int64(len(want)) {
			t.Errorf("%s: Info %+v, Stat %+v, %v", rel, f.Info(), info, err)
		}
		if n, err := f.Seek(2, io.SeekStart); err != nil || n != 2 {
			t.Errorf("%s: Seek 2: %d, %v", rel, n, err)
		} else if got := filesReadAll(t, f); got != want[2:] {
			t.Errorf("%s from 2: %q", rel, got)
		}
		if n, err := f.Seek(-1, io.SeekEnd); err != nil || n != int64(len(want))-1 {
			t.Errorf("%s: Seek -1 from the end: %d, %v", rel, n, err)
		}
		if err := f.Close(); err != nil {
			t.Errorf("%s: Close: %v", rel, err)
		}
	}
}

// filesRule: a rel the rules refuse, and one that isn't there, is
// ErrNotExist to Open and Stat.
func filesRule(t *testing.T, ctx context.Context, st filesStore) {
	for _, rel := range append(slices.Clone(filesRefused), "main/_assets/none.png", place.SpaceStores.SpaceFolder("none")+"/_assets/x.png", "main/notes/x.pdf/y.png") {
		if f, err := st.Files().Open(ctx, rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Open %q: %v, want ErrNotExist", rel, err)
			if f != nil {
				f.Close()
			}
		}
		if info, err := st.Files().Stat(ctx, rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat %q: %+v, %v, want ErrNotExist", rel, info, err)
		}
	}
}

// filesFolderAtAFile: a rel the File rule takes where a folder is (files
// lie under it) is an error to Open and Stat that says so (EISDIR), never
// ErrNotExist: a file landed there would sit beside a folder of its name,
// which git can't hold.
func filesFolderAtAFile(t *testing.T, ctx context.Context, st filesStore) {
	for _, rel := range []string{"main", "main/notes", place.SpaceStores.SpaceFolder("dev")} {
		if f, err := st.Files().Open(ctx, rel); err == nil || errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.EISDIR) {
			t.Errorf("Open %q: %v; want an error of EISDIR, not ErrNotExist", rel, err)
			if f != nil {
				f.Close()
			}
		}
		if info, err := st.Files().Stat(ctx, rel); err == nil || errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.EISDIR) {
			t.Errorf("Stat %q: %+v, %v; want an error of EISDIR, not ErrNotExist", rel, info, err)
		}
	}
}

// filesPrefixSibling: "main/notes/a" beside folders and a file whose names
// begin with it but not with "main/notes/a/" ("main/notes/ab",
// "main/notes/a.b", "main/notes/a-c", "main/notes/a0", the first name past
// "main/notes/a/", "main/notes/a.md") is "not there" to Stat and Open, no
// folder at its name.
func filesPrefixSibling(t *testing.T, ctx context.Context, make StoreMaker) {
	st := make(t, Rules(), storage.Hooks{}, map[string]string{"main/notes/ab/x.md": "x", "main/notes/a.b/x.md": "x", "main/notes/a-c/x.md": "x",
		"main/notes/a0/x.md": "x", "main/notes/a.md": "# A\n"}).(filesStore)
	if f, err := st.Files().Open(ctx, "main/notes/a"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Open main/notes/a: %v; want ErrNotExist", err)
		if f != nil {
			f.Close()
		}
	}
	if info, err := st.Files().Stat(ctx, "main/notes/a"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Stat main/notes/a: %+v, %v; want ErrNotExist", info, err)
	}
}

// filesList: a folder's files the rule takes, each as Stat has it; none
// for a folder that isn't there; ErrBadScope for one no such file lies in.
func filesList(t *testing.T, ctx context.Context, st filesStore) {
	for folder, want := range map[string][]string{
		"":                             nil,
		"main":                         {"main/index.md"},
		"main/notes":                   {"main/notes/x.pdf"},
		"main/_assets":                 {"main/_assets/logo.png"},
		alice + "/_assets":             {alice + "/_assets/up.png"},
		"main/_tasks/files/t1/_assets": {"main/_tasks/files/t1/_assets/f.txt"},
		place.SpaceStores.SpaceFolder("none") + "/_assets": nil,
		place.SpaceStores.SpaceFolder("dev"):               nil,
	} {
		infos, err := st.Files().List(ctx, folder)
		var got []string
		for _, info := range infos {
			got = append(got, info.Rel)
			if s, err := st.Files().Stat(ctx, info.Rel); err != nil || s != info {
				t.Errorf("List %q: %+v, Stat %+v, %v", folder, info, s, err)
			}
		}
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("List %q: %q, %v; want %q", folder, got, err, want)
		}
	}
	for _, folder := range []string{"_x", "main/_x", "main/.x", ".zone", ".git", "main/_tasks", "main/notes/_assets", usersAssets, "lost+found", "..", "/main/notes", "main/notes/"} {
		if infos, err := st.Files().List(ctx, folder); !errors.Is(err, storage.ErrBadScope) {
			t.Errorf("List %q: %v, %v; want ErrBadScope", folder, infos, err)
		}
	}
}

// filesEntries: every rel of a scope but CleanRel's own, with its kind,
// its size, and the stamp Stat has where Stat reads it; the zero Scope
// nothing; a refused one ErrBadScope; see's false ends it.
func filesEntries(t *testing.T, ctx context.Context, st filesStore) {
	entries := func(in storage.Scope) (map[string]storage.Entry, error) {
		got := map[string]storage.Entry{}
		err := st.Files().Entries(ctx, in, func(e storage.Entry) bool {
			if _, twice := got[e.Rel]; twice {
				t.Errorf("%s handed out twice", e.Rel)
			}
			got[e.Rel] = e
			return true
		})
		return got, err
	}
	filesEntriesWhole(t, ctx, st, entries)
	under, err := entries(storage.Under(place.SpaceStores.SpaceFolder("dev")).But(place.SpaceStores.SpaceFolder("dev") + "/_tasks"))
	if keys := slices.Sorted(maps.Keys(under)); err != nil || !slices.Equal(keys, []string{place.SpaceStores.SpaceFolder("dev") + "/_assets/plan.pdf"}) {
		t.Errorf("Under dev but its _tasks: %q, %v", keys, err)
	}
	if none, err := entries(storage.Scope{}); err != nil || len(none) != 0 {
		t.Errorf("the zero Scope: %v, %v", none, err)
	}
	for _, in := range []storage.Scope{storage.Under(".zone"), storage.Under(".git"), storage.Under("main/notes/../.zone"), storage.Whole().But("")} {
		if bad, err := entries(in); !errors.Is(err, storage.ErrBadScope) || len(bad) != 0 {
			t.Errorf("%+v: %v, %v; want ErrBadScope", in, bad, err)
		}
	}
	n := 0
	if err := st.Files().Entries(ctx, storage.Whole(), func(storage.Entry) bool { n++; return false }); err != nil || n != 1 {
		t.Errorf("see answering false: %d handed out, %v; want 1", n, err)
	}
}

// filesEntriesWhole: Entries of the whole wiki: every rel of filesKinds,
// each with its kind, size and Stat's stamp.
func filesEntriesWhole(t *testing.T, ctx context.Context, st filesStore, entries func(storage.Scope) (map[string]storage.Entry, error)) {
	got, err := entries(storage.Whole())
	if err != nil || !slices.Equal(slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(filesKinds))) {
		t.Fatalf("Whole: %q, %v; want %q", slices.Sorted(maps.Keys(got)), err, slices.Sorted(maps.Keys(filesKinds)))
	}
	for rel, e := range got {
		if e.Kind != filesKinds[rel] || e.Size != int64(len(filesWiki[rel])) || e.At.IsZero() {
			t.Errorf("%s: %+v, want kind %d, size %d", rel, e, filesKinds[rel], len(filesWiki[rel]))
		}
		if info, err := st.Files().Stat(ctx, rel); err == nil && info.At != e.At {
			t.Errorf("%s: Entries' stamp %v, Stat's %v", rel, e.At, info.At)
		}
	}
}

// filesEnded: a context ended fails every method.
func filesEnded(t *testing.T, _ context.Context, st filesStore) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := st.Files().Open(ctx, "main/_assets/logo.png"); !errors.Is(err, context.Canceled) {
		t.Errorf("Open: %v", err)
	}
	if _, err := st.Files().Stat(ctx, "main/_assets/logo.png"); !errors.Is(err, context.Canceled) {
		t.Errorf("Stat: %v", err)
	}
	if _, err := st.Files().List(ctx, "main/_assets"); !errors.Is(err, context.Canceled) {
		t.Errorf("List: %v", err)
	}
	if err := st.Files().Entries(ctx, storage.Whole(), func(storage.Entry) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Errorf("Entries: %v", err)
	}
}

// filesLargeSize: a file larger than two of a database's chunks (1 MiB),
// not a multiple of one.
const filesLargeSize = 2<<20 + 12345

// filesLarge: a file larger than a chunk, landed, reads whole and from
// any offset, across a chunk's end too.
func filesLarge(t *testing.T, ctx context.Context, st filesStore) {
	var b strings.Builder
	for i := 0; b.Len() < filesLargeSize; i++ {
		b.WriteString(strings.Repeat(string(rune('a'+i%26)), 1000))
	}
	text := b.String()[:filesLargeSize]
	l, ok := st.(storage.Lander)
	if !ok {
		t.Skip("the store lands nothing")
	}
	if _, err := l.Land(ctx, storage.Landing{User: "alice", Message: "big", Writes: []storage.Write{{Rel: "main/_assets/big.bin", Text: Text(text)}}}); err != nil {
		t.Fatal(err)
	}
	f, err := st.Files().Open(ctx, "main/_assets/big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got := filesReadAll(t, f); got != text {
		t.Fatalf("read %d bytes, want %d as landed", len(got), len(text))
	}
	for _, off := range []int64{1<<20 - 3, 1 << 20, 2<<20 - 1, filesLargeSize - 5, 7} {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 6)
		n, err := io.ReadFull(f, buf)
		want := text[off:min(off+6, filesLargeSize)]
		if string(buf[:n]) != want || err != nil && len(want) == 6 {
			t.Errorf("at %d: %q, %v; want %q", off, buf[:n], err, want)
		}
	}
}

// filesFailed: the file rel, which the store can't read, fails Open and
// Stat with an error that isn't ErrNotExist, List of its folder and
// Entries over it with an error.
func filesFailed(t *testing.T, st filesStore, rel string) {
	ctx := context.Background()
	if f, err := st.Files().Open(ctx, rel); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Open %s: %v; want an error that isn't ErrNotExist", rel, err)
		if f != nil {
			f.Close()
		}
	}
	if info, err := st.Files().Stat(ctx, rel); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Stat %s: %+v, %v; want an error that isn't ErrNotExist", rel, info, err)
	}
	folder := rel[:strings.LastIndex(rel, "/")]
	if infos, err := st.Files().List(ctx, folder); err == nil {
		t.Errorf("List %s: %v and no error: a file that can't be read left out unsaid", folder, infos)
	}
	var got []string
	if err := st.Files().Entries(ctx, storage.Under(place.SpaceStores.SpaceFolder("dev")), func(e storage.Entry) bool { got = append(got, e.Rel); return true }); err == nil {
		t.Errorf("Entries: %q and no error: a file that can't be read left out unsaid", got)
	}
}
