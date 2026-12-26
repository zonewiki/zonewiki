// Connections (docs/spec/mcp.md, Connections): an assistant a user let in
// through OAuth (oauth.go). Each has an access token (an hour) and a
// refresh token (replaced at every use; all of a connection's share a half,
// its family, so any used one is known: renew), kept only as hashes in
// .zone/grants (owner only, not committed: state, like the links), with
// whose it is, the client's name and where its answer went. The static MCP
// token stays in the settings file; these change by the hour, and a change
// here is no change of the settings. The authorization codes a connection
// is made with are kept in memory (AuthCode).

package access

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
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// How long a connection's tokens work: an access token an hour, a refresh
// token until it is used (a new one follows), at most refreshLifetime
// unused.
const (
	// AccessLifetime: how long an access token holds.
	// Open to the doors: a client is told how long its access token holds.
	//
	//zone:door
	AccessLifetime  = time.Hour
	refreshLifetime = 90 * 24 * time.Hour
)

// Grant: a connection as .zone/grants keeps it.
// Open to the doors: the type of a connection, as the pages that list and
// end them are handed it.
//
//zone:door
type Grant struct {
	// ID: what names the connection on its user's page. Open to the doors: a
	// form's buttons send it back.
	//
	//zone:door
	ID string `json:"id"`
	// User: whose it is; "" (made by an earlier Zonewiki before a naming):
	// ended. Open to the doors: a request with its token is this user's.
	//
	//zone:door
	User string `json:"user"`
	// Client: the client's name, as it gave it. Open to the doors: its user
	// is shown it.
	//
	//zone:door
	Client string `json:"client"`
	// ClientHash: HashToken of its client id: only it refreshes. Open to the
	// doors: connections of one client are told by it; a hash, never the id.
	//
	//zone:door
	ClientHash string `json:"client_hash"`
	// Redirect: the host its answer went to. Open to the doors: its user is
	// shown it.
	//
	//zone:door
	Redirect string `json:"redirect"`
	// Less: what its user gave it less than they have. Open to the doors: a
	// request with its token is asked under it.
	//
	//zone:door
	Less
	// Made: when it was allowed. Open to the doors: its user is shown it.
	//
	//zone:door
	Made time.Time `json:"made"`
	// Used: the day it last called /mcp or refreshed. Open to the doors: its
	// user is shown it.
	//
	//zone:door
	Used string `json:"used"`
	// Access: HashToken of the access token. Open to the doors: a hash, which
	// lets no one in.
	//
	//zone:door
	Access string `json:"access"`
	// AccessExpires: when the access token stops being one. Open to the
	// doors: a time, which gives nothing.
	//
	//zone:door
	AccessExpires time.Time `json:"access_expires"`
	// Refresh: HashToken of the refresh token. Open to the doors: a hash,
	// which lets no one in.
	//
	//zone:door
	Refresh string `json:"refresh"`
	// PrevRefresh: the last one without a family (an earlier Zonewiki's), ""
	// if none: seen again, it was copied. Open to the doors: a hash, which
	// lets no one in.
	//
	//zone:door
	PrevRefresh string `json:"refresh_before"`
	// RefreshExpires: when the refresh token stops being one, and the
	// connection with it. Open to the doors: a time, which gives nothing.
	//
	//zone:door
	RefreshExpires time.Time `json:"refresh_expires"`
	// Family: HashToken of the half all its refresh tokens share (renew): one
	// that isn't Refresh was copied; "": they have none yet. Open to the
	// doors: a hash, which lets no one in.
	//
	//zone:door
	Family string `json:"family"`
}

// Less: what a connection was given less than its user has, as its user
// chose when they let it in (oauth.go): all zero, it acts as they do.
// Open to the doors: the type a user's choice for a connection is said in.
//
//zone:door
type Less struct {
	// ReadOnly: it reads and changes nothing. Open to the doors: a user's
	// choice is read from the form into it.
	//
	//zone:door
	ReadOnly bool `json:"read_only"`
	// NoPrivate: their private pages, notes and tasks aren't there for it.
	// Open to the doors: a user's choice is read from the form into it.
	//
	//zone:door
	NoPrivate bool `json:"no_private"`
	// Spaces: of their spaces only these, by name, the main space's
	// MainSpaceName (nil: all of them, also one they join later). Open to the
	// doors: a user's choice is read from the form into it.
	//
	//zone:door
	Spaces *[]string `json:"spaces"`
}

// AuthCode: an authorization code, for a minute and one use, in memory (a
// restart drops the few that are open). Used, it is remembered a while
// longer (spentFor), with the connection made with it: one used again was
// copied, and the connection is ended (RFC 6749, 4.1.2).
// Open to the doors: the type of the codes the sign-in of an assistant makes
// and spends.
//
//zone:door
type AuthCode struct {
	// User: who allowed the connection. Open to the doors: the connection is
	// made for them.
	//
	//zone:door
	User string
	// Client: the client's name, as it gave it. Open to the doors: the
	// connection is made with it.
	//
	//zone:door
	Client string
	// ClientHash: HashToken of the client's id. Open to the doors: only the
	// client the code was made for spends it.
	//
	//zone:door
	ClientHash string
	// RedirectURI: where the code was sent. Open to the doors: who spends the
	// code has to name the same.
	//
	//zone:door
	RedirectURI string
	// RedirectHost: RedirectURI's host. Open to the doors: the connection is
	// made with it.
	//
	//zone:door
	RedirectHost string
	// Challenge: the client's PKCE challenge. Open to the doors: who spends
	// the code has to know what it was made from.
	//
	//zone:door
	Challenge string
	// Less: what was allowed less than the user has. Open to the doors: the
	// connection is made with it.
	//
	//zone:door
	Less Less
	// Expires: when it stops being one. Open to the doors: a code is spent
	// before it alone.
	//
	//zone:door
	Expires time.Time
	// Taken: used once: no code any more. Open to the doors: spending a code
	// sets it.
	//
	//zone:door
	Taken bool
	// Grant: the connection made with it ("" while it is made, or none was).
	// Open to the doors: a code used again ends this connection.
	//
	//zone:door
	Grant string
	// Again: used again while its connection was made. Open to the doors: the
	// connection is then ended as it is made.
	//
	//zone:door
	Again bool
	// Stamp: the user's password stamp it was allowed with: a new password
	// since makes no connection of it. Open to the doors: spending a code
	// compares it.
	//
	//zone:door
	Stamp string
}

// Asker: user through a connection that was given l less: who asks with
// its token.
// Open to the doors: a request with a connection's token is asked as this
// asker, who has no more than it was given.
//
//zone:door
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
// admins, everyone: not SpaceName) reached no space, and is dropped as
// read, so the limit written back reads the same. "groups" null, or
// neither key, is every space, as it was; no other value of either is
// read as every space (one that can't be read fails the file, and then no
// connection is let in: ReadGrants, GrantOf), nor is a name no space can
// have (SpaceName, or main) in "spaces", nor one no group can have
// (GroupNameRE) in "groups", such as one holding a blank.
// Open to the doors: encoding/json calls it, whoever reads a connection.
//
//zone:door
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
			if name != place.MainSpaceName && !place.SpaceName(name) {
				return fmt.Errorf("a connection is given %q, which is no space's name", name)
			}
		}
	}
	if g.Spaces == nil && k.Groups != nil {
		spaces := []string{place.MainSpaceName}
		for _, name := range *k.Groups {
			if !place.GroupNameRE.MatchString(name) {
				return fmt.Errorf("a connection is given the group %q, which is no group's name", name)
			}
			if place.SpaceName(name) {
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
// named: its title is for its members (SpaceTitleTo; "the space Wiki and 1 space you're
// not in").
// Open to the doors: the words that tell a user what their own connection
// sees.
//
//zone:door
func (ac *Access) ReachSaid(user Asker, l Less) string {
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
			p := SpacePlace(name)
			if name == place.MainSpaceName {
				p = place.Everyone()
			}
			switch title := ac.SpaceTitleTo(p, user); {
			case title == "":
				notIn++
			case p.Shared():
				titles = append([]string{title}, titles...)
			default:
				titles = append(titles, title)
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
// Open to the doors: what gives more is asked the password for, which is the
// door's to ask.
//
//zone:door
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

// Same: l and o give the same.
// Open to the doors: a choice that changes nothing is written by no one.
//
//zone:door
func (l Less) Same(o Less) bool { return !l.Beyond(o) && !o.Beyond(l) }

// respace: l with the spaces names called to in its Spaces; to "": they
// ended, and go, so "only them" is no space (an empty list, never nil,
// which would be every space). nil, every space, stays nil.
func (l Less) respace(names []string, to string) Less {
	return l.renamed(func(name string) string {
		if slices.Contains(names, name) {
			return to
		}
		return name
	})
}

// renamed: l with each space of its Spaces called as to calls it ("":
// gone), each once; nil, every space, stays nil.
func (l Less) renamed(to func(name string) string) Less {
	if l.Spaces == nil {
		return l
	}
	out := []string{}
	for _, name := range *l.Spaces {
		if name = to(name); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	l.Spaces = &out
	return l
}

// RegroupGrants gives every stored limit that names one of the spaces
// names (the connections in .zone/grants, the open authorization codes)
// the space to instead (respace; "": none, they ended: a limit of only
// those spaces becomes no space, never every one). A wiki that never had a
// connection has no file, and gets none. A group's rename or end is no
// space's, and touches no limit.
func (ac *Access) RegroupGrants(names []string, to string) error {
	ac.AuthCodes.Lock()
	for hash, c := range ac.AuthCodes.ByHash {
		c.Less = c.Less.respace(names, to)
		ac.AuthCodes.ByHash[hash] = c
	}
	ac.AuthCodes.Unlock()
	if _, err := os.Lstat(ac.GrantsPath()); errors.Is(err, os.ErrNotExist) { // a link that leads nowhere: ReadGrants
		return nil
	}
	return ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			grants[i].Less = grants[i].Less.respace(names, to)
		}
		return grants, nil
	})
}

// GrantsPath: the file the connections are kept in, in Zonewiki's own
// folder (grants).
func (ac *Access) GrantsPath() string { return ac.StatePath("grants") }

// ReadGrants: the connections whose refresh token hasn't expired, oldest
// first; none without the file, but a link that leads nowhere is one that
// can't be read. The slice is the cache's: not to be changed.
// Open to the doors: a user is shown their connections, picked out of these
// by the door.
//
//zone:door
func (ac *Access) ReadGrants() ([]Grant, error) {
	path := ac.GrantsPath()
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		if l, lerr := os.Lstat(path); lerr != nil || l.Mode()&os.ModeSymlink == 0 { // a file: just made
			return nil, nil
		}
	}
	if err != nil {
		return nil, err
	}
	stamp := storage.FileStamp(st).String() // change time, size, inode: a rewrite that sets the mtime back too
	ac.grantsCache.Lock()
	defer ac.grantsCache.Unlock()
	if ac.grantsCache.path != path || ac.grantsCache.stamp != stamp {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var all []Grant
		if err := json.Unmarshal(b, &all); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(store.StateDirIn(ac.Cfg.Data))+"/grants", err)
		}
		ac.grantsCache.path, ac.grantsCache.stamp, ac.grantsCache.all = path, stamp, all
	}
	live := make([]Grant, 0, len(ac.grantsCache.all))
	for _, g := range ac.grantsCache.all {
		if ac.Now().Before(g.RefreshExpires) {
			live = append(live, g)
		}
	}
	return live, nil
}

// ChangeGrants reads the connections, lets change edit them, and writes
// them back whole (expired ones gone), owner-only.
func (ac *Access) ChangeGrants(change func(grants []Grant) ([]Grant, error)) error {
	ac.grantsMu.Lock()
	defer ac.grantsMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(ac.GrantsPath()), 0o777); err != nil {
		return err
	}
	unlock, err := store.LockFile(ac.GrantsPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	grants, err := ac.ReadGrants()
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
	err = settingsfile.Write(ac.GrantsPath(), string(b)+"\n")
	ac.grantsCache.Lock()
	ac.grantsCache.stamp = "" // read again: the file is new
	ac.grantsCache.Unlock()
	return err
}

// ErrNoGrant: the token belongs to no connection (wrong, expired, revoked:
// the same).
// Open to the doors: the refusal a door tells from a failure, by errors.Is.
//
//zone:door
var ErrNoGrant = errors.New("no such connection")

// SameHash: a and b are the same hash, compared in constant time, so how long
// it takes says nothing of where they differ; an empty one is the same as
// none.
// Open to the doors: a comparison that reads nothing: a door compares a
// secret by it, never by ==.
//
//zone:door
func SameHash(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (ac *Access) grantDay() string { return ac.Now().Format("2006-01-02") }

// GrantTokens: a connection's new pair of tokens, to hand out once.
// Open to the doors: the type the new tokens are handed to the client in.
//
//zone:door
type GrantTokens struct {
	// Access: the token /mcp is called with. Open to the doors: the client is
	// handed it, and nothing keeps it.
	//
	//zone:door
	Access string
	// Refresh: the token the next pair is asked for with. Open to the doors:
	// the client is handed it, and nothing keeps it.
	//
	//zone:door
	Refresh string
}

// familyOf: the family half of a refresh token ("<family>.<own>", each a
// store.NewToken), "" for a token of any other shape.
func familyOf(refresh string) string {
	const half = 64
	if len(refresh) != 2*half+1 || refresh[half] != '.' {
		return ""
	}
	return refresh[:half]
}

// used: refresh was g's refresh token once and isn't now: one of its
// family, however many refreshes ago, or the last one without a family.
func (g Grant) used(refresh string) bool {
	hash := people.HashToken(refresh)
	if SameHash(g.Refresh, hash) {
		return false
	}
	family := familyOf(refresh)
	return SameHash(g.PrevRefresh, hash) || family != "" && SameHash(g.Family, people.HashToken(family))
}

// renew gives g a new pair of tokens for its current refresh token, given
// ("" for a new connection's first). The new refresh token is of given's
// family, also when the file has lost that (an earlier Zonewiki wrote it in
// between). A given without one was made by an earlier Zonewiki: a family
// begins, and given's hash is kept, as nothing else tells that it was used.
func (g *Grant) renew(ac *Access, given string) GrantTokens {
	family := familyOf(given)
	if family == "" {
		family, g.PrevRefresh = store.NewToken(), g.Refresh
	}
	t := GrantTokens{store.NewToken(), family + "." + store.NewToken()}
	g.Family = people.HashToken(family)
	g.Access, g.AccessExpires = people.HashToken(t.Access), ac.Now().Add(AccessLifetime).UTC().Truncate(time.Second)
	g.Refresh, g.RefreshExpires = people.HashToken(t.Refresh), ac.Now().Add(refreshLifetime).UTC().Truncate(time.Second)
	g.Used = ac.grantDay()
	return t
}

// NewGrant: a connection of user's for the client (its name, the hash of
// its id, the host its answer goes to; l: what it is given less than user
// has), its first tokens, and its id. may: the user may still have one,
// asked under the connections' lock (else ErrNoGrant), so a removal that
// ends the user's connections after it (RevokeGrantsOf) ends this one too.
// A connection always names a user: one of "" is refused (ErrNoGrant).
// Open to the doors: it asks under its lock whether the user may still have
// a connection.
//
//zone:door
func (ac *Access) NewGrant(user, client, clientHash, redirect string, l Less, may func(user string) bool) (GrantTokens, string, error) {
	g := Grant{ID: store.NewToken()[:16], User: user, Client: client, ClientHash: clientHash, Redirect: redirect, Less: l,
		Made: ac.Now().UTC().Truncate(time.Second)}
	t := g.renew(ac, "")
	return t, g.ID, ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
		if user == "" || !may(user) {
			return nil, ErrNoGrant
		}
		return append(grants, g), nil
	})
}

// RefreshGrant: the connection's next pair of tokens for the refresh token
// given by the client (clientHash). A refresh token used a second time,
// however many refreshes ago the first was, was copied (the client, or a
// thief, has a newer one): the connection ends, and the log says so once
// that is written. A failed write is an error, without tokens. may: the
// user may still have one (else nothing changes).
// Open to the doors: the client's refresh token is what it goes by, and it
// ends a connection whose token was copied.
//
//zone:door
func (ac *Access) RefreshGrant(refresh, clientHash string, may func(user string) bool) (t GrantTokens, user string, err error) {
	hash := people.HashToken(refresh)
	var ended *Grant
	err = ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			g := &grants[i]
			switch {
			case SameHash(g.Refresh, hash) && SameHash(g.ClientHash, clientHash):
				if !may(g.User) {
					return nil, ErrNoGrant
				}
				t, user = g.renew(ac, refresh), g.User
				return grants, nil
			case g.used(refresh):
				was := *g // Delete clears its place
				ended = &was
				return slices.Delete(grants, i, i+1), nil
			}
		}
		return nil, ErrNoGrant
	})
	if err != nil {
		return GrantTokens{}, "", err
	}
	if ended != nil {
		oplog.Logf("connection %s (%s, %s): a refresh token came that isn't its current one (used before, or the connections were restored from a backup); the connection is ended",
			ended.ID, ended.Client, userLabel(ended.User))
		return GrantTokens{}, "", ErrNoGrant
	}
	return t, user, nil
}

func userLabel(user string) string {
	if user == "" {
		return "the wiki's"
	}
	return user + "'s"
}

// GrantOf: the connection the access token belongs to, nil if none (wrong
// or expired). The day it is used is kept, once a day.
// Open to the doors: a request's token is its proof: it gives the connection
// of that token alone.
//
//zone:door
func (ac *Access) GrantOf(access string) *Grant {
	if access == "" {
		return nil
	}
	grants, err := ac.ReadGrants()
	if err != nil {
		oplog.Logf("%v", err)
		return nil
	}
	hash := people.HashToken(access)
	for i := range grants {
		g := grants[i]
		if !SameHash(g.Access, hash) || !ac.Now().Before(g.AccessExpires) {
			continue
		}
		if g.Used != ac.grantDay() {
			err := ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
				for i := range grants {
					if grants[i].ID == g.ID {
						grants[i].Used = ac.grantDay()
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
// Open to the doors: it only takes access away.
//
//zone:door
func (ac *Access) RevokeGrants(gone func(g Grant) bool) (n int, err error) {
	if _, statErr := os.Lstat(ac.GrantsPath()); errors.Is(statErr, os.ErrNotExist) {
		return 0, nil // none were ever made: no file for it
	}
	err = ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
		before := len(grants)
		grants = slices.DeleteFunc(grants, gone)
		n = before - len(grants)
		return grants, nil
	})
	return n, err
}

// EndGrantOf ends the connection token belongs to, as its access token or
// its refresh token (any used one too: a client that lost the answer to a
// refresh has no newer), also an access token past its hour. clientHash,
// when the client named itself, must be the connection's. No such
// connection is no error, and writes nothing.
// Open to the doors: it only takes access away, from who shows the token.
//
//zone:door
func (ac *Access) EndGrantOf(token, clientHash string) error {
	hash := people.HashToken(token)
	grants, err := ac.ReadGrants()
	if err != nil {
		return err
	}
	for _, g := range grants {
		if !SameHash(g.Access, hash) && !SameHash(g.Refresh, hash) && !g.used(token) ||
			clientHash != "" && !SameHash(g.ClientHash, clientHash) {
			continue
		}
		n, err := ac.RevokeGrants(func(o Grant) bool { return o.ID == g.ID })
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
// set a new password by a reset link). A failure is logged, and returned.
// Open to the doors: it only takes access away.
//
//zone:door
func (ac *Access) RevokeGrantsOf(user string) (int, error) {
	n, err := ac.RevokeGrants(func(g Grant) bool { return g.User == user })
	if err != nil {
		oplog.Logf("ending %s connections: %v", userLabel(user), err)
	}
	return n, err
}

// EndGoneUsersGrants ends the connections of who is no user in s, at start
// and with every change of the settings (settingsTaken), however they went:
// else one came alive again for a user later made under that name. A
// connection of "" (made while the wiki had no users) is ended too.
// With a change, a user new in s against old (made, or back) counts as
// gone too: one ended while the file couldn't be read lives on, and the
// name's return let it in again. The sweep runs just after s is in effect,
// so a connection a user new in s made in between ends too: they connect
// again. At start there is no old.
// A failure is logged, and returned.
func (ac *Access) EndGoneUsersGrants(old, s *people.Settings) error {
	gone := func(g Grant) bool {
		return g.User == "" || s.Users[g.User] == nil || old != nil && old.Users[g.User] == nil
	}
	// Looked at under the connections' lock: one being written (NewGrant,
	// allowed under the set before) is seen here, else it lived on.
	ac.grantsMu.Lock()
	grants, err := ac.ReadGrants()
	ac.grantsMu.Unlock()
	if err != nil {
		// The next sweep looks again, against the settings in effect then.
		oplog.Logf("ending the connections of who is no user any more: reading the connections: %v", err)
		return err
	}
	if !slices.ContainsFunc(grants, gone) {
		return nil
	}
	if _, err := ac.RevokeGrants(gone); err != nil {
		oplog.Logf("ending the connections of who is no user any more: %v", err)
		return err
	}
	return nil
}

// UserGrant: the connection id of user's, if there is one.
// Open to the doors: it finds a connection of the user named, never
// another's.
//
//zone:door
func (ac *Access) UserGrant(user, id string) (Grant, bool) {
	grants, err := ac.ReadGrants()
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
// Open to the doors: the refusal a door tells from a failure, by errors.Is.
//
//zone:door
var ErrGrantChanged = errors.New("that connection was changed meanwhile: look at what it has now, and choose again")

// ReachGrant gives the connection id of user's what to says it is given
// less than its user has, if it still has had (as its user saw it when
// they chose: else ErrGrantChanged); found false: none such. Its tokens
// stay; the next call with them is asked with the new reach
// (connectionUser), as is every refresh. What gives it more (Beyond) the
// caller has asked the password for; may, asked then under the connections'
// lock as NewGrant's is, says why it is no longer to be given (its error is
// handed on, nothing changed). What only takes away isn't asked.
// Open to the doors: it changes a connection of the user named alone, and
// asks may under its lock.
//
//zone:door
func (ac *Access) ReachGrant(user, id string, had, to Less, may func() error) (found bool, err error) {
	err = ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			g := &grants[i]
			if g.ID != id || g.User != user {
				continue
			}
			if !g.Less.Same(had) {
				return nil, ErrGrantChanged
			}
			if to.Beyond(g.Less) {
				if err := may(); err != nil {
					return nil, err
				}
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
