package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki/wikitest"
)

// A login code allowed before a reset and exchanged while a save on the
// host keeps the old password in effect gives tokens that end once the new
// one is in effect: the reset's page says it may have been set, and names
// neither the file nor its lines.
func TestACodeFromBeforeAResetEndsWithItsLateNewPassword(t *testing.T) {
	wk, sv, h, _, clientID := oauthFlowSetup(t)
	token, err := wk.Spaces.MakeLink(wk.Store.Settings(), "reset", "alice", "", "bob")
	if err != nil {
		t.Fatal(err)
	}
	code := oauthFlowCode(sv, clientID)
	path, reset := wk.Store.StatePath("config"), ""
	var w *httptest.ResponseRecorder
	wikitest.SetupReloadRace(t, wk, "# Zonewiki's settings and users", func() { // the line its write puts first
		w = oauthFlowDo(h, "POST", "/welcome/"+token, "192.0.2.7", nil, url.Values{"password": {"new-password"}, "again": {"new-password"}})
	}, func() error {
		b, err := os.ReadFile(path)
		reset = string(b)
		return errors.Join(err, settingsfile.Write(path, "[user\n"+reset))
	})
	if body := w.Body.String(); w.Code == http.StatusSeeOther || !strings.Contains(body, "may have been set") || strings.Contains(body, "config") {
		t.Errorf("the reset's page: %d %s", w.Code, body)
	}

	w = oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.8", nil, oauthFlowExchange(clientID, code))
	given, _ := oauthFlowJSON(t, w)["access_token"].(string)
	if _, _, _, ok := sv.connectionUser(wk.Store.Settings(), given); !ok {
		t.Fatalf("the old code gave no connection under the old password: %d %s", w.Code, w.Body)
	}
	wikitest.Rewrite(t, path, reset+"# mended\n")
	change(t, wk, func(f *settingsfile.File) { f.Set("bob", "email", "bob@example.org") })()
	if !people.CheckPassword("new-password", wk.Store.Settings().Users["alice"].PasswordHash) {
		t.Fatal("the new password isn't in effect")
	}
	if _, _, _, ok := sv.connectionUser(wk.Store.Settings(), given); ok {
		t.Error("the old code's connection works under the new password")
	}
}
