package wiki

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

func TestSignupSettings(t *testing.T) {
	t.Parallel()
	hash := people.HashPassword("p")
	s, err := people.LoadSettings(mustParse(t, "signup-domains = Example.org, @b.net\nsignup-role = Editor\n"+
		"signup-approval = yes\n[user a]\npassword = "+hash+"\nemail = A@Example.org\npending = yes\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.SignupDomains, " ") != "example.org b.net" || s.SignupRole != people.RoleEditor || !s.SignupApproval {
		t.Errorf("%+v", s)
	}
	if u := s.Users["a"]; !u.Pending || !u.Disabled || u.Email != "a@example.org" {
		t.Errorf("%+v", u)
	}
	if s.UserByEmail("a@example.org") == nil || s.UserByEmail("b@example.org") != nil {
		t.Error("UserByEmail")
	}
	if !DomainAllowed(s, "x@b.net") || DomainAllowed(s, "x@c.net") || DomainAllowed(s, "x@sub.example.org") {
		t.Error("DomainAllowed")
	}
	if d, _ := people.LoadSettings(mustParse(t, "")); d.SignupRole != people.RoleViewer || d.SignupApproval || d.SignupDomains != nil {
		t.Errorf("defaults: %+v", d)
	}
	for text, want := range map[string]string{
		"signup-role = admin\n":                               "signup-role = admin isn't a role sign-up gives",
		"signup-approval = maybe\n":                           "signup-approval = maybe isn't yes or no",
		"signup-domains = example\n":                          "example isn't a mail domain",
		"[user a]\npassword = " + hash + "\npending = soon\n": "a's pending = soon isn't yes or no",
		"[user a]\npassword = " + hash + "\nemail = nope\n":   "a's email nope isn't a mail address",
	} {
		if _, err := people.LoadSettings(mustParse(t, text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// Approving: pending and disabled both go.
	old, _ := people.LoadSettings(mustParse(t, "[user a]\npassword = "+hash+"\npending = yes\n"))
	now, _ := people.LoadSettings(mustParse(t, "[user a]\npassword = "+hash+"\n"))
	if got := people.SettingsChange(old, now); got != "Change settings: approve a" {
		t.Errorf("change: %q", got)
	}
}

func TestHourlyCap(t *testing.T) {
	t.Parallel()
	wk := NewWiki()
	c := newHourlyCap(2)
	if !c.Take(wk.Spaces, "a") || !c.Take(wk.Spaces, "a") || c.Take(wk.Spaces, "a") || !c.Take(wk.Spaces, "b") {
		t.Error("cap")
	}
}

// fakeSMTP: an SMTP server on localhost that takes mail without TLS
// (starttls: it says it offers STARTTLS, which a test of the refusal
// needs only to see). It keeps the commands and the mail's text.
type fakeSMTP struct {
	ln       net.Listener
	mu       sync.Mutex
	commands []string
	data     string
}

func startSMTP(t *testing.T, starttls bool) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn, starttls)
		}
	}()
	return s
}

func (s *fakeSMTP) serve(conn net.Conn, starttls bool) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	say := func(line string) { conn.Write([]byte(line + "\r\n")) }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.commands = append(s.commands, line)
		s.mu.Unlock()
		switch verb := strings.ToUpper(strings.Fields(line + " x")[0]); verb {
		case "EHLO":
			if starttls {
				say("250-fake")
				say("250 STARTTLS")
			} else {
				say("250 fake")
			}
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *fakeSMTP) config(tlsMode string) MailConfig {
	host, port, _ := net.SplitHostPort(s.ln.Addr().String())
	m, err := store.LoadMail(envMap{"ZONE_SMTP_HOST": host, "ZONE_SMTP_PORT": port,
		"ZONE_SMTP_TLS": tlsMode, "ZONE_MAIL_FROM": "wiki@example.org"}.get)
	if err != nil {
		panic(err)
	}
	return m
}

type envMap map[string]string

func (e envMap) get(k string) string { return e[k] }
