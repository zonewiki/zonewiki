package content

import (
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// With a timezone, the wiki's clock, its day and the days it reads are that
// zone's, whatever the process's is; without, the process's.
func TestTheWikisDayIsItsTimezones(t *testing.T) {
	t.Parallel()
	cn := New(store.New(func(store.Commit) {}, func(_, _ *people.Settings) {}, func() {}), tasks.Hooks{TaskWritten: func(...tasks.TaskWrite) {}})
	old := cn.Current.Load()
	t.Cleanup(func() { cn.Current.Store(old) })
	// 23:30 UTC on the 25th: the 26th already in Vienna and in Kiritimati,
	// still the 25th in New York.
	at := time.Date(2026, 11, 25, 23, 30, 0, 0, time.UTC)
	plaintest.Set(t, &cn.Clock, func() time.Time { return at.In(cn.Zone()) })
	for name, day := range map[string]string{"Europe/Vienna": "2026-11-26", "Pacific/Kiritimati": "2026-11-26", "America/New_York": "2026-11-25", "UTC": "2026-11-25"} {
		s, err := zoneSettings(t, "timezone = "+name+"\n")
		if err != nil {
			t.Fatal(err)
		}
		cn.Current.Store(s)
		if cn.Zone().String() != name || tasksyntax.IsoDay(cn.Today()) != day || cn.Today().Location().String() != name {
			t.Errorf("%s: zone %s, today %s in %s", name, cn.Zone(), tasksyntax.IsoDay(cn.Today()), cn.Today().Location())
		}
		if d, ok := cn.ParseDay(day); !ok || !d.Equal(cn.Today()) {
			t.Errorf("%s: %s read as %s, today is %s", name, day, d, cn.Today())
		}
		if got := cn.FmtDate(at); got != day {
			t.Errorf("%s: a time shown as the day %s, not %s", name, got, day)
		}
		if env := cn.ZoneEnv(); len(env) != 1 || env[0] != "TZ="+name {
			t.Errorf("%s: git's environment %v", name, env)
		}
	}
	s, _ := zoneSettings(t, "")
	cn.Current.Store(s)
	if cn.Zone() != time.Local || cn.ZoneEnv() != nil {
		t.Errorf("unset: zone %s, git's environment %v", cn.Zone(), cn.ZoneEnv())
	}
}

func zoneSettings(t *testing.T, text string) (*people.Settings, error) {
	t.Helper()
	f, err := settingsfile.Parse("config", text, people.SettingsKeys)
	if err != nil {
		t.Fatal(err)
	}
	return people.LoadSettings(f)
}
