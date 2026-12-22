# Running Zonewiki yourself

This page is for whoever installs and runs a Zonewiki, on a laptop, a home server or a NAS.
The full details are in [the deployment spec](../spec/deployment.md) and [the security spec](../spec/security.md).

There are four ways to run it; pick the first that fits:

| Way | For | You need |
|-----|-----|----------|
| [With the binary](#with-the-binary) | Your own computer, the quickest start | git; Linux or a Mac (Windows: WSL2) |
| [With Docker](#with-docker) | Your computer, a server or a NAS, in a container, from the prebuilt image | Docker or Podman, with Compose |
| [From the repository](#from-the-repository) | The container built from a checkout with `./run.sh`: to change Zonewiki, or to run a branch | git, and Docker or Podman with Compose |
| [From source](#from-source) | Building the binary yourself, to change Zonewiki or for another system | Go and git |

Whichever you choose, the wiki is a folder of Markdown files, so you can switch later and keep the wiki.

This page writes commands as `./run.sh …` and settings as lines in `.env`, as in a container.
With the binary, a command is `./zonewiki …` (`./zonewiki user add anna`),
and a setting is an environment variable you start it with: the binary reads no `.env` ([Where settings live](#where-settings-live)).

## With the binary

The quickest way to run Zonewiki on your own computer, on Linux or a Mac: one file, nothing to build.
Zonewiki needs git, for the wiki's history; any version but 2.54, which runs hooks Zonewiki can't turn off (it refuses to start with it).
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
To use a folder of Markdown notes you already have, add `--init` the first time:

```bash
ZONE_DATA=~/Documents/notes ./zonewiki --init
```

Zonewiki lists the files at the top of the folder and says it will move them into `main/`, the main space's folder, and asks you to confirm (`y`).
Nothing is moved over anything, and a folder with a `.git` of its own at the top or inside what would move is refused: move that repository away first.
If it stops half way, run `--init` again and it finishes.

Zonewiki runs as long as the terminal is open; `Ctrl+C` stops it, and your wiki stays as it is.

Zonewiki won't start, and says why, when:

- the folder holds files but isn't a wiki yet, and you didn't add `--init` (so a typo can't make your home folder a wiki);
- the folder is a wiki of Zonewiki 0.9 (format 3): back it up, run `zonewiki format` (`--dry-run` shows what it will do) and start again;
- the folder has a `.git` at its top: in this release each space has a repository of its own and the wiki's folder has none, so move that repository away first;
- the folder belongs to another user than the one Zonewiki runs as (with `sudo` that is root, even on your own folder): run it as the folder's owner, without `sudo`, or give it the folder with `chown -R`;
- port 5080 is taken, often by a Zonewiki you started in another terminal: stop that one, or use another port, `./zonewiki --addr :5081`, and open <http://localhost:5081>;
- another Zonewiki already runs on the same wiki folder: stop it, or give the second one its own folder in `ZONE_DATA`.

`zonewiki export` and `zonewiki import` refuse a folder of another user the same way.

On a Mac, the binary isn't signed, so macOS won't open a downloaded one ("Apple could not verify…").
Take the download mark off it once, then start it again:

```bash
xattr -d com.apple.quarantine zonewiki
```

`./zonewiki --help` lists its commands and settings, and `./zonewiki --version` shows the version.
With `ZONE_SEMANTIC_SEARCH=on` it also [searches by meaning](search.md#search-by-meaning): it downloads the model (0.32 GB) the first time, and takes about 0.4 GB more memory.
How the binary is built: [Release binaries](../spec/deployment.md#release-binaries).

## With Docker

Zonewiki's prebuilt image, `ghcr.io/zonewiki/zonewiki` (amd64 and arm64), runs on any computer, server or NAS with Docker (or Podman) and Compose, without the repository or a build.
`ZONE_SEMANTIC_SEARCH=on` in `.env` turns on search by meaning; the model is already in the image.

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
`./run.sh up` says **Zonewiki running at** once Zonewiki answers; if it doesn't start, it shows the end of the log, which says why.
If another program has port 5080, add `ZONE_PORT=5081` to `.env`, run `./run.sh up` again, and open <http://localhost:5081>.
`./run.sh --help` lists the commands.

`./run.sh` works out what compose can't: your user ID (so the wiki's files stay yours), your timezone, and whether to listen beyond localhost.
Beside `compose.yaml` it runs the prebuilt image; in a checkout of the repository it builds Zonewiki instead.
To run compose without it, see [Without run.sh](../spec/deployment.md#without-runsh).

The wiki folder must exist before Zonewiki starts, so a typo can't create a new one.
To use a folder of Markdown notes you already have, set `ZONE_DATA` to it, and start it the first time with `./run.sh up --init` (or `ZONE_INIT=1` in `.env`).
The container has no terminal to ask on, so `--init` refuses and names the files at the top: move them into a folder `main/` yourself, then start with `ZONE_INIT=1`.
Zonewiki makes `main/` a git repository, the main space's.
A wiki of Zonewiki 0.9 is taken over once with `zonewiki format`, after a backup of the folder (Upgrading from Zonewiki 0.9 in [the deployment spec](../spec/deployment.md)).
What ends up in the folder: [Your data](your-data.md).

### On a NAS or server

For your phone or other computers to reach it, open it to the network in `.env`, and start Zonewiki again with `./run.sh up`:

```bash
ZONE_ALLOW_REMOTE=1
ZONE_PORT=5081          # optional: another port than 5080
```

Open it at `http://<the machine's address>:5080`, or by a name in `hosts` ([Reaching it from other devices](#reaching-it-from-other-devices)).

If the wiki folder belongs to another user than the one who runs `./run.sh`, name its owner in `.env`: `ZONE_UID` and `ZONE_GID` (`id -u` and `id -g` as that user).
Step by step for a Synology with Container Manager: [Synology](../spec/deployment.md#synology).

## From the repository

Build the image from a checkout with `./run.sh`: to change Zonewiki, or to run a branch.
You need git and Docker with Compose, or Podman with `podman-compose`.
Zonewiki is tested on Linux, and should work on macOS and in WSL2 on Windows.

```bash
git clone https://github.com/zonewiki/zonewiki zonewiki-src && cd zonewiki-src
mkdir -p ~/zonewiki                   # your wiki folder
cp .env.example .env                  # ZONE_DATA is your wiki folder
./run.sh up                           # build and start
```

The checkout needs a name other than `zonewiki`: `~/zonewiki` is your wiki's folder, the default in `.env`.

Open <http://localhost:5080>.
The first build takes a few minutes; later starts are quick.
Zonewiki is compiled inside the image, so no `zonewiki` file appears in the folder; `./run.sh binaries` builds the Linux and macOS binaries into `dist/`.
Everything else is as [with Docker](#with-docker): the same commands, the same `.env`.

## From source

With Go 1.27 or newer and git:

```bash
git clone https://github.com/zonewiki/zonewiki zonewiki-src && cd zonewiki-src
(cd go && go build -o zonewiki .)
go/zonewiki
```

The wiki is the folder `zonewiki` in your home folder, made at the first start (so the checkout has another name).
For search by meaning at full speed, build with `(cd go && GOEXPERIMENT=simd go build -o zonewiki .)`; that needs Go 1.27 installed, not an older Go that fetches it.
As with the downloaded binary, settings are environment variables:

```bash
ZONE_DATA=/path/to/wiki go/zonewiki                        # another wiki folder
ZONE_DATA=/path/to/wiki ZONE_ALLOW_REMOTE=1 go/zonewiki    # and open to the network
```

Give the [commands](#the-commands-an-admin-uses) the same `ZONE_DATA`; `zonewiki --help` lists them.
For a Unix socket or systemd, see [A Unix socket](../spec/deployment.md#a-unix-socket).

## Where settings live

Settings live in two places:

- **The environment**: how Zonewiki runs.
  The wiki folder, the timezone, network access, mail, a public wiki.
  In a container these are lines in `.env`, beside `run.sh`; a change takes effect at the next `./run.sh up`.
  With the binary they are environment variables you start it with; a change takes a restart.
- **`.zone/config`**, in the wiki folder: the wiki itself.
  Its users and their roles, the login, the names it's reached by, limits and everything else.
  Zonewiki reloads it within a second of a change, so no restart is needed.

An environment setting is a line in `.env` in a container, or goes before the command with the binary: `ZONE_DATA=~/notes ZONE_ALLOW_REMOTE=1 ./zonewiki`.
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
A wrong setting is an error that names its line: a running Zonewiki keeps its old settings and logs the error, and a starting one refuses to start.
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
| `storage-max` | `.zone/config` | How much the wiki may hold (default: no limit; [Size limits](your-data.md#size-limits)) |
| `external-content` | `.zone/config` | Sites pages may show images and frames from: `upload.wikimedia.org` |
| `trusted-proxies` | `.zone/config` | A reverse proxy's address, when it isn't on the same machine |
| `imprint`, `privacy` | `.zone/config` | Links to your imprint and privacy policy, under every page for visitors not signed in ([A public wiki](#a-public-wiki)) |
| `notice` | `.zone/config` | A line across the top of every page, for everyone: `Down for maintenance tonight at 22:00` |
| `oauth-log` | `.zone/config` | `yes`: log each step of an assistant's connect ([When an assistant doesn't connect](assistants.md#when-an-assistant-doesnt-connect)) |

Every environment setting is in `.env.example` with a comment.
Every `.zone/config` key is in [The wiki's keys](../spec/users.md#the-wikis-keys).

## Setting a login

A new wiki shows nothing until it has its first user, on your own laptop too: Zonewiki can't tell who reaches it.
Whoever reaches a new wiki first sets that user, so do it right after the first start:

- **In the browser:** open the wiki, choose a user name and a password (at least 8 characters, twice), and click **Set the login**.
- **In a terminal:** `./run.sh user add anna` asks for anna's password twice.
  For a script, give it on the standard input: `printf 'pw\npw\n' | ./run.sh user add anna`.

The first user is the wiki's admin, and can invite others.
The login works at once, Zonewiki running or not: no restart is needed.
If you find a user you didn't set, remove it in `.zone/config` on the host.

Adding users, roles, groups, spaces and invites is in [Teams](teams.md).
A wiki from an earlier Zonewiki: see [Upgrading from Zonewiki 0.8](#upgrading-from-zonewiki-08), or [from 0.7 or earlier](#upgrading-from-zonewiki-07-or-earlier).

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
To open Zonewiki by a name (`nas.local`, `wiki.example.org`), add the name to `hosts`:

```bash
./run.sh config set hosts nas.local, wiki.example.org
```

A name not in `hosts` gets an error page, and the log names it.
This check stops other websites from reaching your wiki through your browser.

On a phone, Zonewiki can be added to the home screen as an app.
Android installs it as a real app only over HTTPS.

## Before you open it up

Plain `http://` is fine on localhost.
Anywhere else, read this first.

- **Use HTTPS.** Over plain `http://` your password, your login and your pages travel unencrypted: anyone on the same Wi-Fi can read them and sign in as you.
- **Give every user a long, unique password.** There is no second factor.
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
A proxy on another machine needs `ZONE_ALLOW_REMOTE=1`, and its address in `trusted-proxies`, so that wrong passwords are counted per visitor, not all as the proxy's.

Any other proxy must pass on the original host name and say whether the request came over HTTPS (`X-Forwarded-Proto`).
Take that from the request (`$scheme` in nginx), not a fixed `https`: otherwise a plain-http request can't save, and its login doesn't hold.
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

Zonewiki sends mail for:

- sign-up;
- the link that confirms a user's mail address;
- a forgotten password's link (**Forgot your password?** on the sign-in page);
- [notifications](teams.md#notifications) a user turned on: a task given to them, a mention, a comment, or a summary every morning.

It needs an SMTP server, set in `.env` (with the binary, as environment variables):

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

A user gets mail only at an address they confirmed (**Settings › Notifications**).
Sign-up records the address, and so does `./run.sh user email anna anna@example.org`.

If the host sends mail itself, set `ZONE_MAIL_SPOOL=1` instead of a mail server: Zonewiki then writes each mail as a file into `.zone/outbox/` for the host to send ([The mail folder](../spec/deployment.md#the-mail-folder)).

### Sign-up

`ZONE_SIGNUP=1` lets people ask for an account with their mail address.
It also needs a first user and `base-url` in `.zone/config`.
These keys in `.zone/config` shape it:

- `signup-domains`: only addresses at your domains;
- `signup-role`: new accounts are `viewer` (the default) or `editor`;
- `signup-approval = yes`: an admin approves each one.

`require-email = yes` asks every account for a confirmed mail address before it uses the wiki in the browser; without mail set up it does nothing.

The full rules: [Sign-up](../spec/users.md#sign-up).

## A public wiki

`ZONE_PUBLIC=view` in the environment lets anyone read the wiki's shared pages without signing in, and `ZONE_PUBLIC=edit` lets them edit too; see [Teams](teams.md).

A wiki that strangers read usually has to say who runs it.
Write your imprint and privacy policy (a page of the wiki will do) and name them: **Imprint** and **Privacy** then show under every page for visitors who aren't signed in.

```bash
./run.sh config set imprint /page/imprint
./run.sh config set privacy https://example.org/privacy
```

## Updating Zonewiki

Your wiki is never touched by an update: it lives in its own folder.

| Installed with | To update |
|----------------|-----------|
| Docker, or the repository and `./run.sh` | `./run.sh update`: the newest image, or the newest code built |
| The downloaded binary | Download the new one, put it in place of the old file (`mv` and `chmod +x` as before), and start it again |
| A binary you built | `git pull`, build again and restart |

Stop the old Zonewiki before you start the new one; `./run.sh update` does that for you.
The version is shown in the shortcuts list (press `?`).

### Upgrading from Zonewiki 0.9

This release keeps each space in a git repository of its own (the wiki's folder is no repository), and it doesn't change a wiki's files when it starts: it refuses a wiki of 0.9 and says what to run.

1. Stop Zonewiki and back up the whole wiki folder.
2. Run `zonewiki format --dry-run` to see what it will do, then `zonewiki format`.
3. Start Zonewiki.

The old repository stays in the folder, under `.zone/archive/before-format-4/`, and `zonewiki format` is cut off safely: run it again and it finishes.
0.9 refuses the folder afterwards; to go back to it, restore the backup.
What the folder holds and where: [Your data](your-data.md).
The steps in full: Upgrading from Zonewiki 0.9 in [the deployment spec](../spec/deployment.md).

### Upgrading from Zonewiki 0.8

A wiki of 0.8 (or 0.7) is taken to format 3 by Zonewiki 0.9, not by this release: start it once with 0.9, then follow the steps above.
Only if 0.8's own first start on the wiki was cut off, start 0.8 once more first: Zonewiki 0.9 refuses a wiki whose move into spaces/ is unfinished.
If that start stops halfway, the next start finishes it.

What changes from 0.8:

- A wiki with one shared password asks you to sign in with it; the first user's login replaces it.
- An old MCP token of the wiki's opens nothing, and the first login removes it: [connect each assistant](assistants.md) as its user.
- Every wiki has a login: a `no-login = yes` line is ignored, and the next settings change removes it.
- Git hooks in the wiki's repository (`.git/hooks/`, a `core.hooksPath`, a config-based `hook.<name>.command`), a `core.fsmonitor` command and commit signing (`commit.gpgSign`) no longer run when Zonewiki commits. If a hook pushed every commit to another server, nothing is pushed any more, and `git-remote` doesn't push either: it only names the remote. Push from a scheduled job instead, for example a cron line `*/15 * * * * git -C /srv/wiki push --quiet origin HEAD` as the folder's owner ([Pushing to a git remote](your-data.md#pushing-to-a-git-remote)).

### Upgrading from Zonewiki 0.7 or earlier

Wikis from before spaces kept private pages in `private/<user>/` and group pages in `groups/<group>/`.
This release doesn't move them, and refuses to start such a wiki or to set its first user.

1. Start it once with Zonewiki 0.8: it moves `private/<user>/` to `spaces/~/<user>/` and `groups/<group>/` to `spaces/<group>/`, and re-points the links, so each page keeps its history.
   `zonewiki upgrade --dry-run` with 0.8's binary shows beforehand what it will do.
2. Then start this release, as [from 0.8](#upgrading-from-zonewiki-08).

A wiki that never had users only needs those folders renamed.

The full rules: [The move into spaces/](../spec/deployment.md#the-move-into-spaces).

## The commands an admin uses

Run them on the machine Zonewiki runs on: `./run.sh …` in a container, `zonewiki …` with the binary (with the same `ZONE_DATA`).

| Command | What it does |
|---------|--------------|
| `./run.sh up` | Start Zonewiki (also just `./run.sh`); from the repository, build it first |
| `./run.sh down` | Stop Zonewiki |
| `./run.sh logs` | Follow Zonewiki's log |
| `./run.sh update` | Update Zonewiki and start it again |
| `./run.sh config check` | Each setting in effect, or what's wrong |
| `./run.sh config set KEY VALUE` | Set a key in `.zone/config`; `config unset KEY` for its default |
| `./run.sh user add NAME` | A new user, asking for the password; `--role viewer` or `--role admin` for another role than editor |
| `./run.sh user invite NAME` | A link for a new user to choose a password, valid 7 days; `--role` as with `add` |
| `./run.sh user passwd NAME` | A new password for a user |
| `./run.sh user reset NAME` | A link for a user to set a new password, valid 24 hours |
| `./run.sh user token NAME` | A new token for a user's assistant; the old one stops working |
| `./run.sh user token NAME --read` | A new token that only reads, beside the other one |
| `./run.sh user role NAME ROLE` | `admin`, `editor` or `viewer` |
| `./run.sh user email NAME ADDRESS` | A user's mail address; `--remove` takes it out |
| `./run.sh user group NAME +dev -design` | Put a user in a group, or take them out |
| `./run.sh user disable NAME` | They can't sign in; `user enable NAME` undoes it |
| `./run.sh user shared NAME` | An account several people sign in to: its password and token can't be changed in the browser; `--remove` undoes it |
| `./run.sh user remove NAME` | Remove a user; their private pages stay on disk |
| `./run.sh user list` | The users, their roles and who has a token |
| `./run.sh group list` | The groups, what each includes, their owners and who is in each |
| `./run.sh group includes product +dev +design` | Make a group of groups: who is in `dev` or `design` is in `product` too |
| `./run.sh group owners q3-plan +anna` | Give a group an owner, who says who is in it (`-anna` takes one out) |
| `./run.sh space list` | The spaces, the main one first, and their member lists |
| `./run.sh space add garden +anna:owns +@family` | Make a space |
| `./run.sh space members garden +ben:reads -anna` | Change a space's member list (`main`: the main space) |
| `./run.sh space title garden Our garden` | Change a space's title |
| `./run.sh export > FILE` | The whole wiki in one file, to move it ([Moving to another Zonewiki](your-data.md#moving-to-another-zonewiki)) |
| `./run.sh import < FILE` | The wiki from such a file, into an empty wiki folder |

A running Zonewiki takes each change within a second.
All of them are in [Commands](../spec/users.md#commands).
