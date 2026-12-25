package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// require-email: read as yes or no, off unless set, named in the log's
// line of a change, the host's (an import leaves it out), and asked of a
// user by NeedsEmail: only with users, only without a confirmed address,
// never of a shared account, and only where the deployment sends mail.
func TestRequireEmailSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": false, "require-email = yes\n": true, "require-email = no\n": false} {
		s, err := people.LoadSettings(mustParse(t, text))
		if err != nil || s.RequireEmail != want {
			t.Errorf("%q: %v, %v", text, s.RequireEmail, err)
		}
	}
	if _, err := people.LoadSettings(mustParse(t, "require-email = always\n")); err == nil ||
		!strings.Contains(err.Error(), "line 1: require-email = always isn't yes or no") {
		t.Errorf("always: %v", err)
	}
	off := must(people.LoadSettings(mustParse(t, "")))
	hash := people.HashPassword("p")
	st := configStore(t, "require-email = yes\n"+
		"[user nobody]\npassword = "+hash+"\n[user waits]\npassword = "+hash+"\nemail-pending = w@example.org\n"+
		"[user has]\npassword = "+hash+"\nemail = h@example.org\n[user desk]\npassword = "+hash+"\nshared = yes\n")
	on := st.Settings()
	if got := people.SettingsChange(off, on); !strings.Contains(got, "require-email") {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(people.HostKeys, "require-email") {
		t.Error("require-email is the host's: an import leaves it out")
	}
	if st.NeedsEmail(on, on.Users["nobody"]) {
		t.Error("NeedsEmail without mail in the deployment")
	}
	set(t, &st.Cfg.Mail.Spool, true)
	for name, want := range map[string]bool{"nobody": true, "waits": true, "has": false, "desk": false, "gone": false} {
		if got := st.NeedsEmail(on, on.Users[name]); got != want {
			t.Errorf("NeedsEmail(%s) = %v", name, got)
		}
	}
	offUsers := must(people.LoadSettings(mustParse(t, "[user nobody]\npassword = "+hash+"\n")))
	if st.NeedsEmail(offUsers, offUsers.Users["nobody"]) {
		t.Error("NeedsEmail without require-email")
	}
}

func TestTrustedProxies(t *testing.T) {
	t.Parallel()
	st := configStore(t, "")
	if got := fmt.Sprint(st.Settings().TrustedProxies); got != "[127.0.0.0/8 ::1/128]" {
		t.Errorf("default: %s", got)
	}
	st = configStore(t, "trusted-proxies = 172.17.0.1, 10.1.2.3/8\n")
	if got := fmt.Sprint(st.Settings().TrustedProxies); got != "[172.17.0.1/32 10.0.0.0/8]" {
		t.Errorf("set: %s", got)
	}
	st = configStore(t, "trusted-proxies =\n")
	if len(st.Settings().TrustedProxies) != 0 {
		t.Errorf("empty: none trusted, not %v", st.Settings().TrustedProxies)
	}
	f := &settingsfile.File{Top: map[string]settingsfile.Value{"trusted-proxies": {Value: "my-proxy", Line: 3}}}
	if _, err := people.LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 3: trusted-proxies = my-proxy isn't an IP address") {
		t.Errorf("a name: %v", err)
	}
}

// An id copied by hand into another group's section is no reason to refuse
// the file, at a start or a reload: the settings are taken, and the log names
// both sections each time.
func TestACopiedGroupIDIsTakenAndLogged(t *testing.T) { // not beside others: it reads what goes to stderr
	st := configStore(t, "")
	const text = "[group dev]\nid = 9f2c41d07ab35e68\n[group ops]\nid = 9f2c41d07ab35e68\n"
	s, err := people.LoadSettings(mustParse(t, text))
	if err != nil {
		t.Fatal(err)
	}
	for when, take := range map[string]func(){
		"the start": func() { st.StartSettings(s) },
		"a reload": func() {
			if err := settingsfile.Write(st.ConfigPath(), text); err != nil {
				t.Fatal(err)
			}
			st.LastLook, st.LastStat = time.Time{}, nil
			if s, err := st.TakeSettings(); s == nil || err != nil {
				t.Errorf("the reload took %v, %v", s != nil, err)
			}
		},
	} {
		log := openStoreStderr(t, take)
		for _, group := range []string{"[group dev]", "[group ops]"} {
			if strings.Count(log, group) != 1 {
				t.Errorf("%s: %s is in the log %d times: %q", when, group, strings.Count(log, group), log)
			}
		}
	}
}
