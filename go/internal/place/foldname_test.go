package place_test

import (
	"strings"
	"testing"
	"unicode"
	"zonewiki/internal/place"
)

// FoldName folds as EqualFold compares (B6.8f): two letters fold alike
// exactly where EqualFold takes them for one, for every letter that has
// another case, and a name a user or space may have is its own fold.
func TestFoldNameFoldsAsEqualFoldCompares(t *testing.T) {
	t.Parallel()
	var cased []rune
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if unicode.SimpleFold(r) != r {
			cased = append(cased, r)
		}
	}
	for _, a := range cased {
		for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
			if place.FoldName(string(a)) != place.FoldName(string(f)) {
				t.Errorf("%U and %U: EqualFold takes them for one, FoldName %q and %q", a, f, place.FoldName(string(a)), place.FoldName(string(f)))
			}
		}
		if low := unicode.ToLower(a); !strings.EqualFold(string(a), string(low)) && place.FoldName(string(a)) == place.FoldName(string(low)) {
			t.Errorf("%U and %U: EqualFold sets them apart, FoldName folds both to %q", a, low, place.FoldName(string(a)))
		}
	}
	for _, c := range []struct{ in, want string }{{"lift", "lift"}, {"LIFT", "lift"}, {"lİft", "lİft"}, {"lıft", "lıft"},
		{"Kiln", "kiln"}, {"ſhed", "shed"}, {"dev-2", "dev-2"}, {"CafÉ", "cafÉ"}} {
		if got := place.FoldName(c.in); got != c.want {
			t.Errorf("FoldName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
