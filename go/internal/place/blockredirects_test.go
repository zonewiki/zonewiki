package place

import (
	"strings"
	"testing"
)

// Only the rules that lead to the space block; a neighbour's name, one of
// another case and another user's space of the name keep theirs, and an old
// link doesn't fall to the shorter rule above.
func TestBlockRedirectsBlocksTheKeysRulesAlone(t *testing.T) {
	table := "\tmain\nold dev\tdev\nprivate/alice\t~/alice/home\nprivate/alice/dev\t~/alice/dev\nprivate/alicia/dev\t~/alicia/dev\nspaces\t\nspaces/Dev\tDev\nspaces/dev-x\tdev-x\nspaces/dev2\tdev2\n"
	for key, want := range map[string]string{
		"dev":          strings.Replace(table, "old dev\tdev\n", "old dev\t\n", 1),
		"~/alice/dev":  strings.Replace(table, "\t~/alice/dev\n", "\t\n", 1),
		"de":           table,
		"~/alice/home": strings.Replace(table, "\t~/alice/home\n", "\t\n", 1),
	} {
		out, changed, err := BlockRedirects([]byte(table), key)
		if err != nil || string(out) != want || changed != (want != table) {
			t.Fatalf("%s: %v %v\n%s", key, changed, err, out)
		}
		if again, changed, err := BlockRedirects(out, key); err != nil || changed || string(again) != want {
			t.Errorf("%s, a second time: %v %v", key, changed, err)
		}
		r, err := ParseRedirects(out)
		if err != nil {
			t.Fatal(err)
		}
		if to, ok := r.To("private/alice/dev/plan"); key == "~/alice/dev" && ok {
			t.Errorf("an old link leads to %q", to)
		}
	}
	if out, changed, err := BlockRedirects([]byte("old\tdev/sub\nx\tdev2/sub\n"), "dev"); err != nil || !changed || string(out) != "old\t\nx\tdev2/sub\n" {
		t.Errorf("a rule into the space: %v %q", err, out)
	}
	if _, _, err := BlockRedirects([]byte("dev\tdev\nmarkedline\n"), "dev"); err == nil || strings.Contains(err.Error(), "markedline") {
		t.Errorf("a table that isn't one: %v", err)
	}
}
