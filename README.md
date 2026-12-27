<img src="docs/logo/mark.svg" alt="" width="88" align="right">

# Zonewiki

**A wiki with tasks that you, your team and your AI assistants share, in plain files you own.**

Zonewiki is a self-hosted **wiki** with a **real task manager** and **quick notes** built in, for **one person** or **a team**.
Your pages are plain **Markdown files** in a folder you choose, and every change is a **git** commit.
Edit them in the browser or in any editor.
Any **AI assistant** that speaks MCP can [work with them](#connect-an-ai-assistant) on your behalf.
It sees and changes only what you are allowed to, and you can review and undo every edit it makes.
One binary, no database, no outside services: Zonewiki sends nothing anywhere on its own.

**[Try the demo](https://demo.zonewiki.org)**: sign in as `demo` with the password `zonewiki-demo`.
It is one wiki that every visitor shares and that is put back every hour, so write nothing private there.
You can connect your own AI assistant to it too: its home page says how.

[![CI](https://github.com/zonewiki/zonewiki/actions/workflows/ci.yml/badge.svg)](https://github.com/zonewiki/zonewiki/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/zonewiki/zonewiki)](https://github.com/zonewiki/zonewiki/releases/latest)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-2f6f4f)](LICENSE)

> [!NOTE]
> **Zonewiki is a beta (0.x).**
> A release may change how a wiki is stored; your pages stay plain Markdown that any editor reads.
> A wiki in a format a release doesn't take is refused, never misread, and left as it was: 0.9.0 opens no wiki of 0.8 or older, and there is no upgrade for one, so such a wiki runs on with 0.8.
> A release takes over only what the release before it left, so upgrade through each release in turn.
>
> Zonewiki's code is written by AI coding agents, directed by one developer and held to a spec and to tests: [How Zonewiki is made](#how-zonewiki-is-made) says what that means for you.

![A wiki page in Zonewiki: the page in the middle, its table of contents, backlinks and linked tasks on the right](docs/screenshots/page.png)

![Tasks on the plan board: tasks grouped by the day they're planned for, Unplanned first, then Today, Tomorrow and the days ahead, and the chosen task's details beside them](docs/screenshots/tasks.png)

## Why Zonewiki

- **Your files stay yours.** Pages are Markdown, tasks are JSON beside them, history is git. Any tool can read them: grep them, back them up with `git push`. If you ever stop using Zonewiki, you lose nothing.
- **A real task manager, not just checkboxes in a page.** Plan your days on a board, keep the day you'll work on a task apart from its deadline, and give tasks lists, repeats, assignees and comments. It can replace the separate task app you run beside your notes, and tasks and pages link to each other.
- **Assistants on your terms.** What you do in the browser, an assistant does over MCP: what you can, never more. Connect one that only reads, or keep it out of your private pages. Its edits are marked, and you undo them one at a time or all at once. Zonewiki brings no model of its own: use the assistant you already have, or none.
- **For one person or a team.** Each user has private pages and tasks, teams get spaces with member lists of their own, and one permission model decides who sees what: in the browser, in search and for assistants alike.
- **Simple to run.** One binary on a laptop, a NAS or a server; no database, no plugins, no npm.

![Changes: three edits an assistant made, each marked "through Claude", with Undo beside each and Undo all 3 on the latest](docs/screenshots/changes.png)

## Features

**Wiki.** `[[Wikilinks]]`, backlinks and red links to pages not written yet.
An editor with live preview, auto-save and a formatting bar. Two people can edit one page at once, and what they type merges.
Math, Mermaid diagrams, callouts, sortable tables and foldable sections.
Every version of every page with one-click restore, a wiki-wide Changes view, deleted pages brought back, and links that follow a rename.
Present a page as slides, or print it.

**Tasks.** A task app in its own right: Today shows what you planned for today, and on the plan board you drag the rest onto the days ahead.
A start date (when you'll do it) and a deadline (when it must be done), kept apart: only a missed deadline is overdue.
Lists, repeating tasks, quick-add (`Call Bob tomorrow #work due:fri`), Markdown descriptions with subtasks, comments and files.
Assignees, followers and `@mentions`, with news by mail if you want it.
Turn lines of a page into tasks, and embed a task list or a single task in any page.

**Notes.** Write a thought down first (`c n`), then move it into the wiki or append it to a page later.

**Search.** One full-text search across pages and tasks (Ctrl+P): typo tolerance, `"phrases"`, `#tags` and dates.

**Assistants.** Over MCP, an assistant searches, reads and writes pages, notes and tasks on your behalf.
History shows which changes it made ("Anna through Claude"), and you undo them one at a time or all at once.
A `wiki-guide` page tells every assistant your conventions, and you can limit what it reaches.

**Teams.** Several users can have their own logins, private pages and tasks, spaces with their own members, groups and roles (admin, editor, viewer); invite people with a link, or let them sign up.
Changes are committed in each user's name.
A wiki can also be public, to read or to edit.

**Everywhere.** Keyboard shortcuts (`?` lists them), light and dark mode, and a phone layout you can install on the home screen.

<p align="center"><img src="docs/screenshots/phone.png" width="640" alt="Zonewiki on a phone: a wiki page, and all open tasks by day"></p>

## What Zonewiki is not

Zonewiki is the wrong tool, at least today, when you need:

- a desktop app with nothing to host, or your notes offline: Zonewiki is a server and a browser, and needs the server in reach;
- plugins or scripting: Zonewiki has none, on purpose;
- single sign-on (OIDC, LDAP, SAML): Zonewiki has its own logins only;
- CalDAV, or a native phone app: on a phone Zonewiki is a web page you can put on the home screen;
- something many organisations already run: Zonewiki is a young beta by one developer.

## Quick start

To look before you install anything, there is [the demo](https://demo.zonewiki.org) (`demo` / `zonewiki-demo`).

Three ways to run Zonewiki: the binary (the quickest), a container, or built from source.
Whichever you pick, Zonewiki is then at <http://localhost:5080>.
To start with, it is reachable only from your computer, and asks for your user name and a password the first time you open it; [Next steps](#next-steps) says how to open it to your phone or your team.

### Binary

**Download** the file for your computer from the [latest release](https://github.com/zonewiki/zonewiki/releases/latest) (`zonewiki-linux-amd64`, `zonewiki-linux-arm64`, `zonewiki-macos-arm64` for Apple silicon, `zonewiki-macos-amd64`) and run it; it needs git.
`SHA256SUMS` beside them checks the download: `sha256sum -c SHA256SUMS --ignore-missing` (on a Mac, `shasum -a 256 -c` instead of `sha256sum -c`).
On Windows, run the Linux file in WSL2: there is no Windows binary.

```bash
cd ~/Downloads                        # where you saved it; not your home folder, where ~/zonewiki is the wiki's
mv zonewiki-linux-amd64 zonewiki      # the file you downloaded
chmod +x zonewiki
./zonewiki                            # your wiki: ~/zonewiki
ZONE_DATA=~/notes ./zonewiki --init   # or: a folder of Markdown notes you already have
```

On a Mac, see [With the binary](docs/manual/self-hosting.md#with-the-binary) first: the binary isn't signed.

### Container

**With Docker or Podman** and Compose, from the prebuilt image (amd64 and arm64): no repository, no build.
It is tested on Linux, and should work on macOS and in WSL2.

```bash
mkdir -p ~/zonewiki ~/zonewiki-docker && cd ~/zonewiki-docker
base=https://raw.githubusercontent.com/zonewiki/zonewiki/main
curl -fsSL -O $base/run.sh -O $base/compose.yaml -O $base/compose.podman.yaml
chmod +x run.sh
echo 'ZONE_DATA=~/zonewiki' > .env      # your wiki folder
./run.sh up                            # ./run.sh update for a new version
```

If another program has port 5080, add `ZONE_PORT=5081` to `.env` and run `./run.sh up` again.

In a checkout of the repository, the same `./run.sh up` builds the image from it instead (to change Zonewiki, or to run a branch): see [From the repository](docs/manual/self-hosting.md#from-the-repository).

### From source

With Go 1.27 or newer and git:

```bash
git clone https://github.com/zonewiki/zonewiki zonewiki-src && cd zonewiki-src
(cd go && go build -o zonewiki .)
go/zonewiki                           # your wiki: ~/zonewiki
```

The checkout gets a name of its own because `~/zonewiki` is where the wiki goes.
`(cd go && GOEXPERIMENT=simd go build -o zonewiki .)` builds with Go's vector arithmetic, which semantic search's model runs many times faster on (the images and the release binaries are built so).

### Next steps

Settings such as `ZONE_DATA` are lines in `.env` for the container; the binary reads no `.env` and takes them as environment variables, as above.
To reach Zonewiki from your phone or let your team in, [set a login](docs/manual/self-hosting.md#setting-a-login) and [open it to other devices](docs/manual/self-hosting.md#reaching-it-from-other-devices); see also [On a server](docs/manual/self-hosting.md#on-a-server) and [On a NAS](docs/manual/self-hosting.md#on-a-nas) (a Synology, …).
All the ways are described in [Running Zonewiki yourself](docs/manual/self-hosting.md), with [where settings live](docs/manual/self-hosting.md#where-settings-live).

## Connect an AI assistant

**By signing in** (a wiki with a login): give your assistant the address `https://your-wiki.example/mcp`.
In Claude, add it as a custom connector. In Claude Code, run `claude mcp add --transport http zone <address>`, then `/mcp` in Claude Code.
You sign in, click **Allow**, and it is connected as you.
Claude.ai and ChatGPT connect from their makers' servers, so they need a wiki on the internet over https; Claude Code reaches any wiki your computer does.

**With a token** (any wiki, any client): open **Settings** from the user menu in the browser (its **Assistant** tab), or **Connect an AI assistant** in the `?` dialog, or run `./zonewiki user token NAME` (`./run.sh user token NAME` in a container).
Then add an MCP server at `http://localhost:5080/mcp` with the header `Authorization: Bearer <token>`.
In Claude Code: `claude mcp add --transport http zone http://localhost:5080/mcp --header "Authorization: Bearer <token>"`.

Write your conventions on a page called `wiki-guide` (where things go, what's private, how pages are tagged), and every assistant reads them before it writes.
Assistants can also answer questions about Zonewiki itself.
Details: [AI assistants](docs/manual/assistants.md) in the manual.

## Security

Out of the box Zonewiki listens on localhost only, and asks for a first user before it shows anything.
`ZONE_ALLOW_REMOTE=1` opens it to the network.
Anything reachable from elsewhere belongs behind HTTPS with a login (a first user: `./zonewiki user add NAME` or `./run.sh user add NAME`).
HTML written in a page runs no script and loads nothing from other sites, so text an assistant copied from a malicious mail can't take over your wiki.
An uploaded HTML file does run its scripts when you open it by itself, sealed off from the wiki ([HTML files](docs/manual/pages.md#html-files)).
Read [Before you open it up](docs/manual/self-hosting.md#before-you-open-it-up) before you expose Zonewiki, and see [SECURITY.md](SECURITY.md) to report a vulnerability.

## Documentation

**[The manual](docs/manual/README.md)** says how to use Zonewiki, from [getting started](docs/manual/getting-started.md) to [connecting an assistant](docs/manual/assistants.md) and [running Zonewiki yourself](docs/manual/self-hosting.md).
It is also in Zonewiki, under **Help**.

The full rules for each feature, written for whoever builds Zonewiki, are in the spec, [`docs/spec/`](docs/spec/), one file per area: [routes](docs/spec/routes.md), [rendering](docs/spec/rendering.md), [editor](docs/spec/editor.md), [navigation](docs/spec/navigation.md), [search](docs/spec/search.md), [tasks](docs/spec/tasks.md), [MCP](docs/spec/mcp.md), [users](docs/spec/users.md), [spaces](docs/spec/spaces.md), [security](docs/spec/security.md), [deployment](docs/spec/deployment.md) and [testing](docs/spec/testing.md).

## How Zonewiki is made

Zonewiki is developed by Gernot Klingler, who has worked in software engineering for more than 25 years, mostly on scalable, low-level monitoring systems where security and reliability come first.
He sets the goals and the principles, decides what is built and how it should behave, and uses Zonewiki every day: for his own notes and tasks, and to plan Zonewiki itself.
The code, the spec and the tests are all written by AI coding agents.

**What holds it together** is in the repository, for you to judge:

- [`AGENTS.md`](AGENTS.md) holds the principles and the rules every change keeps to, and `docs/spec/` describes every feature and changes with it.
- Every change comes with tests: Go tests for the server's internals, API tests against the real server, and browser tests. CI runs them all, with benchmarks at a team's size and a secret scan of the whole history.
- Who may see or change what is decided in one place that every door asks, and the tests probe each door for what must be refused ([security.md](docs/spec/security.md) says what each protection is).
- Agents audit the code for security regularly, at different stages of development, and what they find is fixed.

**What it does not have**: a human who has read every line, or a security review by someone independent.
So treat it as the beta it is: start on your own computer, where it is to begin with, keep it behind a login and HTTPS (or your VPN) when you open it up, and keep the backup that a git repository makes easy.
A report of what breaks is the most useful thing you can give: see [Contributing](#contributing), and [SECURITY.md](SECURITY.md) for a vulnerability.

## Contributing

Found a bug or have an idea? Open an issue; there are templates for both.
[CONTRIBUTING.md](CONTRIBUTING.md) says how a change gets in and how to run the tests.

## License

Copyright (C) 2026 Gernot Klingler.
Zonewiki is free software under the [GNU Affero General Public License](LICENSE), version 3 or later (`AGPL-3.0-or-later`).
You can use it freely, in a company too. If you change it and others use your version over a network, offer them its source (point `SourceURL` in `go/internal/store/config.go` at your copy).
Third-party components keep their own licenses: see [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) and the license files in `public/vendor/` (`zonewiki licenses` prints them all).
