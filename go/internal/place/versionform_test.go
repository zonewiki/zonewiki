package place

import "testing"

// No rule for a name that can be a part of a store's key (a user's, a
// group's or made space's, a space's, a private space's) takes a
// character a version's outward form uses (version form D prints a
// version of a list door as "<hash>@<the space's folder>", and
// storage.ParseVersionAt reads its key of lower-case folders joined by
// "/"), nor one undo_changes splits its list on (whitespace, ",").
func TestNoNameRuleTakesAVersionFormsCharacters(t *testing.T) {
	rules := map[string]func(string) bool{
		"UserNameRE":       UserNameRE.MatchString,
		"GroupNameRE":      GroupNameRE.MatchString,
		"SpaceName":        SpaceName,
		"PrivateSpaceName": PrivateSpaceName,
	}
	for rule, takes := range rules {
		for _, name := range []string{"a@b", "a b", "a\tb", "a\nb", "a,b", "a/b", "Dev", "@", ",", " dev", "dev "} {
			if takes(name) {
				t.Errorf("%s takes %q: a version's outward form rests on no name holding \"@\", whitespace, \",\", \"/\" or an upper-case letter; a name from a mail address needs another spelling first", rule, name)
			}
		}
	}
}
