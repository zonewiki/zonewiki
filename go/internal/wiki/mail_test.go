package wiki

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/store"
)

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

func (s *fakeSMTP) config(tlsMode string) store.MailConfig {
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
