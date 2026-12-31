package mdtext

import "testing"

// Words that are only the name of a link's target are told from an
// author's, however either is spelled.
func TestSaysTarget(t *testing.T) {
	for _, c := range []struct {
		words, target string
		want          bool
	}{
		{"Our plan.pdf", "../_assets/Our%20plan.pdf", true},
		{"plan", "../Plan.md#costs", true},
		{"plan.md", "/page/plans/plan?x=1", true},
		{"plan.md#costs", "plan.md#costs", true},
		{"../plans/plan.md", "../plans/plan.md", true},
		{"plans/plan", "/page/main/plans/plan", true},
		{"`plan.md`", "plan.md", true},
		{`Plan \[1\].pdf`, "Plan%20[1].pdf", true},
		{"Bob’s – a….pdf", "Bob's%20--%20a....pdf", true},
		{"üb.pdf", "u%CC%88b.pdf", true},
		{"100%.pdf", "100%25.pdf", true},
		{"plan", "https://wiki.example/page/plan", true},
		{"plan", "//wiki.example/plan", true},
		{"wiki.example", "https://wiki.example", false},
		{"the plan", "plan.md", false},
		{"lan", "plan.md", false},
		{"plan", "plan.pdf", false},
		{"", "plan.md", false},
		{"Costs", "#costs", false},
	} {
		if got := SaysTarget(c.words, c.target); got != c.want {
			t.Errorf("SaysTarget(%q, %q) = %v", c.words, c.target, got)
		}
	}
}
