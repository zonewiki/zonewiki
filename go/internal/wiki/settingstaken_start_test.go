package wiki

import "testing"

// A wiki NewWiki makes has its hook SettingsTaken: the call isn't
// nil-guarded (tookSettings), so a wiki without it would panic at the
// first change of the settings rather than keep a gone user's
// connections or a former admin's links.
func TestSettingsTakenIsSetByNewWiki(t *testing.T) {
	if NewWiki().SettingsTaken == nil {
		t.Fatal("NewWiki left SettingsTaken nil")
	}
}
