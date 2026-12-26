package store

import "testing"

// TestNewInFiresNoHook: NewIn tells none of its hooks, with pages
// and settings to land, so a wiki can make its store first and assemble
// its layers around it after (wiki's NewWikiIn): a hook fired before
// would find no layer to tell.
func TestNewInFiresNoHook(t *testing.T) {
	t.Parallel()
	fired := 0
	st, err := NewIn(t.TempDir(), map[string]string{"a": "# A\n", "b/c": "# C\n"}, "noshare = #noshare, secret/\n",
		func(Commit) { fired++ }, func(_, _ *Settings) { fired++ }, func() { fired++ })
	if err != nil {
		t.Fatal(err)
	}
	if st.ClosePages(); fired != 0 {
		t.Fatalf("NewIn fired %d hooks, want none", fired)
	}
}
