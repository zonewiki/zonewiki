package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/settingsfile"
)

func TestLoadSettingsFromFile(t *testing.T) {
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
		"password = " + hash + "\n[user a]\npassword = " + hash: "line 1: password is the wiki's, but there are users",
		"mcp-token = " + tok + "\n[user a]\npassword = " + hash: "line 1: mcp-token is the wiki's, but there are users",
		"mcp-token = tok": ".zone/config line 1: mcp-token = … isn't a token's hash",
		"[user a]\npassword = " + hash + "\nmcp-token = tok": "line 3: a's mcp-token isn't a token's hash",
		"mcp-token = sha256:" + strings.Repeat("A", 64):      "isn't a token's hash",
		"password = pw":                 ".zone/config line 1: password = … isn't a password hash",
		"locale = de_AT":                ".zone/config line 1: locale = de_AT isn't a locale",
		"\ndate-format = us":            ".zone/config line 2: date-format = us isn't known",
		"query-log = sometimes":         ".zone/config line 1: query-log = sometimes isn't yes or no",
		"semantic-min-score = lots":     "line 1: semantic-min-score = lots isn't a similarity",
		"no-login = sometimes":          ".zone/config line 1: no-login = sometimes isn't yes or no",
		"mcp-oauth = off":               ".zone/config line 1: mcp-oauth = off isn't yes or no",
		"timezone = Mars/Olympus":       ".zone/config line 1: timezone = Mars/Olympus isn't a timezone. Use a name like Europe/Vienna",
		"external-content = X.org/Path": ".zone/config line 1: external-content = x.org/path isn't a host pages may load from",
		// Of several wrong keys, the one read first is told, wherever it is in the file.
		"locale = de_AT\npassword = pw": ".zone/config line 2: password = … isn't a password hash",
		"[user a]\nmcp-token = " + tok:  "line 1: [user a] has no password",
		"[user a]\npassword = x":        "line 2: a's password isn't a password hash",
		"[user a]\npassword = " + hash + "\nmcp-token = " + tok + "\n[user b]\npassword = " + hash + "\nmcp-token = " + tok: "line 6: b's mcp-token is a's too",
		// The token that only reads: a hash, the wiki's only without users, and no other token's value.
		"mcp-read-token = " + tok + "\n[user a]\npassword = " + hash: "line 1: mcp-read-token is the wiki's, but there are users",
		"mcp-read-token = tok":                                                                                                   "line 1: mcp-read-token = … isn't a token's hash",
		"mcp-token = " + tok + "\nmcp-read-token = " + tok:                                                                       "line 2: mcp-read-token = … is the mcp-token too",
		"[user a]\npassword = " + hash + "\nmcp-read-token = tok":                                                                "line 3: a's mcp-read-token isn't a token's hash",
		"[user a]\npassword = " + hash + "\nmcp-token = " + tok + "\nmcp-read-token = " + tok:                                    "line 4: a's mcp-read-token is a token of a's too",
		"[user a]\npassword = " + hash + "\nmcp-read-token = " + tok + "\n[user b]\npassword = " + hash + "\nmcp-token = " + tok: "line 6: b's mcp-token is a's too",
	} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	if _, err := load("password = pw"); err == nil || strings.Contains(err.Error(), "= pw") {
		t.Error("the error shows the password")
	}
}

// TestEveryKeyHasAParser: each key outside a section (ConfigKeys) has one
// parser in SettingParsers, and each parser is of such a key: a key added to
// the file without its reading, or read twice, fails here.
func TestEveryKeyHasAParser(t *testing.T) {
	parsers := map[string]int{}
	for _, p := range SettingParsers {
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

// configWiki: a test wiki with this settings file, Zonewiki started on it.
func configWiki(t *testing.T, text string) (*Wiki, string) {
	t.Helper()
	wk := testWiki(t, nil)
	path := wk.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	oldEvery := ReloadEvery
	ReloadEvery = 0
	t.Cleanup(func() { ReloadEvery = oldEvery })
	wk.StartSettings(s)
	return wk, path
}

// rewrite gives the file new text, and a new mtime and size (the reload
// looks at both).
func rewrite(t *testing.T, path, text string) {
	t.Helper()
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
}

func TestReloadSettings(t *testing.T) {
	wk, path := configWiki(t, "locale = de\n")
	if wk.Settings().Locale != "de" {
		t.Fatal("start")
	}
	hash := HashPassword("pw")
	rewrite(t, path, "locale = en-GB\n[user alice]\npassword = "+hash+"\n")
	wk.ReloadSettings()
	if s := wk.Settings(); s.Locale != "en-GB" || s.Users["alice"] == nil || wk.SettingsError() != "" {
		t.Fatalf("reload: %+v %q", s, wk.SettingsError())
	}
	// A broken file keeps the settings from before, and says why.
	before := wk.Settings()
	rewrite(t, path, "locale = en-GB\n[user alice]\npasword = "+hash+"\n")
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "line 3") ||
		!strings.Contains(wk.SettingsError(), "keeps its settings") {
		t.Fatalf("broken: %q", wk.SettingsError())
	}
	// Unchanged since: not read again, the error stays.
	wk.ReloadSettings()
	if wk.SettingsError() == "" {
		t.Fatal("error forgotten")
	}
	rewrite(t, path, "locale = fr\n[user alice]\npassword = "+hash+"\n")
	wk.ReloadSettings()
	if s := wk.Settings(); s.Locale != "fr" || s.Users["alice"] == nil || wk.SettingsError() != "" {
		t.Fatalf("fixed: %+v %q", s, wk.SettingsError())
	}
	// No users and no password: no login, which only a restart takes.
	before = wk.Settings()
	rewrite(t, path, "locale = fr\n")
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "without a login") {
		t.Fatalf("login off: %q", wk.SettingsError())
	}
	rewrite(t, path, "password = "+hash+"\n")
	wk.ReloadSettings()
	if s := wk.Settings(); s.Users != nil || s.PasswordHash != hash || wk.SettingsError() != "" {
		t.Fatalf("users to a password: %+v %q", s, wk.SettingsError())
	}
	// Removed: kept (taking the users away could open the wiki), until it is back.
	before = wk.Settings()
	_ = os.Remove(path)
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "was removed") {
		t.Fatalf("removed: %q", wk.SettingsError())
	}
	rewrite(t, path, "locale = it\npassword = "+hash+"\n")
	wk.ReloadSettings()
	if wk.Settings().Locale != "it" || wk.SettingsError() != "" {
		t.Fatal("back")
	}
	// At most once per ReloadEvery.
	ReloadEvery = 1 << 62
	rewrite(t, path, "locale = es\n")
	wk.ReloadSettings()
	if wk.Settings().Locale != "it" {
		t.Error("looked again too soon")
	}
}

// A reload's commit waits for the other commits (CommitMu), and the other
// requests don't wait for it: reloadMu is free while it runs.
func TestReloadDoesNotCommit(t *testing.T) {
	wk, path := configWiki(t, "locale = de\n")
	wk.Cfg.GitEnabled = true
	wk.CommitMu.Lock() // a reload needs no git: the file isn't in it
	defer wk.CommitMu.Unlock()
	rewrite(t, path, "locale = fr\n")
	done := make(chan bool)
	go func() { wk.ReloadSettings(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the reload waited for git")
	}
	if wk.Settings().Locale != "fr" {
		t.Error("not taken")
	}
}

func TestReloadClearsNoshare(t *testing.T) {
	wk, path := configWiki(t, "noshare = #secret\n")
	p := filepath.Join(wk.Cfg.Data, "a.md")
	_ = os.WriteFile(p, []byte("---\ntags: [diary]\n---\n# A\n"), 0o666)
	if wk.IsNoshare("a") {
		t.Fatal("hidden before")
	}
	rewrite(t, path, "noshare = #diary\n")
	wk.ReloadSettings()
	if !wk.IsNoshare("a") {
		t.Error("the noshare cache kept the old answer")
	}
}

// A group made of groups (docs/spec/users.md, Groups): [group product]
// includes = dev, design; who is in dev or in design is in product, and so
// on through what those include.
func TestGroupsOfGroups(t *testing.T) {
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + HashPassword("p") + "\n" + more
	}
	text := user("alice", "groups = dev\nrole = admin\n") + user("bob", "groups = design\n") + user("carol", "groups = sales, product\n") +
		user("dan", "groups = dev\ndisabled = yes\n") + user("eve", "") +
		"[group product]\nincludes = Dev, @design\n[group company]\nincludes = product, nobody-yet\n"
	f, err := ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Includes["product"], []string{"design", "dev"}) || !slices.Equal(s.Users["alice"].Groups, []string{"dev"}) ||
		!slices.Equal(s.Users["alice"].In, []string{"company", "dev", "product"}) ||
		!slices.Equal(s.Users["carol"].In, []string{"company", "product", "sales"}) || len(s.Users["eve"].In) != 0 {
		t.Errorf("includes %v, alice in %v, carol in %v", s.Includes, s.Users["alice"].In, s.Users["carol"].In)
	}
	for _, c := range []struct {
		user, group string
		want        bool
	}{
		{"alice", "dev", true}, {"alice", "product", true}, {"alice", "company", true}, {"alice", "design", false},
		{"bob", "product", true}, {"bob", "company", true}, {"bob", "dev", false},
		{"carol", "product", true}, {"carol", "dev", false}, // named on her: not in what it is made of
		{"dan", "dev", false}, {"dan", "product", false}, // disabled: in none
		{"eve", "product", false}, {"eve", "company", false},
		{"alice", "nobody-yet", false}, // an admin is in no group by being admin, and nobody is in this one
	} {
		if got := s.MemberOf(c.user, c.group); got != c.want {
			t.Errorf("MemberOf(%s, %s) = %v", c.user, c.group, got)
		}
	}
	if got := s.Groups(); !slices.Equal(got, []string{"company", "design", "dev", "product", "sales"}) {
		t.Errorf("groups %v", got)
	}
	if got := s.GroupMembers("product"); !slices.Equal(got, []string{"alice", "bob", "carol"}) {
		t.Errorf("members of product %v", got)
	}
	if got := s.GroupMembers("nobody-yet"); got != nil {
		t.Errorf("members of an empty group %v", got)
	}
	// The log says what changed.
	old, _ := LoadSettings(mustParse(t, user("alice", "groups = dev\n")+"[group product]\nincludes = dev\n[group old]\nincludes = dev\n"))
	if got := SettingsChange(old, s); !strings.Contains(got, "company includes nobody-yet, product") ||
		!strings.Contains(got, "product includes design, dev") || !strings.Contains(got, "old includes no group") {
		t.Errorf("the change's line: %s", got)
	}
	// What the file can't say: a group that includes itself, by whatever way
	// round; a name that is no group's; a key a group doesn't have.
	for more, want := range map[string]string{
		"[group a]\nincludes = a\n":                                                      "line 4: [group a] includes itself.",
		"[group a]\nincludes = b\n[group b]\nincludes = a\n":                             "line 4: [group a] includes itself, by way of b",
		"[group a]\nincludes = x, b\n[group b]\nincludes = c\n[group c]\nincludes = a\n": "line 4: [group a] includes itself, by way of b, c",
		"[group a]\nincludes = dev, Not_One\n":                                           "line 4: [group a] includes Not_One, which isn't a group's name",
		"[group a]\nmembers = alice\n":                                                   "line 4: \"members\" isn't a group's setting",
		"[group A B]\n":                                                                  "line 3: \"A B\" isn't a group's name",
	} {
		f, err := ParseConfig(user("alice", "") + more)
		if err == nil {
			_, err = LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", more, err, want)
		}
	}
	// A group with a section and nothing in it is a group nobody is in.
	if s := SettingsOf(user("alice", "") + "[group a]\n"); s.Users == nil || s.MemberOf("alice", "a") || !slices.Equal(s.Groups(), []string{"a"}) {
		t.Error("an empty section")
	}
}

func mustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// notice: a line every page shows; one line, trimmed, at most NoticeMax
// characters (not bytes), and a change of it named so.
func TestTheNotice(t *testing.T) {
	s, err := LoadSettings(mustParse(t, "notice =   Put back at every full hour  \n"))
	if err != nil || s.Notice != "Put back at every full hour" {
		t.Fatalf("%q, %v", s.Notice, err)
	}
	none, _ := LoadSettings(mustParse(t, ""))
	if none.Notice != "" {
		t.Errorf("none: %q", none.Notice)
	}
	if got := SettingsChange(none, s); got != "Change settings: notice" {
		t.Errorf("change: %q", got)
	}
	long := strings.Repeat("ä", NoticeMax)
	if s, err := LoadSettings(mustParse(t, "notice = "+long+"\n")); err != nil || s.Notice != long {
		t.Errorf("%d characters, more bytes: %v", NoticeMax, err)
	}
	_, err = LoadSettings(mustParse(t, "\nnotice = "+long+"x\n"))
	if err == nil || !strings.Contains(err.Error(), "line 2: notice = … is 201 characters: a notice is one line of at most 200") {
		t.Errorf("too long: %v", err)
	}
}

// imprint, privacy: an http(s) address or a path in the wiki, trimmed;
// anything else is an error that names the line, and a change is named.
func TestTheLegalLinks(t *testing.T) {
	s, err := LoadSettings(mustParse(t, "imprint =  https://example.org/imprint.html \nprivacy = /page/privacy\n"))
	if err != nil || s.Imprint != "https://example.org/imprint.html" || s.Privacy != "/page/privacy" {
		t.Fatalf("%q, %q, %v", s.Imprint, s.Privacy, err)
	}
	none, _ := LoadSettings(mustParse(t, ""))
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
			_, err := LoadSettings(mustParse(t, "\n"+key+" = "+bad+"\n"))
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

func TestRolesInTheFile(t *testing.T) {
	wk := NewWiki()
	hash := HashPassword("p")
	f, err := ParseConfig("[user a]\npassword = " + hash + "\nrole = Admin\n\n[user b]\npassword = " + hash +
		"\ndisabled = yes\n\n[user c]\npassword = " + hash + "\nrole = viewer\n")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsAdmin("a") || s.IsAdmin("b") || s.Users["b"].Role != RoleEditor || !s.Users["b"].Disabled ||
		!s.IsViewer(wk, "c") || s.IsViewer(wk, "a") || !s.HasAdmin() {
		t.Errorf("%+v %+v %+v", s.Users["a"], s.Users["b"], s.Users["c"])
	}
	for text, want := range map[string]string{
		"[user a]\npassword = " + hash + "\nrole = boss\n":                                                                   "line 3: a's role boss isn't one",
		"[user a]\npassword = " + hash + "\ndisabled = maybe\n":                                                              "line 3: a's disabled = maybe isn't yes or no",
		"[user a]\npassword = " + hash + "\nshared = maybe\n":                                                                "line 3: a's shared = maybe isn't yes or no",
		"[user a]\npassword = " + hash + "\nrole = admin\n\n[user d]\npassword = " + hash + "\nrole = admin\nshared = yes\n": "line 8: d is shared and an admin",
		"role = admin\n": `"role" isn't a setting Zonewiki knows`,
	} {
		f, err := ParseConfig(text)
		if err == nil {
			_, err = LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// A disabled admin is no admin: KeepsAdmin counts the enabled ones.
	old, _ := LoadSettings(mustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n"))
	now, _ := LoadSettings(mustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\ndisabled = yes\n"))
	if KeepsAdmin(old, now) == nil || KeepsAdmin(old, &Settings{}) != nil {
		t.Error("KeepsAdmin")
	}
	if got := SettingsChange(old, now); got != "Change settings: disable a" {
		t.Errorf("change: %q", got)
	}
	// A shared account: said in the file, and in what a change is called.
	one, _ := LoadSettings(mustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user d]\npassword = "+hash+"\n"))
	many, _ := LoadSettings(mustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user d]\npassword = "+hash+"\nshared = Yes\n"))
	if one.SharedAccount("d") || !many.SharedAccount("d") || many.SharedAccount("a") || many.SharedAccount("nobody") {
		t.Error("SharedAccount")
	}
	if got := SettingsChange(one, many); got != "Change settings: d is shared" {
		t.Errorf("change to shared: %q", got)
	}
	if got := SettingsChange(many, one); got != "Change settings: d is no longer shared" {
		t.Errorf("change from shared: %q", got)
	}
}

func TestTokenHashes(t *testing.T) {
	kept := HashToken("secret")
	if !IsTokenHash(kept) || IsTokenHash("secret") || IsTokenHash("sha256:abc") {
		t.Error("IsTokenHash")
	}
	if !TokenMatches("secret", kept) || TokenMatches("Secret", kept) || TokenMatches(kept, kept) ||
		!TokenMatches("plain", "plain") || TokenMatches("", "") || TokenMatches("x", "") {
		t.Error("TokenMatches")
	}
}

func TestSettingsChange(t *testing.T) {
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

func TestTrustedProxies(t *testing.T) {
	wk, _ := configWiki(t, "")
	if got := fmt.Sprint(wk.Settings().TrustedProxies); got != "[127.0.0.0/8 ::1/128]" {
		t.Errorf("default: %s", got)
	}
	wk, _ = configWiki(t, "trusted-proxies = 172.17.0.1, 10.1.2.3/8\n")
	if got := fmt.Sprint(wk.Settings().TrustedProxies); got != "[172.17.0.1/32 10.0.0.0/8]" {
		t.Errorf("set: %s", got)
	}
	wk, _ = configWiki(t, "trusted-proxies =\n")
	if len(wk.Settings().TrustedProxies) != 0 {
		t.Errorf("empty: none trusted, not %v", wk.Settings().TrustedProxies)
	}
	f := &settingsfile.File{Top: map[string]settingsfile.Value{"trusted-proxies": {Value: "my-proxy", Line: 3}}}
	if _, err := LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 3: trusted-proxies = my-proxy isn't an IP address") {
		t.Errorf("a name: %v", err)
	}
}

func TestGroupOwners(t *testing.T) {
	wk := NewWiki()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + HashPassword("p") + "\n" + more
	}
	text := user("alice", "groups = apollo\n") + user("bob", "groups = apollo, dev\n") + user("carol", "role = viewer\n") +
		user("dan", "disabled = yes\n") + user("eve", "role = admin\n") +
		"[group apollo]\nowners = Alice, @carol, dan, gone\n[group all]\nincludes = apollo\nowners = bob\n"
	f, err := ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Owners["apollo"], []string{"alice", "carol", "dan", "gone"}) || !slices.Equal(s.Owners["all"], []string{"bob"}) ||
		!slices.Equal(s.Groups(), []string{"all", "apollo", "dev"}) || !slices.Equal(s.DirectMembers("apollo"), []string{"alice", "bob"}) ||
		len(s.DirectMembers("all")) != 0 {
		t.Errorf("owners %v groups %v", s.Owners, s.Groups())
	}
	for _, c := range []struct {
		user, group    string
		owner, manages bool
	}{
		{"alice", "apollo", true, true},
		{"bob", "apollo", false, false},  // in it, not its owner
		{"carol", "apollo", true, false}, // a viewer changes nothing
		{"dan", "apollo", false, false},  // disabled
		{"gone", "apollo", false, false}, // no user (removed): no error, and no owner
		{"eve", "apollo", false, true},   // an admin says it of any group
		{"eve", "dev", false, true},
		{"bob", "all", true, true},
		{"alice", "all", false, false},
		{"alice", "dev", false, false}, // a group without owners is an admin's
	} {
		if s.OwnerOf(c.user, c.group) != c.owner || s.ManagesGroup(wk, c.user, c.group) != c.manages {
			t.Errorf("%s and %s: owner %v, manages %v", c.user, c.group, s.OwnerOf(c.user, c.group), s.ManagesGroup(wk, c.user, c.group))
		}
	}
	if _, err := ParseConfig(user("alice", "") + "[group apollo]\nmembers = alice\n"); err == nil {
		t.Error("a key a group's section doesn't have is an error")
	}
	if bad, _ := ParseConfig(user("alice", "") + "[group apollo]\nowners = alice, no_name\n"); bad != nil {
		if _, err := LoadSettings(bad); err == nil || !strings.Contains(err.Error(), "no_name") {
			t.Errorf("an owner that is no user's name: %v", err)
		}
	}
	// The line edits: a key that goes leaves the section while it says something else.
	SetIncludes(f, "all", nil)
	SetOwners(f, "apollo", []string{"alice"})
	DropOwner(f, "bob")
	if strings.Contains(f.Text(), "[group all]") || !strings.Contains(f.Text(), "[group apollo]\nowners = alice\n") {
		t.Errorf("after the edits:\n%s", f.Text())
	}
	// A rename: on the users, in what includes it, its section.
	f, _ = ParseConfig(text)
	RenameGroupInFile(f, SettingsOf(f.Text()), "apollo", "zeus")
	now := SettingsOf(f.Text())
	if !slices.Equal(now.Users["bob"].Groups, []string{"dev", "zeus"}) || !slices.Equal(now.Includes["all"], []string{"zeus"}) ||
		!slices.Equal(now.Owners["zeus"], []string{"alice", "carol", "dan", "gone"}) || slices.Contains(now.Groups(), "apollo") {
		t.Errorf("after the rename:\n%s", f.Text())
	}
}
