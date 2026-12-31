// Moving a whole wiki (Moving a wiki in docs/spec/deployment.md): zonewiki
// export writes it to one file, zonewiki import makes a wiki from such a
// file in an empty folder. The file is a clone of the wiki's git repository
// with its settings file beside it, and what each user keeps beside the wiki
// (transferstate.go: what they watch, have seen and want mailed), so a wiki
// moves with its history and with its users, who sign in as before
// (internal/wikiarchive).
//
// An export reads the wiki as a git client would, so it works while Zonewiki
// runs. An import takes the file for what anyone may have made (a hosted
// Zonewiki imports its customers' uploads): it reads the history's objects and
// refs, the settings file and the users' files, fetches the history into a repository of its
// own and checks the files out of that, so the archive's hooks, git config
// and work tree are never used.
//
// Here is what both commands use: their git calls and the stop of a command,
// how they print names, and the settings file as an import writes it. The
// export is transferexport.go's, what it leaves out transferleftout.go's,
// the import transferimport.go's and its reading of the archive
// transferarchive.go's.

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// transferTimeout: how long one git call of an export or an import may
// take: the clone, the fetch or the checkout of a whole wiki.
const transferTimeout = time.Hour

// transferGit runs git in repo (gitrepo.Repo{Dir: dir} names dir's
// repository: never one around dir), for as long as a whole wiki takes,
// or until the command is stopped (stop, onInterrupt's; nil: never).
// Ended by the stop, it waits for the stop's exit rather than go on to
// the next step (unlessStopped).
func transferGit(stop *transferStop, repo gitrepo.Repo, args ...string) store.GitResult {
	var res store.GitResult
	stop.unlessStopped(func() { res = repo.Run(stop.context(), gitrepo.Call{Timeout: transferTimeout}, args...) })
	return res
}

// transferStop: what onInterrupt hands a command for its git calls
// (transferGit): ctx, ended when the command is stopped, and running,
// held by the git call that runs, which the stop waits for.
type transferStop struct {
	ctx     context.Context
	running sync.Mutex
}

// context: what ends the command's git calls; a nil stop's never ends.
func (stop *transferStop) context() context.Context {
	if stop == nil {
		return context.Background()
	}
	return stop.ctx
}

// unlessStopped runs do, which the stop waits for before its cleanup, so
// do is short or ends with stop.ctx; once the command is stopped it doesn't
// run it, but waits for the stop's exit. A nil stop is never stopped.
func (stop *transferStop) unlessStopped(do func()) {
	if stop == nil {
		do()
		return
	}
	stop.running.Lock()
	if stop.ctx.Err() == nil {
		do()
	}
	stop.running.Unlock()
	if stop.ctx.Err() != nil {
		select {}
	}
}

// onInterrupt runs cleanup and exits when the command is stopped (^C, a
// kill), after it has ended the git the command runs (transferGit, with
// what it returns) and waited for it: git runs in a process group of its
// own (gitrepo), which the terminal's ^C doesn't reach, and went on
// writing into the folder cleanup removes. The returned function ends
// that, once the command is done.
func onInterrupt(cleanup func()) (*transferStop, func()) {
	return onInterruptExit(130, cleanup, os.Interrupt, syscall.SIGTERM)
}

// onInterruptExit: onInterrupt, its exit code code, on the signals sigs.
// A command that writes files of its own between its git calls holds
// stop.running while it writes each, so that cleanup never runs beside
// such a write.
func onInterruptExit(code int, cleanup func(), sigs ...os.Signal) (*transferStop, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	stop := &transferStop{ctx: ctx}
	ch, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(ch, sigs...)
	go func() {
		select {
		case <-ch:
			cancel() // gitrepo kills git's group
			stop.running.Lock()
			cleanup()
			os.Exit(code)
		case <-done:
		}
	}()
	return stop, func() { signal.Stop(ch); close(done) }
}

// printableWriter: what the host's commands say (export, import),
// with names read from files in it (a folder's, an archive's entries and
// lines), as a terminal may be shown it (oplog.Printable): such a name
// can't clear the screen or set the window's title. Each write is a whole
// message, as fmt writes one; never the archive itself.
type printableWriter struct{ w io.Writer }

func (p printableWriter) Write(b []byte) (int, error) {
	if _, err := io.WriteString(p.w, oplog.Printable(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// shownNames: the first three of names, and how many more there are, on
// one line: a line break in a name can't begin one that looks Zonewiki's.
func shownNames(names []string) string {
	shown := strings.Join(names[:min(len(names), 3)], ", ")
	if len(names) > 3 {
		shown += fmt.Sprintf(" and %d more", len(names)-3)
	}
	return oneLine(shown)
}

// oneLine: s with each line break in it, Unicode's own two too, written as
// Go escapes it.
func oneLine(s string) string {
	return strings.NewReplacer("\n", `\n`, "\u2028", `\u2028`, "\u2029", `\u2029`).Replace(s)
}

// importedSettings: the settings file an import writes, from the archive's
// text: without the settings that are a host's (HostKeys), and with
// usersOnly without any but the users, the groups and UsersOnlyKeys. Also
// the users' names and the keys left out. An error for a file Zonewiki
// wouldn't start with, as it stands after that.
func importedSettings(text string, usersOnly bool) (out string, users, left []string, err error) {
	f, err := people.ParseConfig(text)
	if err != nil {
		return "", nil, nil, err
	}
	for _, key := range people.ConfigKeys {
		if _, set := f.Top[key]; !set {
			continue
		}
		if slices.Contains(people.HostKeys, key) || usersOnly && !slices.Contains(people.UsersOnlyKeys, key) {
			f.Unset("", key)
			left = append(left, key)
		}
	}
	if usersOnly {
		// A user's address counts as not confirmed on the host a wiki moves
		// to, which answers for the mail it sends: its owner confirms it
		// there (email.go).
		for _, u := range f.Users {
			if email := u.Values["email"].Value; email != "" {
				f.Unset(u.Name, "email")
				f.Set(u.Name, "email-pending", email)
			}
		}
	}
	out = f.Text()
	if f, err = people.ParseConfig(out); err == nil {
		_, err = people.LoadSettings(f)
	}
	if err != nil {
		return "", nil, nil, err
	}
	for _, u := range f.Users {
		users = append(users, u.Name)
	}
	return out, users, left, nil
}
