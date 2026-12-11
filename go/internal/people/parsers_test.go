package people

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A member list's entry: a user, @group or a word, with a role (writes
// when none is said); what no entry can be is refused.
func TestParseSpaceEntry(t *testing.T) {
	t.Parallel()
	for word, want := range map[string]SpaceEntry{
		"bob":            {"bob", SpaceWrites},
		"Bob:Reads":      {"bob", SpaceReads},
		"bob:writes":     {"bob", SpaceWrites},
		"@dev:owns":      {"@dev", SpaceOwns},
		"@Dev":           {"@dev", SpaceWrites},
		"everyone:reads": {"everyone", SpaceReads},
		"everyone":       {"everyone", SpaceWrites},
		"admins:owns":    {"admins", SpaceOwns},
	} {
		if got, ok := ParseSpaceEntry(word); !ok || got != want {
			t.Errorf("ParseSpaceEntry(%q): %+v %v", word, got, ok)
		}
	}
	for _, word := range []string{"everyone:owns", "@everyone", "@admins", "@bad_name", "@", "bob:rules", "bob:", "no_one", "", "~alice",
		"bob:reads:owns"} {
		if got, ok := ParseSpaceEntry(word); ok {
			t.Errorf("ParseSpaceEntry(%q) taken: %+v", word, got)
		}
	}
	if (SpaceEntry{"bob", SpaceReads}).String() != "bob:reads" || SpaceRole(0).String() != "" {
		t.Error("an entry's words")
	}
}

// The groups and the users a value names: commas or spaces, a leading @,
// any case, each once, A–Z; the first word that is no name is refused,
// and with it the whole value.
func TestParseGroupsAndNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		value  string
		groups []string
		bad    string
	}{
		{"dev, @Ops hiring dev", []string{"dev", "hiring", "ops"}, ""},
		{"", nil, ""},
		{"dev, everyone", nil, "everyone"},
		{"@Everyone", nil, "@Everyone"},
		{"dev bad_name ops", nil, "bad_name"},
		{"-x", nil, "-x"},
	} {
		if groups, bad := ParseGroups(c.value); !slices.Equal(groups, c.groups) || bad != c.bad {
			t.Errorf("ParseGroups(%q): %v %q", c.value, groups, bad)
		}
	}
	for _, c := range []struct {
		value, bad string
		names      []string
	}{
		{"Bob, @alice bob", "", []string{"alice", "bob"}},
		{"alice, no_name", "no_name", nil},
		{"a--b", "a--b", nil},
		{"-x", "-x", nil},
	} {
		if names, bad := ParseNames(c.value); !slices.Equal(names, c.names) || bad != c.bad {
			t.Errorf("ParseNames(%q): %v %q", c.value, names, bad)
		}
	}
	if !NoGroupsName("@Everyone") || NoGroupsName("dev") {
		t.Error("NoGroupsName")
	}
	for _, name := range []string{"private", "main", "everyone", "admins", "shared"} {
		if !GroupNameKept(name) {
			t.Errorf("%s may be a group's name", name)
		}
	}
	if GroupNameKept("dev") {
		t.Error("dev is kept")
	}
	if why := GroupNameWhy("everyone").String(); !strings.Contains(why, "can't be a group's name") {
		t.Errorf("everyone: %q", why)
	}
	if why := GroupNameWhy("Bad_").String(); !strings.Contains(why, `"Bad_" isn't a group's name`) {
		t.Errorf("Bad_: %q", why)
	}
}

// A group's section is refused where it names no group, the name no group
// may have, or includes itself by whatever way; an owner of no user's name
// too (TestGroupOwners). What it was called before is kept.
func TestTheGroupSectionsAreRefused(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"[group everyone]\n":               "[group everyone]",
		"[group a]\nincludes = everyone\n": "[group a] includes",
		"[group a]\nincludes = Bad_\n":     "Bad_, which isn't a group's name",
		"[group a]\nwas = everyone\n":      "[group a] was",
		"[group a]\nwas = bad_x\n":         "bad_x, which isn't a group's name",
		"[group a]\nincludes = a\n":        "[group a] includes itself.",
		"[group a]\nincludes = b\n[group b]\nincludes = c\n[group c]\nincludes = a\n": "by way of b, c",
	} {
		f, err := ParseConfig(text)
		if err == nil {
			_, err = LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	s, err := LoadSettings(mustParseConfig(t, "[group a]\nincludes = b\nwas = old, older\nowners =\n[group b]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Was["a"], []string{"old", "older"}) || !slices.Equal(s.Includes["a"], []string{"b"}) || s.Owners["a"] != nil ||
		s.Was["b"] != nil {
		t.Errorf("was %v includes %v owners %v", s.Was, s.Includes, s.Owners)
	}
	for _, text := range []string{"nonsense = 1\n", "[user Bob]\n", "[user bob]\nfoo = 1\n", "[group Dev]\n"} {
		if _, err := ParseConfig(text); err == nil {
			t.Errorf("%q parses", text)
		}
	}
}

// The settings file read from disk: a missing file is none, one that
// can't be read or parsed an error.
func TestReadConfigFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if f, err := ReadConfigFile(filepath.Join(dir, "nosuch")); f != nil || err != nil {
		t.Errorf("a missing file: %v %v", f, err)
	}
	good, bad := filepath.Join(dir, "good"), filepath.Join(dir, "bad")
	if err := os.WriteFile(good, []byte("[user bob]\npassword = x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("nonsense = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := ReadConfigFile(good); err != nil || f == nil || len(f.Users) != 1 {
		t.Errorf("a good file: %v %v", f, err)
	}
	if f, err := ReadConfigFile(bad); err == nil || f != nil {
		t.Errorf("a bad file: %v", f)
	}
	if _, err := ReadConfigFile(dir); err == nil || !strings.Contains(err.Error(), ConfigName()) {
		t.Errorf("a folder: %v", err)
	}
}

// The settings' copies: with a space book or other users, the original
// untouched, both from the same file; settings read again are another
// file's.
func TestTheSettingsCopies(t *testing.T) {
	t.Parallel()
	text := "[user ann]\npassword = " + HashPassword("p") + "\nemail = Ann@Example.org\n"
	s, err := LoadSettings(mustParseConfig(t, text))
	if err != nil {
		t.Fatal(err)
	}
	other, _ := LoadSettings(mustParseConfig(t, text))
	book := LoadSpaceBook(t.TempDir(), nil)
	withBook := s.WithSpaceBook(book)
	withUsers := s.WithUsers(map[string]*User{"zed": {Name: "zed"}})
	if withBook.Spaces() != book || s.Spaces() != nil || withUsers.Users["zed"] == nil || s.Users["zed"] != nil || s.Users["ann"] == nil {
		t.Error("a copy changed the original, or isn't changed")
	}
	if !withBook.SameFile(s) || !withUsers.SameFile(s) || other.SameFile(s) {
		t.Error("SameFile")
	}
	f := mustParseConfig(t, text)
	if FileEmailOwner(f, " ANN@example.org", "") != "ann" || FileEmailOwner(f, "ann@example.org", "ann") != "" || FileEmailOwner(f, "bo@example.org", "") != "" {
		t.Error("FileEmailOwner")
	}
	if TokenKey(true) != "mcp-read-token" || TokenKey(false) != "mcp-token" {
		t.Error("TokenKey")
	}
}

// Where a page may load from: a host the setting names, with a port or
// not, or under a *. name; nothing else, and nothing without settings.
func TestLoadsFrom(t *testing.T) {
	t.Parallel()
	s := &Settings{External: []string{"*.example.org", "cdn.net"}}
	for _, host := range []string{"a.example.org", "A.Example.org:8080", "b.a.example.org", "cdn.net", "cdn.net:443"} {
		if !s.LoadsFrom(host) {
			t.Errorf("%s refused", host)
		}
	}
	for _, host := range []string{"example.org", "evil.net", "cdn.net.evil.org", "xexample.org", ""} {
		if s.LoadsFrom(host) {
			t.Errorf("%s taken", host)
		}
	}
	if !(&Settings{External: []string{"*"}}).LoadsFrom("any.host") || (*Settings)(nil).LoadsFrom("cdn.net") || (&Settings{}).LoadsFrom("cdn.net") {
		t.Error("everywhere, or no settings")
	}
}

// A password asked on the terminal: typed twice alike, long enough; any
// other answer is none, and says why.
func TestAskPassword(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in, want, says string
		ok             bool
	}{
		{"secret-pw\nsecret-pw\n", "secret-pw", "", true},
		{"secret-pw\r\nsecret-pw", "secret-pw", "", true},
		{"secret-pw\nother-pw\n", "", "differ", false},
		{"secret-pw\n", "", "differ", false},
		{"short\nshort\n", "", "at least 8", false},
		{"\n", "", "No password", false},
		{"", "", "No password", false},
	} {
		var out bytes.Buffer
		got, ok := AskPassword(strings.NewReader(c.in), &out)
		if got != c.want || ok != c.ok || !strings.Contains(out.String(), c.says) {
			t.Errorf("%q: %q %v, said %q", c.in, got, ok, out.String())
		}
	}
}
