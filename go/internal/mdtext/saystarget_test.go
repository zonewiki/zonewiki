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
		{"plan", "plan.pdf", true},
		{"Our plan", "../_assets/our-plan_.pdf", true},
		{"Our Big Plan", "/page/plans/our_big-plan", true},
		{"plans", "../plans/index.md", true},
		{"index", "../plans/index.md", true},
		{"📄 Our plan.pdf:", "Our%20plan.pdf", true},
		{"(plan.pdf ↗)", "plan.pdf", true},
		{"🎄", "🎄.md", true},
		{"C++", "c%2B%2B.md", true},
		{"→", "plan.md", false},
		{"plan 2", "plan.md", false},
		{"", "plan.md", false},
		{"Big costs", "#big-costs", true},
	} {
		if got := SaysTarget(c.words, c.target); got != c.want {
			t.Errorf("SaysTarget(%q, %q) = %v", c.words, c.target, got)
		}
	}
}
