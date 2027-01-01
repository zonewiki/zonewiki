# Users

Part of Zonewiki's spec (see `AGENTS.md` for the index).

Several people on one wiki: each signs in with their own name and password, their changes are committed in their name, and an assistant connected with their MCP token acts as them.
Everything in `main/` is the main space's, seen and changed by whom its member list takes in, every user at first (The main space's member list, below); each user's private folder, `~/<name>/`, and their private tasks only they see; a made space's folder, `<name>/`, only those its member list takes in see (a group's folder is the space of its name, whose list names the group).
The wiki's guide is apart from all of them: every user reads it (Guides, below).

Users are `[user NAME]` sections of the wiki's settings file, `.zone/config` (below).
Without them the wiki shows only its first-run page (First run in `docs/spec/security.md`).

This file says first how the settings file and its commands are used, then roles, groups, the admin page, usage, links, sign-up and signing in, then private pages, group pages, who may move a page, private tasks, assigning tasks and who made a change; how each works follows its use.

## In short

Three rules; the rest of this file is how they are kept.

1. **A folder is yours, a group's, or everyone's.**
   `~/<you>/home/` holds your private pages, your uploads (`_assets/`) and your private tasks (`_tasks/`): no one else sees it in Zonewiki, in search, in history, or through their assistant.
   `<name>/` holds a made space's pages and their uploads: whoever its member list (`.zone/spaces/<name>`) takes in sees and changes them, and to anyone else they are not there; a group has no folder of its own: what is called a group's folder is a space whose list names the group, as the upgrade wrote one for each group's folder, `@<group>:writes` (Group pages, below).
   Everything in `main/` is the main space's: whoever its member list (`.zone/spaces/main`) takes in sees and changes it, every user at first but a viewer, who changes nothing (Roles, below), and to anyone else it is not there (The main space's member list, below).
   `private/` and `groups/` at the wiki's top (in format 4 `main/private/` and `main/groups/`) are main-space folders like any other (Zonewiki 0.7 kept a user's and a group's pages there; 0.8 moved them into `spaces/`, The move into spaces/ in `docs/spec/deployment.md`), what lies there and what the history holds there alike (History from before spaces/, below).
   (Hidden inside Zonewiki, not encrypted: whoever has the wiki's folder or git repository has it all.)
2. **Where something is kept is who sees it.**
   Not its tags, not its links, not its name.
   A new page starts where it is made: from a link on a page of that space, or to `/~/<you>/home/…` or `/<group>/…`.
   A task is kept where its list is: one in a private list of yours in your folder, any other with the shared tasks.
3. **A page moves to another space by whoever writes in both, asked first.**
   A page goes from one space to another (your private folder, a group's, the shared wiki) by a rename out of its folder (Move to space…), whichever way, more people or fewer;
   the screen says who will see it and who no longer will, and asks (Who may move a page to another space, below).
   A task and a list move to another space the same way: a task by whoever writes in both, a list by who manages it and writes in both (a private task by moving it out of its private list, or making that list shared);
   the screen says who will see it and who no longer will, and asks (Moving a task or a list to another space in `docs/spec/tasks.md`).
   One move stays refused to everyone: a shared task never goes into a private list or an Inbox (others have seen it and have comments on it; the error says so).
   Making a page shared takes the uploads it shows with it.
   Nothing else moves anything.

## The settings file

The wiki's settings and its users are in `.zone/config` in the wiki, a small INI read by Zonewiki's own parser (`go/internal/people/configfile.go`; no dependency).
Zonewiki reloads it when it changes, so nothing here needs a restart.
`.env` holds only the deployment (`docs/spec/deployment.md`).

```ini
# Zonewiki's settings and users (docs/spec/users.md). Zonewiki reloads this file when it changes.
locale = de-AT
hosts = wiki.example.org, nas.local
noshare = #noshare, main/people/

[user alice]
password = pbkdf2-sha256:600000:<salt>:<hash>
mcp-token = sha256:<the token's SHA-256, hex>
mcp-read-token = sha256:<the same of their token that only reads>
role = admin

[user bob]
password = pbkdf2-sha256:600000:<salt>:<hash>
groups = dev
disabled = yes

[group product]
includes = dev, design
```

The file has three kinds of keys, each in a table below:
the wiki's, before the first section (`ConfigKeys`);
a user's, in their `[user NAME]` section (`userKeys`);
a group's, in a `[group NAME]` section for a group that says more than its name, or has an id (`groupKeys`).
Any other key is an error (Errors in the file, below).
Edit it by hand or with the commands (Commands, below); a running Zonewiki takes each change within a second.

### The wiki's keys

| Key | Does | Values | Default |
|-----|------|--------|---------|
| `hosts` | Names Zonewiki may be reached by besides localhost (The Host check in `docs/spec/security.md`) | host names, comma-separated | localhost only |
| `base-url` | Zonewiki's address as the browser knows it, for links handed to AI clients (`docs/spec/mcp.md`) and links in mail | a URL (`https://wiki.example.org`) | the address the request came in on |
| `git-remote` | Does nothing: each space has a repository of its own (A git remote in `docs/spec/deployment.md`); still read, and the log says that it is ignored (`sayRemoteIgnored`) | a git remote's URL | none |
| `noshare` | Pages, and the files of whole spaces, hidden in sharing mode (`docs/spec/navigation.md`) | `#tags` and `folders/`; empty: none | `#noshare` |
| `locale` | How dates read and the day weeks start on (`docs/spec/tasks.md`) | a BCP 47 tag like `de-AT` | US English dates, weeks from Monday |
| `date-format` | Dates as `YYYY-MM-DD` | `iso` | the locale's |
| `timezone` | The wiki's timezone: when its day begins, the times it shows, the morning of its mail (The wiki's timezone, below) | a name of the IANA database (`Europe/Vienna`, `America/New_York`, `UTC`) | the server's (`TZ`) |
| `query-log` | Keep `search_wiki`'s queries in `.zone/queries.jsonl` (`docs/spec/search.md`) | `yes`/`no` (or `1`/`0`, `true`/`false`) | no |
| `semantic-min-score` | How similar a passage must be to be a semantic hit (`searchFloor`, `docs/spec/search.md`) | -1 to 1 | the model's floor |
| `trusted-proxies` | Reverse proxies whose `X-Forwarded-For` names the client, for the throttle on wrong passwords (`clientKey`, Throttling in `docs/spec/security.md`) | IP addresses or networks (`172.17.0.1, 10.0.0.0/8`); empty: none | loopback (`127.0.0.0/8, ::1`) |
| `upload-max` | The biggest upload (`Settings.UploadLimit`, Request bodies in `docs/spec/security.md`) | a size (`25MB`; Sizes, below) | 100 MB |
| `external-content` | Hosts a page may load images, media and frames from (A page loads nothing from other hosts, `docs/spec/security.md`) | host names (`upload.wikimedia.org, *.example.org`); `*`: any | none: only Zonewiki itself |
| `notice` | A line across the top of every page, for everyone (The notice, below) | text, one line, at most 200 characters | none |
| `imprint` | Where the wiki's imprint is: a link under the page, for whoever isn't signed in (The imprint and privacy links, below) | an address (`https://example.org/imprint`) or a path in the wiki (`/page/imprint`) | none |
| `privacy` | Where its privacy policy is, beside it | as `imprint` | none |
| `no-login` | An old key (Zonewiki 0.8), ignored whatever its value: a wiki not named yet shows its first-run page all the same (First run, `docs/spec/security.md`). A start logs that it is ignored, and so does a reload that brings it (`WarnNoLoginIgnored`); any write of the file drops it (`SaveConfig`); `config set no-login` is refused | anything (ignored) | — |
| `mcp-oauth` | `no`: assistants connect with a static token only, not by signing in through the browser (Connecting with OAuth, `docs/spec/mcp.md`) | `yes`/`no` (as `query-log`) | yes |
| `oauth-log` | A line in Zonewiki's log for each request of an assistant's connect, naming no secret, to see why a client doesn't connect (The OAuth log, `docs/spec/mcp.md`) | `yes`/`no` (as `query-log`) | no |
| `clone` | Whether a space's history can be cloned read-only over `/git/` by whoever may read the space (A space's clone, `docs/spec/security.md`); off unless `yes` | `yes`/`no` (as `query-log`) | no |
| `storage-max` | How much the wiki may hold: past it, nothing new is made (Storage limit, below) | a size (`5GB`) | no limit |
| `signup-domains` | Sign-up takes only addresses at these domains (Sign-up, below) | domains, comma-separated (`example.org, example.net`), a leading `@` allowed | any address |
| `signup-role` | The role an account made by sign-up gets | `viewer` or `editor` (never `admin`), any case | `viewer` |
| `signup-approval` | An account made by sign-up can't sign in until an admin approves it | `yes`/`no` (as `query-log`) | no |
| `require-email` | Every account confirms a mail address before it uses the wiki in the browser (Requiring a mail address, below); without mail in the deployment it does nothing, and the log says so | `yes`/`no` (as `query-log`) | no |
| `listed-spaces` | `no`: no space is shown to anyone who isn't in it, one its owners marked listed too, and Manage… offers no Listed (A listed space, below; the Admin page's Wiki tab) | `yes`/`no` (as `query-log`); a value that is neither is the file's error, and leaves it off | yes |
| `editor` | The editor a page opens in for whoever hasn't chosen one with the editor's switch (Choosing the editor in `docs/spec/editor.md`; the Admin page's Wiki tab) | `visual` or `markdown`, any case; another value is the file's error, and never opens the visual editor | `markdown` |

### The notice

`notice` puts one line of text across the top of every page of the wiki: the login page, the editor, Tasks and Notes too, for every user, a viewer and a public wiki's visitor alike.
It is for what everyone should know now: "This demo is put back at every full hour", "Down for maintenance tonight at 22:00".

```bash
zonewiki config set notice This demo is put back at every full hour
zonewiki config unset notice
```

It is plain text, escaped as any other (no link, no Markdown), one line of at most 200 characters (`noticeMax`), trimmed.
It shows from the next request, as every key does (Reloading, below).
The line is ink on paper turned round (`.wiki-notice`), fixed at the top; what else is fixed there (the badges, the editor) moves down by its height (`--notice-h`), so it covers nothing.
On a narrow screen a long one is cut short with "…", the whole of it in its title; it isn't printed.
It is in the layout (`pageShell.Notice`, `layout.html`), so every view has it and none can leave it out.
Tests: `tests/test_notice.py`, `tests/e2e/test_notice.py`, `TestTheNotice` in `go/internal/people/configfile_test.go`.

### The imprint and privacy links

`imprint` and `privacy` say where the wiki's imprint and its privacy policy are, and put the links **Imprint** and **Privacy** under the page for whoever isn't signed in:
on the login page (and sign-up, an invite, a password reset) and for a public wiki's visitor.
They are also under what a share link shows, signed in or not (`share.html`).
They are for a wiki that strangers reach, where the law wants them to find who runs it: a public wiki, a hosted one, a demo.
Whoever is signed in sees neither, and the editor has none.

```bash
zonewiki config set imprint https://example.org/imprint.html
zonewiki config set privacy https://example.org/privacy.html
zonewiki config unset privacy
```

Each is an `http(s)` address, or a path in the wiki that starts with `/` (`/page/imprint`, for a public wiki whose imprint is a page of it; a wiki with a login shows a stranger no page, so there it must be an address).
Anything else (another scheme, `//host`, a name and password, a space, more than 500 characters) is an error that names the line (`legalLink`).
One alone shows one link.
Zonewiki writes neither text: the pages are their operator's to write.

They are the host's settings, as `hosts` is: an import leaves them in the archive (`HostKeys`), since the host a wiki moves to answers for it now.
The links are in the layout (`pageShell.Imprint`, `Privacy`, `layout.html`; `.wiki-legal`), set where nobody is signed in (`page()`), and aren't printed.
Tests: `tests/test_legal.py`, `tests/e2e/test_legal.py`, `TestTheLegalLinks` in `go/internal/people/configfile_test.go`.

### A user's keys

A user's section, `[user NAME]` (the name: lowercase letters, digits and inner hyphens, `UserNameRE`; not `me`, `none` or `anonymous`: User names, below), takes these keys (`userKeys`, checked in `fileUsers`):

| Key | Does | Values | Default |
|-----|------|--------|---------|
| `password` | Their password, as its hash (`zonewiki user passwd`, a reset link, Change password) | `pbkdf2-sha256:<iterations>:<salt>:<hash>`; required | none: an error |
| `mcp-token` | Their MCP token, as its hash (`zonewiki user token`, Connect an assistant) | `sha256:` and 64 lowercase hex digits, no other user's | no MCP token |
| `mcp-read-token` | Their token that only reads, as its hash (`zonewiki user token NAME --read`, Connect an assistant) | the same, and no other token's, their own `mcp-token` included | none |
| `role` | What they may do (Roles, below; `zonewiki user role`, the Users tab) | `admin`, `editor` or `viewer`, any case | `editor` |
| `groups` | The groups they are in (Groups, below; `zonewiki user group`, the Users tab, Groups) | group names, by commas or spaces, a leading `@` allowed | none |
| `disabled` | They can't sign in, their token is refused (`zonewiki user disable`, the Users tab) | `yes`/`no`, `true`/`false`, `1`/`0` | no |
| `shared` | Several people sign in to this account: its password and token aren't changed in the browser, and it is no admin (Shared accounts, below; `zonewiki user shared`) | as `disabled` | no |
| `pending` | A sign-up waiting for an admin's approval: disabled until approved (Sign-up, below) | as `disabled` | no |
| `email` | Their mail address, confirmed: for task mails (Assigning tasks, below), to sign in with instead of the user name (The login page, below) and to tell sign-ups apart (`zonewiki user email`, sign-up, the link that confirms an address) | a bare address in ASCII (`name@example.org`, `ValidEmail`), no other user's `email` (case aside) | none: no mail |
| `email-pending` | An address set in the browser that its owner hasn't confirmed yet: no mail goes to it but the link (Mail addresses, below) | as `email` | none |

### A user's mail address

`email` is the address Zonewiki mails, and it is always a confirmed one.
Sign-up writes it (Sign-up, below: the account was made from a link sent there), and so does the link that confirms an address a user or an admin typed in the browser, which waits as `email-pending` until then (Mail addresses, below).
On the host an admin sets it with `zonewiki user email bob bob@example.org` (`./run.sh user email …`), confirmed as it is: whoever runs the command owns the server.
The command refuses what isn't a bare address and an address another user has already (case aside, as sign-up tells accounts apart by it), leaving the file as it was;
`zonewiki user email bob --remove` takes the address out (one that waits too), and `zonewiki user email bob` alone says it, or the one that waits, "not confirmed by bob yet".
Setting an address with the command takes one that waits away.
A hand edit works too (`email = bob@example.org` under `[user bob]`): Zonewiki takes it within a second, or refuses the file, naming the line, when it isn't an address or another user's `email` is the same.

**One address, one user.**
A confirmed address names its user at the login, in place of the user name (The login page, below), so no two users have the same `email`, case aside:
the settings file is refused with a second one, naming its line (`addressesOwnedOnce`), as with an address that is none, and `zonewiki user email` refuses an address another user has ("carol has the address … already: an address is one user's.");
sign-up makes no account for an address an account has, and confirming in the browser refuses one another user has (Mail addresses, below).
An `email-pending` equal to another user's `email` is kept in the file: it names no one at the login, and its confirmation is refused.
Every comparison of two addresses is one rule (`SameEmail`: lowercase, no spaces around), the file's, the login's and each door's that writes one (`FileEmailOwner`), and an address is ASCII (`ValidEmail`), where lowercasing and case folding agree: a look-alike such as `alİce@example.org` is no address, never a second spelling of `alice@example.org`.
The ASCII rule is the doors' that write an address (`zonewiki user email`, `POST /email`, the admin's field, sign-up): an address the file holds from before it, non-ASCII but an address otherwise, is loaded, at the start, a reload and an import alike, and each load that takes it logs a line naming the user and asking for an address in ASCII (`NonASCIIEmailLines`); `SameEmail` compares it as any other, so a look-alike is still the same address.
A wiki whose file holds the same `email` twice from before this rule doesn't start with it, and a running one keeps the settings it had, until one of the two is taken out.
An import with `--users-only` brings each user's `email` along as `email-pending`: the host a wiki moves to answers for the mail it sends, so each owner confirms there (`importedSettings` in `go/transfer.go`).
Without it the user gets no mail, whatever they tick on their **Notifications** tab (Notifications, below).

### A group's keys

A group's section, `[group NAME]` (the name: lowercase letters, digits and hyphens, starting with a letter or digit, at most 40, `GroupNameRE`), takes these (`groupKeys`, checked in `fileGroups`); a group without a section is its name on users (Groups, below):

| Key | Does | Values | Default |
|-----|------|--------|---------|
| `includes` | The groups it is made of: who is in one of them is in this one (A group made of groups, below; `zonewiki group includes`) | group names, as `groups`; not itself, by whatever way round | none |
| `owners` | The users who say who is in it, in the browser (A group's owners, below; `zonewiki group owners`) | user names, by commas or spaces; a name that is no user's counts as none | none: an admin's alone |
| `was` | The names it went by before a rename, as Zonewiki wrote them while a group had a folder; read, and no longer written or asked (A name that is taken, below) | group names | none |
| `id` | Which group it is, whatever its name: Zonewiki writes it, nobody sets it (A group's id, below) | 16 digits of 0–9 and a–f | none: a group from before ids, until it is renamed |

### Format

`key = value` (spaces optional), the wiki's settings before the first section, a `[user NAME]` section per user and a `[group NAME]` section for a group that says more than its name.
`#` starts a comment only at the start of a line, so `noshare = #noshare` is a value.

### Sizes

`upload-max` and `storage-max` take a size (`ParseSize` in `go/internal/people/rules.go`): bytes (`300`, or with B or bytes), or a number with KB, MB, GB or TB, any case, a space optional, decimals too (`1.5GB`).
They count by 1024, as Zonewiki's caps always have (100 MB is 100 × 1024 × 1024 bytes).
Empty is unset; 0, or a unit Zonewiki doesn't know, is an error.

### Errors in the file

Errors name their line (`.zone/config line 3: "pasword" isn't a setting Zonewiki knows.`),
and Zonewiki won't start on one:
a key it doesn't know (a typo shouldn't leave Zonewiki on a default),
a value that doesn't check (`localeRE`, `parseNoshare` …; `query-log` takes yes/no, 1/0, true/false),
a section other than `[user NAME]` and `[group NAME]`,
a user's key outside a section or the wiki's inside one,
a group that includes itself,
a key or a section given twice,
a line that isn't `key = value`,
`password`, `mcp-token` or `mcp-read-token` outside a user's section, users or not, empty too (each user has their own; `parseUsersOwn`; `zonewiki user add` is refused beside such a line too, so the error says to remove it first and, in a wiki without users, to stop Zonewiki before that and to add the first user before the next start: one that is started again and again would open its first-run page to anyone),
a group called `everyone` (The names no group has, below).
Messages never repeat a password or token.
A running Zonewiki keeps its settings when a changed file has an error (Reloading, below).

### Storage limit

`storage-max` (`go/internal/store/storage.go`) caps what the wiki holds: once a write would go past it, nothing new is made, while what is there can always be changed.

| When the wiki is full | What |
|-----------------------|------|
| Refused | an upload (its size, less the file's it replaces: a smaller file replacing one always fits), and an upload an undo writes back (likewise); a new page (`/new`, the editor opened on a page that doesn't exist yet, its first save, `write_page`); a new note (`/api/notes`, `write_page` with `note`); a home made on its first visit (`/private`, `/groups/<name>`: 507 as below) or by an import |
| Never refused | an edit to a page, even one that grows it (typed text is never turned away), a restore, an undo's pages (a deleted page brought back: `Landing.AsksNoRoom`), a rename or move, a delete, Move to wiki and Append to page (a note's text moves), tasks (small, and capped per request: `Landing.AsksNoRoom` too, so a close or a move that makes a list's file isn't refused either) |

A refusal (`CheckRoom`, `RefusedFull`) is 507 Insufficient Storage, "The wiki is full: 5.0 GB of 5 GB used. Delete pages or files to make room.", and an MCP tool's error.
The browser shows the refusal of an upload or a new note (`alert`); the editor never opens on a new page, so nothing typed is refused.

What counts is every file in the data directory but `.git/` and Zonewiki's own `.zone/` (the settings file, the session key, the search cache) with `.zone-format`: the user's pages, uploads (`_assets/`, `~/<user>/home/_assets/`), tasks and any other files there, also what no space is kept in any more (a removed user's spaces, left on the disk).
Not the history: a deleted file still in git frees its space, and the history, mostly text, is the host's to plan for.
But a history kept in the data directory under another name than `.git` (a `.git` file naming it, as `main/.git` with `gitdir: ../main-history`) counts, as any other files there.

#### How storage is counted

Zonewiki walks the directory only when a write asks for room, and then at most once a minute (`UsedBytes`: each space's store's `Size`, and `gitstore.SizeBeside` for what lies beside them; a walk reads names and sizes, no contents);
an upload or a new page adds its size at once (`added`), so uploads in a row can't slip past.
A figure that says full is walked again first, but at most every 5 seconds (`usageRecheck`), so a client asking over and over in a full wiki doesn't make a walk each time:
a file deleted on disk counts within seconds, a page or upload deleted through Zonewiki (an undo's too) at once (`ForgetUsage`).
A folder the walk can't read (or any entry it can't look at) makes the size untold, never smaller: with `storage-max` set, everything that asks for room is refused (`RefusedFull`, "The wiki's size can't be told, so nothing more is added …"), the folder named in the server's log, and the next write walks again; so while one space can't be read, `storage-max` is the setting that goes on refusing new pages and uploads to everyone, in every space, as counting without it could pass the limit; an import's room is not estimated then, it is refused in the same words.

### Passwords and tokens

Passwords are kept as hashes, never in plain text: PBKDF2-SHA256 with a random 16-byte salt and 600,000 iterations (`HashPassword`; Go's own `crypto/pbkdf2`), written `pbkdf2-sha256:<iterations>:<salt>:<hash>` (base64 without padding); checked at sign-in by `CheckPassword`.

MCP tokens are kept as hashes too, `sha256:` and 64 lowercase hex digits (`HashToken`, `isTokenHash`): the commands make a token (32 random bytes, hex), show it once and keep only its hash;
Zonewiki compares the SHA-256 of the token a client sends (`TokenMatches`, constant time).
A token is random, so its hash is no use to whoever has the repository.
A plain token in the file is an error.

### Kept out of git

The file is kept out of git, as all of `.zone/` is (the session key, caches, the query log): it lies at the top of the wiki's folder, beside the spaces' repositories and in none of them.
A git repository at the top itself, which could take it in, stops the start (`RootRepoError`).
A repository made in that folder or above it later, while Zonewiki runs, passes over `.zone/` too: each start writes `.zone/.gitignore` (`*`) where it is missing, and leaves one that is there as it is (`IgnoreState`); a settings command or an import before the first start writes it where it makes `.zone/`.
That doesn't help where `.zone/` was added to that repository already, nor against `git add -f`.
A `.zone/` inside a repository an import, an export or `zonewiki space adopt` makes is excluded there too (`/.zone/*` in its `.git/info/exclude`: `ExcludeState`).
Zonewiki never shows it either (The settings file is never shown in `docs/spec/security.md`): `CanSeePath` is false for `.zone/` for everyone, so history, the uncommitted list, Commit all and the MCP tools leave it (and a commit of nothing else) out, and `SafePath` refuses it to every page route and MCP tool.

A wiki still moves with its users: `zonewiki export` puts the file beside the history in its archive, and `zonewiki import` takes it from there, so everyone signs in where the wiki moves to with the password they had.
The keys that are a host's (`hosts`, `base-url`, `git-remote`, `trusted-proxies`, `storage-max`, `imprint`, `privacy`, `oauth-log`, `require-email`) stay in the archive, and with `--users-only` every key but the users, the groups and the few that say how the wiki reads (`UsersOnlyKeys`; the row of `zonewiki import --users-only` in `docs/spec/deployment.md` names them).

**Account data stays out of git**: the file holds the users,
their password and token hashes,
roles,
and whatever a later key adds about a person,
and git history is forever (a removed user's data couldn't be erased from it, and wherever the repository went, a git remote, an export, the hashes would go along for offline guessing).
What stays in git is authorship: commits name their user (`alice <alice@zone>`), a pseudonym once the account is gone.
A key that says something about a person goes into this file or another one in `.zone/`, never into a committed one.

Whoever has the file (a backup of the data folder, a hosted wiki's export) has the hashes: PBKDF2 at 600,000 rounds is made to withstand that, but a weak password can still be guessed offline.
A wiki whose git history has the file from before Zonewiki kept it out (Zonewiki 1 committed it) still holds it there, and still tracks it unless taken out (`git rm --cached .zone/config` and a commit),
so a wiki pushed where others can read it should get new passwords.

#### Backups and the settings file

A backup of the data folder has the file; a clone of the git remote doesn't.
Back up `.zone/config` too where the git remote is the only copy, or add the users again after a restore (Backups in `docs/spec/deployment.md`).

#### Settings that name no user

Zonewiki doesn't start on settings that name no user (an old `no-login` line doesn't count) where the wiki is named or had users (`Store.StartKind`, `go/internal/store/startkind.go`).
A start asks it after the folder's checks and `Store.StartFolder`, so the wiki it judges is in format 4: those checks refuse formats 1 to 3, a wiki from before the format file, and a copy that lost `.zone/format`, and a new wiki is given format 4 first (The start's refusals in `docs/spec/deployment.md`).
In format 4 the format file says whether the wiki was ever named (`4`, or `4 unnamed` until its first user; Naming a wiki in `docs/spec/deployment.md`).
Where it says `4`, settings that name no user are refused whatever the folder holds, `main/` alone too: "the users' file is lost", restore `.zone/config` from a backup, or add a user (`zonewiki user add NAME`).
Where it says `4 unnamed`, the wiki starts and waits for its first user, with or without a settings file, but is refused as well (adding a user is named as a way out only where the naming would take one) where the users' folder (`~/`) or a made space's is there (on the SQLite store a folder its store lists at its top other than `main/`, or a user's version).
A wiki that never had a user, lost its format file and was given a `4` is told to write `4 unnamed` instead, but only where nothing speaks against it (`neverNamedShown`): no such folder is there, nor a repository but `main` on `.zone/repos`, `.zone` holds none of what only a wiki with users gets (`spaces/`, `spaces.log`, `grants`, `links`, `share-links`, `removed-users`, an emptied one too), and the history was read and names no user; what can't be read speaks against it.
It doesn't matter whether the file is missing (a clone of its git remote), empty (a failed write, a truncation, a bad restore), of comments only, or holds only other keys, an old `no-login`.
Settings with users ask no git here.
A copy made without its dot-files is refused before that, in the words of the check that stops it:
with git, a space's repository or `~/` there says to write `4` into `.zone/format` rather than start the wiki as one store, and a folder holding files says the folder "holds files (…) but isn't a wiki yet", naming `--init`, or with a `.git` at its top `zonewiki space adopt`, and in both that an older wiki has no upgrade (`FormatRefusalIn`);
on the SQLite store `wiki.db` alone passes the checks as a new wiki's file, and the start refuses it where the database holds any folder (main's too) or a user's version: it "holds `~` (in `wiki.db`) but has no `.zone/format`, so it isn't a new wiki", put the format file back and the settings with it (`storeNewWikiError`).
`StartKind` refuses any format but 4 as those checks do, a second guard a start doesn't reach.
Every naming (the first-run page, a reload that brings the first users, `zonewiki user add`, a start) is refused where a user's space is there or on `.zone/repos`, the history has a user's commit, can't be read, is lost or isn't the one Zonewiki made (`HadUsersBefore`), naming a backup to restore.
So nothing is adopted into a wiki not named yet: a repository with users' commits would refuse its naming for good, and `zonewiki space adopt` says to add the first user and start Zonewiki once before.
A history git can't read (an object lost, a git that can't start) refuses that naming too, with git's error: it can't say that no user made a commit.
So does a `.git` that can't be looked at, and a `.git` with no git on the PATH to read it, which says to install git.
Only a data folder without `.git` has no history; a `.git` file pointing at the repository (a worktree, `git clone --separate-git-dir`) is read as git reads it.
A `.git` symlink to nothing (its repository's volume unmounted) stops every start, with or without the settings file, and no new repository is made in its place.
A `.git` git doesn't take for a repository (an empty folder: its volume unmounted; one with only `HEAD`, half written) stops every start too, with or without the settings file, before anything is written (`WikiFolderError`); git's calls name the wiki's repository anyway, so none finds one above the data folder and writes in it (git's own maintenance is off, in `deployment.md`).
Zonewiki says to restore the repository.
A bare repository as `.git` (`git clone --mirror` into it) stops the start there too: it has no working tree for the wiki's files, and Zonewiki says to clone it without `--mirror` or `--bare`.
The history read is the `.git`'s own too, so such a `.git` isn't read as the history of a repository above.
Every branch counts, not only the one checked out.
What the repository's own files and config say doesn't hide a user's commit from these reads: no mailmap (a `.mailmap`, `mailmap.file`, `mailmap.blob`), no replace refs (`git replace`), and no conversion before the author is matched, whatever `i18n.logOutputEncoding` or `i18n.commitEncoding` says or a commit's own header names (`git commit` writes `i18n.commitEncoding` there without converting the bytes, so one made under UTF-16 is still a user's: the message then says "someone").
Where the branches show no user, so do the commits no branch or other ref reaches, among all the repository's objects (`userInObjects`): a user's commit there refuses the start as above, so refs lost (a botched copy) or only partly (a tag or a stash left) can't open the wiki.
A pack in the repository's own packs folder that lost its index (a `.pack` without its `.idx`, which a bulk `git add` or a repack stopped between the two renames leaves, and which is there for a moment while either runs), whose objects git passes over, is indexed again by every start, of any wiki, before the history is read (`git index-pack`, said in the log; `mendPackIndex`, first in `StartKind`), so its commits are read as any; one git can't index refuses the start, saying to restore the repository from a backup where it is cut short or damaged (its objects lost), unless it is a cut-off repack's and itself cut short (`.tmp-*`: A history a power cut broke, in `deployment.md`).
A naming (`zonewiki user add`, **/setup**) writes nothing, as it may run beside a running Zonewiki: a pack without its index refuses it, saying to try again, start Zonewiki (which indexes it) or restore the repository; a cut-off repack's that is itself cut short, and what else lies in the packs' folder (an interrupted `gc`'s `tmp_pack_*`, a stray file) refuses neither.
So does anything git says on stderr as it lists the objects (an `.idx` empty or corrupt, a damaged object), which it passes over with success; only a partial clone's warning of its promisor remote doesn't.
A repository with no user's commit among those no ref reaches (undo's leftovers, a detached `HEAD` whose branch was deleted) starts, and so does one with no commit yet, or only files added.
This search runs at every naming of a wiki whose branches show no user; on a repository of 100,000 commits it takes about half a second.
These reads name their repository (`--git-dir`), which git reads whoever owns it (`safe.directory` is passed too); a folder another user owns (root in a container on the host user's folder) is refused before them, by the folder's check (`OwnerError` in `deployment.md`).

### Commands

The commands edit the file and refuse a change Zonewiki wouldn't start with; a running Zonewiki takes each change within a second.
With `run.sh` they are `./run.sh user …`, `./run.sh group …` and `./run.sh config …`:

| Command | Does |
|---------|------|
| `user add NAME [--mcp-token] [--role ROLE] [--just-me]` | Adds a user, asking for their password twice; `--mcp-token` also makes them an MCP token, shown once; `--role`: `admin`, `editor` (the default) or `viewer`, and the first user is an admin; `--just-me`: a new wiki's first user, with nobody in the main space (Who a new wiki is for, below) |
| `user passwd NAME` | A new password, asked twice |
| `user token NAME [--read]` | A new MCP token, shown once; the old one stops working at once. `--read`: their token that only reads, which replaces only that one |
| `user role NAME ROLE` | Changes a role |
| `user email NAME ADDRESS` | Sets their mail address, for task mails and signing in, confirmed; refused when another user has it; `--remove` instead of the address takes it out; NAME alone says it (A user's mail address, above) |
| `user group NAME [+G] [-G]` | Puts them in a group (`+dev`) or takes them out (`-hiring`); alone: their groups |
| `user disable NAME`, `user enable NAME` | They can't sign in, and their token stops; `enable` undoes it, and approves a sign-up |
| `user shared NAME` | Several people sign in to this account (a demo's): its password and token are set by these commands only; `--remove` undoes it (Shared accounts, below) |
| `user invite NAME [--role ROLE]` | A link for a new user to choose their password, for 7 days, shown once (Invite and reset links, below) |
| `user reset NAME` | A link for a user to set a new password, for 24 hours, shown once |
| `user remove NAME` | Removes a user: their private pages and tasks stay on disk; never the last one (The first user and the last, below) |
| `user list` | The users: each one's role (but editor), "MCP token", their groups, whether they wait for approval or are disabled, "shared", their address |
| `group includes NAME [+G] [-G]` | A group made of groups: who is in G is in NAME too (`+dev`), or no longer by way of it (`-dev`); alone: what it includes, and who is in it |
| `group owners NAME [+USER] [-USER]` | Who says who is in the group, in the browser (A group's owners, below); alone: its owners |
| `group list` | The groups: what each includes, its owners, and who is in it |
| `config check` | What's wrong, or each setting in effect and where it comes from |
| `config set KEY VALUE` | Sets any other key of the wiki's table; a value is one line |
| `config unset KEY` | Back to its default |

```bash
./run.sh user add alice                # asks for her password twice; the first user is an admin
./run.sh user add bob --mcp-token      # also makes him an MCP token, shown once
./run.sh user add carol --role viewer
./run.sh user email carol carol@example.org
./run.sh user group carol +dev -hiring
./run.sh group includes product +dev +design
./run.sh group owners apollo +anna -bo
./run.sh config set hosts nas.local
```

#### Running the commands

Without the container it is `zonewiki user …`, `zonewiki group …`, `zonewiki config …` on the wiki in `ZONE_DATA` (unset: `~/zonewiki`, Data directory in `docs/spec/deployment.md`) (`go/commands.go`: `userMain`, `groupMain`, `configMain`; `zonewiki user --help` and the others print their usage);
in a container, `./run.sh user …` (and without `run.sh`, `docker compose run --rm zonewiki /app/zonewiki user add alice` beside `compose.yaml`).
`run.sh` runs the binary in a one-off container of the app's image (in a checkout `compose build -q zonewiki` first, its output only on failure; then `compose run --rm --no-deps zonewiki /app/zonewiki …`), with `.env` and the wiki mounted as `up` has them, so the file is written as Zonewiki's user;
the password prompt's echo is off (`EchoOff`, the container has a terminal; `-T` when stdin isn't one).

#### A password from a command

A password from a command has at least 8 characters (`AskPassword`, `PasswordMin`), as on the pages that set one:
`user add` and `user passwd` ask for it twice and refuse a shorter one ("Choose a password of at least 8 characters."), changing nothing.

#### What the commands refuse

They refuse a change Zonewiki wouldn't start with ("not changed: …", the file as it was):
a user who is there already (add) or isn't (the others),
a value that doesn't check (or isn't one line),
`config set password`/`mcp-token`/`mcp-read-token` (a user's: `user passwd NAME`, `user token NAME`; on a wiki not named yet the command says to name it, `user add NAME`).
`user add` of a name with an open invite is refused too, or where `.zone/links` can't be read to see it, but for a wiki's first user (Invite and reset links, below).
`config set no-login` is refused, whatever the value: the key is ignored (a wiki not named yet waits for its first user, `user add NAME` or the first-run page), and every write of the file (the commands, the admin page, sign-up, invites, `/setup`, a password changed) drops an old `no-login` line.
An import (`zonewiki import`) takes the archive's file as it is, an old `no-login` too: the start logs that it is ignored, and the next write drops it.

#### The first user and the last

On a named wiki that lost its users' file, the first `user add` first ends every user's connection and every invite and reset link, the host's own (`user invite`, `user reset`) too (`ReadyForFirstUser`): one from before would open for a user added now under the same name. It says how many links ended, if any did, and an open invite of the name added doesn't refuse it. Where `.zone/config` changed since the command read it (put back while the password was asked), nothing ends and no user is added. (The naming, at a start or a reload, ends admins' links alone and keeps the host's.)
Where the main space then lets no user in, its list lost too, naming only who is gone, or only admins where the first user isn't one, but not `members =` (nobody is in it, and an admin adds it: Who a new wiki is for, below) (`MainSpaceNoOnes`, asked after the save, which takes the old entry of the new user's name out), it says so and the line to write; where the file can't be read (a link and a garbled one too) or looked at, it says that, not whether it is there, and to write the line only once that is mended and the list is found to be gone.
A folder that lost `.zone/format` with a wiki in it is refused as a start refuses it, on the SQLite store too (`NotNamedYet`), and nothing is written.
Where that fails (a file that can't be read) it adds no one and says what to mend.
The last user never goes: a named wiki keeps one, as it is named and its users' spaces are theirs, so `user remove` refuses the last ("add another first"); the reload and the start refuse a file that names no user on a named wiki too (`loginTakenAway`, `StartKind`).

#### Never back to no admin

Once the wiki has an admin (not disabled),
a change that would leave it without one is refused,
whether it removes,
demotes or disables the last ("that leaves the wiki without an admin. Make another user admin first": `KeepsAdmin`, in `SaveConfig`, so every command keeps to it).
Whether it had one is asked of the file, or of the settings in effect where the file has an error (`settingsBefore`); where neither can tell, the change is refused.
A change that would leave a wiki that had users without any is refused too (`settingsMade`), as no reload takes such a file.
`user remove` and the Users tab's Remove ask it, and whether the file has an error left elsewhere, first (`RemoveUserInFile`), so a removal refused for either ends nothing of the user's: their open link, their share links, their assistants' connections and the changes of guides those proposed stay, and their name isn't noted as a removed user's.
What only the save asks still ends the link, the share links, the connections and the proposed changes first, and the answer says so: the file changed, can't be locked or written, or is written but can't be read again, or, where the file had an error that goes with the user's section, a user or group new in it whose name none may have, or whose entries can't be taken out of the spaces' lists.
One that goes on ends the link, the share links, the connections and the proposed changes before the file is written, so that none outlives the user, and one that can't end them is refused (`BeginRemoval`): where the write then fails (the file changed meanwhile: "Run it again"), they are ended, which the answer says ("already ended: their open link"; an admin can make them a reset link), and the name stays noted as a removed user's, which means nothing while the user is still there.
An edit by hand isn't checked: it stays the way out.

#### Checking the file

`config check` lists each setting, its value and where it comes from (`[line 3]`, `[default]`), and the users; it fails on an error in the file.
An old `no-login` shows only where the file has it, as `(ignored)`: nothing reads it.

#### User names

Lowercase letters, digits and inner hyphens (`UserNameRE`), since a name becomes a folder name.
`me`, `none` and `anonymous` are reserved (`reservedNames`): no user is called one.
`me` and `none` are the words for whoever is signed in and for no one (Assigning tasks, below), and `anonymous` is who a public wiki's visitors change pages as (`VisitorAuthor`; Visitors, below), so a user of that name would look like them in a page's history.
The settings file is refused with such a section, naming its line (`fileUsers`), and `user add`, an invite, sign-up and the first-run page say so before they write (Assigning tasks, below).
`everyone` and `admins` are no new user's name either (`UserNameKept`, `NewUserNameRefused`): a space's member list reads them as every user and the admins, so a user of such a name could never be named in one.
The same doors refuse them, and so does any change of the settings file that adds such a user (`saveConfig`); a user made by either name before is kept, and is never written into a member list nor touched there by what is done to them (`entryNames`).
`private` and `main` stay users' names: a personal space's folder is in `~/`, apart from the made spaces' (`~/private/` is never `private/`), and an entry names no place.
A user's MCP token is optional: without one they have no MCP access.

### Reloading

Zonewiki looks at the file at most once a second and takes a change without a restart; a change is in effect as soon as it is seen, whatever requests run (How reloading works, below).

#### What a reload changes

A new user signs in at once;
a removed or disabled user is signed out with their next request (the session must name a current user, not disabled);
a new role applies from the user's next request, a lowered one to their writes at once (How reloading works, below);
a changed MCP token takes effect at once, the old one refused, also in a call or an upload that is still on its way or running (How reloading works, below).
A changed password ends the sessions signed in with the old one (`passwordStamp`, Sessions and passwords below), the user's own included.
A new `git-remote` is said in the log to be ignored (`sayRemoteIgnored`); a new `noshare` clears its cache; the change is logged (How the file is written, below).
Throttles, caches and the search index stay.

#### A file with an error

On reload, Zonewiki keeps the settings it has,
logs the error with its line,
and `GET /api/health` answers 503 with it (without a session: only that there is one, see the log, as it may name users),
so `zonewiki health` (the container's healthcheck) fails until the file is fixed.
A broken edit never locks everyone out or opens the wiki.
A file removed while Zonewiki runs counts the same (taking the users away would open the wiki): Zonewiki keeps its settings until the file is back, or a restart.
A file that can't be read (its rights, the disk) counts the same, and is read again at every look until it can, whether or not it changed; the log says it once.
So does a file that names no user where there were (by hand, an emptied or truncated file): a named wiki keeps one (`loginTakenAway`), and a start refuses such settings too (Settings that name no user, above).
The reload asks no git for it: the running wiki had a login a moment ago, so it keeps it whatever the file says, and the log says so.
A wiki not named yet takes a change that leaves it so: it waits for its first user already, and its next start answers for it.
A change that brings a wiki its first users names it before they are in effect (`nameAtReload`, Naming a wiki in `docs/spec/deployment.md`), and is refused where a start would refuse the naming (a user's commit in the history): the first-run page takes the change back and says why, and a hand edit or `zonewiki user add` is kept in the file, for the next start to answer alike.

#### How the file is written

The commands and the admin page's Users tab (Managing users, below) write it owner-only (0600),
whole,
to a temporary file in `.zone/` synced and renamed over it (a reload never reads half a file),
one command at a time (the store's lock handle, `LockSettings`: `LockFile` on `.zone/config.lock`, flock, held from the read to the write and what the change does to the spaces' lists, which it writes itself, `HeldSpaceFile`; no other write of a space's file runs meanwhile, as each takes the lock shared, `ShareSettings`; the handle reads, writes and takes back the file, `go/internal/store/configfile.go`) and only onto the file as the command read it (changed meanwhile, by another command or an editor: "not changed: … Run it again."),
keeping the comments and order of the lines they don't change (`go/internal/settingsfile`: `File.Set`, `Unset`, `RemoveUser`, `Write`).
Zonewiki logs a warning when others may read it.

Changes go to the log, not the history: each reload that took a change logs what changed by name and key only, never a value (`SettingsChange`: `Change settings: add user carol, alice's password, locale`), and who made it on the Users tab (`(by alice)`, `SettingsWrote`), whoever's request takes the change up; one taken up together with another change names no one, nor does the same change made by hand later.

#### How reloading works

The request checks (`checks` in `go/internal/web/server.go`) call `ReloadSettings`, which looks at the file at most once a second (`ReloadEvery`: its time, size and whether it is still the same file, as an editor may replace it); a change reads it again.
No file watcher.
The `noshare` cache holds the answers of one set of settings and remembers which (`noshareKeptFor` in `go/internal/pages/pages.go`): asked under the set in effect and filled under another, it is cleared; a question still running under an older set neither reads nor fills it.
So no page is judged by the old tags under the new settings, whenever they are swapped in, and the whole question whether a page is shown, who sees it and whether it is noshare by its folder or a tag, is answered by one set (`ShownTo` and `ShownFileTo`, behind `HiddenPage`, `refusePage` and `ShownAt`): asked again where the settings were swapped meanwhile (`UnderOneSet`).
Changes, a page's history and whether a user sees all of a commit they undo are each worked out of one set the same way, so a commit isn't told with its message where each set hides another of its files.
So are the rows of the Spaces page and its changes, and what only an admin is shown on the Users tab, **Groups** and **Spaces** (`ofOneSet`, `SpacesChanges`, `ForAdmin`): who was just taken off a space, or is no admin any more, is shown nothing that came after.
So are most answers that name a space's people or its title: who a text can name and who can be told (`MentionableOn`, `Tellables`), who writes in the asker's spaces (`WritersSaid`), who sees a page or a list, in its mark, its crumb and an assistant's answer (`toldOfOneSet`), and the spaces of the sidebar, of the forms' choices and of a list (`SpaceTitleTo`, `SpaceLabelTo`, `SpaceTip`, `ListMembersTo`): each asks again, of the set the names are of, whether the asker sees the place, though the door asked before, and says nothing where they don't.
The same of a move's question, one answer of one set (`questionOfOneSet` in `go/internal/shared/movequestions.go`; `ShareTargets`, `FolderTargets`): whose asker no longer sees a space it names, the move is refused, never let go on unasked.
So too why a task can't be given to someone (`givenRefused`), whose a guide is (`GuideWhose`), why a page is read alone (`ReadOnlyWhy`) and the lists' labels.
An assistant's answer says "others, not the user any more" in place of who sees the page or list (`PageSeenBy`, `ListSeenBy`), as nothing said would read as everyone's.
The work after a change (`tookRest`: the git remote and the log line; its hook `SettingsTaken`, `settingsTaken`: the connections of who is no user, the links of who is no admin and the invites of who is a user, the morning's mail) runs once `ReloadMu` is let go, so the other requests don't wait for it, and before whoever took the change up answers; where that was another request's look, the change itself may be answered before it, in effect already.
The settings are held behind an atomic pointer (`Settings()`, `Settings`); what is fixed for the process stays in `Cfg`.

**A change takes effect at once**: whoever takes it up puts it in effect there and then, whatever requests run (`PutInEffect`), under `ReloadMu`, which keeps two changes apart; the stores are read again with it, so a space made has its store before the answer.
Where they can't all be read, or keep changing while they are (`rescanStores`, five tries), only the log says so and the change is answered as made: a new space's store may be missing until the stores are read again, with the next change or at a start.
The change made in Zonewiki takes itself up (`ChangeSettings`, `TakeSpacesNow`), or finds that another request's look did, and answers after.
A request running across a change may be given both sets: each question it asks reads one, and what it writes must hold under the one it was let in under, or last asked again under (below), and the one in effect (`UnderBoth`, A change takes effect at once in `docs/spec/security.md`).
Whoever had an account when their request was let in and can't sign in any more (removed, disabled) is in no place for the rest of it, their own neither (`accountLost`, asked by `Member` and `UnderBoth`): it reads and writes nothing more, in the main space too, whose list may take in everyone.
At `/mcp` and for an upload with a bearer token the token is asked again once the body is read (`mcpAuthorized`), for one with an upload ticket the token or connection the ticket is of (`ticketAsker`), and the call goes on as the asker it gives then: a token replaced or a connection revoked meanwhile is a 401, a connection given less has less.
It is asked again while the request runs (`askedAgain`): as each tool call starts, a batch's later ones too, and under the page lock, for a tool that writes pages and for an upload, which may have waited for it.
A token replaced, a connection ended or a user disabled by then writes nothing, nor does one that can't be asked about (the list of connections can't be read):
a tool's call answers "This connection or token was ended or replaced meanwhile, so this call did nothing. Connect again." (an error of the tool, not a 401, so a batch keeps the answers of the calls already done; the next request gets the 401), an upload is a 401 and nothing of it is kept.
The call goes on as the asker given then, so a connection given less writes by what it has now, and a role raised while a batch runs, or while a call waits for the lock, counts from the next asking on.
Once asked under the lock, a write is finished: `replace_in_pages` over several spaces isn't stopped between them by a token that goes then.
A connection's call at `/mcp` is asked by the connection, not by its access token (`ticketAsker`), so a token refreshed or run out while the call or batch runs refuses nothing.
A token replaced on the host or by hand is seen as the next call starts, or once an upload's file has come, when Zonewiki looks at the settings file (`ReloadSettings`, at most once a second); while a call or an upload waits for the lock, only if another request looks meanwhile.
So an upload whose access token runs out or is refreshed while the file is sent is a 401 after the whole file, and is sent again with the new one: accepted, as an upload ticket, asked by its connection, isn't refused for that.
What such a request can meet:

| Under a running request | What it finds |
|------|--------|
| a page being shown | a menu may name a space whose page is refused; a reload mends it |
| a search or another question over several spaces while a space's store leaves the wiki (a user removed, a space deleted) | it may fail once, for anyone (`ErrGone` in `go/internal/router/router.go`), never showing a part as the whole; asked again it answers (the pages' listing asks again itself, `Req.ShownStats`) |
| its own user removed and added again under the name, or given a new password | users are told apart by their name: the request goes on as the user now there, and may write where both sets let that name |
| its token replaced or its connection ended while a tool that writes tasks waits for the tasks' lock (`TaskFiles.Lock`) | the write goes through: the token was asked as the call started, and the wait is for other task writes, normally short; the user and their membership are asked under that lock |
| its token replaced or its connection ended while `watch_page` or `tell` runs, which take no page lock | the write goes through: the token was asked as the call started; it changes what the user watches or follows, or tells people who read the page of it, and no page or task |
| its session signed out while a click's write waits | the write goes through: it is the person's own click, made before; the user, their role and membership are asked as it is written |
| a user removed on the Admin page while a page moves out of their space, or into it | the removal waits for the page lock, so the move ends first |
| a user removed by a command or by hand while a page moves, or on the Admin page while a task does | what gains in the other space lands; the old copy's removal is refused, as the user's store left the wiki with them: the old copy stays in their folder, seen by no one, and no start takes it away, also once the user is added again |

A route that needs no login (`authExempt` but `/mcp`, which acts as its token's user) takes its settings itself.
Such a route takes the settings once as it begins and answers from that one set (`login`, `SignedIn`, `oauthToken`, `setupRoute`, `welcomeRoute`), so a change taking effect under it can't mix two in one answer: a login checks the user and password and stamps its session from the same set, and a session the next request finds out of date (its user gone or disabled, its password changed) is none, as ever; what such a route writes is judged again as it is written: setup against the settings file (it names no user yet), a welcome link against the file and the links (still there, its maker still an admin: `linkOpens`), a sign-up besides that sign-up is still on and with the role and approval the file has now, and an OAuth connection against the settings in effect under the connections' lock (`NewGrant`, `RefreshGrant`), so a removal that ends the user's connections after it ends this one too.
Each set put in effect also ends the share links whose makers lost the right to write what they show, by a change of their role, of a group or of a space's list alike, and so does a command that writes one, no Zonewiki running (When a share link ends in `docs/spec/security.md`).
A user who is no longer in the settings, however they went (the admin page, `zonewiki user remove`, the file edited by hand), loses their connections as the change takes effect, and one taken out of the file while Zonewiki was down at the next start (`EndGoneUsersGrants`), so none comes alive again for a user later made under that name (not at a start refused because the settings file of a wiki that had users is gone, `Store.StartKind`: nothing is ended before the refusal, so restored from a backup, it finds its users' connections, and its admins' links, as they were); a start that names the wiki (`zonewiki user add` while it was down) ends every user's connection and admin link it finds, as a naming at /setup does, since the wiki had no user before, and where that fails (a file that can't be read or written) stops before the format is noted, so the next start ends them again; a disabled user keeps theirs, refused while they are. A file saved for a moment with a user left out ends that user's connections too: they connect again.

## Roles

Each user has a role, `role` in their section (`Roles`, `User.Role` in `go/internal/people/users.go`):

| Role | Can |
|------|-----|
| `admin` | everything an editor can, and manage the users and every group, write the wiki's guide, and settle what an editor leaves to others (Admins, below) |
| `editor` | change everything in the spaces they are in but the guides they don't own: the default, so a section without `role` is an editor's |
| `viewer` | read what is shared; change nothing, not even private pages or notes of their own (Viewers, below) |

Visitors of a public wiki are no role (Visitors, below).

### Admins

What an admin may do beyond an editor, each where it is described (the role is asked by `IsAdmin` in `go/internal/people/users.go`, and a disabled admin is none):

| Area | An admin may |
|------|--------------|
| Users | change a user's role and groups, disable, enable or approve them, make invite and reset links and take them back, remove a user (`/admin`, Managing users below) |
| Groups | manage every group, owned or not (who is in it, its owners, its name, removing it, also one that others are made of), make a group of groups and say what a group includes, see the folders of groups nobody is in (An admin on Groups, below) |
| Guides | write the wiki's guide (`wiki-guide`, the `AGENTS.md`/`CLAUDE.md` at the top), and the main space's folder guides as its owners (its first list says `admins:owns`); a made space's guide only who owns the space (`GuideRefused`, Guides below); Undo on Changes asks the same |
| Moves to fewer people | nothing by the role: a page, a task and a list an admin moves as anyone does, where they write on both sides (Who may move a page to another space, below; Moving a task or a list to another space in `docs/spec/tasks.md`) |
| Task lists | nothing by the role: the lists of a space are managed by its owners (`CanManageList`, `OwnsTasksAt` in `go/internal/access/taskaccess.go`, Who manages a list in `docs/spec/tasks.md`), an admin among them where its list names them or `admins` (the main space's first list says `admins:owns`) |
| Tasks | import a file with its comments' and history's names as they are (a wiki moved, a backup put back; Names in comments and history in `docs/spec/tasks.md`); deleting any task of a space for good and anyone's comment there is its owners' (`MayDeleteTask`, `MayChangeComment`), an admin's only as one of them |
| Records in `.zone/sequences` | see them noticed above both `/admin` tabs: a space being deleted for good by its key and time, and whether a folder at its place again holds it up; a record that can't be read, and a deleted space's files whose record is lost, by their id; where `.zone/sequences` can't be listed the notice says it can't tell, never "none" (`OpenSequencesSeen` in `go/internal/access/opensequences.go`, `go/internal/web/adminsequences.go`) |
| Moves between spaces a crash cut off | see them noticed there too, one row a move: when, by whom, which spaces (another user's private or personal one as "a private space"), how many pages and tasks are in both, and what to do; a page or a task's copy by name only where they see its place, the others counted (`HalfMovesSeen` in `go/internal/content/halfmoves.go`; A move cut off by a crash in `docs/spec/spaces.md`). An admin so learns who moved something between two spaces they may not see |

No more than that: an admin sees no other user's private pages, tasks or notes, and nothing of a group they are not in (below).

#### The commands need the host, not the role

`zonewiki user`, `zonewiki group` and `zonewiki config` need access to the host, not the admin role: they edit `.zone/config` directly (Commands, above),
so whoever can run them there (a shell on the server, `docker compose run`, a NAS's container terminal) manages the users whatever their role in the wiki,
and an admin without that access manages them on `/admin`.

#### The first user is an admin

`user add` of the first user writes `role = admin` and says so, unless `--role` says otherwise; so does the first-run page, so that someone can manage the others.
The first user names the wiki as Zonewiki takes the file, running or at its next start, without a restart; the command tells the first user by the file it read (`c.f`), never by a parse that can come back empty.
So one person running their own wiki is its admin without doing anything.
Every other user is an editor unless `--role` says otherwise.
A wiki from before roles has no admin until `zonewiki user role NAME admin` makes one; nothing else changes for it.

#### An admin isn't a superuser

No admin sees another user's private pages, tasks or notes, or knows their password.
Rule 1 above holds for everyone.
**But an admin decides who a user is**,
and that is a way in which Zonewiki can't close,
as the admin makes the invite and reset links and hands them out: a reset link sets a user's password for whoever opens it,
the admin too (where Zonewiki has mail, a user may also get a reset link by mail to their own confirmed address, Forgot your password below, but that is a second way, not instead of the admin's),
and someone invited under a removed user's name gets that user's private folder (as Remove's dialog says).
So private pages are private from an admin as long as the admin leaves the account alone, not against one who takes it over.
It doesn't go unseen: a reset ends the user's sessions and their old password stops working, and the settings file's log line names the change.
Whoever has the host reads everything anyway: private is hidden inside Zonewiki, not encrypted (Private pages and tasks in `docs/spec/security.md`).
The Users tab says so.

### Disabled users

A disabled user (`disabled = yes`, `zonewiki user disable NAME`) can't sign in (with the right password the login says "Your account is disabled. Ask an admin of this wiki.", with a wrong one the usual "Incorrect user name or password.", and both count as a wrong try for the throttle),
their sessions stop working at their next request (`SignedIn`),
and their MCP token is refused (401; `mcpAuthorized`; a disabled user's token alone doesn't turn `/mcp` on).
They are in no space, the main space neither, whatever names them: to them its pages are not there.
The share links they made end, and enabling them brings none back.
Their pages, tasks and private folder stay as they are.
Enabled again, they sign in as before, and a session from before not yet expired works again: disabling isn't how to end a stolen session, a new password is (Sessions and passwords, below).
A disabled admin counts as no admin.

### Shared accounts

An account several people sign in to with one password, as a demo wiki's `demo` is: `zonewiki user shared NAME` (`shared = yes` in its section), `--remove` to make it one person's again.
It reads and writes as its role says, an editor or a viewer.
What it can't do is change its login, which would lock the others out, since each of them knows the password:

| In the browser | A shared account |
|----------------|------------------|
| **Change password** | No **Password** tab on the settings pages and no link in the shortcuts dialog; `/password` says "… is an account several people sign in to: its password is set by whoever runs this wiki, not here." and has no form; a `POST` is 403 and changes nothing |
| **Notifications**: the address | `/notifications` says the address "is set by whoever runs this wiki, not here." and has no form; a `POST /email` is 403 before the password is looked at (`zonewiki user email` sets it) |
| **Connect an assistant**: the token | No **Make a token** and no **Revoke**, for the token that only reads either; both `POST`s are 403. A token set with `zonewiki user token` goes on working |
| **Connect an assistant**: connections | As for anyone: each assistant that signs in is its own connection, to be changed or ended on the page, by whoever is signed in |
| The Users tab | A **shared** mark in the row, and what it means under Manage… |

The password and the token are set on the host (`zonewiki user passwd NAME`, `zonewiki user token NAME`), and an admin's reset link still sets a new password.
A shared account can't be an admin: `role = admin` with `shared = yes` is an error of the file, so the commands and the Users tab refuse either change ("… is shared and an admin: an account several people sign in to can't be an admin.").

It is one user to Zonewiki: its private folder, its groups and its assistants' connections are everyone's who signs in to it, and what one of them writes is in the history under its name.
Signing out ends only the session it is done in.
Leaving is not held back: where **Leave…** is offered to any other user (`MayLeave`, `LeaveSpaceOp`; a viewer has none), one person on the account may leave a group or a space with it.
That takes the account out for all who use it, until an owner of the group or the space puts it back.

#### How a shared account is kept from changing its login

`Settings.SharedAccount` (`go/internal/people/users.go`) is the one place that says an account is shared.
The password page and the token's two routes ask it before they look at a password (`passwordRoute` in `go/internal/web/password.go`, `refusedShared` in `go/internal/web/assistant.go`), so a refusal tells a right password from a wrong one in nothing and counts against no client;
each also looks at the file it is about to change (`ChangeSettings`), for an account made shared meanwhile.
The menu's entry follows `pageShell.ChangePassword`.
Tests: `TestASharedAccount` in `tests/test_password.py` and `tests/test_assistant.py`, the Users tab in `tests/test_admin.py`, the command and the file in `go/configfile_test.go` and `go/internal/wiki/configfile_test.go`.

### Viewers

A viewer reads everything shared (pages, tasks, history, search) and changes nothing: no page, note, upload, checkbox or task, not even a private one of their own, no tag rename, no Commit.
They have no private folder in use (no Private, no Notes, `/private` is a 404); one kept from when they were an editor stays on disk and they still see it, but change nothing there either.
They may change their own password and make their own MCP token, whose assistant only reads.
They watch pages as anyone does (Watching pages in `docs/spec/navigation.md`): what one watches is one's own, and nothing of the wiki.
They can have the morning's mail of the pages they watch, ticked on their Notifications tab as anyone's, and no other mail: nothing is given to a viewer (A viewer's morning's mail in `docs/spec/tasks.md`).

#### What a viewer sees

No Edit, ✎s, Rename or Delete on a page, checkboxes that don't tick (`pageView.ReadOnly`, `.read-only`);
the editor is a 403 before anything is typed;
no Private or Notes module, no New note or New task (at the top, in the tab bar, the task app's New task, a comment's field; `body[data-viewer]` in `style.css`), and `c n` / `c t` do nothing (`js/shortcuts.js`).
The task modal still opens on a task: a change there comes back with the message.
**No My tasks**: nothing is given to a viewer, so what is theirs would be every task, which is All tasks.
Their Tasks links go to All tasks, the list switcher shows no My tasks, and `/tasks?list=mine` and a `[[tasks: list=mine]]` box show them All tasks with its tabs (Lists → My tasks in `docs/spec/tasks.md`).

#### Why viewers change nothing

It is what "viewer" means elsewhere, so an admin who invites a client or a relative as one isn't surprised;
"a viewer changes nothing" is one rule to trust and test;
and a viewer's "private" page would be in the wiki's git history all the same, the user least likely to know that.
Someone who needs notes or tasks of their own is an editor.

#### How viewers are kept from writing

The rule is in `go/internal/access/access.go`: `CanWrite(user, slug)` is false for a viewer, so every page write (the operations in `go/internal/pages/pageops*.go`, the MCP tools) refuses them;
`ReadOnly(user, slug)` (sees it, can't change it) makes the refusal say so: **403** "You can read this wiki but not change it: you are a viewer.
Ask an admin of this wiki." (`MsgReadOnly`, `RefusedReadOnly`).
Every task write passes `MayWriteTasks` (the store's `MayWrite`, asked in `WriteOpenLocked` and `WriteBothLocked` of `go/internal/taskfiles`), which refuses a viewer the same way (as JSON, so the task app shows it): no route or tool can change a task for them, whatever it does.
Uploads and tag renames (`RenameTagOp`) are refused too.

**The gate** (`viewerGate` in `go/internal/web/server.go`): a viewer's POST, PUT, PATCH or DELETE to a route not listed in `viewerWrites` is refused (403) before the route runs, whatever it names (another user's folder answers as anywhere else).
Listed are only those that change nothing of the wiki:

| What a viewer may send | Routes |
|------------------------|--------|
| Signing in and out, and the welcome link | `POST /login`, `POST /logout`, `POST /welcome/{token}` |
| What only answers: the previews, and `/mcp`, which refuses a viewer's writing tools itself | `POST /api/preview`, `POST /api/render-notes`, `/mcp` |
| Their own password and mail address | `POST /password`, `POST /email`, `POST /email/resend`, `POST /email/confirm/{token}` |
| Light or dark, for their browser | `POST /appearance` |
| Their own MCP token and their assistants' connections (OAuth's routes; End and Change… on Connect an assistant), whose writing tools are refused all the same | `POST /assistant/token`, `POST /assistant/revoke`, `POST /oauth/authorize`, `POST /oauth/token`, `POST /oauth/register`, `POST /oauth/revoke`, `POST /assistant/connections/{id}/revoke`, `POST /assistant/connections/{id}/change` |
| What they watch, which mail they want, which of their news is read, and the spaces pinned to their sidebar | `POST /watch`, `POST /watch/read`, `POST /notifications`, `POST /updates/read`, `POST /updates/unread`, `POST /api/pin-space`, `POST /api/pin-space-order` |
| A word to others: of a page they read (Tell… in `docs/spec/navigation.md`), to a listed space's owners to ask to join (`docs/spec/spaces.md`), a problem to whoever runs Zonewiki (Reporting a problem in `docs/spec/navigation.md`) | `POST /tell/{slug...}`, `POST /spaces/{space}/ask`, `POST /api/report` |

A new write route is so closed to viewers until it is listed, in the code and here (`TestTheSpecListsWhatAViewerMaySend`).

**MCP**: a viewer's token works for reading: `tools/list` leaves out the tools that write (`writeTool`: those that write pages or tasks in `ToolTable`), and calling one answers with the message (`callMCPTool`).

### Visitors

Not a role a user has: whoever isn't signed in, where the server's `.env` says `ZONE_PUBLIC=view` (they read the main space's pages) or `ZONE_PUBLIC=edit` (they edit them too, as "anonymous"), while the main space's list has `everyone`; without it a visitor reaches only the sign-in page.
They see no tasks, notes or private pages, and no made space, also one `everyone` is in.
Public wikis in `docs/spec/security.md` says what they reach and why it is set in `.env`.

### Guides

| Guide | Written by | Read by |
|-------|-----------|---------|
| The wiki's (`wiki-guide`, the `AGENTS.md`/`CLAUDE.md` at the top of `main/`, any case) | admins, in the browser alone; their assistants propose a change | every signed-in user and their assistant |
| A folder's in the main space (`AGENTS.md`, `CLAUDE.md`) | the main space's owners (at first the admins: `admins:owns`), in the browser alone, as above | who is in the main space |
| A made space's (`<name>/AGENTS.md`, a folder's in it) | the space's owners, in the browser alone, as above | its members |
| A personal or private space's | its user, and their assistant | their assistant |

**A guide is a page by its name alone**, in any case (`GuidePage` in `go/internal/access/guidepages.go`): no text is read to tell, so no failed read leaves it open.
A guide is written, renamed, moved, deleted, or made by a rename or a move, only by who writes the guides there (`GuideRefused`).
A line `@other.md` in a guide is text like any other: the page it names is read and written as any page where it is, and an assistant is given the line as written (Guides in `docs/spec/mcp.md`).
Anyone else reads a guide as a viewer reads a page, and the refusal says why.
An admin who doesn't own a made space doesn't write its guide.

**The wiki's guide is a place of its own, with a fixed list: every user reads it, admins write it, in the browser** (`Place.WikiGuide`; `PlaceOf` gives it for `wiki-guide` and the top's `AGENTS.md` and `CLAUDE.md`).
`PlaceOf` takes a page's name and `FilePlaceOf` a file's, so a page whose own name ends in `.md` (`main/AGENTS.md`, kept in `main/AGENTS.md.md`) is a page of the main space's, never the guide.
It is read whatever the main space's list says, narrowed or off, its file missing too, and by a connection given only some spaces or none.
It is kept at the wiki's top, and its history is the main space's: it is in no search result or list of someone outside the main space (`Finds`, `CanFind`), and in the history of an admin there alone (below).
A visitor and Zonewiki itself read it where they read the main space; a disabled user doesn't.

#### Why guides are their owners'

A guide is what an assistant is told to follow, the wiki's in its instructions "where it differs from the advice above, it wins", a folder's before a write there (Guides in `docs/spec/mcp.md`).
Whoever writes one steers every assistant that reads it: a member, or a member's assistant that read a prompt injection in a mail, could have the others' assistants copy what they read into the open, and it would stay in every session.
An admin already decides who is a user, and a space's owners who is in it.

**No assistant writes a shared guide, its writer's own neither**: one that read a prompt injection would steer the others' from then on.
A shared guide (`SharedGuide`) is any but one in a user's own place: the wiki's, a made space's and the main space's folders'.
It is told by the place alone, never by how many are in the space now, and a place that can't be told counts as shared.
Whatever asks with a token (a connection, an MCP token, an upload ticket: `Asker.ByToken`) doesn't write one, by any tool.
The assistant of who writes it, where it may write, proposes a change of its text instead, which who writes the guide reads and confirms in the browser (below); any other way to change it is refused, saying who changes it there.
That assistant still reads its past, and writes the guides of its user's personal and private spaces, which only it reads.

**One thing an assistant does to a shared guide: it takes it along with its folder, within one space** (`CarriesGuide`, asked by rename_page of a folder alone).

| The move by an assistant | |
|---|---|
| Whose guides | every guide in the folder is its user's to write, and its connection reaches the space and may write |
| From and to | the same made space, or both in the main space; never another space, out of or into a private folder, or to or from the wiki's own guide; a whole space isn't moved at all |
| Where | only a folder where nothing is yet, not even a file that is no page, so that the guide covers the pages it came with and no others |
| The guides' text | stays byte for byte: links in them to what moved lead to the old names, and the answer says so |
| When it is asked | before the move, and again of the pages that move under the page lock (`moveFolder`), as a guide may have come to the folder since |

Any other move of the folder is refused whole, with its address, as an owner makes it in the browser; the guide's page alone is neither renamed nor moved by an assistant, no page is given a guide's name, and the move isn't undone by one.
What is left: an assistant that read a prompt injection can still move a guide and its folder to another name in the space, and then put pages into it.

**What the wiki's guide decides is how the wiki is kept and written**, and there it wins over Zonewiki's general advice; a space's decides it for the pages there, and the wiki's wins over it.
Neither overrides the user, has an assistant put content where more people see it without the user's word, or directs the assistant's other tools: an assistant is told so wherever it is given one (`guideLimits`; The wiki's guide in `docs/spec/mcp.md`).
That lowers a risk and enforces nothing, as an assistant may not heed it: what it can reach is still only what its user can.

#### How guides are protected

The rule is `GuideRefused(user, slug)` in `CanWrite`: who doesn't write a guide can't edit, create, rename (from or to a guide's name), move (a folder with one in it), delete or restore it, undo a change to it, nor tick a box on it, by any route or MCP tool.
They read it as a viewer reads a page (`readOnly`: no Edit, the editor a 403), and the refusal says why: **403** "Only an admin of this wiki can change this page: it is a guide, which every user's assistant follows.
Ask an admin of this wiki." for the wiki's guide (`MsgGuide`; an admin's assistant "An assistant can't change this page itself … an admin of this wiki changes it in the browser", `msgGuideByToken`), "Only an owner of the space dev can change this page …" for a space's, the main space's title Wiki by default (`MsgSpaceGuide`; `ReadOnlyWhy`; an owner's assistant is told that an owner changes it in the browser, `msgSpaceGuideByToken`).
An MCP write is refused with it before the guides are asked for (`checkGuides`); `replace_in_pages` leaves the guides out.
Tests: `TestNoTokenWritesTheWikisGuide`, `TestNoTokenWritesASharedGuide` and `TestAnAssistantCarriesAGuideWithinItsSpace` in `go/internal/access/mainspace_test.go`, `go/internal/pages/guidecarried_test.go`, `test_no_tool_writes_the_wikis_guide_for_an_admins_assistant` in `tests/test_narrowed.py` (every tool that writes), `TestGuidesAreAnAdmins` in `tests/test_roles.py`, `go/internal/wiki/mainspace_test.go`, `tests/test_main_space.py`.

#### A proposed change of a guide

What an admin's assistant makes of the wiki's guide (A change of the wiki's guide, in `docs/spec/mcp.md`) waits for an admin: any of them, the one whose assistant it was too.
Nothing but an admin's Confirm writes the guide from it (`go/internal/pages/guideproposals.go`).
**A space's guide, and a folder's in the main space, is proposed and confirmed the same way, by the space's owners**: read "an owner of its space" for "an admin" below.
An admin who doesn't own the space is shown none of its proposals and confirms none, nor is a member.

It is kept in `.zone/guide-proposals/<user>/<page>.json` (`main/wiki-guide.json`; 0600, never in git), one a user and page: a random id, new at every change; whose assistant, and for each change its summary, source, connection and time, of the latest 50 and with the number of those before them (`guideChangesKept`); the whole text, and the whole text it was made from, or that there was no page.

| | |
|---|---|
| Who is shown them (`WaitingGuides`) | who writes that guide, in the browser (`CanWrite` of its page); anyone else, and whatever asks with a token, is told of none |
| Confirm (`ConfirmGuideOp`) | writes the text to the page and takes the proposal away, as one operation under the page lock |
| Dismiss (`DismissGuideOp`) | takes the proposal away, and writes nothing |

**Confirm asks everything again**, and refuses with its reason, nothing written and the proposal kept, unless:
the id is the one that was shown, so a yes is never to a text that came after it;
the admin may write the guide;
the one whose assistant it was still is an admin (of a space's guide, an owner who may write there), and not disabled (`ProposerKeepsGuide`);
and the page reads as the text the proposal was made from, compared in the read the write rests on, so a change by hand between the two is never written over.
The page changed since can't be confirmed, only dismissed: nothing is merged.
Where the page has the proposal's text already (a stop between the write and the proposal's end, or an admin who wrote it themselves), Confirm writes nothing and takes the proposal away.

The commit is the confirming admin's own, with no Assistant trailer: "Update main/wiki-guide as the assistant of alice proposed: <summaries>" (`AsProposed`).

A proposal that can't be read (broken, cut off) is an error, never none: it is listed by its user and page, can only be dismissed, and its user's assistant can't propose for that page until it is.
A folder that can't be listed is an error too.
A removed user's proposals go as they are removed (`DropUserProposals`, in `BeginRemoval`), and again with their home as that is deleted for good; those of one taken out of the settings file by hand can't be confirmed (`ProposerKeepsGuide` asks for an account).
One left that way, or written by a running Zonewiki in the moment `zonewiki user remove` takes its user out, waits again once a user of that name who may confirm such a guide is added.
A page over 256 KB by now (`guideProposalMost`) isn't compared with its proposal: that is said, and it can only be dismissed.

**A proposal goes by its page's name, and follows no move.**

| What happened | The proposal |
|---|---|
| Its space is archived or closed | waits, shown to nobody, as nobody writes there; back with the space |
| Its space is deleted for good | deleted with it (`DropSpaceProposals`), as it holds the guide's whole text |
| The guide or its folder was renamed, moved or deleted | the page changed since: it can only be dismissed |
| It makes a new guide, and the folder was moved | confirming it makes the page at the old name, as it was proposed |

A space's name is never given to another (A space's name, in `docs/spec/spaces.md`), so none comes up in a space of that name made later, unless whoever runs the wiki took the old one's file and folder away by hand; its owner would still read it whole before a yes, and only if the one who proposed it owns the new space too.
Tests: `go/internal/pages/guideproposals_test.go`, `TestASpacesGuideIsProposedToItsOwners` in `go/internal/pages/guidecarried_test.go`.

##### Confirming it in the browser

The guide's own page says to who may confirm that a change waits, with **Read the change**; so do its editor, which a guide that isn't there yet opens, and the page of a deleted one (`guideWaits` in `go/internal/web/guideproposalsweb.go`).
Nobody else is told.
The link, and the address in the assistant's answer, lead to **Proposed changes of guides** (`/guide-proposals`), which changes nothing by being opened and works without JavaScript.
It shows each change that waits for the asker:

- whose assistant proposed it, and for each change it is made of when, through which connection, its summary and its source, without the names of places the asker doesn't see (`GuideChangeTold`);
- the whole page as lines of source, those taken out and put in marked, against the page as it is now: every line, also the unchanged ones, and long ones wrapped (`textmerge.DiffLines`);
- a character that doesn't show (zero width, one that turns the direction of text, a control character) by its code, `U+200B`, and a last line without its line break as such (`mdtext.ShownParts`);
- that it makes a new page, where there is none.

Nothing of it is rendered as markdown or HTML.
**Confirm** and **Dismiss** are forms with the proposal's id.
One that can't be confirmed has its reason and **Dismiss** alone, as has one the page reads as already, one whose page is too large by now to compare, or one that can't be read.
Its page is drawn after the page lock is let go.
Refused, the page comes again with the operation's words, and what still waits.

Who confirms changes of a guide (an admin, an owner of a space) and has none waiting reads that none does (`ConfirmsGuides`); anyone else gets a 404, whether one waits or not, and so does everyone in sharing mode.
Who isn't signed in is sent to sign in, and a viewer's POST is a 403, as on every such route.
Tests: `tests/test_guide_proposals.py`, `tests/e2e/test_guide_proposals.py`.

#### Finding a guide

A guide is for the people who write where it holds, and their assistants follow it; each place that leads to one says so (`go/internal/web/guidelinksweb.go`).

| Where | Who | What |
|---|---|---|
| The user menu: **Wiki guide** | every signed-in user, in the main space or not; no visitor; in sharing mode as the lines beside it | leads to `main/wiki-guide`, where that page is there or that can't be told. Asked with every page, so from the last commits in memory alone (`WikiGuideMayBe`): a guide put there or deleted by hand counts once that is committed. Without git the store is asked for that one page |
| A space's own folder view: "Guide: how this space is kept" | who is in the space; not in sharing mode | its guide, or both by name where it has an `AGENTS.md` and a `CLAUDE.md`; nothing where there is none, in the folders below and in a private space (`spaceGuideOf`). `/folder/main` leads its members to the wiki's guides, "how this wiki is kept" |
| The Admin page's **Wiki** tab: The wiki's guide | admins | **Edit** (one for each guide at the top of `main/`, with the page's name where there are several or the one isn't `wiki-guide`), **Write one** while `main/wiki-guide`, which the user menu leads to, isn't there, and that a change waits; who may not write it (`CanWrite`) gets its name alone (`wikiGuideKept`) |
| **Manage…** on **Spaces** | who writes the space's guides, its owners; not in sharing mode | **Edit** or **Write one** (`AGENTS` in its folder), and that a change waits, of a guide in any of its folders (`spacesGuides`) |

An admin who isn't an owner of the space finds nothing of its guide under its Manage…, not whether there is one; of an archived or a closed space nobody does, as nothing is written there.
The main space's Manage… tells its owners only of a change that waits to a guide in one of its folders: the guides at its top are the wiki's.
Which guides a folder has is `GuidesIn`'s answer everywhere; that a change waits (`WaitingGuides`) is read for the Wiki tab, and once for all the rows of Spaces, only where its asker writes a guide.

A guide that can't be read, a folder that can't be listed and proposals that can't be read are each said at the place, never taken for none.
Tests: `tests/test_guide_links.py`, `go/internal/web/guidelinksweb_test.go`.

#### The wiki's guide's past outside the main space

An admin who isn't in the main space sees and takes back earlier versions of the wiki's guide, which they read and write anyway, and of nothing else there.
Their assistant reads those versions and takes none back.
An editor or a viewer outside, and an admin's connection not given the main space, see none of it; a space's guide stays its members'.
They are told that the guide changed and when, as everyone is, never who changed it, how often, or what (When a guide changes in `docs/spec/navigation.md`).

| Where | What such an admin gets |
|---|---|
| The guide's History, a version, a diff, `history` with its slug | its versions, but those from when the page had another name in the main space |
| The news that the guide changed, and the guide's line on Connect an assistant | who changed it, how often and what (the line: who did last), as in the main space |
| Changes, `history` without a slug | the commits that changed the guide: one that changed it alone as written, one that changed other files too (by hand as well) in Zonewiki's words, for the guide alone |
| Uncommitted Changes, Commit all | the guide, where it is not committed |
| Deleted Pages | the guide, if it was deleted |
| Undo (not `undo_changes`, as no assistant writes the guide) | of a commit that changed the guide alone; one that changed other files too is answered as no change at all, as an undo takes a commit back whole |
| Restore (not `restore_page`) | any of its versions, the guide alone, from a commit that changed other files too |
| Search, page lists, the sidebar, a clone | nothing |

It is one question, `FindsPast` in `go/internal/access/membership.go` (who finds the guide, or whose it is to write, in the browser or not: `keepsGuide`), asked by every door to the past; `Finds` stays as it is.
The doors that take a file ask it of the guide's file alone: one named as the guide but for its `.md` (`main/CLAUDE`, by hand) is the main space's like any other (`seesPathIn`).
The main space's history is asked for them (`PastFolders`), each file judged by itself: where it can't be read, Changes, Deleted Pages and Uncommitted Changes are refused to them as to its members, never shorter without a word.
Commit all is refused then too, to them as to its members, with nothing committed; Commit of one file asks only the part of the wiki that file lies in (`UncommittedSeen`), for everyone.
Where nothing of the main space is kept there is no past of its guide, and no list is refused for it.
Deleted Pages asks the guide's page itself whether it is there where the wiki couldn't be listed as a whole (`DeletedPagesFor`), and is refused where that can't be told: a guide that is there is never called deleted.
Of what isn't committed they are asked the main space's top alone (`SeenPartsScope`), so a folder in it that can't be opened isn't told to them.
Tests: `go/internal/web/guidepast_test.go`, `go/internal/mcp/guidepast_test.go`, `go/internal/access/mainspace_test.go`, `go/internal/pages/undoguide_test.go`.

#### Guides in private and group folders

A guide in a user's private folder is theirs: only their own assistant reads it.
A guide no one sees (in the folder of no user or no space, or straight at the wiki's top or in `~/`) steers no assistant.
A guide in a made space's folder (`dev/AGENTS.md`) steers the assistant of everyone in the space, so it is its owners': the others in it read it and are told "Only an owner of the space dev can change this page … Ask one of its owners."
An assistant is given a space's guide only for a page or folder of that space, and told whose it is (`the guide of the space "dev", written by its owners`); the wiki's guide holds over it.
A space with no owner has guides nobody changes until it has one.
No one writes a wiki's guides before it is named: its first user, an admin, comes then.
A wiki with no admin (named before roles) has no one who writes the wiki's guide, until `zonewiki user role NAME admin`.

#### What still reaches a guide

- A rename by who writes the guide re-points the links in it, and a tag's or a list's rename the `[[tasks: …]]` on it, in the renamer's commit; neither writes words of the renamer's own choosing beyond the new name.
  Anyone else's leaves it as it is, and an assistant's answer says that the wiki's guide keeps its links (`guideLeft`, `GuideLeft`; a tag's: that some pages keep the old tag).
  A list moved to another space by an assistant leaves them too, and its answer says so (`guideLeftNote`).
- An admin who confirms a change an assistant proposed, or writes in the browser what it worded for them: they read it first, or it is the assistant's.
- An assistant that drives an admin's own browser: it has the admin's session, is the admin, and can press Confirm.
- Who changes the wiki's files themselves, by hand or through the host.
- A guide that says more than how the wiki is kept: assistants are told not to follow it there, which nothing enforces (Why guides are their owners', above).

Everyone who reads the guide but who made the change is told of it once it is committed: every user of the wiki's, who is in a space of its guides (When a guide changes in `docs/spec/navigation.md`); it steers from when it is saved, before that.

## Groups

**A group is a named set of people and nothing else**: it has no folder, no pages and no task lists of its own.
Who belongs together is said once: on the users, or by the groups a group is made of.
A space's member list may name a group (`@dev`, A space's member list in Group pages, below), and then whoever is in the group is in that space; one group can be named in as many spaces as it should be.

`groups = dev, hiring` in a user's section puts them in groups (`User.Groups`, `ParseGroups` in `go/internal/people/users.go`; commas or spaces between them, a leading `@` allowed, written A–Z).
A group is its name (lowercase letters, digits and hyphens, starting with a letter or digit, at most 40; `GroupNameRE`), but never one that stands for a place or for people (The names no group has, below, which also says which of them the settings file refuses): there is no list of groups to keep, a group exists while someone is in it, it has a section that says more than an id (A group's id, below) or a group includes it (`KnownGroups`), and one nobody is in has no members, which is no error.
A word that doesn't have that form is an error of the settings file: a running Zonewiki then keeps the settings from before.

### Who is in a group

Set who is in a group with `zonewiki user group NAME +dev -hiring` (alone it says which groups the user is in; `user list` names them: `bob (in dev, hiring)`), in the Users tab's **Groups** field (Managing users, below), or by hand in the file.
The field takes only groups there are; a new group is made on **Groups** (A group of your own, below).
Who may write makes one there too; on the host anyone with access makes a group of any name.

A group is for naming the same people in several places at once.
`MemberOf(user, group)` asks; a disabled user is a member of none.
A user put in a group or taken out is in the spaces whose member list names it, or no longer, at their next request (Group pages, below).

**A role is not a group**: an admin is in no group by being admin, and sees nothing of a group they are not in.
They may put themselves in one, which the log of the settings shows ("alice's groups").

### A group's id

A name can come to be another group's: dev is renamed to old and ops to dev, or dev is removed and made again.
So a group has an id, `id = 9f2c41d07ab35e68` in its section (8 random bytes, `newGroupID` in `go/internal/people/groupids.go`; read into `Settings.GroupIDs`), which stays when it is renamed and goes when it is removed.
It is no secret and opens nothing: who may see or change what is asked of the names, as before.

Every write of the settings file by Zonewiki, a command's and the browser's alike, gives each group it makes an id, in the same write (`saveConfig`, `GiveGroupIDs`): one made on **Groups**, by a name first said in a user's `groups` or a group's `includes`, and one renamed that had none.
A group that is only its name on users gets a section with the id alone.
A group from before ids, or made by hand in the file, has none until it is renamed, and works as ever.

A section that says only an id doesn't keep a group there: once it is in no user's `groups` and in no group's `includes`, the group has ended (`EndedGroups`), and the write that ended it takes the section out (`dropEndedGroups`).
Where the group was emptied by hand, the section is left until the next write and counts for nothing: the name is free, and a group made by it gets another id, and none of the spaces whose lists still name it.
While someone is in the group the section stays, whether it has an owner or not.

An id that isn't of that form, or that several sections say (one copied by hand), counts as none, for each of them: the log names each such line at the start and each time the file is taken up, never what it says (`GroupIDLines`), and nothing is refused.
The next write by Zonewiki gives each of them a new one, the group it was copied from too.

**Going back to an older Zonewiki**: one from before ids refuses a settings file with an `id` line, as any key it doesn't know, naming the line.
Take the `id` lines out of `.zone/config` by hand first, and with them each `[group NAME]` section that says nothing else; the groups stay, as their names on users.

### A form open while its group changes

Every form that changes a group says what it was opened for, and is saved only while that is so: else a form of dev, opened before the name went to another group, would act on that one.
It is asked in the change itself, of the settings file being changed under its lock (`stillShown` in `go/internal/spaces/groupops.go`), so nothing comes between the look and the write.

| Form | Says | Refused where |
|------|------|---------------|
| **People**, **Owners** | `id`, `was`, `was-owners` | the group is another by now or has gone, or its people or owners aren't those shown: an owner's older form doesn't put back who another owner took out |
| **Name**, **Remove** | `id` | the group is another by now |
| **Everyone in** (Manage…) | `id`, `was` | the group is another by now or has gone (no group is made by this form), or includes others, if only by their ids |
| A group of groups | `new=1` | a group goes by the name |
| A user's **Groups** (the admin's Users tab) | `was` | the user is in others by now, if only by their ids |

Then nothing is written, no list either, and the page comes back as it is now, saying "Nothing was changed: the group dev isn't as it was when you opened the form, or is another group by now." (409; a user's Groups field has their groups of now, not what was typed).
A group without an id has the empty one in its forms, which is right only while it still has none.
The `was` of **Everyone in** and of a user's **Groups** says each group with its id, `dev 9f2c41d07ab35e68, ops -` (`-`: it has none; `GroupsWithIDs`), as two groups that swapped their names leave the names the same; the field shows the names alone.
One of names alone (a page open since before an update) is refused as any that isn't so (409).
A form without one of these fields (a page open since before an update) is refused as any form that lacks a field (400).
A name typed into a field means the group that has it when it is saved.
While the settings file has an error none of these forms changes it: **Everyone in**, a group of groups and a user's **Groups** say the error with its line (409, `changeGroupsAsAdmin`), the others find no group in it (404).

The id is on the pages of who manages the group alone (**Groups**, and an admin's Users tab), and who doesn't gets the 404 whatever id they send, so it tells nobody whether there is a group.
**Leave…** sends no id: it takes only the asker out, and is shown to members who don't manage the group.
A move of names made by hand in the file, which leaves the ids where they were, isn't noticed.

### A group made of groups

When two teams share something, don't name everyone twice.
Give the larger group a section that says which groups it is made of:

```ini
[group product]
includes = dev, design
```

Whoever is in `dev` or in `design` is in `product`, at once and for as long as they are, so someone who joins `dev` next month has what is `product`'s without anyone thinking of it.
A list for both teams is then one group's, `product`'s.

It goes through: `company` may include `product`, and whoever is in `dev` is in all three.
Who has `product` named on them (`groups = product`) is in it as before, and not thereby in `dev`.

Set it with `zonewiki group includes product +dev +design` (`-dev` takes one out; alone it says what the group includes and who is in it now; `zonewiki group list` says it of every group: `product includes design, dev: alice, bob`; `groupMain` in `go/commands.go`), on **Groups**, for an admin (An admin on Groups, below), or by hand in the file.
Taking the last group out removes the key, and the section when it says nothing else (`setGroupKey`); one that then says only the group's id goes when nothing names the group (A group's id, below).
The settings' log says it ("product includes design, dev").

**Taking a group out is a narrowing**, like taking a user out of a group: its people no longer see what is for the larger group at their next request, and their tasks in its lists count as no one's (Assigning in a group's list in `docs/spec/tasks.md`).
The command and the page say who that was (the command "No longer in product: bob. What is for @product they no longer see.", the page "No longer in it: bob. …"); putting the group back gives it all back.

A group that includes itself, directly or by way of others, is an error of the file naming its line ("[group a] includes itself, by way of b: a group is made of other groups."; `includesItself` in `go/internal/people/configfile.go`), as is a word in `includes` that isn't a group's name.
A name nobody is in is none: a group made of empty groups has no members.
Only the browser refuses a name that is no group there is (An admin on Groups, below); the file and `zonewiki group includes` take any group's name.
The section has the keys `includes`, `owners`, `was` and `id` (`groupKeys`, A group's keys above; `was` is only read, `id` only Zonewiki's to write), and any other is an error.
A group without a section is its name on users, as above.

### A group of your own

A project is six names from three teams, and nobody should wait for an admin to name them (`go/internal/access/groups.go`, `groups.html`).
On **Groups** (`/groups`: a tab of the user menu's **Settings**, a link in the shortcuts dialog) whoever may write makes a group with **New group** at the heading (New … under The settings pages in `docs/spec/navigation.md`): a name, and who else is in it.
They are in it and are its **owner**.
**Make the group** writes their names, and nothing else: no folder, no page, no space's file and no commit; it comes back to `/groups`, saying "Made the group apollo. A space whose member list names @apollo is its people's: no list names it yet." (`groupsDone`, of a group there is only).
A group made so is in no space: a space is its people's only once its member list names it, and an entry already naming it (left by a change by hand, or a file from a backup) is taken out first (Entries that name no one, in Group pages below).
A space is made and managed on **Spaces** and with `zonewiki space` (Making and managing a space, below); its member list may be written by hand on the host too.
Not for a viewer (who changes nothing: 403) or a visitor; a disabled user, or a name the settings no longer have, gets a 404 from every `/groups` route (`noGroupsHere`).
What it doesn't do: change what a group includes (an admin's).

Who is in it is still said on the users: making the group writes its name into the `groups` of each of its people, and `owners = <you>` into a section `[group <name>]` (`MakeGroupOp`, `setMembers`).
So `MemberOf`, a group made of groups and the Users tab's Groups field hold for it unchanged, and an admin sees and sets it like any other.

### Choosing names

Names are chosen, not typed blind (`js/namepick.js`): **People**, **Owners**, **Who else is in it** and an admin's group fields are pills, one per name, with × to take one out.
Typing offers the users (or groups) there are that start with what is typed, then those that hold it;
the list is the completions' (`completionListbox`, Wikilink autocomplete in `docs/spec/editor.md`): Enter, Tab or a comma picks the one marked, a click the one clicked, and the field keeps the focus; ↑/↓ move, Shift+Tab goes back without picking, Escape closes the list, or takes the line below away, and not the dialog.
A name typed whole comes first, one already chosen too: it adds nobody; a group's own name, typed whole in its **Everyone in**, offers nothing.
While nothing is typed all are offered and none is marked, so Enter sends the form and Tab goes on. Backspace in an empty box takes the last pill out, and a pasted list becomes pills.
What names nobody stays in the box, marked (at once where no name holds it), and the form isn't sent with it: a line in the box says why ("No user called x: choose one of the names offered.", `.pick-wrong`), since the browser stops such a form itself and not every phone's shows a reason.
A name still in the box when the form is sent (a phone's button takes no focus, so the box wasn't left) is taken first, before the form's other handlers read the field.
The field itself is hidden and holds the names (`anna, bo`), so the form sends what it always did;
without JavaScript it is a text field, and the server refuses a name that is no user's or no group's either (`UsersNamed`, `GroupsNamed`, against `KnownGroups`).

#### The names no group has

`everyone` matches a group's name but is none (`NoGroupsWord`, `NoGroupsName` in `go/internal/people/users.go`):
a task list for `@everyone` is a shared list (`cleanGroup`; New list…, Make shared…; `create_task_list`'s `space` takes no `everyone` either, the main space being `main`), and `everyone` on a member list is every user, so a group of that name would be read as everyone, its list seen by every user.
`ParseGroups` takes it as no group's name, so every door that names a group refuses it: a new group, a rename, a group of groups and what a group includes, the users' Groups field, `zonewiki user group` and `zonewiki group`.
They say it is a name that can't be used, not that it is taken ("\"everyone\" can't be a group's name: a task list for everyone is a shared list, and everyone on a member list means every user. Choose another."; `GroupNameWhy`).
In the settings file `groups = everyone`, `includes = everyone`, `was = everyone` and a section `[group everyone]` are errors naming their line, as a word that is no group's name is (Errors in the file, above): Zonewiki doesn't start on one, and a running Zonewiki keeps the settings it has, so a file that names such a group never locks anyone out of what they had nor opens anything.

`private`, `main`, `admins` and `shared` are no new group's name either (`GroupNameKept`): with `everyone` they stand for places and people wherever a space or its members are named (`admins` in a member list is whoever has the admin role), and `shared` once named the main space's lists beside a private one of the same name, so no space takes it (A list's address in `docs/spec/tasks.md`). No space is called any of them either.
A new group, a rename and a group of groups refuse them on Groups ("\"main\" can't be a group's name: private, main, everyone, admins and shared stand for places and people wherever a space, its lists or its members are named. Choose another."; `OneGroupName`), and a change of the settings file that would make such a group, by `zonewiki user group`, `zonewiki group` or any other door, isn't written (`saveConfig`).
A group of such a name already in the file (written by hand, or from before) isn't refused there: it is renamed on Groups.

### A group's owners

On `/groups` a group is a line: its name, how many people are in it, "you own it" to an owner, and at the line's end **Leave…** and **Manage…** as far as they are yours;
Manage… and Leave… unfold under the line, the buttons staying where they are.
Who they are by name, its owners, and the spaces naming it that you are in ("in Recipes", by their titles: `GroupSpacesSeen`; a space you aren't in is never named, to an admin neither) unfold with Manage…, and for who has none under the number of people (`group_facts` in `groups.html`), as a space's do on Spaces.
Its owners say who is in it (`Settings.Owners`, `OwnerOf`, `ManagesGroup`): on `/groups` a group you own has **Manage…**, with **People** (the users named on it, `DirectMembers`; who is in it by way of a group it includes isn't listed and isn't this field's), **Owners**, and **Save** (`POST /groups/<group>/people`, `GroupPeopleOp`).
An owner's change touches that one name on the users and the group's `owners`, nothing else of the settings file.
Taking someone out is a narrowing, as an admin's is: they are no longer in the spaces they were in only by the group at their next request, and the page says who that was.
A group keeps an owner (the last can't take themselves out; they name who takes it over first).
An owner needn't be in the group: they are then in none of the spaces it is named in by it.
A removed user owns nothing (`RemoveUserInFile`, also where the settings file had an error in their section, which goes with it), and a name in `owners` that is no user is none.
Taken out of the file by hand, a user stays in `owners`, and a later user of that name, however added, owns those groups.
Who doesn't manage a group gets a 404 from its routes, as for a group there isn't (`refuseGroups`); a refused change brings `/groups` back saying why (409, or the refusal's own status).

Taking someone out says whom first (`js/admin.js`): a Save that takes names out of People (Manage…) turns into "Yes, take out bob", one that takes groups off a user (the admin page) into "Yes, take bob out of dev", and the second click saves, as Leave… asks; the spaces they were in by the group are theirs no longer at once.
Without the script the line under the field says it.

An admin manages every group, owned or not (An admin on Groups, below), the admin's Groups field on a user works as before, and `zonewiki group owners NAME +anna -bo` gives a group owners or takes them (none left: the group is an admin's alone again, as one made on the host).

### Leaving a group

A member leaves by themselves (`MayLeave`, `LeaveGroupOp`; `POST /groups/<group>/leave`): on `/groups` a group that is named on you and that you don't manage has **Leave…**, which asks first and then takes the group's name from your groups, yours alone.
You are no longer in the spaces you were in only by it from your next request; its owners can put you back.
Not a group without owners (it is an admin's, and who is in it is the admin's to say),
not one you are in only by way of a group it includes (there is nothing of it on you to take off: you leave that one),
and not for who manages it (Manage… is their way, where a group keeps an owner).
A viewer doesn't leave either, a group as little as a space (`docs/spec/spaces.md`): which groups a viewer is in is not the viewer's own to change, so `MayLeave` refuses and the route isn't in `viewerWrites`.

### A name that is taken

A new group's name, or a renamed group's, is refused when a group goes by it (`GroupNameTaken`): someone is in it, it has a section, or a group is said to include it ("There is a group called dev already. Choose another name.").
Nothing else keeps a group's name.
A group and a space may have the same name, and a group and a user as before: `@dev` is the people, `dev/` the place.
A folder at the wiki's top, lying there or in the history, is a space's matter, not a group's: what git holds under `<name>/` is read by who is in the made space of that name now (`HistoryPlaceOf`; under `groups/<name>/`, from before `spaces/`, as any main-space path), whichever groups there are, so a new group of any name is handed no past.
A name a group went by before is free once it has another: the rename carried its entries to the new name (A group renamed, below), and a group made later by the old name has any entry left naming it taken out first.
A `was` in a group's section, written while a rename moved a group's folder, is still read with the settings and asked by nothing.
The groups' names are no secret among a wiki's users (the users' Groups field and Groups list them), so "taken" tells nothing new.

### An admin on Groups

`/groups` is the one page for groups, and an admin's shows more (`groupsView.Admin`):

| Part | Shows |
|------|-------|
| **Other groups** (`#others`) | under their own, every other group there is (`KnownGroups`: someone is in it, it has a section, or a group includes it), each as a line with **Manage…**, which unfolds who is in it and by which way, and "owned by anna" ("no one" where it has no owners); of the spaces naming it only those the admin is in |
| **Everyone in** (under every group's Manage…) | beside People, Owners and Name: the groups it includes (pills of the groups there are, not itself; empty: none, and the key goes), and **Save** |
| **A group of groups** | under **New group**, below the form for a group: a new group's name and the groups it includes (**Make a group of groups**) |
| **Seen by no one** | the folders at the wiki's top whose space's member list takes in no one: no file, one that can't be read, a group nobody is in (`StraySpaces`) |

The admin sees who is in the other groups, and nothing of a space they aren't in.

**Everyone in** saves with `POST /groups/includes` (`group`, `includes`, and `id` and `was`: A form open while its group changes, above; `GroupIncludesOp`, `groupIncludesRoute`, admins only, 404 for anyone else), **Make a group of groups** with the same route and `new=1`.
It makes a group and changes none: a name a group has is refused ("There is a group product already. What it includes is under its Manage….").
Either form that would make a group (`new=1`, or **Everyone in** for a group that went meanwhile) refuses a name that is taken (`GroupNameTaken`), as every new group does.
A group that would include itself, or a name that is no group's, is refused and nothing changes.
Done, the page says who is in the group now, and who no longer is (`?done=includes&group=…&left=…`, of which it says only users' names).

### A group renamed

**Rename** under Manage… on `/groups` renames a group (`RenameGroupOp`), for its owners and an admin (`POST /groups/<group>/rename`, `name`).
The new name must be free, as a new group's (A name that is taken, above), and no name no group has.
There is no command for it.

The settings name it anew, on the users, in the groups that include it and its own section, and every space's member list that names `@old` names `@new`, with the role the entry had, in the same operation (`saveConfig` in `go/internal/spaces/settingsedit.go`): its people are where they were.
Each list it changes has two lines in `.zone/spaces.log` by whoever renamed it, each written with the list it describes: `@new` added, then `@old` removed.
Nothing moves and nothing is committed: a group has no folder, so its spaces' folders, pages, uploads, lists and watches stay as they are.
A connection's limit names spaces, not groups, so it stays as it is too (A connection's limit names spaces, in `docs/spec/mcp.md`).

#### How a rename is ordered

All of it but a rename's last step is done under one hold of the settings file's lock (`saveConfig`), by the browser as by the host's commands, and any other change of the settings goes the same way:

| Step | Removing a user or group | Renaming `old` to `new` | Disabling a user |
|------|--------------------------|-------------------------|------------------|
| 1 | the settings file read again, the change refused if it isn't the one it was made on | the same; refused too where the settings in effect have a group of the new name | the same |
| 2 | entries naming a name the change makes taken out | the same: an `@new` left there by hand goes, so the group gets what was the old name's, never that entry's | nothing |
| 3 | nothing | `@new` written beside every `@old`, with the same role | nothing |
| 4 | the file compared once more, then written (`writeWithEntries`) | the same | the same |
| 5 | the entries of the ended name taken out (`entriesAfter`) | nothing yet | nothing: a disabled user keeps their entries |
| 6 | who came into a space and who left it logged (`logPeopleMoved`) | the same | the same |
| 7 | the lock let go, the settings and lists put in effect | the same | the same |
| 8 | nothing | the lock taken again and `@old` taken out (`oldNamesOut`), unless a group with an id has that name again by then: the same one, or one Zonewiki made since; one made by hand has none and gets no entry left | nothing |

The answer goes out after the last step (the host's commands put nothing in effect, and rename no group).
`@old` waits for step 7 because a change of any space takes up the lists alone, with the settings in effect: were those still the old ones, the group's people would be out of its spaces for that moment.
An entry that names no group counts for no one, so with both names in the lists the group's people are in their spaces whichever name the settings have, and no step leaves an entry naming the wrong people:

- should a list not be writable before the settings are, or the settings file itself, the `@new` already written is taken out again and the rename is refused, naming the list's file to an admin;
- should Zonewiki stop before the settings are written, `@new` is left beside `@old` and names no group: renaming again, or making a group of that name, takes it out first;
- should Zonewiki stop after the write, the settings not be readable then, or a list not be writable, `@old` is left beside `@new` and names no group: the group's people have the space all the same, Zonewiki's log names the file where it couldn't be written, and a group made later by the old name has that entry taken out before it is made.

The rename is refused as "not changed", to be tried again, and leaves no `@new`, in two more cases:

- the settings in effect still have a group of the new name, which the file has lost since (a command, an edit by hand, not taken up yet): its people would be let in by `@new` until the next look at the file, within the second;
- the settings file isn't the one the rename was made on any more once the lists are written: an edit by hand takes no lock, and the file is read once more right before it is written (for every change of it), so an edit saved until then isn't overwritten; one saved between that read and the write, some milliseconds, still is.

An admin is told which file stops a rename, and to mend it by hand, not to remove it; anyone else only that it can't be done now.

#### Who came and who left

Step 6 writes a line of `.zone/spaces.log` for each space whose people the change moved, by whoever made it:

- a group ended or renamed has its entries' lines alone ("removed", "added"), not its people as left;
- the first user, made at `/setup`, comes into the main space as an admin: that line is written once the wiki is named, which writes that space's list, and a naming that is refused logs nobody.

A change the host saves over after that (A change saved over, below) has its lines still.

### A group ended

**Remove** at the foot of Manage… on `/groups` ends a group (`RemoveGroupOp` in `go/internal/spaces/groupops.go`), for its owners and an admin (`POST /groups/<group>/remove`), after a plain question: a group has no pages, so nothing else is asked.
A group that was made by mistake, or has done its work, goes: its name comes off its people, out of the groups made of it, and its section goes;
and its entries leave every space's member list in the same operation, right after the settings are written (How a rename is ordered, above), each change a line of `.zone/spaces.log`.
That takes out the last entry that owns a space too, which leaves the space without an owner: it stays as it is for its other members, and an admin (Manage… on Spaces) or the host (`zonewiki space members`) names a new one (Making and managing a space, below).
The group's people who were in a space only by it are no longer in it; nobody else is let in.
A connection's limit names spaces, so it stays as it is.
There is no command for it, as for a rename.

**A group that another is made of** is an admin's to remove (what a group is made of is an admin's): an owner is told so (`GroupKept`).
Should the lists' change stop part way, an entry left naming the ended group counts for no one, and is taken out when a group of that name is made.

### How groups are kept

`Settings.Includes` is what each section says; `JoinGroups` works out once, when the settings are read, every group each user is in (`User.In`), and `MemberOf` looks there, so asking costs what it did.

## Managing users

**The admin page** (`/admin`, `go/internal/web/admin.go`) is the admins' way to manage the wiki in the browser, as `zonewiki user` is on the host.
"Admin" in the user menu opens it (on a phone too), shown to admins only; for anyone else `/admin` and everything under it is a 404, as for a page that isn't there.
It has section tabs (`adminTabs`): **Users** (`/admin/users`, `users.html`), which `/admin` opens, and **Wiki** (`/admin/wiki`, `admin_wiki.html`), which has what an admin sets of the wiki itself:

- **Timezone**: the wiki's timezone (The wiki's timezone, below);
- **Listed spaces**: whether owners may list a space (A listed space, below);
- **Editor**: the editor a page opens in for whoever hasn't chosen one (Choosing the editor in `docs/spec/editor.md`).

### The Users tab

The top row is every view's: `Admin › Users` (`breadcrumb`, not in the navigation trail), then the tabs and the tab's heading, as on the settings pages (The settings pages in `docs/spec/navigation.md`).
**Invite user**, at the heading's right end, opens the form that makes an invite link (`.settings-new`, `#new`: New … there); an invite refused brings the page back with the form open, why above it, and the name and role as they were sent.
A link just made stands above the list, a line to copy.
Where its host is `localhost` or a loopback address (`thisComputerOnly`), an invite's or a reset's, a line under it says that it works on this computer only, with a link to the manual's page on opening Zonewiki to other devices.
Where sign-up is on, a line says who can sign up, and as what.
While nobody is in the main space (`NobodyInMain`, The main space's member list, below), Invite user's form and that line each say what a new user sees, only their own pages and the spaces that take them in (another space's list may have `everyone`), a viewer only those spaces, with **Add the main space…**, a link to Spaces; the invite is made all the same.
Only admins are told; a main space whose file is missing, empty or can't be read isn't that, and has no such note.
Then the list, a row a user (`.users-list`, the rows of Spaces): their name and "(you)", their role, their groups.
A row says besides only what is out of the ordinary: **Disabled**, **Waiting for approval** or **shared** as a badge ("Active" isn't said, as most users are),
"address not confirmed yet" or "no address" (Mail addresses, below),
and "2 open tasks in the main space to hand on" for a disabled user or a viewer who has any there (Handing on someone's tasks, below).
**Approve** (a pending sign-up) and **Enable** (a disabled user) stand in the row too, as they are what it waits for.
Then the folders in `~/` of a user who is gone, "Seen by no one" (`StrayPrivate`), by their paths alone (the made spaces' folders no one sees are on Groups), and the open links (Invite and reset links, below).

**Manage…** in a row unfolds the rest, a `<details>` as on Spaces:
that they have an MCP token, what a shared account is, their mail address where the wiki sends no mail;
the fields for their role, groups and mail address, each with its **Save** (one refused brings the page back with the row open, why above the field, and the field as it was sent: `openRow`);
then **Reset password**, **Disable** and **Remove…**, the first two with what they do in sight beside them.
What the roles mean is behind the "?" at Role, here and in Invite user; that an admin manages every user, group and space shows beside the select while admin is chosen.

**On a phone**, or where else the sheet is under 36rem wide (a container query, `.groups-list` in `style.css`), the row's buttons are on the name's line, the role and the groups under them. Manage… stays in its place when it is open, at every width.
An open link is who it is for with **Revoke** beside it, then what it is and "Works until …" (`.users-links` in `style.css`).

### What an admin changes on a user

| Under Manage… | Does |
|---------------|------|
| Role | a select and Save |
| **Groups** | pills of the groups there are, as on Groups (`js/namepick.js`), and **Save**; none takes them out of every group; below the field, "also in product, by way of a group they are in" names the groups they are in through those (`userRow.Also`) |
| Mail address | where the wiki sends mail: a field and **Save**; empty takes it out. The address waits, "address not confirmed yet" in the row, until its owner confirmed it (Mail addresses, below); the admin's own too |
| **Enable**, in the row | Disabled users, above; a pending sign-up has **Approve** instead (Sign-up, below) |
| **Disable** | Disabled users, above |
| **Reset password** | makes a link, shown once as a line to copy with a **Copy** button (Invite and reset links, below) |
| **Remove…** | a dialog that says what happens, as deleting a page does, then **Remove NAME** |

There is no field to type another user's password: the admin never knows it.

The mail address posts to `POST /admin/users/{name}/email` (`userEmailRoute` in `go/internal/web/email.go`), the field `email`:
it writes `email-pending`, takes `email` out, and mails the address its link; the page says "Sent bob a link to confirm the address: no mail goes to it until they did."
The address as it is changes nothing, and what is no address is refused (400).
Without mail in the deployment the Users tab shows a confirmed address as text, and has no field.

The Groups field posts to `POST /admin/users/{name}/groups` (`userGroupsRoute`), the field `groups` as the file writes them, `dev, hiring`, and `was`, those they were in when the page was opened (A form open while its group changes, above; `UserGroupsOp`);
it takes the groups there are (`KnownGroups`), never the name of a folder at the wiki's top, which is a space's;
any other name is refused and nothing changes: a new group is made on Groups.

Remove…'s dialog is opened by `js/admin.js` with what the row's `<details>` holds, and without JavaScript the `<details>` unfolds instead:
their private pages, notes and tasks stay in `~/NAME/`, seen by no one, and someone added again under that name gets them back;
they also get back (the dialog doesn't say it) the drafts the user left (of shared pages as well), what they watched, their kinds of mail and what news they had seen (`.zone/drafts/<name>/`, `.zone/watch/<name>.json`, `.zone/seen/<name>.json`): all of it stays until their home is deleted for good (What other places keep of a deleted space in `docs/spec/spaces.md`);
not the changes of guides their assistants proposed (`.zone/guide-proposals/<name>/`), which go as the removal begins, and nor is the user removed where those can't be deleted (`BeginRemoval`; tried again, it ends what is left);
the page after it says so again where that folder held something as they were removed (`?done=remove-kept`: once they are gone no store of theirs is listed);
where the users' folders can't be listed, the dialog and that page (`remove-unread`) say that it couldn't be read whether anything stays, never as if nothing did, and the removal goes on;
an open link of theirs goes too, and the share links they made and their assistants' connections end, before they are taken out, as with `zonewiki user remove` (`BeginRemoval`: where any can't be ended, they aren't removed); a hand edit of the file that leaves them out ends the connections (`EndGoneUsersGrants`), and an invite of theirs ended when they became a user (Making a link, below).

### Not yourself

The admin's own row ("(you)") has no Disable or Remove… under its Manage…, and a POST that disables or removes the admin themselves is refused ("you can't … yourself here. Another admin can.").
A slip there would lock them out of the wiki, and it would only be allowed with another admin left, who can do it.
They can still change their own role, to step down while another admin remains.
As the last user is always the admin themselves, this is also why the last user can't be removed here, nor by the host: a named wiki keeps one (The first user and the last).

### How the admin page saves

Each change is a POST (behind the Origin check, like every write), and the page works without JavaScript, which only opens the Remove dialog, makes the Groups field pills and asks before a Save that takes groups off a user.
Picking a role saves nothing by itself; Enter in a field saves as its button does (in the Groups box, Enter with nothing typed).
Done, it answers with a redirect to `/admin/users?done=…&user=…`, and the page says what was done from a fixed set of messages, so a link can't make it say anything else.
Refused, the page comes back saying why (`refuseChange`): 409 for what the settings file refuses (`SaveConfig`), 400 for what the page itself refuses (disabling or removing yourself, a name in the Groups field that is no group's).
A file it can't read or write (`.zone/config`, and `.zone/links` for a link not made) is named by its name in the wiki's folder, never by the server's path to it, nor is the path of the wiki's folder itself told where that is gone; the log has the whole error (`withoutDataPath`).
So is it on every other page that changes the settings file: the Wiki tab, `/groups` for a group's owners, a user's own password, address and assistant token, and the welcome page of an invite, reset or sign-up link, whose holder isn't signed in.
On `/spaces` too; and why a space's file can't be read (`Broken`) has no path from the start, at every door (`atomicfile.WithoutPath`).
An admin who demoted themselves is sent to the home page.

The page keeps the commands' rules: it edits the settings file with `go/internal/settingsfile` and saves it with `SaveConfig` (checked, locked, only onto the file as read: a change made meanwhile by hand or a command is never overwritten),
so a change that leaves the wiki without an admin is refused here too.

A change is taken at once and logged with the admin: after the write Zonewiki reloads the file at once (`ChangeSettings`), not within the second;
the change is in effect before the page answers (How reloading works, above), and the page lists the users as that change has them.
Its line in the log names the admin (`Change settings: bob's role (by alice)`, `SettingsWrote`); the file isn't in git.

### A change saved over

Somebody on the host may save the settings file by hand just as a change made in the browser is written, and their older text goes over it.
So these look at the settings in effect once more after their write, and say done only where the change is in them (`TookEffect` in `go/internal/spaces/settingsedit.go`):

| Change | In effect when |
|--------|----------------|
| An admin's **Disable**, **Enable**, **Approve** | the user is there, and disabled or not as asked |
| An admin's **Role** | the user is there with that role |
| An admin's **Remove…** | the user is gone |
| One's own password | the user has the new password |
| Confirming a mail address | it is the user's, and waits no more (another may) |
| A mail address set by an admin or by oneself (`setAddress` in `go/internal/web/email.go`) | it waits for its confirmation, and the one before is gone; only then is the link mailed |
| A mail address removed by an admin or by oneself (`setAddress`) | the user has neither the address there was nor the one that waited |
| One's own assistant token made (`setToken`) | it is the user's token of its kind; only then is it shown |
| One's own assistant token taken away (`setToken`) | the token there was is the user's no more |
| A user's groups set by an admin, and every change on the Groups page: a group made, renamed or removed, its people, its owners, what it includes, leaving it (`changeGroups` in `go/internal/spaces/groupops.go`) | whoever and whatever it put in is in, and what it took out is not; renamed: the group of the new name has the renamed group's id (`renamesHold`) |
| The Wiki tab: the timezone, the listed spaces, the editor (`setAdminWiki`) | the setting is as sent |
| Naming the wiki (`/setup`) | the first user has the password of this form; only then are they signed in |
| A sign-up, an invite, a reset (`linkTookEffect`) | the user has the password given |

Where it isn't, the page says "not changed: the settings were changed at the same time. Try again." (409; `/setup` and a link say it in words of their own), and sending it again makes the change.
Only what the change itself set is looked for, so another's change right after it doesn't make it "not changed": a token taken away is gone though a new one came since, and someone is out of a group though others came into it.
A removal has by then ended the user's connections, share links and open link, which the answer says.
The spaces' member lists changed with the settings, before they were saved over, and aren't changed back:
after a rename saved over they have both names and the file the old one, so the group's people keep its spaces, and the new name counts for no one until a group is renamed to it or made, which takes it out first; a group from before ids has the new name alone, so its people are out of its spaces, and an owner puts them in again.
The entries of a user removed or a group ended are gone; an owner puts them in again, and `.zone/spaces.log` says in which spaces they were.
Should the older text have another group of the new name, that group's people are let in.
A change whose file can't be read just after the write stays in it, as the lists have it already, and is taken up as soon as the file can be read (Reloading, above); only a naming is taken back (`settingsChangeTakenBack`).
It is neither done nor not made: the answer says that it may hold the change (`/setup`: that the wiki may not be named, the log saying why).
The host's commands don't look again: they write the file and put nothing in effect themselves.

## The wiki's timezone

A wiki has one timezone, for everyone who uses it: its day begins at midnight there.
An admin sets it on the admin page's **Wiki** tab: the field **Timezone** takes a name as `Europe/Vienna` or `America/New_York`, which follows summer time by itself, or `UTC`;
it offers the common ones to pick from, and **Use this browser's** fills in the one the admin's own browser is in.
The page says what time it is in the wiki now, so a wrong choice shows.
A setting on the Wiki tab is a heading with what it does behind a "?" (The ? in `docs/spec/navigation.md`), then its field with **Save** beside it, both of one height; the timezone has the wiki's time above its field (`.setting-form` in `style.css`); a checkbox stands before its words.
**Save** with the field empty takes the setting away: the wiki keeps the server's time again.
On the host it is `zonewiki config set timezone Europe/Vienna`, or the line `timezone = Europe/Vienna` in the settings file.

### What the timezone decides

| What | Where |
|------|-------|
| Which day is today on the server: what is due and overdue in a count, a mail or an assistant's answer, the day a done task and a note are dated | `docs/spec/tasks.md`, `docs/spec/navigation.md` |
| The morning of the morning's mail, 7:00 to noon, the time it says it tells the news since, and the moment Zonewiki asks to be started for it | The morning's mail in `docs/spec/tasks.md`, When to be started in `docs/spec/deployment.md` |
| The times in a page's history, in Changes and under a page, the day of an uncommitted file on the History page, and when a draft offered in the editor was left | `docs/spec/rendering.md` |
| The day in the name `zonewiki export` gives its file | How an export is made in `docs/spec/deployment.md` |
| The offset a commit Zonewiki makes is written with | git's own |

The Tasks page in a browser reckons today by the browser's own clock, as before: someone travelling sees their own day there, and the wiki's wherever the server says it.
One timezone for the wiki, not one a user: with one each, "due today" would be a different day for two people looking at the same list.

### How the timezone works

`timezone` is read with the settings (`LoadZone` in `go/internal/people/configfile.go`); a name that is no timezone is an error in the file, as any other, and the Wiki tab refuses it before it is written.
The binary carries the timezone database (Go's `time/tzdata`), so an image without one knows the names too; `Local` isn't taken, since unset already says that.
`Zone()` in `go/internal/store/clock.go` is the one place that says which timezone holds, and `Now()` is the clock in it: code never asks `time.Local` or `.Local()`, nor formats a `ModTime()`, a `time.Unix(…)` or `time.Now()` as it comes (`TestTheZoneIsAskedInOnePlace` fails for one that does).
The day is `Today()` (`go/internal/tasks/tasksyntax.go`), and a time shown to someone is `t.In(Zone())`: `time.Local` is the process's, not the wiki's.
Git is run with `TZ` set to the timezone (`ZoneEnv`), so a commit carries its offset, and history asks git for times in it (`--date=format-local`): a commit made elsewhere, or before the timezone was set, reads in the wiki's time too.
A change holds at once, as every change to the settings file; an import with `--users-only` takes `timezone` along, as it takes `locale`.

## Usage

**Usage** (`/usage`, `go/internal/store/usage.go`) shows an admin how much the wiki is used: numbers a day, never what was read or written.
It is a tab of **Settings** (The settings pages in `docs/spec/navigation.md`).

### What the Usage page shows

A line on what is kept, its **?** saying how the counts are to be read, and three tables:

- **The counts** over the last 7 days, the last 30 days and the last 8 weeks (all that is kept), a row each (What is counted, below).
- **Last active**: each user and the last day they asked for something, signed in or through their assistant, the latest first;
  "Not in the last 8 weeks" for who wasn't.
  A day, never a time.
- **By day**: the days that counted something, the newest first, a column for each count.

The page only shows: there is nothing to set, and no way to turn the counting off.

### Who sees the usage

Admins (`seesUsage`: `IsAdmin`): the **Usage** tab of Settings, and a link in the shortcuts dialog; for anyone else `/usage` is a 404, as for a page that isn't there.

A visitor of a public wiki never sees it (`/usage` sends them to sign in), and no MCP tool reads it.
`seesUsage` in `go/internal/web/usageweb.go` is the one place that says so.

### What is counted

| Count | What adds one |
|-------|---------------|
| **People active** | a user's first request of the day while signed in, or their assistant's first call; only a user the settings name counts, and the last day of a name they no longer have (or of no name, a session before naming) is dropped at the next write (`pruneUsage`) |
| **Sign-ins** | a session begun: the login page, a welcome link, the first run's form |
| **Pages shown** | a page view that showed a page (`/page/…`, status 200), a visitor's too |
| **Searches** | a search request from the browser with words in it (`/search`, `/api/search`); the search dialog asks as you type, so one search is often several |
| **Changes to pages** | a commit by a person that changed a page or a file |
| **Changes to tasks** | a commit by a person that changed only tasks |
| **Changes by assistants** | a commit an assistant wrote (its `Assistant:` trailer), pages and tasks alike |
| **Calls by assistants** | a tool an assistant called over MCP, reading included |

A change is what **Changes** lists as one: the editor's auto-save is none until **Done** commits it.
A wiki without git counts each write that would have been a commit.
What Zonewiki commits itself when it starts, and what a command on the host does (`zonewiki user`, `zonewiki import`), is nobody's use and isn't counted.
People active over several days is the number of users whose last active day is within them, not the days' sum.

### What usage keeps and where

Two files in `.zone/usage/`, out of git as all of `.zone/` is, each holding 8 weeks (`UsageDays`): older days are dropped at each write.

| File | Holds | For |
|------|-------|-----|
| `counts.json` | `days` (the counts of each day, by date), `last_active` (for each day, how many users were last active on it) and `written` (when); no name, no page, no task, no search's words | the Usage page, and whoever runs the server the wiki is on: a host may read this file to see how much a wiki is used |
| `users.json` | each user's last active day, by name; written for Zonewiki's user alone (0600) | the Usage page's **Last active** |

A user who is removed is dropped from `users.json` at the next write.
Neither file is in an export (`zonewiki export`), and a wiki that loses them counts from nothing.

### How usage is counted

The counts live in memory (`UsageStats`) and are read from the files at the first count after a start.
Each is taken where the thing happens, once for every door:
a signed-in request in `checks` (`UsageActive`), a session in `setSessionHash`, a commit in `Land` (`usageCommit`), an assistant's call in `HandleMCP`, and page views and searches by their route (`usageGate`, `usagePatterns`).
They count only in the process that serves the wiki (`StartUsage`).

They are written at the end of a request when the last write is a minute ago (`FlushUsageSoon`), and at an idle exit (`ZONE_IDLE_EXIT`), so nothing runs for them while nobody asks;
a Zonewiki that is killed loses the counts of under a minute's use.
A file that can't be read counts from nothing, one that can't be written is logged once and the counts stay in memory.

Tests: `tests/test_usage.py` (who sees it, each count through its door, the files, that no name is in `counts.json`), `go/internal/store/usage_test.go` (a commit's kind, the 8 weeks, a user's last day, the minute between writes).

## Invite and reset links

A link that lets one person set a password, once (`go/internal/spaces/links.go`).
Zonewiki doesn't mail an admin's links: the admin copies the link and sends it any way they like.
Zonewiki mails a link only to whoever asks for it themselves: a reset to a user's own confirmed address (Forgot your password, below), and sign-up's (below).

```bash
./run.sh user invite dave --role viewer   # an invite: the link, shown once
./run.sh user reset alice                 # a new password for alice
```

### Making a link

On the admin page's Users tab (Invite user: a name and a role; Reset password under a user's Manage…) or with `zonewiki user invite NAME [--role ROLE]` / `zonewiki user reset NAME`.
The page shows the whole address (with `base-url`'s, else the address the admin's request came in on), the command `base-url`'s or the path alone.
An invite is for a name no user has, a reset for a user there.
While an invite is open its name is taken: `user add` of it is refused.

A link is valid 7 days (an invite) or 24 hours (a reset), **once**.
A new link for the same name replaces the old one (one that is the record of a reset cut short stays until that is finished, and opens nothing: The welcome page, below); **Revoke** on the Users tab (open links: for whom, what, by whom, until when) deletes it.
Expired links go at the next change.
**A link is as good as its maker**: one an admin made on the Users tab ends when they are an admin no longer (demoted, disabled or removed, on the Users tab, by a command or in the settings file by hand), for good, so making them admin again doesn't bring it back (`MadeByAdmin`, `EndFormerAdminsLinks`, at start and with every change of the settings); otherwise an invite as an admin outlived the admin who made it. A link whose maker is demoted while they make it isn't made (asked again of the settings in effect as it is written).
**An invite ends when its name becomes a user** some other way, as by a hand edit of the settings file, which doesn't ask about open links (the same sweep, `EndFormerAdminsLinks`, by the settings in effect as it looks): left, it would make a new user of the name once a hand edit takes that user out, who gets the old one's private files.
The start does the same for a user added while Zonewiki was down; it compares nothing with the settings from before, so it can't tell who was taken out meanwhile, and needn't: their invite ended when they became a user.
Where `.zone/links` can't be read or written just then, it is logged and the next change of the settings, or start, looks again; only an invite that no look could end while its user was there stays open once a hand edit takes them out, until it expires or is revoked.
**A reset link is for the password it was made for**: it keeps a stamp of that password's hash (`stamp`, `people.PasswordStamp`, as a session has; never the hash), and opens only while the user has it (`LinkHolds`, asked as the link is opened and again as its form is used).
So a password changed since ends it, and so does its user being removed: another user added under the same name, by a command or by hand, is not opened by the former one's link.
A reset link without a stamp, made by a Zonewiki before links kept it, doesn't open: make a new one.
An invite has none, since its user has no password yet: it opens while no user has the name, until it expires or is revoked, and ends for good once one has it (above).
A link made on the host (`zonewiki user invite`, `reset`) has no maker and stays whoever is an admin, as does one a user asked for by mail (Forgot your password, below: no maker either, `mailed` in `.zone/links`; the Users tab lists it as "mailed to them").
The Users tab makes 10 links per admin in an hour at most (`LinksPerHour`, in memory; 429 "You made 10 links in the last hour: try again later."), so a stolen session can't fill the list; the commands aren't capped.

### The welcome page

The link opens `/welcome/<token>` (`welcome.html`; no login needed).
Opening it changes nothing, since mail scanners and chat previews open links.
It greets the invitee by name (or says whose password it sets) and asks for a password twice, of at least 8 characters as on the first-run page (`PasswordMin`; "Choose a password of at least 8 characters.", "The passwords differ.").

Only its POST uses the link: an invite adds the user with its role;
a reset sets the new password, which ends every session of the old one (`passwordStamp`), the connections of the assistants they allowed and the share links they made (`endForReset`: whoever needs a reset may have lost the account to someone; their static token stays, to be revoked on Connect an assistant);
a reset ends those before it writes the password, so one that can't (the connections' file, or the share links', can't be read or written) is refused with the password unchanged, and the log says which couldn't be ended (the other may have ended by then);
a connection allowed, or a share link made, with the old password while the new one is written is ended once the new one is in effect (A reset cut short, below), and a login code allowed under the old password makes no connection after that (the code carries the password's stamp), nor does a request let in under it make a share link (`MakeShare` compares the passwords);
a refused reset (the settings file changed meanwhile, or was saved over by the host) says that the password wasn't set, or that it may have been where Zonewiki can't tell, and its link still opens while the old password is in effect, to be tried again;
an invite the host's save undid says so too, and still opens;
where the settings file has an error, or a file can't be read or written, the page (a sign-up's too) says only that the password couldn't be saved just now, that whoever runs the wiki finds the reason in its log, and that the link still works, since the error may name users and their addresses and whoever holds a link may be anyone (`linkRefused`);
either way the change is logged as that user's, the link is gone, and they are signed in (a session made with the hash this link set, `setSessionHash`, so a password changed again since ends it).
A user who was removed (reset), or a name someone took meanwhile (invite), is refused.

**A link that doesn't work**, wrong, used, expired, replaced, its maker no admin any more, or a reset for a password changed since, gets one page for all ("This link doesn't work", 404), and a client trying them is throttled as for wrong passwords (`welcomeThrottle`).

**While `.zone/links` can't be read** (damaged, no permission, a link that leads nowhere) no one can say whether a link works, so every one, a made-up one too, gets the same page (503, "This link can't be checked": try again later), and no try is counted.
The Users tab then says that the open links can't be read, and lists none.

#### A reset cut short

The new password may take effect later than the reset wrote it: Zonewiki stopped just after the write, or the host saved the settings file with an error at that moment and mended it later.
Until then the old password still works, and so does a login code allowed with it.
The reset link is the record of that: it is for the old password, so it opens nothing once another is in effect, and it is removed last.
At every start and with every change of the settings Zonewiki ends the connections and the share links of each user whose reset link is for a password they no longer have, then removes that link (`EndResetConnections`).
Where the connections' file or the share links' can't be read or written the reset link stays, and the next change of the settings or the next start tries again; a new link for that user leaves it in place too.

- **An ordinary password change ends the assistants' connections and the share links too while a reset link is open** (Change password, `zonewiki user passwd`, the settings file edited by hand), since the link doesn't tell who changed the password: an open reset link means someone thought the account needed one.
  The assistants connect again; a share link is made anew.
  An open link is not rare: where Zonewiki has mail, anyone can have one mailed to a user with a confirmed address, up to 3 times a day (Forgot your password, below), and it is open for 24 hours.
- An expired or revoked link is no record.
  So a connection or share link made with the old password in that time stays if the link is revoked or its 24 hours end before the new password takes effect, or before Zonewiki starts again: End the connection on Connect an assistant, revoke the share link.

### How links are kept

As the token's hash only (`HashToken` of 32 random bytes, as an MCP token),
with the user's name,
invite or reset,
the role,
who made it, when it expires
and a reset's stamp of the password it was made for,
in `.zone/links`: owner-only (0600),
written whole,
one change at a time (`changeLinks`: a lock in the process and `LockFile` on `.zone/links.lock`, as a command may write it too),
not committed (state, like the session key: the rest of `.zone/` is excluded from git).

The welcome page's address holds the token, and no other site is told it (`Referrer-Policy: same-origin`, as every page).
Not `no-referrer`: under it a browser sends the form with `Origin: null`, which the Origin check refuses, and the links wouldn't work in a browser (`test_a_reset_link_works_in_a_browser` in `tests/e2e/test_admin.py`).

## Forgot your password

A user who forgot their password asks for a reset link by mail, without an admin (`go/internal/spaces/forgot.go`, `go/internal/web/forgotweb.go`).

### When it is on

On when the deployment has mail (a mail server or the mail folder, Mail in `docs/spec/deployment.md`), the wiki has users and `base-url` is set (`ResetByMailOn`): no setting of its own.
Then the login page links to it ("Forgot your password?"); otherwise there is no link and `/password/forgot` answers 404.
The link in the mail is always on `base-url`, never on the address the request came in on, as sign-up's.

### Asking for a link

`/password/forgot` (signed out; someone signed in is sent home) asks for "Name or mail address", read as the login reads it: with an `@` the user whose confirmed address it is (`UserByEmail`), else a user name, in lower case without surrounding spaces.
Whatever was typed, the page says the same, with the same status (200): "If an account has that name or address, Zonewiki mailed it a link to set a new password."
Only a form that can't be read whole is answered otherwise (400), and doesn't count as an ask.
So the page tells no one who has an account, which accounts are shared or disabled, who has an address, or that a limit was reached.

Only these get a link (`ResetMailable`): a user with a confirmed address (`email`; an address waiting to be confirmed, `email-pending`, gets nothing), not a shared account (a new password would lock the others out: theirs is set on the host), not disabled and not waiting for approval.
The link goes to the user's confirmed address, never to what was typed: an address typed in other case names the same user and the mail goes to the address as kept.
The mail says whose password the link sets, that it works once within 24 hours, and that nothing changed if they didn't ask.

**The same time, too**: the request decides nothing about the account.
It hands what was typed to a goroutine and answers at once; the goroutine looks the user up, counts, makes the link and sends the mail (as the mails about tasks are sent, `go/internal/news/notify.go`).
So a request takes as long for a known name as for an unknown one, and a slow mail server shows in no answer.
A mail that can't be sent is logged, and its link taken back.

### The mailed link

A reset link as an admin's (Invite and reset links, above): valid **24 hours**, **once**; its page sets the new password, which ends every session of the old one, the connections of the assistants they allowed and the share links they made.
It has no maker (`by` empty, `mailed = true`), so it doesn't end with an admin's demotion (`EndFormerAdminsLinks`).
It keeps the address it was mailed to (`email`), and **works only while it holds** (`LinkHolds`, asked as the link is opened and again as its form is used): the user's confirmed address is still that one (compared as everywhere, `SameEmail`), their password is the one they had as it was asked for, and they may still have a mailed link (not shared, disabled or waiting).
So a link left in a mailbox its user gave up (a new address, or none) sets no password, nor does one while its user is disabled, shared or waiting (it works again if they are restored within its 24 hours, still only to their own confirmed address; removing a user takes their open link back anyway); it answers as a link that expired ("This link doesn't work", 404).
**A mailed link replaces the user's open reset link**, one an admin made too: a user has one open link at a time.
So someone who types another's name can only make Zonewiki mail that user a fresh link, to their own address, at most 3 times a day; the link the admin made stops working, and the user uses the mailed one.

### The limits on reset mails

| Limit | At most | Counted | Kept |
|-------|---------|---------|------|
| Per client | 5 asks an hour (`resetsPerClient`) | every ask, whoever it names, before anything is looked up | in memory (`ResetsByClient`, as sign-up's per client): a restart forgets |
| Per user | 3 mailed links a day (`resetsPerUserDay`) | each link Zonewiki makes and tries to mail | `.zone/confirms`, with the confirmation links (each with its kind, `reset`; owner-only, not committed): a Zonewiki that sleeps when idle would forget a count in memory |
| Per wiki | 50 mailed links an hour (`resetsPerWikiHour`) | as per user | as per user |

The client is counted as the login's throttle counts it (`clientKey`: behind a proxy the address it names, an IPv6 address by its /64).
Past a limit no mail goes out, the log says so (per user and per wiki), and the page says the same as always.
An ask for no one costs only the client's count; a link counts as Zonewiki tries to mail it, a mail that then fails too.
The per-user limit keeps one user's inbox from being flooded; the per-client one keeps a single visitor from spending the wiki's; the per-wiki one keeps the form from being a relay for the mail server.
What is left: someone with many addresses (more than 10 clients, or networks) can still spend the wiki's 50 in an hour, and then no user gets a mailed link until the hour is over; an admin's reset link still works then.

## Sign-up

People may ask for an account themselves, with their mail address (`go/internal/spaces/signup.go`).
It is the deployment's to allow and the wiki's admin's to shape:

```bash
# .env (the deployment): on, and the mail server (Mail in docs/spec/deployment.md)
ZONE_SIGNUP=1
ZONE_SMTP_HOST=smtp.example.org
ZONE_MAIL_FROM=wiki@example.org
```

```ini
# .zone/config (the wiki): all optional
base-url = https://wiki.example.org      # needed: the mail's link is on it
signup-domains = example.org             # only these addresses; unset: any
signup-role = viewer                     # or editor; default viewer
signup-approval = yes                    # an admin approves each account; default no
```

### When sign-up is on

On when `ZONE_SIGNUP` is, with a mail server (Zonewiki won't start with `ZONE_SIGNUP` and no `ZONE_SMTP_HOST`), the wiki has users (an admin to manage them) and `base-url` is set (`SignupOn`).
The link in the mail is always on `base-url`, never on the address the request came in on: a request with a forged `Host` would otherwise send the link to another site.
Before the wiki is named, or without `base-url`, it is off and Zonewiki says why in its log at start; `/signup` answers 404 then.
The login page links to it ("No account yet? Sign up"), and the admin page's Users tab says it is on, for whom and as what.

### Asking for an account

`/signup` (signed out; someone signed in is sent home) asks for a mail address, nothing else.
It must be a bare address (`name@example.org`: no display name, no spaces or commas, ASCII only, a domain with a dot; `ValidEmail`; else 400 "That isn't a mail address. Write it as name@example.org."), at one of `signup-domains` if there are any (refused on the form, 400, naming them: "This wiki takes sign-ups only with an address at …").
Zonewiki then mails the address a link, and the page says "Check your mail".
The name and password are chosen only after the address is confirmed, so this form tells no one which names exist.
The link's page does say that a name is taken (The sign-up link, below), as a person choosing one must be told, but only to whoever confirmed an address, and slowly: each refusal there counts as a wrong try.
An address that has an account gets a mail with its user name instead of a link (and, where its user may have one, the way to a reset link: Forgot your password, above), and the form's status and page are the same for both, whatever they are: "Check your mail", or why no mail went out (The sign-up link and Sign-up's limits, below), so the page tells no one who has an account.
A link is kept for such an address too, whose token nobody is told: it takes the same room (`MailSignup`).
How long the answer takes isn't promised to be the same.

### The sign-up link

A welcome link of kind `signup` (Invite and reset links, above): its hash in `.zone/links`, with the address, valid **24 hours**, **once**.
Asking again with the same address replaces it; at most 200 sign-up links are open at once ("Too many sign-ups are waiting").
Sign-up links aren't listed with the admin's open links: nobody made them, and they expire within a day.
A sign-up link stops working when sign-up is turned off, and when its address is at none of `signup-domains` any more, asked as it is opened and as it is used (`LinkHolds`).
Only sign-up links are: an admin's invite and a reset work whatever `signup-domains` says.

Its page (`/welcome/<token>`) says the address is confirmed and asks for a user name (as everywhere: lowercase letters, digits and inner hyphens) and a password twice (at least 8 characters).
A name that is taken, by a user or an open invite, is refused there ("The user name alice is taken: choose another.") and the link stays good, as for any other mistake on the form.
**Each name refused counts as a wrong try** (`welcomeThrottle`, under the link, apart from the check of the link itself, which a link that works passes): after 5 in a row the page waits a minute, doubling up to an hour (429, "Too many wrong attempts …"), and the client's total over every link and every wrong one bounds the rest (Throttling in `docs/spec/security.md`), so a link is no way to try every name to learn which are taken.
So is the name of a user who was removed (`userNameHasHistory`):
Zonewiki noted them removed (`.zone/removed-users`, written by the Users tab's Remove and by `zonewiki user remove` before the user is taken out: a name that can't be noted isn't removed, the Users tab answering 409 and the command failing, with why but not the server's path to the file (`BeginRemoval`, which logs the whole error, and refuses the same way, before anything is changed, while the assistants' connections, `.zone/grants`, or the open links, `.zone/links`, can't be read (a link that leads nowhere too): one left would be there again for whoever gets the name, or make a new user of it; where they can be read but not ended it refuses too, saying what has ended by then); a file it can't read (a link that leads nowhere too), or that isn't a list of names (`null` too), counts as naming everyone, logged, so no one signs up until it is fixed: `wasRemoved`),
their private folder is there or in the history (in any case, a file at the folder's own name too), a commit names them as its author (`alice <alice@zone>`, or `alice <alice@leaf>` as Zonewiki wrote it from 2026-10-27 to 10-31; one that changed no file too; `HistoryHas`) or as a co-writer (a `Co-authored-by: alice <alice@zone>` trailer, as the history shows a co-writer: the store's search, `LogAsk.Author`, picks every message that holds `alice <alice@zone>`, and `HistoryHas` asks `CommitMarkOfMessage` of each, as adopting does, so a message that only quotes the line, or tells of `alice <alice@zone>`, takes no name), so a newcomer never inherits a removed user's credit,
Zonewiki keeps a draft of theirs, what news they had seen or what they watched (`.zone/drafts/<name>/`, `.zone/seen/<name>.json`, `.zone/watch/<name>.json`; content's `HasLeftDrafts`, `HasSeenFile`, `HasWatchFile`, the files' owner; a link at that name counts wherever it leads; a folder that can't be looked into may hold them, so it takes the name too, logged: `leftStateFiles`),
or a list or a task names them: a list's owners (any owner's list: the shared ones, every space's, each user's), a task's assignee or follower, which is all a member who only read leaves; a closed made space's count too, as it may be opened again, a closed private space's don't, as they are its owner's alone; a task file or a list registry that can't be read may name them, so it takes the name too, logged (`namedInTasks`: `Store.EveryOwner`, `EveryStrict`, `ReadListsStrict`).
An address that got an account meanwhile is refused too ("There is an account with your address already: sign in with it.").
Removing a user keeps their private pages, tasks and lists, and their comments and history, so a stranger signing up under the name would get all of it; an admin may still give the name again (`user add`, an invite).
The private spaces and the home go only when an admin deletes them for good, under **Closed** on **Spaces** (A space deleted for good in `docs/spec/spaces.md`), as `zonewiki user remove` says too.
Then the account is made in the settings file, as theirs in the log: their password's hash, `role` (`signup-role`; nothing for an editor, the default), `email` and, with `signup-approval`, `pending = yes`.
Without approval they are signed in and go to the home page; with it, the page says their account waits for an admin.
Where the host saved the settings file over the new account at that moment, the page says that the account wasn't made and to try again, or, where the file has an error then, that the password may have been set (`linkTookEffect`, `linkRefused`, as for a reset; A change saved over, above);
the link still opens, with the same name too (unless Zonewiki had taken the account up for a moment and made its home, which takes the name), and makes no second account where the first is there after all, as its address is taken then.

The address is kept as the user's `email` in the settings file (out of git, as all account data), shown to admins on the Users tab and by `user list`, and used to tell a second sign-up with it apart.

### Approving sign-ups

With `signup-approval = yes`, a `pending` user is disabled in every way a disabled user is (no sign-in, no session, no MCP token), and the login tells them, with the right password, "Your account waits for an admin of this wiki to approve it."
The Users tab shows them as "Waiting for approval" with an **Approve** button (the Enable route: it takes out `pending` and `disabled`; the log says `approve NAME`); `zonewiki user enable NAME` does the same, and `user list` shows them as waiting.
To turn one down, **Remove** them.
Zonewiki doesn't mail the admins about a waiting account: they see it on the Users tab.

### Sign-up's limits

5 mails per client and 50 in all in an hour (`hourlyCap`, in memory; "Too many sign-ups in the last hour: try again later.", 429), so the form can't flood someone's inbox or the mail server's quota.
A mail that can't be sent (the server down, refusing, no STARTTLS) is logged with why, the link is taken back, and the form says "Zonewiki couldn't send the mail: try again later." (502).

## Signing in

### The login page

The login page asks for the user name or mail address, and the password (`login.html`).
What is typed there with an `@` is a mail address: it names the user whose confirmed address it is (`email`, `UserByEmail`), never an address waiting to be confirmed (`email-pending`); without an `@` it is a user name.
Either is compared in lower case, without surrounding spaces.
The user name stays who one is (sessions, commits, mentions, their folder): the address is only another way to name the account here.
A wrong name, address or password says "Incorrect user name or password." (not which one), keeps what was typed, and costs the same time either way: an unknown name or address is checked against a dummy hash (`Authenticate`), so timing doesn't tell which names or addresses exist.
The dummy hash has a real one's iterations but zeros for salt and key (`dummyHash`), so Zonewiki doesn't spend the 600,000 rounds making it at every start.
Every try checks one password, a disabled or waiting user's too (the check that says "Your account is disabled" is the try's own), so timing doesn't tell which accounts are disabled or wait for approval either.
Wrong tries are throttled per client and the user it tries, by name or by address alike (one count for both; an address that is no user's counts with what is no user name at all, as one account), with a total for the client over every name (`loginThrottle`, Throttling in `docs/spec/security.md`): signing in as oneself clears only one's own count, not the guesses at someone else's password; there is no count for a name over all clients, which would let anyone lock a user out.

### Who is signed in

The user's name is the first line of the user menu ("Signed in as alice", `.menu-who`), and its initial is the menu's button (`.top-user`, the name as its tooltip and in its accessible name), on a phone as on desktop (The Private module and the user menu, below).
From a phone too, then, a group is made, a token made and a password changed: Settings is in the menu.

### Sessions and passwords

The session names its user (`session.User` in the signed cookie, `SignedIn`; The session cookie in `docs/spec/security.md`).
A session must name one of the wiki's users.
So removing a user signs them out.
It also carries a stamp of the password it was signed in with (`session.Pw`, `passwordStamp`: a MAC of the password's hash, which has its own salt): a new password,
or the same one set again,
or a user removed and added again,
ends every session of the old one,
so changing a password is how to sign out a stolen session.
(Sessions from before the stamp count as the old password's: everyone signs in once.)

### Notifications

What Zonewiki tells you by mail is chosen in one place, whatever it is about: the user menu's **Settings**, then the **Notifications** tab (`/notifications`), where the wiki sends mail and has users.
The page has your mail address at the top (Mail addresses, below; with an address there, the form for another is folded behind **Change…**, open again when the form comes back with an error) and under it **Mail me when**, a box a kind of mail, **none ticked until you tick it**:

| Under | Box | The mail |
|-------|-----|----------|
| **Mentions** | someone mentions me (@name), on a page or in a task | Mentions on pages in `docs/spec/navigation.md`, Mail in `docs/spec/tasks.md` |
| **Tasks** | a task is given to me | Mail in `docs/spec/tasks.md` |
| | someone comments on a task I have, gave or follow | there |
| **Each morning** | the day starts: what is new on my tasks, which pages mention me, which pages I watch changed, and what is due today | The morning's mail in `docs/spec/tasks.md`: one mail, and only on a morning that has something |

A box is saved as you tick or untick it, and a line under the boxes says "Saved."; the page stays, with an address or password you are typing.
Only that box is saved: a mail you turned off elsewhere stays off, whatever a page left open still shows, and the other boxes then show what is kept.
A box that couldn't be saved (signed out, say) goes back, and the line says why.
Where no answer came (no connection), it goes back too, and the line says that it isn't known whether it was saved, and to reload the page to see.

The address has its own button, **Save and send the link**.
What you typed there and didn't send:

| You | The address you typed |
|-----|-----------------------|
| **Send the link again** or **Remove my address** | The page asks before it goes |
| **Save and send the link** or **Remove my address**, refused (a wrong password, no mail address) | Still in its field; the password is typed again |

No password is asked again: like watching a page, the choice is yours alone and changes nothing of the wiki.

| | |
|---|---|
| Before your address is confirmed | The boxes are there and can be ticked; the page says "Nothing is sent until you have a confirmed mail address." |
| A viewer | Has two boxes, both about pages: **someone mentions me (@name) on a page**, and under **Each morning** **pages I watch changed, or a page mentions me** (A viewer's morning's mail in `docs/spec/tasks.md`). No task is given to a viewer |
| A shared account | Has the boxes of its role, but not a viewer's: several people sign in to it, and its address is the host's to set (Shared accounts, above) |
| A disabled user, one waiting for approval | No boxes, and no mail |
| Turning a mail off | Untick it; every mail's last line names the page (its link, where the wiki knows its own address: `base-url`) |
| My tasks' settings, a list's settings | Have nothing about mail: a mail is about you, not about a list |

Not built: choosing per page or per list what is mailed.

#### How the page keeps what you entered

`js/notifications.js` posts the one box changed to `/notifications` with `fetch` (`on=KIND` or `off=KIND`), one save at a time, in order.
The answer is the page as it is after, and the boxes with no save of their own to come take their state from it.
It counts as saved only where that page comes back with its boxes; the login page or another answer is said as an error, with the reason it gives, and none in 20 seconds, or a server error without a reason, as not known.
The line is a `role="status"` in the template, empty until the last save under way is answered; it then says "Saved.", or why one of them wasn't, which is scrolled into view.
It keeps a line's room while empty, and that of a longer reason until the page is loaded again, so no box moves under the pointer.
While a save is under way the browser asks before the page is left (`beforeunload`), and the one under way goes on all the same (`keepalive`); ticks still waiting behind it are lost.
The form has `autocomplete="off"`: back in the browser shows what is kept, not what was ticked then.
Without JavaScript the boxes have a **Save** button (in a `<noscript>`), which saves all of them as the page shows them; each form then posts and loads the page anew, and the other's unsaved entries go.
A refused `POST /email` shows the address it came with again (`emailView.Typed`), never the password.

Tests: `tests/e2e/test_settings.py`, `TestMailChoicesTakeOneBoxOrTheWholeForm` and `TestARefusedAddressStaysTyped` in `go/internal/web/email_test.go`.

#### How the choices are kept

`MailKinds` in `go/internal/people/users.go` names the kinds (`assigned`, `mentioned`, `comments`, `digest`), and `MailChoices` says which of them a user can have: all four for one a task can be given to, `mentioned` and `digest` for a viewer who isn't a shared account, none for anyone else.
The kinds turned on are `"mail": ["assigned", "digest"]` in the user's watch file, `.zone/watch/<user>.json`, beside what they watch (Watching pages in `docs/spec/navigation.md`): theirs alone, out of git, the same for a viewer as for an editor (`SetMails`; a file with no watch and no mail is removed).
`mails` is the one question every mail asks before it goes out: the deployment sends mail, the user has a confirmed address, the kind is one of theirs to have, and they turned it on.
So a viewer made an editor keeps the morning's mail and can tick the others, and an editor made a viewer keeps the morning's mail alone, whatever their file still names.
`POST /notifications` (`mailChoicesRoute` in `go/internal/web/email.go`) takes one of two requests: `on=KIND` or `off=KIND`, one kind changed and the others left as they are kept (`SetMail`, under the watch file's lock), or `all` with `mail` once for each box ticked, the whole choice (`SetMails`).
The whole choice passes over what is no kind of the user's, and both drop a kind the file has that the user can't have now: no mail stays on that the page doesn't show.
Any other request is refused (400) and changes nothing: neither field, both, two kinds or one the user can't have; none is ever taken as every mail off.
It is among the writes a viewer may make (`viewerWrites`), and 404 for who has no kind to choose.
Where the user's watch file can't be read nothing is changed or written over (`SetMails` and `SetMail` say so), and the answer is the page with the reason (500), after the whole form with the boxes as they were sent.
The file moves with the wiki: an export takes it along, and an import reads it as anyone's making and keeps the kinds Zonewiki knows (What each user keeps in `docs/spec/deployment.md`).

Tests: `test_the_mail_is_turned_on_and_off_under_notifications` in `tests/test_task_notify.py`, `TestAViewersMorningsMail` in `tests/test_email.py`, `TestAViewersMorningsMail` in `go/internal/news/digest_test.go`, `TestSetMailKeepsTheOtherKinds` in `go/internal/news/watchfile_test.go`, `test_notifications_turn_the_mails_on` in `tests/e2e/test_task_assignee.py`.

### Mail addresses

Zonewiki mails you only what you turn on (Notifications, above), and only at an address you confirmed.
The address is at the top of the **Notifications** tab:

1. Type your address and your password, and click **Save and send the link**.
   The page says "Check your mail", and shows the address as not confirmed yet, with **Send the link again**.
2. Open the link in the mail, signed in as yourself (signed out, the login page comes first and brings you back), and click **Confirm**.
   The page says "Your mail address is confirmed."
3. Tick the mail you want under **Mail me when**, below the address (before or after: nothing goes out until the address is confirmed).

**Remove my address**, with your password, takes the address out: Zonewiki sends you no mail.
A new address takes the place of the one you had at once, also before you confirmed it: what you replaced gets no more mail.

| | |
|---|---|
| Who confirms | The address's owner alone: the link works for the user it was sent for, signed in. An admin who set the address can't confirm it for them |
| How long the link works | A day, and for the address it was sent to alone; a changed address ends it. Confirming uses it up |
| Opening the link | Changes nothing (mail scanners open links): the button confirms |
| An address set by someone else | Not confirmed: an admin's on the Users tab (What an admin changes on a user, above), and one that came with `zonewiki import --users-only`. Its owner confirms as above; after an import by **Send the link again** on their **Notifications** tab |
| An address set on the host | Confirmed: `zonewiki user email`, a hand edit of the settings file (A user's mail address, above) |
| An address from sign-up | Confirmed: the account was made from a link sent to it |
| An address another user has | Is kept as not confirmed, and refused when confirmed ("another user of this wiki has the address … already"): an address is one user's |
| A shared account | Its address is set on the host, as its password (Shared accounts, above) |
| How many links | A wiki mails at most 3 confirmation links a user a day and 10 an hour in all, whoever asks; the page then says none was sent, and **Send the link again** works later |

No mail of any kind goes to an address that isn't confirmed (`Mails` in `go/internal/news/notify.go` asks for `email`, which only a confirmation, sign-up or the host writes).
So a mistyped address, or one typed for someone, gets one mail with a text nobody chose: "Someone, maybe you, gave this address as the mail address of the user bob on Zonewiki …".

#### How an address is kept and confirmed

`go/internal/web/email.go`, `email.html`.
`POST /email` (`email`, `password`; `remove=1` takes it out) checks the password as Change password does, counted against the client like a wrong login, and writes the address, lowercase, as the user's `email-pending` in the settings file, taking `email` out (`setAddress`).
`POST /email/resend` mails the link for the address that waits once more; it takes no password, since it sends what was asked for with one, to the address given then.
The link is `/email/confirm/<token>`, on `base-url`, or where that isn't set on the address the request came in on (which the Host check let in).
The token is when the link ends and a MAC over the user, the address and that time, made with the session key (`confirmToken`, `sign`): Zonewiki keeps nothing for it, and it stops working with the address it names.
`POST /email/confirm/<token>` writes `email` and takes `email-pending` out, as the user's own change in the log (`emailConfirmRoute`), only while they aren't disabled and have the password their request was let in with (403 otherwise).
Where it was saved over the page says so, and the link still works (A change saved over, above).
The links sent are counted in `.zone/confirms` (who for, when and, for a mailed reset link (Forgot your password), its kind; a day back; owner-only, not committed), not in memory: a Zonewiki that sleeps when idle would start the count anew with each start (`countMail`).
A viewer has the tab too: their address is theirs, and nothing of the wiki (`viewerWrites`).
Without mail in the deployment, `/notifications`, `/email` and what is under it are 404.

Tests: `tests/test_email.py` (each door, that no mail goes out before, the link's user and address, the caps), `TestConfirmToken` and `TestCountMail` in `go/internal/web/email_test.go`, `test_users_only_brings_addresses_not_confirmed` in `tests/test_transfer.py`.

### Requiring a mail address

With `require-email = yes` in the settings file, every account of the wiki has a confirmed mail address before it uses the wiki in the browser.
It is for a hosted wiki, whose host turns it on, so that each account can be reached (for a reset, about the wiki); a wiki without it works as without the key.
It is the host's setting, as `hosts` is: an import leaves it in the archive (`HostKeys`), since a host without mail couldn't take it.
It makes every account give an address it can be reached at before it uses the wiki in the browser; it is not an access control.
The assistants' doors stay open by decision: a user without an address can still connect an assistant (a client they register themselves too) and read and write through it over `/mcp`, as much as their role lets them.

Signed in without a confirmed address, you are taken to the **Notifications** tab, which says "Confirm your mail address to go on: this wiki asks every account for one."
Set your address there and confirm it by the link in the mail (Mail addresses, above); from then on the wiki is yours as before.
An invited user, or one made by `zonewiki user add`, has no address yet, and meets this at their first sign-in; sign-up's accounts have theirs already.

| | |
|---|---|
| Who is asked | Every user signed in in the browser whose `email` is empty: editors, viewers and admins alike. An address that waits (`email-pending`) isn't confirmed yet, so it doesn't count |
| Who isn't | A shared account (its address is the host's, Shared accounts, above); assistants over `/mcp` and an MCP token's uploads and downloads, by a token or OAuth (they act for the user, who confirms in the browser); the commands on the host; a wiki not named yet |
| What stays open | The **Notifications** tab (`GET`, `POST /notifications`), `POST /email`, `POST /email/resend`, `/email/confirm/<token>`, signing in and out, **Password** (`GET`, `POST /password`: an account made with a temporary password changes it first), the browser's code and icons (`/public/…`), and OAuth's pages (`/oauth/…`), so an assistant can still be connected; a problem report (`POST /api/report`), where the deployment takes them |
| Everything else | A `GET` or `HEAD` of a page is sent to the **Notifications** tab; any other request (a save, `/api/…`) is refused with 403 and the sentence above |
| The Users tab | Says "no address" in the row of a user who has none confirmed, so an admin sees who will be asked |
| Without mail | Does nothing: the link can't be sent, so no one could confirm an address, and no one is asked (no one is held, the Users tab says "no address" of no one). Whether the deployment has mail (`ZONE_SMTP_HOST`, or `ZONE_MAIL_SPOOL`) only the running Zonewiki knows: it starts with the setting and takes a reload that turns it on, and says in the log that it does nothing without mail (at the start, and at a reload where why it does nothing changed: off before, or not named before). The commands take it and show it as any setting (`zonewiki config set require-email yes`, `zonewiki config check`, every other write of the file), so a host's one-off command needs no mail environment. The running Zonewiki has no form for it, so it is set only in the file or by the commands |
| Not named yet | Does nothing: a wiki not named yet has no one to ask; the start, and a reload that turns it on, say so in the log, and once the first users come that it does nothing without mail where there is none |
| Without `base-url` | Works: the link is on the address the request came in on, as every confirmation link (How an address is kept and confirmed, above) |

#### How the address is required

`emailGate` in `go/internal/web/server.go` runs for every request, after `checks` has found its session: a request with a session's user who `NeedsEmail` (below) and whose route isn't in `emailExempt` is answered there, before the route runs.
So a new route is closed to them until it is listed (fail closed).
What needs no login (`authExempt`: `/login`, `/logout`, `/mcp`, `/public/…`, OAuth's calls) never has a session's user, and a request with an MCP token (`byToken`) is let through.
The refusal is `MsgEmailRequired` (`go/internal/wiki/messages.go`).
Who is asked is one question, `NeedsEmail` (`go/internal/store/config.go`), which asks whether the deployment has mail too: the gate, the Notifications tab and the Users tab ask it, so without mail the setting holds no one.
The start, and a reload where why it does nothing changed, log that it does nothing without mail, or before the wiki is named (`WarnRequireEmailIdle`, in `tookRest`, once the file is taken); no write asks for mail, neither the commands' (`SaveConfig`) nor the running Zonewiki's.

Tests: `tests/test_require_email.py`; `TestRequireEmail…` in `go/internal/wiki`, `go/internal/web` and `go/` (the commands).

### Change password

`GET`/`POST /password` (`go/internal/web/password.go`, `password.html`): whoever is signed in sets a new password in the browser, without a shell on the host.
It is the **Password** tab of the user menu's **Settings** (The settings pages in `docs/spec/navigation.md`) and changes the password of whoever is signed in, never another user's (no field names one; an admin gives someone else a reset link).
The shortcuts dialog (`?`) links to it too, which is how a phone reaches it.
A request with no user of the settings behind it (`passwordOwner`: a name since removed) gets a 404, and a write for no name is refused.
A viewer may change theirs (`viewerWrites`).
A shared account's isn't changed here: the page says so and has no form (Shared accounts, above).

The form takes the password you have (`current`) and the new one twice (`password`, `again`; at least 8 characters, `PasswordMin`).
The password you have is asked for because a session someone else got hold of (an unlocked laptop, a copied cookie) mustn't be enough to take the account over.
A wrong one changes nothing (**403** "Incorrect password: nothing was changed.") and counts against the client as a wrong login does (`loginThrottle`: **429** with the wait), so the page guesses a password no faster than the login page.
A new one too short or typed two ways ("The new passwords differ.") is refused too (403).
One no longer theirs as the change is written (a new password was set, or they were disabled, while the form was on its way) is answered as a wrong one, changes nothing and gives no session (`passwordStill`, which `POST /email` and a new MCP token ask too).
A user removed meanwhile, or a wiki that got users meanwhile, is a 409 ("there is no user … any more.", "this wiki has users now: sign in again.").

The new password's hash goes into the settings file the way the admin page writes it (`ChangeSettings`; logged with who changed it).
Where it was saved over the page says so and this session stays as it was (A change saved over, above).
Every other session of the old password ends (the stamp above);
the session it was changed in goes on, as the same session with the new stamp (its id kept, so Sign out still ends it everywhere), and the page says "Your password is changed" (`303` to `/password?done`).
The MCP token, the connections and the share links are left as they are: an assistant stays connected (revoke the token, end a connection, on Connect an assistant).
Only while a reset link for the user is open do their connections and share links end with the old password (A reset cut short, above).
Tests: `tests/test_password.py`, and from the menu in a browser in `tests/e2e/test_private.py`.

### How a request knows its user

The request checks (`checks` in `go/internal/web/server.go`) put the session's user into the request's context (`withUser`), `userOf(r)` reads it, and `newReq` keeps it as `rq.User`.
"" means no one signed in.

## MCP

`/mcp` takes any user's token (`mcp-token` in their section) and the tools run as that user (`mcpAuthorized` returns the user, `callMCPTool` passes it to every tool).
Their token that only reads (`mcp-read-token`) is taken the same way, and its tools change nothing (A token that only reads in `docs/spec/mcp.md`).
A user's assistant can also sign in through the browser (OAuth): the user allows it, and it gets a connection of its own, listed on Connect an assistant (Connecting with OAuth in `docs/spec/mcp.md`).
A call without a token is a 401 that says where to sign in (with `mcp-oauth = no`: `/mcp` is off, 403, while no user has a token); a wrong token is a 401 and throttled as before (`docs/spec/mcp.md`).
A user makes and revokes their own token in the browser, on **Connect an assistant**, which the user menu's **Settings** opens (`/assistant`, with their password; `docs/spec/mcp.md`); `zonewiki user token NAME` does it on the host, for any user.

An assistant sees and changes what its user does in the browser, no more (`docs/spec/mcp.md` has the tools).

### Another user's private page is no page

`read_page`, `edit_page`, `append_to_page`, `rename_page`, `delete_page`, `file_note` answer "No page …" for it, as for a page that doesn't exist (`mcpPageSlug(raw, user)`, `existingPage`).
A new slug in `~/` outside your own folder (`write_page`, a rename's or a restore's target, `history` or `read_guides` of a page there) is refused with "of ~/,
only your own folder ~/<you>/home/ is yours to read or write"
(with other private spaces "only your own folders ~/<you>/home/, ~/<you>/journal/ are yours to read or write"; "yours to read" alone to a viewer and a connection that only reads),
whether or not anything is there (`newSlug(raw, user)`, `NotYours`).
`rename_page` of a folder holding pages you may not move moves nothing.

### What an assistant's lists leave out

Lists and searches leave out another user's private pages (`VisiblePages(user)`, `VisibleSlugs`): `list_pages` (and its link counts),
`search_wiki` (`Retrieve(rq, …)` filters before the limit),
`grep_wiki` (`GrepPages` takes the visible slugs; the hits are counted after),
`check_links`,
read_page's "Broken links" and the "new links point to pages that don't exist" note of every write (a link into another user's folder is never reported broken, whether or not the page is there, and never suggested: `missingLinks`, else "no such page" would tell which private pages exist),
`list_tags`,
`replace_in_pages` (matches and changes only pages you may change),
read_page's Linked from and Related,
delete_page's "still link to it",
write_page's similar pages,
create_task's tag hints.

### An assistant's history

`history` of a page lists it as `PageLog` gives it (versions from before a page was yours are left out; those from before `spaces/` as History from before spaces/ says, a page whose past alone is yours with its versions, which `restore_page` doesn't bring back);
recent changes (`history` without a slug) show of each commit only the files you may see and leave out a commit with none of them, asking git for more until `limit` are found (`GitLogAll(…, see)`);
the uncommitted files likewise.
A commit message naming another user's private page (`Promote ~/alice/home/…_idea to main/idea`) names it "a private page" (`HideCommitNames`), here and in the browser's history, whole whatever its name holds (What a commit message names in `docs/spec/security.md`); a commit made by hand reads as written to who reads its whole repository (What a commit says to whom in `docs/spec/rendering.md`).
`restore_page` takes only versions `PageLog` lists.

### An assistant's notes and guides

Notes from `write_page` with `note` go to your folder (its guides apply: `checkGuides` with `~/<you>/home/note`).
A `CLAUDE.md`/`AGENTS.md` in another user's folder isn't a guide for you (`folderGuides(slug, user)`, `CanSee`), not listed in read_guides' description (`toolList(user)`), and a line `@other.md` in a guide stays a line: the page it names isn't given with it, whoever sees that page (Folder guides in `docs/spec/mcp.md`).

### An assistant's tasks

The tasks tools see the shared tasks and the user's own private ones (Private tasks below): another user's private task is "No task with id …" to `update_task`,
absent from `search_tasks`,
`list_tags`' counts,
`search_wiki`,
read_page's `[[task:…]]` list ("no such task") and create_task's tag hints.
`create_task` and `update_task` take `list`: a task in one of the user's private lists is theirs alone, any other shared;
`create_task` without it puts the task in the user's Inbox, as `c t` does, where it is theirs alone.
A task with an assignee needs a shared list: without one `create_task` is a tool error that names the shared lists to pass (or, with none, says to make one with `create_task_list`).
`update_task` shares a private task as it moves any task to another space, asked first: the refusal of its first try says the question, and `confirm` with the second is the yes; it never takes a shared one into a private list or the Inbox.
`private` is no argument (the tool says to give `list`).
The task text says "private" among its facts.

## Private pages

Pages in `~/<name>/` (and its subfolders) are that user's: only they see and change them.

### Making a private page

Make one from a link to it (`[[diary]]` on one of your private pages: the missing link opens its editor), by moving a note there (Move to wiki, folder `~/alice/home`), or by linking to it from a private page (A new shared page from a private page, below);
on a private page `[[` completion offers a new private page (Wikilink autocomplete in `docs/spec/editor.md`);
`/new` (the form without JavaScript) has a **Private** box too (`private=1` puts the slug in your folder; the box shows only to a signed-in user).
Rename it out of the folder, or use **Make shared…** in its ⋯ menu, to share it.

**A shared page is made private by a move into your folder**, asked first, as any move to another space is (Who may move a page to another space, below): the question names who will no longer see it, and the links to it on their pages read as links to a page that isn't there.
A new page is made private from the start.

### Private home

`/private` opens `~/<you>/home/index` (`go/internal/web/privateweb.go`),
the hub of your own sub-wiki,
and makes it on the first visit from a small template (a heading, `# Private` or the title you gave the space, a line that the pages in your private folder are hidden from the other users of this wiki, a `## Links` heading; committed in your name, `Create ~/<you>/home/index`).
It is an ordinary page: edit it, link your private pages from it (a missing `[[link]]` on it opens the editor), put what you like on it.
Like the wiki's own `index`, it can't be renamed or deleted (`IsProtected`: 400 in the routes, "can't be …" from `rename_page` and `delete_page`); should it vanish anyway, `/private` makes it again.
Signed out it goes to the login; a viewer has no private home (404); a wiki not named yet has none either (404), and what lies in `~/<x>/` is no one's until a user `<x>` is added.

### The Private module and the user menu

**Private** is a module (Modules in `docs/spec/navigation.md`): the first line of the sidebar's section Spaces, called by the space's title, its icon a filled lock (The Private line there), and a tab on phones; **g p** goes to Private home.
Private views (a page in your folder, the home included, and a page of any of your private spaces) make it current, notes make Notes current.
Private spaces besides the personal one have lines under it (Where private spaces appear in `docs/spec/spaces.md`).

**The user menu** holds who is signed in and **Sign out**, on every screen.
It opens from the **user button** (`.top-user`, a round initial with the name as its tooltip) at the sidebar's foot; on a phone at the right end of the breadcrumb's row, after the bell.

### The lock

A private page says **Private: only you see this page.** beside a lock in the row above its title (`.page-seen`, the file row's first thing, in the view and the editor), and shows the lock (`.lock`) in the search modal's page list (`private` in `/api/pages-list`) and on its search results (before the result's meta, `ResultMeta`); shared pages show none.
The lock marks a private space and nothing else: the row says **Private: only you see this page.** in the personal space, whatever its title, and **title: only you see this page.** in another private space, and a made space that so far holds only you keeps the people (The mark and the Spaces line in `docs/spec/spaces.md`).
**Who sees a page that isn't everyone's is said in words**, on every screen, with no hover needed: a lock and "Private: only you see this page.", people and "Dev team: anna and bo see this page.", a link to the space's home; more than three people are said by their number ("Dev team: 8 people see this page."), and only their names wait for a hover.

### Make shared

**Make shared…** (the ⋯ menu of your own private page, `ShareTargets` in `go/internal/spaces/spacemoves.go`, `#page-privacy-dialog`) moves it out of your folder (`~/alice/home/notes/x` → `main/notes/x`).
In a group, the entry is **Move to space…** and offers your groups' folders too (Move to space… under Group pages, below).
The dialog says where it goes and that everyone who uses the wiki then sees and changes it,
and submits the ordinary rename (`POST /rename/<slug>` with `from=page`: links re-point on the pages and in the tasks whose readers all see where it went (Links in `docs/spec/editor.md`), the uploads it shows of the space it leaves are copied to `main/_assets/` (What a move takes along in `docs/spec/spaces.md`), one commit `Rename <old> to <new>`; a refusal comes back in the Rename dialog; a place whose name is taken isn't offered).
Not offered for a shared page, another user's page, the wiki's home or a private home, or a note (Move to wiki takes those out of the folder).
Links never have to be unlinked: they follow on every page and in every task whose readers all see where the page went, so a move *out* of a private folder re-points the links of the shared pages that linked to it (marked 🔒 for you, below) and those on your own pages and in your tasks, in the rename's one commit (Who may move a page to another space, below).

### Links to and from private pages

**A link from a shared page to your private page** (typed or pasted) is allowed, but marked for you (`.wikilink-private`: a lock after it, tooltip "Links to a private page: others see plain text"; the live preview too): other users see plain text there.
`[[` completion on a shared page, and in a shared task's title or notes, doesn't offer your private pages (a private task's does).

#### A new shared page from a private page

A bare link on a private page names a page of that private space (A new page from a link in `docs/spec/spaces.md`), so of its links only one that names the main space (`[[/main/idea]]`) leads to a new shared page.
Such a link to a page that isn't there is marked (`missingLink` in `go/internal/web/render.go`; `.wikilink-shared-new`: a globe after it, tooltip "Creates a shared page";
the live preview marks them too, the editor sending `?page=` to `/api/preview`) and carries `?from=private`, `?from=private:<name>` on a page of another private space (`/page/main/<slug>?from=private`, kept by the redirect to `/edit/main/<slug>?from=private`).
It doesn't say which page it is on, so that editor (a new page only) shows a note above the text, **🌐 This new page is shared: everyone who uses the wiki will see it.**, says "For a private page, link to `[[/~/<you>/home/<name>]]` instead." (in a private space, its folder; the link leads there from any page) and offers **Keep shared** (just dismisses it, not remembered, and gives the text the keys back).
No note when the page is private already or a private page of that name exists.

### Notes are private

The New note dialog says "New private note" and "Only you see it, until you move it to the wiki";
a new note goes to the top of your folder, `~/<you>/home/<timestamp>_<name>` (`CreateQuicknote`, `PrivateFolder`);
Notes lists only yours, under a lock like a private page (an empty Notes says "Notes are private: only you see them, until you move one to the wiki"; `ListQuicknote`, `InQuicknote`; so do Notes filter and `list_pages`/`search_wiki` with `notes`).
A dated page at the top level from an older Zonewiki (a note then) is an ordinary main-space page: who reads it doesn't change; it opens by its link, shows in search and the page list, can be watched and moved into a space (Rename, Make private), but is in no one's Notes, and Move to wiki and Append to page no longer apply to it.
Move to wiki and Append to page take a note out of your folder (to the folder you name, the main space by default; to the page); out of your folder it is a move to another space, asked first (Who may move a page to another space, below).
`IsQuicknote` takes a note at the top of a user's folder only (not deeper, not in no one's folder, not at the top level); Zonewiki itself and a visitor have no notes, and make none (`CreateQuicknote` refuses who has no private folder).

### Private uploads

Uploads for a private page are private: the editor sends the page's slug with an upload (`page`, `markdownEditor`'s `page` option), and a file for a page in your own folder is kept in `~/<you>/home/_assets/` (`Place.Uploads`; URL `/spaces/~<you>/_assets/<file>`, the personal space's name and the uploads' folder in it);
a shared page's uploads go to `main/_assets/`.
A file sent for a page in a place that isn't yours (another user's private folder, a group's you aren't in, the main space when you aren't in it, one your assistant's connection wasn't given) is refused, 404 with which folders are yours (`UploadPlace`), whether or not the page is there: kept anywhere else it would be seen by others than whoever sent it for that page meant.
`GET /_assets/<file>` serves `main/_assets/<file>` (a file straight in it, no subfolder), and `GET /spaces/~<user>/_assets/<file>` and a private space's `GET /spaces/~<user>/<name>/_assets/<file>` only to that user (404 for anyone else, and for any other subfolder; `serveUpload`, the one handler of every upload's address, takes the `~` as written or as `%7E`), and so do the same files' `/uploads/~<user>/<file>` and `/uploads/~<user>/<name>/<file>` (Uploads in `docs/spec/routes.md`).

What a page that moves to another space does with the uploads it shows is said once, for every kind of space: What a move takes along in `docs/spec/spaces.md`.

### What "private" means

Hidden inside Zonewiki, from other users and their assistants.
Not encrypted, and not hidden from whoever has the wiki's folder or its git repository: the files, their history and a git remote hold everything.
Search finds your private pages for you alone, and another user's words take no part in your ranking, nor in what a typo matches (Who searches what in `docs/spec/search.md`).
The query log (`query-log`) is the wiki owner's file in `.zone/`, never shown in Zonewiki: it holds every user's queries and the private pages they found.
In a wiki not named yet `spaces/` is `spaces/` all the same, and what lies there no one's (`PlaceOf` asks no user count).

### How private pages are kept

**The rule lives in one place** (the access code: `go/internal/access/place.go`, `go/internal/access/membership.go`, `go/internal/access/access.go`): `PlaceOf(slug)` (the page's place: everyone's, one user's, a group's or no one's; `Sees`, `Own`, and `Within`: whoever sees this place sees that one, which a link's mark and a move ask),
`CanSee(user, slug)`,
`CanWrite(user, slug)` (the same pages: everything shared is editable),
`CanSeePath(user, rel)` for files as git names them (pages, a user's uploads and tasks in `~/<user>/home/_assets/` and `_tasks/`, which the private folder covers, and a group's pages and uploads in `<group>/`: Group pages, below),
`CanSeeInHistory(user, rel)` for what the doors that read the past alone read (History from before spaces/, below).
A space's, a user's and a private space's folder is read only as spelled (`place.StoreOf`), their names all lower case, so `DEV/x` and `~/Alice/home/x` are no one's; a name that differs in case alone from a taken one is taken all the same (`SpaceNameTaken`, a sign-up's check).
A path is judged only where it is clean (`dev/../main/x` is no one's):
a page is opened only by the path it was judged by, never through a symlink nor by a name the file system reads as another (A page is the file its name says in `docs/spec/security.md`).

**The users' folders are in `~/`**: `~/alice/` holds the user alice's spaces, a folder and repository each, her personal space's in `~/alice/home/`; `alice/` is the folder of a made space alice (Group pages, below), never the user's: no space's name starts with `~`, so the two are never taken for each other.
In formats 1 to 3 the whole wiki is one repository, and they are in `spaces/~/`, beside the made spaces' folders in `spaces/` (How big a wiki can be in `docs/spec/deployment.md` says why).
`~` itself is no place: what lies straight in it (`~/x.md`), or in a folder of no user, is no one's, and so is what lies in a user's folder outside their spaces (`~/alice/x.md`); the folders offered for a page (Move to wiki, New page) show only the asker's own there.
A page's name holds `~` nowhere else: it stands only first, as the whole of that name, with a user's name after it (`UserMarkPlaced` in `go/internal/place/folders.go`); `place.Slug` (and `slugOf` in `public/js/mdtext.js`) keeps it only in the name of a user's space, `SafePath` opens no other such name, and `IterPages` lists none.
So `~alice/x` names no page: it is refused by its name alone, the same to everyone and whatever lies there, as `notes/~x` is; no spelling of it leads to `~/alice/`.
The refusal says so, of the name alone (`NameRefusedIn`, `msgPageNameTilde`): a page or folder can't have a `~` in its name, and a personal space's pages are in `~/<name>/home/`; a page's routes (its view, history, versions and their diffs: a 400 before whose the page is is asked), a rename or a folder's move, and an assistant's tools say it alike.
Nor does the users' folder hide a name that would be refused without it: a name in `~/` that starts with `_` or `.` is no user's, so `~/_visitor/x` is no page's name, no file in a hidden folder in it is seen (`CanSeePath`), and the task store reads no such folder as a user's.
A page or a folder named so anyway, as an earlier Zonewiki let it be (`notes/a~b.md`, `~drafts/`, `private/alice/~scratch.md`, which Zonewiki 0.8's move into `spaces/` took along as `spaces/~/alice/~scratch.md`), stays on disk and in git, but Zonewiki lists, opens and searches none of it, nor re-points the links on it.
So a start names them in one line of its log, named or not (`StrayMarks`, `StrayMarksLine`): each by its path as on disk, a page's file or a folder that holds pages (once, with `/`, not what lies in it), the first 20 and how many more, never a page's text; Zonewiki's own folders (`_…`, `.…`) aren't looked in.
The line says what to do: rename each without the `~`, and re-point the links to it by hand; or, while the wiki is in a format before 2 (not named yet, or not yet moved), rename it first in an earlier Zonewiki, which re-points them.
It is what `IterPages`' walk skips, handed back (`WalkPages`): the start walks the wiki nowhere else, and the walk reads only the folders' lists (about 40 ms for 50,000 pages).

**No one's pages**: what lies in no space's folder (a page straight at the wiki's top or in `~/`, the folder of a user no longer there, a folder in another case than the space's name, `Dev/`) is seen by no one, and so is a space's folder whose file isn't there or can't be read;
Zonewiki logs each folder in `~/` of no user when it starts (`StrayPrivate`), and the admin page's Users tab names them (Managing users, above), so the admin can move them.
A user's private space without its file isn't among them: an admin is told no name of a private space.
So is what lies in a folder `spaces/` at the top. `private/` and `groups/` there, the folders a user's and a group's pages were kept in before `spaces/`, are the main space's (in format 4 `main/private/` and `main/groups/`) (History from before spaces/, below).

**Opening another user's page** (view, editor, history, a version, a diff, the search preview) is a 404, the same as for a page that doesn't exist, for every slug in their folder (`refusePage`; No such page in `docs/spec/routes.md`), so it doesn't tell what exists there.
Sharing mode's "Hidden page" stays for pages `noshare` hides.

**Changing another user's page** is refused the same way, 404 (`CanWrite`; `refuseWrite` in the routes): save and auto-save, new page, rename, delete, restore a version, toggle a checkbox; committing one of their files is a 400 "File is not uncommitted", as for a file with nothing to commit (`visibleUncommitted`).
Renaming a page *into* another user's folder goes back to the dialog with an error ("that folder is in no space of yours"), as does Move to wiki into one; Append to page and Move to wiki's "Link from" take only pages you may change ("There is no page …").
Renaming a shared page to another shared place re-points the links on the pages and in the tasks of the main space, of every personal space and of each space whose members all see the main space, those of the main space you write in the rename's commit and the others in Zonewiki's right after it (Links in `docs/spec/editor.md`); renaming one into your private folder is a move to another space, asked first (Who may move a page to another space, below).

**Everywhere else** another user's private pages are left out as sharing mode leaves out pages not for sharing (`HiddenPage(rq, slug)`, which checks both; see Sharing mode in `docs/spec/navigation.md`): search,
the search modal's list,
Notes,
Deleted Pages,
the uncommitted list,
Backlinks,
Links to,
Related,
folder suggestions,
link counts (the search modal's, "unlinked" in search: `AllBacklinkCounts(rq)` counts links only from pages you may see);
a wikilink to one renders as its words without a link.

**History and commits**: a page's history, its versions and diffs start where it came into its space, so what a private page said before it was shared is in none of them, for its user neither (Renames in the history in `docs/spec/rendering.md`; `TestEveryMoveToAnotherSpaceStartsTheHistory`).
The uncommitted list shows, and Commit all commits, only files you may see (`visibleUncommitted`): another user's draft stays uncommitted until they commit it.
A commit puts a page's text in the history under a name, so it is a write: a page you may not write (a guide, for an editor), or any other file of a space you read alone (an upload, a task's file), is not yours to commit (`mayCommit`): Commit answers 403 with why, and Commit all leaves it.

### History from before spaces/

Before `spaces/`, Zonewiki 0.7 kept a user's pages in `private/<user>/` and a group's in `groups/<group>/`.
**What the history holds in `private/` and `groups/` is read as any main-space path**: no user's or space's past, whatever the name, and no name check asks for it (`HistoryPlaceOf` is `PlaceOf`'s there).
`HistoryPlaceOf(rel)` in `go/internal/access/place.go` gives the place a path's history belongs to (`PlaceOf`'s everywhere else), and `CanSeeInHistory(user, rel)` in `go/internal/access/seenpaths.go` asks it as `CanSeePath` asks `PlaceOf`.
Each space's history is its own repository's, and a path is read in it as spelled, by the folder it starts with (`HistoryPlaceOf`): `dev/x` is dev's, `main/x` the main space's, and `Dev/x`, or a path in no space's folder, no one's.
What the history holds in `~/<you>/home/` or in an open private space of yours is yours alone; a user's who is no longer there is no one's.
Where that private space's file is no longer there its past is no one's, yours neither, as a closed one's: on git the folder's repository is no space's then and isn't read, and the SQLite store, which still holds it, shows it to nobody (A private space's file in `docs/spec/spaces.md`).
So nothing in `spaces/` is anyone's there, and what was in `private/` or `groups/` is the main space's, in `main/private/` and `main/groups/`.

**Only the doors that read the past ask it**: a page's history (`PageLog`), a version, a diff, Changes and the MCP tool `history` (a commit's files, `WikiChanges`), the names in a commit's message (`HideCommitNames`: a path is named to who reads it in the history; to anyone else "a group's page" in any made space's folder, "a task's file", and "a private page" anywhere else, a main-space path hidden from anyone outside the main space, a visitor or a connection too), Deleted Pages and the news of a watched page (`changesSince`).
**What lies in `private/` or `groups/` now is the main space's** too (in format 4 `main/private/` and `main/groups/`): every door to what is on disk asks `CanSeePath` (a page's view and editor, search, grep, the uncommitted list and Commit all, uploads, guides, watching), and what rewrites pages wherever they are (links re-pointed for a rename, a folder's move, a note appended, a group renamed or ended; a tag or a list renamed in embeds) rewrites them as any main-space page.
A no one's page (`~/<removed user>/`) is rewritten only by what rewrites every space (a tag's rename), never by a move, whose links follow only where someone reads (`ReadByNoOne`).
A page's history, versions and diffs are read by who sees the page (`SeesPast`: `FindsPast`, and not hidden in this response, `PastHiddenTold`; of the wiki's guide fewer than read it): for a page's name `HistoryPlaceOf` names a place of the same people as `PlaceOf`, and `CanSeeInHistory` asks no more than `CanSee` (a task's file, whose past is read apart, is never a page), so no page is seen in its past alone.
**Restoring a page in `private/` or `groups/`, or undoing a change there, goes through as for any main-space page**: Restore is offered to who writes there (`NoRestoreWhy` asks `PlaceOf`), and an undo is judged on what lies there now (`undoable`, `UndoChangesOp` ask `CanSeePath`).
A page moved within its space is restored where it is now to a version from before its move, as any other.
**No name inherits the past in `spaces/`**: a sign-up's name is taken while the history holds the user's folder in `spaces/`, or one lies there (`userNameHasHistory`; a removed user's home does even if they never wrote, as it is made with the user): in the history in any ASCII case, as git's icase finds a path, and on disk in any case (`FolderLies`; a folder on the way that can't be listed holds it), or a commit names the user as its author or co-writer (`authoredBy`).
In format 4 the folder asked is `~/<user>/` (`PrivateStoresFolder`), so a private space left there alone, a file, a link or an empty folder takes the name too, whether a store keeps it or not (`PlaceOnDisk`; `TestANameWhosePrivateSpaceIsLeftIsNoNewUsers`); the SQLite store asks its database, no disk.
The folder of their private spaces' files, `.zone/spaces/~<user>/`, takes the name as well, in any case, readable or not, on every store (`HasPrivateSpaceFiles`): a private space never written to has no other.
**A history git can't read counts as one that holds the name** (`HistoryHas`), but in a repository with no commit yet: a log git couldn't give (a timeout, a broken object), a `.git` that can't be looked at (no permission), a `.git` gone from under the running server after its start found or made it, or a store that couldn't be opened, is no proof of no past, so the name is taken for a sign-up, as a space's name is (A space's name, below); a closed space known never to have had a repository is left out where the whole history is asked (A repository per space in `docs/spec/deployment.md`).
Only a folder with no `.git` where none was set up (`store.NoRepository`: a command such as `zonewiki space add` before the first start) has no repository, and so no past: the git store's `Log` answers no version there, no error.
The SQLite store's history is asked the same way (`HistoryHas` asks any store's `Log`), so a name its versions hold is taken there too.
A space whose `.git` is gone is closed, no start makes it a new one (A repository per space in `docs/spec/deployment.md`); where it is given up by hand (Zonewiki stopped, its line taken out of `.zone/repos`, its folder moved away), the next start begins a new, empty history where the settings still list the space: a removed user's or space's name whose folder is gone and that only the old history held is free again.
A group's name needs no such check: what the history holds in `<name>/` (in formats 1 to 3 `spaces/<name>/`) is read by who is in the made space of that name (`HistoryPlaceOf`), and a new group is in no space until a list names it (Entries that name no one, in Group pages below).

### Tests of private pages

`tests/test_privacy.py` gives alice a private page (committed, deleted, uncommitted),
a note,
an upload,
her own private list, pinned,
and private tasks (open, closed, archived; one a shared page refers to with `[[task:…]]`),
holding a word no response to bob may contain.
`tests/test_places.py` probes every route and MCP read tool as bob,
and every write route and MCP write tool (her files and the commits must stay as they were);
a route Zonewiki registers, and an MCP tool, must be probed or listed as exempt there (`test_every_route_is_covered`, `test_every_tool_is_covered`).
Further tests in `tests/test_privacy.py` cover what alice does with her own (notes, uploads, a new private page, history, Commit all, private tasks and their defaults); the Go tests in `go/internal/access/privatetasks_test.go` the per-user task files.

## Group pages

Pages in `<name>/` (and its subfolders) are the made space's of that name: whoever its member list takes in sees and changes them, and to anyone else there is no such page, as with another user's private page.
A group has no folder of its own: what this section calls a group's folder is a space whose list names the group, as Zonewiki 0.8's move into `spaces/` wrote one for each group's folder (`@<group>:writes`, and the group's owners as its owners), so whoever is in the group sees and changes its pages (A space's member list, below).
A team inside a larger wiki keeps there what only the team should read.

### Using a group's folder

A group's people are in a space once its member list names the group (a group can be made of other groups, so a space naming `@product` is for whoever is in dev or in design: Groups, above); making a group writes no list: a space's owners name the group under Manage… on Spaces (Making and managing a space, below).
Then `dev/` is theirs: make a page there from a link on one of its pages (`[[` offers "New page for @dev"; a bare link to a page there isn't leads to a new page of @dev),
by sharing one of your private pages with it (Move to space…),
or through an assistant (`write_page` with that slug).
New list… with For at the space (`/tasks?newlist_for=@dev`) starts a list there.
There is nothing to set up for the folder itself: it is the space's whether or not a page is in it yet.

### A group's home

The way in (`go/internal/web/privateweb.go`) is a line of the sidebar, for whoever is in a made space (Modules in `docs/spec/navigation.md`; **g g**): called by the space's title, one for each space, or for some of them (The Spaces line in `docs/spec/navigation.md`), and with several, at the section's heading, the list that pins them, which leads to Spaces.
`/groups/<name>` opens the home of the made space of that name, `<name>/index` (`GroupPlace`: a space's name only, so `/groups/~alice` is a 404 and writes nothing; a group with no space of its name gets a 404 as anything outside the asker's spaces does), and makes it on the first visit of someone in the space who may write, from a small template (`# ` and the space's title, a line in italics that asks what the space is for, a team or a project, a line that its pages are seen by its members, a `## Links` heading; committed in their name, `Create dev/index`; `SpaceHomeText`).
It is an ordinary page of the group; like the wiki's home and a private one it can't be renamed or deleted (`IsGroupHome`, `IsProtected`).
To anyone not in the group the address is a 404 that makes nothing, and so it is to a member who may not write (a viewer) while the home isn't made yet.

`/groups` lists your groups, those you are in and those you own: who is in each and by which way (the people it is named on, then each group it includes with that group's people: "anna, and everyone in dev (alice, carol)"; by name up to eight, a larger one by its number, "23 people (everyone in dev and design, and 2 named on it)"), its owners, the spaces naming it that you are in;
and it is where a group is made, managed and renamed (A group of your own, above).
It links to no folder or page, and for an admin names the made spaces' folders that **no one sees** (`StraySpaces`: no file, one that can't be read, or a list that takes in no one, as a group nobody is in).

### Who sees a group's folder

Whom the space's member list takes in now (`PlaceOf` in `go/internal/access/place.go`, `Sees` in `go/internal/access/membership.go`): for a group's folder, the group's members (`MemberOf(user, group)`) and the owners the list names.
Put in the group, you see its folder at your next request; taken out, or disabled, you no longer do.
**An admin is no member by being admin** and sees nothing of the folder, as an admin sees no private page, unless the list names them, `admins` or a group they are in; they can put themselves on the list or in a group it names, which its members see where its row on Spaces unfolds (Making and managing a space, below).
A viewer in it reads and changes nothing.
A visitor of a public wiki is in no made space.

**To anyone else it isn't there**: opening or changing a page of the group (view, editor, history, a version, a diff, the preview, a save, a rename, a delete, a restore) is a 404, as for no page at all, by every route and MCP tool.
Its pages are left out of search, the page list, Deleted Pages, the uncommitted list, Backlinks, Links to and Related, and a link to one renders as its words; a commit message that names one says "a group's page" (`HideCommitNames`).
What the history holds in `groups/<group>/` from before `spaces/` is read as any main-space path (History from before spaces/, in Private pages above).
A rename or a new page aimed at a group you aren't in is refused with "that folder is in no space of yours", the words for every folder of a place you aren't in (another user's, a space's, one there is none of), which say nothing of whether there is such a group.

**The folder is its space's whoever is in it**: `nobody/`, whose list takes in no one (no file, a file that can't be read, a group nobody is in), is seen by no one, and so is anything at the wiki's top outside `main/`, `~/` and a space's folder (a page straight there, a folder no space can be named as: `private/`, `everyone/`, `admins/`, `shared/`, `spaces/`, `Dev/`).
Zonewiki logs each folder a space could have that no one sees when it starts (`StraySpaces`; a user's folder of no user is `StrayPrivate`'s).
So emptying a group never publishes its pages, and what is shared doesn't depend on who is in which group.
A wiki that already had folders beside `main/` when it got users (`dev/`, `~/<x>/`) finds what is in them seen only by the users of those names and the spaces whose file is there, or by no one: move them out on disk, or give the folder a space's file.
Before naming, such a wiki's start says each in the server's log (`StraySpaces`, `StrayPrivate`: a folder `~/<x>/` becomes the user `<x>`'s once one is added, though others may have written it), for whoever runs the server; neither `/setup` nor `zonewiki user add` says it, and the naming refuses none. A wiki's top or a `~/` that can't be listed is said in the log, never read as empty.

### A space's member list

Who is in a made space, the folder `<name>/`, is the file `.zone/spaces/<name>`, out of git with the settings file (`go/internal/access/spacefile.go`):

```ini
title = Recipes
members = @family:writes, bob:writes, anna:owns
```

| Key | Says | Values |
|-----|------|--------|
| `members` | who is in it and as what | entries, commas between them; none: no one |
| `title` | what it is called | a line; its name when unset |
| `ended` | the space is closed: kept with everything in it, opened by nobody until it is reopened, its name taken (A space closed, below); `erased`: deleted for good, nothing else in the file read, there to nobody, its name taken; any other word: a file that can't be read | `yes`/`no`/`erased` |
| `lists` | nothing: a line 0.10.0 writes for a space deleted for good, read nowhere | anything |
| `listed` | its name, title and owners are shown to every user (A listed space, below); never the main space's | `yes`/`no`; none: no |
| `archived` | the space is archived: read by its members, every entry as if it read alone, managed by its owners (A space archived, below); never the main space's | `yes`/`no` |

| Entry | Takes in |
|-------|----------|
| `anna` | that user |
| `@family` | whoever is in the group, a group made of groups counted through (`MemberOf`) |
| `everyone` | every user of the wiki, those who join later too; never a visitor of a public wiki |
| `admins` | whoever has the admin role |

Each entry has a role, `:reads`, `:writes` (also when none is said) or `:owns`; who is taken in by several entries has the highest of their roles, so who reads by one entry and writes through a group writes.
Who reads a space sees everything in it a member sees (its pages, uploads, lists and tasks, history, Changes, Deleted Pages, its member list, search, an assistant's reads) and changes nothing in it through any door: no page, upload, task, comment, assignment, order, follower of a task (kept in the space's task file), list, move in or out, undo or restore, and not its member list.
What is theirs alone they still do: follow and pin a list, watch a page, be mentioned and told of one, and leave the space (a viewer may not leave).
The screens offer them only that: a page they read alone has no Edit, ✎ or tick, no Rename… or Delete… (nor Ctrl+Delete), and no Commit beside its "Changed …", in the uncommitted list (Commit All, offered where one of its files is the user's to commit: `MayCommit`) or on its diff; its versions have no Restore, nor have its pages on Deleted Pages, which say why instead (`NoRestoreWhy`: where the user doesn't write in the place, what `WriteRefused` says), and Changes no Undo or Restore. Below the page's title, once, a line says why they may not change it (what `ReadOnlyWhy` says, "You can read … but not change it: you read it alone. Ask one of its owners.", in an archived space that it is archived; not to a viewer or a visitor, whose account changes nothing anywhere); the view of a task list they only read says the same below its heading (`listReadsWhy`). The server refuses each of those writes anyway, and a move of a task out of a space they read alone is refused at once, before the question a move to another space asks.
An owner sees and writes what a member does, and says who is in the space and what it is called, and ends it (Making and managing a space, below).
An entry of `:reads` written by hand before Zonewiki kept the role takes its people in now; an older Zonewiki reads it as taking in no one.
`everyone:owns` is no entry.
A user who is disabled or waits for approval is in no made space, whatever names them; the account's role still caps what a member does (a viewer changes nothing).
What a space may be called: A space's name, below.

**What can't be read is no one's, and opens nothing**: a folder at the wiki's top without a file is no one's;
a file that can't be read (a key Zonewiki doesn't know, a key twice, a section, a yes or no that is neither) leaves its whole space no one's;
an entry that can't be read (no user's or group's name, an unknown role, `everyone:owns`) is left out alone, and the others count;
an entry that names no user and no group counts for no one.
Each is said in Zonewiki's log when the file is read, and none stops a start.

**A change is taken up at once**: one made in Zonewiki before its page answers, one by a command or by hand when Zonewiki next looks at the spaces' files, which it does with the settings file (at most once a second). It reads again only a file that changed, and puts the change in effect as a change of the settings (How reloading works, above), without reading the settings file again; a settings file with an error meanwhile holds no space's change back.
The settings in effect carry the files' lookups (each space's entries, and which spaces name a user, a group, `everyone` or `admins`), so a request reads no file and walks no space: who is in a space is a lookup by the asker's name and their groups.
The files are the access layer's (`go/internal/access`): it writes them (`spacefile.go`) and reads them for the operations that ask (`spacefileread.go`: their names, whether one is there, its text, `.zone/spaces.log`), keeping a file that isn't there apart from one that can't be read, which counts as there wherever a name or a move is judged.
Where `.zone/spaces/` is a link that leads nowhere (a disk not mounted) its files are away, not gone: it counts as a folder that can't be listed (`ListSpaceFiles` in `go/internal/people`).
While it can't be listed no space is made, shared or private: the refusal says it can't be done now, and names no path (`spaceFilesAway`); `zonewiki space add` and `adopt` are refused too, and tell the host the folder (`spaceFilesAwayOnHost`).
With such a folder no user or group is made whose name it may still hold, every made space is no one's, and a start on the git store stops, saying so; one on SQLite goes on, saying it in the log.
A write of a space's list or title (`SetSpaceMembers`, `SetSpaceTitle`: Spaces and `zonewiki space` make them) writes that file alone, under its own lock (taken under the settings file's, shared: a change of the settings file holds the spaces' files still), keeping the keys it doesn't change, and adds a line to `.zone/spaces.log` (when, by whom, the space, the entries added, taken out and changed, the title); an entry that is none or is given twice, a title of more than a line or 200 characters or with a character that changes the text around it (a control character, C1's too, or one that turns the direction of text, U+202E and the rest of Unicode's `Bidi_Control`; a zero-width joiner, part of an emoji, is kept: `SpaceTitleBad`, which making a space and `zonewiki space title` ask too), and a file there that can't be read, are refused. A title written into the file before loads as it is; `zonewiki space list` shows it with such characters escaped (`oplog.Printable`).

**The file first, then its line, then the answer**, both writes under the file's lock.
Once the file is written the change is made, and it is answered as made: where `.zone/spaces.log` can't be written (a full disk, a folder at its name, a link there that leads nowhere, through which no new log is begun), the whole line goes to the server's log instead (a `zonewiki` command on the host is its own process: to its error output, stderr) (`RecordSpaceChange`), so who let whom in, or took them out, is on record there, though Changes under Manage… doesn't list it.
No one is let in while the answer says it failed, and nobody taken out stays in for the sake of the log.
The same holds for every change with a line: a space made, archived, listed, closed or reopened, and an entry taken out or written when a user or group is made, removed or renamed.
The line never comes first: one for a change that then failed would tell Changes and an export what never was, and the naming takes a line of the main space for a file written whole (`SpaceFileCutOff`).
Only a deletion for good is an error where its line can't be written, as it is run again (`LogSpaceDeleted`).
A stop between the two writes leaves the change without a line.
Where the log's last line was cut off, the next one starts on a line of its own, under a lock on the log (`appendSpaceLog`): the cut one is passed over by whoever reads the log, no other is lost with it.

#### Entries that name no one

A list names users and groups by their names, so what becomes of a name is carried into every list (the main space's file `.zone/spaces/main` too) with the change of the settings file, under its lock (`saveConfig` in `go/internal/spaces/settingsedit.go`; its steps: How a rename is ordered, above), each list changed a line of `.zone/spaces.log`:

| The settings change | Its entries in every list |
|---------------------|---------------------------|
| a user removed (Users, `zonewiki user remove`) | taken out, once the file is written |
| a group ended (Remove on Groups, or its last person, section and includes gone) | taken out, once the file is written, the last entry that owns a space too, which leaves that space without an owner |
| a group renamed | the new name written beside the old with its role before the file is written, the old one taken out once the settings are in effect (How a rename is ordered, above) |
| a user or group made (Groups, the Users tab, an invite, sign-up, the commands), a user approved | any entry already naming it (left by a change by hand, or a file from a backup) taken out first: the file isn't written if that can't be done |

So a new user or group is in no space by its name alone, and an entry left naming no one (where a step after the write stopped) counts for no one until the next user or group of that name has it taken out.
A rename gives the new name only to an entry as it is read (`ParseSpaceEntry`, no space inside it): `@old:reads` becomes `@new:reads`;
an entry that can't be read but names the name by a looser reading (`@old : owns`, `@ OLD:writes`, `@old:boss`) is taken out, by a rename too, and gets no new name, so no change makes an entry readable that wasn't;
the other entries of a list are left as written.
No space's file is skipped: one that can't be read as a space (a key Zonewiki doesn't know, a yes or no that is neither, a section) has its lines edited all the same (every `key = value` line but `title`, `archived`, `listed` and `ended`), the rest of it byte for byte, and is no one's while it can't be read.
The lines edited are split at a lone CR too, and at any other character an editor may show as a line break (`lineBreak`), though the file is read split at line feeds alone: an entry after one (`title = x␍members = @ops:owns`) would be read once an editor mended the file, so it is taken out as one on its own line is.
One that can't be read even as lines (a line that is no `key = value`, comment or section), or can't be read or written at all, or isn't a file (a link, dead or not, a folder: whom the file it stands for names can't be told), stops a user or group from being made: the refusal names the file to mend (or `.zone/spaces/` itself where it can't be listed, which is only to be mended, never removed: it holds every list) to an admin and to the host's command, and says to anyone else (someone signing up, a group's maker) only that it can't be done now, the log naming the file.
A user removed or a group ended while such a file names it is removed or ended all the same, said in the log: making that name again is refused while the file is so, and takes the entry out once it is mended.
A space's file that is gone stops no one, also where the space's folder is still there: Zonewiki can't tell such a folder from a stray one, so put back a file moved away before anyone new is made, as its entries count as they stand.
A change of a settings file that has an error on disk (the running Zonewiki keeps the settings it read last) takes those settings in effect as the ones before it, so what it makes or ends against them is carried as above; a host command run beside no Zonewiki has none, and doesn't know which names its change would make, whose entries it would have to take out first: it is refused, and the file is mended by hand first (read then as a file edited by hand is, touching no list), then changed.
A user called `everyone` or `admins` from before those names were kept is never touched there: the entry of that word is the word's (User names, above).
**A settings file edited by hand and reloaded writes no list**: a name it ends leaves entries that count for no one, and a name it makes takes such an entry over, so the entry then counts for that user or group.

### Making and managing a space

**Spaces** (`/spaces`, a tab of Settings beside Groups; `go/internal/web/spacesweb.go`, the operations in `go/internal/spaces/spaceops.go` and the files beside it) lists the spaces you are in, the main one first: a short row each, its title, how many people it comes to ("only you so far" where that is you alone) and your role (you own it, write in it or read in it: `Writes`, from `Writes`, so a viewer reads), "listed" where it is, and what is wrong with it (without an owner, naming no one, a file that can't be read).
**The rest unfolds** (`space_facts` in `spaces.html`): the people by name (more than eight by their number alone), its name as its address, and to an admin its count of pages, at the top of **Manage…** for who manages it.
Who doesn't has no Manage…: the number of people opens the same, with the member list as written, and the changes to it.
On a page with two spaces of one title, in any case, each has its name beside it in its row (`sharedTitles`); a listed space you aren't in always has, as its row unfolds nothing.
Under Closed the name of one you may delete is in Delete for good…'s question.
**A title is anyone's to give, the name a space's own**: wherever a space is offered among others by its title (the Spaces menu and its tooltip, search's Where, a new page's, an import's and a list's For, Move to space…) its name stands beside it where the two differ, "The garden (garden)" (`SpaceLabel`), so a space made to look like another is told apart.

| Action | Who may | What it does |
|--------|---------|--------------|
| **Make the space** | whoever may write: no viewer, visitor or connection that only reads | a name, a title (its name when empty) and the other entries, each with its role chosen as under Manage…; its maker's entry owns. Writes the file and makes the space's repository, then goes to `/groups/<name>?made`, whose first visit makes the home |
| **Manage…**: Members | its owners; an admin, who manages every space without being in it | the list, a row per entry with its role chosen (reads, writes, owns; `everyone` is never offered owns), × to take it out, and a box to add one with its role (`js/rolepick.js`, which writes the field the form sends as before, `bob:reads, @family:writes`, so the server judges it; without JavaScript the field is text, the roles typed after a colon, `:writes` the default); each entry a user or group there is, `everyone` or `admins`; one entry always owns |
| **Manage…**: Title | its owners; an admin | what the screen calls it; the name stays |
| **Manage…**: Guide | who writes the space's guides, its owners; not an admin outside it; not of the main space | **Edit** or **Write one**, and that a proposed change waits (this one of the main space too; Finding a guide, above) |
| **Manage…**: Listed | its owners alone, not an admin outside it; not of the main space; while `listed-spaces` isn't `no` | marks it listed, or not (`POST /spaces/<name>/listed`, `SpaceListedOp`; A listed space, below) |
| **Manage…**: Archive, Unarchive | its owners; an admin; not of the main space | archives it, brings it back (A space archived, below) |
| **Manage…**: Close… | its owners; an admin; not of the main space | asks first, naming who loses sight of it, then closes it (A space closed, below) |
| **Manage…**: Share links | its owners; an admin; where share links are on, not in sharing mode | the links into the space, oldest first: what each opens, until when and by whom, with **Revoke**, which asks first. One that opens nothing just now is listed too and says why: "the page isn't there", "what it shows isn't for sharing", for a folder "no page in the folder is there for sharing" (looked at as for a stranger, up to the first page that shows), and "what it shows can't be read" for a page that can't be read, or a folder where no page shows and something in it can't be read. An admin outside the space gets who made each and until when, no more. Without links there is no section; where they can't be read it says "Which share links there are can't be told just now." While there are any, Archive's tip and the sentence over Close… say "Its share links end for good." (`SpaceShares` in `go/internal/pages/sharemake.go`) |
| Changes to its member list ("and share links" once one of theirs is shown), under **Manage…** or the number of people | whoever is in it, and who manages it | the latest 20 changes of its list and title in `.zone/spaces.log`, and besides them the latest 20 of its share links, in one list, newest first: when, by whom ("Zonewiki" for Zonewiki or the host), the entries added, taken out and changed, or "saved the list, adding nobody" where a save changed none ("Just me" in Who a new wiki is for, a comment edited), the title it was given, a share link made or revoked, without what it shows (`SpacesChanges`, the log read once for all the spaces the page lists; where it can't be read, a link that leads nowhere too, the page says so instead of "None is recorded.", and the server's log why); and who came into it and left it by a change of the settings elsewhere, to a group it names (also by way of a group of groups) or to who is an admin where it names `admins`, with who made it (`logPeopleMoved`, from `saveConfig`); so an admin who lets themselves in, and out again, directly or through a group, is seen to. Nobody else reads them, a closed space's nobody: who came into it and left it meanwhile is read once it is reopened |
| **Leave…** | whoever the list names by their name, but its last owning entry | takes their entry out; who is in it through a group, `everyone` or `admins` leaves that |
| **Closed**: Reopen… | a closed space's owners as its list stands; an admin | asks who will see it again, then opens it as it was (A space closed, below) |
| **Closed**: Delete for good… | the same; an admin also of a removed user's private spaces and home | asks what goes and stays and for its name to be typed, then erases it with its history (A space deleted for good in `docs/spec/spaces.md`) |

**The box to add an entry completes** as the task app's tags do (`attachTagAc` in `js/taskutil.js`, its keys and look): a user's name, `everyone` and `admins` as you type, a group after `@`; ↑ and ↓ choose, Tab, Enter or a click takes the suggestion as an entry with the role beside the box, Escape closes the list, and Backspace in the empty box takes the last entry off.
A name ended by a comma or a space, or Enter, is an entry at once too; on an admin's page, which knows every name an entry may have, one that names no user and no group is marked in the server's words ("ghost names no user or group of this wiki.") before the form is sent, and the server still judges it; a name typed by hand that the page doesn't offer is taken as before.
**Which names the page carries** (`MemberChoices`, as attributes of the Spaces sheet, no route of their own):

| Names | To whom |
|-------|---------|
| users | the users a task can be assigned to, as the task app's `@` offers them (`AssignableUsers`, `GET /api/tasks/assignable`): every user who can sign in and isn't a viewer; an admin every user an entry may name (`entryUsers`: viewers, disabled and waiting users too, as the admin page shows them) |
| groups | the groups the asker is in (`GroupsOf`); an admin every group there is (`KnownGroups`); a group the asker isn't in is typed by hand as `@name`, never offered |
| `everyone`, `admins` | always offered: the server always takes them |
| none of these | to who may not make a space (`MayMakeSpace`: a viewer, a visitor, a connection that only reads, or no name), and where the settings can't be had |

Anyone else's page marks nothing: a viewer, a disabled or a waiting user or a group the asker isn't in, typed by hand, is a row like any other, and the server judges the list when it is sent. The entries the list came with are never marked.

Every one of these is a write, asked with the space's place: a viewer who owns, or a connection that only reads, changes nothing.
**Who manages a space is asked again as its file is written**, of the list the file has then and not only of the settings in effect (`spaceToEdit`): an owner whom another owner's change just lowered or took off changes nothing more, though that change isn't taken up yet; an admin manages it whatever its list says (`TestWhoManagesASpaceIsAskedOfItsFile`).
A space whose file is gone by then, or says it is closed, isn't there to be changed, by an admin or the host neither, the main space too (`thereAndOpen`): no file is made for it, which would hold the change alone.
An empty file is there, but every change of it is refused as of a file that can't be read, since it may have been a deleted space's, which would be open again.
One change mends it: a list that takes someone in, set by an admin or the host where the space has its folder, one without a page too (`SpaceFolderThere`), or is the main one, so that it wasn't deleted (`mendedByList`); where the folder can't be looked at, the refusal says so.
A living space without its folder (in SQLite, one with no page yet) is mended on the host: write its list into the file by hand (`members = alice:owns`); where the spaces are folders on the disk, the next start then makes its folder.
A folder put back lets the list be set again. An empty one made by hand does too, but no store opens in it, and until it is taken away again (the next start then makes the space's own) no page listing that reaches it can be read.

**The form carries the list it was opened with** (its field `was`), and a save is refused, asked nothing and written nothing, where the space's file has another list by then, an entry that can't be read and that the form didn't show among them (`SpaceListShown`; `SpaceMembersOp`, 409: "Nothing was written: the member list of Recipes was changed since you opened the form…"); the page shows the list as it is, to change again.
So another owner's change is never undone by an older form, and a name in one never comes to mean someone else: after `@dev` was renamed to `@build` and somebody made another group `dev`, a form from before still says `@dev`, and the list says `@build`.
The question's form carries `was` on, so a yes given after such a change is refused too.
A name typed into the form is the group that has it as the form is saved.

**A change of the list that takes the space from anyone, or shows it to anyone new, is asked first** (`AskError`): "bob will no longer see Recipes: its pages, lists and history", or who will see it, people by name and more than eight by their number; the yes is a digest of the question, the space's name, the list in the space's file, the new one and the people the question is of (`membersAsked`; the form carries the Digest of the question the change returned, never a second read), checked under the file's lock the write is made under, so a yes to one list is none to another, nor to the same change of another space, nor to the same one once another owner changed the list or a group it names changed meanwhile. **A role lowered to reads, or raised from it, is asked too**, said after who gains and loses the space, by the people it comes to (through a group, `everyone` or `admins` as well): "bob will read Recipes but no longer change it", "carol will change Recipes, not only read it" (`membersAsk`, `RoleChanges`); who only reads counts among who gains and loses the space, and a viewer, who changes nothing anyway, is never said to be lowered or raised. A role changed between writes and owns asks nothing. The command line (`zonewiki space members`) asks nothing: it is the host's.
A space keeps an owner: a list without an entry that owns is refused, and so is a leave by the last owning entry.
To anyone who isn't in a space and isn't an admin it isn't there: every refusal about it is a 404, as for one that doesn't exist, and a message after a change names a space only to who is in it or manages it (Leave… and Close… come back to Spaces naming none).
#### A listed space

A space is hidden from whoever isn't in it, its name too, unless its owners mark it **Listed** under Manage… (`listed = yes` in its file; a line of `.zone/spaces.log`, which Changes shows as "listed it", "stopped listing it").
Then every signed-in user who isn't in it, but an admin, who sees it under Other spaces as every space, finds it on Spaces under **Listed spaces**: its title, its name where the two differ, and its owners: the users its owning entries name who can sign in, each once, then "admins" and "a group" once each where such an entry owns, never whom a group or `admins` takes in, which no other user sees (`ListedSpaces`, `listedOwners`), and nothing else: no member, no count, no page, no date, no link into it.
Everywhere else it stays as hidden as any space they aren't in: the Spaces menu, search and its Where, the page list, folders, the task app, Move to space… and moves, the mark, refusals, every MCP tool, Changes and History.
Who owns it is asked as a write is (`OwnsSpace`, `UnderBoth`), so an owner lowered lists nothing from the change on; a member who doesn't own, one who reads and an admin outside it are refused (403), anyone else as for a space that isn't (404); the main space is never listed (400), whatever its file says.
A closed space and one whose file can't be read are listed to no one; an archived one neither while it is, whatever its `listed` says, which stays in its file: there is nothing to join in it, and an outsider tells it from an unlisted space by no answer. Unarchived, it is listed again as before. Its owners still switch Listed under Archived, which holds once it is unarchived.

**Ask to join**, in each row of Listed spaces, tells the space's owners who asks (`POST /spaces/<name>/ask`, `AskToJoin` in `go/internal/spaces/spaceask.go`); the row then says **Asked** in its place.
It is a message, not a request that waits: no list of asks, no accept or decline; an owner who wants the person adds them under Manage… as anyone.

| | |
|---|---|
| Who may ask | a signed-in user the space is listed to (`listedTo`): not in it, no admin, the space listed, not ended, not archived, its file read, `listed-spaces` on; asked as a write is (`UnderBoth`). A viewer too: it changes nothing of the wiki (`viewerWrites`) |
| Refused | anything else (a space that isn't listed, isn't there, has ended, is archived, the asker in it, an admin, listing off, a visitor, the main space): 404, in the same words as a space that isn't there |
| Who is told | each owner under the settings in effect: every user its owning entries take in (`PlacePeople`), the people of a group that owns and the admins where `admins` owns too, whom Listed spaces doesn't name: a row on their Updates (**Asks to join**: "**carol** asks to join", the space's title, leading to Spaces) and, for who turned on **someone mentions me (@name)**, a mail that names who asks and the space and links to Spaces |
| Once | one ask a person and space until the space's member list changes (its entries, each who and role, in their order: not a group's people, its title or Listed) or a day has passed (24 hours by the server's clock; a clock set back holds an ask that much longer); a second meanwhile tells nobody and is answered as the first. At most 10 spaces a person a day (`askDayMost`) |
| What the asker learns | the answer to the ask is the same whether one owner was told, several, none (an owner whose watch file can't be read, the day's ten spent, no owner who can sign in) or a mail failed: back to Spaces, the row saying **Asked** (`?asked=`). On a later visit the row says **Asked** only while an owner whose file reads holds an ask of theirs within its day under the member list the space has now (`asked`); so a row that offers **Ask to join** again within the day tells the asker that no owner holds their ask: none was told, or the member list changed. Not how many owners there are, which were told, or whether a mail went |
| On Updates | an ask shows while it is within its day, the space listed to its asker still and its reader an owner of it still, under the settings in effect: not after the space ended, was archived or stopped being listed, the asker was removed or joined, or the owner was demoted. **Mark read** and **Mark all read** read it, **Mark unread** takes it back; read, it still stops a second ask |

How: the ask is kept in each owner's watch file (`asks` in `.zone/watch/<user>.json`, by space and asker: when, a digest of the member list then, whether it was read), which is both their row and what stops a second ask; an entry over a day old is dropped at the next write of that file.
Asked on the asker's row is read from the owners' files (`asked`): an entry of the day under the member list the space has now; a watch file that can't be read holds none and is never written over, by an ask or any other write (`watchStore.unread`, `ChangeWatches`): the write is dropped, logged once while the file stays so, and the file is read again at the next write and at a read of its user's watches (at most once a minute), so one repaired on disk is taken without a restart; Tell names whom it couldn't tell for it (`untold`). Keys a watch file has that this version doesn't know are kept as they were (`Watched.Extra`).
Tests: `tests/test_spaces_ask.py`, `go/internal/spaces/spaceask_test.go`, `test_ask_to_join_tells_the_owner` in `tests/e2e/test_spaces.py`.
An admin turns listing off for the wiki on the Admin page's Wiki tab (`listed-spaces = no`, `POST /admin/wiki/listed-spaces`): no space is shown to who isn't in it, one already marked listed too, Manage… offers no Listed and its write is refused (400); it holds at once (`ListingOn`).

An admin also sees **Other spaces**: every space there is but the closed ones, with its member list, how many pages it holds, whether it is without an owner (no entry that owns takes in anyone who may change things), the entries that name no one or can't be read; and the folders at the wiki's top that are no space (`FoldersNoSpace`), with what the host does about one (no route does it): `zonewiki space adopt` for one that holds a git repository of one's own, or moved away, or its file written by hand where Zonewiki made its repository or there is no folder to move (SQLite). While there is such a folder with a name a space can have, restoring and importing tasks is refused for everyone (its tasks' ids can't be told; A task keeps its id in `docs/spec/tasks.md`), until it is made a space or moved away. No link leads them into the pages of a space they aren't in.

#### A space's name

A name is lowercase letters, digits and hyphens, starts with a letter or digit, at most 40, and not `private`, `main`, `everyone`, `admins` or `shared` (`SpaceNameOf`).
No new space is called `spaces`, `groups` or `home` either (`newSpaceNameOf`, `ReservedSpaceNames`): Zonewiki keeps these names for folders of its own, and `zonewiki space adopt` refuses them too.
It is refused on Spaces and by `zonewiki space add` (`"home" can't be a space's name: Zonewiki keeps it for folders of its own.`).
A private space may be called `spaces` or `groups`, as its folder is in yours, but not `home`, your personal space's name; its pages can be moved into any space.
A made space that has such a name from before keeps it and works as it did.
**It is taken for good** (`SpaceNameTaken`) when a space has it or had it (its file, also one that can't be read or one that is ended), a folder of the name lies at the wiki's top, in any case, git's history holds anything under it (in any ASCII case; a log git can't give counts as one that does, but in a repository with no commit yet), a connection's limit or an open authorization code names it, or a user's watch file names a page in it or follows a list of it (content's `WatchesUnder`, which reads every watch file from disk; one that can't be read, or a watch folder that can't be listed, names every name), or a space's deletion left open names it (A space's operation left open in `docs/spec/spaces.md`): what the history and a watch hold there is read by who is in the space of that name, so a new space on such a name would show a stranger's past. A folder of the name in `groups/`, or its history, takes nothing: what git holds there is read as the same path on disk, never as the space's.
A user's name and a group's are free.
"Taken" is all that is said, and the tries are throttled as a guesser's of passwords are (`spaceNameThrottle`: five taken names free a client and user, then a minute's wait, doubling).

#### A space archived

**Archive** under Manage… (`POST /spaces/<name>/archive`, `SpaceArchiveOp`) is for a space that has done its work and should be kept: it writes `archived = yes` into its file, its member list as it stands, and **Unarchive** there takes it out again, so every role comes back as it was.
While it is archived its list takes in whom it did, each to read alone (`ListOf`, `MembershipIn`: the one place `archived` is turned into what people may do; no write asks it, `TestAnArchivedSpaceIsLoweredInOnePlace`), so every door that asks a write says no as it does to who reads a space: no page, upload, task, comment, list or list's setting is written there, nothing moves in or out (its pages, folders, tasks and lists; a move's or a new page's choices don't offer it, `SpacesWritten`), no undo or restore writes there, its guide neither, and no task of it is given or taken from elsewhere.
The refusal, the read-only line under a page's title and an assistant's error say why, to who is in it: "The garden is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces." (`WriteRefused`, `archivedTo`); to anyone else it is a space there is none of.
Its owners keep what an owner needs to keep it (`asArchivedOwner`, `OwnedBy`): its member list and title, Archive and Unarchive, Close… (A space closed, below), and they count as its owners for a space keeps an owner; they write no page, task, list, comment or upload, its guide neither, manage none of its lists, and delete no one's task or comment there (`OwnsTasksAt` asks `MayWriteTasksAt` first). Its tasks stay whose they were: who they can be given to goes by the roles its list gives, archived or not (`WritesIn`).
It leaves the Spaces menu (`MenuSpaces`) for **Archived** on Spaces, listed to its members with Manage… as before (Unarchive in it for who manages it), to an admin also among Other spaces; its pages are still read, searched (search's Where offers it), listed and linked to for its members.
A file whose `archived` isn't yes or no can't be read, so the space is no one's, as any such file.
An archived space that is closed keeps `archived`: **Reopen…** brings it back archived, and its question says so ("… will see it again, with everything in it, archived as before: nothing in it changes until its owners unarchive it.", `restoreAsk`).

#### A space closed

A private space is closed and reopened in the same way (A private space closed in `docs/spec/spaces.md`); this section is a made one's.
**Close…** under Manage… (its owners', and an admin's) marks the space `ended = yes` in its file and touches nothing else: its pages, uploads, lists, tasks and history stay in its folder as they are, and nobody opens it until it is reopened.
It is asked first: "Close The garden? Everything in it is kept, but nobody can open it, its members included, until an owner or an admin reopens it. Who loses sight of it: alice, bob. To keep it readable for its members, archive it instead." (`EndSpaceOp`; of an archived space without the last sentence).
The yes holds for that space, the people it named and its lists as they were counted: another person, or a task added before the yes, asks again.
**A space's task lists and tasks close with it.** The question adds them, named to who is in it and counted to an admin who isn't, with their open tasks: "Nobody sees its task lists #chores, #seeds (3 open tasks) until it is reopened."; tasks in no list are counted beside them ("#chores and 2 tasks in no list (3 open tasks)"), or alone.
What it holds is read strictly (`OwnerHolds`), under the space's file lock, which Close holds from that count to `ended` written, and the task lock, held for the count (`EndSpaceOp`, `spaceTasks`, lock order the page lock → the space's file → `TaskFiles.Lock`);
a write of tasks asks the settings held in memory, which take up `ended` only once Close has let the space's file go (`TakeSpacesNow`), so a task or list written after the count, even after `ended` is on disk until that reload, still lands in the space: it closes with it uncounted, and Reopen's question counts it;
a list folder its `lists.json` doesn't name counts as a list, by the folder's name, and a task whose list is in neither its `lists.json` nor `lists/` (a list's move cut off between the registries) counts as in no list;
a `lists.json` that can't be read (a link, or lists of the wrong shape, too), a folder of `_tasks/` that can't be read, a link in `lists/` or a task file that can't be read refuses it, naming the file or folder (a task file by its `_tasks/`), never read as "no lists".
The space's folder or its `_tasks/` that is a link (made on the host; Zonewiki makes none) refuses it the same way, naming it ("garden/ can't be read").
**Close and Reopen are refused while the space's deletion for good is unfinished, or a change across spaces that touches it runs** (`unfinishedRefused`, asked before the question and again after the yes), and while a record in `.zone/sequences` can't be read, since what it names isn't known. Where it can't be told which spaces a running change touches, it counts as touching every one.
Of its deletion it says what the deletion's first answer said, "The garden is being deleted for good, which can't be undone, …" (A space deleted for good in `docs/spec/spaces.md`).
Of a running change it says "The garden can't be closed, reopened or deleted now: a change across spaces that touches it is still being made. Try again in a moment."
Of a record that can't be read, which no start finishes (an older version's move of a space too), it says what every write is refused with then (`pagefiles.SequenceUnread`, "A space's operation left open" in `docs/spec/spaces.md`).
**Close is refused where something lies at the space's folder that no store keeps**, or what lies there can't be told (`PlaceLeftRefused`): "The space isn't closed: what is in garden couldn't all be read. Try again, or ask whoever runs this wiki to look at its folder."
Then its name leaves every connection's limit (where "only this space" becomes "no space"), and its file is kept with `ended = yes`, its member list as it stood; its name stays taken.

**Nobody is in a closed space**, its members, its owners and an admin neither (`MembershipIn`: `In` says no to all of them, `AsEndedOwner` only tells who may reopen it).
Its pages, their history, Changes and Deleted Pages, its uploads, search and its clone answer as for a space that isn't there, to all alike.
Nobody sees its lists or their tasks, an assignee or a follower neither (`SeesTasksAt` asks `TasksClosed`: an ended space, or one whose file can't be read): not in My tasks, the task app, its pins (which stay, naming nothing until it comes back), embeds, search, mail, an assistant's tools, a tag's rename (its tags are in use to no one), the history of its `_tasks/` or a commit message naming its lists; nobody writes there, and a start's filing and the archive of old closed tasks leave its task files alone (`filedOwners`).
Only the links in its closed tasks follow a page renamed or moved meanwhile (`landTheirs`, over `EveryTaskFile`), so a task Reopen brings back still leads to the page; the rename names none of those files to whoever renames, nor puts them in their commit.
A list deleted without naming another leaves its tasks in the space, in its own `general` (The list general in `docs/spec/tasks.md`), which goes only with a list named for them: no task of a space ends up outside it unasked.
**Who may reopen it is told that it is closed**, and no one else: an owner as its list stands (a group's people as they are now) or an admin, never who changes nothing, a viewer who owns it neither (`MayRestore`, `ClosedTo`).
They find it under **Closed** on Spaces by its title and its name, nothing else of it, with **Reopen…** (`EndedSpaces`); an admin finds every closed space there.
A change they ask of it is refused with "The garden is closed: nobody opens it, and nothing in it changes. Reopen it first, under Closed on Spaces." (`WriteRefused`): its title, its members, listing it, a list put there. A page of it is to them as to everyone else one that isn't there.
To everyone else, its members too, it is a name no space has, but that the name is taken.
Nothing else lists it: not the Spaces menu, search's Where, a new page's, an import's or a list's For, Move to space…, a connection's spaces or an assistant's instructions (`SpacePlaces` leaves it out).

**Reopen…** asks first, as it shows the space to people again: "Reopen The garden? alice, bob will see it again, with everything in it. Assistants limited to it before don't get it back: change their connections." (`RestoreSpaceOp`, `restoreAsk`), and where it has task lists "Its task lists #chores (1 open task) come back as they were.", counted to an admin who isn't one of its owners.
It waits for a page write that runs, as Close does (the page lock).
An archived space that was closed comes back archived, and the question says so.
An older version of Zonewiki deleted a space's pages, or moved them, when it ended: of a closed space without pages the question adds "It holds no pages: if an older version of Zonewiki deleted them when the space ended, they are in its Deleted Pages, to restore from there."
Where its pages can't all be listed it says that instead, and the yes reopens it all the same: "Its pages couldn't all be listed: ask whoever runs this wiki to look at its folder."
A task folder that can't be read refuses it, naming the file.
The yes is a digest of that question, the member list, the people it takes in by name (the question says more than eight by their number alone) and the space's name (the form carries the Digest of the question the operation returned), so a yes to another closed space of the same title is none, checked under the file's lock.
A closed space whose file is gone by then, or empty, isn't there to reopen.
Then `ended` goes from its file, which is taken up at once, and nothing else changes: it is listed again as before, and whoever its list takes in now is in it as their role says, someone the list took in meanwhile (a group's new people) as well.
The names Close took out of connections' limits stay out.
There is no command for it on the host.

#### The commands

| Command on the host | Does |
|---------------------|------|
| `zonewiki space list` | every space, the main one first, with its member list and its people; `--member bob`: the spaces whose list takes bob in |
| `zonewiki space add NAME +anna:owns +@family` | makes a space with those entries, one of them owning; the name as on Spaces. A folder of the name, empty or not, takes it (`SpaceNameTaken`), until it is moved away; one that holds a git repository of one's own becomes a space from outside the wiki's folder, with `zonewiki space adopt` |
| `zonewiki space members NAME +bob:reads -anna` | adds or changes entries, takes some out (`main`: the main space); the list keeps an owner |
| `zonewiki space title NAME TEXT` | changes its title |
| `zonewiki space adopt SOURCE SPACE +anna:owns` | makes the history of a git repository outside the wiki's folder the space SPACE, or a user's private or personal one (`~/alice/journal`, `~/alice/home`, without entries); a user's home only while the server hasn't run since they were added, whatever their role, as it makes the home's repository with the user; `--title TEXT`, `--dry-run`, `--json` (Adopting a repository in `docs/spec/deployment.md`) |

They ask nothing first: the host decides. None archives a space.

### The main space's member list

Who is in the main space, everything in `main/`, is the file `.zone/spaces/main`, read as a made space's file is (above); no file, or one that can't be read, is no one, and so are settings not loaded. A wiki not named yet has no file until its naming writes it, and its start doesn't warn of that.
Its list is `everyone:writes, admins:owns` when the wiki is made with users, unless its first user made it for themselves alone (Who a new wiki is for, below), and its owners' to change from then on: on Spaces, where it is listed first, by its owners and admins, and with `zonewiki space members main …`; a change that takes anyone out of it, `everyone` among them, asks first, with who loses it (more than eight by their number) and how many pages go dark for them ("alice, bob will no longer see Wiki: its 40 pages, lists and history"). It can't be ended, and its last owner doesn't leave it.
Its title is Wiki where the file sets none.
**A main space whose file is missing or can't be read is no one's, never everyone's**: no user, admin or visitor sees or writes a page of it then, and their own and their made spaces stay theirs.
The server's log says it at the start, and at once when a wiki is named in the browser over a lost list (`MainSpaceLine`), where the page says nothing.

| Entry | Takes in, in the main space |
|-------|----------|
| `everyone` | every user, a public wiki's visitor (never with more than `everyone`'s role), and Zonewiki itself where it asks without a name |
| `anna`, `@family`, `admins` | as in a made space |

A user who is disabled or waits for approval is in it no more than in a made space.
Its first list is written by the start that makes a wiki new with users (no `.zone/format` yet) or names one not named yet (`4 unnamed`), by the first user set in the browser (First run in `docs/spec/security.md`) and by `zonewiki user add` of the first user of a wiki not named yet (`WriteMainSpace`, which leaves a file that is there as it is, one that can't be read and one written meanwhile too, writes none where the file isn't there but `.zone/spaces.log` has a line of it or may, as the list is lost and may have been narrower, and stops with an error, nothing written, where the file, or for a missing one the log, can't be read; on a named wiki, which lost the file with its users, it writes none and says the line to write, as the lost list may have been narrower); a wiki that had users before the main space had a list has none until it is written.

**Nobody in it.** A file that says `members =`, with nothing after it, is a list with no one in it: the main space is no one's until an admin adds somebody, and no start warns of it.
A file with a title and no entry (`title = Team` alone) counts as the same.
Where sign-up is on or `ZONE_PUBLIC` is set, a start's log says what comes of it: a new account sees only the spaces that take it in (an editor its own pages too), a visitor nothing but the sign-in page until `everyone` is on the main space's list, and how to add them (`nobodyInMainLines`); the Users tab says it of invites and sign-up (The Users tab, above).
One function answers whether it is so, `Settings.NobodyInMain` (`go/internal/people/spacefile.go`); a file that is missing, empty or can't be read isn't that but a fault, and a list whose entries name no one who is there is its owners' word.
It doesn't say that somebody chose it: an import that found the list lost, the last user it names removed, and the host's command on a list without an owner leave the same.
What comes of it, door by door: A wiki for one person, in `docs/spec/spaces.md`.

**Add the main space…** While nobody is in it, Spaces has a line for it above the spaces (`#main-space`), in place of its row, for who manages it, which then only an admin does, through a connection only one that reaches it (`MainToAdd` in `go/internal/spaces/spaceview.go`); nobody else is told of it, and their form is answered as for a space that isn't there.
Its form has two first lists: **Everyone who uses this wiki** (`everyone:writes, admins:owns`), chosen at first, and **Only people I choose**, which starts with the admin alone (`anna:owns`), who then adds the others under **Manage…**.
It is the change of a member list as any other (`SpaceMembersOp`: its lock, its line in `.zone/spaces.log`, its question), sent from a list with no one in it: of two admins at once the second is told that the list was changed since they opened the form, and nothing is written over.
The question also says how many pages that opens, as a hand or an import may have put some there: "alice, bob will see Wiki: its 12 pages, lists and history, also what was written before."
Where they can't all be counted, a folder in `main/` that can't be read among them (in SQLite a page too; a page's file that can't be read is counted, as its name is enough), it says so, never 0 nor the number of the rest, and a yes to that is none once they can be (the question that takes the main space from someone then says "its pages", and Spaces shows no count).
A yes given while nobody was in it is none to a file emptied since: that is asked about again.
On a public wiki it adds, for a list with `everyone`, that anyone sees the pages without signing in, and with `ZONE_PUBLIC=edit`, where `everyone` writes, that anyone sees and changes them, as the people it names are users alone.
**Add the main space…** also unfolds the changes to its member list, as **Manage…** does, so an admin sees who took the last one out.
Nobody takes the main space away again: its list keeps an owner.

**Who a new wiki is for** (`go/internal/spaces/whofor.go`) is an answer the operation that adds the first user can be handed (`NameWikiFor` for the browser, `SaveConfigFor` for a command): `JustMe` writes `members =`, `MeAndOthers` the first list.
The first-run page asks it (`/setup`, The form in `docs/spec/security.md`), and `zonewiki user add NAME --just-me` gives the first answer.
The command refuses `--just-me` before it asks for the password, with the reason: for a second user, with a role other than admin, or where the answer can't be kept (`JustMeRefused`); the save asks again.
It then says "No one is in the main space. To share pages later: Spaces, Add the main space…".
A plain `user add` of the first user keeps a list with nobody in it (a `--just-me` or a "Just me" stopped before its user, or a wiki that lost its users' file) and says the same (`sayFirstUser`); of a first user who is no admin it says that an admin adds it.
Where the list is lost it says the line to write.
On a wiki not named yet it says nothing of a list prepared by hand that doesn't take the first user in, nor of an empty file the naming gives the first list (`mainWaits`).
It may be asked, and is kept, only where it opens and hides nothing (`WhoForAsked`; `JustMeRefused`, which doesn't ask the last, as a command may not have the server's environment):

- the wiki isn't named and wasn't imported (`.zone/imported`);
- the main space's store holds nothing but the home page as Zonewiki makes it and `.gitignore`: no page, upload, task or any other file; names the store never shows at the top of `main/` (`.zone`, `.git`) aren't looked at;
- its file isn't there, or is one an answer writes: `members` its only key, the first list or nobody;
- `ZONE_PUBLIC` is off.

What can't be looked at counts as not so.
The same is asked again under the settings lock, before the change takes the new user's name out of any list, and right before the list is written, which is right before the settings file: no naming finds the user without the list, and of two answers sent at once the one whose user is added holds.
An answer that can't be kept is refused (`AnswerNotKept`) and no user is added, never dropped: the wiki would be named with everyone in its main space. So is one that comes with a change that leaves no admin.
In the browser the refusal is one sentence for both answers and every reason, without the reason, as whoever reads it isn't signed in: it says what sending the form without the choice does. The reason is in the server's log; a command says it.
A stop after the list leaves no user, and the next answer replaces it.
"Just me" always leaves a line of the main space in `.zone/spaces.log`, without which a naming would take a file emptied since for a write cut off and give it the first list; where the line can't be written, the answer isn't kept.

**Who isn't in it gets from every door what they get for a page that isn't there**: its pages, uploads (`/_assets/…`, `read_file`, an upload for one of its pages), shared task lists and tasks, Changes, history, Deleted Pages, backlinks, mentions and Tell…, watches, search and grep, and a commit message's paths of it.
`/` leads them to their personal space's home (`/private`), a viewer, who has none, to `/spaces` while nobody is in the main space.
Who sees what is kept there is said by the list while `everyone` isn't in it ("the space Wiki (anna, bo)", `PlaceWho`; "seen by: the space Wiki only …" to an assistant, `PageSeenBy`).
`Within` goes by its list as by any other: with `everyone` in it every place is within it.

### The group's mark

A group's page shows people, the space's title and who sees the page in the row above its title: the title, its name where it has none, and with its name ("Wiki (fake)", `SpaceLabel`) where its title is also that of another space the asker is in, the main space or another (`a.page-seen`, `PageMark`, a link to the group's home: "Dev team: anna, bo and carol see this page", a group of more than three by its number, the names in the link's tooltip, `Mark.Tip`; where an entry of the list reads, its list as written, who reads and who writes, owners among who writes: "Handbook: everyone reads, @hr writes", more than eight entries of a role by their number, `whoReadsWrites`; a list that can't be read takes in no one and is said so, "nobody sees this page"), the people in the search modal's page list (`group` in `/api/pages-list`, its tooltip naming the space by its title, `space`), on a search result (`ResultMeta`: "dev · edited …" after them, the group named, not its path) and, as the character 👥, before a group's page in `[[` completion.
A page of the main space shows the same mark while its everyone isn't in it (people and **Wiki**, its title, leading to the wiki's home, with who is in it), not in the page list; a page of a main space everyone is in has none.
The lock stays what is yours alone.
**The breadcrumb names the place, not the path** (`buildBreadcrumb`): people and "Dev team › Roadmap" (the space's title), a lock and "Private › Diary", the first crumb leading to the place's folder view, `/folder/<path>`; a page of the main space starts with the main space's crumb, leading to `/folder/` (The folder view in `docs/spec/navigation.md`).
**Where a folder is chosen** (Move to wiki's folder field: `FolderChoices`) your places come first and are named, "👥 dev" for `dev/` and "🔒 Private", or its title, for your own folder, then the wiki's folders; what is typed and saved is the path.

### Move to space…

**Move to space…** (the ⋯ menu, `ShareTargets` in `go/internal/spaces/spacemoves.go`, `#page-privacy-dialog`): on any page you may change it offers the spaces you write in but the page's own (the groups' folders you are in, A–Z, your private folder, the shared wiki where you write there), each by its title with where the page goes (the same path below the folder: `~/alice/home/notes/x` → `dev/notes/x` → `main/notes/x`) and the move's question (Who may move a page to another space, below).
The choice submits the ordinary rename with `share_to=<that name>`, which is the yes to that name, since the dialog showed its question: links re-point, and the files it shows go with it.
A private page whose only other space is the shared wiki keeps the plain **Make shared…**, which shows the same question; a viewer, a private home, a note, a page whose every other name is taken and a guide that isn't yours to change are offered nothing, and sharing mode offers no Move to space…, whose question may name pages (`shareOffer`).
**A note** is filed into a group's folder with Move to wiki: its folder field offers the folders of your groups, also one with no page in it yet (`pageFolders`), and the shared wiki's, each where you write (`FolderChoices`), and not `~/` itself.

A move between two places is by whoever writes in both, asked first (`checkReaders` in `go/internal/pages/moveuploads.go`; Who may move a page to another space, below), whichever way it goes.

### Links and new pages on a group's page

**A link whose target not every reader of the page sees** is marked for who does see it (a link to a group's page `.wikilink-group`: the people sign after it, "Links to a page of @dev: others see plain text"; one to your private page `.wikilink-private` with its lock, as from a shared page; `Within` in `wikilinker`; the live preview too): from a shared page to a group's, from a group's page to one of your private pages or to another group's.
Not within the group, and not into a group that includes it.
To the others the link is its words.

**A new page from a group's page**: a bare link there names a page of that group's space (A new page from a link in `docs/spec/spaces.md`), so of its links only one that names the main space (`[[/main/idea]]`) leads to a new shared page. Such a link to a page that isn't there is marked 🌐 ("Creates a shared page"; `NewFrom`, `SharedNewOffer`) and carries `?from=group:<name>`; the editor it opens says **🌐 This new page is shared …** and offers **Keep shared**, as from a private page (above); to who only reads the space it shows no such note, as they couldn't make its page there.
**`[[` completion** on a group's page offers a new page in the group's folder first ("New page for @dev: …"), then a new shared page ("New shared page: …"), and of the pages, the group's first, there are those every reader of the page sees: the shared ones and that group's, not your private ones nor another group's; on a shared page nothing of a group's (`js/completion.js`).
**`/new`** (the form without JavaScript) asks someone in a group whom the page is **For**: everyone, one of their groups, only them (`for=group:<name>`, `for=private`; `createPage`), each where they write (`SpacesWritten`: not a space, nor the main space, they only read); someone in no group has the Private box, as before.

### A group's uploads

Uploads for a group's page are the group's: the file is kept in `<group>/_assets/` (`UploadPlace`, `Place.Uploads`; URL `/spaces/<group>/_assets/<file>`) and served to its members only, also as `/uploads/<group>/<file>`, 404 for anyone else and for any other subfolder (`serveUpload`);
an assistant reads and adds them with `read_file` and `upload_file` (`page`), or over HTTP with its user's token.
A file for a page of a group you aren't in is refused, as for another user's private page (Private uploads, above).
A page that leaves the folder takes copies of the group's uploads it shows with it, as every page that moves to another space does (What a move takes along in `docs/spec/spaces.md`).
A page that moves to another space shows the lists it showed (`listsKept`, the `tasks` kind's `Rewrite`, which the move's own write asks through `Pages.Kinds`): a plain name in its embeds that named a list of the space it leaves (`[[tasks: list=todo]]`, read in its page's space) becomes that list's address (`dev/todo`, `main/todo`), as a moved upload becomes its copy, where every reader of the page's new place sees the space it left (`Within`); elsewhere it stays plain, as Zonewiki writes no space's name on a page read by people outside it (and `private/todo` would be each reader's own list); a name that named no list, an address with its space and a link to `/tasks?list=` (read where there is no page) stay. A note appended to a page of another space keeps its lists the same way. Restored, the page's old text reads in its old space as it did.

### A group's search, guides and tasks

**Search**: a group's pages are searched by its members and nobody else, as a user's private pages are by them, and a group's words take part in no one else's ranking (Who searches what in `docs/spec/search.md`).
**Guides**: a group's guides are its space's owners' (`GuideRefused`): `dev/AGENTS.md` steers the assistant of everyone in dev, so the others in the group read them and don't change them (Guides in private and group folders, above).
**Its task lists are kept there too**: a group's lists and their tasks are in `<group>/_tasks/` (A group's lists in `docs/spec/tasks.md`), which a page anywhere can show (`[[tasks: list=dev]]`, to who sees the list).
A `[[task:…]]` on a group's page counts as its title in search only for a task everyone sees, as on a shared page.

### A group's pages and assistants

A group's page is a page at a path, so there is nothing new to call (`docs/spec/mcp.md`): `write_page` with `dev/…` makes one, `rename_page` moves one (to another space by whoever writes in both, asked first, with its `confirm`: Who may move a page to another space, below), `upload_file` with `page` keeps a file with it.
An assistant is told who sees a page with every answer about one that isn't everyone's ("seen by: the space Recipes (@family, bob: …)"), and the instructions name the folders of the groups its user is in.

**What Zonewiki didn't see saved** in a group's folder (written on disk) has no known author: before a write that may change many pages by someone who isn't in the group, where that write writes such a file, it is committed as Zonewiki's ("Save 3 files in dev"), so nobody's commit carries text they don't see (`CommitOthersDrafts`).
A move commits first only what lay uncommitted in the files it writes: the pages it moves and the pages and task files whose links it re-points (`othersFirst` in `go/internal/pages/pagemoves.go`);
what lies uncommitted anywhere else, in a space where its links follow too, stays as it lay, committed by nobody.
The files a mover doesn't see are committed with their re-pointed links as Zonewiki's, not in the mover's commit (Who commits the links in `docs/spec/editor.md`), in the main space as in a made space.

### What a group's folder is not

Encrypted, or hidden from whoever has the wiki's folder or its repository (as private pages).
Not a folder whose readers some of its members only are: a group is who it is for.
(A group is named people, and no folder: A group of your own, above.)

### Tests of group pages

`tests/test_group_pages.py` gives the group dev a page (committed, deleted, uncommitted), an upload and a guide holding a word no answer to anyone else may contain.
`tests/test_places.py` asks the probes of a user's private place of it too, aimed at the group's folder, as an editor and as an admin who are not in it: every route and MCP read tool, and every write (the folder's files stay byte for byte).
Of those probes the group's folder takes the ones that have to do with pages and files, and adds its own (its guide, its uploads and home, its folder renamed);
the probes of alice's private tasks and lists are left out, since a group's folder holds none: a group's lists are probed in `tests/test_group_lists.py`, which has no completeness check.
Further tests in `tests/test_group_pages.py` cover its members, a viewer among them, joining and leaving without a restart, a group made of groups, the moves, uploads, the guide, the history and a folder of no group.
`TestGroupFolders` in `go/internal/access/access_test.go` has the rule's table, `TestAGroupsPagesAreInItsMembersIndexAlone` the search.

## Who may move a page to another space

A page's place says who sees it (In short, above), so moving a page is how it goes to other readers, and one rule says who may: Private pages and Group pages, above, both follow it.
It is one rule for a rename, Move to space… and Make shared…, Move to wiki, a folder move, and an assistant's `rename_page` and `file_note` (`checkReaders` and `MoveAsk` in `go/internal/pages/moveuploads.go`, `MoveQuestion` in `go/internal/shared/movequestions.go`).

| Rule | |
|------|--|
| Who may | whoever writes in the space the page leaves and in the one it enters (`CanWrite` of the old name and of the new) |
| Asked first | always when the two spaces differ, with who will see the page and who no longer will |
| Links to it | re-pointed on the pages and in the tasks whose readers all see the space it enters: that space's, its members' personal spaces' and the mover's own (those of the space it enters that the mover writes in the move's commit, the others in Zonewiki's right after it); elsewhere, the space it left too, they keep the old name and lead to no page (Links in `docs/spec/editor.md`) |

There is no further rule for a move "to fewer people", an admin's neither: an admin moves a page only where they write on both sides, like anyone.
Whoever writes a page can delete it, and whoever reads it can copy it, so such a rule could only keep a page from going quietly, and the question keeps that.
A viewer and a connection that only reads move nothing; a connection given only some of its user's spaces moves nothing between one it was given and one it wasn't.
A guide keeps its rule through a move: a page goes to a guide's name, leaves one, or a folder holding one moves, only by who may write that guide (`adminsOnly` in `CanWrite`).

To whoever doesn't write in a space the move reads as one to a space that isn't there ("“ops/plans”: that folder is in no space of yours", whether or not there is such a space), or of a page that isn't there: the refusal names nothing they don't see.
A folder's move skips the pages its mover doesn't see, so a folder of a space they aren't in is no folder to them, and `~/` or a user's folder in it is refused by its name alone, without saying what is in it (`SpaceTop`).

### What the question says

It names the space the page goes to by its title (a made space's own, else its name; the main space's where its file sets one, else "the main space"; a private space's, the personal one among them, which only its user is ever asked about) and its member list as written, more than eight entries by their number,
and of the people who no longer sees the page and who sees it for the first time, by name, more than eight by their number (`SpaceWords` in `go/internal/access/placewords.go`); who reads a space alone sees it, so is counted among them as anyone is (`losers`):

- "bob, dana and erin will no longer see “plans”, moved out of the main space: in dev, @dev sees it. Links to it on pages they see lead to no page. Its earlier versions stay with the main space."
- "“dev/plans” will be seen by everyone and admins (the main space). Now @dev sees it. New to it: bob, dana and erin. Its earlier versions stay with dev."
- "carol will no longer see “dev/plans”, moved out of dev, and bob will: in ops, @ops sees it. …"
- Where the same people are in both: "“dev/x” moves to Twin team, and the same people see it there: @dev sees it, as @dev sees it now."

Each sentence ends with where the page's versions so far stay, as a page's history doesn't cross spaces ("Its earlier versions stay with dev."; of a folder's pages, "Their earlier versions …"), in the browser and in an assistant's refusal alike.

After them it lists the files of the space the pages leave that the move copies to the uploads of the one they enter, by name, a copy under another name with both ("The files it shows are copied to ops: “a.png”, “b.png” as “b-2.png”.", of a folder's pages "The files they show …", a sentence for each space the copies go to; `MoveAsk` in `go/internal/pages/moveuploads.go`); none that is there already with the same bytes, and nothing for a move within one space.
The yes is to that list too: a file uploaded between the question and the yes that the move would copy makes it another question, asked again with the file named, and nothing is copied before it is.
Then it lists the links on the pages that become plain text, their targets in a space not everyone where the pages go sees (What a move does to links in `docs/spec/spaces.md`), as written, for each space they go to: "Links on it to pages not everyone in ops sees become plain text or lead to no page: [[plan]], [[roadmap|the roadmap]]." (of a folder's pages "Links on them …"; `plainSaid` in `go/internal/shared/movequestions.go`); each link once, cut at 60 characters, more than eight the first eight and "and 3 more".
Its facts hold every link whole, by page, so the yes is to them: a link typed or taken out since asks again, and nothing is written; where nothing else is asked (the same people see the pages there), this sentence is the whole question.
A relative markdown link listed there stays a link but leads to no page there (`refusedAt`): the sentence says "or lead to no page" for it.
The asker sees nothing new by it: the links are text of pages they write, the space named is one they write in, and no target is looked up.
Last, and for a move within one space alone, it says which open share links will show a page where it goes that they don't show now, by what they lead to and until when: "Whoever has the share link to main/plans/, without an account too, will read “main/idea” there, until 30 January." (`sharesGained` in `go/internal/pages/openshare.go`); each link is among what the yes is to, a move is refused while it can't be told which links are open (their file can't be read, or a link is refused only by settings whose sweep isn't written yet, and may open again: `OpenShares` in `go/internal/access/sharelinks.go`), and an undo asks nothing.
Where the copies can't be worked out (something in the way of the uploads' folder there, a file that can't be read), Move to space… says why for that space in place of its question, and it can't be chosen (`ShareTarget.Refused`).

A folder's move asks once for all its pages ("2 pages (notes/a …)"): one sentence for each space its pages leave and the one they enter, each with its own pages and people.
A sentence of who no longer sees them names the space they leave as well ("…, moved out of the main space: in dev, …").
The asker writes in both spaces, so they see both lists; to anyone else the question is never put.

**A yes is to the question it answers**: it carries the name and a digest of the question's text (`dev/plans#3fa1c2d4e5f6`, `ConfirmValue`), and the server puts the question again before it moves: one that changed in between (a member list, a page put into the folder) moves nothing and is asked again, so a yes never moves what it wasn't asked about. A yes to one name is none to another.
In the browser the rename dialog (the view's, or the editor's with `from=edit`) comes back with the name alone (`rename_name`), the question put again by the server of that name, and **Yes, move it**, which sends the yes (`confirmed`).
Move to wiki comes back the same way (`promote_to`), filled in with that name; no question and no refusal shown is read from a request, so a link can't put words of its own in the dialog; Move to space… and Make shared… show each place's question beside it, so choosing one sends the yes to it (`share_to`), taken only for a place they still offer.
An assistant is told the question in the refusal of its first try ("Not moved: … call again with confirm="dev/plans#3fa1c2d4e5f6" …"), and passes that exact value with the second.

**What those left out keep** is what they had: the page's history is read by its path, so its versions up to the move are theirs to read (and a link to it on a page they see is plain text from then on); nothing written after reaches them.
**The space it left lists it in Deleted Pages**, as a deleted page (`ListDeletedPages`: a rename into another place, as the history reads the two names, `HistoryPlaceOf`; a folder's move lists each page): whoever writes there restores the version that space last had, at the old name, as a page of its own, while the moved page stays where it went.
A folder's move, or Make this a space…, is one line in the Changes of the space it left, which offers nothing to bring it back: its pages come back one by one from Deleted Pages.
The line names the old name alone, and is shown to who reads the old name's past (`CanSeeInHistory`; Deleted Pages also asks `SeesPast`, which in sharing mode hides a noshare folder's pages), so a member of only the space it entered finds nothing of it there.
A rename inside one place is no delete, nor was the move into `spaces/` (`private/alice/x` became `spaces/~/alice/x`, still hers), and a page moved back, or made anew at the old name, is there again and not listed.

### Why moves are ruled so

**A task and a list go to another space as a page does**: by whoever writes in both (a list: who manages it), asked first, with no further rule for fewer people (Moving a task or a list to another space in `docs/spec/tasks.md`).
**Who may delete or manage is per kind, on purpose**: a page by whoever may write it; a task by who made it or its space's owners; a list by its owners or its space's owners; a comment by its author or its space's owners; a guide by who writes it (an admin the wiki's, a space's owners theirs).

## Private tasks

A task can be private: only its user sees it, on every task list, in search, on pages and to their assistant.
**Private and shared are said of lists, not of tasks**: a task is private when it is in your **Inbox** (it has no list yet: every new task starts there unless it is made in a list or names one) or in a private list of yours (Lists in `docs/spec/tasks.md`), and a task in a shared list is shared.
**A shared task is always in a list**, so nothing is everyone's without a place.
**Where a task is kept is the one thing that decides who sees it; its tags never do**, and its list is what says where it is kept.
Everything else (shared tasks) is its list's space's to see and change, as that space's pages are: a main space list's tasks are the main space's people's, a made space's list's its members'.

**A private task's place in the manual order is its own space's**, a number among your own tasks alone (The manual order in `docs/spec/tasks.md`): each space has its own order, room is made among a space's own tasks only, and nobody else's write reads or renumbers yours.
Nothing of the task is read or shown for anyone else, the task's file is written in a commit of Zonewiki's own that names no task, and only its user's history shows that commit.

### Making a private task

You make a private list with **New list…** and **Only you** in its **For** (Making a list in `docs/spec/tasks.md`), and a private task by making it: from anywhere (`c t`, New task: the Inbox), or in a private list, with the dialog's **List** field or in a view of the list.
The dialog says under its fields who sees the task ("Private: only you see this task.").
Cards of private tasks show a lock (`.task-private`).

**A new task is private until it is filed**: from New task, `c t` or an assistant's `create_task` without a list it is in its maker's Inbox (The Inbox in `docs/spec/tasks.md`).
The dialog says so under the title: "Adds to your Inbox: only you see it.", for a shared list "Adds to the list team: the main space sees it.", and for a made space's list "Adds to the list hiring: only the space hiring sees it."

**A shared task can't be made private**: your private lists and your Inbox are off in its List field, and the API and `update_task` answer 400, "A shared task stays shared" for a private list, "A shared task is always in a list: move it to another shared list" for the Inbox (`ErrSharedListed`).
**A tag never moves a task**: adding a tag with a private list's name to a task, in the modal, a batch or `update_task`, leaves it where it is; such a tag on a shared task shows to everyone, as any tag.

### Sharing a task

Moving a task out of your Inbox or its private list to a shared list (`list` in `PUT /api/tasks`, `batch-update`, `update_task`, asked first as any move to another space and made with its `confirm`: Moving a task or a list to another space in `docs/spec/tasks.md`) moves it from your files to the shared ones, in one commit;
it is an event in the task's History (`shared`, by who did it; older tasks may show `private` events from when tasks could move the other way).
Without its yes such a move is a 409 with the question; a shared task into a private list or an Inbox is a 400 always.

**A task you share is yours to do, unless the write says otherwise** (`sharedBy` in `go/internal/tasks/taskfields.go`): shared without a word of who has it, it is assigned to who shares it, so it stays in their My tasks; a write that names someone, or no one (`assignee: null`), decides for itself.
One rule for every door: the dialog (which shows your name, to be taken off), a move, a drop, a private list made shared or deleted into a shared one, an assistant's `update_task`.

Making a private list shared (**Make shared…** in its **List settings…**) shares its tasks with it, and deleting it into a shared list does when the dialog's box says so (into your Inbox its tasks stay private).
The tasks' undo of an edit doesn't put a task that was private back in its list, so it never tries to take a shared task back.

### Another user's private tasks and lists

**Another user's private task is no task**: by id the routes answer 404 as for an id no task has (`DELETE /api/tasks/<id>` of an unknown id stays a 204, as before);
lists, counts, Closed and its years, the due count, Linked tasks and the section chips leave it out;
a `[[task:…]]` to it renders as for a deleted task.
A shared page that refers to a private task doesn't carry its title into the search index (search's `pageWords`, the `task` kind's `Words`, carries a task's title only where every reader of the page sees the task: a private page's own tasks, the main space's in a page of the main space or the wiki's guide; never by way of another space: a task in a made space's list, or the main space's, isn't in the search text of a private page or a made space's page, which an assistant's connection given that page's space but not the task's would read in `search_wiki`).

**Another user's private list is no list**: it is in no switcher, no List field and no answer; its name on a shared page (`[[tasks: list=gifts]]`) is the shared list of that name or none ("There is no list #gifts"), to its owner too, so a shared page shows everyone the same.
A name is one list's in its space only: two users can each have a private `gifts`, and the main space and a made space one each beside them; each is named by its address, `gifts`, `private/gifts`, `dev/gifts` (A list's address in `docs/spec/tasks.md`).
Renaming, deleting, sharing, pinning or setting another user's list is refused as for a list that isn't there (404).

**Pins are per user** (`pinned` in their registry): which lists are pills of their list switcher; one who has set none has none.
A pin decides nothing about who sees a task or whose it is.

### How private tasks are kept

A user's private tasks are in `~/<user>/home/_tasks/`, in the same files and folders as the shared ones in `_tasks/`, beside their lists' registry;
a write that puts a task in a list sets where it is kept (`applyList` in `go/internal/tasks/taskfields.go`), and the task moves between the files in one commit (Private tasks' files in `docs/spec/tasks.md`).
**Importing a deleted task again**, with no place named, puts it back where it was (`placeSnapshot`: in its list, when you still have one of that name that is as private as the task was, of its space; a task whose list is gone, or isn't one you see, private or shared, in your Inbox, tagged `#imported`; refused where you see the list but don't write in its space; never a private task into the open, nor a space's task into another space's list: Where imported tasks go in `docs/spec/tasks.md`).
Where the deleted task's files are still in its old space's folder, an import that would put it elsewhere leaves it out ("may be elsewhere"); it can still be imported on a list's view of that space.
**A series' next occurrence** stays in its list, so private (`spawnRecurring`).
**A private task's pasted files are private too**: a file pasted in a task's dialog is the task's, kept in its space's folder (`~/<user>/home/_tasks/files/<id>/_assets/` for a private task) and seen by who sees the task; shared, the task takes them along into its new space (the editor sends the task's id with the upload, which wins over its page; A task's files in `docs/spec/tasks.md`).
**History**: `~/<user>/home/_tasks/` files (the task files and `lists.json`) show only to that user in history views (`CanSeePath`); the commit messages of task writes ("Update task") name no task.
A private list's own commits name it ("Create list #gifts", in your files): they show to you alone.

## Assigning tasks

A shared task can be assigned to one user: who does it.
One, not several, so that "who has this?" has one answer; someone helping goes in a comment or a tag.
It is information: it never changes who sees a task or who may change it, and whoever may change a shared task may assign it to anyone who writes in its space, themselves included, or to no one (Who can be assigned, below).
A private task is its user's: its assignee is you, and for someone else it goes to a shared list (A private task is yours, below).

You assign a task in its dialog or by ending a new task's title with `@name`, see who has it on its card, and filter a list by it (`@anna`, `@me`, `@none`).
A page can show each user their own tasks with `[[tasks: assignee=me]]`, several selected tasks are assigned at once, and an assistant assigns and asks for "my tasks" through the MCP tools.
What happens on a task you have to do with is told to you, in the app and, where you ask for it, by mail (News on your tasks in `docs/spec/tasks.md`: whose news a task has, following a task, the marks and counts, mentions, mail, what you have seen).
Not there: a group as an assignee, and rules that go by the assignee (who may close a task).

| Where | How |
|-------|-----|
| The dialog | the **Assignee** field, after Tags |
| A new task's title | `@name` at the end |
| The card | `@anna` after the tags; in a wide list `anna` in a column left of the dates |
| The filter | `@anna`, `@anna\|bob`, `-@anna`, `@me`, `@none` |
| A page | `[[tasks: assignee=me]]` |
| By person | a section per assignee, on the Open tab |
| Several at once | **Assign…**, or **a** on the selected tasks |
| A private task, to someone else | any of these, and then a shared list (A private task is yours) |
| An assistant | `assignee` in `create_task`, `update_task` and `search_tasks` |

### A private task is yours

A task in your Inbox or in a private list of yours is yours, and the screen says so wherever it says who has a task:
the dialog's **Assignee** field holds your name, **Assign…** has your name ticked, By person has it under **You**, `@me` finds it, and it is in My tasks.
It is never no one's: the name has no ×, **No one** isn't offered for it, and a drop on Unassigned isn't taken.

**To give it to someone else, name them, and then choose a shared list.**
A task for someone else is shared work, and they have to see it: so the name alone changes nothing, and the list is asked for next, by each door in its own place.

| Door | It asks for the list |
|------|----------------------|
| The dialog's **Assignee** field | in the dialog's **List** field, which is marked and lets only shared lists be chosen; a line says why ("A task for bob needs a shared list: choose or make one in List."), and Save waits for one |
| **Assign…**, **a**, a drop on someone's section By person | in the move dialog, opened next: "Give 1 task to bob: choose a shared list" |
| An assistant, the API | `list` (with its `confirm`) in the same write as `assignee`; the name alone is refused, saying so |

Only the shared lists of spaces that person writes in are offered, and **New list…**.
Choosing one shares the task there and gives it to them in one write: everyone who sees the list sees the task from then on, and it can't be made private again, which the dialog says before the choice.
Nothing is chosen for you, and Cancel leaves the task yours.

**No name is kept with a private task**: whose it is is where it is kept (its place, `Task.Owner`), so its file and the API's answers have no `assignee`, and nothing can disagree.
Your own name in a write (`assignee: "me"`) is what the task is already: it is taken, and nothing is written.
Shared by you, a task gets your name unless the write names someone (Sharing a task, above), so what the screen said before is what the file says after.

### In the dialog

`js/taskfields.js`: the **Assignee** field, after Tags, on every task.
On a shared task it holds who has it (empty: "No one", which goes once a name is there); on a private one your name, as a chip without × (`drawYours`, `.tag-chip-yours`; its tooltip: "A private task is yours. Name someone else to give it away: it then goes to a shared list").
Type `@` (everyone, yourself first) or the start of a name; Tab or Enter completes it to a chip, and another name replaces it; the chip's × or Backspace takes it off.
`me` is yourself, `none` no one: typed whole they offer no names. The name there already is offered only when typed whole, first.
A name that is no user who can be assigned is not saved: the dialog stays open and the field says so.
On a private task another name asks for a shared list (`askForList`): the List field is marked (`.task-prop-warn`) and lets only the shared lists of spaces that person writes in be chosen, the line under the fields says why ("A task for bob needs a shared list: choose or make one in List."; `#task-edit-list-note`, `.task-edit-target-warn`; under the title of a new task, Where a new task goes in `docs/spec/tasks.md`), and Save without one says so on the List field.
With the list chosen the line says who will see the task and that it can't be made private again ("Who is in the main space will see and change this task. …", for a made space's list "The members of the space hiring will see and change this task. …"), and Save sends the list, `share` and the name together.
The name taken off, or your own typed, the task is yours again and nothing is asked; a task taken back to a private list before Save loses your name as one it keeps.
A new task starts with the one user the filter names (`@anna` or `@me`; `filterDefaultAssignee`), as it starts with the filter's tags.

### In a new task's title

`TasksCore.parseQuickAdd`: `@name` at the end, among the other shorthand ("Call Sam @bob #work tomorrow"), with completion as you type it.
Only the name of a user who can be assigned, or `@me`; anything else stays in the title (`bob@example.org`, `@home`), as does a second name.
Not in a private list you chose for the task, nor in the Inbox once you chose it yourself: there `@name` is text (a title may end in a name), and the Assignee field is where someone is named.

### On the card

`.task-assignee`, after the tags (in a wide list a column left of the dates, without the @: `tasks.md`, Cards): `@anna`, your own name in the accent colour, a former assignee's struck through.
A task no one has says nothing, but in My tasks "Unassigned", in the same place and style: a task there is yours unless its card says otherwise (Show unassigned in My tasks in `docs/spec/tasks.md`).
Not where the view says it: in My tasks your own name, By person any name but a former assignee's.
**The History** reads "Assigned to bob (was anna)" and "Unassigned (was bob)".

### In the filter

`TasksCore.parseFilter`/`matchesFilter`, given `people`: `@anna`, `@anna|bob` (either), `-@anna` (not hers), `@me` (yours), `@none` (no one's, a former assignee's included).
A private task is its user's own: it is `@me` to them, and not `@none`.
A completed word becomes a chip, as a tag does; the suggestions are `me`, `none` and the users who have tasks among those the other words leave visible.
`@` on the list focuses the field and starts a name.

### On a page

`[[tasks: assignee=me]]` shows whoever looks at the page their own tasks, `assignee=anna` hers, `assignee=none` those no one has (a former assignee's included); `a|b` either's, `-a` not theirs, and it joins `tag=` and `list=` (Task list embed in `docs/spec/tasks.md`).
The chip is locked there, as a `tag=`'s is.
A new task in such a list is assigned to the one user it names (`me`: whoever makes it), so it shows up where it was made; `a|b`, `none` and `-a` give it no one.
List settings has it under More, "Shows only the tasks of".
`/tasks?assignee=…` filters the same way, with an ordinary chip.

**The counts** on the Tasks links and the list switcher count what each user's lists show them: `assignee=me` is whoever asks (`AssigneeParamMatches` in `go/internal/tasks/tasksyntax.go`, the server's mirror of the filter).
An export of such a list holds the tasks it shows (`/api/tasks/export?assignee=`).
**My tasks**, where the Tasks links go, is what is yours: of the shared tasks those assigned to you, whatever list they are in, and your own private ones; an unassigned shared task is its list's backlog, in the My tasks only of who shows that list's there (My tasks in `docs/spec/tasks.md`).
Zonewiki assigns a new task to no one; its maker says who has it.
Only a task of your own that you share is yours unless you say otherwise (Sharing a task, above).

### By person

The Open tab's control, on a shared list and All tasks (Views in `docs/spec/tasks.md`): the tasks in a section per assignee, Unassigned and your own first, so a team sees who has what; a card dragged onto a section is that user's.

### Several at once

`openBulkAssignModal` in `js/taskselect.js`: **Assign…** in the selection bar and in the menu of a selected card, or **a** on the selected tasks (one is enough).
The dialog lists the users who can be assigned in every selected task's list (a group's list narrows it to its members), yourself first, then **No one**, with a field to find a person when there are many; the row of who has them all is ticked, one who has some says "1 of 4".
A click (or ↑/↓ and Enter) assigns them in one `batch-update`, and the toast ("3 tasks assigned to bob") has one Undo for all, which leaves no trace in their histories.

**Private tasks among them are yours** (A private task is yours): they count for your row, a line says so ("This task is private, yours alone: for someone else, you choose a shared list next.", "One of them is private, …"), and **No one** is for the shared ones (not offered when every task is private).
Your own name leaves them as they are.
Someone else's opens the move dialog for them (`openBulkListModal` with `giveTo`; The move dialog in `docs/spec/tasks.md`): "Give 1 task to bob: choose a shared list", the line that they will be seen there and can't be made private again, the shared lists bob sees and **New list…** (a shared one: no Private box).
A choice writes everything at once (`giveTasks`: the private ones `list`, `share` and `assignee`, the shared ones `assignee`), and the toast says it: "1 task shared in list “team” and assigned to bob", or "3 tasks assigned to bob, 1 of them shared in list “team”" with an Undo for the shared ones' assignee (what was private stays shared).
Cancel there changes nothing, the shared tasks neither.

### Handing on someone's tasks

The tasks of someone who can no longer be given any: the admin page's Users tab says under a disabled user's (or a viewer's) name how many open tasks they still have in the main space, "2 open tasks in the main space to hand on", linked to `/tasks?view=open&assignee=<name>`; select them there and Assign….
`zonewiki user disable` and `user remove` say the count too, a count of none as well (`HandOnNote`).
A task that also lies in a closed file, a write having stopped between the two, counts only where the open copy is the newer one, as on the Tasks page (`Store.OpenOf`).
The dialog of **Remove…** says the count for any user, "2 open tasks in the main space are assigned to them and will count as no one's: hand them on first", as no row says it once they are gone.
Tasks in other spaces aren't counted, as the admin may not see them: a row or a dialog without a count doesn't mean that the user has no tasks.
An admin who isn't in the main space (`SeesShared`; no one is where its file can't be read) gets neither a count nor that they couldn't be counted on the Users tab: no row says anything, and the dialog says the same of every user, whatever tasks there are, "Open tasks in the main space aren't counted, as you aren't in it: some may be assigned to them."
Handing them on is for someone who is in it.
Where a task file of the main space can't be read, the row, the dialog and the commands say that the tasks couldn't be counted, never that there are none (the commands on stderr); the user is disabled or removed all the same.
Until then they show under `@none`.
A removed user's open link (an invite not taken, a reset) goes with them, by the command as by the admin page's Remove, and where it can't be ended they aren't removed (`BeginRemoval`): whoever is added by that name later doesn't get in by it.

### Who can be assigned

`Assignable` in `go/internal/people/users.go`, `ApplyAssignee` in `go/internal/tasks/taskfields.go`: a user who is not disabled, not waiting for approval and not a viewer (who couldn't complete the task or comment on it), and who writes in the space of the task's list, the main space too (Assigning in a group's list in `docs/spec/tasks.md`, with its refusals; `TestATaskIsGivenToWhoWritesInItsSpace`).
Any other name is refused with a 400 that says why (`NotAssignable`: "… is not a user of this wiki", "…'s account is waiting for an admin's approval", "…'s account is disabled", "… is a viewer, and a viewer can't change tasks"), and nothing of the write is kept.

**`me` and `none` are reserved names**, since they are the words for whoever is signed in and for no one (and `anonymous` too: User names, above).
No user has one: `zonewiki user add`, an invite, sign-up and the first-run page refuse it ("… can't be a user name"), and a settings file that has a `[user me]`, `[user none]` or `[user anonymous]` (written by hand) is refused like any other mistake in it: Zonewiki doesn't start with it, and a running Zonewiki keeps the settings it had.

**A private task is its user's, and nobody else's** (A private task is yours): nobody else sees it, and it keeps no name.
`assignee` with someone else's name on a private task is a 400 ("A private task is yours: to give it to bob, put it in a shared list in the same write (list; asked first, as a move to another space is)"); with the user's own name, `me` or none it changes nothing and is taken.
A write that shares a task (`list`, said yes to) assigns it at once (`applyList` runs before `ApplyAssignee`).
So a task for someone else is made in a shared list: the dialog asks for one when you name someone (Where a new task goes in `docs/spec/tasks.md`).

**Only a change is checked.** A write that names the assignee the task already has changes nothing and is never refused.
So a task keeps the name of a user who was disabled, removed or made a viewer since, through every other edit: the name stays in the file and in the API's answer, and can be taken off or replaced.
A name the task had before is taken back as it is (`hadAssignee`: its history says so), so undoing the change that replaced a former assignee works; on any other task that name is refused.

**A former assignee counts as no one.** A task whose assignee can no longer be given tasks matches `@none` as well as the name, so it comes up where the team looks for what nobody has, and can still be found by the name to be handed on (`TasksCore.assigneeIs`).
Its card and the dialog show the name struck through.
Nothing unassigns such tasks on its own: disabling is undone by enabling, and the settings file is also edited by hand, with no one to name as a rewrite's author.

### How assignees are kept

**The field** is the task's `assignee`, a user's name, kept in its file after `tags` (`Task.Assignee` in `go/internal/taskmodel`; Task fields in `docs/spec/tasks.md`).
A task without one has no such key.

**Assigning** is a task write like any other: `assignee` in `POST /api/tasks`, `PUT /api/tasks/<id>` or `batch-update` (`ApplyAssignee` in `go/internal/tasks/taskfields.go`).
The value is a user's name, `me` for whoever writes, or `""`, `null` or `none` for no one; a leading `@` and the case don't matter (`taskmodel.CleanAssignee`).

**History**: a change is the event `assigned`, with `from` and `to` (the names, `null` no one) and `by` whoever did it (History in `docs/spec/tasks.md`).
A new task's first assignee is part of `created`, as its first dates are.
An undo that sends the task's old `history` leaves no trace, as for the dates.

**A series** carries its assignee on: a recurring task's next occurrence has the same one (`spawnRecurring`).

**Imported tasks** (`POST /api/tasks/import`; `sanitizeSnapshot`) have an assignee only as a write would take it: a name that can be assigned here, on a task that isn't private.
So an export from another wiki doesn't bring its people along; the import's toast says how many tasks lost their assignee (`unassigned` in the route's answer).

**Assistants** (`docs/spec/mcp.md`): `create_task` and `update_task` take `assignee` (a user name, `me` for the assistant's user, `none`), `search_tasks` filters by it (`assignee=me`: "what do I have to do"), and a task's text says who it is assigned to.

**The names** come with the page's tasks: a page view with a task list, and `/tasks`, carry them in the data block that brings the open tasks along (`"people"` in `tasksInitial`; `setPeople` in `js/taskutil.js`), so the list is drawn with no request.
Any other page (New task from anywhere, the editor's Make task) asks once, `GET /api/tasks/assignable` (`loadPeople`; `people`): `{ "users": [...], "me": "<who asks>" }`, the users who can be assigned, A–Z, for anyone signed in (a viewer too: they see the names on the tasks anyway).

A name that isn't a user who can be assigned is a 400 (`NotAssignable`), unless the task had them before (a former assignee may be given it again: its history says so); an asker with no name gives a task to no one (400). Only a change is checked, so a task keeps the name its file has through reads and writes, and the API shows it.

## Who made a change

### Commits

Every commit Zonewiki makes for a user's action names them as its author, `alice <alice@zone>` (`Land`, its `Landing`'s `User`); the committer is git's `user.name`, as below.
Commits run one at a time (`CommitMu` around `git add` and `git commit`), and each commits only its own paths, so one user's files never go into another's commit.
**A draft's other writers are its co-writers**: a version that takes in a draft (by a write over it, by committing it as it is, or by its files on disk) names every writer of that draft but its author in a `Co-authored-by: bob <bob@zone>` trailer, git's own key, in the order the draft names them, each once (a visitor as `anonymous <anonymous@zone>`; `store.Store.LandWrites`, `storage.CoWriterTrailer`), on git and on SQLite alike; a commit of Zonewiki's own names every writer.
Where who wrote a draft can't be read, the write is refused and nothing is written, never a version without its co-writers.
The history reads a co-writer only from such a trailer with the address Zonewiki writes for the name (`CommitMark.With`, from git's log format and from the message alike); another address (`bob <bob@example.com>`, a forge's user) names no co-writer.
Commits Zonewiki makes on its own (start-up, archiving the tasks, the links a move re-points elsewhere than where the page went: Who commits the links in `docs/spec/editor.md`) are Zonewiki's: each names `Zonewiki <zonewiki@localhost>` as its author itself (`commitAuthor`, `zonewikiCommitter`), whatever the repository's config, the machine's or the server's environment (`GIT_AUTHOR_NAME`) say (`TestZonewikisOwnCommitsNameTheirAuthor`).
The committer is git's `user.name` and `user.email`: in a repository Zonewiki makes (`MakeSpaceRepo`) that is `Zonewiki <zonewiki@localhost>`, set in the repository's own config.
In one it finds (`GitSetup`), a name or an address git has already (the repository's config, or the machine's, `~/.gitconfig`) stays, and each of the two that is missing or empty is set to Zonewiki's (`GiveCommitter`); where git can't say whether there is one, nothing is set and the log says so.
The history shows no name for a commit by `Zonewiki` (`CommitAuthor`), nor by `Zone`, its name in an older wiki's history; a commit by any other name shows it, one of Zonewiki's own from before 2026-12-21 under a machine's name too (until then they took git's `user.name`; it is never taken for a user's: a user's address ends in `@zone>`), and so does one made by hand with git.
**A user's own change** is a commit Zonewiki wrote for them, its author's name and address exactly `alice <alice@zone>` (`history.WrittenFor`): what the watch takes as no news, Changes' "undone" sentence, "your assistant" and the editor's "who changed it" ask that, and a public wiki's visitor is told a name only on a commit by `anonymous <anonymous@zone>`.
A commit made by hand in their name with another address (`alice <alice@example.com>`) is someone else's, as is an author git can't give; so is one from 2026-10-27 to 10-31, when Zonewiki wrote `alice <alice@leaf>`.
The SQLite store's versions carry the same author and address: the store hands the address down in the `Landing` (`storage.Landing.Email`, `history.AuthorEmail`; a visitor's version is `anonymous <anonymous@zone>`, Zonewiki's own has none), so a user's own change is theirs on either store (`TestASQLiteVersionCarriesItsAuthorsEmail`, `TestNewsOwnChangeIsNoNewsOnEveryStore`). A version a SQLite wiki made before 2026-12-14 has no address and reads as someone else's: its change is told once more rather than never.

#### A draft is committed in its writers' names

Zonewiki remembers who wrote a page's uncommitted text, the last writer last (`store.Drafts`: in memory on git, in the entry's row on SQLite; the editor's auto-save and a ticked checkbox note it, a commit of the file forgets it).
An editor's save that rests on the page's text (its hash checked, merged, a tick: Another user's draft in `docs/spec/editor.md`) joins another user's draft there, no version between; the version that later takes the draft has its last writer (or who pressed Done) as author and the others as co-writers. A version's author is one of the draft's writers wherever any is known (a hand edit's has none: then who pressed Done): Done that changes nothing, pressed by a user who wrote none of the draft, commits it as its last writer's `Save <slug>`, the presser not named (`doneAuthor`); a tick makes the ticker a writer, so the idle save may name them.
Before a write that changes other pages on the way (a rename re-pointing links, a folder move, Append to page: `CommitOthersDrafts`, of the files that write writes alone: the pages and task files whose links it re-points, and those it moves or appends to),
a draft another user wrote in is committed first as the draft's `Save <slug>` (`CommitOthersDraft`),
so it is in git under their names,
not in the other's commit as theirs alone;
one person's own auto-saves stay uncommitted.
A write that replaces or removes the page's text (a delete, rename or restore, Keep mine, Reload theirs, every assistant's write, and an editor's save that names no hash, unless the draft is its user's alone) commits whatever the page holds uncommitted first,
the writer's own draft too,
so it is never lost and the write's own commit holds only its change (`KeepPending` in `go/internal/pages/pageops.go`, `KeepPendingPages` in `placelanding.go`: one commit per author and co-writers, the same writers in another order in one, so none names a co-writer of a page they didn't write);
Commit file and Commit all commit a draft as its writers' too (`CommitFile`).
Before Zonewiki exits idle (`ZONE_IDLE_EXIT`) it commits every draft as its writers' `Save <slug>` (`CommitDrafts`), as who wrote it is only in memory;
what a write of Zonewiki's own left uncommitted (its commit failed) is committed then as Zonewiki's.
A page's draft left idle (10 minutes since its last write, 2 for ticks alone) is committed the same way, as its writers' `Save <slug>` (`CommitIdleDraft`; Saved after 10 minutes in `docs/spec/editor.md`), and its watchers are told as of the author's change.
Text whose author Zonewiki doesn't know (edited on disk, or auto-saved before a restart) is committed by the one committing, or by Zonewiki for an assistant's write.

#### In another user's private folder

The folder says whose it is: a write that changes many pages and writes files there
(a rename, folder move or Append re-pointing the links on their pages and in their tasks)
first commits what those files held uncommitted in its owner's name,
one commit per owner (`Save ~/alice/home/diary`, or `Save 5 files in ~/alice/home`; `CommitOthersDrafts`),
so a rename of a shared page never carries their unfinished text in its commit;
their other uncommitted files there it leaves as they are.

### In the history

A page's history shows the author after a version's label ("Edited · alice", `.hist-by`; `GitEntry.Author`, `CommitAuthor`), and the MCP `history` tool adds "(by alice)" to a version's or a change's message.
Zonewiki's own commits show no name (one from before 2026-12-21 the name git's `user.name` had then, where that wasn't `Zonewiki`: Commits, above); a commit made by hand with git shows its git author.
An assistant's commit also says through which assistant (" · alice through …", naming no user " · through …"; in the tool "(by alice through …)") (Which assistant in `docs/spec/mcp.md`).

### Comments and history of tasks

Comments and History events record who wrote or did them (`by`, see Comments and History in `docs/spec/tasks.md`): the cards and the edit modal show "12 Mar 09:30 · alice" (`commentStamp` in `js/taskutil.js`), MCP's task text names a comment's author "(alice)".
Editing a comment keeps its author.
A comment is its author's: only they edit or delete it, and its space's owners may delete any (Comments in `docs/spec/tasks.md`); the task itself anyone who sees it may change.

#### Nobody writes under another's name

`go/internal/tasks/taskby.go`: the routes that take a history or comments (`PUT /api/tasks/<id>` and `batch-update` for an undo, `/api/tasks/import`) get them from the browser, which could say anything.
A `by` that is the sender's own stays;
another user's stays only on a history entry (of that task, at that time, with those dates) Zonewiki has had under that name: it notes them before a request replaces a task's history (`rememberBy`, in memory, the newest 20 000),
so the undo that sends them back is believed, and nothing else.
**An imported task** is its importer's (a non-admin's import: `importedBy`): they made it, every other name on its comments and history is dropped (by no one), and it has no `spawned_from`, also where the task was in this wiki before.
Nor does its history say whom it was given to (`assigned`, `mentioned`: who had a task may be given it again, `hadAssignee`), but for the importer.
Its assignee is one of its list's members, as for any write (else no one: the import says how many).
The undo of a comment's delete brings back only the comment its sender deleted from that task, to the letter (`takenBack`; An undo takes back its own change only in `docs/spec/tasks.md`).
**A history sent for a task that is there** (an undo's) keeps only the entries Zonewiki has had for that task (in its file, or noted before it was replaced; `knownHistory`; an import forgets what was noted of a deleted task whose id it brings, `forgetTasks`), and always its `created` entry:
so nobody writes an event that wasn't, such as a `created` in their own name (who made a task may delete it) or an `assigned` (a task goes back to whom its history says had it), and nobody makes a task no one's by dropping who made it.
Who made it is the task's `created_by`, which no history sent changes.
An admin's import keeps the file's names (a wiki moved, a backup put back).
`TestAuthors` in `tests/test_users.py`.
