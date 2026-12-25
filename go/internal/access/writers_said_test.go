package access

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// A space where no one who can sign in writes (its owner disabled) is said
// with names [], never null, which the browser can't read.
func TestASpaceWhereNoOneWritesIsSaidWithNoNames(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "x", "members = alice:reads, erin:owns\n")
	raw, _ := json.Marshal(ac.WritersSaid(AsUser("alice"))["x"])
	if string(raw) != `{"names":[]}` {
		t.Errorf("who writes in x is said as %s", raw)
	}
}

// Of the main space, whose lists say no members, the page is told enough to
// offer whom the server takes (WritesIn), and to name no one it couldn't
// (vera, a viewer, is none of those a task is given to).
func TestThePageOffersForTheMainSpaceWhomTheServerTakes(t *testing.T) {
	for _, c := range []struct {
		name, members string
		want          WritersOf
		said          bool
	}{
		{"all write", "everyone:writes, admins:owns", WritersOf{}, false},
		{"one is outside", "alice:writes, frank:writes, vera:writes, admins:owns", WritersOf{Names: []string{"alice", "dana", "frank"}}, true},
		{"one reads, one is outside", "alice:writes, frank:reads, vera:writes, admins:owns", WritersOf{Names: []string{"alice", "dana"}}, true},
		{"one reads", "alice:writes, bob:writes, frank:reads, admins:owns", WritersOf{Names: []string{"frank"}, Readers: true}, true},
		{"one reads, a viewer too", "alice:writes, bob:writes, frank:reads, vera:reads, admins:owns", WritersOf{Names: []string{"frank"}, Readers: true}, true},
		{"a viewer alone reads", "everyone:writes, vera:reads, admins:owns", WritersOf{}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			ac := spacesWiki(t)
			writeSpace(t, ac, place.MainSpaceFile, "members = "+c.members+"\n")
			got, said := ac.WritersSaid(AsUser("alice"))["main"]
			if said != c.said || !reflect.DeepEqual(got, c.want) {
				t.Errorf("who writes in the main space is said as %+v (%v), want %+v", got, said, c.want)
			}
			for _, name := range ac.Settings().AssignableUsers() {
				offered := !said || got.Readers != slices.Contains(got.Names, name) // writesIn in tasks-core.js
				if takes := ac.WritesIn(ac.Settings(), place.Everyone(), name); offered != takes {
					t.Errorf("%s is offered: %v, taken by the server: %v", name, offered, takes)
				}
			}
		})
	}
}
