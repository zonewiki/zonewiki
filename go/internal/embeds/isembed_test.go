package embeds

import "testing"

// isEmbedInlineKind: embedsKind read in a task's text too.
type isEmbedInlineKind struct{ embedsKind }

func (isEmbedInlineKind) Inline() bool { return true }

// IsEmbed: a link is an embed where a kind's pattern matches all of it;
// in a task's text only an Inline kind's. A nil Kinds has none.
func TestIsEmbedIsAKindsWholeMatch(t *testing.T) {
	t.Parallel()
	ks := Of(newEmbedsKind("tasks", false), isEmbedInlineKind{newEmbedsKind("task", false)})
	for _, c := range []struct {
		link         string
		page, inline bool
	}{
		{"[[tasks:list=todo]]", true, false},
		{"[[task:abc]]", true, true},
		{"[[ tasks:x]]", false, false},
		{"[[Tasks:x]]", false, false},
		{"[[tasks:x|y]] [[z]]", false, false},
		{"[[plan]]", false, false},
	} {
		if got := ks.IsEmbed(c.link, false); got != c.page {
			t.Errorf("%q in a page: %v", c.link, got)
		}
		if got := ks.IsEmbed(c.link, true); got != c.inline {
			t.Errorf("%q in a task: %v", c.link, got)
		}
	}
	var none *Kinds
	if none.IsEmbed("[[tasks:x]]", false) || Of().IsEmbed("[[tasks:x]]", false) {
		t.Error("no kinds: an embed")
	}
}
