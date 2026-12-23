// Users (docs/spec/users.md): several people on one wiki, each signing in
// with a password of their own and owning a private folder: the settings
// file's [user …] sections (configfile.go).
// Here the users, their roles, the rules of their names, passwords and
// tokens; who of them is a viewer of a public wiki is the wiki's (IsViewer,
// internal/access/users.go). Without them Zonewiki has no users:
// one password (or none) and one MCP token, everything shared.

package people

import (
	"bufio"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
)

// User: one of the users, with the hash of their password and their MCP
// token as kept (its hash, TokenMatches; "": none, /mcp refuses them), their
// role and whether they are disabled (role, disabled in their section).
type User struct {
	Name, PasswordHash, MCPToken string
	MCPReadToken                 string   // their token that only reads, as kept; "": none
	Role                         string   // RoleAdmin, RoleEditor or RoleViewer
	Disabled                     bool     // can't sign in; sessions and token refused
	Pending                      bool     // made by sign-up, waiting for an admin's approval (Disabled too)
	Shared                       bool     // several people sign in as them: password and token are the host's to set (SharedAccount)
	Email                        string   // their mail address, lowercase, confirmed; "": none Zonewiki mails
	EmailPending                 string   // an address set in the browser that its owner hasn't confirmed yet (email.go)
	Groups                       []string // the groups their section names (groups = dev, hiring), A–Z
	// In: every group they are in, A–Z: those their section names, and the
	// groups made of those ([group product] includes = dev: JoinGroups).
	In []string
}

// NoGroupsWord: what no group is called, though it matches GroupNameRE: a
// task list "for everyone" is a shared list (cleanGroup), and everyone
// on a member list every user, so a group of the name would be read as
// everyone. ParseGroups takes it as no group's name, so every door that
// makes, renames or names a group refuses it, and so does the settings
// file.
const NoGroupsWord = "everyone"

// NoGroupsName: word (as ParseGroups reads one: a leading @, any case) is
// the name no group may have (NoGroupsWord).
func NoGroupsName(word string) bool {
	return strings.ToLower(strings.TrimPrefix(word, "@")) == NoGroupsWord
}

// GroupNameKept: name is one no group may have, though it matches
// GroupNameRE: private, main, everyone and admins stand for the personal
// place, the main space, every user and the admins wherever a space or a
// member list is named, so a group of such a name would be read as one of
// them; shared once named the main space's lists (SharedWord), and a
// list's address that holds it is still no space's. Every door that makes a group or renames one refuses them (for
// everyone ParseGroups already does), and a change of the settings file
// that makes one is not written (saveConfig); a group of such a name
// already in the file stops the upgrade instead (groupStops).
func GroupNameKept(name string) bool {
	switch name {
	case "private", place.MainSpaceFile, NoGroupsWord, place.AdminsEntry, place.SharedWord: // "private", "main": in:private, in:main, the asker's own place and the main space
		return true
	}
	return false
}

// GroupNameWhy: why word, which ParseGroups gave as bad, is no group's
// name: the name no group may have, or not one at all.
func GroupNameWhy(word string) said.Said {
	if NoGroupsName(word) {
		return msgGroupNameEveryone.With(word)
	}
	return MsgGroupNameInvalid.With(word, MsgGroupNameRule.With())
}

// ParseGroups: the groups a groups value names (commas or spaces between
// them, a leading @ allowed), cleaned, A–Z, each once; the first word that
// is no group's name (NoGroupsWord among them) as bad.
func ParseGroups(value string) (groups []string, bad string) {
	for _, w := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		name := strings.ToLower(strings.TrimPrefix(w, "@"))
		if !place.GroupNameRE.MatchString(name) || name == NoGroupsWord {
			return nil, w
		}
		if !slices.Contains(groups, name) {
			groups = append(groups, name)
		}
	}
	slices.Sort(groups)
	return groups, ""
}

// ParseNames: the users a value names (commas or spaces between them, a
// leading @ allowed), lowercase, A–Z, each once; the first word that is no
// user's name as bad. Whether there is such a user is the caller's.
func ParseNames(value string) (names []string, bad string) {
	for _, w := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		name := strings.ToLower(strings.TrimPrefix(w, "@"))
		if !place.UserNameRE.MatchString(name) {
			return nil, w
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, ""
}

// OwnerOf: user is an owner of group (owners in its section), and can use
// the wiki.
func (s *Settings) OwnerOf(user, group string) bool {
	u := s.Users[user]
	return u != nil && !u.Disabled && slices.Contains(s.Owners[group], user)
}

// DirectMembers: the users whose section names group (not those in it by
// way of a group it is made of), disabled ones too, A–Z: what an owner's
// field lists and sets.
func (s *Settings) DirectMembers(group string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		if slices.Contains(s.Users[name].Groups, group) {
			out = append(out, name)
		}
	}
	return out
}

// GroupsOf: the groups user is in, by whatever way (User.In), A–Z: none for
// who is no user or can't use the wiki (disabled). What asks "which groups
// are theirs" asks here, as MemberOf answers for one.
func (s *Settings) GroupsOf(user string) []string {
	if u := s.Users[user]; u != nil && !u.Disabled {
		return u.In
	}
	return nil
}

// MemberOf: user is in group (named on them, or by way of a group it is
// made of), and can use the wiki (not disabled).
func (s *Settings) MemberOf(user, group string) bool {
	return slices.Contains(s.GroupsOf(user), group)
}

// JoinGroups works out, once for these settings, which groups each user is
// in (User.In): CanSee and a list's members ask for every page and task.
func (s *Settings) JoinGroups() {
	// madeOf: the groups that include a group, directly.
	madeOf := map[string][]string{}
	for _, g := range slices.Sorted(maps.Keys(s.Includes)) {
		for _, in := range s.Includes[g] {
			madeOf[in] = append(madeOf[in], g)
		}
	}
	// through: groups, and every group that includes one of them, by
	// whatever way.
	through := func(groups []string) []string {
		in := slices.Clone(groups)
		for i := 0; i < len(in); i++ { // in grows while it is walked
			for _, g := range madeOf[in[i]] {
				if !slices.Contains(in, g) {
					in = append(in, g)
				}
			}
		}
		slices.Sort(in)
		return in
	}
	for _, u := range s.Users {
		u.In = through(u.Groups)
	}
	s.partOf = map[string][]string{}
	for g := range madeOf {
		s.partOf[g] = through([]string{g})
	}
}

// groupIn: the group outer includes the group inner, directly or by way of
// others, so whoever is in inner is in outer, now and whoever joins (a
// group is not in itself).
func (s *Settings) groupIn(inner, outer string) bool {
	return inner != outer && slices.Contains(s.partOf[inner], outer)
}

// Groups: every group there is, A–Z: those a user is in, and those the
// settings file has a section for.
func (s *Settings) Groups() []string {
	seen := map[string]bool{}
	for g := range s.Includes {
		seen[g] = true
	}
	for _, u := range s.Users {
		for _, g := range u.In {
			seen[g] = true
		}
	}
	out := slices.AppendSeq(make([]string, 0, len(seen)), maps.Keys(seen)) // [], never nil, as before
	slices.Sort(out)
	return out
}

// isGroup: name is a group there is (groups), or one a group is said to
// include: what a list's For may name (a name no group has would be taken
// for good by the list, GroupNameTaken).
func (s *Settings) isGroup(name string) bool {
	if slices.Contains(s.Groups(), name) {
		return true
	}
	for _, in := range s.Includes {
		if slices.Contains(in, name) {
			return true
		}
	}
	return false
}

// GroupMembers: the users in group who can use the wiki, A–Z: worked out
// once for these settings (Settings.people); a copy, the caller's.
func (s *Settings) GroupMembers(group string) []string {
	return slices.Clone(s.People().groups[group])
}

// The roles (docs/spec/users.md): an admin manages the users and does what
// an editor does; an editor changes what the spaces they are in let them
// write (a space's list may say reads); a viewer reads what the spaces they
// are in hold and changes nothing.
const (
	RoleAdmin  = "admin"
	RoleEditor = "editor"
	RoleViewer = "viewer"
)

// Roles: the roles a user may have, in the order the users' page offers
// them; a role the settings file or a command names is one of them.
var Roles = []string{RoleAdmin, RoleEditor, RoleViewer}

// WithArticle: "an admin", "an editor", "a viewer".
func WithArticle(role string) string {
	if role == RoleViewer {
		return "a " + role
	}
	return "an " + role
}

// IsAdmin: name is an admin, and not disabled.
func (s *Settings) IsAdmin(name string) bool {
	u := s.Users[name]
	return u != nil && !u.Disabled && u.Role == RoleAdmin
}

// SharedAccount: name is an account several people sign in to (shared =
// yes in their section, docs/spec/users.md): whoever knows its password is
// many people, so its password and its MCP token are set on the host
// (zonewiki user passwd, token), never in the browser, where any one of
// them would lock the others out.
func (s *Settings) SharedAccount(name string) bool {
	u := s.Users[name]
	return u != nil && u.Shared
}

// reservedNames: what no user is called: where a task's assignee is named,
// "me" is whoever is signed in and "none" no one (docs/spec/users.md,
// Assigning tasks). The settings file is refused with one (fileUsers); the
// doors that take a new name say so before they write (zonewiki user add,
// an invite, a sign-up, the first-run page).
var reservedNames = map[string]bool{"me": true, "none": true, VisitorAuthor: true}

// UserNameKept: name is one no new user may have, as reservedNames, but
// one a user made before it was kept may still have (the settings file
// takes it): everyone and admins, which a space's member list reads as
// every user and the admins, so a user of such a name could never be named
// in one, and nothing done to them may touch such an entry (entryNames).
// private and main stay users' names: a personal space's folder starts
// with ~, and an entry names no place. Every door that makes a user refuses
// both (NewUserNameRefused), and so does a change of the settings file
// that makes one (saveConfig).
func UserNameKept(name string) bool { return name == place.EveryoneEntry || name == place.AdminsEntry }

// NewUserNameRefused: a new user may not be called name (reservedNames,
// UserNameKept); ReservedNameMsg says why.
func NewUserNameRefused(name string) bool { return reservedNames[name] || UserNameKept(name) }

// ReservedNameMsg: why name can't be a user's.
func ReservedNameMsg(name string) said.Said {
	switch {
	case name == VisitorAuthor:
		return msgUserNameVisitor.With(name, VisitorAuthor)
	case UserNameKept(name):
		return msgUserNameKept.With(name)
	}
	return msgUserNameReserved.With(name)
}

// Assignable: a task can be assigned to name: a user who isn't disabled or
// waiting for approval, isn't a viewer (who couldn't complete it), and
// isn't called by a reserved name.
func (s *Settings) Assignable(name string) bool {
	u := s.Users[name]
	return u != nil && !u.Disabled && !u.Pending && u.Role != RoleViewer
}

// NotAssignable: why a task can't be assigned to name.
func (s *Settings) NotAssignable(name string) said.Said {
	u := s.Users[name]
	switch {
	case u == nil:
		return msgTaskAssigneeNotUser.With(name)
	case u.Pending:
		return msgTaskAssigneePending.With(name)
	case u.Disabled:
		return msgTaskAssigneeDisabled.With(name)
	}
	return msgTaskAssigneeViewer.With(name)
}

// AssignableUsers: the names of the users a task can be assigned to, A–Z.
func (s *Settings) AssignableUsers() []string {
	names := []string{}
	for name := range s.Users {
		if s.Assignable(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// HasAdmin: some user is an admin, and not disabled.
func (s *Settings) HasAdmin() bool {
	for name := range s.Users {
		if s.IsAdmin(name) {
			return true
		}
	}
	return false
}

// KeepsAdmin: the change from old to s doesn't leave a wiki that had an
// admin without one (removing, demoting or disabling the last): nil, or
// why not. Settings without users are no such change: the reload and the
// start refuse them on a named wiki (loginTakenAway, StartKind).
func KeepsAdmin(old, s *Settings) error {
	if old.HasAdmin() && s.Users != nil && !s.HasAdmin() {
		return errors.New("that leaves the wiki without an admin. Make another user admin first " +
			"(zonewiki user role NAME admin).")
	}
	return nil
}

// Passwords are kept as PBKDF2-SHA256 hashes, "pbkdf2-sha256:<iterations>:
// <salt>:<hash>" (base64 without padding): Go's own crypto, no dependency.
const (
	hashScheme     = "pbkdf2-sha256"
	hashIterations = 600_000 // OWASP's recommendation for PBKDF2-SHA256
	testIterations = 1000    // a new hash's in a test binary (iterationsOfANew)
	hashLen        = 32
)

// iterationsOfANew: the rounds a new hash gets: few in a binary go test
// built (testing.Testing), whose setups hash thousands of passwords, or
// hashIterations. The linker says which it is, when the binary is built: no
// setting or environment variable is read for it.
// TestOnlyATestHashesWithFewRounds holds who asks, not what else
// HashPassword might do with the number.
func iterationsOfANew(inTests bool) int {
	if inTests {
		return testIterations
	}
	return hashIterations
}

// keySlots bounds the PBKDF2 derivations running at once, wiki-wide (a
// check and a new hash alike): each takes a core for its 600,000 rounds,
// and clients guessing from many addresses, each with its free tries,
// could otherwise keep every core busy. Half the cores, at least one: a
// try past them waits its turn, briefly, rather than fail.
var keySlots = make(chan struct{}, max(1, runtime.NumCPU()/2))

// KeysDerived counts the key derivations, for the tests that a login
// checks one password whatever the account's state (TestOneCheckATry).
var KeysDerived atomic.Int64

// deriveKey: pbkdf2.Key with SHA-256, in one of the keySlots.
func deriveKey(password string, salt []byte, iterations, length int) ([]byte, error) {
	KeysDerived.Add(1)
	keySlots <- struct{}{}
	defer func() { <-keySlots }()
	return pbkdf2.Key(sha256.New, password, salt, iterations, length)
}

// HashPassword: how a password is kept: PBKDF2 with SHA-256 over a new random
// salt, hashIterations rounds (few in tests: iterationsOfANew), written as
// pbkdf2-sha256:<iterations>:<salt>:<key> (base64). It waits for one of the
// keySlots, and takes a core for a moment.
func HashPassword(password string) string {
	return hashPassword(password, iterationsOfANew(testing.Testing()))
}

// hashPassword: HashPassword with so many rounds.
func hashPassword(password string, iterations int) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key, _ := deriveKey(password, salt, iterations, hashLen)
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("%s:%d:%s:%s", hashScheme, iterations, b64(salt), b64(key))
}

// PasswordStamp: what is kept of a password's hash by what must end when
// the password changes (a session, a login code, a reset link): a MAC of
// it under key, which tells nothing of the hash. The hash has a salt of its
// own, so even the same password set again makes a new one.
func PasswordStamp(key []byte, hash string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("password:" + hash))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:16]
}

// parseHash: the parts of a password's hash as HashPassword writes it, or
// what is wrong with it: a settings file whose hash doesn't parse is
// refused when it is read.
func parseHash(h string) (iterations int, salt, key []byte, err error) {
	parts := strings.Split(h, ":")
	if len(parts) != 4 || parts[0] != hashScheme {
		return 0, nil, nil, errors.New("not " + hashScheme + ":<iterations>:<salt>:<hash>")
	}
	if iterations, err = strconv.Atoi(parts[1]); err != nil || iterations < 1 {
		return 0, nil, nil, errors.New("bad iteration count")
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[2])
	key, err2 := base64.RawStdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(salt) == 0 || len(key) == 0 {
		return 0, nil, nil, errors.New("bad base64")
	}
	return iterations, salt, key, nil
}

// CheckPassword: password is the one hash was made from.
func CheckPassword(password, hash string) bool {
	iterations, salt, key, err := parseHash(hash)
	if err != nil {
		return false
	}
	got, err := deriveKey(password, salt, iterations, len(key))
	return err == nil && subtle.ConstantTimeCompare(got, key) == 1
}

// A wrong user name costs the same time as a wrong password, so timing
// doesn't tell which names exist. Only its iterations make that time, so its
// salt and key are zeros: made by HashPassword, it cost every start of Zonewiki
// the 600,000 rounds, most of a sleeping wiki's wake.
var dummyHash = dummyHashOf(iterationsOfANew(testing.Testing()))

// dummyHashOf: the dummy hash with so many rounds.
func dummyHashOf(iterations int) string {
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("%s:%d:%s:%s", hashScheme, iterations, b64(make([]byte, 16)), b64(make([]byte, hashLen)))
}

// Authenticate: the user name names (nil if none) and whether password is
// theirs, in one check: a disabled user is returned too (the login says
// they are disabled, only to whoever knows their password). A name with
// an @ is a mail address, naming whoever confirmed it (UserByEmail); an
// unknown one costs the dummy check as an unknown name does. Asked of s,
// the one set the login answers from.
func (s *Settings) Authenticate(name, password string) (named *User, right bool) {
	u := s.Users[strings.ToLower(strings.TrimSpace(name))]
	if strings.Contains(name, "@") {
		u = s.UserByEmail(name)
	}
	if u == nil {
		CheckPassword(password, dummyHash)
		return nil, false
	}
	return u, CheckPassword(password, u.PasswordHash)
}

// UserByEmail: the user whose confirmed address (email) addr is, case
// and surrounding spaces aside; nil for none, for "" and for an address
// that waits to be confirmed (email-pending), which names no one. The
// login takes it in place of a user name, and sign-up asks it whether an
// address has an account; the settings file gives an address to one user
// at most (addressesOwnedOnce).
func (s *Settings) UserByEmail(addr string) *User {
	for _, u := range s.Users {
		if SameEmail(u.Email, addr) {
			return u
		}
	}
	return nil
}

// PasswordMin: the fewest characters of a password, set on a page or by a
// command (AskPassword).
const PasswordMin = 8

// AskPassword asks for a new password twice; false (and why, on stderr) if
// none was given, it is shorter than PasswordMin (as on the pages that set
// one) or the two differ.
func AskPassword(stdin io.Reader, stderr io.Writer) (string, bool) {
	in := bufio.NewReader(stdin)
	read := func(prompt string) (string, bool) {
		fmt.Fprint(stderr, prompt)
		line, err := in.ReadString('\n')
		fmt.Fprintln(stderr)
		if err != nil && line == "" {
			return "", false
		}
		return strings.TrimRight(line, "\r\n"), true
	}
	password, ok := read("Password: ")
	if !ok || password == "" {
		fmt.Fprintln(stderr, "No password given.")
		return "", false
	}
	if utf8.RuneCountInString(password) < PasswordMin {
		fmt.Fprintf(stderr, "Choose a password of at least %d characters.\n", PasswordMin)
		return "", false
	}
	if again, ok := read("Again: "); !ok || again != password {
		fmt.Fprintln(stderr, "The passwords differ.")
		return "", false
	}
	return password, true
}

// EchoOff stops a terminal on stdin from showing what is typed, with stty
// (no terminal package: Zonewiki keeps to its few dependencies); the returned
// function turns it back on. Not a terminal (a pipe, run.sh's container):
// nothing to do.
func EchoOff() func() {
	st, err := os.Stdin.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return func() {}
	}
	stty := func(arg string) {
		cmd := exec.Command("stty", arg)
		cmd.Stdin = os.Stdin
		_ = cmd.Run()
	}
	stty("-echo")
	return func() { stty("echo") }
}

// CanBeTold: name is a user who can be told something: not disabled, not
// waiting for approval. A viewer too: they read pages, and can be named on
// one.
func (s *Settings) CanBeTold(name string) bool {
	u := s.Users[name]
	return u != nil && !u.Disabled && !u.Pending
}

// The kinds of mail a user can turn on (Settings, Notifications): a task
// given to them, a mention of them (in a task, or on a page: news's mentions.go),
// a comment on a task they have, gave or follow, and the morning's mail (news's digest.go: what is new for them, the
// watched pages that changed, what is due). Those turned on are in their
// watch file (Watched.Mail). None is turned on until they do it.
var MailKinds = []string{"assigned", "mentioned", "comments", "digest"}

// MailChoices: the kinds of mail user can have, in MailKinds' order: all of
// them for one a task can be given to; a mention's and the morning's for a
// viewer, whom nothing is given (theirs tell of pages: one that names
// them, those they watch), but not for an account several people sign in
// to; none for anyone else (a disabled user, one waiting for approval).
func (s *Settings) MailChoices(user string) []string {
	switch u := s.Users[user]; {
	case u == nil:
		return nil
	case s.Assignable(user):
		return MailKinds
	case s.MayViewerDigest(user) && !u.Shared:
		return []string{"mentioned", "digest"}
	}
	return nil
}

// MayViewerDigest: user is a viewer who can have the morning's mail, of
// the pages they watch: one who isn't disabled or waiting for approval.
func (s *Settings) MayViewerDigest(user string) bool {
	u := s.Users[user]
	return u != nil && u.Role == RoleViewer && !u.Disabled && !u.Pending
}
