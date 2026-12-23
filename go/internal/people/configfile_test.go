package people

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/settingsfile"
)

func TestLoadSettingsFromFile(t *testing.T) {
	t.Parallel()
	hash := HashPassword("pw")
	tok := HashToken("tok")
	load := func(text string) (*Settings, error) {
		t.Helper()
		f, err := ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		return LoadSettings(f)
	}
	s, err := load("locale = de-AT\ndate-format = ISO\nhosts = Wiki.Example.org:443, nas.local\nbase-url = http://x/\n" +
		"noshare = #People, personal/\nquery-log = yes\ngit-remote = r\nsemantic-min-score = 0.3\n[user alice]\n" +
		"password = " + hash + "\nmcp-token = " + tok + "\n[user bob]\npassword = " + hash + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if s.Locale != "de-AT" || s.DateFormat != "iso" || !s.Hosts["wiki.example.org"] || !s.Hosts["nas.local"] ||
		s.BaseURL != "http://x" || !s.NoshareTags["people"] || s.NoshareFolder[0] != "personal/" || !s.QueryLog ||
		s.GitRemote != "r" || *s.SemanticMinScore != 0.3 || len(s.Users) != 2 || s.Users["alice"].MCPToken != tok ||
		!s.AuthOn() {
		t.Errorf("%+v", s)
	}
	// Not set: the defaults.
	if s, err := load(""); err != nil || !s.NoshareTags["noshare"] || s.AuthOn() || s.SemanticMinScore != nil ||
		s.Users != nil {
		t.Errorf("defaults: %v %+v", err, s)
	}
	// noshare empty: nothing hidden.
	if s, err := load("noshare =\n"); err != nil || len(s.NoshareTags)+len(s.NoshareFolder) != 0 {
		t.Errorf("empty noshare: %v %+v", err, s)
	}
	// The password is a hash, checked at sign-in (checkLogin).
	if s, err := load("password = " + hash + "\n"); err != nil || s.PasswordHash != hash || !s.AuthOn() {
		t.Errorf("password: %v %+v", err, s)
	}
	for text, want := range map[string]string{
		"password = " + hash + "\n[user a]\npassword = " + hash:                            "line 1: password is the wiki's, but there are users",
		"mcp-token = " + tok + "\n[user a]\npassword = " + hash:                            "line 1: mcp-token is the wiki's, but there are users",
		"[user a]\npassword = " + hash + "\nmcp-token = tok":                               "line 3: a's mcp-token isn't a token's hash",
		"[user a]\npassword = " + hash + "\nmcp-token = sha256:" + strings.Repeat("A", 64): "line 3: a's mcp-token isn't a token's hash",
		"password = pw":                 ".zone/config line 1: password = … isn't a password hash",
		"locale = de_AT":                ".zone/config line 1: locale = de_AT isn't a locale",
		"\ndate-format = us":            ".zone/config line 2: date-format = us isn't known",
		"query-log = sometimes":         ".zone/config line 1: query-log = sometimes isn't yes or no",
		"semantic-min-score = lots":     "line 1: semantic-min-score = lots isn't a similarity",
		"mcp-oauth = off":               ".zone/config line 1: mcp-oauth = off isn't yes or no",
		"timezone = Mars/Olympus":       ".zone/config line 1: timezone = Mars/Olympus isn't a timezone. Use a name like Europe/Vienna",
		"external-content = X.org/Path": ".zone/config line 1: external-content = x.org/path isn't a host pages may load from",
		// Of several wrong keys, the one read first is told, wherever it is in the file.
		"locale = de_AT\npassword = pw": ".zone/config line 2: password = … isn't a password hash",
		"[user a]\nmcp-token = " + tok:  "line 1: [user a] has no password",
		"[user a]\npassword = x":        "line 2: a's password isn't a password hash",
		"[user a]\npassword = " + hash + "\nmcp-token = " + tok + "\n[user b]\npassword = " + hash + "\nmcp-token = " + tok: "line 6: b's mcp-token is a's too",
		// The token that only reads: a hash, never beside users at the top, and no other token's value.
		"mcp-read-token = " + tok + "\n[user a]\npassword = " + hash:                                                             "line 1: mcp-read-token is the wiki's, but there are users",
		"[user a]\npassword = " + hash + "\nmcp-read-token = tok":                                                                "line 3: a's mcp-read-token isn't a token's hash",
		"[user a]\npassword = " + hash + "\nmcp-token = " + tok + "\nmcp-read-token = " + tok:                                    "line 4: a's mcp-read-token is a token of a's too",
		"[user a]\npassword = " + hash + "\nmcp-read-token = " + tok + "\n[user b]\npassword = " + hash + "\nmcp-token = " + tok: "line 6: b's mcp-token is a's too",
	} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	// The wiki's old token lines, without users: known settings nothing
	// reads, whatever their value; naming takes them out.
	for _, text := range []string{"mcp-token = tok", "mcp-read-token = tok", "mcp-token = " + tok + "\nmcp-read-token = " + tok} {
		if s, err := load(text); err != nil || s.Users != nil || s.AuthOn() {
			t.Errorf("%q: %v %+v", text, err, s)
		}
	}
	if _, err := load("password = pw"); err == nil || strings.Contains(err.Error(), "= pw") {
		t.Error("the error shows the password")
	}
	// A broken wiki password: user add refuses the file as it is, so the
	// line goes only with the wiki stopped, and it is named before it
	// starts again (a start in between leaves the naming to the first
	// visitor).
	if _, err := load("password = pw"); err == nil ||
		!strings.Contains(err.Error(), "stop the wiki, remove the line and name it before it starts again: zonewiki user add NAME") ||
		strings.Contains(err.Error(), "Remove the line, then") {
		t.Errorf("a broken wiki password: %v", err)
	}
}

// TestEveryKeyHasAParser: each key outside a section (ConfigKeys) has one
// parser in settingParsers, and each parser is of such a key: a key added to
// the file without its reading, or read twice, fails here.
func TestEveryKeyHasAParser(t *testing.T) {
	t.Parallel()
	parsers := map[string]int{}
	for _, p := range settingParsers {
		parsers[p.Key]++
		if !KnownKey(p.Key) {
			t.Errorf("%s has a parser but isn't in ConfigKeys", p.Key)
		}
	}
	for _, key := range ConfigKeys {
		if parsers[key] != 1 {
			t.Errorf("%s has %d parsers, want 1", key, parsers[key])
		}
	}
}

// notice: a line every page shows; one line, trimmed, at most noticeMax
// characters (not bytes), and a change of it named so.
func TestTheNotice(t *testing.T) {
	t.Parallel()
	s, err := LoadSettings(mustParseConfig(t, "notice =   Put back at every full hour  \n"))
	if err != nil || s.Notice != "Put back at every full hour" {
		t.Fatalf("%q, %v", s.Notice, err)
	}
	none, _ := LoadSettings(mustParseConfig(t, ""))
	if none.Notice != "" {
		t.Errorf("none: %q", none.Notice)
	}
	if got := SettingsChange(none, s); got != "Change settings: notice" {
		t.Errorf("change: %q", got)
	}
	long := strings.Repeat("ä", noticeMax)
	if s, err := LoadSettings(mustParseConfig(t, "notice = "+long+"\n")); err != nil || s.Notice != long {
		t.Errorf("%d characters, more bytes: %v", noticeMax, err)
	}
	_, err = LoadSettings(mustParseConfig(t, "\nnotice = "+long+"x\n"))
	if err == nil || !strings.Contains(err.Error(), "line 2: notice = … is 201 characters: a notice is one line of at most 200") {
		t.Errorf("too long: %v", err)
	}
}

// imprint, privacy: an http(s) address or a path in the wiki, trimmed;
// anything else is an error that names the line, and a change is named.
func TestTheLegalLinks(t *testing.T) {
	t.Parallel()
	s, err := LoadSettings(mustParseConfig(t, "imprint =  https://example.org/imprint.html \nprivacy = /page/privacy\n"))
	if err != nil || s.Imprint != "https://example.org/imprint.html" || s.Privacy != "/page/privacy" {
		t.Fatalf("%q, %q, %v", s.Imprint, s.Privacy, err)
	}
	none, _ := LoadSettings(mustParseConfig(t, ""))
	if none.Imprint != "" || none.Privacy != "" {
		t.Errorf("none: %q, %q", none.Imprint, none.Privacy)
	}
	if got := SettingsChange(none, s); got != "Change settings: imprint, privacy" {
		t.Errorf("change: %q", got)
	}
	for _, bad := range []string{"javascript:alert(1)", "//example.org/imprint", "example.org/imprint",
		"mailto:a@example.org", "https://", "https://user:pw@example.org/", "https://example.org/a b",
		"/page/a\\b", "https://example.org/" + strings.Repeat("a", 500)} {
		for _, key := range []string{"imprint", "privacy"} {
			_, err := LoadSettings(mustParseConfig(t, "\n"+key+" = "+bad+"\n"))
			if err == nil || !strings.Contains(err.Error(), "line 2: "+key+" = ") || !strings.Contains(err.Error(), "isn't a link") {
				t.Errorf("%s = %s: %v", key, bad, err)
			}
		}
	}
	for _, key := range []string{"imprint", "privacy"} {
		if !slices.Contains(HostKeys, key) {
			t.Errorf("%s is the host's: an import leaves it out", key)
		}
	}
}

func TestTokenHashes(t *testing.T) {
	t.Parallel()
	kept := HashToken("secret")
	if !isTokenHash(kept) || isTokenHash("secret") || isTokenHash("sha256:abc") {
		t.Error("isTokenHash")
	}
	if !TokenMatches("secret", kept) || TokenMatches("Secret", kept) || TokenMatches(kept, kept) ||
		!TokenMatches("plain", "plain") || TokenMatches("", "") || TokenMatches("x", "") {
		t.Error("TokenMatches")
	}
}

func TestSettingsChange(t *testing.T) {
	t.Parallel()
	u := func(name, pw, tok string) *User { return &User{Name: name, PasswordHash: pw, MCPToken: tok} }
	old := &Settings{Locale: "de", Users: map[string]*User{"alice": u("alice", "a", ""), "bob": u("bob", "b", "t")}}
	now := &Settings{Locale: "en", Hosts: map[string]bool{"x": true},
		Users: map[string]*User{"alice": u("alice", "a2", ""), "bob": u("bob", "b", "t2"), "carol": u("carol", "c", "")}}
	want := "Change settings: alice's password, bob's MCP token, add user carol, hosts, locale"
	if got := SettingsChange(old, now); got != want {
		t.Errorf("%q", got)
	}
	if got := SettingsChange(now, &Settings{Locale: "en", Hosts: map[string]bool{"x": true}}); got !=
		"Change settings: remove user alice, remove user bob, remove user carol" {
		t.Errorf("%q", got)
	}
	if got := SettingsChange(old, old); got != "Change settings" {
		t.Errorf("%q", got)
	}
}

// listed-spaces is on unless set to no; a value that is neither is the
// file's error, and leaves it off.
func TestListedSpacesSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": true, "listed-spaces = yes\n": true, "listed-spaces = no\n": false,
		"listed-spaces = 0\n": false, "listed-spaces =\n": true} {
		f, err := ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(f)
		if err != nil || s.ListedSpaces != want {
			t.Errorf("%q: %v, %v", text, s.ListedSpaces, err)
		}
	}
	f, _ := ParseConfig("listed-spaces = sometimes\n")
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "listed-spaces = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
	if (&Settings{}).ListedSpaces {
		t.Error("settings not read list spaces")
	}
}

// editor: unset or markdown is the markdown editor (""), visual the
// visual one; any other value is the file's error, told with its line,
// and never opens the visual editor.
func TestEditorSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{"": "", "editor = visual\n": EditorVisual, "editor = Visual\n": EditorVisual,
		"editor = markdown\n": "", "editor =\n": ""} {
		s, err := LoadSettings(mustParseConfig(t, text))
		if err != nil || s.Editor != want {
			t.Errorf("%q: %q, %v", text, s.Editor, err)
		}
	}
	if _, err := LoadSettings(mustParseConfig(t, "\neditor = wysiwyg\n")); err == nil ||
		!strings.Contains(err.Error(), ".zone/config line 2: editor = wysiwyg isn't an editor") {
		t.Errorf("wysiwyg: %v", err)
	}
	for v, want := range map[string]string{"visual": EditorVisual, "markdown": EditorMarkdown, "": "", "Visual": "", "<b>": ""} {
		if got := EditorChoice(v); got != want {
			t.Errorf("EditorChoice(%q): %q, want %q", v, got, want)
		}
	}
	none, _ := LoadSettings(mustParseConfig(t, ""))
	visual, _ := LoadSettings(mustParseConfig(t, "editor = visual\n"))
	if got := SettingsChange(none, visual); got != "Change settings: editor" {
		t.Errorf("change: %q", got)
	}
}

func TestOAuthLogSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": false, "oauth-log = yes\n": true, "oauth-log = no\n": false, "oauth-log = 1\n": true} {
		f, err := ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(f)
		if err != nil || s.OAuthLog != want {
			t.Errorf("%q: %v, %v", text, s.OAuthLog, err)
		}
	}
	f, _ := ParseConfig("oauth-log = sometimes\n")
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 1: oauth-log = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
	on, _ := ParseConfig("oauth-log = yes\n")
	off, _ := ParseConfig("")
	a, _ := LoadSettings(off)
	b, _ := LoadSettings(on)
	if got := SettingsChange(a, b); got != "Change settings: oauth-log" {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(HostKeys, "oauth-log") {
		t.Error("oauth-log is the host's: an import leaves it out")
	}
}

func TestSizeSettings(t *testing.T) {
	t.Parallel()
	load := func(text string) (*Settings, error) {
		t.Helper()
		f, err := ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		return LoadSettings(f)
	}
	s, err := load("upload-max = 25MB\nstorage-max = 5GB\n")
	if err != nil || s.UploadMax != 25<<20 || s.UploadLimit() != 25<<20 || s.StorageMax != 5<<30 {
		t.Fatalf("%v %+v", err, s)
	}
	// Not set, or empty: 100 MB uploads, no limit on the wiki.
	for _, text := range []string{"", "upload-max =\nstorage-max =\n"} {
		if s, err := load(text); err != nil || s.UploadLimit() != 100<<20 || s.StorageMax != 0 {
			t.Errorf("%q: %v %+v", text, err, s)
		}
	}
	for text, want := range map[string]string{
		"upload-max = big":    ".zone/config line 1: upload-max = big isn't a size",
		"\nstorage-max = 5PB": ".zone/config line 2: storage-max = 5PB isn't a size. Use bytes, or KB, MB, GB, TB",
		"storage-max = 0":     "storage-max = 0 isn't a size",
	} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	defaults, _ := load("")
	if got := SettingsChange(defaults, s); got != "Change settings: upload-max, storage-max" {
		t.Errorf("%q", got)
	}
}

// mustParseConfig: the settings file of this text, parsed; the test fails
// if it isn't one.
func mustParseConfig(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// An old no-login line is ignored, whatever its value: no error (a 0.8
// file still starts), nothing read from it but that it is there
// (NoLoginLine, for the log).
func TestNoLoginIsIgnored(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"yes", "no", "", "sometimes"} {
		f, err := ParseConfig("no-login = " + value + "\n")
		if err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(f)
		if err != nil || !s.NoLoginLine || s.AuthOn() {
			t.Errorf("no-login = %s: %v %+v", value, err, s)
		}
	}
	if s, err := LoadSettings(nil); err != nil || s.NoLoginLine {
		t.Errorf("no file: %v %+v", err, s)
	}
}

// Who owns a group, as the file's [group …] sections say: owners named in
// any case or with @, a removed user no owner and no error, a disabled
// user none; the groups there are, and who is in one directly.
func TestGroupOwners(t *testing.T) {
	t.Parallel()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + HashPassword("p") + "\n" + more
	}
	text := user("alice", "groups = apollo\n") + user("bob", "groups = apollo, dev\n") + user("carol", "role = viewer\n") +
		user("dan", "disabled = yes\n") + user("eve", "role = admin\n") +
		"[group apollo]\nowners = Alice, @carol, dan, gone\n[group all]\nincludes = apollo\nowners = bob\n"
	s, err := LoadSettings(mustParseConfig(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Owners["apollo"], []string{"alice", "carol", "dan", "gone"}) || !slices.Equal(s.Owners["all"], []string{"bob"}) ||
		!slices.Equal(s.Groups(), []string{"all", "apollo", "dev"}) || !slices.Equal(s.DirectMembers("apollo"), []string{"alice", "bob"}) ||
		len(s.DirectMembers("all")) != 0 {
		t.Errorf("owners %v groups %v", s.Owners, s.Groups())
	}
	for _, c := range []struct {
		user, group string
		owner       bool
	}{
		{"alice", "apollo", true},
		{"bob", "apollo", false},  // in it, not its owner
		{"carol", "apollo", true}, // a viewer owns it (and changes nothing: access's ManagesGroup)
		{"dan", "apollo", false},  // disabled
		{"gone", "apollo", false}, // no user (removed): no error, and no owner
		{"eve", "apollo", false},  // an admin is no owner
		{"eve", "dev", false},
		{"bob", "all", true},
		{"alice", "all", false},
		{"alice", "dev", false}, // a group without owners has none
	} {
		if s.OwnerOf(c.user, c.group) != c.owner {
			t.Errorf("%s and %s: owner %v", c.user, c.group, s.OwnerOf(c.user, c.group))
		}
	}
	if _, err := ParseConfig(user("alice", "") + "[group apollo]\nmembers = alice\n"); err == nil {
		t.Error("a key a group's section doesn't have is an error")
	}
	bad := mustParseConfig(t, user("alice", "")+"[group apollo]\nowners = alice, no_name\n")
	if _, err := LoadSettings(bad); err == nil || !strings.Contains(err.Error(), "no_name") {
		t.Errorf("an owner that is no user's name: %v", err)
	}
}

func TestCloneSettingOffByDefault(t *testing.T) {
	t.Parallel()
	f, err := ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSettings(f); err != nil || s.Clone {
		t.Errorf("clone is off unless set: %v, %v", s.Clone, err)
	}
}

func TestCloneSettingParsesYesNo(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"clone = yes\n": true, "clone = no\n": false, "clone = 1\n": true, "clone = false\n": false, "clone =\n": false} {
		f, err := ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		if s, err := LoadSettings(f); err != nil || s.Clone != want {
			t.Errorf("%q: %v, %v", text, s.Clone, err)
		}
	}
	f, _ := ParseConfig("clone = sometimes\n")
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 1: clone = sometimes isn't yes or no") {
		t.Errorf("sometimes: %v", err)
	}
}

func TestCloneSettingChangeListed(t *testing.T) {
	t.Parallel()
	on, _ := ParseConfig("clone = yes\n")
	off, _ := ParseConfig("")
	a, _ := LoadSettings(off)
	b, _ := LoadSettings(on)
	if got := SettingsChange(a, b); got != "Change settings: clone" {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(ConfigKeys, "clone") || slices.Contains(HostKeys, "clone") {
		t.Error("clone is a known key, and not the host's: an import carries it")
	}
}

// ReadFrom compares with the text itself; settings of no file were read
// from no text.
func TestSettingsReadFrom(t *testing.T) {
	t.Parallel()
	const text = "locale = de-AT\n"
	s, err := LoadSettings(mustParseConfig(t, text))
	if err != nil {
		t.Fatal(err)
	}
	none, err := LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !s.ReadFrom(text) || s.ReadFrom("") || s.ReadFrom("locale = de-DE\n") {
		t.Error("settings of a file aren't told by its text")
	}
	if !none.ReadFrom("") || none.ReadFrom(text) {
		t.Error("settings of no file aren't told by the empty text")
	}
}
