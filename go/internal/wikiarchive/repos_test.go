package wikiarchive

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// reposTree: a folder with the given files, for Write.
func reposTree(t *testing.T, names map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range names {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// reposList: an archive's list file, as an entry.
func reposList(body string) entry { return entry{name: "wiki/.zone/archive.json", body: body} }

// An archive of two repositories, the top's and one in spaces/dev, reads
// back with both histories and the users' files of each, and its list in
// order: the format holds N repositories, though an import takes one today.
func TestReposTwoReadBack(t *testing.T) {
	src := reposTree(t, map[string]string{
		".git/HEAD":                 "ref: refs/heads/main\n",
		".git/objects/ab/cdef":      "top",
		".zone/watch/alice.json":    `{"watch":{"a":1}}`,
		"index.md":                  "# Home\n",
		"dev/.git/HEAD":             "ref: refs/heads/main\n",
		"dev/.git/objects/12/3456":  "dev",
		"dev/.git/config":           "[core]\n",
		"dev/.zone/seen/alice.json": `{}`,
		"dev/.zone/secret_key":      "never read",
		"dev/idea.md":               "# Idea\n",
		"docs/.zone/watch/a.json":   "{}",
	})
	var buf bytes.Buffer
	if err := Write(&buf, src, []string{"", "dev"}, 3, false); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	found, err := Read(bytes.NewReader(buf.Bytes()), dest, 0)
	if err != nil {
		t.Fatal(err)
	}
	if found.Format != Format || !slices.Equal(found.Repos, []string{"", "dev"}) {
		t.Errorf("found = %+v", found)
	}
	got := files(t, dest)
	for _, name := range []string{"wiki/.git/HEAD", "wiki/.git/objects/ab/cdef", "wiki/.zone/watch/alice.json",
		"wiki/dev/.git/HEAD", "wiki/dev/.git/objects/12/3456", "wiki/dev/.zone/seen/alice.json", "wiki/.zone/archive.json"} {
		if _, ok := got[name]; !ok {
			t.Errorf("%s not read", name)
		}
	}
	if len(got) != 7 {
		t.Errorf("read %v", got)
	}
}

// An archive of format 1 (no list: one repository at wiki/) reads as
// before, with the users' files beside it; a work tree's folder that holds
// what looks like a user's file (docs/.zone/watch/) is no repository, and
// is passed by.
func TestReposFormat1Reads(t *testing.T) {
	entries := append(repo(), entry{name: "wiki/.zone/watch/alice.json", body: "{}"}, entry{name: "wiki/dev/idea.md", body: "# Idea\n"},
		entry{name: "wiki/docs/.zone/watch/a.json", body: "{}"})
	dest := t.TempDir()
	found, err := Read(bytes.NewReader(archive(t, entries...)), dest, 0)
	if err != nil {
		t.Fatal(err)
	}
	if found.Format != 1 || !slices.Equal(found.Repos, []string{""}) {
		t.Errorf("found = %+v", found)
	}
	if got := files(t, dest); len(got) != 4 || got["wiki/.zone/watch/alice.json"] != "{}" {
		t.Errorf("read %v", got)
	}
}

// A list that can't be read, names no repository or one that isn't in the
// archive, or leaves out one that is, refuses the archive.
func TestReposBadListRefused(t *testing.T) {
	dev := []entry{{name: "wiki/dev/.git/HEAD", body: "ref: refs/heads/main\n"}, {name: "wiki/dev/.git/objects/12/34", body: "x"}}
	with := func(more ...entry) []entry { return append(repo(), more...) }
	for name, c := range map[string]struct {
		entries []entry
		want    string
	}{
		"not JSON":                          {with(reposList("format = 2\n")), "can't be read"},
		"no list in it":                     {with(reposList(`{"format":2}`)), "names no repository"},
		"an empty list":                     {with(reposList(`{"format":2,"repos":[]}`)), "names no repository"},
		"a newer format":                    {with(reposList(`{"format":4,"wiki_format":3,"repos":[{"folder":""}]}`)), "newer Zonewiki"},
		"format 3 without the wiki's":       {with(reposList(`{"format":3,"repos":[{"folder":""}]}`)), "doesn't say the format of the wiki's files"},
		"format 2 with the wiki's":          {with(reposList(`{"format":2,"wiki_format":3,"repos":[{"folder":""}]}`)), "which one of format 2 doesn't"},
		"the wiki's format below 0":         {with(reposList(`{"format":3,"wiki_format":-1,"repos":[{"folder":""}]}`)), "which none is"},
		"the wiki's format not a number":    {with(reposList(`{"format":3,"wiki_format":"4","repos":[{"folder":""}]}`)), "can't be read"},
		"the wiki's format twice":           {with(reposList(`{"format":3,"wiki_format":3,"wiki_format":5,"repos":[{"folder":""}]}`)), `the key "wiki_format" twice`},
		"unnamed beside format 3":           {with(reposList(`{"format":3,"wiki_format":3,"unnamed":true,"repos":[{"folder":""}]}`)), "says the wiki is unnamed"},
		"unnamed beside a newer format":     {with(reposList(`{"format":3,"wiki_format":5,"unnamed":true,"repos":[{"folder":""}]}`)), "says the wiki is unnamed"},
		"unnamed in a list of format 2":     {with(reposList(`{"format":2,"unnamed":true,"repos":[{"folder":""}]}`)), "says the wiki is unnamed"},
		"unnamed as a word":                 {with(reposList(`{"format":3,"wiki_format":4,"unnamed":"yes","repos":[{"folder":""}]}`)), "can't be read"},
		"unnamed in capitals":               {with(reposList(`{"format":3,"wiki_format":4,"Unnamed":true,"repos":[{"folder":""}]}`)), `the key "Unnamed"`},
		"unnamed twice":                     {with(reposList(`{"format":3,"wiki_format":4,"unnamed":true,"unnamed":false,"repos":[{"folder":""}]}`)), `the key "unnamed" twice`},
		"format 1, which has none":          {with(reposList(`{"format":1,"repos":[{"folder":""}]}`)), "format 1, which has no list"},
		"a key in capitals":                 {with(reposList(`{"FORMAT":2,"repos":[{"folder":""}]}`)), `the key "FORMAT"`},
		"a folder's key in capitals":        {with(reposList(`{"format":2,"repos":[{"Folder":""}]}`)), `the key "Folder"`},
		"a key twice":                       {with(reposList(`{"format":2,"repos":[{"folder":""}],"repos":[]}`)), `the key "repos" twice`},
		"no format":                         {with(reposList(`{"repos":[{"folder":""}]}`)), "unknown format (0)"},
		"a field it doesn't know":           {with(reposList(`{"format":2,"repos":[{"folder":"","url":"x"}]}`)), "can't be read"},
		"two lists in one":                  {with(reposList(`{"format":2,"repos":[{"folder":""}]}{}`)), "more than one JSON value"},
		"a folder leading out":              {with(reposList(`{"format":2,"repos":[{"folder":"../x"}]}`)), "no repository may have"},
		"a hidden folder":                   {with(reposList(`{"format":2,"repos":[{"folder":""},{"folder":".zone"}]}`)), "no repository may have"},
		"a folder too long":                 {with(reposList(`{"format":2,"repos":[{"folder":"` + strings.Repeat("a", 501) + `"}]}`)), "no repository may have"},
		"a control character in a folder":   {with(reposList(`{"format":2,"repos":[{"folder":"a\u0007b"}]}`)), "no repository may have"},
		"a cut-off list":                    {with(reposList(`{"format":2,"repos":[{"folder":""}`)), "can't be read"},
		"a folder twice":                    {with(reposList(`{"format":2,"repos":[{"folder":""},{"folder":""}]}`)), "twice"},
		"a listed one not in it":            {with(reposList(`{"format":2,"repos":[{"folder":""},{"folder":"dev"}]}`)), "no git repository in it (wiki/dev/.git)"},
		"one in it not listed":              {with(append(dev, reposList(`{"format":2,"repos":[{"folder":""}]}`))...), "doesn't name"},
		"format 1 with a second":            {with(dev...), "doesn't name"},
		"a user's file, no history, listed": {with(reposList(`{"format":2,"repos":[{"folder":""},{"folder":"x"}]}`), entry{name: "wiki/x/.zone/watch/a.json", body: "{}"}), "no git repository in it (wiki/x/.git)"},
		"the top not in it":                 {append(dev, reposList(`{"format":2,"repos":[{"folder":"dev"}]}`), entry{name: "wiki/.git/HEAD", body: "x"}), "doesn't name"},
		"the list as a folder":              {with(entry{name: "wiki/.zone/archive.json/", kind: tar.TypeDir}), "is a folder"},
		"the list as a link":                {with(entry{name: "wiki/.zone/archive.json", kind: tar.TypeSymlink, link: "/etc/passwd"}), "a link or a device"},
		"the list past its size":            {with(reposList(strings.Repeat(" ", ListMax+1))), ErrTooBig.Error()},
	} {
		dir := t.TempDir()
		_, err := Read(bytes.NewReader(archive(t, c.entries...)), dir, 0)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one with %q", name, err, c.want)
		}
	}
}

// Write refuses a list a reader would: none, a folder twice, a folder no
// repository may have.
func TestReposWriteRefusesABadList(t *testing.T) {
	src := reposTree(t, map[string]string{".git/HEAD": "x"})
	for _, repos := range [][]string{nil, {"", ""}, {"../x"}, {"", ".git"}} {
		if err := Write(&bytes.Buffer{}, src, repos, 3, false); err == nil {
			t.Errorf("%q written", repos)
		}
	}
}

// The archive says whether the wiki is not named yet, and only where it
// isn't: a list without the key, or saying false, is a named wiki's.
// Write refuses the word beside a format that never has it.
func TestArchiveCarriesUnnamed(t *testing.T) {
	src := reposTree(t, map[string]string{"main/.git/HEAD": "ref: refs/heads/main\n", "main/.git/objects/ab/cdef": "x"})
	for _, unnamed := range []bool{true, false} {
		var buf bytes.Buffer
		if err := Write(&buf, src, []string{"main"}, 4, unnamed); err != nil {
			t.Fatal(err)
		}
		dest := t.TempDir()
		found, err := Read(bytes.NewReader(buf.Bytes()), dest, 0)
		if err != nil || found.Unnamed != unnamed || found.WikiFormat != 4 {
			t.Errorf("written %v: found = %+v, %v", unnamed, found, err)
		}
		if list := files(t, dest)["wiki/.zone/"+ListName]; strings.Contains(list, "unnamed") != unnamed {
			t.Errorf("written %v: the list %s", unnamed, list)
		}
	}
	list := reposList(`{"format":3,"wiki_format":4,"unnamed":false,"repos":[{"folder":""}]}`)
	if found, err := Read(bytes.NewReader(archive(t, append(repo(), list)...)), t.TempDir(), 0); err != nil || found.Unnamed {
		t.Errorf("saying false: found = %+v, %v", found, err)
	}
	if err := Write(&bytes.Buffer{}, src, []string{"main"}, 3, true); err == nil {
		t.Error("unnamed written beside format 3")
	}
}

// The archive carries the format of the wiki's files in its list (format
// 3), 0 for a folder without a format file too, and reads it back; one of
// format 2 doesn't say it. A newer reader's number is the importer's to
// judge, not Read's.
func TestArchiveCarriesFormat(t *testing.T) {
	src := reposTree(t, map[string]string{".git/HEAD": "ref: refs/heads/main\n", ".git/objects/ab/cdef": "top"})
	for _, n := range []int{0, 3, 4, 99} {
		var buf bytes.Buffer
		if err := Write(&buf, src, []string{""}, n, false); err != nil {
			t.Fatal(err)
		}
		found, err := Read(bytes.NewReader(buf.Bytes()), t.TempDir(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if found.Format != 3 || !found.HasWikiFormat || found.WikiFormat != n {
			t.Errorf("written with %d: found = %+v", n, found)
		}
	}
	if err := Write(&bytes.Buffer{}, src, []string{""}, -1, false); err == nil {
		t.Error("format -1 written")
	}
	found, err := Read(bytes.NewReader(archive(t, append(repo(), reposList(`{"format":2,"repos":[{"folder":""}]}`))...)), t.TempDir(), 0)
	if err != nil || found.Format != 2 || found.HasWikiFormat || found.WikiFormat != 0 {
		t.Errorf("format 2: found = %+v, err %v", found, err)
	}
}

// In an archive of a wiki kept in a store per space, whose top is no
// repository, the users' files at the top's .zone/ are read, where
// Zonewiki keeps them; one in a work tree's folder is not.
func TestArchiveKeepsTopUserFilesPerSpace(t *testing.T) {
	src := reposTree(t, map[string]string{
		"main/.git/HEAD":               "ref: refs/heads/main\n",
		"main/.git/objects/ab/cd":      "main",
		"dev/.git/HEAD":                "ref: refs/heads/main\n",
		"dev/.git/objects/12/34":       "dev",
		".zone/watch/alice.json":       `{"watch":{"dev/a":1}}`,
		".zone/seen/alice.json":        `{}`,
		"main/docs/.zone/watch/a.json": "{}",
	})
	var buf bytes.Buffer
	if err := Write(&buf, src, []string{"main", "dev"}, 4, false); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := Read(bytes.NewReader(buf.Bytes()), dest, 0); err != nil {
		t.Fatal(err)
	}
	got := files(t, dest)
	if got["wiki/.zone/watch/alice.json"] != `{"watch":{"dev/a":1}}` || got["wiki/.zone/seen/alice.json"] != "{}" {
		t.Errorf("the top's users' files not read: %v", got)
	}
	if _, ok := got["wiki/main/docs/.zone/watch/a.json"]; ok {
		t.Errorf("a work tree's file read: %v", got)
	}
}
