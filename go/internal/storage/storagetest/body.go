// Land's contract for a Write's Body (B6.2b1a): called once per try, so
// a Landing handed in again after ErrBusy writes all its bytes again;
// bytes other than its Size refusing the Landing; a Body never with a
// text, a move or in a draft; and, for every write, a file never over a
// folder nor under a file.

package storagetest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// bodyOf: a Body writing text (from a reader of its own each call), the
// first call of it failing with ErrBusy after half its bytes where
// busyOnce; and how often it was called.
func bodyOf(text string, busyOnce bool) (func(io.Writer) error, *int) {
	calls := 0
	return func(w io.Writer) error {
		calls++
		if busyOnce && calls == 1 {
			if _, err := io.Copy(w, strings.NewReader(text[:len(text)/2])); err != nil {
				return err
			}
			return fmt.Errorf("the disk is slow: %w", storage.ErrBusy)
		}
		_, err := io.Copy(w, strings.NewReader(text))
		return err
	}, &calls
}

// bodyRead: the bytes of the file rel, "" with ok false where it isn't
// there.
func bodyRead(t *testing.T, ctx context.Context, st landPages, rel string) (string, bool) {
	t.Helper()
	f, err := st.(filesStore).Files().Open(ctx, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", false
	} else if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return filesReadAll(t, f), true
}

// bodyLarge: a text of filesLargeSize bytes, a database's chunks and a
// part of one.
func bodyLarge() string {
	var b strings.Builder
	for i := 0; b.Len() < filesLargeSize; i++ {
		b.WriteString(strings.Repeat(string(rune('a'+i%26)), 999))
	}
	return b.String()[:filesLargeSize]
}

// landBodyPerTry: a Landing whose Body answers ErrBusy once after half
// its bytes leaves nothing; handed in again, its Body is called again and
// the file holds all its bytes (a Body that read a used-up reader would
// write half, or nothing, and be refused for its Size).
func landBodyPerTry(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	for rel, text := range map[string]string{"main/_assets/small.png": "a small upload\n", "main/_assets/large.bin": bodyLarge()} {
		body, calls := bodyOf(text, true)
		l := storage.Landing{User: "alice", Message: "Upload", Writes: []storage.Write{{Rel: rel, Body: body, Size: int64(len(text))}},
			Expect: []storage.Expect{{Rel: rel}}}
		if d, err := st.Land(ctx, l); !errors.Is(err, storage.ErrBusy) || len(d.Written) != 0 {
			t.Fatalf("%s, the first try: %+v, %v; want ErrBusy", rel, d, err)
		}
		if got, there := bodyRead(t, ctx, st, rel); there {
			t.Fatalf("%s after the busy try: %d bytes there", rel, len(got))
		}
		d, err := st.Land(ctx, l)
		if err != nil || len(d.Written) != 1 || d.At[rel].IsZero() || *calls != 2 {
			t.Fatalf("%s, handed in again: %+v, %v, Body called %d times; want landed, called twice", rel, d, err, *calls)
		}
		if got, _ := bodyRead(t, ctx, st, rel); got != text {
			t.Errorf("%s holds %d bytes, want %d", rel, len(got), len(text))
		}
	}
	if n := len(h.calls()); n != 2 {
		t.Errorf("%d versions, want 2", n)
	}
}

// landBodySize: a Body writing fewer or more bytes than its Size refuses
// the Landing (ErrBodySize): the file it was to replace as it was,
// another write of the Landing not placed, no version.
func landBodySize(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	old := "the old bytes"
	if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/_assets/f.png", Text: Text(old)}}}); err != nil {
		t.Fatal(err)
	}
	versions := len(h.calls())
	was := landTexts(t, ctx, st)
	for _, text := range []string{"new", strings.Repeat("n", filesLargeSize)} {
		for _, size := range []int64{int64(len(text)) + 1, int64(len(text)) - 1} {
			body, _ := bodyOf(text, false)
			d, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/notes/new.md", Text: Text("x")}, {Rel: "main/_assets/f.png", Body: body, Size: size}}})
			if !errors.Is(err, storage.ErrBodySize) || len(d.Written) != 0 {
				t.Errorf("%d bytes as %d: %+v, %v; want ErrBodySize", len(text), size, d, err)
			}
		}
	}
	if got, _ := bodyRead(t, ctx, st, "main/_assets/f.png"); got != old {
		t.Errorf("main/_assets/f.png holds %q, want %q", got, old)
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) || len(h.calls()) != versions {
		t.Errorf("pages %q, %d versions; want %q, %d", now, len(h.calls()), was, versions)
	}
}

// landBodyRefused: a Body with a text, in a move, of a negative Size, or
// in a draft refuses the Landing before it is called.
func landBodyRefused(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	body, calls := bodyOf("x", false)
	for name, l := range map[string]storage.Landing{
		"with a text":     {Writes: []storage.Write{{Rel: "main/_assets/a.png", Text: Text("x"), Body: body, Size: 1}}},
		"in a move":       {Writes: []storage.Write{{Rel: "main/notes/c.md", From: "main/notes/a.md", Body: body, Size: 1}}},
		"a negative size": {Writes: []storage.Write{{Rel: "main/_assets/a.png", Body: body, Size: -1}}},
		"in a draft":      {Draft: true, User: "alice", Writes: []storage.Write{{Rel: "main/notes/c.md", Body: body, Size: 1}}},
		// a Size with its Body nil by mistake: never a removal
		"a size with none": {Writes: []storage.Write{{Rel: "main/notes/a.md", Size: 3}}},
	} {
		if d, err := st.Land(ctx, l); err == nil || len(d.Written) != 0 {
			t.Errorf("a body %s: %+v, %v; want refused", name, d, err)
		}
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) || *calls != 0 || len(h.calls()) != 0 {
		t.Errorf("pages %q, Body called %d times, %d versions; want as they were", now, *calls, len(h.calls()))
	}
}

// landFileClash: a file is never put over a folder holding something
// (fs.ErrExist, "is a folder"), nor under a file (ErrBadName, "leads
// through a file"; in one Landing too, in either order, a removal of the
// file with it too): the Landing refused, nothing written.
func landFileClash(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/notes/f", Text: Text("a file")}}}); err != nil {
		t.Fatal(err)
	}
	was, versions := landTexts(t, ctx, st), len(h.calls())
	body, _ := bodyOf("x", false)
	const folder, through = `"main/notes" is a folder`, `"main/notes/f/g.md" leads through a file`
	for name, c := range map[string]struct {
		ws    []storage.Write
		class error
		words string
	}{
		"a text over a folder":           {[]storage.Write{{Rel: "main/notes", Text: Text("x")}}, fs.ErrExist, folder},
		"a body over a folder":           {[]storage.Write{{Rel: "main/notes", Body: body, Size: 1}}, fs.ErrExist, folder},
		"a move onto a folder":           {[]storage.Write{{Rel: "main/notes", From: "main/index.md"}}, fs.ErrExist, folder},
		"a text under a file":            {[]storage.Write{{Rel: "main/notes/f/g.md", Text: Text("x")}}, storage.ErrBadName, through},
		"a body under a file":            {[]storage.Write{{Rel: "main/notes/f/g.png", Body: body, Size: 1}}, storage.ErrBadName, "leads through a file"},
		"a move under a file":            {[]storage.Write{{Rel: "main/notes/f/g.md", From: "main/index.md"}}, storage.ErrBadName, through},
		"a file, then one under it":      {[]storage.Write{{Rel: "main/notes/h", Text: Text("x")}, {Rel: "main/notes/h/i.md", Text: Text("x")}}, storage.ErrBadName, `"main/notes/h/i.md" leads through a file`},
		"a file, then one over its fold": {[]storage.Write{{Rel: "main/notes/h/i.md", Text: Text("x")}, {Rel: "main/notes/h", Text: Text("x")}}, storage.ErrBadName, `"main/notes/h/i.md" leads through a file`},
		"a removal, then one under it":   {[]storage.Write{{Rel: "main/notes/f"}, {Rel: "main/notes/f/g.md", Text: Text("x")}}, storage.ErrBadName, through},
		"one under a removal, then it":   {[]storage.Write{{Rel: "main/notes/f/g.md", Text: Text("x")}, {Rel: "main/notes/f"}}, storage.ErrBadName, through},
	} {
		d, err := st.Land(ctx, storage.Landing{Writes: c.ws})
		if !errors.Is(err, c.class) || !strings.Contains(fmt.Sprint(err), c.words) || len(d.Written) != 0 {
			t.Errorf("%s: %+v, %v; want refused as %v, saying %s", name, d, err, c.class, c.words)
		}
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) || len(h.calls()) != versions {
		t.Errorf("pages %q, %d versions; want %q, %d", now, len(h.calls()), was, versions)
	}
	if got, _ := bodyRead(t, ctx, st, "main/notes/f"); got != "a file" {
		t.Errorf("main/notes/f holds %q", got)
	}
	for _, rel := range []string{"main/notes/h", "main/notes/h/i.md"} {
		if _, there := bodyRead(t, ctx, st, rel); there {
			t.Errorf("%s is there", rel)
		}
	}
}

// landBodyMayFail: a MayFail write whose Body fails (bytes other than
// its Size, or its own error) fails alone, in Landed.Failed, nothing of
// it placed, and the rest of the Landing lands.
func landBodyMayFail(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	broken := errors.New("the source is gone")
	for i, text := range []string{"short", strings.Repeat("n", filesLargeSize)} {
		body, _ := bodyOf(text, false)
		fails := func(w io.Writer) error {
			if _, err := io.WriteString(w, text[:2]); err != nil {
				return err
			}
			return broken
		}
		for name, c := range map[string]struct {
			w    storage.Write
			want error
		}{
			"of another size": {storage.Write{Body: body, Size: int64(len(text)) - 1}, storage.ErrBodySize},
			"failing":         {storage.Write{Body: fails, Size: int64(len(text))}, broken},
		} {
			rel, page := fmt.Sprintf("main/_assets/m%d.bin", i), fmt.Sprintf("main/notes/new%d.md", i)
			c.w.Rel, c.w.MayFail = rel, true
			d, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: page, Text: Text("x")}, c.w}})
			if err != nil || len(d.Failed) != 1 || d.Failed[0].Rel != rel || !errors.Is(d.Failed[0].Err, c.want) || !slices.Equal(d.Written, []string{page}) {
				t.Errorf("%d bytes, a body %s: %+v, %v; want %s failed (%v), %s written", len(text), name, d, err, rel, c.want, page)
			}
			if _, there := bodyRead(t, ctx, st, rel); there {
				t.Errorf("%d bytes, a body %s: %s placed", len(text), name, rel)
			}
			if got, _ := bodyRead(t, ctx, st, page); got != "x" {
				t.Errorf("%d bytes, a body %s: %s holds %q", len(text), name, page, got)
			}
			if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: page}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}
