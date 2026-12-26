// The settings file, .zone/config in the wiki (docs/spec/users.md,
// docs/spec/deployment.md): the wiki's settings and its users, which Zonewiki
// reloads when the file changes, so adding a user or changing a password
// needs no restart. A small INI, read by Zonewiki's own parser:
//
//	# Zonewiki's settings. Zonewiki reloads this file when it changes.
//	locale = de-AT
//	hosts = wiki.example.org, nas.local
//
//	[user alice]
//	password = pbkdf2-sha256:600000:<salt>:<hash>
//	mcp-token = sha256:<the token's hash>
//	mcp-read-token = sha256:<the hash of their token that only reads>
//
// The environment (.env) holds only what the deployment needs (ZONE_DATA,
// ZONE_ALLOW_REMOTE …: Config, config.go). The file is in .zone/, out of
// SafePath's reach and, like all of .zone/, out of git: it holds the
// users (account data stays out of git), its MCP tokens only as hashes,
// passwords as PBKDF2 hashes.
//
// Here the file is parsed into Settings (LoadSettings, ParseConfig) and
// what a reload changed is said; the wiki reads it under its lock and puts
// it in effect (internal/store/configfile.go).

package people

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
)

// ConfigName(): the file as messages name it, relative to the wiki.
func ConfigName() string { return StateDirName + "/config" }

// noticeMax: the longest notice, in characters: it is one line at the top of
// every page, cut short on a phone (the whole of it in its title).
const noticeMax = 200

// legalLink: whether the imprint or privacy setting names a place a link can
// lead: an http(s) address with a host, or a path in the wiki (/page/imprint).
// Nothing else (javascript:, //host, a space or control character), though
// the template would defuse it: the file says at once that the link is wrong.
func legalLink(link string) bool {
	if len(link) > 500 || strings.ContainsFunc(link, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '\\' }) {
		return false
	}
	if strings.HasPrefix(link, "/") {
		return !strings.HasPrefix(link, "//")
	}
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

// LoadZone: the timezone a name of the IANA database means (the binary
// carries the database, so a host without one knows them too). "Local"
// isn't one: it would mean the process's again, which is what unset says.
func LoadZone(name string) (*time.Location, error) {
	if name == "Local" || strings.TrimSpace(name) != name {
		return nil, fmt.Errorf("%q isn't a timezone", name)
	}
	return time.LoadLocation(name)
}

// ConfigKeys: the keys outside a [user …] section, in the order `zonewiki
// config check` shows them.
var ConfigKeys = []string{"password", "mcp-token", "mcp-read-token", "hosts", "base-url", "git-remote", "noshare", "locale",
	"date-format", "timezone", "query-log", "semantic-min-score", "trusted-proxies", "upload-max", "storage-max",
	"external-content", "notice", "imprint", "privacy", "no-login", "mcp-oauth", "oauth-log", "signup-domains", "signup-role",
	"signup-approval", "require-email", "listed-spaces", "editor", "clone"}

// HostKeys: the settings that say where a wiki runs, not what it is: its
// names, its proxies, its room, its remote, who answers for it, what its
// host logs (oauth-log), what its host asks of every account
// (require-email, which needs the host's mail). An import leaves them in the archive
// (transfer.go): the host a wiki moves to has its own.
var HostKeys = []string{"hosts", "base-url", "git-remote", "trusted-proxies", "storage-max", "imprint", "privacy", "oauth-log",
	"require-email"}

// UsersOnlyKeys: the settings an import with --users-only still takes,
// besides the users and the groups: how the wiki reads, which whoever runs
// it lets its people choose. Every other one changes what the host allows
// (what pages may load, who may sign up, whether there is a login), and is
// the host's to set.
var UsersOnlyKeys = []string{"noshare", "locale", "date-format", "timezone", "editor"}

// userKeys: the keys of a [user …] section.
var userKeys = []string{"password", "mcp-token", "mcp-read-token", "role", "disabled", "email", "email-pending", "pending", "groups", "shared"}

// WikisOwnKeys: the wiki's own login and old tokens (open nothing), only without
// users: with them each user has their own, and the first user ends these.
var WikisOwnKeys = []string{"password", "mcp-token", "mcp-read-token"}

// TokenKey: the settings key of an MCP token: the one that reads and
// changes, or (read) the one that only reads.
func TokenKey(read bool) string {
	if read {
		return "mcp-read-token"
	}
	return "mcp-token"
}

// KnownKey: key is one of ConfigKeys, the keys outside a [user …] section,
// which zonewiki config set and unset take.
func KnownKey(key string) bool { return slices.Contains(ConfigKeys, key) }

// SettingsKeys: what the file may set (settingsfile.Parse).
// groupKeys: the keys of a [group …] section: the groups it is made of, and
// the users who say who is in it (owners: a group made in the browser,
// groups.go). Any other is an error, so a file from before can't have meant
// anything by one that comes later (readers: docs/spec/users.md, Groups).
//
// was: the names the group went by before a rename (Zonewiki writes it): its
// folder's history under those names is its own, so it may take one of
// them back, which no other group may (GroupNameTaken).
//
// id: which group it is, whatever its name (Zonewiki writes it: groupids.go).
var groupKeys = []string{"includes", "owners", "was", groupIDKey}

var SettingsKeys = settingsfile.Keys{Top: ConfigKeys, User: userKeys, UserName: place.UserNameRE,
	Group: groupKeys, GroupName: place.GroupNameRE}

// ParseConfig reads the settings file's text (settingsfile.Parse).
func ParseConfig(text string) (*settingsfile.File, error) {
	return settingsfile.Parse(ConfigName(), text, SettingsKeys)
}

// lineError: what is wrong on a line of the file.
func lineError(n int, format string, args ...any) error {
	return settingsfile.LineError(ConfigName(), n, format, args...)
}

// ReadConfigFile reads the file at path; a missing file is an empty one
// (nil). Zonewiki warns when others may read it: it holds password hashes and
// tokens.
func ReadConfigFile(path string) (*settingsfile.File, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ConfigName(), err)
	}
	return ParseConfig(string(b))
}

// WarnReadable: the file is readable by others than its owner.
func WarnReadable(path string) {
	if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
		oplog.Logf("%s can be read by others (mode %o): it holds password hashes and tokens. "+
			"Make it the owner's only: chmod 600 %s", ConfigName(), st.Mode().Perm(), path)
	}
}

// NonASCIIEmailLines: a warning for each user whose email or
// email-pending in the file isn't ASCII, A–Z by name. Such an address
// is from before the ASCII rule (ValidEmail): the file keeps it, and
// SameEmail compares it as every other; a door that writes one takes
// it no more.
func NonASCIIEmailLines(s *Settings) []string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		u := s.Users[name]
		for i, addr := range []string{u.Email, u.EmailPending} {
			if !isASCII(addr) {
				lines = append(lines, fmt.Sprintf("%s's %s %s isn't ASCII: Zonewiki keeps it, but sets no such address "+
					"any more. Give them one in ASCII: zonewiki user email %s ADDRESS", name, []string{"email", "email-pending"}[i], addr, name))
			}
		}
	}
	return lines
}

// Settings: what the file sets, reloaded when it changes; Settings() is
// the current one.
type Settings struct {
	PasswordHash     string              // an old wiki password: the first-run page's gate before the naming
	Users            map[string]*User    // users.go; nil: no users
	Includes         map[string][]string // the groups made of groups ([group product] includes = dev, design): what each includes, A–Z
	partOf           map[string][]string // a group, and every group it is in by way of those (JoinGroups; groupIn)
	Owners           map[string][]string // a group's owners ([group apollo] owners = anna), A–Z: they say who is in it (groups.go)
	Was              map[string][]string // the names a group went by before ([group artemis] was = apollo): its own to take back
	GroupIDs         map[string]string   // a group's id ([group dev] id = …), none for a group without a usable one (groupids.go)
	BaseURL          string              // Zonewiki's address as the user's browser knows it
	QueryLog         bool                // keep search_wiki's queries in .zone/queries.jsonl
	GitRemote        string              // where commits are pushed (git-remote); "": nowhere
	Hosts            map[string]bool     // names besides localhost, without port, lowercase
	NoshareTags      map[string]bool     // the tags whose pages sharing mode leaves out (noshare), lowercase
	NoshareFolder    []string            // the folders whose pages it leaves out, lowercase, each ending in /
	Locale           string              // a BCP 47 tag for the browser's Intl
	DateFormat       string              // "" or "iso"
	Timezone         string              // an IANA name, as Europe/Vienna; "": the process's (TZ)
	Zone             *time.Location      // Timezone's zone, nil when unset (zone)
	SemanticMinScore *float64            // the semantic search's floor; nil: the model's
	TrustedProxies   []netip.Prefix      // whose X-Forwarded-For names the client (clientKey); unset: loopback
	UploadMax        int64               // the biggest upload in bytes; 0: 100 MB (UploadLimit)
	StorageMax       int64               // what the wiki may hold in bytes (storage.go); 0: no limit
	External         []string            // the hosts pages may load images, media and frames from (externalRE); "*": any
	Notice           string              // a line every page shows at the top, for everyone (layout.html); "": none
	Imprint, Privacy string              // where the wiki's imprint and privacy policy are (legalLink), shown to whoever isn't signed in; "": none
	NoLoginLine      bool                // the file has a no-login line (of 0.8), which nothing reads: logged (WarnNoLoginIgnored), dropped at a write
	SignupDomains    []string            // the mail domains sign-up takes (spaces' signup.go), lowercase; none: any
	SignupRole       string              // the role an account made by sign-up gets: RoleViewer (default) or RoleEditor
	SignupApproval   bool                // an account made by sign-up waits for an admin (pending)
	RequireEmail     bool                // require-email = yes: every account confirms a mail address before it uses the browser (Wiki.NeedsEmail)
	NoOAuth          bool                // mcp-oauth = no: assistants connect with a static token only (oauth.go)
	Clone            bool                // clone = yes: a space's history can be cloned read-only over /git/ (off by default)
	OAuthLog         bool                // oauth-log = yes: a line in the log for each request of an MCP client's connect (oauthlog.go)
	ListedSpaces     bool                // listed-spaces isn't no: a space its owners mark listed is shown to every user (ListedSpaces)
	Editor           string              // the editor a page opens in for whoever hasn't chosen: "" (markdown) or EditorVisual
	// spaces: the spaces' files and their lookups (spacefile.go), carried
	// with the settings so a request sees one of each from its checks to
	// its answer; nil: none read, every made space no one's.
	spaces *spaceBook
	// memo: who is in what under these settings, worked out once
	// (Settings.people, membership.go); nil: worked out on every call.
	memo *peopleMemo
	// from: the settings file these settings were read from (LoadSettings),
	// which a change of the spaces' files alone keeps (TakeSpaces), so its
	// log line doesn't say the settings changed (tookRest).
	from *settingsfile.File
}

// AuthOn: the wiki has a login gate, a password or users.
func (s *Settings) AuthOn() bool { return s.PasswordHash != "" || s.Users != nil }

// UploadLimit: the biggest upload, upload-max or 100 MB.
func (s *Settings) UploadLimit() int64 {
	if s.UploadMax > 0 {
		return s.UploadMax
	}
	return defaultUploadMax
}

// defaultUploadMax: an upload's cap without upload-max.
const defaultUploadMax = 100 << 20

// Spaces: the spaces' files these settings carry (spaceBook), nil when none
// were read: shared, read, never changed.
func (s *Settings) Spaces() *spaceBook { return s.spaces }

// Names: key is a place s has, its store made or not: the main space, a
// made space ("dev", closed or erased too), a user's private space
// ("~/alice/journal", closed too) or a user's folder ("~/alice"), a made
// space whose file can't be looked at or is a link (fail closed), and by its spelling
// alone any space of a user s doesn't have ("~/ghost/journal"), as no
// folder of a known user stands for it; one of a user s has with no file
// is no place of its own but in their folder, seen by them alone. False
// for any other key, and where s or its spaces' files are not there. What
// a commit message's word is judged by, at the read side (access's
// storeOrSpace, userFolderPlace) and the write side (store's land,
// place.HideOtherStores) alike.
func (s *Settings) Names(key string) bool {
	if s == nil {
		return false
	}
	if rest, ok := strings.CutPrefix(key, place.UserMark+"/"); ok {
		u, name, space := strings.Cut(rest, "/")
		if !space {
			return s.Users[u] != nil
		}
		return s.Users[u] == nil && place.IsStoreKey(key) || s.Spaces().PrivateKept(u, name) != nil
	}
	return key == place.MainSpaceName || s.Spaces().Space(key) != nil || s.Spaces() != nil && s.Spaces().unread.spaces[key] != ""
}

// WithSpaceBook: a copy of the settings that carries the spaces' files book,
// with a memo of its own (peopleMemo), so nothing worked out for s is
// taken for it; s itself is left as it is. Everything else is s's own,
// shared with the copy (its users map among it).
func (s *Settings) WithSpaceBook(book *spaceBook) *Settings {
	c := *s
	c.spaces, c.memo = book, &peopleMemo{}
	return &c
}

// WithUsers: a copy of the settings with the users users and a memo of its
// own, as WithSpaceBook makes one; s itself is left as it is.
func (s *Settings) WithUsers(users map[string]*User) *Settings {
	c := *s
	c.Users, c.memo = users, &peopleMemo{}
	return &c
}

// SameFile: s was read from the settings file old was read from
// (LoadSettings), as a change of the spaces' files alone keeps it
// (WithSpaceBook).
func (s *Settings) SameFile(old *Settings) bool { return s.from == old.from }

// ReadFrom: text is what the settings file s was read from said ("": there
// was none).
func (s *Settings) ReadFrom(text string) bool {
	return s.from == nil && text == "" || s.from != nil && s.from.Read == text
}

// LoadSettings: the settings the file f (nil: none) makes, or what is
// wrong with them. The keys outside a section are read in the order of
// settingParsers, so of several wrong ones the first there is the one told.
func LoadSettings(f *settingsfile.File) (*Settings, error) {
	if f == nil {
		f = settingsfile.Empty()
	}
	s := &Settings{Hosts: map[string]bool{}, from: f, memo: &peopleMemo{}}
	for _, p := range settingParsers {
		if err := p.parse(s, fileSetting(f, p.Key)); err != nil {
			return nil, err
		}
	}
	var err error
	if s.Users, err = fileUsers(f); err != nil {
		return nil, err
	}
	if err = addressesOwnedOnce(f); err != nil {
		return nil, err
	}
	includes, owners, was, err := fileGroups(f)
	if err != nil {
		return nil, err
	}
	ids, _ := groupIDs(f)
	for _, g := range EndedGroups(f, s.Users, includes) {
		delete(includes, g)
		delete(ids, g)
	}
	s.Includes, s.Owners, s.Was, s.GroupIDs = includes, owners, was, ids
	s.JoinGroups()
	if s.Users != nil {
		// With users each has their own password and token: a shared one
		// would make the user unknown.
		for _, key := range WikisOwnKeys {
			if v, ok := f.Top[key]; ok {
				return nil, lineError(v.Line, "%s is the wiki's, but there are users: each has their own. "+
					"Remove this line.", key)
			}
		}
	}
	return s, nil
}

// setting: a key outside a section as the file has it, what its parser
// reads.
type setting struct {
	text  string // the value; "" when the key isn't set
	set   bool   // the file has the key, empty or not
	where string // how a message names it: ".zone/config line 3: locale = "
}

// fileSetting: the key as the file f has it.
func fileSetting(f *settingsfile.File, key string) setting {
	v, set := f.Top[key]
	return setting{text: v.Value, set: set, where: fmt.Sprintf("%s line %d: %s = ", ConfigName(), v.Line, key)}
}

// settingParser: a key outside a section, and how it goes into the
// settings: parse reads its value into s, or says what is wrong with it.
type settingParser struct {
	Key   string
	parse func(s *Settings, v setting) error
}

// settingParsers: every key of ConfigKeys, in the order LoadSettings reads
// them (another order than ConfigKeys', which is the one shown): with
// several wrong keys in a file, the first here is the one a message names.
var settingParsers = []settingParser{
	{"password", parsePassword},
	{"mcp-token", readNothing},      // the wiki's old token: known, opens nothing; naming drops it
	{"mcp-read-token", readNothing}, // the same
	{"base-url", func(s *Settings, v setting) error { s.BaseURL = strings.TrimRight(v.text, "/"); return nil }},
	{"query-log", yesNo(func(s *Settings) *bool { return &s.QueryLog })},
	{"no-login", func(s *Settings, v setting) error { s.NoLoginLine = v.set; return nil }}, // whatever its value: ignored
	{"signup-approval", yesNo(func(s *Settings) *bool { return &s.SignupApproval })},
	{"require-email", yesNo(func(s *Settings) *bool { return &s.RequireEmail })},
	{"signup-role", parseSignupRole},
	{"signup-domains", parseSignupDomains},
	{"mcp-oauth", parseMCPOAuth},
	{"listed-spaces", parseListedSpaces},
	{"oauth-log", yesNo(func(s *Settings) *bool { return &s.OAuthLog })},
	{"clone", yesNo(func(s *Settings) *bool { return &s.Clone })},
	{"git-remote", func(s *Settings, v setting) error { s.GitRemote = v.text; return nil }},
	{"hosts", parseHosts},
	{"noshare", parseNoshareSetting},
	{"locale", parseLocale},
	{"timezone", parseTimezone},
	{"notice", parseNotice},
	{"imprint", legalLinkSetting("imprint", func(s *Settings) *string { return &s.Imprint })},
	{"privacy", legalLinkSetting("privacy", func(s *Settings) *string { return &s.Privacy })},
	{"date-format", parseDateFormat},
	{"editor", parseEditor},
	{"semantic-min-score", parseSemanticMinScore},
	{"trusted-proxies", parseTrustedProxies},
	{"upload-max", sizeSetting(func(s *Settings) *int64 { return &s.UploadMax })},
	{"storage-max", sizeSetting(func(s *Settings) *int64 { return &s.StorageMax })},
	{"external-content", parseExternalContent},
}

// parsePassword: the wiki's password hash. Its message, like a user token's,
// shows "…" for the value: a password or token pasted there by mistake
// stays out of the log.
func parsePassword(s *Settings, v setting) error {
	if s.PasswordHash = v.text; v.set {
		if _, _, _, err := parseHash(s.PasswordHash); err != nil {
			return fmt.Errorf("%s… isn't a password hash (%v). Put the line back from a backup or git, "+
				"or stop the wiki, remove the line and name it before it starts again: zonewiki user add NAME",
				v.where, err)
		}
	}
	return nil
}

// readNothing: the parser of a key that stays known but goes into nothing.
func readNothing(*Settings, setting) error { return nil }

// yesNo: the parser of a key that is yes or no (unset or empty: no), kept in
// the field of s that field gives.
func yesNo(field func(s *Settings) *bool) func(*Settings, setting) error {
	return func(s *Settings, v setting) error {
		on := field(s)
		*on = Truthy(v.text)
		if !*on && !slices.Contains([]string{"", "0", "false", "no"}, strings.ToLower(v.text)) {
			return fmt.Errorf("%s%s isn't yes or no.", v.where, v.text)
		}
		return nil
	}
}

// parseSignupRole: unset or empty, viewer.
func parseSignupRole(s *Settings, v setting) error {
	switch s.SignupRole = strings.ToLower(v.text); s.SignupRole {
	case "":
		s.SignupRole = RoleViewer
	case RoleViewer, RoleEditor:
	default:
		return fmt.Errorf("%s%s isn't a role sign-up gives: viewer or editor (an admin makes admins).", v.where, v.text)
	}
	return nil
}

func parseSignupDomains(s *Settings, v setting) error {
	for _, d := range strings.Split(v.text, ",") {
		if d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@")); d == "" {
			continue
		}
		if !domainRE.MatchString(d) {
			return fmt.Errorf("%s%s isn't a mail domain (e.g. example.org).", v.where, d)
		}
		s.SignupDomains = append(s.SignupDomains, d)
	}
	return nil
}

// parseMCPOAuth: a yes or no that is on unless set to no (yesNo's keys are
// off unless set to yes).
func parseMCPOAuth(s *Settings, v setting) error {
	s.NoOAuth = v.set && slices.Contains([]string{"0", "false", "no"}, strings.ToLower(v.text))
	if !s.NoOAuth && !Truthy(v.text) && v.text != "" {
		return fmt.Errorf("%s%s isn't yes or no.", v.where, v.text)
	}
	return nil
}

// parseListedSpaces: on unless set to no; a value that is neither leaves
// it off, as the error it is.
func parseListedSpaces(s *Settings, v setting) error {
	off := slices.Contains([]string{"0", "false", "no"}, strings.ToLower(v.text))
	if !off && !Truthy(v.text) && v.text != "" {
		return fmt.Errorf("%s%s isn't yes or no.", v.where, v.text)
	}
	s.ListedSpaces = !off
	return nil
}

// parseHosts: into s.Hosts, which LoadSettings makes.
func parseHosts(s *Settings, v setting) error {
	for _, h := range strings.Split(v.text, ",") {
		if strings.TrimSpace(h) != "" {
			s.Hosts[HostName(h)] = true
		}
	}
	return nil
}

// parseNoshareSetting: not set, the default; set but empty, nothing hidden.
func parseNoshareSetting(s *Settings, v setting) error {
	noshare := v.text
	if !v.set {
		noshare = "#noshare"
	}
	s.NoshareTags, s.NoshareFolder = parseNoshare(noshare)
	return nil
}

func parseLocale(s *Settings, v setting) error {
	if s.Locale = v.text; s.Locale != "" && !localeRE.MatchString(s.Locale) {
		return fmt.Errorf("%s%s isn't a locale. Use a tag like de-AT or en-GB.", v.where, s.Locale)
	}
	return nil
}

// parseTimezone: the name, and the zone it means.
func parseTimezone(s *Settings, v setting) error {
	if s.Timezone = v.text; s.Timezone != "" {
		loc, err := LoadZone(s.Timezone)
		if err != nil {
			return fmt.Errorf("%s%s isn't a timezone. Use a name like Europe/Vienna or America/New_York, or UTC.", v.where, s.Timezone)
		}
		s.Zone = loc
	}
	return nil
}

func parseNotice(s *Settings, v setting) error {
	if s.Notice = strings.TrimSpace(v.text); utf8.RuneCountInString(s.Notice) > noticeMax {
		return fmt.Errorf("%s… is %d characters: a notice is one line of at most %d.", v.where, utf8.RuneCountInString(s.Notice), noticeMax)
	}
	return nil
}

// legalLinkSetting: the parser of the imprint or the privacy policy (key),
// kept in the field of s that field gives.
func legalLinkSetting(key string, field func(s *Settings) *string) func(*Settings, setting) error {
	return func(s *Settings, v setting) error {
		to := field(s)
		if *to = strings.TrimSpace(v.text); *to != "" && !legalLink(*to) {
			return fmt.Errorf("%s%s isn't a link. Use an address like https://example.org/%s, or a path in the wiki like /page/%s.",
				v.where, *to, key, key)
		}
		return nil
	}
}

// EditorVisual, EditorMarkdown: the editors a page opens in, as the
// settings file's editor key and a user's choice (the watch file) name them.
const (
	EditorVisual   = "visual"
	EditorMarkdown = "markdown"
)

// EditorChoice: v if it names an editor (visual, markdown), else "": a
// watch file's choice of another value (a hand edit, a newer version) is
// no choice, and the wiki's default holds.
func EditorChoice(v string) string {
	if v == EditorVisual || v == EditorMarkdown {
		return v
	}
	return ""
}

// parseEditor: the wiki's default editor; unset or markdown is "", the
// markdown editor, so no value but visual ever opens the visual one.
func parseEditor(s *Settings, v setting) error {
	switch strings.ToLower(strings.TrimSpace(v.text)) {
	case "", EditorMarkdown:
		s.Editor = ""
	case EditorVisual:
		s.Editor = EditorVisual
	default:
		return fmt.Errorf("%s%s isn't an editor. Use visual or markdown, or leave it unset.", v.where, v.text)
	}
	return nil
}

func parseDateFormat(s *Settings, v setting) error {
	if s.DateFormat = strings.ToLower(v.text); s.DateFormat != "" && s.DateFormat != "iso" {
		return fmt.Errorf("%s%s isn't known. Use iso, or leave it unset.", v.where, s.DateFormat)
	}
	return nil
}

// parseSemanticMinScore: unset or empty, the model's floor (nil).
func parseSemanticMinScore(s *Settings, v setting) error {
	if v.set && v.text != "" {
		f, err := strconv.ParseFloat(v.text, 64)
		if err != nil || f < -1 || f > 1 {
			return fmt.Errorf("%s%s isn't a similarity between -1 and 1 (e.g. 0.4).", v.where, v.text)
		}
		s.SemanticMinScore = &f
	}
	return nil
}

// parseTrustedProxies: not set, loopback; set but empty, none.
func parseTrustedProxies(s *Settings, v setting) error {
	proxies := v.text
	if !v.set {
		proxies = "127.0.0.0/8, ::1"
	}
	for _, p := range strings.Split(proxies, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(p)
		if !strings.Contains(p, "/") {
			var addr netip.Addr
			if addr, err = netip.ParseAddr(p); err == nil {
				prefix = netip.PrefixFrom(addr, addr.BitLen())
			}
		}
		if err != nil {
			return fmt.Errorf("%s%s isn't an IP address or a network (e.g. 172.17.0.1 or 172.16.0.0/12).", v.where, p)
		}
		s.TrustedProxies = append(s.TrustedProxies, prefix.Masked())
	}
	return nil
}

// sizeSetting: the parser of a size in bytes (unset or empty: 0), kept in
// the field of s that field gives.
func sizeSetting(field func(s *Settings) *int64) func(*Settings, setting) error {
	return func(s *Settings, v setting) error {
		if v.set && v.text != "" {
			n, err := ParseSize(v.text)
			if err != nil {
				return fmt.Errorf("%s%s isn't a size. Use bytes, or KB, MB, GB, TB (e.g. 25MB or 5GB).", v.where, v.text)
			}
			*field(s) = n
		}
		return nil
	}
}

// externalRE: a host of the external-content setting, as a policy's source:
// a name, with "*." for its subdomains, maybe a port; or "*", any host.
var externalRE = regexp.MustCompile(`^(\*|(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:\d+)?)$`)

func parseExternalContent(s *Settings, v setting) error {
	for _, h := range strings.Split(v.text, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h == "" {
			continue
		}
		if !externalRE.MatchString(h) {
			return fmt.Errorf("%s%s isn't a host pages may load from. Use names like upload.wikimedia.org or "+
				"*.example.org, or * for any.", v.where, h)
		}
		s.External = append(s.External, h)
	}
	return nil
}

// LoadsFrom: a page may load from host (a URL's, maybe with a port), as
// the external-content setting says.
func (s *Settings) LoadsFrom(host string) bool {
	if s == nil {
		return false
	}
	host = strings.ToLower(host)
	name := host
	if i := strings.LastIndex(host, ":"); i >= 0 && !strings.HasSuffix(host, "]") {
		name = host[:i]
	}
	for _, e := range s.External {
		switch sub, wild := strings.CutPrefix(e, "*."); {
		case e == "*", e == host, e == name:
			return true
		case wild && (strings.HasSuffix(host, "."+sub) || strings.HasSuffix(name, "."+sub)):
			return true
		}
	}
	return false
}

// fileUsers: the file's [user …] sections as users; nil without any.
//
//zone:complex 29
func fileUsers(f *settingsfile.File) (map[string]*User, error) {
	if len(f.Users) == 0 {
		return nil, nil
	}
	users := map[string]*User{}
	tokens := map[string]string{}
	for _, u := range f.Users {
		// No user is called by a word for a task's assignee: the one place
		// every way into the file passes (the commands, the admin page, an
		// invite taken, a sign-up, an edit by hand).
		if reservedNames[u.Name] {
			return nil, lineError(u.Line, "%s", ReservedNameMsg(u.Name).String())
		}
		hash, ok := u.Values["password"]
		if !ok || hash.Value == "" {
			return nil, lineError(u.Line, "[user %s] has no password. Set one with: zonewiki user passwd %s",
				u.Name, u.Name)
		}
		if _, _, _, err := parseHash(hash.Value); err != nil {
			return nil, lineError(hash.Line, "%s's password isn't a password hash (%v). Set one with: "+
				"zonewiki user passwd %s", u.Name, err, u.Name)
		}
		token, hasToken := u.Values["mcp-token"]
		if hasToken && !isTokenHash(token.Value) {
			return nil, lineError(token.Line, "%s's mcp-token isn't a token's hash (sha256:<64 hex digits>). "+
				"Make a token with: zonewiki user token %s", u.Name, u.Name)
		}
		if other, taken := tokens[token.Value]; taken && token.Value != "" {
			return nil, lineError(token.Line, "%s's mcp-token is %s's too. Give each user a token of their "+
				"own: zonewiki user token %s", u.Name, other, u.Name)
		}
		tokens[token.Value] = u.Name
		// The token that only reads is no user's other token either, their
		// own included: which of the two a call came with must be certain.
		readToken, hasReadToken := u.Values["mcp-read-token"]
		if hasReadToken && !isTokenHash(readToken.Value) {
			return nil, lineError(readToken.Line, "%s's mcp-read-token isn't a token's hash (sha256:<64 hex digits>). "+
				"Make a token with: zonewiki user token %s --read", u.Name, u.Name)
		}
		if other, taken := tokens[readToken.Value]; taken && readToken.Value != "" {
			return nil, lineError(readToken.Line, "%s's mcp-read-token is a token of %s's too. Give each token a value of its "+
				"own: zonewiki user token %s --read", u.Name, other, u.Name)
		}
		tokens[readToken.Value] = u.Name
		role := RoleEditor
		if v, ok := u.Values["role"]; ok {
			if role = strings.ToLower(v.Value); !slices.Contains(Roles, role) {
				return nil, lineError(v.Line, "%s's role %s isn't one Zonewiki knows: admin, editor or viewer.",
					u.Name, v.Value)
			}
		}
		disabled := u.Values["disabled"]
		if !slices.Contains([]string{"", "0", "false", "no", "1", "true", "yes"}, strings.ToLower(disabled.Value)) {
			return nil, lineError(disabled.Line, "%s's disabled = %s isn't yes or no.", u.Name, disabled.Value)
		}
		pending := u.Values["pending"]
		if !slices.Contains([]string{"", "0", "false", "no", "1", "true", "yes"}, strings.ToLower(pending.Value)) {
			return nil, lineError(pending.Line, "%s's pending = %s isn't yes or no.", u.Name, pending.Value)
		}
		shared := u.Values["shared"]
		if !slices.Contains([]string{"", "0", "false", "no", "1", "true", "yes"}, strings.ToLower(shared.Value)) {
			return nil, lineError(shared.Line, "%s's shared = %s isn't yes or no.", u.Name, shared.Value)
		}
		// Whoever knows a shared account's password is many people: none
		// of them administers the wiki.
		if Truthy(shared.Value) && role == RoleAdmin {
			return nil, lineError(shared.Line, "%s is shared and an admin: an account several people sign in to can't be an admin.", u.Name)
		}
		// Not ValidEmail: an address in ASCII only is the doors' rule
		// since; one from before is kept (NonASCIIEmailLines).
		email := u.Values["email"]
		if email.Value != "" && !addressShape(email.Value) {
			return nil, lineError(email.Line, "%s's email %s isn't a mail address.", u.Name, email.Value)
		}
		waiting := u.Values["email-pending"]
		if waiting.Value != "" && !addressShape(waiting.Value) {
			return nil, lineError(waiting.Line, "%s's email-pending %s isn't a mail address.", u.Name, waiting.Value)
		}
		groups, bad := ParseGroups(u.Values["groups"].Value)
		if NoGroupsName(bad) {
			return nil, lineError(u.Values["groups"].Line, "%s's group %s", u.Name, GroupNameWhy(bad).String())
		}
		if bad != "" {
			return nil, lineError(u.Values["groups"].Line, "%s's group %s isn't a group's name: %s (groups = dev, hiring).", u.Name, bad, MsgGroupNameRule.With().String())
		}
		// Waiting for approval, a user is disabled too: every check that
		// keeps a disabled user out keeps them out.
		users[u.Name] = &User{Name: u.Name, PasswordHash: hash.Value, MCPToken: token.Value, MCPReadToken: readToken.Value, Role: role,
			Disabled: Truthy(disabled.Value) || Truthy(pending.Value), Pending: Truthy(pending.Value),
			Email: strings.ToLower(email.Value), EmailPending: strings.ToLower(waiting.Value), Groups: groups, Shared: Truthy(shared.Value)}
	}
	return users, nil
}

// addressesOwnedOnce: no two users have one confirmed address (email,
// as SameEmail compares), or an error naming the second's line: the
// login takes an address in place of the name (UserByEmail), so it must
// name one user. An email-pending equal to another's email is no error:
// it names no one, and confirming it is refused.
func addressesOwnedOnce(f *settingsfile.File) error {
	owners := map[string]string{}
	for _, u := range f.Users {
		email := u.Values["email"]
		addr := emailKey(email.Value)
		if other, taken := owners[addr]; taken && addr != "" {
			return lineError(email.Line, "%s's email %s is %s's already: an address is one user's. "+
				"Take it out of one of them.", u.Name, email.Value, other)
		}
		owners[addr] = u.Name
	}
	return nil
}

// FileEmailOwner: the user of the file f whose confirmed address (email)
// addr is, as SameEmail compares, but except; "" for none. The doors
// that write an address ask it of the file they change (user email,
// confirming an address, sign-up), with the rule the file is held to.
func FileEmailOwner(f *settingsfile.File, addr, except string) string {
	for _, u := range f.Users {
		if u.Name != except && SameEmail(u.Values["email"].Value, addr) {
			return u.Name
		}
	}
	return ""
}

// SameEmail: a and b are one address, case and surrounding spaces aside
// (emailKey, the one rule of every comparison); "" is no address.
func SameEmail(a, b string) bool {
	return emailKey(a) != "" && emailKey(a) == emailKey(b)
}

// emailKey: an address as it is compared: lowercase, no spaces around.
func emailKey(addr string) string { return strings.ToLower(strings.TrimSpace(addr)) }

// fileGroups: the file's [group …] sections: what each group includes and
// who its owners are (nil without any). A group that includes itself, by
// whatever way round, is an error naming the line: who is in it would have
// no answer. An owner who is no user (removed since) is none, and no error:
// removing a user doesn't have to know the groups.
//
//zone:complex 16
func fileGroups(f *settingsfile.File) (includes, owners, was map[string][]string, err error) {
	if len(f.Groups) == 0 {
		return nil, nil, nil, nil
	}
	includes, owners, was = map[string][]string{}, map[string][]string{}, map[string][]string{}
	for _, g := range f.Groups {
		// The section's own name is held to GroupNameRE by the parser; the
		// name no group may have is refused here, as in groups = …
		if NoGroupsName(g.Name) {
			return nil, nil, nil, lineError(g.Line, "[group %s]: %s", g.Name, GroupNameWhy(g.Name).String())
		}
		v := g.Values["includes"]
		named, bad := ParseGroups(v.Value)
		if NoGroupsName(bad) {
			return nil, nil, nil, lineError(v.Line, "[group %s] includes %s", g.Name, GroupNameWhy(bad).String())
		}
		if bad != "" {
			return nil, nil, nil, lineError(v.Line, "[group %s] includes %s, which isn't a group's name: %s (includes = dev, design).", g.Name, bad, MsgGroupNameRule.With().String())
		}
		includes[g.Name] = named
		if v, set := g.Values["owners"]; set {
			names, bad := ParseNames(v.Value)
			if bad != "" {
				return nil, nil, nil, lineError(v.Line, "[group %s] has the owner %s, which isn't a user's name (owners = anna, bo).",
					g.Name, bad)
			}
			if len(names) > 0 {
				owners[g.Name] = names
			}
		}
		if v, set := g.Values["was"]; set {
			names, bad := ParseGroups(v.Value)
			if NoGroupsName(bad) {
				return nil, nil, nil, lineError(v.Line, "[group %s] was %s", g.Name, GroupNameWhy(bad).String())
			}
			if bad != "" {
				return nil, nil, nil, lineError(v.Line, "[group %s] was %s, which isn't a group's name (was = apollo).", g.Name, bad)
			}
			if len(names) > 0 {
				was[g.Name] = names
			}
		}
	}
	for _, g := range f.Groups {
		if round := includesItself(includes, g.Name); round != nil {
			line := g.Values["includes"].Line
			if len(round) == 2 {
				return nil, nil, nil, lineError(line, "[group %s] includes itself.", g.Name)
			}
			return nil, nil, nil, lineError(line, "[group %s] includes itself, by way of %s: a group is made of other groups.",
				g.Name, strings.Join(round[1:len(round)-1], ", "))
		}
	}
	return includes, owners, was, nil
}

// includesItself: the way from group back to itself through what the groups
// include (group, …, group), nil if there is none.
func includesItself(includes map[string][]string, group string) []string {
	seen := map[string]bool{}
	var walk func(g string, way []string) []string
	walk = func(g string, way []string) []string {
		for _, in := range includes[g] {
			if in == group {
				return append(way, in)
			}
			if !seen[in] {
				seen[in] = true
				if round := walk(in, append(way, in)); round != nil {
					return round
				}
			}
		}
		return nil
	}
	return walk(group, []string{group})
}

// MCP tokens: in the settings file only as "sha256:" and the token's
// SHA-256 in hex. A token is 32 random bytes, so its hash tells whoever
// has the file (a backup, an export) nothing.
const tokenHashPrefix = "sha256:"

// HashToken: how a token is kept (the MCP tokens in the settings file, an
// OAuth code, an upload ticket, a sign-up link): sha256: and its SHA-256 in
// hex, from which nothing finds the token again.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return tokenHashPrefix + hex.EncodeToString(sum[:])
}

// isTokenHash: kept is a hash as HashToken writes it (sha256: and 64
// lowercase hex digits), not a token written out plain.
func isTokenHash(kept string) bool {
	h, ok := strings.CutPrefix(kept, tokenHashPrefix)
	_, err := hex.DecodeString(h)
	return ok && len(h) == 64 && err == nil && strings.ToLower(h) == h
}

// TokenMatches: given is the token kept (its hash; a test's may be plain);
// never an empty one.
func TokenMatches(given, kept string) bool {
	if given == "" || kept == "" {
		return false
	}
	if isTokenHash(kept) {
		return subtle.ConstantTimeCompare([]byte(HashToken(given)), []byte(kept)) == 1
	}
	return SameSecret(given, kept)
}

// Reloading: the request checks call ReloadSettings, which looks at the
// file at most once a second (no watcher: no dependency, no goroutine).
// A file with an error keeps the settings Zonewiki has, so a broken edit
// never locks everyone out or opens the wiki; health() reports it.
var ReloadEvery = time.Second

// SettingsChange: what changed, for the log ("Change settings: add user
// carol, alice's password, locale"), names and keys only.
func SettingsChange(old, s *Settings) string {
	changes := userChanges(old, s)
	for _, g := range slices.Sorted(maps.Keys(old.Includes)) {
		if _, still := s.Includes[g]; !still && len(old.Includes[g]) > 0 {
			changes = append(changes, g+" includes no group")
		}
	}
	for _, g := range slices.Sorted(maps.Keys(s.Includes)) {
		if now := s.Includes[g]; !slices.Equal(old.Includes[g], now) {
			if len(now) == 0 {
				changes = append(changes, g+" includes no group")
			} else {
				changes = append(changes, g+" includes "+strings.Join(now, ", "))
			}
		}
	}
	for _, g := range slices.Sorted(maps.Keys(old.Owners)) {
		if len(s.Owners[g]) == 0 {
			changes = append(changes, g+" has no owner")
		}
	}
	for _, g := range slices.Sorted(maps.Keys(s.Owners)) {
		if now := s.Owners[g]; !slices.Equal(old.Owners[g], now) {
			changes = append(changes, g+"'s owners: "+strings.Join(now, ", "))
		}
	}
	for _, c := range []struct {
		key     string
		changed bool
	}{
		{"password", old.PasswordHash != s.PasswordHash},
		{"hosts", !maps.Equal(old.Hosts, s.Hosts)}, {"base-url", old.BaseURL != s.BaseURL},
		{"git-remote", old.GitRemote != s.GitRemote},
		{"noshare", !maps.Equal(old.NoshareTags, s.NoshareTags) || !slices.Equal(old.NoshareFolder, s.NoshareFolder)},
		{"locale", old.Locale != s.Locale}, {"date-format", old.DateFormat != s.DateFormat},
		{"timezone", old.Timezone != s.Timezone},
		{"query-log", old.QueryLog != s.QueryLog},
		{"semantic-min-score", !sameFloat(old.SemanticMinScore, s.SemanticMinScore)},
		{"trusted-proxies", !slices.Equal(old.TrustedProxies, s.TrustedProxies)},
		{"upload-max", old.UploadMax != s.UploadMax}, {"storage-max", old.StorageMax != s.StorageMax},
		{"external-content", !slices.Equal(old.External, s.External)},
		{"notice", old.Notice != s.Notice},
		{"imprint", old.Imprint != s.Imprint}, {"privacy", old.Privacy != s.Privacy},
		{"signup-domains", !slices.Equal(old.SignupDomains, s.SignupDomains)},
		{"signup-role", old.SignupRole != s.SignupRole}, {"signup-approval", old.SignupApproval != s.SignupApproval},
		{"require-email", old.RequireEmail != s.RequireEmail},
		{"mcp-oauth", old.NoOAuth != s.NoOAuth}, {"oauth-log", old.OAuthLog != s.OAuthLog},
		{"clone", old.Clone != s.Clone},
		{"listed-spaces", old.ListedSpaces != s.ListedSpaces},
		{"editor", old.Editor != s.Editor},
	} {
		if c.changed {
			changes = append(changes, c.key)
		}
	}
	if len(changes) == 0 {
		return "Change settings"
	}
	return "Change settings: " + strings.Join(changes, ", ")
}

// userChanges: SettingsChange's part on the users, those removed (A–Z),
// then for each user now (A–Z) whether they were added or what of theirs
// changed: password, MCP tokens, role, groups, shared, disabled.
//
//zone:complex 23
func userChanges(old, s *Settings) []string {
	var changes []string
	for _, name := range slices.Sorted(maps.Keys(old.Users)) {
		if s.Users[name] == nil {
			changes = append(changes, "remove user "+name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		was, now := old.Users[name], s.Users[name]
		switch {
		case was == nil:
			changes = append(changes, "add user "+name)
		case was.PasswordHash != now.PasswordHash:
			changes = append(changes, name+"'s password")
		}
		if was != nil && was.MCPToken != now.MCPToken {
			changes = append(changes, name+"'s MCP token")
		}
		if was != nil && was.MCPReadToken != now.MCPReadToken {
			changes = append(changes, name+"'s read-only MCP token")
		}
		if was != nil && was.Role != now.Role {
			changes = append(changes, name+"'s role")
		}
		if was != nil && !slices.Equal(was.Groups, now.Groups) {
			changes = append(changes, name+"'s groups")
		}
		if was != nil && was.Shared != now.Shared {
			if now.Shared {
				changes = append(changes, name+" is shared")
			} else {
				changes = append(changes, name+" is no longer shared")
			}
		}
		if was != nil && was.Disabled != now.Disabled {
			switch {
			case was.Pending && !now.Pending && !now.Disabled:
				changes = append(changes, "approve "+name)
			case now.Disabled:
				changes = append(changes, "disable "+name)
			default:
				changes = append(changes, "enable "+name)
			}
		}
	}
	return changes
}

func sameFloat(a, b *float64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
