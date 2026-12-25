package content

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// x2Glob: the files of the wiki that match pattern (absolute, as
// filepath.Glob takes it), sorted as Glob sorts them: on git Glob's
// answer; on another store the rels its files hold that match.
func x2Glob(t *testing.T, cn *Content, pattern string) []string {
	t.Helper()
	if !storetest.KeptWhole() {
		got, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	rel := accesstest.Rel(cn.Access, pattern)
	var got []string
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		if ok, _ := path.Match(rel, e.Rel); ok {
			got = append(got, filepath.Join(cn.Cfg.Data, filepath.FromSlash(e.Rel)))
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

// x2Before: the message of the version before the last in the wiki's
// history (git's log of HEAD~1), its subject: x2Log's second line.
func x2Before(t *testing.T, cn *Content) string {
	t.Helper()
	lines := strings.Split(x2Log(t, cn), "\n")
	if len(lines) < 2 || lines[1] == "" {
		t.Fatal("no version before the last")
	}
	_, subject, _ := strings.Cut(lines[1], " ")
	return subject
}

// x2Log: the wiki's history as git log --format="%an %s" gives it, newest
// first, each version's author and subject on a line of its own, followed
// back by first parents from the last.
func x2Log(t *testing.T, cn *Content) string {
	t.Helper()
	if !storetest.KeptWhole() {
		return r5Git(t, cn, "log", "--format=%an %s").Stdout
	}
	var out strings.Builder
	for v := storage.Version(accesstest.Head(t, cn.Access)); v != ""; {
		c, err := cn.r5History().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		subject, _, _ := strings.Cut(c.Message, "\n")
		out.WriteString(c.Author + " " + subject + "\n")
		v = ""
		if len(c.Parents) > 0 {
			v = c.Parents[0]
		}
	}
	return out.String()
}
