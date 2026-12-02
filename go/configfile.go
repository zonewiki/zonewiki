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
// safePath's reach and, like all of .zone/, out of git: it holds the
// users (account data stays out of git), its MCP tokens only as hashes,
// passwords as PBKDF2 hashes.
package main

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
	_ "time/tzdata" // the timezones by name (loadZone), on a host that has no database of them
	"unicode/utf8"
	"zonewiki/internal/settingsfile"
)

// configName(): the file as messages name it, relative to the wiki.
func configName() string { return stateDirName + "/config" }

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

func (wk *Wiki) configPath() string { return wk.statePath("config") }

// loadZone: the timezone a name of the IANA database means (the binary
// carries the database, so a host without one knows them too). "Local"
// isn't one: it would mean the process's again, which is what unset says.
func loadZone(name string) (*time.Location, error) {
	if name == "Local" || strings.TrimSpace(name) != name {
		return nil, fmt.Errorf("%q isn't a timezone", name)
	}
	return time.LoadLocation(name)
}

// configKeys: the keys outside a [user …] section, in the order `zonewiki
// config check` shows them.
var configKeys = []string{"password", "mcp-token", "mcp-read-token", "hosts", "base-url", "git-remote", "noshare", "locale",
	"date-format", "timezone", "query-log", "semantic-min-score", "trusted-proxies", "upload-max", "storage-max",
	"external-content", "notice", "imprint", "privacy", "no-login", "mcp-oauth", "oauth-log", "signup-domains", "signup-role",
	"signup-approval"}

// hostKeys: the settings that say where a wiki runs, not what it is: its
// names, its proxies, its room, its remote, who answers for it, what its
// host logs (oauth-log). An import leaves them in the archive
// (transfer.go): the host a wiki moves to has its own.
var hostKeys = []string{"hosts", "base-url", "git-remote", "trusted-proxies", "storage-max", "imprint", "privacy", "oauth-log"}

// usersOnlyKeys: the settings an import with --users-only still takes,
// besides the users and the groups: how the wiki reads, which whoever runs
// it lets its people choose. Every other one changes what the host allows
// (what pages may load, who may sign up, whether there is a login), and is
// the host's to set.
var usersOnlyKeys = []string{"noshare", "locale", "date-format", "timezone"}

// userKeys: the keys of a [user …] section.
var userKeys = []string{"password", "mcp-token", "mcp-read-token", "role", "disabled", "email", "email-pending", "pending", "groups", "shared"}

// wikisOwnKeys: the wiki's own login and tokens, which it has only without
// users: with them each user has their own, and the first user ends these.
var wikisOwnKeys = []string{"password", "mcp-token", "mcp-read-token"}

// tokenKey: the settings key of an MCP token: the one that reads and
// changes, or (read) the one that only reads.
func tokenKey(read bool) string {
	if read {
		return "mcp-read-token"
	}
	return "mcp-token"
}

func knownKey(key string) bool { return slices.Contains(configKeys, key) }

// settingsKeys: what the file may set (settingsfile.Parse).
// groupKeys: the keys of a [group …] section: the groups it is made of, and
// the users who say who is in it (owners: a group made in the browser,
// groups.go). Any other is an error, so a file from before can't have meant
// anything by one that comes later (readers: docs/spec/users.md, Groups).
//
// was: the names the group went by before a rename (Zonewiki writes it): its
// folder's history under those names is its own, so it may take one of
// them back, which no other group may (groupNameTaken).
var groupKeys = []string{"includes", "owners", "was"}

var settingsKeys = settingsfile.Keys{Top: configKeys, User: userKeys, UserName: userNameRE,
	Group: groupKeys, GroupName: groupNameRE}

// parseConfig reads the settings file's text (settingsfile.Parse).
func parseConfig(text string) (*settingsfile.File, error) {
	return settingsfile.Parse(configName(), text, settingsKeys)
}

// lineError: what is wrong on a line of the file.
func lineError(n int, format string, args ...any) error {
	return settingsfile.LineError(configName(), n, format, args...)
}

// readConfigFile reads the file at path; a missing file is an empty one
// (nil). Zonewiki warns when others may read it: it holds password hashes and
// tokens.
func readConfigFile(path string) (*settingsfile.File, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", configName(), err)
	}
	return parseConfig(string(b))
}

// warnReadable: the file is readable by others than its owner.
func warnReadable(path string) {
	if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
		logf("%s can be read by others (mode %o): it holds password hashes and tokens. "+
			"Make it the owner's only: chmod 600 %s", configName(), st.Mode().Perm(), path)
	}
}

// Settings: what the file sets, reloaded when it changes; settings() is
// the current one.
type Settings struct {
	PasswordHash     string              // the login gate without users
	MCPToken         string              // /mcp's token without users, as kept (tokenMatches); "": none
	MCPReadToken     string              // the token that only reads, without users, as kept; "": none
	Users            map[string]*User    // users.go; nil: no users
	Includes         map[string][]string // the groups made of groups ([group product] includes = dev, design): what each includes, A–Z
	partOf           map[string][]string // a group, and every group it is in by way of those (joinGroups; groupIn)
	Owners           map[string][]string // a group's owners ([group apollo] owners = anna), A–Z: they say who is in it (groups.go)
	Was              map[string][]string // the names a group went by before ([group artemis] was = apollo): its own to take back
	BaseURL          string              // Zonewiki's address as the user's browser knows it
	QueryLog         bool                // keep search_wiki's queries in .zone/queries.jsonl
	GitRemote        string
	Hosts            map[string]bool // names besides localhost, without port, lowercase
	NoshareTags      map[string]bool
	NoshareFolder    []string
	Locale           string         // a BCP 47 tag for the browser's Intl
	DateFormat       string         // "" or "iso"
	Timezone         string         // an IANA name, as Europe/Vienna; "": the process's (TZ)
	Zone             *time.Location // Timezone's zone, nil when unset (zone)
	SemanticMinScore *float64       // the semantic search's floor; nil: the model's
	TrustedProxies   []netip.Prefix // whose X-Forwarded-For names the client (clientKey); unset: loopback
	UploadMax        int64          // the biggest upload in bytes; 0: 100 MB (uploadMax)
	StorageMax       int64          // what the wiki may hold in bytes (storage.go); 0: no limit
	External         []string       // the hosts pages may load images, media and frames from (externalRE); "*": any
	Notice           string         // a line every page shows at the top, for everyone (layout.html); "": none
	Imprint, Privacy string         // where the wiki's imprint and privacy policy are (legalLink), shown to whoever isn't signed in; "": none
	NoLogin          bool           // no login on purpose, though other devices reach Zonewiki: no first-run page (setup.go)
	SignupDomains    []string       // the mail domains sign-up takes (signup.go), lowercase; none: any
	SignupRole       string         // the role an account made by sign-up gets: roleViewer (default) or roleEditor
	SignupApproval   bool           // an account made by sign-up waits for an admin (pending)
	NoOAuth          bool           // mcp-oauth = no: assistants connect with a static token only (oauth.go)
	OAuthLog         bool           // oauth-log = yes: a line in the log for each request of an MCP client's connect (oauthlog.go)
}

// authOn: the wiki has a login gate, a password or users.
func (s *Settings) authOn() bool { return s.PasswordHash != "" || s.Users != nil }

func (wk *Wiki) settings() *Settings { return wk.current.Load() }

// loadSettings: the settings the file f (nil: none) makes, or what is
// wrong with them. The keys outside a section are read in the order of
// settingParsers, so of several wrong ones the first there is the one told.
func loadSettings(f *settingsfile.File) (*Settings, error) {
	if f == nil {
		f = settingsfile.Empty()
	}
	s := &Settings{Hosts: map[string]bool{}}
	for _, p := range settingParsers {
		if err := p.parse(s, fileSetting(f, p.key)); err != nil {
			return nil, err
		}
	}
	var err error
	if s.Users, err = fileUsers(f); err != nil {
		return nil, err
	}
	if s.Includes, s.Owners, s.Was, err = fileGroups(f); err != nil {
		return nil, err
	}
	s.joinGroups()
	if s.Users != nil {
		// With users each has their own password and token: a shared one
		// would make the user unknown.
		for _, key := range wikisOwnKeys {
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
	return setting{text: v.Value, set: set, where: fmt.Sprintf("%s line %d: %s = ", configName(), v.Line, key)}
}

// settingParser: a key outside a section, and how it goes into the
// settings: parse reads its value into s, or says what is wrong with it.
type settingParser struct {
	key   string
	parse func(s *Settings, v setting) error
}

// settingParsers: every key of configKeys, in the order loadSettings reads
// them (another order than configKeys', which is the one shown): with
// several wrong keys in a file, the first here is the one a message names.
// A key read after another may depend on it (mcp-read-token on mcp-token).
var settingParsers = []settingParser{
	{"password", parsePassword},
	{"mcp-token", parseMCPToken},
	{"mcp-read-token", parseMCPReadToken},
	{"base-url", func(s *Settings, v setting) error { s.BaseURL = strings.TrimRight(v.text, "/"); return nil }},
	{"query-log", yesNo(func(s *Settings) *bool { return &s.QueryLog })},
	{"no-login", yesNo(func(s *Settings) *bool { return &s.NoLogin })},
	{"signup-approval", yesNo(func(s *Settings) *bool { return &s.SignupApproval })},
	{"signup-role", parseSignupRole},
	{"signup-domains", parseSignupDomains},
	{"mcp-oauth", parseMCPOAuth},
	{"oauth-log", yesNo(func(s *Settings) *bool { return &s.OAuthLog })},
	{"git-remote", func(s *Settings, v setting) error { s.GitRemote = v.text; return nil }},
	{"hosts", parseHosts},
	{"noshare", parseNoshareSetting},
	{"locale", parseLocale},
	{"timezone", parseTimezone},
	{"notice", parseNotice},
	{"imprint", legalLinkSetting("imprint", func(s *Settings) *string { return &s.Imprint })},
	{"privacy", legalLinkSetting("privacy", func(s *Settings) *string { return &s.Privacy })},
	{"date-format", parseDateFormat},
	{"semantic-min-score", parseSemanticMinScore},
	{"trusted-proxies", parseTrustedProxies},
	{"upload-max", sizeSetting(func(s *Settings) *int64 { return &s.UploadMax })},
	{"storage-max", sizeSetting(func(s *Settings) *int64 { return &s.StorageMax })},
	{"external-content", parseExternalContent},
}

// parsePassword: the wiki's password hash. Its message, like the tokens',
// shows "…" for the value: a password or token pasted there by mistake
// stays out of the log.
func parsePassword(s *Settings, v setting) error {
	if s.PasswordHash = v.text; v.set {
		if _, _, _, err := parseHash(s.PasswordHash); err != nil {
			return fmt.Errorf("%s… isn't a password hash (%v). Set the password with: zonewiki config passwd",
				v.where, err)
		}
	}
	return nil
}

func parseMCPToken(s *Settings, v setting) error {
	if s.MCPToken = v.text; v.set && !isTokenHash(s.MCPToken) {
		return fmt.Errorf("%s… isn't a token's hash (sha256:<64 hex digits>). Make a token with: "+
			"zonewiki config token", v.where)
	}
	return nil
}

// parseMCPReadToken: after mcp-token, which the token that only reads must
// not be.
func parseMCPReadToken(s *Settings, v setting) error {
	if s.MCPReadToken = v.text; v.set && !isTokenHash(s.MCPReadToken) {
		return fmt.Errorf("%s… isn't a token's hash (sha256:<64 hex digits>). Make a token with: "+
			"zonewiki config token --read", v.where)
	}
	if s.MCPReadToken != "" && s.MCPReadToken == s.MCPToken {
		return fmt.Errorf("%s… is the mcp-token too: the token that only reads would read and change. "+
			"Make a new one with: zonewiki config token --read", v.where)
	}
	return nil
}

// yesNo: the parser of a key that is yes or no (unset or empty: no), kept in
// the field of s that field gives.
func yesNo(field func(s *Settings) *bool) func(*Settings, setting) error {
	return func(s *Settings, v setting) error {
		on := field(s)
		*on = truthy(v.text)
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
		s.SignupRole = roleViewer
	case roleViewer, roleEditor:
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
	if !s.NoOAuth && !truthy(v.text) && v.text != "" {
		return fmt.Errorf("%s%s isn't yes or no.", v.where, v.text)
	}
	return nil
}

// parseHosts: into s.Hosts, which loadSettings makes.
func parseHosts(s *Settings, v setting) error {
	for _, h := range strings.Split(v.text, ",") {
		if strings.TrimSpace(h) != "" {
			s.Hosts[hostName(h)] = true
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
		loc, err := loadZone(s.Timezone)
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
			n, err := parseSize(v.text)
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

// loadsFrom: a page may load from host (a URL's, maybe with a port), as
// the external-content setting says.
func (s *Settings) loadsFrom(host string) bool {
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
			return nil, lineError(u.Line, "%s", reservedNameMsg(u.Name).String())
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
		role := roleEditor
		if v, ok := u.Values["role"]; ok {
			if role = strings.ToLower(v.Value); !slices.Contains(roles, role) {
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
		if truthy(shared.Value) && role == roleAdmin {
			return nil, lineError(shared.Line, "%s is shared and an admin: an account several people sign in to can't be an admin.", u.Name)
		}
		email := u.Values["email"]
		if email.Value != "" && !validEmail(email.Value) {
			return nil, lineError(email.Line, "%s's email %s isn't a mail address.", u.Name, email.Value)
		}
		waiting := u.Values["email-pending"]
		if waiting.Value != "" && !validEmail(waiting.Value) {
			return nil, lineError(waiting.Line, "%s's email-pending %s isn't a mail address.", u.Name, waiting.Value)
		}
		groups, bad := parseGroups(u.Values["groups"].Value)
		if bad != "" {
			return nil, lineError(u.Values["groups"].Line, "%s's group %s isn't a group's name: %s (groups = dev, hiring).", u.Name, bad, msgGroupNameRule.with().String())
		}
		// Waiting for approval, a user is disabled too: every check that
		// keeps a disabled user out keeps them out.
		users[u.Name] = &User{Name: u.Name, PasswordHash: hash.Value, MCPToken: token.Value, MCPReadToken: readToken.Value, Role: role,
			Disabled: truthy(disabled.Value) || truthy(pending.Value), Pending: truthy(pending.Value),
			Email: strings.ToLower(email.Value), EmailPending: strings.ToLower(waiting.Value), Groups: groups, Shared: truthy(shared.Value)}
	}
	return users, nil
}

// fileGroups: the file's [group …] sections: what each group includes and
// who its owners are (nil without any). A group that includes itself, by
// whatever way round, is an error naming the line: who is in it would have
// no answer. An owner who is no user (removed since) is none, and no error:
// removing a user doesn't have to know the groups.
func fileGroups(f *settingsfile.File) (includes, owners, was map[string][]string, err error) {
	if len(f.Groups) == 0 {
		return nil, nil, nil, nil
	}
	includes, owners, was = map[string][]string{}, map[string][]string{}, map[string][]string{}
	for _, g := range f.Groups {
		v := g.Values["includes"]
		named, bad := parseGroups(v.Value)
		if bad != "" {
			return nil, nil, nil, lineError(v.Line, "[group %s] includes %s, which isn't a group's name: %s (includes = dev, design).", g.Name, bad, msgGroupNameRule.with().String())
		}
		includes[g.Name] = named
		if v, set := g.Values["owners"]; set {
			names, bad := parseNames(v.Value)
			if bad != "" {
				return nil, nil, nil, lineError(v.Line, "[group %s] has the owner %s, which isn't a user's name (owners = anna, bo).",
					g.Name, bad)
			}
			if len(names) > 0 {
				owners[g.Name] = names
			}
		}
		if v, set := g.Values["was"]; set {
			names, bad := parseGroups(v.Value)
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

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return tokenHashPrefix + hex.EncodeToString(sum[:])
}

func isTokenHash(kept string) bool {
	h, ok := strings.CutPrefix(kept, tokenHashPrefix)
	_, err := hex.DecodeString(h)
	return ok && len(h) == 64 && err == nil && strings.ToLower(h) == h
}

// tokenMatches: given is the token kept (its hash; a test's may be plain);
// never an empty one.
func tokenMatches(given, kept string) bool {
	if given == "" || kept == "" {
		return false
	}
	if isTokenHash(kept) {
		return subtle.ConstantTimeCompare([]byte(hashToken(given)), []byte(kept)) == 1
	}
	return sameSecret(given, kept)
}

// Reloading: the request checks call reloadSettings, which looks at the
// file at most once a second (no watcher: no dependency, no goroutine).
// A file with an error keeps the settings Zonewiki has, so a broken edit
// never locks everyone out or opens the wiki; health() reports it.
var reloadEvery = time.Second

// startSettings: the settings Zonewiki starts with, and the file's state for
// reloads.
func (wk *Wiki) startSettings(s *Settings) {
	wk.current.Store(s)
	wk.settingsErr.Store(nil)
	wk.reloadMu.Lock()
	wk.lastStat, _ = os.Stat(wk.configPath())
	wk.lastLook = time.Now()
	wk.reloadMu.Unlock()
	if wk.lastStat != nil {
		warnReadable(wk.configPath())
	}
}

// settingsError: why the file's last change wasn't taken ("": it was).
func (wk *Wiki) settingsError() string {
	if e := wk.settingsErr.Load(); e != nil {
		return *e
	}
	return ""
}

func (wk *Wiki) reloadSettings() {
	if s := wk.takeSettings(); s != nil {
		wk.betweenRequests(s)
	}
}

// A request sees one set of settings from its checks to its answer: else
// one whose session was checked against the users before a change could
// be judged by the ones after (a switch from users to a password makes
// private/ an ordinary folder, for a user who no longer has a login). So
// the checks count the requests running (beginRequest, endRequest), and a
// change takes effect only when none is (betweenRequests): at once if none
// is, else when the last one ends, at most drainWait later. Until then the
// requests go on with the settings before, nothing waits for the change.
var drainWait = 10 * time.Second

func (wk *Wiki) beginRequest() {
	wk.flightMu.Lock()
	wk.inFlight++
	wk.flightMu.Unlock()
}

// endRequest: the last request to end puts a change waiting in effect
// itself, under flightMu, so no request begins in between: one that began
// before a goroutine got to it would hold the change up again (an admin's
// next page, right after the one that demoted them, still saw them admin).
func (wk *Wiki) endRequest() {
	wk.flightMu.Lock()
	wk.inFlight--
	var old, s *Settings
	if wk.inFlight == 0 {
		if wk.waiting != nil {
			s, wk.waiting = wk.waiting, nil
			old = wk.current.Swap(s)
		}
		wk.flightDone.Broadcast()
	}
	wk.flightMu.Unlock()
	if s != nil {
		wk.tookSettings(old, s)
	}
}

// betweenRequests puts s in effect once no request is running: now if
// none is, else when the last one ends (endRequest). A goroutine sees to
// it that a request that doesn't end holds it up at most drainWait (it
// then sees the change, as the log says). A change while one waits
// replaces it.
func (wk *Wiki) betweenRequests(s *Settings) {
	wk.flightMu.Lock()
	if wk.inFlight == 0 && wk.waiting == nil {
		old := wk.current.Swap(s)
		wk.flightMu.Unlock()
		wk.tookSettings(old, s)
		return
	}
	already := wk.waiting != nil
	wk.waiting = s
	if !already {
		wk.waits++
	}
	wait := wk.waits
	wk.flightMu.Unlock()
	if already {
		return
	}
	wk.draining.Add(1)
	go func() {
		defer wk.draining.Done()
		timer := time.AfterFunc(drainWait, func() {
			wk.flightMu.Lock()
			wk.flightDone.Broadcast()
			wk.flightMu.Unlock()
		})
		defer timer.Stop()
		deadline := time.Now().Add(drainWait)
		wk.flightMu.Lock()
		// Until endRequest took the change: then this wait is over, also
		// when a later change already started a wait of its own.
		for wk.waiting != nil && wk.waits == wait && wk.inFlight > 0 && time.Now().Before(deadline) {
			wk.flightDone.Wait()
		}
		if wk.waiting == nil || wk.waits != wait {
			wk.flightMu.Unlock()
			return
		}
		if wk.inFlight > 0 {
			logf("a request still running after %s sees the settings change", drainWait)
		}
		s := wk.waiting
		wk.waiting = nil
		old := wk.current.Swap(s)
		wk.flightMu.Unlock()
		wk.tookSettings(old, s)
	}()
}

// tookSettings: what a change in effect does besides (the remote, the
// noshare cache), and its line in the log.
func (wk *Wiki) tookSettings(old, s *Settings) {
	logf("reloaded %s", configName())
	wk.applySettings(old, s)
	// Who has an address, and the wiki's timezone, say when the morning's
	// mail is due: its loop looks again now, and says so in .zone/wake.
	wk.kickDigests()
	by := ""
	if a := wk.settingsAuthor.Swap(nil); a != nil && *a != "" {
		by = " (by " + *a + ")" // a change on the Users tab (changeSettings)
	}
	// The file isn't in git (excludeState): the log is its history, names
	// and keys only, never a value.
	logf("%s%s", settingsChange(old, s), by)
}

// latestSettings: the settings in effect, or the change waiting for the
// requests running.
func (wk *Wiki) latestSettings() *Settings {
	wk.flightMu.Lock()
	defer wk.flightMu.Unlock()
	if wk.waiting != nil {
		return wk.waiting
	}
	return wk.current.Load()
}

// takeSettings: a changed file's settings, to put in effect; nil if the
// file is as it was or has an error.
func (wk *Wiki) takeSettings() (s *Settings) {
	wk.reloadMu.Lock()
	defer wk.reloadMu.Unlock()
	if time.Since(wk.lastLook) < reloadEvery {
		return nil
	}
	wk.lastLook = time.Now()
	path := wk.configPath()
	st, err := os.Stat(path)
	if err != nil {
		st = nil
	}
	if st == nil && wk.lastStat == nil || st != nil && wk.lastStat != nil && os.SameFile(st, wk.lastStat) &&
		st.ModTime().Equal(wk.lastStat.ModTime()) && st.Size() == wk.lastStat.Size() {
		return nil
	}
	if st == nil {
		// Gone (or between an editor's delete and write): keep what Zonewiki
		// has, as taking it away could open the wiki.
		wk.lastStat = nil
		wk.settingsFailed(fmt.Errorf("%s was removed: Zonewiki keeps the settings it had until it is back, or a restart", configName()))
		return nil
	}
	wk.lastStat = st
	f, err := readConfigFile(path)
	if err == nil {
		s, err = loadSettings(f)
	}
	if old := wk.latestSettings(); err == nil && old.authOn() && !s.authOn() {
		// The users (or the password) gone: everyone could get in, and
		// private/ would be an ordinary folder. Only on purpose, a restart.
		err = fmt.Errorf("%s sets no users and no password now, which leaves the wiki without a login "+
			"(and %s/ open to everyone): Zonewiki takes that only at its next start", configName(), usersFolder())
	}
	if err != nil {
		wk.settingsFailed(err)
		return nil
	}
	wk.settingsErr.Store(nil)
	warnReadable(path)
	return s
}

// settingsChange: what changed, for the log ("Change settings: add user
// carol, alice's password, locale"), names and keys only.
func settingsChange(old, s *Settings) string {
	changes := userChanges(old, s)
	for _, g := range sortedKeys(old.Includes) {
		if _, still := s.Includes[g]; !still && len(old.Includes[g]) > 0 {
			changes = append(changes, g+" includes no group")
		}
	}
	for _, g := range sortedKeys(s.Includes) {
		if now := s.Includes[g]; !slices.Equal(old.Includes[g], now) {
			if len(now) == 0 {
				changes = append(changes, g+" includes no group")
			} else {
				changes = append(changes, g+" includes "+strings.Join(now, ", "))
			}
		}
	}
	for _, g := range sortedKeys(old.Owners) {
		if len(s.Owners[g]) == 0 {
			changes = append(changes, g+" has no owner")
		}
	}
	for _, g := range sortedKeys(s.Owners) {
		if now := s.Owners[g]; !slices.Equal(old.Owners[g], now) {
			changes = append(changes, g+"'s owners: "+strings.Join(now, ", "))
		}
	}
	for _, c := range []struct {
		key     string
		changed bool
	}{
		{"password", old.PasswordHash != s.PasswordHash},
		{"mcp-token", old.MCPToken != s.MCPToken}, {"mcp-read-token", old.MCPReadToken != s.MCPReadToken},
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
		{"no-login", old.NoLogin != s.NoLogin},
		{"signup-domains", !slices.Equal(old.SignupDomains, s.SignupDomains)},
		{"signup-role", old.SignupRole != s.SignupRole}, {"signup-approval", old.SignupApproval != s.SignupApproval},
		{"mcp-oauth", old.NoOAuth != s.NoOAuth}, {"oauth-log", old.OAuthLog != s.OAuthLog},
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

// userChanges: settingsChange's part on the users, those removed (A–Z),
// then for each user now (A–Z) whether they were added or what of theirs
// changed: password, MCP tokens, role, groups, shared, disabled.
func userChanges(old, s *Settings) []string {
	var changes []string
	for _, name := range sortedKeys(old.Users) {
		if s.Users[name] == nil {
			changes = append(changes, "remove user "+name)
		}
	}
	for _, name := range sortedKeys(s.Users) {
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

func (wk *Wiki) settingsFailed(err error) {
	msg := err.Error() + " (Zonewiki keeps its settings from before)"
	wk.settingsErr.Store(&msg)
	logf("%s", msg)
}

// applySettings: what changes with the settings beyond reading them: the
// git remote, the noshare cache.
func (wk *Wiki) applySettings(old, s *Settings) {
	if s.GitRemote != old.GitRemote {
		wk.setGitRemote()
	}
	wk.noshareMu.Lock()
	clear(wk.noshareCache)
	wk.noshareMu.Unlock()
	wk.endFormerAdminsLinks(s)
}
