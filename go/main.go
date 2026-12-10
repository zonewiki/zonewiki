// Zonewiki's command line: main, which starts the web server with its
// flags, the usage text, and the table of the commands zonewiki NAME runs:
// zonewiki eval measures retrieval (eval.go); zonewiki user, group and
// config edit and check the settings file (commands.go); zonewiki export
// and import move a whole wiki (transfer.go); zonewiki manual writes the
// docs as HTML (help.go). Here are the commands of their own: version,
// health (whether a running Zonewiki answers, the container's healthcheck),
// licenses, and upgrade --dry-run (what the next start moves into spaces/).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
	"zonefiles"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/web"
	"zonewiki/internal/wiki"
)

const usage = `Usage: zonewiki [--addr ADDRESS] [--init] [--public FOLDER] [--docs FOLDER]
  serve the wiki in ZONE_DATA (http://localhost:5080, this machine alone unless ZONE_ALLOW_REMOTE;
  --addr unix:PATH: on a Unix socket, for a reverse proxy on this machine)

Commands:
  user COMMAND               the wiki's users (add, passwd, token, role, email, group, disable,
                             enable, invite, reset, remove, list)
  group COMMAND              the wiki's groups: what one includes, its owners (includes, owners, list)
  space COMMAND              the wiki's spaces: their member lists and titles (list, add, members, title)
  config COMMAND             the wiki's settings file .zone/config (check, set, unset, passwd, token)
  export [--output FILE]     write the whole wiki to one file, with its history and its users, to
                             move it to another Zonewiki
  import FILE                make the wiki from such a file, in an empty ZONE_DATA
  upgrade --dry-run          what the next start does to bring the wiki's files to this Zonewiki's
                             format (users' and groups' folders into spaces/), changing nothing
  eval [--k N] [--new] FILE  measure search_wiki's retrieval against the questions in FILE
  health [ADDR]              whether a Zonewiki running here answers (the container's healthcheck)
  manual DIR                 write the manual and the spec to DIR as HTML fragments, for a website
  licenses                   the licenses of what this binary holds (Zonewiki's, Go's, the libraries')
  version                    this binary's version and build (--version too)
  help                       this text; zonewiki COMMAND --help a command's

Environment:
  ZONE_DATA                  the wiki's folder (default ~/zonewiki, made at the first start; a folder
                             that is set must exist)
  ZONE_INIT                  1: make the wiki's folder a wiki though it holds files already (--init)
  ZONE_ALLOW_REMOTE          1: open Zonewiki to the network: --addr :PORT on every interface, not only
                             localhost, and every IP address let in (unless hosts is set)
  ZONE_BIND                  the address the container's port is published on (compose sets it): not
                             localhost's, and no login yet, Zonewiki asks for a password in the browser first
  ZONE_HOST_DATA             the wiki's folder as the host sees it, for the MCP tools' file: lines
  ZONE_SEMANTIC_SEARCH       on: semantic search besides keywords (a model of 0.32 GB)
  ZONE_MODEL_DIR             where the semantic model's files are
  ZONE_PUBLIC                view: anyone reads the shared pages without signing in; edit: and edits
                             them (needs users; no tasks, notes or private pages for visitors)
  ZONE_SIGNUP                1: people may make an account at /signup (needs mail, users, base-url)
  ZONE_SMTP_HOST, _PORT      the mail server Zonewiki sends its mail through (port default 587)
  ZONE_SMTP_USER, _PASSWORD  signing in to it (only over TLS, or to this machine)
  ZONE_SMTP_TLS              starttls (default), tls (465) or none
  ZONE_MAIL_FROM             the address Zonewiki's mail comes from
  ZONE_MAIL_SPOOL            1: no mail server; each mail is a file in the wiki's .zone/outbox/,
                             which whoever runs the host sends
  ZONE_BUILD                 the build shown next to the version
  ZONE_IDLE_EXIT             15m: exit after that long without a request, for a Zonewiki systemd starts
                             on its socket (--addr fd:3) when the next one comes

Flags:`

// printUsage: the usage text, then the flags.
func printUsage() {
	fmt.Fprintln(flag.CommandLine.Output(), usage)
	printFlags(flag.CommandLine)
}

// printFlags: fs's flags as --name VALUE and their usage, in a column with
// the commands' (flag.PrintDefaults would show them with one dash, which
// works too).
func printFlags(fs *flag.FlagSet) {
	fs.VisitAll(func(f *flag.Flag) {
		value, text := flag.UnquoteUsage(f)
		name := "--" + f.Name
		if value != "" {
			name += " " + strings.ToUpper(value)
		}
		if f.DefValue != "" && f.DefValue != "false" {
			text += " (default " + f.DefValue + ")"
		}
		fmt.Fprintf(fs.Output(), "  %-26s %s\n", name, text)
	})
}

func main() {
	wk := wiki.NewWiki() // the wiki this process serves
	addr := flag.String("addr", ":5080", "the `address` to listen on (:PORT: on localhost, on every interface with ZONE_ALLOW_REMOTE; 0.0.0.0:PORT: every interface; 127.0.0.1:0: a free port; unix:PATH: a Unix socket; fd:3: the socket systemd hands over)")
	public := flag.String("public", "", "the `folder` of the browser code (default: public/ next to the binary or in its checkout, else the copy built into it)")
	flag.StringVar(&content.DocsDir, "docs", "", "the `folder` of README.md and docs/ (the manual, the spec), for /help and zone_help (default: beside the browser code's folder, else the copy built into the binary)")
	initWiki := flag.Bool("init", false, "make the wiki's folder a wiki though it holds files already (ZONE_INIT=1 does the same): its files become the wiki's pages and its first commit")
	semanticTest := flag.String("semantic-test", "", "the tests' embedder and index state, as `JSON` (internal/semantic/embedtest.go)")
	flag.Usage = printUsage
	if len(os.Args) > 1 {
		if run := commands[os.Args[1]]; run != nil {
			os.Exit(run(wk, os.Args[2:]))
		}
	}
	flag.Parse()
	s := wk.OpenFolder(*initWiki)
	*addr = listenAddress(wk, *addr)
	format, kind := wk.StartFromSettings(s)
	if content.PublicDir = *public; content.PublicDir == "" {
		content.PublicDir = wiki.FindPublic()
	}
	sv := web.New(wk) // the routes it serves the wiki on
	wk.MakeReady(format, kind)
	sv.LogStartWarnings(s) // of the wiki made ready: what a move into spaces/ left
	// The semantic index's worker reads tasks: after the task files are set up.
	wk.StartSemantic(*semanticTest)
	ln := sv.ListenOn(*addr)
	wk.StartUsage() // what the start itself committed is no one's use
	wk.StartDigests()
	srv := sv.HTTPServer()
	sv.PrintStarted(ln, s.BaseURL)
	sv.IdleExit(srv, *addr)
	web.Serve(srv, ln)
}

// listenAddress: the address --addr names, as Zonewiki listens on it
// (ListenAddr); one beyond loopback marks the wiki published, and so does a
// Unix socket: it is for a reverse proxy, which hands on anyone's request.
func listenAddress(wk *wiki.Wiki, addr string) string {
	addr = web.ListenAddr(addr, wk.Cfg.AllowRemote)
	if !wk.Cfg.PortMapped && web.BeyondLoopback(addr) || strings.HasPrefix(addr, web.SocketPrefix) {
		wk.Cfg.Published = true // started by hand on the network, or behind a proxy: a login first (needsSetup)
	}
	return addr
}

// commands: what zonewiki NAME runs (printUsage lists them), by NAME, given
// the wiki and the arguments after NAME, returning the exit code. A first
// argument that names none is no command: Zonewiki starts and takes it as
// its flags. Only read, never changed.
var commands = map[string]func(wk *wiki.Wiki, args []string) int{
	"help": func(wk *wiki.Wiki, args []string) int {
		flag.CommandLine.SetOutput(os.Stdout)
		printUsage()
		return 0
	},
	"version":   versionMain,
	"--version": versionMain,
	"-version":  versionMain,
	"eval": func(wk *wiki.Wiki, args []string) int {
		return evalMain(wk, args, os.Stdout, os.Stderr)
	},
	"manual": func(wk *wiki.Wiki, args []string) int {
		return web.New(wk).ManualMain(args, os.Stdout, os.Stderr)
	},
	"licenses": func(wk *wiki.Wiki, args []string) int {
		return licensesMain(args, os.Stdout, os.Stderr)
	},
	"health": func(wk *wiki.Wiki, args []string) int {
		if len(args) > 0 && wiki.IsHelp(args[0]) {
			fmt.Println(healthUsage)
			return 0
		}
		return health(healthClient(args), healthURL(args))
	},
	"user": func(wk *wiki.Wiki, args []string) int {
		restore := people.EchoOff()
		code := userMain(wk, args, wiki.Environ, os.Stdin, os.Stdout, os.Stderr)
		restore()
		return code
	},
	"group": func(wk *wiki.Wiki, args []string) int {
		return groupMain(wk, args, wiki.Environ, os.Stdout, os.Stderr)
	},
	"space": func(wk *wiki.Wiki, args []string) int {
		return spaceMain(wk, args, wiki.Environ, os.Stdout, os.Stderr)
	},
	"config": func(wk *wiki.Wiki, args []string) int {
		restore := people.EchoOff()
		code := configMain(wk, args, wiki.Environ, os.Stdin, os.Stdout, os.Stderr)
		restore()
		return code
	},
	"export": func(wk *wiki.Wiki, args []string) int {
		return exportMain(wk, args, wiki.Environ, os.Stdout, os.Stderr)
	},
	"import": func(wk *wiki.Wiki, args []string) int {
		return importMain(wk, args, wiki.Environ, os.Stdin, os.Stdout, os.Stderr)
	},
	"upgrade": func(wk *wiki.Wiki, args []string) int {
		return upgradeMain(wk, args, wiki.Environ, os.Stdout, os.Stderr)
	},
}

// versionMain: zonewiki version (--version, -version): this binary's version
// and build.
func versionMain(wk *wiki.Wiki, args []string) int {
	fmt.Printf("Zonewiki %s (%s)\n", wiki.Version, wk.BuildOf(wiki.Environ))
	return 0
}

const healthUsage = `Usage: zonewiki health [ADDR]
  whether the Zonewiki listening on ADDR (its --addr, default :5080; unix:PATH for a
  socket) answers on localhost and took its settings file: exit code 0, or 1`

// healthURL: /api/health on localhost at the port of zonewiki health's
// argument, the --addr Zonewiki listens on (":8080"; default :5080). For a
// socket (unix:PATH) there is no port: healthClient connects to it.
func healthURL(args []string) string {
	port := "5080"
	if len(args) > 0 && strings.HasPrefix(args[0], web.SocketPrefix) {
		return "http://localhost/api/health"
	}
	if len(args) > 0 {
		if _, p, err := net.SplitHostPort(args[0]); err == nil && p != "" {
			port = p
		}
	}
	return "http://localhost:" + port + "/api/health"
}

// healthClient: what zonewiki health asks with: within 5 seconds, and over
// the socket when its argument names one (unix:PATH).
func healthClient(args []string) *http.Client {
	client := &http.Client{Timeout: 5 * time.Second}
	if len(args) > 0 {
		if path, ok := strings.CutPrefix(args[0], web.SocketPrefix); ok {
			client.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", path)
			}}
		}
	}
	return client
}

// health: whether Zonewiki answers at url within the client's 5 seconds, its
// settings file taken (0), or not (1), for the container's healthcheck
// (the compose files'), which has no curl.
func health(client *http.Client, url string) int {
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Zonewiki:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var answer struct{ Error string }
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&answer) == nil && answer.Error != "" {
			fmt.Fprintln(os.Stderr, "Zonewiki:", answer.Error)
		} else {
			fmt.Fprintln(os.Stderr, "Zonewiki:", resp.Status)
		}
		return 1
	}
	return 0
}

const upgradeUsage = `Usage: zonewiki upgrade --dry-run
  what the next start of this Zonewiki does to the wiki in ZONE_DATA to bring its files to
  this Zonewiki's format: with users, the users' and groups' folders moved from private/ and
  groups/ into spaces/ and the links to them re-pointed, in one commit; and what would stop
  it, with what to rename. It changes nothing: the start itself makes the change, and there
  is no upgrade without --dry-run.`

// upgradeMain: zonewiki upgrade --dry-run: what the next start does to the
// wiki's files (SpacesMoveDryRun) and what would stop it, changing
// nothing; exit code 1 when something would. Without --dry-run it shows
// the usage: the start makes the change, as one process on the wiki.
func upgradeMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	stdout, stderr = printableWriter{stdout}, printableWriter{stderr}
	switch {
	case len(args) == 1 && wiki.IsHelp(args[0]):
		fmt.Fprintln(stdout, upgradeUsage)
		return 0
	case len(args) != 1 || strings.TrimLeft(args[0], "-") != "dry-run":
		fmt.Fprintln(stderr, upgradeUsage)
		return 2
	}
	c, s, err := wk.LoadConfig(getenv)
	if err != nil {
		fmt.Fprintln(stderr, "zonewiki upgrade:", err)
		return 1
	}
	wk.Cfg = c
	wk.StartSettings(s)
	fmt.Fprintf(stdout, "What the next start does to %s (nothing is changed now):\n", c.Data)
	lines, stop := wk.SpacesMoveDryRun()
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	if stop != nil {
		fmt.Fprintln(stdout, "It doesn't start instead:", stop)
		return 1
	}
	return 0
}

const licensesUsage = `Usage: zonewiki licenses
  print the licenses of what this binary holds: Zonewiki's own (LICENSE, the AGPL),
  Go's, the Go modules' and the model's (THIRD_PARTY_LICENSES), and those of the
  libraries in its browser code (public/vendor/)`

// licensesMain: zonewiki licenses: the license files built into the binary,
// each under its path, so a binary passed on alone still carries them.
func licensesMain(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		if wiki.IsHelp(args[0]) {
			fmt.Fprintln(stdout, licensesUsage)
			return 0
		}
		fmt.Fprintln(stderr, licensesUsage)
		return 2
	}
	for i, name := range licenseFiles() {
		text, err := fs.ReadFile(zonefiles.FS, name)
		if err != nil {
			fmt.Fprintln(stderr, "zonewiki licenses:", err)
			return 1
		}
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stdout, "==> %s <==\n\n%s", name, text)
	}
	return 0
}

// licenseFiles: the license files built into the binary: Zonewiki's, the
// notices of what is compiled in, then each vendored library's (LICENSE,
// THIRD_PARTY_LICENSES, COPYING…).
func licenseFiles() []string {
	names := []string{"LICENSE", "THIRD_PARTY_LICENSES"}
	vendored, _ := fs.Glob(zonefiles.FS, "public/vendor/*/*")
	for _, name := range vendored {
		if base := path.Base(name); base == "LICENSE" || base == "THIRD_PARTY_LICENSES" || strings.HasPrefix(base, "COPYING") {
			names = append(names, name)
		}
	}
	return names
}
