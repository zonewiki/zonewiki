package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/store"
)

// signupSameFill: n sign-up links of other addresses opened in a wiki.
func signupSameFill(n int) func(*testing.T, *spacesTestWiki) {
	return func(t *testing.T, wk *spacesTestWiki) {
		t.Helper()
		mustDo(t, wk.changeLinks(func(links []WelcomeLink) ([]WelcomeLink, error) {
			for i := range n {
				links = append(links, WelcomeLink{Hash: fmt.Sprint(i), Kind: "signup", Email: fmt.Sprintf("a%d@example.org", i), Expires: wk.Now().Add(time.Hour).UTC()})
			}
			return links, nil
		}))
	}
}

// Asked for an account twice while the sign-up links run full or can't be
// kept, or no mail goes out, an address with an account gets the answers one
// without gets, and takes the same room: else the form tells a stranger who
// has an account. A refused one gets no mail.
func TestASignupAnswersAnAddressWithAnAccountAsAnyOther(t *testing.T) {
	const sent, full, failed = "sent", "full", "failed"
	nothing := func(*testing.T, *spacesTestWiki) {}
	for name, c := range map[string]struct {
		before, between func(*testing.T, *spacesTestWiki)
		says            [2]string
		open            int // sign-up links in the end; -1: they can't be read
	}{
		"room":               {nothing, nothing, [2]string{sent, sent}, 1},
		"the last place":     {signupSameFill(signupsOpen - 1), nothing, [2]string{sent, sent}, signupsOpen},
		"full":               {signupSameFill(signupsOpen), nothing, [2]string{full, full}, signupsOpen},
		"full since the ask": {nothing, signupSameFill(signupsOpen - 1), [2]string{sent, sent}, signupsOpen},
		"unreadable": {func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.WriteFile(wk.linksPath(), []byte("[{"), 0o600))
		}, nothing, [2]string{failed, failed}, -1},
		"unwritable": {func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.Mkdir(wk.linksPath()+".lock", 0o700))
		}, nothing, [2]string{failed, failed}, 0},
		"no mail": {func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.WriteFile(wk.StatePath("outbox"), nil, 0o600))
		}, nothing, [2]string{failed, failed}, 0},
	} {
		for _, email := range []string{"new@example.org", "Alice@example.org"} {
			t.Run(name+", "+email, func(t *testing.T) {
				wk, _ := spacesConfig(t, "base-url = https://wiki.example.org\n"+linkStampUser("alice", "role = admin\nemail = alice@example.org\n"))
				wk.Cfg.Signup, wk.Cfg.Mail = true, store.MailConfig{Spool: true}
				c.before(t, wk)
				for i, want := range c.says {
					if i == 1 {
						c.between(t, wk)
					}
					if got := signupSameAsk(wk, email); got != want {
						t.Errorf("ask %d: %s, want %s", i+1, got, want)
					}
				}
				if links, err := wk.ReadLinks(); (err != nil) != (c.open < 0) || err == nil && len(links) != c.open {
					t.Errorf("%d links open, %v; want %d", len(links), err, c.open)
				}
			})
		}
	}
}

// signupSameAsk: what email's sign-up came to, as the form tells it apart:
// "sent", "full" or "failed"; else what is wrong with it.
func signupSameAsk(wk *spacesTestWiki, email string) string {
	mails := func() int {
		m, _ := filepath.Glob(filepath.Join(wk.StatePath("outbox"), "*"))
		return len(m)
	}
	had := mails()
	err := wk.MailSignup(wk.Settings(), email)
	switch got := mails() - had; {
	case err == nil && got == 1:
		return "sent"
	case got != 0 || err == nil:
		return fmt.Sprintf("%d mails, %v", got, err)
	case errors.Is(err, ErrTooManySignups):
		return "full"
	}
	return "failed"
}
