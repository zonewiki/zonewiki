package storage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// A version is shown short only where it is a git commit's whole id
// (SHA-1 or SHA-256); any other as it is, by ShortVersion and v.Short alike.
func TestShortVersionCutsOnlyACommitsWholeID(t *testing.T) {
	t.Parallel()
	sha1, sha256 := "0123456789abcdef0123456789abcdef01234567", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for v, want := range map[Version]string{
		Version(sha1): "0123456", Version(sha256): "0123456", "42": "42", "": "",
		"0123456789ABCDEF0123456789ABCDEF01234567": "0123456789ABCDEF0123456789ABCDEF01234567",
		Version(sha1[:39] + "g"):                   sha1[:39] + "g",
	} {
		if got := ShortVersion(v); got != want {
			t.Errorf("ShortVersion(%q) = %q, want %q", v, got, want)
		}
		if got := v.Short(); got != want {
			t.Errorf("Version(%q).Short() = %q, want %q", v, got, want)
		}
	}
}

// versionFormAll: a History whose own form takes every version (its other
// methods a nil History's), so VersionForm's own limits are what refuse.
type versionFormAll struct{ History }

// VersionForm: every v.
func (versionFormAll) VersionForm(string) bool { return true }

// A version handed in is asked of the store's form, and whatever that
// says, refused where it is empty, longer than any store's, or holds
// anything but ASCII letters and digits (an option, a range, a ref's
// syntax, a second line): never handed to the store.
func TestVersionFormAsksTheStoreWithinItsLimits(t *testing.T) {
	t.Parallel()
	all := versionFormAll{}
	for _, v := range []string{"1", "0123456", strings.Repeat("a", versionFormMax), "HEAD"} {
		if !VersionForm(all, v) {
			t.Errorf("VersionForm(%q) refused what the store's form takes", v)
		}
	}
	for _, v := range []string{"", strings.Repeat("a", versionFormMax+1), "-1", "--all", "a..b", "HEAD~1", "a^", "@{0}", "1\n", " 1", "1/2", "é"} {
		if VersionForm(all, v) {
			t.Errorf("VersionForm(%q) taken", v)
		}
	}
	if VersionForm(versionFormNone{}, "0123456") {
		t.Error("taken where the store's form refuses it")
	}
}

// versionFormNone: a History whose own form takes no version.
type versionFormNone struct{ History }

// VersionForm: none.
func (versionFormNone) VersionForm(string) bool { return false }

// ErrNoVersion is no "not there".
func TestHistoryErrNoVersionIsNoNotThere(t *testing.T) {
	t.Parallel()
	if errors.Is(ErrNoVersion, ErrNotExist) {
		t.Error("ErrNoVersion reads as ErrNotExist")
	}
}

// A folded scope covers a rel in any ASCII case, its parts and what they
// leave out alike; the scope it was made from is unchanged.
func TestAFoldedScopeCoversInAnyCase(t *testing.T) {
	t.Parallel()
	s := Under("Notes").And(In("Top")).But("Notes/Old")
	f := s.Folded()
	for rel, want := range map[string]bool{"notes/a.md": true, "NOTES/a.md": true, "top/b.md": true, "notes/old/c.md": false, "NOTES/OLD/c.md": false, "other/a.md": false, "Notes/Ä.md": true} {
		if got := f.Covers(FoldRel(rel)); got != want {
			t.Errorf("Folded covers %q: %v, want %v", rel, got, want)
		}
	}
	if s.Covers("notes/a.md") || !s.Covers("Notes/a.md") || s.Covers("Notes/Old/c.md") {
		t.Error("Folded changed the scope it was made from")
	}
	if FoldRel("ÄB/c") != "Äb/c" {
		t.Errorf("FoldRel folds more than ASCII: %q", FoldRel("ÄB/c"))
	}
}

// keptFake: a History whose newest version is head ("" none) holding the
// files in held, with the unversioned files un; failing: every read of a
// file fails (SizeAt), headErr: Head fails, unErr: Unversioned fails.
type keptFake struct {
	History
	head    Version
	held    map[string]bool
	un      []Unversioned
	failing bool
	headErr error
	unErr   error
}

func (f keptFake) Head(context.Context) (Version, error) { return f.head, f.headErr }

func (f keptFake) Unversioned(_ context.Context, ask UnversionedAsk) ([]Unversioned, error) {
	if f.unErr != nil {
		return nil, f.unErr
	}
	var out []Unversioned
	for _, u := range f.un {
		if ask.Rel == "" || ask.Rel == u.Rel {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f keptFake) SizeAt(_ context.Context, v Version, rel string) (int64, error) {
	switch {
	case f.failing:
		return 0, errors.New("broken")
	case v != f.head:
		return 0, ErrNoVersion
	case !f.held[rel]:
		return 0, ErrNotExist
	}
	return 1, nil
}

// Unkept: what the newest version doesn't hold, or holds otherwise than
// on hand; all where there is no version yet. UntrackedOf: what it
// doesn't hold and the history names no other way than untracked
// (a file added with git add -N is taken in). Where the history can't
// say (its head, a file's read), an error and none: never "kept", never
// "untracked".
func TestUnkeptAndUntrackedAskTheNewestVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := keptFake{head: "3", held: map[string]bool{"a": true, "b": true},
		un: []Unversioned{{Rel: "b", How: Changed}, {Rel: "n", How: Added}, {Rel: "u", How: Untracked},
			{Rel: "ita", How: Changed}}} // ita: git add -N, in no version yet
	rels := []string{"a", "b", "n", "u", "ita", "ignored"}
	if got, err := Unkept(ctx, f, Whole(), rels); err != nil || !slices.Equal(got, []string{"b", "n", "u", "ita", "ignored"}) {
		t.Errorf("Unkept: %q %v", got, err)
	}
	if got, err := UntrackedOf(ctx, f, rels); err != nil || !slices.Equal(got, []string{"u", "ignored"}) {
		t.Errorf("UntrackedOf: %q %v", got, err)
	}
	none := keptFake{}
	if got, err := Unkept(ctx, none, Whole(), []string{"a"}); err != nil || !slices.Equal(got, []string{"a"}) {
		t.Errorf("Unkept with no version: %q %v", got, err)
	}
	for _, broken := range []keptFake{{head: "3", failing: true}, {headErr: errors.New("no head")}, {head: "3", unErr: errors.New("no status")}} {
		if got, err := Unkept(ctx, broken, Whole(), rels); err == nil || got != nil {
			t.Errorf("Unkept of %+v: %q %v", broken, got, err)
		}
		if got, err := UntrackedOf(ctx, broken, rels); err == nil || got != nil {
			t.Errorf("UntrackedOf of %+v: %q %v", broken, got, err)
		}
	}
}

// A writer joins a draft's set at its end, moved there where it was in it
// already; Zonewiki's own write ("") joins none; the set handed in is
// never changed, and one handed out has no room to append into another's.
func TestJoinWritersPutsTheLastWriterLast(t *testing.T) {
	t.Parallel()
	before := []string{"alice", "bob", "carol"}
	for _, c := range []struct {
		before []string
		user   string
		want   []string
	}{
		{nil, "alice", []string{"alice"}},
		{nil, "", nil},
		{before, "dave", []string{"alice", "bob", "carol", "dave"}},
		{before, "alice", []string{"bob", "carol", "alice"}},
		{before, "carol", []string{"alice", "bob", "carol"}},
		{before, "", []string{"alice", "bob", "carol"}},
	} {
		got := JoinWriters(c.before, c.user)
		if !slices.Equal(got, c.want) || len(got) != cap(got) {
			t.Errorf("JoinWriters(%q, %q): %q (cap %d), want %q", c.before, c.user, got, cap(got), c.want)
		}
	}
	if !slices.Equal(before, []string{"alice", "bob", "carol"}) {
		t.Errorf("the set handed in changed: %q", before)
	}
	if got := JoinWriters(before, ""); len(got) > 0 && &got[0] == &before[0] {
		t.Error("Zonewiki's write handed out the set it was given, not a copy")
	}
	if (Unversioned{}).Writer() != "" || (Unversioned{Writers: before}).Writer() != "carol" {
		t.Error("Writer: not the last of the writers")
	}
}

// A co-writer's trailer is git's Co-authored-by with the name and the
// address Zonewiki writes for it: what LogAsk.Author finds.
func TestCoWriterTrailerNamesTheAddress(t *testing.T) {
	if got := CoWriterTrailer("bob"); got != "Co-authored-by: bob <bob@zone>" {
		t.Errorf("bob's trailer: %q", got)
	}
}
