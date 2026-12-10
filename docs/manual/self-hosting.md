# Running Zonewiki yourself

This page is for whoever installs and runs a Zonewiki: on a laptop, a home server or a NAS.
It covers installing Zonewiki, where its settings live, setting a login, reaching it from other devices, and what to do before you open it to the internet.
The full details are in [the deployment spec](../spec/deployment.md) and [the security spec](../spec/security.md).

There are four ways to run it; pick the first that fits:

| Way | For | You need |
|-----|-----|----------|
| [With the binary](#with-the-binary) | Your own computer, the quickest start | git; Linux or a Mac (Windows: WSL2) |
| [With Docker](#with-docker) | Your computer, a server or a NAS, in a container, from the prebuilt image | Docker or Podman, with Compose |
| [From the repository](#from-the-repository) | The container built from a checkout with `./run.sh`: to change Zonewiki, or to run a branch | git, and Docker or Podman with Compose |
| [From source](#from-source) | Building the binary yourself, to change Zonewiki or for another system | Go and git |

Whichever you choose, the wiki is a folder of Markdown files, so you can change the way later and keep the wiki.

This page writes the commands as `./run.sh …` and puts settings in `.env`, as Zonewiki in a container has them, with Docker and from the repository alike.
With the binary, a command is `./zonewiki …` (`./zonewiki config check`, `./zonewiki user add anna`),
and a setting is an environment variable you give it at the start, since the binary reads no `.env`; [Where settings live](#where-settings-live) shows how to keep several.

## With the binary

The quickest way to run Zonewiki on your own computer, on Linux or a Mac: one file, nothing to build.
Zonewiki needs git, for the wiki's history.
On a Mac, `xcode-select --install` installs it (or `brew install git`); on Linux, your package manager does (`sudo apt install git`).

1. Download the file for your computer from the [latest release](https://github.com/zonewiki/zonewiki/releases/latest):

   | Your computer | The file |
   |---------------|----------|
   | A Mac with Apple silicon (M1 or later), macOS 13 or newer | `zonewiki-macos-arm64` |
   | A Mac with an Intel processor, macOS 13 or newer | `zonewiki-macos-amd64` |
   | Linux on a PC | `zonewiki-linux-amd64` |
   | Linux on ARM, such as a Raspberry Pi 4 or 5 (64-bit) | `zonewiki-linux-arm64` |
   | Windows | None: in WSL2, the Linux file for your processor |

   The release's `SHA256SUMS` lists each file's checksum: in the folder you downloaded to, `sha256sum -c SHA256SUMS --ignore-missing` checks yours (on a Mac, `shasum -a 256 -c SHA256SUMS --ignore-missing`).

2. In a terminal, name it `zonewiki`, make it a program, and start it:

   ```bash
   cd ~/Downloads
   mv zonewiki-macos-arm64 zonewiki      # the file you downloaded
   chmod +x zonewiki
   ./zonewiki
   ```

   Keep the file in a folder of its own, such as `~/Downloads` or `~/bin`, not in your home folder itself: there `zonewiki` is the name of your wiki's folder.

3. Open <http://localhost:5080>.

Your wiki is the folder `zonewiki` in your home folder, made at the first start; the terminal says where.
To keep it elsewhere, name that folder in `ZONE_DATA` when you start Zonewiki; it must exist: `ZONE_DATA=~/Documents/wiki ./zonewiki`.
To use a folder of Markdown notes you already have (kept in git or not), add `--init` the first time:

```bash
ZONE_DATA=~/Documents/notes ./zonewiki --init
```

Without it, Zonewiki won't start on a folder that holds files and isn't a wiki yet, and says what it found there: a typo in the folder's name could otherwise make your home folder a wiki.

Zonewiki runs as long as the terminal is open; `Ctrl+C` stops it, and your wiki stays as it is.

On a Mac, the binary isn't signed, so macOS won't open a downloaded one ("Apple could not verify…").
Take the download mark off it once, then start it again:

```bash
xattr -d com.apple.quarantine zonewiki
```

If port 5080 is taken, Zonewiki says so and stops; often it is a Zonewiki you started before, in another terminal.
Stop that one, or start Zonewiki on another port, `./zonewiki --addr :5081`, and open <http://localhost:5081>.

`./zonewiki --help` lists its commands and settings, `./zonewiki --version` says which version it is.
With `ZONE_SEMANTIC_SEARCH=on` the binary searches by meaning too ([Search by meaning](search.md#search-by-meaning)): it downloads the model (0.32 GB) the first time it needs it, and takes about 0.4 GB more memory.
How it is built is in [Release binaries](../spec/deployment.md#release-binaries).

## With Docker

Zonewiki's image is prebuilt for amd64 and arm64, `ghcr.io/zonewiki/zonewiki`, so a computer, a server or a NAS with Docker (or Podman) and Compose runs it without the repository or a build.
It is built by Zonewiki's CI from the same `Containerfile` the repository builds from, so it is the same Zonewiki (searching by keywords only for now).

1. Create the wiki folder, empty or with Markdown files in it.
2. In another folder, put three files from the repository: `run.sh`, `compose.yaml` and `compose.podman.yaml` (only Podman needs the last).
3. Next to them, a `.env` that names the wiki folder.
4. Start Zonewiki with `./run.sh up`.

In a terminal:

```bash
mkdir -p ~/zonewiki ~/zonewiki-docker && cd ~/zonewiki-docker
base=https://raw.githubusercontent.com/zonewiki/zonewiki/main
curl -fsSL -O $base/run.sh -O $base/compose.yaml -O $base/compose.podman.yaml
chmod +x run.sh
echo 'ZONE_DATA=~/zonewiki' > .env
./run.sh up
```

Open <http://localhost:5080>; Zonewiki answers only on this computer.
The first start downloads the image.
If another program has port 5080, compose says the address is already in use: add `ZONE_PORT=5081` to `.env`, run `./run.sh up` again, and open <http://localhost:5081>.
Each `./run.sh` command says what it is doing in lines starting with `==>`; `./run.sh --help` lists them.
`./run.sh up` says **Zonewiki running at** once Zonewiki answers; if it doesn't start, it shows the end of Zonewiki's log instead, which says why.

`./run.sh` works out what compose can't: your user ID (so the wiki's files stay yours), your timezone, and whether to listen beyond localhost.
Beside `compose.yaml` it runs the prebuilt image; in a checkout of the repository it builds Zonewiki instead ([From the repository](#from-the-repository)).
To run compose without it, see [Without run.sh](../spec/deployment.md#without-runsh).

The wiki folder must exist before Zonewiki starts: Zonewiki won't create one where a typo points.
To use a folder of Markdown notes you already have, set `ZONE_DATA` in `.env` to it, and `ZONE_INIT=1` for the first start.
Zonewiki makes it a git repository if it isn't one, and adds a home page.
A folder inside another git repository (a folder of a project you keep in git) needs that repository to ignore it first, in its `.gitignore`: otherwise Zonewiki doesn't start, and says so.
What ends up in the folder is described in [Your data](your-data.md).

### On a NAS or server

For your phone or other computers to reach it, open it to the network in `.env`, and start Zonewiki again with `./run.sh up`:

```bash
ZONE_ALLOW_REMOTE=1
ZONE_PORT=5081          # optional: another port than 5080
```

Open it at `http://<the machine's address>:5080` (the port in `ZONE_PORT`, else 5080).
To open it by a name, tell Zonewiki the name: `./run.sh config set hosts nas.local`.
On the network Zonewiki asks for a password in the browser before it shows anything; or set a login first, `./run.sh user add anna`.

If the wiki folder belongs to another user than the one who runs `./run.sh`, name its owner in `.env`: `ZONE_UID` and `ZONE_GID` (`id -u` and `id -g` as that user).
For a Synology with Container Manager, step by step, see [Synology](../spec/deployment.md#synology).

## From the repository

Zonewiki's image built from a checkout, with `./run.sh`: for changing Zonewiki, or for a branch.
You need git and Docker with Compose, or Podman with `podman-compose`.
Zonewiki is tested on Linux, and should work on macOS, and on Windows in WSL2.

```bash
git clone https://github.com/zonewiki/zonewiki zonewiki-src && cd zonewiki-src
mkdir -p ~/zonewiki                   # your wiki folder
cp .env.example .env                  # ZONE_DATA is your wiki folder
./run.sh up                           # build and start
```

The checkout gets a name of its own: `~/zonewiki` is your wiki's folder, the default in `.env`.

Open <http://localhost:5080>.
The first build takes a few minutes; later starts are quick.
Zonewiki is compiled inside the container's image, so no `zonewiki` file appears in the folder; `./run.sh binaries` builds the binaries for Linux and macOS into `dist/`, to run Zonewiki without a container.
Everything else is as [with Docker](#with-docker): the same commands, the same `.env`.

## From source

With Go 1.27 or newer and git:

```bash
git clone https://github.com/zonewiki/zonewiki zonewiki-src && cd zonewiki-src
(cd go && go build -o zonewiki .)
go/zonewiki
```

The wiki is then the folder `zonewiki` in your home folder, made at the first start (so the checkout has another name).
For semantic search at full speed, build with Go's vector arithmetic: `(cd go && GOEXPERIMENT=simd go build -o zonewiki .)`.
That needs Go 1.27 itself: an older Go that fetches 1.27 for the plain build fails on it.
As with the downloaded binary, no `.env` is read: settings are environment variables at the start.

```bash
ZONE_DATA=/path/to/wiki go/zonewiki                        # another wiki folder
ZONE_DATA=/path/to/wiki ZONE_ALLOW_REMOTE=1 go/zonewiki    # and open to the network
```

The commands are `zonewiki user …`, `zonewiki group …`, `zonewiki space …` and `zonewiki config …`, on the same wiki (with the same `ZONE_DATA`).
`zonewiki --help` lists them all.
Run by hand, Zonewiki listens only on the machine it runs on; `ZONE_ALLOW_REMOTE=1` opens it to the network, and it then asks for a login first.
See [From source](../spec/deployment.md#from-source), and for a Unix socket or systemd, [A Unix socket](../spec/deployment.md#a-unix-socket).

## Where settings live

Settings live in two places:

- **The environment**: how Zonewiki runs.
  The wiki folder, the timezone, network access, mail, a public wiki.
  In a container these are lines in the file `.env`, beside `run.sh`; a change takes effect at the next `./run.sh up`.
  The binary reads no `.env`: they are environment variables you start it with, and a change takes a restart.
- **`.zone/config`**, in the wiki folder: the wiki itself.
  Its users and their roles, the login, the names it's reached by, limits and everything else.
  Zonewiki reloads it within a second of a change, so no restart is needed.

An environment setting, in a container and with the binary:

```bash
# In a container: a line in .env, then ./run.sh up
ZONE_DATA=/home/anna/notes
ZONE_ALLOW_REMOTE=1
```

```bash
# With the binary: before the command
ZONE_DATA=~/notes ZONE_ALLOW_REMOTE=1 ./zonewiki
```

With more than a few, keep them in a small script and start Zonewiki with it (`sh start-zone.sh`):

```bash
#!/bin/sh
export ZONE_DATA="$HOME/notes"
export ZONE_ALLOW_REMOTE=1
export TZ=Europe/Vienna
exec ./zonewiki "$@"
```

The commands need the same wiki folder: `ZONE_DATA=~/notes ./zonewiki user add anna`, or `sh start-zone.sh user add anna`.

Change `.zone/config` with `./run.sh config set KEY VALUE` (and `config unset KEY` for the default), or edit it by hand.
A setting Zonewiki doesn't know, or a value that doesn't check, is an error that names its line.
A running Zonewiki then keeps the settings it had and says so in its log; a Zonewiki starting up refuses to start until it is fixed.
`./run.sh config check` shows each setting in effect and where it comes from.

### The settings people change most

| Setting | Where | What it does |
|---------|-------|--------------|
| `ZONE_DATA` | Environment | The wiki folder (default `~/zonewiki`) |
| `ZONE_INIT` | Environment | `1`: make a folder that holds files a wiki (or `--init`) |
| `TZ` | Environment | The server's timezone, such as `Europe/Berlin` (default: the host's); a wiki with a `timezone` of its own uses that |
| `ZONE_ALLOW_REMOTE` | Environment | `1`: other devices on the network reach Zonewiki |
| `ZONE_PUBLIC` | Environment | `view` or `edit`: people read, or edit, without signing in |
| `ZONE_SIGNUP`, `ZONE_SMTP_*` | Environment | Sign-up and the mail server ([Mail](#mail)) |
| `ZONE_PORT` | Environment | The host's port, in a container (default 5080) |
| `ZONE_SEMANTIC_SEARCH` | Environment | `on`: search by meaning too ([Search by meaning](search.md#search-by-meaning)); about 0.4 GB more memory, the model in the image or downloaded once (0.32 GB) |
| `hosts` | `.zone/config` | Names Zonewiki is opened by: `wiki.example.org, nas.local` |
| `base-url` | `.zone/config` | Zonewiki's address as people know it: `https://wiki.example.org` |
| `git-remote` | `.zone/config` | A remote to push the history to ([Your data](your-data.md#backups)) |
| `locale` | `.zone/config` | How dates read and when weeks start: `de-AT` |
| `date-format` | `.zone/config` | `iso`: dates as `2026-11-19` |
| `timezone` | `.zone/config` | The wiki's timezone: `Europe/Vienna`; an admin sets it in the browser too ([The wiki's timezone](teams.md#the-wikis-timezone)) |
| `upload-max` | `.zone/config` | The biggest upload (default `100MB`) |
| `storage-max` | `.zone/config` | How much the wiki may hold (default: no limit) |
| `external-content` | `.zone/config` | Sites pages may show images and frames from: `upload.wikimedia.org` |
| `trusted-proxies` | `.zone/config` | A reverse proxy's address, when it isn't on the same machine |
| `imprint`, `privacy` | `.zone/config` | Links to your imprint and privacy policy under the page, for whoever isn't signed in: `https://example.org/imprint` ([The imprint and privacy links](../spec/users.md#the-imprint-and-privacy-links)) |
| `notice` | `.zone/config` | A line across the top of every page, for everyone: `Down for maintenance tonight at 22:00` ([The notice](../spec/users.md#the-notice)) |
| `oauth-log` | `.zone/config` | `yes`: a line in Zonewiki's log for each step of an assistant's connect, to see why one doesn't connect; turn it off after ([When an assistant doesn't connect](assistants.md#when-an-assistant-doesnt-connect)) |

Every environment setting is in `.env.example` with a comment (`ZONE_PORT` is the compose file's alone).
Every `.zone/config` key is in [The wiki's keys](../spec/users.md#the-wikis-keys).

## Setting a login

On localhost, out of the box, Zonewiki has no login: whoever can reach the port can do everything.
That's fine on your own laptop, and nowhere else.

To give it one, choose **Set a login** in the menu at the top right (the three lines).
As soon as other devices can reach Zonewiki, it asks by itself, and shows nothing until a login is set.
Either way it asks for a user name and a password (at least 8 characters, twice), then **Set the login**: you become the wiki's first user and its admin, and can invite others.

- An assistant connected with the wiki's token is then connected again, as you.
- A wiki that has one password (from Zonewiki 0.8) asks you to sign in with it first; your login replaces it.
- Your login works at once: no restart is needed.
- If the wiki has folders in `private/` or `groups/` from an earlier Zonewiki, the page refuses and says why: if the wiki had users, start it once with Zonewiki 0.8, which moves them (A wiki from before spaces, below); if not, rename those folders. `./run.sh user add` refuses the same wiki in the same words, and writes nothing.

Whoever reaches a new wiki first sets its login, so do this right after starting it.
If you meet a login you didn't set, remove it on the host, in `.zone/config`.

From the terminal, a first user names the wiki, and is its admin:

```bash
./run.sh user add anna          # asks for anna's password twice
```

The first user names the wiki at once, Zonewiki running or not; no restart is needed.
To do it unattended (a script, a deploy), give the password twice on the standard input: `printf 'pw\npw\n' | ./run.sh user add anna`.
A wiki password from an earlier Zonewiki stays until then: naming the wiki ends it, and `config unset password` refuses to take it away before.

Adding users, roles, groups, spaces and invites is in [Teams](teams.md).
To keep a wiki on the network open on purpose, without a login: `./run.sh config set no-login yes`.
Such a wiki gets a login only from the terminal: in the browser, anyone on the network could set one and lock the others out.
Adding a user or a password there takes `no-login` out again.

## Reaching it from other devices

By default Zonewiki listens only on the machine it runs on.
To reach it from your phone or another computer on the same network:

1. Set `ZONE_ALLOW_REMOTE=1` and start Zonewiki again:

   ```bash
   # In a container: add the line to .env, then
   ./run.sh up
   ```

   ```bash
   # With the binary
   ZONE_ALLOW_REMOTE=1 ./zonewiki
   ```

2. Open `http://<the machine's address>:5080`, such as `http://192.168.1.20:5080`.

Any IP address then works.
To open Zonewiki by a name instead (`nas.local`, `wiki.example.org`), add the name to `hosts`:

```bash
./run.sh config set hosts nas.local, wiki.example.org
```

A browser that opens Zonewiki by a name not in `hosts` gets an error page saying so, and the log names it.
This check stops other websites from reaching your wiki through your browser.

On a phone, Zonewiki can be added to the home screen as an app.
Android installs it as a real app only over HTTPS.

## Before you open it up

Plain `http://` is fine on localhost.
Anywhere else, read this first.

- **Use HTTPS.** Over plain `http://` your password, your login and your pages travel unencrypted: anyone on the same Wi-Fi can read them and sign in as you.
- **Set a login**, with a long, unique password. There is no second factor.
- **For just yourself, prefer a VPN** (WireGuard, Tailscale) to a public address.
- **Know who can read what.** Every user reads the main space (unless its owners narrowed it) and the spaces they are in, never other users' private pages. Private pages are hidden inside Zonewiki, not encrypted: whoever has the folder or its git history reads them all.
- **Make admin only people you trust with everyone's pages.**
- **Keep tokens secret.** An assistant's token can change and delete pages as its user can. You can connect an assistant that only reads ([AI assistants](assistants.md)).
- **Treat the wiki folder, its git remote and every backup as confidential.**

The full list is in [Before you open it up](../spec/security.md#before-you-open-it-up).

### HTTPS with a reverse proxy

Put a reverse proxy in front of Zonewiki that handles HTTPS.
[Caddy](https://caddyserver.com) on the same machine gets the certificate by itself:

```
wiki.example.org {
    reverse_proxy localhost:5080
}
```

Then tell Zonewiki its name and address, and set the login:

```bash
./run.sh config set hosts wiki.example.org
./run.sh config set base-url https://wiki.example.org
./run.sh user add anna
```

Leave `ZONE_ALLOW_REMOTE` off: the proxy reaches Zonewiki on localhost, and nobody can go around HTTPS to port 5080.
A wiki without a login shows only its page to set one to anyone who comes through a proxy that adds a forwarding header (such as `X-Forwarded-For`, which Caddy adds), until it is set; one that adds none isn't noticed, so set the login.
A proxy on another machine needs `ZONE_ALLOW_REMOTE=1`, and its address in `trusted-proxies` so that wrong passwords are counted per visitor, not all as the proxy's.
Any other proxy must pass on the original host name and say the request came over HTTPS (`X-Forwarded-Proto`).
It must say so truthfully, from the request it got: `$scheme` in nginx, not a fixed `https`.
A proxy that says `https` for a request that came over plain http makes Zonewiki refuse that page's writes, and its login doesn't hold.
With nginx:

```nginx
location / {
    proxy_pass http://localhost:5080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;
}
```

See [Self-hosting behind HTTPS](../spec/security.md#self-hosting-behind-https).

## Mail

Zonewiki sends mail for three things: sign-up, the link that confirms a user's mail address, and telling users what is new for them (a task given to them, a mention, a comment, or one summary every morning), for those who turned it on in their Settings, on the **Notifications** tab.
It needs an SMTP server, set in `.env` (with the binary, the same names as environment variables: [Where settings live](#where-settings-live)):

```bash
ZONE_SMTP_HOST=smtp.example.org
ZONE_SMTP_PORT=587
ZONE_SMTP_USER=wiki@example.org
ZONE_SMTP_PASSWORD=…
ZONE_SMTP_TLS=starttls             # starttls (default), tls (port 465) or none
ZONE_MAIL_FROM=wiki@example.org
```

Mail is always encrypted unless you set `ZONE_SMTP_TLS=none`, for a relay on the same machine.
Zonewiki won't start on a mail setting that doesn't make sense, and says why.

A user gets mail only once they have an address they confirmed: they set it on the **Notifications** tab of their Settings and confirm it by the link Zonewiki mails them ([Your mail address](teams.md#your-mail-address)); sign-up records it, and so does `./run.sh user email anna anna@example.org`.

A host that sends mail itself (a container without a network, a relay with its own rules) sets `ZONE_MAIL_SPOOL=1` instead of a mail server: Zonewiki then writes each mail as a file into the wiki's `.zone/outbox/` for the host to send ([The mail folder](../spec/deployment.md#the-mail-folder)).

### Sign-up

`ZONE_SIGNUP=1` (in `.env`, or `ZONE_SIGNUP=1 ./zonewiki`) lets people ask for an account with their mail address.
It also needs users and `base-url` in `.zone/config`.
There, `signup-domains` limits it to addresses at your domains, `signup-role` gives new accounts `viewer` (the default) or `editor`, and `signup-approval = yes` has an admin approve each one.
See [Sign-up](../spec/users.md#sign-up).

`require-email = yes` in `.zone/config` asks every account for a confirmed mail address before it uses the wiki in the browser; without mail it does nothing, and Zonewiki says so in its log ([Requiring a mail address](../spec/users.md#requiring-a-mail-address)).

## A public wiki

`ZONE_PUBLIC=view` lets anyone read the wiki's shared pages without signing in, and `ZONE_PUBLIC=edit` lets them edit too; see [Teams](teams.md).

```bash
# In a container: a line in .env, then ./run.sh up
ZONE_PUBLIC=view
```

```bash
# With the binary
ZONE_PUBLIC=view ./zonewiki
```

A wiki that strangers read usually has to say who runs it.
Write your imprint and privacy policy (a page of the wiki will do) and name them, and **Imprint** and **Privacy** show under every page for whoever isn't signed in:

```bash
./zonewiki config set imprint /page/imprint
./zonewiki config set privacy https://example.org/privacy
```

## Updating Zonewiki

Your wiki is never touched by an update: it lives in its own folder.

| Installed with | To update |
|----------------|-----------|
| Docker, or the repository and `./run.sh` | `./run.sh update`: the newest image, or the newest code built |
| The downloaded binary | Download the new one, put it in place of the old file (`mv` and `chmod +x` as before), and start it again |
| A binary you built | `git pull`, build again and restart |

The version is shown in the shortcuts list (press `?`).

### A wiki from before spaces

This release doesn't move such a wiki: it refuses to start it, and to name one (its first user) that holds such folders, saying to start it once with Zonewiki 0.8, which moves it, then this release.
What 0.8 does:
a wiki with users that kept private pages in `private/<user>/` and groups' pages in `groups/<group>/` is moved at the first start of a Zonewiki with spaces, in two commits, the folders moved as they are and then the links re-pointed, so each page keeps its history (what was changed outside Zonewiki in a file they take, and not committed, is committed first, in a commit of its own):
`private/<user>/` becomes `spaces/~/<user>/`, and `groups/<group>/` becomes `spaces/<group>/`, a space whose member list names the group, with the group's owners as its owners.
The main space gets its member list, everyone in it and the admins its owners.
Links to the moved pages and files follow; the old addresses lead nowhere.
The task lists named on pages, in tasks' links and in pins get their addresses (`dev/todo`, `main/shop`, `private/gifts`), so each shows every reader the list it showed them before; a name that showed different people different lists, or a group space's list named outside that space (where its address would tell the space's name to whoever reads the page), stays as it was, and the start's log names its page, to give it the address meant.

To see beforehand what the start will do, run `zonewiki upgrade --dry-run` on the server (with the container: `docker compose run --rm --no-deps zonewiki /app/zonewiki upgrade --dry-run`); it changes nothing.
Where something is in the way (a folder in `spaces/` already, a name in capitals), Zonewiki doesn't start, and says what to rename.
A wiki without users moves nothing, and this release doesn't move such folders at all: a wiki that holds them is refused its first user (at the first-run page, by `zonewiki user add`, at a start), saying to start it once with Zonewiki 0.8 if it had users, or else to rename them.
[The move into spaces/](../spec/deployment.md#the-move-into-spaces) has the full rules.

## The commands an admin uses

| Command | What it does |
|---------|--------------|
| `./run.sh up` | Start Zonewiki (also just `./run.sh`); from the repository, build it first |
| `./run.sh down` | Stop Zonewiki |
| `./run.sh logs` | Follow Zonewiki's log |
| `./run.sh update` | Update Zonewiki and start it again |
| `./run.sh config check` | Each setting in effect, or what's wrong |
| `./run.sh config set KEY VALUE` | Set a key in `.zone/config`; `config unset KEY` for its default |
| `./run.sh user add NAME` | A new user; `--role viewer` or `--role admin` for another role |
| `./run.sh user passwd NAME` | A new password for a user |
| `./run.sh user token NAME` | A new token for a user's assistant; the old one stops working |
| `./run.sh user role NAME ROLE` | `admin`, `editor` or `viewer` |
| `./run.sh user email NAME ADDRESS` | A user's mail address |
| `./run.sh user group NAME +dev -design` | Put a user in a group, or take them out |
| `./run.sh user disable NAME` | They can't sign in; `user enable NAME` undoes it |
| `./run.sh user shared NAME` | Several people sign in to this account: its password and token can't be changed in the browser |
| `./run.sh user remove NAME` | Remove a user; their private pages stay on disk |
| `./run.sh user list` | The users, their roles and who has a token |
| `./run.sh group list` | The groups and who is in each |
| `./run.sh space list` | The spaces, the main one first, and their member lists |
| `./run.sh space add NAME +anna:owns +@dev` | Make a space |
| `./run.sh space members NAME +bob:reads -anna` | Change a space's member list (`main`: the main space) |
| `./run.sh export > FILE` | The whole wiki in one file, to move it ([Moving to another Zonewiki](your-data.md#moving-to-another-zonewiki)) |
| `./run.sh import < FILE` | The wiki from such a file, into an empty wiki folder |

A running Zonewiki takes each change within a second.
All of them are in [Commands](../spec/users.md#commands).
