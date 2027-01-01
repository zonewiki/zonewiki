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

Zonewiki moves what is at the top of the folder into `main/`, the main space's folder, without asking, and names it in the terminal.
Everyone who uses the wiki reads the pages there.
Nothing is moved over anything, and a folder with a `.git` of its own at the top or inside what would move is refused: move that repository away first.
If it stops half way, run `--init` again and it finishes.

Zonewiki runs as long as the terminal is open; `Ctrl+C` stops it, and your wiki stays as it is.

Zonewiki won't start, and says why, when:

- the folder holds files but isn't a wiki yet, and you didn't add `--init` (so a typo can't make your home folder a wiki);
- the folder is a wiki of Zonewiki 0.8 or older: this release doesn't open it, and there is no upgrade; it runs on with 0.8 ([Wikis of an earlier Zonewiki](#wikis-of-an-earlier-zonewiki));
- the folder has a `.git` at its top: in this release each space has a repository of its own and the wiki's folder has none, so move that repository away first;
- the folder, or a space's folder in it, belongs to another user than the one Zonewiki runs as (with `sudo` that is root, even on your own folder): run it as the folder's owner, without `sudo`, or give it the folder with `chown -R`;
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
If Podman's Compose can't connect to `podman.sock`, start Podman's socket with `systemctl --user start podman.socket`, or install `podman-compose` and set `PODMAN_COMPOSE_PROVIDER=podman-compose` in your shell (Podman takes `docker-compose` where both are installed).
If another program has port 5080, add `ZONE_PORT=5081` to `.env`, run `./run.sh up` again, and open <http://localhost:5081>.
`./run.sh --help` lists the commands.

`./run.sh` works out what compose can't: your user ID (so the wiki's files stay yours), your timezone, and whether to listen beyond localhost.
Beside `compose.yaml` it runs the prebuilt image; in a checkout of the repository it builds Zonewiki instead.
To run compose without it, see [Without run.sh](../spec/deployment.md#without-runsh).

The wiki folder must exist before Zonewiki starts, so a typo can't create a new one.
To use a folder of Markdown notes you already have, set `ZONE_DATA` to it, and start it the first time with `./run.sh up --init`.
Zonewiki moves what is at the top of the folder into `main/`, the main space's folder, names it on the screen, makes `main/` a git repository, and starts.
If it says that `init` is no command, the image is an older one: run `./run.sh update --init`.
If it tells you to run the very command you ran, `run.sh` is an older one: fetch the files above again.
Without `run.sh`, run `docker compose run --rm zonewiki /app/zonewiki init` once, then `docker compose up -d`.
A folder that is a wiki of Zonewiki 0.8 or older isn't taken over: [Wikis of an earlier Zonewiki](#wikis-of-an-earlier-zonewiki).
What ends up in the folder: [Your data](your-data.md).

### On a server

For your phone or other computers to reach it, open it to the network in `.env`, and start Zonewiki again with `./run.sh up`:

```bash
ZONE_ALLOW_REMOTE=1
ZONE_PORT=5081          # optional: another port than 5080
```

Open it at `http://<the machine's address>:5080`, or by a name in `hosts` ([Reaching it from other devices](#reaching-it-from-other-devices)).

If the wiki folder belongs to another user than the one who runs `./run.sh`, or you run it with `sudo`, name the folder's owner in `.env`: `ZONE_UID` and `ZONE_GID` (`id -u` and `id -g` as that user).
With `sudo`, also write `ZONE_DATA` as a full path: `~` can mean the administrator's home folder there.

### On a NAS

A NAS runs Zonewiki from its own container app (Container Manager on a Synology), without `run.sh`.
It needs an x86 or ARM64 processor and an app that takes a Compose file.
There are two ways, by where the wiki is kept:

- **In a Docker volume**, the quick way: nothing to look up.
  You can't open the wiki's files in the NAS's shared folders, and a backup of those folders doesn't include it.
- **In a folder of yours**: you can open, edit and back up the files, and use a folder of notes you already have.
  You need SSH once, to look up two numbers.

You can move from a volume to a folder later, with an export and an import.

#### In a Docker volume

1. In the container app, create a project named `zonewiki`, and paste in the text of [`compose.volume.yaml`](https://raw.githubusercontent.com/zonewiki/zonewiki/main/compose.volume.yaml).
   Set `TZ` to your timezone, such as `Europe/Vienna`.
2. Start the project.
   The first start downloads the image (about 1.1 GB).
3. Open `http://<the NAS's address>:5080` and set the first user and password.
   Do it right away: until then, anyone on your network can.

For a backup, write the whole wiki to a file over SSH, and keep the file somewhere else:

```bash
sudo docker exec zonewiki /app/zonewiki export --output - > my-wiki-$(date +%F-%H%M).tar.gz
echo $?
```

The second line shows how it went: with anything but `0`, keep your last backup.
After an error there is a file too, but it is not a whole export; with `3` or `4` something is missing in it.
What to do then, and what an export leaves out: [Moving to another Zonewiki](your-data.md#moving-to-another-zonewiki).

> [!WARNING]
> Deleting the volume `zonewiki-data` deletes the wiki, and so does `docker compose down -v`.

To move to a folder later, export the wiki like this, delete the project but not the volume, and do the steps below up to the `.env`.
Then, in the project folder, read the file in with `sudo docker compose run --rm -T zonewiki /app/zonewiki import - < FILE`, with your export's name for `FILE`, and start the project.
Set `hosts`, `base-url` and the server's other settings again: the import names those it left out.
Delete the volume only when the wiki in the folder has everything.

#### In a folder of yours

1. Make a folder for the project, such as `/volume1/docker/zonewiki`, and in it one for the wiki, such as `/volume1/docker/zonewiki/wiki`.

2. Find the numbers of the user who owns the wiki folder: turn on SSH on the NAS, log in as that user and run `id`.
   It shows them as `uid=` and `gid=`.

3. Put [`compose.yaml`](https://raw.githubusercontent.com/zonewiki/zonewiki/main/compose.yaml) in the project folder.

4. Beside it, make a text file named `.env`, with your own folder, numbers and timezone:

   ```bash
   ZONE_DATA=/volume1/docker/zonewiki/wiki   # the wiki folder, as a full path
   ZONE_UID=1026                             # the number after uid=
   ZONE_GID=100                              # the number after gid=
   TZ=Europe/Vienna
   ZONE_BIND=0.0.0.0                         # opens the port to your network
   ZONE_ALLOW_REMOTE=1                       # lets you open Zonewiki by the NAS's IP address
   ZONE_PORT=5080
   ```

5. In the container app, create a project from that folder and start it.

6. Open `http://<the NAS's address>:5080` and set the first user and password, right away here too.

#### Commands and names on a NAS

For the `user`, `group`, `space` and `config` commands on this page, write `sudo docker exec -it zonewiki /app/zonewiki` instead of `./run.sh`, over SSH.
To open Zonewiki by a name too, set `hosts` to the name and the NAS's address:

```bash
sudo docker exec -it zonewiki /app/zonewiki config set hosts nas.local, 192.168.1.20
```

To update, see [Updating Zonewiki](#updating-zonewiki).

#### On a Synology

You need DSM 7.2 or newer, which has Container Manager.

- **The project:** in Container Manager, **Project › Create**. With a wiki folder of yours, choose the project folder as its path: it finds `compose.yaml` there.
- **The numbers:** SSH is under **Control Panel › Terminal & SNMP**. The first admin user is usually `1026`, and the group `users` is `100`.
- **HTTPS:** under **Control Panel › Login Portal › Advanced › Reverse Proxy**, send `HTTPS`, your host name and port 443 to `HTTP`, `localhost` and port 5080.
  Under **Custom Header**, add `X-Forwarded-Proto` with the value `$scheme`.
  Get a certificate for the host name under **Control Panel › Security › Certificate**.
  Add the name to `hosts`, and set `base-url` to `https://` and the name (`config set base-url https://wiki.example.org`), so that links in mails work.

Once Zonewiki opens over HTTPS, close port 5080 to the network, or people can still go around HTTPS.
With a volume, change the port in the project's Compose file to `"127.0.0.1:5080:5080"`; with a folder, take `ZONE_BIND` and `ZONE_ALLOW_REMOTE` out of `.env`.
Then build the project again in the container app.

More on the proxy: [Behind a NAS's reverse proxy](../spec/deployment.md#behind-a-nass-reverse-proxy).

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
  The wiki folder, the timezone, network access, mail, a public wiki, share links.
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
Remove users with `./run.sh user remove NAME` or on the Admin page, not in the file: a user deleted by hand stays named as an owner of their groups, and anyone added later under that name owns them.

### The settings people change most

| Setting | Where | What it does |
|---------|-------|--------------|
| `ZONE_DATA` | Environment | The wiki folder (default `~/zonewiki`) |
| `TZ` | Environment | The server's timezone, such as `Europe/Berlin` (default: the host's); a wiki with a `timezone` of its own uses that |
| `ZONE_ALLOW_REMOTE` | Environment | `1`: other devices on the network reach Zonewiki |
| `ZONE_PUBLIC` | Environment | `view` or `edit`: people read, or edit, without signing in |
| `ZONE_SHARE_LINKS` | Environment | `on`: people who write in a space can show a page or folder of it to strangers by a link ([Share links for strangers](#share-links-for-strangers)) |
| `ZONE_SIGNUP`, `ZONE_SMTP_*` | Environment | Sign-up and the mail server ([Mail](#mail)) |
| `ZONE_PORT` | Environment | The host's port, in a container (default 5080) |
| `ZONE_SEMANTIC_SEARCH` | Environment | `on`: search by meaning too ([Search by meaning](search.md#search-by-meaning)); about 0.4 GB more memory, the model in the image or downloaded once (0.32 GB) |
| `hosts` | `.zone/config` | Names Zonewiki is opened by: `wiki.example.org, nas.local` |
| `base-url` | `.zone/config` | Zonewiki's address as people know it: `https://wiki.example.org` |
| `git-remote` | `.zone/config` | Does nothing now: each space has a repository of its own ([Pushing to a git remote](your-data.md#pushing-to-a-git-remote)) |
| `locale` | `.zone/config` | How dates read and when weeks start: `de-AT` |
| `date-format` | `.zone/config` | `iso`: dates as `2026-11-19` |
| `timezone` | `.zone/config` | The wiki's timezone: `Europe/Vienna`; an admin sets it in the browser too ([The wiki's timezone](teams.md#the-wikis-timezone)) |
| `upload-max` | `.zone/config` | The biggest upload (default `100MB`) |
| `storage-max` | `.zone/config` | How much the wiki may hold (default: no limit; [Size limits](your-data.md#size-limits)) |
| `external-content` | `.zone/config` | Sites pages may show images and frames from: `upload.wikimedia.org`. Name only sites you trust: a page's styles can tell them which pages link to it, the reader's private ones too, and an [HTML file](pages.md#html-files) on a page can send them what it holds |
| `trusted-proxies` | `.zone/config` | A reverse proxy's address, when it isn't on the same machine |
| `imprint`, `privacy` | `.zone/config` | Links to your imprint and privacy policy, under every page for visitors not signed in ([A public wiki](#a-public-wiki)), and under what a share link shows |
| `notice` | `.zone/config` | A line across the top of every page, for everyone: `Down for maintenance tonight at 22:00` |
| `oauth-log` | `.zone/config` | `yes`: log each step of an assistant's connect ([When an assistant doesn't connect](assistants.md#when-an-assistant-doesnt-connect)) |

Every environment setting is in `.env.example` with a comment.
Every `.zone/config` key is in [The wiki's keys](../spec/users.md#the-wikis-keys).

## Setting a login

A new wiki shows nothing until it has its first user, on your own laptop too: Zonewiki can't tell who reaches it.
Whoever reaches a new wiki first sets that user, so do it right after the first start:

- **In the browser:** open the wiki, choose a user name and a password (at least 8 characters, twice), say who the wiki is for ([A new wiki](getting-started.md#a-new-wiki)), and click **Set the login**.
- **In a terminal:** `./run.sh user add anna` asks for anna's password twice.
  For a script, give it on the standard input: `printf 'pw\npw\n' | ./run.sh user add anna`.
  For a wiki just for anna, add `--just-me`: without it, everyone who gets a login shares the main space.

The first user is the wiki's admin, and can invite others.
The login works at once, Zonewiki running or not: no restart is needed.
If you find a user you didn't set, remove it in `.zone/config` on the host.

Adding users, roles, groups, spaces and invites is in [Teams](teams.md).
A wiki from an earlier Zonewiki: see [Wikis of an earlier Zonewiki](#wikis-of-an-earlier-zonewiki).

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

Any IP address then works, as long as `hosts` is empty.
To open Zonewiki by a name (`nas.local`, `wiki.example.org`), set `hosts` to every name you use, and to the IP address if you still open it by that:

```bash
./run.sh config set hosts nas.local, wiki.example.org, 192.168.1.20
```

A name or address not in `hosts` gets an error page, and the log names it.
This check stops other websites from reaching your wiki through your browser.

On a phone, Zonewiki can be added to the home screen as an app.
Android installs it as a real app only over HTTPS.

## Before you open it up

Plain `http://` is fine on localhost.
Anywhere else, read this first.

- **Use HTTPS.** Over plain `http://` your password, your login and your pages travel unencrypted: anyone on the same Wi-Fi can read them and sign in as you. Whoever writes a page can also have your browser open addresses of your Zonewiki when you read it, without a click.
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

A proxy must also pass the address on as it came, `%2F` included, or tasks in your Inbox and in private spaces can't be saved: in nginx write `proxy_pass` without a slash or path at its end, as above; Apache needs `AllowEncodedSlashes NoDecode` and `nocanon` on its `ProxyPass`.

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

Unless strangers may read the main space, set `signup-domains` or `signup-approval` ([Sign-up](teams.md#sign-up)).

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

## Share links for strangers

With `ZONE_SHARE_LINKS=on` in the environment, whoever writes in a space can make an address that shows one of its pages or folders to people without an account, for 90 days at most.
It is off by default, and holds for the whole wiki.
In a container, add the line to `.env` and run `./run.sh up`; with the binary, start it with the variable, each time ([Where settings live](#where-settings-live)).
While it is on, Zonewiki's log says at each start how many links are open.
What people can do with it: [Share links](teams.md#share-links).

Before you turn it on:

- Set `base-url`, so that the links start with the address others reach your wiki at.
- Make sure strangers can reach your wiki at that address.
  If a proxy in front of it asks for a login of its own, let addresses that start with `/share/` and `/public/` (the pages' styles) through without one.
- If you have set `imprint` or `privacy`, give them an address strangers can open.
  A page of the wiki asks them to sign in, unless the wiki is public.
- Look at what your reverse proxy logs.
  The address is all it takes to open a link, so whoever reads the log can open the links in it until they end.
  Leave addresses that start with `/share/` out of the log, or keep it short.
  Zonewiki's own log never has the address.

> [!WARNING]
> Starting Zonewiki with share links off ends every link for good, also when you only forgot the variable once.
> Turning them on again brings none back.

Three things Zonewiki can't see by itself:

- **A user replaced by hand:** if you edit `.zone/config` while Zonewiki is stopped, and give the name of an old account to another person, the old account's share links stay open in the new one's name.
  Revoke them, or start Zonewiki once with share links off and then on again.
  `./run.sh user remove NAME` ends a user's links for you.
- **A page renamed or deleted outside Zonewiki**, in the wiki's folder: its link stops showing it, but isn't ended.
  A page made later under the old name is shown by it, so have an owner of the space or an admin revoke the link under **Manage…** on **Settings › Spaces**.
- **An older Zonewiki:** a version from before share links ends none of them, and they may open again once you update.
  Delete `.zone/share-links` before you go back to one; that ends every link.

## Updating Zonewiki

Your wiki is never touched by an update: it lives in its own folder, or its own Docker volume.

| Installed with | To update |
|----------------|-----------|
| Docker, or the repository and `./run.sh` | `./run.sh update`: the newest image, or the newest code built |
| A NAS's container app | Over SSH in the project's folder (the one with its Compose file; the app made it if you pasted the text in): `sudo docker compose pull`, then `sudo docker compose up -d` |
| The downloaded binary | Download the new one, put it in place of the old file (`mv` and `chmod +x` as before), and start it again |
| A binary you built | `git pull`, build again and restart |

These take the newest release, but for a checkout of the repository, which takes the newest code, released or not.
To run the newest code from the prebuilt image, put `main` in place of `latest` in `compose.yaml`.
A release takes over only what the release before it left.
If you are more than one release behind, go through each in turn and start each once: for the prebuilt image, put its number in place of `latest` in `compose.yaml` (`ghcr.io/zonewiki/zonewiki:0.10.0`); in the repository, check out its tag (`v0.10.0`); the binaries are on the [releases page](https://github.com/zonewiki/zonewiki/releases).

Stop the old Zonewiki before you start the new one; `./run.sh update` does that for you.
The version is shown in the shortcuts list (press `?`).

### From 0.10.0 to 0.11.0

- **After a crash:** if 0.10.0 crashed or was killed, start it once more and stop it before you update.
  It then finishes a move between spaces that was cut off; 0.11.0 doesn't, so what was moved may be in both places.
  Its log then names a folder in `.zone/sequences-dropped/` with the moved texts.
  Look there for a text that is in neither place, as it may hold the only copy; delete the folder by hand once both places are right.
- **Pages named in a guide:** a page that a guide names with a line such as `@rules.md` is an ordinary page now.
  Everyone who can write in its space can change it, and assistants no longer get its text with the guide.
  Move what assistants must follow [into the guide itself](wiki-guide.md).
- **A wiki without users:** 0.11.0 doesn't start while `.zone/config` has a `password`, `mcp-token` or `mcp-read-token` line outside a user's section.
  Before you update, while 0.10.0 still runs, add the first user with `./run.sh user add NAME`: that takes these lines out too.
  Don't take the line out by hand alone: started without it and without a user, the wiki has whoever opens it first as its admin.
  If you have updated already, stop Zonewiki first (a container tries to start again and again), then remove the line, add the user, and only then start it.
  On a NAS, with the container stopped: `sudo docker compose run --rm zonewiki /app/zonewiki user add NAME` in the project's folder.

### Wikis of an earlier Zonewiki

Zonewiki 0.9.0 and later keep each space in a git repository of its own (the wiki's folder is no repository), and don't open a wiki of 0.8 or older.
There is no upgrade: the start refuses the folder and changes nothing in it, and the wiki runs on with Zonewiki 0.8.
So before you update a Zonewiki that serves such a wiki, keep the 0.8 binary or image; if you updated already, go back to it.
An archive of the wiki (`zonewiki export`) is no way in either: this release's `zonewiki import` refuses it and leaves the folder empty; 0.8's own takes it.

A wiki in format 3, which only builds between 0.8 and 0.9.0 wrote, on hosted wikis, goes through 0.9 first: stop Zonewiki, take a snapshot of the whole wiki folder, run 0.9's `zonewiki format` on it, then start each later release in turn.
If the start says that an older Zonewiki was cut off as it changed the wiki, start 0.10.0 on it first: it says what to do.

The old repository stays in the folder, under `.zone/archive/before-format-4/`.
It may still hold what you later [delete for good](your-data.md#deleting-for-good), so delete that folder once all is well.
To go back, restore the snapshot.
What the folder holds and where: [Your data](your-data.md).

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
| `./run.sh user add NAME` | A new user, asking for the password; `--role viewer` or `--role admin` for another role than editor; `--just-me` for a new wiki's first user, to have it for them alone |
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
| `./run.sh user remove NAME` | Remove a user; their private pages stay on disk until an admin [deletes them for good](teams.md#deleting-a-space-for-good) |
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
