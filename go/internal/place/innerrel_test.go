package place_test

import (
	"testing"
	"zonewiki/internal/place"
)

func TestInnerRelIsTheRelInsideItsSpace(t *testing.T) {
	t.Parallel()
	type at struct {
		inner string
		ok    bool
	}
	spaces := place.FromSpace(place.SpaceStores, "dev")
	for _, c := range []struct {
		f    place.From
		rel  string
		want at
	}{
		{spaces, "dev/notes/idea", at{"notes/idea", true}},
		{spaces, "~/alice/home/x", at{"x", true}},
		{spaces, "main/recipes/soup", at{"recipes/soup", true}},
		{spaces, "x", at{"", false}},
		{spaces, "~/alice/x", at{"", false}},
		{spaces, "_assets/logo.png", at{"", false}},
		{place.From{}, "dev/idea", at{"", false}},
	} {
		if inner, ok := place.InnerRel(c.f, c.rel); (at{inner, ok}) != c.want {
			t.Errorf("InnerRel(%+v, %q) = %q, %v; want %q, %v", c.f, c.rel, inner, ok, c.want.inner, c.want.ok)
		}
	}
}
