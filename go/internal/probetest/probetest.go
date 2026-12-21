// Package probetest names the probe of a place its asker can't see
// (design 6e-probe): three places in each of three states, made (a store
// of its own), listed but not made (its space's file, no store) and
// absent, the files a test's wiki holds for them, and a look at every
// rel the store is told (store.Routed) that fails the test on one of
// those places while an asker who sees none of them asks (Unseen). Each
// test package puts the files in its own wiki (wikitest.ProbeWiki for
// the doors, a layer's test helper below the wiki), as only the wiki
// holds a store. A test file can't be imported, so this is a package; it
// imports of Zonewiki only asker. Only tests may import it.
package probetest

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/asker"
)

// Triple: one kind of place in the probe's three states, each as its
// folder under place.SpaceStores.
type Triple struct{ Made, Unmade, Absent string }

// States: the triple's folders, made first.
func (tr Triple) States() []string { return []string{tr.Made, tr.Unmade, tr.Absent} }

// The probe's places, their names unusual (no other word of Zonewiki's
// holds them) and of equal length within a triple, so an answer naming
// one is held to another's with the name swapped (Swap) and no length
// told apart. alice is in the spaces zqmade and zqlist and has the
// private spaces zpmade and zplist; zqnone, zpnone and the user ghost are
// nowhere; carol is a user whose home has no store. alice reads the space
// zqread and writes nothing there.
var (
	Spaces  = Triple{"zqmade", "zqlist", "zqnone"}
	Private = Triple{"~/alice/zpmade", "~/alice/zplist", "~/alice/zpnone"}
	Homes   = Triple{"~/alice/home", "~/carol/home", "~/ghost/home"}
	Triples = []Triple{Spaces, Private, Homes}
)

// ReadOnly: the made space alice reads alone, a store of its own.
const ReadOnly = "zqread"

// Page: the page each made place holds, in no other word.
const Page = "quillon"

// Bob: the user in none of the probe's places. Narrowed: alice's
// connection given the main space alone (no private place), who sees
// none of them either.
var (
	Bob      = asker.User("bob")
	Alice    = asker.User("alice")
	Narrowed = asker.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"})
)

// Users: the probe's users, each an editor.
func Users() []string { return []string{"alice", "bob", "carol"} }

// SpaceFiles: the spaces' files by their names in the spaces' folder
// (people.SpaceFilesDir): the made and the listed space with alice
// writing, ReadOnly with her reading, her made and listed private
// spaces.
func SpaceFiles() map[string]string {
	return map[string]string{
		Spaces.Made: "members = alice:writes\n", Spaces.Unmade: "members = alice:writes\n", ReadOnly: "members = alice:reads\n",
		"~alice/zpmade": "title = Made\n", "~alice/zplist": "title = List\n",
	}
}

// Stores: the stores the probe's wiki is kept in under place.SpaceStores,
// each holding Page: the main space's, the made places' and ReadOnly's.
func Stores() []string {
	return []string{"main", Spaces.Made, ReadOnly, Homes.Made, Private.Made}
}

// Lay: the probe's files put in a test's wiki: each space's file handed
// to space (which writes and takes it up), and Page written in each of
// Stores below data, the wiki's folder. The stores' keys back, for the
// test's SplitStores: a layer's test wiki holds them its own way
// (wikitest.ProbeWiki for the doors).
func Lay(t testing.TB, data string, space func(name, text string)) []string {
	t.Helper()
	for name, text := range SpaceFiles() {
		space(name, text)
	}
	for _, k := range Stores() {
		p := filepath.Join(data, filepath.FromSlash(k), Page+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Quillon\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return Stores()
}

// Probe: the look of one test (New).
type Probe struct {
	t     testing.TB
	mu    sync.Mutex
	armed bool
}

// New: the probe's look for the test t, its Routed to be set as the
// test's store's (store.Store.Routed).
func New(t testing.TB) *Probe { return &Probe{t: t} }

// Places: the nine folders of the probe's triples.
func Places() []string {
	var out []string
	for _, tr := range Triples {
		out = append(out, tr.States()...)
	}
	return out
}

// Swap: s with each of the probe's places named in it as "PLACE", so an
// answer at one state is held to another's by its words alone.
func Swap(s string) string {
	for _, f := range Places() {
		s = strings.ReplaceAll(s, f, "PLACE")
	}
	return s
}

// Unseen: ask called while the probe fails its test on any rel of its
// places told the store (store.Routed): what an asker who sees none of
// them (Bob, Narrowed) asks, so no answer can rest on the store's.
func (p *Probe) Unseen(ask func()) {
	p.mu.Lock()
	p.armed = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.armed = false
		p.mu.Unlock()
	}()
	ask()
}

// Routed: store.Routed's look: a rel in one of the probe's places told
// the store while Unseen runs fails the test.
func (p *Probe) Routed(rel string) {
	p.mu.Lock()
	armed := p.armed
	p.mu.Unlock()
	if !armed {
		return
	}
	for _, f := range Places() {
		if rel == f || strings.HasPrefix(rel, f+"/") {
			p.t.Errorf("probetest: the store was asked of %q, in a place its asker doesn't see", rel)
			return
		}
	}
}
