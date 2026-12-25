package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
)

// grantsCoverMake: a connection of user's for client (its id client+"-id"),
// allowed, with l less than user has: its first tokens and its id.
func grantsCoverMake(t *testing.T, ac *Access, user, client string, l Less) (GrantTokens, string) {
	t.Helper()
	tok, id, err := ac.NewGrant(user, client, people.HashToken(client+"-id"), "client.example", l, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return tok, id
}

// grantsCoverClients: the clients of the connections kept, in order.
func grantsCoverClients(t *testing.T, ac *Access) string {
	t.Helper()
	grants, err := ac.ReadGrants()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, g := range grants {
		names = append(names, g.Client)
	}
	return strings.Join(names, " ")
}

func grantsCoverSpaces(names ...string) *[]string { return &names }

// A change of a connection's reach gives more (and needs the password)
// where it writes where it read only, sees the private place it didn't,
// or a space it didn't, every space where it had some, the main space as
// any other; less, or the same, is no more.
func TestAReachGivesMoreOnlyWhereItAddsSomething(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		had, to Less
		want    bool
	}{
		{"the same", Less{}, Less{}, false},
		{"writes where it read only", Less{ReadOnly: true}, Less{}, true},
		{"reads only where it wrote", Less{}, Less{ReadOnly: true}, false},
		{"the private place", Less{NoPrivate: true}, Less{}, true},
		{"no private place", Less{}, Less{NoPrivate: true}, false},
		{"some of every space", Less{}, Less{Spaces: grantsCoverSpaces("dev")}, false},
		{"every space of some", Less{Spaces: grantsCoverSpaces("dev")}, Less{}, true},
		{"fewer spaces", Less{Spaces: grantsCoverSpaces("dev", "ops")}, Less{Spaces: grantsCoverSpaces("dev")}, false},
		{"another space", Less{Spaces: grantsCoverSpaces("dev")}, Less{Spaces: grantsCoverSpaces("dev", "ops")}, true},
		{"the main space", Less{Spaces: grantsCoverSpaces("dev")}, Less{Spaces: grantsCoverSpaces(place.MainSpaceName)}, true},
		{"no space of none", Less{Spaces: grantsCoverSpaces()}, Less{Spaces: grantsCoverSpaces()}, false},
	} {
		if got := c.to.Beyond(c.had); got != c.want {
			t.Errorf("%s: Beyond = %v, want %v", c.name, got, c.want)
		}
	}
}

// A refresh token renews its connection only for the client it was given
// to: another client's id, with the right token, gets nothing and changes
// nothing; its own client gets a new pair, and the old access token ends.
func TestARefreshRenewsOnlyForItsOwnClient(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	tok, _ := grantsCoverMake(t, ac, "alice", "C", Less{})
	yes := func(string) bool { return true }
	if got, user, err := ac.RefreshGrant(tok.Refresh, people.HashToken("D-id"), yes); !errors.Is(err, ErrNoGrant) || got.Access != "" || user != "" {
		t.Fatalf("another client's refresh: %v %q %v", got, user, err)
	}
	if g := ac.GrantOf(tok.Access); g == nil {
		t.Fatal("another client's refresh ended the access token")
	}
	next, user, err := ac.RefreshGrant(tok.Refresh, people.HashToken("C-id"), yes)
	if err != nil || user != "alice" || next.Access == "" || next.Access == tok.Access || next.Refresh == tok.Refresh {
		t.Fatalf("its own client's refresh: %v %q %v", next, user, err)
	}
	if ac.GrantOf(tok.Access) != nil {
		t.Error("the old access token still works")
	}
	if g := ac.GrantOf(next.Access); g == nil || g.User != "alice" {
		t.Errorf("the new access token: %+v", g)
	}
}

// refreshedTimes: every pair a connection of user's for C gets, its first
// and those of n refreshes, each with the refresh token before.
func refreshedTimes(t *testing.T, ac *Access, user string, n int) []GrantTokens {
	t.Helper()
	first, _ := grantsCoverMake(t, ac, user, "C", Less{})
	return refreshedOn(t, ac, []GrantTokens{first}, n)
}

// refreshedOn: all and the pairs of n more refreshes by C.
func refreshedOn(t *testing.T, ac *Access, all []GrantTokens, n int) []GrantTokens {
	t.Helper()
	for range n {
		next, _, err := refreshByC(ac, all[len(all)-1].Refresh)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, next)
	}
	return all
}

// refreshByC: a refresh with token by the client C, its user allowed.
func refreshByC(ac *Access, token string) (GrantTokens, string, error) {
	return ac.RefreshGrant(token, people.HashToken("C-id"), func(string) bool { return true })
}

// refreshRefused: C's refresh with token gets nothing, as of no connection.
func refreshRefused(t *testing.T, ac *Access, token string) {
	t.Helper()
	if got, user, err := refreshByC(ac, token); !errors.Is(err, ErrNoGrant) || got != (GrantTokens{}) || user != "" {
		t.Errorf("a refused refresh: %v %q %v", got, user, err)
	}
}

// refreshEdit: the connections on disk, each as edit leaves it.
func refreshEdit(t *testing.T, ac *Access, edit func(g *Grant)) {
	t.Helper()
	mustDo(t, ac.ChangeGrants(func(grants []Grant) ([]Grant, error) {
		for i := range grants {
			edit(&grants[i])
		}
		return grants, nil
	}))
}

// refreshOldForm: the connections as a Zonewiki before families kept them:
// each one's refresh token is now, the one before is before ("" none).
func refreshOldForm(t *testing.T, ac *Access, now, before string) {
	t.Helper()
	refreshEdit(t, ac, func(g *Grant) {
		g.Family, g.Refresh, g.PrevRefresh = "", people.HashToken(now), ""
		if before != "" {
			g.PrevRefresh = people.HashToken(before)
		}
	})
}

// A refresh token used a second time was copied: the connection ends (its
// newest tokens too), whoever's it is and however many refreshes ago it was
// used; another connection stays.
func TestARefreshTokenUsedTwiceEndsItsConnection(t *testing.T) {
	t.Parallel()
	for _, user := range []string{"alice", "carol"} {
		for _, since := range []int{1, 2, 5} {
			ac := testAccess(t, nil)
			_, _ = grantsCoverMake(t, ac, "bob", "B", Less{})
			all := refreshedTimes(t, ac, user, since)
			newest := all[since]
			refreshRefused(t, ac, all[0].Refresh)
			if ac.GrantOf(newest.Access) != nil {
				t.Errorf("%q, %d refreshes ago: the newest access token still works", user, since)
			}
			refreshRefused(t, ac, newest.Refresh)
			if got := grantsCoverClients(t, ac); got != "B" {
				t.Errorf("%q, %d refreshes ago: connections left: %s", user, since, got)
			}
		}
	}
}

// A connection ended by a used refresh token is logged once, with no part
// of a token or its hash; a token of no connection is not. No t.Parallel:
// plaintest.StderrOf swaps the process's standard error.
func TestAUsedRefreshTokensEndIsLoggedWithoutIt(t *testing.T) {
	ac := testAccess(t, nil)
	all := refreshedTimes(t, ac, "alice", 3)
	grants, err := ac.ReadGrants()
	mustDo(t, err)
	log := plaintest.StderrOf(t, func() {
		refreshRefused(t, ac, "nothing")
		refreshRefused(t, ac, all[0].Refresh)
		refreshRefused(t, ac, all[0].Refresh)
	})
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "connection "+grants[0].ID+" (C, alice's): ") || !strings.Contains(log, "is ended") {
		t.Errorf("log: %q", log)
	}
	secrets := []string{grants[0].Family, grants[0].Refresh, grants[0].PrevRefresh, grants[0].Access, people.HashToken(all[0].Refresh)}
	for _, tok := range all {
		secrets = append(append(secrets, tok.Access), strings.Split(tok.Refresh, ".")...)
	}
	for _, secret := range secrets {
		if secret != "" && strings.Contains(log, secret) {
			t.Errorf("the log holds %q: %q", secret, log)
		}
	}
}

// A used refresh token while the connections can be read but not written:
// an error, not the answer of an ended connection, the connection stays,
// and the log doesn't say it ended. Once the file can be written, the same
// token ends it. No t.Parallel: as above.
func TestAUsedRefreshTokenThatCantEndItsConnectionSaysSo(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process writes past a folder's mode")
	}
	ac := testAccess(t, nil)
	all := refreshedTimes(t, ac, "alice", 2)
	dir := filepath.Dir(ac.GrantsPath())
	mustDo(t, os.Chmod(dir, 0o555))
	defer func() { _ = os.Chmod(dir, 0o755) }()
	ran := false // the read and the lock work: only the write fails
	if err := ac.ChangeGrants(func(grants []Grant) ([]Grant, error) { ran = len(grants) == 1; return grants, nil }); err == nil || !ran {
		t.Fatalf("not only the write fails: %v, read %v", err, ran)
	}
	for _, used := range []string{all[0].Refresh, all[1].Refresh} {
		log := plaintest.StderrOf(t, func() {
			if got, user, err := refreshByC(ac, used); err == nil || errors.Is(err, ErrNoGrant) || got != (GrantTokens{}) || user != "" {
				t.Errorf("a used token: %v %q %v", got, user, err)
			}
		})
		if strings.Contains(log, "ended") {
			t.Errorf("logged as ended: %q", log)
		}
	}
	if got, user, err := refreshByC(ac, all[2].Refresh); err == nil || got != (GrantTokens{}) || user != "" {
		t.Errorf("the current token, unwritten: %v %q %v", got, user, err)
	}
	mustDo(t, os.Chmod(dir, 0o755))
	if ac.GrantOf(all[2].Access) == nil {
		t.Error("the connection is gone")
	}
	refreshRefused(t, ac, all[0].Refresh)
	if got := grantsCoverClients(t, ac); got != "" {
		t.Errorf("connections left: %s", got)
	}
}

// A connection from before refresh tokens had a family: its current token
// works once, and ends the connection however many refreshes later it comes
// back; the one before it ends it until the first refresh.
func TestARefreshTokenFromBeforeFamiliesWorksOnce(t *testing.T) {
	t.Parallel()
	now, before := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, since := range []int{1, 4} {
		ac := testAccess(t, nil)
		_, _ = grantsCoverMake(t, ac, "alice", "C", Less{})
		refreshOldForm(t, ac, now, before)
		all := refreshedOn(t, ac, []GrantTokens{{Refresh: now}}, since)
		if ac.GrantOf(all[since].Access) == nil {
			t.Fatal("the newest access token doesn't work")
		}
		refreshRefused(t, ac, now)
		if got := grantsCoverClients(t, ac); got != "" {
			t.Errorf("back after %d refreshes: connections left: %s", since, got)
		}
	}
	ac := testAccess(t, nil)
	_, _ = grantsCoverMake(t, ac, "alice", "C", Less{})
	refreshOldForm(t, ac, now, before)
	refreshRefused(t, ac, before)
	if got := grantsCoverClients(t, ac); got != "" {
		t.Errorf("the one before the current: connections left: %s", got)
	}
}

// An older Zonewiki run in between drops the family from the file; the
// client's current token still carries it, so after the next refresh the
// tokens used before end the connection again.
func TestAFamilyAnOlderZonewikiDroppedIsTakenUpAgain(t *testing.T) {
	t.Parallel()
	for used := range 3 {
		ac := testAccess(t, nil)
		all := refreshedTimes(t, ac, "alice", 2)
		refreshEdit(t, ac, func(g *Grant) { g.Family = "" })
		refreshedOn(t, ac, all, 1)
		refreshRefused(t, ac, all[used].Refresh)
		if got := grantsCoverClients(t, ac); got != "" {
			t.Errorf("token %d: connections left: %s", used, got)
		}
	}
}

// What is no refresh token of a connection (cut, empty, made up), and the
// current one with another client's id, gets nothing and changes nothing,
// at a refresh and at a client's disconnect.
func TestNoTokenOfAConnectionChangesNothing(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	now := refreshedTimes(t, ac, "alice", 2)[2].Refresh
	if len(now) != 129 {
		t.Fatalf("a refresh token of %d characters", len(now))
	}
	kept, err := os.ReadFile(ac.GrantsPath())
	mustDo(t, err)
	made := strings.Repeat("0", 64)
	for _, token := range []string{now[:128], now[:65], now[:64], now[1:], now[65:], now + "0", now[:64] + made[:1] + made,
		"", ".", made + "." + made, made + "." + now[65:]} {
		refreshRefused(t, ac, token)
		mustDo(t, ac.EndGrantOf(token, ""))
	}
	other := people.HashToken("D-id")
	if got, _, err := ac.RefreshGrant(now, other, func(string) bool { return true }); !errors.Is(err, ErrNoGrant) || got != (GrantTokens{}) {
		t.Errorf("another client's refresh: %v %v", got, err)
	}
	mustDo(t, ac.EndGrantOf(now, other))
	if b, err := os.ReadFile(ac.GrantsPath()); err != nil || string(b) != string(kept) {
		t.Errorf("the connections changed: %v\n%s", err, b)
	}
	if _, _, err := refreshByC(ac, now); err != nil {
		t.Errorf("the current token after them: %v", err)
	}
}

// Two refreshes at once with the same token: one at most gets a pair, and
// the connection ends.
func TestARefreshTokenUsedTwiceAtOnceEndsItsConnection(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	token := refreshedTimes(t, ac, "alice", 1)[1].Refresh
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, _, err := refreshByC(ac, token)
			errs <- err
		}()
	}
	one, two := <-errs, <-errs
	if (one == nil) == (two == nil) {
		t.Errorf("not one of two refreshed: %v, %v", one, two)
	}
	if got := grantsCoverClients(t, ac); got != "" {
		t.Errorf("connections left: %s", got)
	}
}

// The connections put back from a backup: the token current then works
// again, and one made since ends the connection.
func TestARestoredConnectionEndsByANewerToken(t *testing.T) {
	t.Parallel()
	for _, newer := range []bool{false, true} {
		ac := testAccess(t, nil)
		all := refreshedTimes(t, ac, "alice", 1)
		backup, err := os.ReadFile(ac.GrantsPath())
		mustDo(t, err)
		all = refreshedOn(t, ac, all, 2)
		mustDo(t, ac.ChangeGrants(func([]Grant) ([]Grant, error) {
			var old []Grant
			return old, json.Unmarshal(backup, &old)
		}))
		if !newer {
			refreshedOn(t, ac, all[:2], 1)
			continue
		}
		refreshRefused(t, ac, all[3].Refresh)
		if got := grantsCoverClients(t, ac); got != "" {
			t.Errorf("connections left: %s", got)
		}
	}
}

// A refresh, or a new connection, of a user who may have none any more
// (removed while it was asked) is refused, and keeps nothing.
func TestAConnectionOfWhoMayHaveNoneIsNeitherMadeNorRenewed(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	no := func(string) bool { return false }
	tok, _, err := ac.NewGrant("alice", "N", people.HashToken("N-id"), "client.example", Less{}, no)
	if !errors.Is(err, ErrNoGrant) {
		t.Errorf("a new connection: %v", err)
	}
	if ac.GrantOf(tok.Access) != nil || grantsCoverClients(t, ac) != "" {
		t.Errorf("a refused connection is kept: %s", grantsCoverClients(t, ac))
	}
	old, _ := grantsCoverMake(t, ac, "alice", "C", Less{})
	if got, user, err := ac.RefreshGrant(old.Refresh, people.HashToken("C-id"), no); !errors.Is(err, ErrNoGrant) || got.Access != "" || user != "" {
		t.Errorf("a refresh: %v %q %v", got, user, err)
	}
	grants, _ := ac.ReadGrants()
	if len(grants) != 1 || grants[0].Refresh != people.HashToken(old.Refresh) || grants[0].Access != people.HashToken(old.Access) {
		t.Errorf("a refused refresh renewed: %+v", grants)
	}
}

// A client ends its connection by its access token (also one past its
// hour), its refresh token or any used before; one that names another
// client ends nothing, nor does a token of no connection, which is no
// error, and a wiki without connections gets no file for it.
func TestAClientEndsOnlyItsOwnConnection(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		token  func(all []GrantTokens) string // of its pairs, the newest at 2
		client string
		later  bool
		ended  bool
	}{
		{"by its access token", func(all []GrantTokens) string { return all[2].Access }, "C-id", false, true},
		{"by an access token past its hour", func(all []GrantTokens) string { return all[2].Access }, "C-id", true, true},
		{"by its refresh token, unnamed", func(all []GrantTokens) string { return all[2].Refresh }, "", false, true},
		{"by the refresh token before", func(all []GrantTokens) string { return all[1].Refresh }, "C-id", false, true},
		{"by the refresh token two before", func(all []GrantTokens) string { return all[0].Refresh }, "C-id", false, true},
		{"by a used refresh token, another client", func(all []GrantTokens) string { return all[0].Refresh }, "B-id", false, false},
		{"by another client", func(all []GrantTokens) string { return all[2].Access }, "B-id", false, false},
		{"by no connection's token", func([]GrantTokens) string { return "nothing" }, "", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac := testAccess(t, nil)
			all := refreshedTimes(t, ac, "alice", 2)
			_, _ = grantsCoverMake(t, ac, "bob", "B", Less{})
			if c.later {
				at := ac.Now().Add(2 * AccessLifetime)
				ac.Clock = func() time.Time { return at }
			}
			clientHash := ""
			if c.client != "" {
				clientHash = people.HashToken(c.client)
			}
			if err := ac.EndGrantOf(c.token(all), clientHash); err != nil {
				t.Fatal(err)
			}
			want := "C B"
			if c.ended {
				want = "B"
			}
			if got := grantsCoverClients(t, ac); got != want {
				t.Errorf("connections left: %q, want %q", got, want)
			}
		})
	}
	ac := testAccess(t, nil)
	if err := ac.EndGrantOf("nothing", ""); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(ac.GrantsPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a grants file was made: %v", err)
	}
}

// A user's connection, by its id, is theirs only: another user asking with
// its id gets none.
func TestAUsersConnectionIsShownOnlyToThem(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	_, id := grantsCoverMake(t, ac, "alice", "C", Less{})
	if g, ok := ac.UserGrant("alice", id); !ok || g.Client != "C" {
		t.Errorf("alice's own: %+v %v", g, ok)
	}
	if g, ok := ac.UserGrant("bob", id); ok || g.ID != "" {
		t.Errorf("bob sees alice's connection: %+v", g)
	}
	if _, ok := ac.UserGrant("alice", "nothing"); ok {
		t.Error("an unknown id is found")
	}
}

// A connection's reach is changed only by its user, and only while it
// still has what they saw when they chose; another user's change, or one
// of an id that is none, finds nothing and changes nothing.
func TestAConnectionsReachIsChangedOnlyByItsUserAsTheySawIt(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	had := Less{Spaces: grantsCoverSpaces("dev")}
	to := Less{ReadOnly: true, Spaces: grantsCoverSpaces("dev")}
	_, id := grantsCoverMake(t, ac, "alice", "C", had)
	reach := func() Less {
		g, _ := ac.UserGrant("alice", id)
		return g.Less
	}
	if found, err := ac.ReachGrant("bob", id, had, Less{}, grantsCoverMay); found || err != nil {
		t.Errorf("bob's change: %v %v", found, err)
	}
	if found, err := ac.ReachGrant("alice", "nothing", had, Less{}, grantsCoverMay); found || err != nil {
		t.Errorf("an unknown id: %v %v", found, err)
	}
	if found, err := ac.ReachGrant("alice", id, Less{}, Less{}, grantsCoverMay); found || !errors.Is(err, ErrGrantChanged) {
		t.Errorf("a change from what it doesn't have: %v %v", found, err)
	}
	if l := reach(); l.ReadOnly || l.Spaces == nil || len(*l.Spaces) != 1 {
		t.Fatalf("a refused change changed it: %+v", l)
	}
	if found, err := ac.ReachGrant("alice", id, had, to, grantsCoverMay); !found || err != nil {
		t.Errorf("alice's change: %v %v", found, err)
	}
	if l := reach(); !l.ReadOnly || l.Spaces == nil || len(*l.Spaces) != 1 {
		t.Errorf("alice's change not made: %+v", l)
	}
}

// An access token that is none, unknown or past its hour is no
// connection's.
func TestAnAccessTokenOfNoLiveConnectionIsNone(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	tok, _ := grantsCoverMake(t, ac, "alice", "C", Less{})
	if ac.GrantOf("") != nil || ac.GrantOf("nothing") != nil {
		t.Error("an empty or unknown token is a connection's")
	}
	at := ac.Now().Add(AccessLifetime + time.Second)
	ac.Clock = func() time.Time { return at }
	if ac.GrantOf(tok.Access) != nil {
		t.Error("an access token past its hour works")
	}
}

// A user's connections all end when theirs are ended (removed, a new
// password), another's stay; a wiki that never had one gets no file.
func TestEndingAUsersConnectionsEndsOnlyTheirs(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if n, err := ac.RevokeGrantsOf("alice"); n != 0 || err != nil {
		t.Errorf("ended %d of none", n)
	}
	if _, err := os.Stat(ac.GrantsPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a grants file was made: %v", err)
	}
	a1, _ := grantsCoverMake(t, ac, "alice", "A1", Less{})
	_, _ = grantsCoverMake(t, ac, "bob", "B", Less{})
	_, _ = grantsCoverMake(t, ac, "alice", "A2", Less{})
	if n, err := ac.RevokeGrantsOf("alice"); n != 2 || err != nil {
		t.Errorf("ended %d, want 2", n)
	}
	if got := grantsCoverClients(t, ac); got != "B" || ac.GrantOf(a1.Access) != nil {
		t.Errorf("connections left: %s", got)
	}
}

// A grants file that can't be read (broken, a folder) lets no connection
// in and changes none: never read as "no connections, go ahead".
func TestAnUnreadableGrantsFileLetsNoConnectionIn(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"half written", "a folder"} {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			ac := testAccess(t, nil)
			tok, id := grantsCoverMake(t, ac, "alice", "C", Less{})
			if broken == "a folder" {
				if err := os.Remove(ac.GrantsPath()); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(ac.GrantsPath(), 0o700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(ac.GrantsPath(), []byte(`[{"id": "C", "user": "alice"`), 0o600); err != nil {
				t.Fatal(err)
			}
			grantsCoverRefused(t, ac, tok, id)
			if _, err := ac.ReadGrants(); err == nil {
				t.Error("read")
			}
			if g := ac.GrantOf(tok.Access); g != nil {
				t.Errorf("let in: %+v", g)
			}
			if _, ok := ac.UserGrant("alice", id); ok {
				t.Error("shown")
			}
			if err := ac.EndGrantOf(tok.Access, ""); err == nil {
				t.Error("ended without an error")
			}
		})
	}
}

// A grants file that can't be locked changes no connection, and makes
// none; the reads go on.
func TestAGrantsFileThatCantBeLockedChangesNothing(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	tok, id := grantsCoverMake(t, ac, "alice", "C", Less{})
	if err := os.Remove(ac.GrantsPath() + ".lock"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(ac.GrantsPath()+".lock", 0o700); err != nil {
		t.Fatal(err)
	}
	grantsCoverRefused(t, ac, tok, id)
	if got := grantsCoverClients(t, ac); got != "C" {
		t.Errorf("connections: %q", got)
	}
}

// grantsCoverRefused: every change of the connections fails, none is made,
// renewed, changed or ended as if there were none.
func grantsCoverRefused(t *testing.T, ac *Access, tok GrantTokens, id string) {
	t.Helper()
	yes := func(string) bool { return true }
	if _, _, err := ac.NewGrant("alice", "N", people.HashToken("N-id"), "client.example", Less{}, yes); err == nil {
		t.Error("a connection was made")
	}
	if got, _, err := ac.RefreshGrant(tok.Refresh, people.HashToken("C-id"), yes); err == nil || got.Access != "" {
		t.Errorf("renewed: %v %v", got, err)
	}
	if found, err := ac.ReachGrant("alice", id, Less{}, Less{ReadOnly: true}, grantsCoverMay); err == nil {
		t.Errorf("reach changed: %v", found)
	}
	if _, err := ac.RevokeGrants(func(Grant) bool { return true }); err == nil {
		t.Error("ended without an error")
	}
}

// A connection always names a user: NewGrant refuses one of "" (whatever
// may says), and one on disk from before (made while the wiki had no
// users) is ended by every sweep of the gone users' connections, while a
// user's stays.
func TestAConnectionOfNoUserIsNeitherMadeNorKept(t *testing.T) {
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if tok, _, err := ac.NewGrant("", "N", people.HashToken("N-id"), "client.example", Less{}, func(string) bool { return true }); !errors.Is(err, ErrNoGrant) || ac.GrantOf(tok.Access) != nil {
		t.Errorf("a new connection of \"\": %v", err)
	}
	later := ac.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	var all []string
	for _, user := range []string{"", "alice"} {
		all = append(all, fmt.Sprintf(`{"id": "of-%s", "user": %q, "client": "C%s", "access": %q, "access_expires": %q, "refresh": %q, "refresh_expires": %q}`,
			user, user, user, people.HashToken("token-"+user), later, people.HashToken("refresh-"+user), later))
	}
	if err := os.WriteFile(ac.GrantsPath(), []byte("["+strings.Join(all, ",\n")+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ac.EndGoneUsersGrants(nil, ac.Settings()); err != nil {
		t.Fatal(err)
	}
	if got := grantsCoverClients(t, ac); got != "Calice" {
		t.Errorf("connections left: %q", got)
	}
}

// A grants file rewritten by hand at the same size with its mtime set
// back is read again: the cache keys by the file's stamp (its change
// time, size and inode), not by its mtime.
func TestGrantsAreReadAgainAfterARewriteWithItsMtimeSetBack(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	_, _ = grantsCoverMake(t, ac, "alice", "Alphaclient", Less{})
	if got := grantsCoverClients(t, ac); got != "Alphaclient" {
		t.Fatalf("to start with: %q", got)
	}
	st, err := os.Stat(ac.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(ac.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ac.GrantsPath(), []byte(strings.Replace(string(b), `"Alphaclient"`, `"Bravoclient"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(ac.GrantsPath(), st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := grantsCoverClients(t, ac); got != "Bravoclient" {
		t.Errorf("after the rewrite: %q", got)
	}
}

// grantsCoverMay: the user may give a connection more.
func grantsCoverMay() error { return nil }

// What gives a connection more is asked of may as it is written, and not
// made where may says no; what only takes away isn't asked.
func TestAWiderReachIsAskedAsItIsWritten(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	no := errors.New("no more")
	may := func() error {
		if ac.grantsMu.TryLock() {
			ac.grantsMu.Unlock()
			t.Error("asked without the connections' lock")
		}
		return no
	}
	reads := Less{ReadOnly: true}
	_, id := grantsCoverMake(t, ac, "alice", "C", reads)
	if _, err := ac.ReachGrant("alice", id, reads, Less{}, may); !errors.Is(err, no) {
		t.Errorf("wider: %v", err)
	}
	if g, _ := ac.UserGrant("alice", id); !g.Less.ReadOnly {
		t.Error("it writes")
	}
	less := Less{ReadOnly: true, Spaces: grantsCoverSpaces("dev")}
	if found, err := ac.ReachGrant("alice", id, reads, less, may); !found || err != nil {
		t.Errorf("narrower: %v %v", found, err)
	}
}
