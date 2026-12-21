package access

// NameFor: the one gate of a typed name for its asker (design 6e-probe),
// on the probe's places (probetest).

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// nameForProbe: a test's Access holding the probe's places (probetest)
// on SpaceStores with git, and the probe's look set as its store's;
// skipped without git, or where the wiki is kept in another store.
func nameForProbe(t *testing.T) (*Access, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	ac := testAccess(t, nil)
	s := ac.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	for name, text := range probetest.SpaceFiles() {
		writeSpace(t, ac, name, text)
	}
	var keys []storage.StoreKey
	for _, k := range probetest.Stores() {
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(k), probetest.Page+".md")
		mustDo(t, os.MkdirAll(filepath.Dir(p), 0o777))
		mustDo(t, os.WriteFile(p, []byte("# Quillon\n"), 0o666))
		keys = append(keys, storage.StoreKey(k))
	}
	ac.SplitStores(place.SpaceStores, keys)
	ac.Cfg.Caps.History = true
	mustDo(t, ac.GitSetup())
	pr := probetest.New(t)
	ac.Routed = pr.Routed
	return ac, pr
}

// TestNameForTellsAnUnseenPlaceNothing: for bob, in none of the probe's
// places, and for alice's connection given the main space alone, every
// page of the nine places is NameUnseen, made, listed or absent, and the
// store isn't asked of any of them; a name the rules refuse is
// NameRefused whoever asks; alice sees her made places' pages kept and the
// listed ones' not (no store gives them a file), and the probe's folders
// are where the layout keeps those places.
func TestNameForTellsAnUnseenPlaceNothing(t *testing.T) {
	ac, pr := nameForProbe(t)
	l := place.SpaceStores
	zp, _ := l.PrivateSpaceFolder("alice", "zpmade")
	if got := [3]string{l.SpaceFolder("zqmade"), zp, l.UserFolder("alice")}; got != [3]string{probetest.Spaces.Made, probetest.Private.Made, probetest.Homes.Made} {
		t.Fatalf("the layout keeps the made places at %q", got)
	}
	for _, who := range []Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, f := range probetest.Places() {
				for _, slug := range []string{f + "/" + probetest.Page, f + "/new", f + "/page"} {
					if got := ac.NameFor(who, slug); got != NameUnseen {
						t.Errorf("NameFor(%v, %q) = %d, want NameUnseen", who, slug, got)
					}
				}
			}
		})
	}
	for _, who := range []Asker{probetest.Bob, probetest.Alice, probetest.Narrowed} {
		for _, slug := range []string{"_assets/x", "..", "zqmade/a\nb", "zqmade/_assets/x", "zqnone/../../x"} {
			if got := ac.NameFor(who, slug); got != NameRefused {
				t.Errorf("NameFor(%v, %q) = %d, want NameRefused", who, slug, got)
			}
		}
	}
	for slug, want := range map[string]Naming{
		"zqmade/" + probetest.Page: NameKept, "zqmade/new": NameKept, "~/alice/zpmade/x": NameKept, "~/alice/home/x": NameKept, "main/x": NameKept,
		"zqlist/x": NameUnkept, "~/alice/zplist/x": NameUnkept,
		"zqnone/x": NameUnseen, "~/alice/zpnone/x": NameUnseen, "~/carol/home/x": NameUnseen, "~/ghost/home/x": NameUnseen,
	} {
		if got := ac.NameFor(probetest.Alice, slug); got != want {
			t.Errorf("NameFor(alice, %q) = %d, want %d", slug, got, want)
		}
	}
	if got := ac.NameFor(probetest.Narrowed, "main/x"); got != NameKept {
		t.Errorf("NameFor(narrowed alice, main/x) = %d, want NameKept", got)
	}
}

// TestNameForOfAnUnreadSpaceIsUnseen: alice's private space whose file
// can't be read is no one's (CanSee fails closed): its pages are
// NameUnseen for her too, and its store, made, isn't asked.
func TestNameForOfAnUnreadSpaceIsUnseen(t *testing.T) {
	ac, pr := nameForProbe(t)
	p := ac.StatePath(people.SpaceFilesDir, "~alice", "zpmade")
	mustDo(t, os.Remove(p))
	mustDo(t, os.Mkdir(p, 0o700))
	ac.TakeSpacesNow()
	pr.Unseen(func() {
		if got := ac.NameFor(probetest.Alice, probetest.Private.Made+"/"+probetest.Page); got != NameUnseen {
			t.Errorf("NameFor(alice, her unread space's page) = %d, want NameUnseen", got)
		}
	})
}
