package store

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

func zoneSettings(t *testing.T, text string) (*Settings, error) {
	t.Helper()
	f, err := settingsfile.Parse("config", text, people.SettingsKeys)
	if err != nil {
		t.Fatal(err)
	}
	return people.LoadSettings(f)
}

// The setting timezone names a zone of the IANA database, which the binary
// carries; anything else is refused when the settings are read.
func TestTimezoneSetting(t *testing.T) {
	t.Parallel()
	s, err := zoneSettings(t, "timezone = Europe/Vienna\n")
	if err != nil || s.Zone == nil || s.Zone.String() != "Europe/Vienna" {
		t.Fatalf("%v, %v", s, err)
	}
	if s, err := zoneSettings(t, ""); err != nil || s.Zone != nil || s.Timezone != "" {
		t.Errorf("unset: %+v, %v", s, err)
	}
	for _, bad := range []string{"Mars/Olympus", "Local", "Europe/Vienna x", "+02:00"} {
		if _, err := zoneSettings(t, "timezone = "+bad+"\n"); err == nil || !strings.Contains(err.Error(), "isn't a timezone") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
