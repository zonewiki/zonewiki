// Connections (docs/spec/mcp.md, Connections): an assistant a user let in
// through OAuth (oauth.go). Each has an access token (an hour) and a
// refresh token (replaced at every use), kept only as hashes in
// .zone/grants (owner only, not committed: state, like the links), with
// whose it is, the client's name and where its answer went. The static MCP
// token stays in the settings file; these change by the hour, and a change
// here is no change of the settings. The authorization codes a connection
// is made with are kept in memory (AuthCode).

package wiki

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/oplog"
	"zonewiki/internal/settingsfile"
)

// How long a connection's tokens work: an access token an hour, a refresh
// token until it is used (a new one follows), at most refreshLifetime
// unused.
const (
	AccessLifetime  = time.Hour
	refreshLifetime = 90 * 24 * time.Hour
)

// Grant: a connection as .zone/grants keeps it.
type Grant struct {
	ID             string    `json:"id"`
	User           string    `json:"user"`        // whose it is; "": the wiki's (no users)
	Client         string    `json:"client"`      // the client's name, as it gave it
	ClientHash     string    `json:"client_hash"` // HashToken of its client id: only it refreshes
	Redirect       string    `json:"redirect"`    // the host its answer went to
	Less                     // what its user gave it less than they have
	Made           time.Time `json:"made"`            // when it was allowed
	Used           string    `json:"used"`            // the day it last called /mcp or refreshed
	Access         string    `json:"access"`          // HashToken of the access token
	AccessExpires  time.Time `json:"access_expires"`  //
	Refresh        string    `json:"refresh"`         // HashToken of the refresh token
	PrevRefresh    string    `json:"refresh_before"`  // the one before: seen again, it was copied
	RefreshExpires time.Time `json:"refresh_expires"` //
}

// ClientName: the name a client gave, as Zonewiki shows it: one line, short.
// None, or what an MCP token's commits name (TokenVia), is noClientName:
// a client can't make its changes read as a token's.
func ClientName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}), " ")
	if utf8.RuneCountInString(name) > ClientNameMost {
		name = string([]rune(name)[:ClientNameMost])
	}
	if name == "" || strings.EqualFold(name, TokenVia) {
		return noClientName
	}
	return name
}

// ClientNameMost: how long a client's name may be, in characters.
const ClientNameMost = 80

// noClientName: what a client that gave no name is called.
const noClientName = "An MCP client"

// Less: what a connection was given less than its user has, as its user
// chose when they let it in (oauth.go): all zero, it acts as they do.
type Less struct {
	ReadOnly  bool      `json:"read_only"`  // it reads and changes nothing
	NoPrivate bool      `json:"no_private"` // their private pages, notes and tasks aren't there for it
	Spaces    *[]string `json:"spaces"`     // of their spaces only these, by name, the main space's MainSpaceName (nil: all of them, also one they join later)
}

// MainSpaceName: the main space's name in a connection's limit (Less.Spaces,
// the form's choices), as in .zone/spaces/: no made space is called so.
const MainSpaceName = mainSpaceFile

// AuthCode: an authorization code, for a minute and one use, in memory (a
// restart drops the few that are open). Used, it is remembered a while
// longer (spentFor), with the connection made with it: one used again was
// copied, and the connection is ended (RFC 6749, 4.1.2).
type AuthCode struct {
	User, Client, ClientHash, RedirectURI, RedirectHost, Challenge string
	Less                                                           Less // what was allowed less than the user has
	Expires                                                        time.Time
	Taken                                                          bool   // used once: no code any more
	Grant                                                          string // the connection made with it ("" while it is made, or none was)
	Again                                                          bool   // used again while its connection was made
}

// Asker: user through a connection that was given l less: who asks with
// its token.
func (l Less) Asker(user string) Asker {
	a := Asker{Name: user, ReadOnly: l.ReadOnly, NoPrivate: l.NoPrivate}
	if l.Spaces != nil {
		a = a.WithSpaces(*l.Spaces)
	}
	return a
}

// UnmarshalJSON: a connection as .zone/grants keeps it. One kept before
// spaces (a key "groups" and no key "spaces") named only made spaces, by
// the names their groups had, and reached the main space whatever it
// named: it is read as those spaces and the main space, so it neither
// loses nor gains, and written back as spaces at the next change of the
// file. A group's name in "groups" that no space can have (private,
// admins, everyone: not spaceName) reached no space, and is dropped as
// read, so the limit written back reads the same. "groups" null, or
// neither key, is every space, as it was; no other value of either is
// read as every space (one that can't be read fails the file, and then no
// connection is let in: ReadGrants, GrantOf), nor is a name no space can
// have (spaceName, or main) in "spaces", nor one no group can have
// (GroupNameRE) in "groups", such as one holding a blank.
func (g *Grant) UnmarshalJSON(b []byte) error {
	type kept Grant // without this method
	var k struct {
		kept
		Groups *[]string `json:"groups"`
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return err
	}
	*g = Grant(k.kept)
	if g.Spaces != nil {
		for _, name := range *g.Spaces {
			if name != MainSpaceName && !spaceName(name) {
				return fmt.Errorf("a connection is given %q, which is no space's name", name)
			}
		}
	}
	if g.Spaces == nil && k.Groups != nil {
		spaces := []string{MainSpaceName}
		for _, name := range *k.Groups {
			if !GroupNameRE.MatchString(name) {
				return fmt.Errorf("a connection is given the group %q, which is no group's name", name)
			}
			if spaceName(name) {
				spaces = append(spaces, name)
			}
		}
		slices.Sort(spaces)
		spaces = slices.Compact(spaces)
		g.Spaces = &spaces
	}
	return nil
}

// ReachSaid: what user's connection that sees less than they do does see,
// in words for the page ("the spaces Wiki, Recipes; your private pages,
// notes and tasks"), the spaces by their titles, the main space first; ""
// when it sees all they do. A space named in the limit that user isn't in
// now (one they left, one an old group's name reaches) is counted, not
// named: its title is for its members ("the space Wiki and 1 space you're
// not in").
func (wk *Wiki) ReachSaid(user Asker, l Less) string {
	if !l.NoPrivate && l.Spaces == nil {
		return ""
	}
	var parts []string
	switch {
	case l.Spaces == nil:
		parts = append(parts, "your spaces")
	case len(*l.Spaces) > 0:
		var titles []string
		notIn := 0
		for _, name := range *l.Spaces {
			switch {
			case name == MainSpaceName && wk.Sees(Everyone(), user):
				titles = append([]string{wk.mainTitle()}, titles...)
			case name != MainSpaceName && wk.Sees(spacePlace(name), user):
				title := name
				if sp, ok := wk.Space(name); ok {
					title = sp.Title
				}
				titles = append(titles, title)
			default:
				notIn++
			}
		}
		var said string
		if len(titles) > 0 {
			said = map[bool]string{true: "the space ", false: "the spaces "}[len(titles) == 1] + strings.Join(titles, ", ")
		}
		if notIn > 0 {
			if said != "" {
				said += " and "
			}
			said += fmt.Sprintf("%d %s you're not in", notIn, map[bool]string{true: "space", false: "spaces"}[notIn == 1])
		}
		parts = append(parts, said)
	}
	if !l.NoPrivate {
		parts = append(parts, "your private pages, notes and tasks")
	}
	if len(parts) == 0 {
		return "no space, only the wiki's guide"
	}
	return strings.Join(parts, "; ")
}

// Beyond: l gives something had doesn't: it changes where had only reads,
// has the private place had hadn't, or a space had hadn't, the main space
// as any other (every space, also one joined later, where had named some).
// What its user may take away without the password, and give only with
// it.
func (l Less) Beyond(had Less) bool {
	switch {
	case had.ReadOnly && !l.ReadOnly, had.NoPrivate && !l.NoPrivate:
		return true
	case had.Spaces == nil:
		return false
	case l.Spaces == nil:
		return true
	}
	for _, name := range *l.Spaces {
		if !slices.Contains(*had.Spaces, name) {
			return true
		}
	}
	return false
}

// respace: l with the spaces names called to in its Spaces; to "": they
// ended, and go, so "only them" is no space (an empty list, never nil,
// which would be every space). nil, every space, stays nil.
func (l Less) respace(names []string, to string) Less {
	if l.Spaces == nil {
		return l
	}
	out := []string{}
	for _, name := range *l.Spaces {
		if slices.Contains(names, name) {
			if name = to; name == "" {
				continue
			}
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	l.Spaces = &out
	return l
}

// regroupGrants gives every stored limit that names one of the spaces
// names (the connections in .zone/grants, the open authorization codes)
// the space to instead (respace; "": none, they ended: a limit of only
// those spaces becomes no space, never every one). A wiki that never had a
// connection has no file, and gets none. A group's rename or end is no
// space's, and touches no limit.
func (wk *Wiki) regroupGrants(names []string, to string) error {
	wk.AuthCodes.Lock()
	for hash, c := range wk.AuthCodes.ByHash {
		c.Less = c.Less.respace(names, to)
		wk.AuthCodes.ByHash[hash] = c
	}
	wk.AuthCodes.Unlock()
	if _, err := os.Stat(wk.grantsPath()); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return wk.changeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			grants[i].Less = grants[i].Less.respace(names, to)
		}
		return grants, nil
	})
}

func (wk *Wiki) grantsPath() string { return wk.StatePath("grants") }

// ReadGrants: the connections whose refresh token hasn't expired, oldest
// first. The slice is the cache's: not to be changed.
func (wk *Wiki) ReadGrants() ([]Grant, error) {
	path := wk.grantsPath()
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stamp := fmt.Sprint(st.ModTime().UnixNano(), " ", st.Size())
	wk.grantsCache.Lock()
	defer wk.grantsCache.Unlock()
	if wk.grantsCache.path != path || wk.grantsCache.stamp != stamp {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var all []Grant
		if err := json.Unmarshal(b, &all); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(StateDirIn(wk.Cfg.Data))+"/grants", err)
		}
		wk.grantsCache.path, wk.grantsCache.stamp, wk.grantsCache.all = path, stamp, all
	}
	live := make([]Grant, 0, len(wk.grantsCache.all))
	for _, g := range wk.grantsCache.all {
		if wk.Now().Before(g.RefreshExpires) {
			live = append(live, g)
		}
	}
	return live, nil
}

// changeGrants reads the connections, lets change edit them, and writes
// them back whole (expired ones gone), owner-only.
func (wk *Wiki) changeGrants(change func(grants []Grant) ([]Grant, error)) error {
	wk.grantsMu.Lock()
	defer wk.grantsMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(wk.grantsPath()), 0o777); err != nil {
		return err
	}
	unlock, err := LockFile(wk.grantsPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	grants, err := wk.ReadGrants()
	if err != nil {
		return err
	}
	if grants, err = change(slices.Clone(grants)); err != nil {
		return err
	}
	if grants == nil {
		grants = []Grant{}
	}
	b, _ := json.MarshalIndent(grants, "", "  ")
	err = settingsfile.Write(wk.grantsPath(), string(b)+"\n")
	wk.grantsCache.Lock()
	wk.grantsCache.stamp = "" // read again: the file is new
	wk.grantsCache.Unlock()
	return err
}

// ErrNoGrant: the token belongs to no connection (wrong, expired, revoked:
// the same).
var ErrNoGrant = errors.New("no such connection")

// SameHash: a and b are the same hash, compared in constant time, so how long
// it takes says nothing of where they differ; an empty one is the same as
// none.
func SameHash(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (wk *Wiki) grantDay() string { return wk.Now().Format("2006-01-02") }

// GrantTokens: a connection's new pair of tokens, to hand out once.
type GrantTokens struct{ Access, Refresh string }

// renew gives g a new pair of tokens; the refresh token before is
// remembered.
func (g *Grant) renew(wk *Wiki) GrantTokens {
	t := GrantTokens{NewToken(), NewToken()}
	g.PrevRefresh = g.Refresh
	g.Access, g.AccessExpires = HashToken(t.Access), wk.Now().Add(AccessLifetime).UTC().Truncate(time.Second)
	g.Refresh, g.RefreshExpires = HashToken(t.Refresh), wk.Now().Add(refreshLifetime).UTC().Truncate(time.Second)
	g.Used = wk.grantDay()
	return t
}

// NewGrant: a connection of user's for the client (its name, the hash of
// its id, the host its answer goes to; l: what it is given less than user
// has), its first tokens, and its id. may: the user may still have one,
// asked under the connections' lock (else ErrNoGrant), so a removal that
// ends the user's connections after it (RevokeGrantsOf) ends this one too.
func (wk *Wiki) NewGrant(user, client, clientHash, redirect string, l Less, may func(user string) bool) (GrantTokens, string, error) {
	g := Grant{ID: NewToken()[:16], User: user, Client: client, ClientHash: clientHash, Redirect: redirect, Less: l,
		Made: wk.Now().UTC().Truncate(time.Second)}
	t := g.renew(wk)
	g.PrevRefresh = ""
	return t, g.ID, wk.changeGrants(func(grants []Grant) ([]Grant, error) {
		if !may(user) {
			return nil, ErrNoGrant
		}
		return append(grants, g), nil
	})
}

// RefreshGrant: the connection's next pair of tokens for the refresh token
// given by the client (clientHash). A refresh token used a second time was
// copied (the client, or a thief, has a newer one): the connection ends.
// may: the user may still have one (else nothing changes).
func (wk *Wiki) RefreshGrant(refresh, clientHash string, may func(user string) bool) (t GrantTokens, user string, err error) {
	hash := HashToken(refresh)
	reused := false
	err = wk.changeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			g := &grants[i]
			switch {
			case SameHash(g.Refresh, hash) && SameHash(g.ClientHash, clientHash):
				if !may(g.User) {
					return nil, ErrNoGrant
				}
				t, user = g.renew(wk), g.User
				return grants, nil
			case SameHash(g.PrevRefresh, hash):
				reused = true
				oplog.Logf("connection %s (%s, %s): a refresh token was used twice; the connection is ended",
					g.ID, g.Client, userLabel(g.User))
				return slices.Delete(grants, i, i+1), nil
			}
		}
		return nil, ErrNoGrant
	})
	if reused {
		return GrantTokens{}, "", ErrNoGrant
	}
	return t, user, err
}

func userLabel(user string) string {
	if user == "" {
		return "the wiki's"
	}
	return user + "'s"
}

// GrantOf: the connection the access token belongs to, nil if none (wrong
// or expired). The day it is used is kept, once a day.
func (wk *Wiki) GrantOf(access string) *Grant {
	if access == "" {
		return nil
	}
	grants, err := wk.ReadGrants()
	if err != nil {
		oplog.Logf("%v", err)
		return nil
	}
	hash := HashToken(access)
	for i := range grants {
		g := grants[i]
		if !SameHash(g.Access, hash) || !wk.Now().Before(g.AccessExpires) {
			continue
		}
		if g.Used != wk.grantDay() {
			err := wk.changeGrants(func(grants []Grant) ([]Grant, error) {
				for i := range grants {
					if grants[i].ID == g.ID {
						grants[i].Used = wk.grantDay()
					}
				}
				return grants, nil
			})
			if err != nil {
				oplog.Logf("%v", err)
			}
		}
		return &g
	}
	return nil
}

// RevokeGrants ends the connections gone says to; how many there were.
func (wk *Wiki) RevokeGrants(gone func(g Grant) bool) (n int, err error) {
	if _, statErr := os.Stat(wk.grantsPath()); errors.Is(statErr, os.ErrNotExist) {
		return 0, nil // none were ever made: no file for it
	}
	err = wk.changeGrants(func(grants []Grant) ([]Grant, error) {
		before := len(grants)
		grants = slices.DeleteFunc(grants, gone)
		n = before - len(grants)
		return grants, nil
	})
	return n, err
}

// EndGrantOf ends the connection token belongs to, as its access token or
// its refresh token (the one before too: a client that lost the answer to a
// refresh has no newer), also an access token past its hour. clientHash,
// when the client named itself, must be the connection's. No such
// connection is no error, and writes nothing.
func (wk *Wiki) EndGrantOf(token, clientHash string) error {
	hash := HashToken(token)
	grants, err := wk.ReadGrants()
	if err != nil {
		return err
	}
	for _, g := range grants {
		if !SameHash(g.Access, hash) && !SameHash(g.Refresh, hash) && !SameHash(g.PrevRefresh, hash) ||
			clientHash != "" && !SameHash(g.ClientHash, clientHash) {
			continue
		}
		n, err := wk.RevokeGrants(func(o Grant) bool { return o.ID == g.ID })
		if err != nil {
			return err
		}
		if n > 0 {
			oplog.Logf("connection %s (%s, %s): ended by its client", g.ID, g.Client, userLabel(g.User))
		}
	}
	return nil
}

// RevokeGrantsOf ends every connection of user's (they were removed, or
// set a new password by a reset link); a failure is logged.
func (wk *Wiki) RevokeGrantsOf(user string) int {
	n, err := wk.RevokeGrants(func(g Grant) bool { return g.User == user })
	if err != nil {
		oplog.Logf("ending %s connections: %v", userLabel(user), err)
	}
	return n
}

// endGoneUsersGrants ends the connections of who is no user in s, at start
// and with every change of the settings (applySettings), however they went:
// else one came alive again for a user later made under that name. A
// connection made without users (user "") stays: refused while there are.
func (wk *Wiki) endGoneUsersGrants(s *Settings) {
	gone := func(g Grant) bool { return g.User != "" && s.Users[g.User] == nil }
	// Looked at under the connections' lock: one being written (NewGrant,
	// allowed under the set before) is seen here, else it lived on.
	wk.grantsMu.Lock()
	grants, err := wk.ReadGrants()
	wk.grantsMu.Unlock()
	if err != nil || !slices.ContainsFunc(grants, gone) {
		return
	}
	if _, err := wk.RevokeGrants(gone); err != nil {
		oplog.Logf("ending the connections of who is no user any more: %v", err)
	}
}

// UserGrant: the connection id of user's, if there is one.
func (wk *Wiki) UserGrant(user, id string) (Grant, bool) {
	grants, err := wk.ReadGrants()
	if err != nil {
		oplog.Logf("%v", err)
	}
	for _, g := range grants {
		if g.ID == id && g.User == user {
			return g, true
		}
	}
	return Grant{}, false
}

// ErrGrantChanged: a connection isn't as it was when its user chose what
// to change (another tab changed it meanwhile).
var ErrGrantChanged = errors.New("that connection was changed meanwhile: look at what it has now, and choose again")

// ReachGrant gives the connection id of user's what to says it is given
// less than its user has, if it still has had (as its user saw it when
// they chose: else ErrGrantChanged); found false: none such. Its tokens
// stay; the next call with them is asked with the new reach
// (connectionUser), as is every refresh. Whether the change may be made
// (beyond, and the password) is for the caller to have asked.
func (wk *Wiki) ReachGrant(user, id string, had, to Less) (found bool, err error) {
	err = wk.changeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			g := &grants[i]
			if g.ID != id || g.User != user {
				continue
			}
			if g.Less.Beyond(had) || had.Beyond(g.Less) {
				return nil, ErrGrantChanged
			}
			g.Less, found = to, true
			return grants, nil
		}
		return nil, ErrNoGrant
	})
	if errors.Is(err, ErrNoGrant) {
		return false, nil
	}
	return found, err
}
