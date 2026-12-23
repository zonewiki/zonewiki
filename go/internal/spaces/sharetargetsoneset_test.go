package spaces

import (
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
)

// Move to space… offers bob spaces, titles and questions of one set of
// settings: with bob taken off shed as frank comes in, at each of the
// looks its answer takes at the store, it is the answer of the settings
// before or of those after, whole, and names what neither tells him never.
func TestShareTargetsAreOfOneSetOfSettings(t *testing.T) {
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "title = Team\nmembers = alice:owns, bob:writes\n")
	before := wk.Settings()
	spacesWriteSpace(t, wk, "shed", "title = Secret now\nmembers = alice:owns, frank:writes\n")
	after := wk.Settings()
	targets := func(on *people.Settings, routed func(string)) []ShareTarget {
		wk.Store.Current.Store(on)
		wk.Store.Routed = routed
		defer func() { wk.Store.Routed = nil }()
		return wk.ShareTargets(access.AsUser("bob"), layouttest.Space("garden", "beds"))
	}
	looks := 0
	was, now := targets(before, func(string) { looks++ }), targets(after, nil)
	if reflect.DeepEqual(was, now) || looks == 0 {
		t.Fatalf("the settings change nothing bob is offered (%+v), or the store isn't looked at (%d)", was, looks)
	}
	for at := 1; at <= looks; at++ {
		n := 0
		got := targets(before, func(string) {
			if n++; n == at {
				wk.Store.Current.Store(after)
			}
		})
		if !reflect.DeepEqual(got, was) && !reflect.DeepEqual(got, now) {
			t.Errorf("changed at look %d of %d, bob is offered %+v", at, looks, got)
		}
	}
}
