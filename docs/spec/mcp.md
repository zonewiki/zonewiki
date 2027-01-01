# MCP server

Part of Zonewiki's spec (see `AGENTS.md` for the index).

How an AI assistant (any MCP client) works with Zonewiki: what the MCP server is, how an assistant connects (a token, or signing in through the browser with OAuth, and what a connection may see and do), the tools and what each does, what every write does, guides, who sees a page, and the links in results.
How it works (the protocol, the instructions, the size of the tool list, retrieval, auth and OAuth's internals) is at the end.

## What the MCP server is

`POST /mcp` lets an LLM client (any MCP client) read and write the wiki and the tasks through tools.
The assistant acts as the user whose token it is: it sees and changes what its user does, no more.
Every write is a version in the wiki's history (a git commit on the git store) the user can undo, marked as an assistant's; where the wiki keeps no history, the instructions say instead that a write can't be undone (`mcpNoHistorySentence`), and `grep_wiki`'s result says its pattern was matched as a Go regexp, naming no git.
A file git ignores (`.gitignore`; Version history in `docs/spec/rendering.md`) is the exception: what is written there is in no version, and overwritten or deleted text is gone.
The answer of each tool that writes pages, uploads, tasks or lists then says so, and names no commit; `delete_page` says that the text can't be restored instead of naming Deleted Pages, of a page in a git repository of its own inside the space's too.
The write's own commit says it of each page it took (`PagesHeld.InVersion`), so git is asked, once, only of the others: ignored, or written as they were.
Where git can't say whether it ignores the file, the answer says that, and promises nothing (`go/internal/mcp/unversioned.go`).

### What the assistant is told

When a client connects, Zonewiki sends it instructions (The instructions, under How it works) telling the model what Zonewiki is,
which tools find what,
to call `zone_help` for questions about Zonewiki itself,
how to write (search before creating a page, extend rather than duplicate, edit_page/append_to_page over rewriting, a summary per write, `read_guides` before drafting),
and that what markdown can't show can be an HTML file on a page (`upload_file`, whose description says what such a file may do).
The wiki's guide follows them (Guides).

**Offer to capture**: when the model researches something elsewhere (an issue tracker, chat, mail, code, the web) and finds a fact a wiki page on the topic lacks or contradicts, it offers to add it, naming the page and each fact in one line, once per answer, and writes only when the user agrees.
So the wiki keeps up with what the user looks up, without the model writing on its own.

## Connecting an assistant

**Two ways in.**
With OAuth on (the default), a client is given only the address, `http://localhost:5080/mcp`: it opens the wiki in its user's browser, they sign in and allow it, and it gets tokens of its own (Connecting with OAuth, below).
Or a client registers the address with the HTTP transport and the header `Authorization: Bearer <token>`, a token that doesn't change, from the page **Connect an assistant** (below) or from `./run.sh user token NAME`: for a client that can't open a browser, or a script.
Either way the assistant acts as the user whose token it is.
A second token of the same owner only reads (A token that only reads, below).

### Connect an assistant

The page `/assistant` (`go/internal/web/assistant.go`, `assistant.html`): the token made in the browser, without a shell on the host.
It is what **Settings** in the user menu opens (its first tab, **Assistant**; The settings pages in `docs/spec/navigation.md`) and makes the token of whoever is signed in, never another user's (no field names one); the shortcuts dialog links to it too ("Connect an AI assistant").
A token is always a user's: to a request with no user of the settings behind it the page and its forms are a 404 (`tokensOwner`; before the naming the gate answers first), and the token is written only into a section of a user who is still in the file (`setToken`).
A viewer may make one too: their assistant reads, and its writing tools are refused.

#### What the page shows

The page says where a client connects (`/mcp` on `base-url`, else on the address the request came in on: `siteURL`), whether there is a token, and has plain forms.
It works without JavaScript.
What is to be copied (the address at the top, a new token, the commands) is a line of its own with a **Copy** button (`.copy-line`, `js/copyline.js`; without JavaScript there is no button, and a click selects the line).
Each of the two tokens is a row (`token_row`, A row's forms in `docs/spec/navigation.md`): "Set" with **Manage…**, which unfolds Make a new token and Revoke, each under its warning, or "None" with **Make a token…** (**Make a read-only token…**).
A refused form comes back unfolded with the reason in it, its password field focused, so the page opens there (`tokenRefused`); a new token is never folded, but at the top of the page.
A shared account has no form: its token is set on the host, and the row says so (Shared accounts in `docs/spec/users.md`).
Where `.zone/grants` can't be read the Connections list says so ("The connections can't be read just now"), not that none is connected: they may still work (`grantsOf` returns the error, logged).

#### Make a token

**Make a token** (`POST /assistant/token`) makes a new token (32 random bytes, as the commands make), kept as its hash in the settings file the way the admin page writes it (`ChangeSettings`, so every rule of the commands holds, and the log says "alice's MCP token (by alice)").
The password is asked again as the token is written, so one set anew meanwhile refuses it as a wrong password does (`passwordStill`).
It replaces the one before, which stops working.
The answer to the POST shows it **once** (`Cache-Control: no-store`), with the line for Claude Code (`claude mcp add --transport http zone <url> --header "Authorization: Bearer <token>"`) and the header for any other client; a click selects each.
The page never shows it again: lost, make a new one.

**It takes the password again** (the user's own).
A token outlasts the session it was made in, and signing out or a new password doesn't end it, so a session someone else got hold of mustn't be enough to make one.
A wrong password is a 403 ("Incorrect password: no token was made."), and counts against the client as a wrong login does (`loginThrottle`: 429 with the wait), so the page guesses a password no faster than the login page.

#### Revoke the token

**Revoke the token** (`POST /assistant/revoke`, no password: it only ends access): the token is taken out of the settings file, the page says so (`?done=revoke`, said only when there is none), and `/mcp` answers 401 for it (403, off, when no token is left and OAuth is off).

#### A token that only reads

A second token beside the first, for an assistant or a script that should search and read and change nothing: a local model, a nightly job (`mcp-read-token` in the user's section of the settings file, `User.MCPReadToken`).
Whoever asks with it is its user as a read-only connection is (`mcpAuthorized` makes the asker with `ReadOnly`; Read-only connections, below): it sees what its user sees, their private pages too, `tools/list` gives it the tools that write nothing, a writing tool is refused before it runs ("This connection only reads: …") and an upload with it is 403.

- **Its own section on the page**, "A token that only reads", with the same two rows: "Set" or "None", **Make a read-only token** (**Make a new read-only token**) and **Revoke the read-only token**.
  They are the token's routes with `kind=read` in the form: `POST /assistant/token` (the password again, shown once: "Your new token that only reads"), `POST /assistant/revoke` (`?done=revoke-read`).
- **On the host**: `zonewiki user token NAME --read`.
- **The two are apart**: a new one of either kind replaces only its own kind, and revoking one leaves the other.
  The settings file is refused when a read-only token's hash is any other token's, its own user's included, since which of the two a call came with must be certain.
- **Either turns `/mcp` on** (`mcpOn`).
- A shared account makes and revokes neither in the browser; a viewer's tokens both only read.

It writes nothing, so no commit names it (Which assistant).
Less to see than its user (Connections given less to see) is a connection's alone: a token has no places to choose.

#### The guide's line on the page

Where the wiki has a guide, a line under the page's first says that assistants connected to this wiki follow it and that it is for everyone who writes here too, with its link, when it last changed and by whom: the name only for who reads the guide's past (The wiki's guide's past outside the main space in `docs/spec/users.md`), no date where its last change isn't known (no git, not committed yet, a history that can't be read), and no line in sharing mode (`WikiGuideFor` in `go/internal/news/guidenews.go`).

#### Connections

With OAuth, the page says how an assistant signs in (the address to paste; the line for Claude Code, `claude mcp add --transport http zone <url>`), and lists the assistants its user allowed: the name each gave, the host its answer went to, what it may do (Read and change, or Only read) and, when that is less than its user, what it sees ("Sees only: …"), since when, the day it was last used with **its changes** under it (Changes by the user through that connection, `?user=<name>&via=<client>`: Filtering Changes in `docs/spec/rendering.md`), newest first.

- **Change…** sets what one may do and see, with the choices its user had on Allow (Change what a connection may do and see, below).
- **End** (`POST /assistant/connections/<id>/revoke`, no password) ends one: its tokens are refused from then on (`?done=disconnect`); another user's is a 404.

### Connecting with OAuth

`go/internal/web/oauth.go`, `go/internal/access/grants.go`, `oauth.html`.
What Claude's apps (web, Desktop, mobile: a "custom connector"), Claude Code (`claude mcp add --transport http zone <address>`, then `/mcp`) and ChatGPT (a connector, in developer mode) do with a remote MCP server: the user pastes the address of `/mcp`, a browser opens, they sign in to Zonewiki and click Allow.
Zonewiki is its own authorization server, on the same address, as the MCP authorization spec (2025-11-25) has it; nothing but Go's standard library.
How it is built (the metadata, registration, codes, tokens, where connections are kept) is in How OAuth works, at the end.

#### Only once named

Someone has to sign in and allow, and a connection is always one user's, so OAuth is on only for a named wiki (`oauthOn`); before the naming the gate answers its routes and `/mcp` first: a `GET` with a redirect to the first-run page, anything else with a 403 (First run in `docs/spec/security.md`).
`mcp-oauth = no` in the settings file turns it off: static tokens only, and the connections there are stop working until it is on again.

#### What reaches it

An assistant that runs on its maker's servers (Claude's apps, ChatGPT) calls Zonewiki from there, so the wiki must be on the internet over https (set `base-url` and `hosts`).
One on the user's computer (Claude Code) reaches any wiki that computer does.

#### The question

The question (`GET /oauth/authorize`, signed in: anyone else goes through the login and comes back, the question kept in `next`): the page says who asks (the name the client gave: it is only a claim), where the answer goes (the redirect URI's host), as whom the assistant will act ("as you, alice"), and for an address on this computer that any program on it could ask in this name.
**Allow** and **Deny**.

- **What may it see?** (`see-spaces` and `see` in the form; Connections given less to see, below): each space the user is in, by its title (the main space first, where they are in it, then the made spaces), under **Only these spaces**, or **All your spaces**, also ones joined later, which is chosen as it comes; and their private pages, notes and tasks, ticked.
- **What may it do?** (`may` in the form; Read-only connections, below): **Read and change** what it sees, as far as its user may (the default), or **Only read** what it sees, and change nothing.
  A form without it gives reading alone.
  One without `see-spaces`, which the question always sends, is refused (400), here and on Change…: nothing is allowed or changed.
  A viewer isn't asked: theirs reads only, and is kept as a connection that only reads, so it stays one if they are made an editor later (then they may give it more on Connect an assistant, with their password).
- The two questions are a template of their own (`partials/reach.html`), which Change… on Connect an assistant shows too.
- **Allow takes the password again** (`POST /oauth/authorize`), as making a token does and for the same reason: a connection outlasts the session, so a session someone else got hold of mustn't be enough.
  A wrong one is a 403 ("Incorrect password: nothing was allowed.") and counts against the client as a wrong login (`loginThrottle`: 429).
- After Allow the page says "Connected" and the browser goes on to the client; Deny goes back to it too (The answer is a page, under How OAuth works).

#### What ends a connection

End on Connect an assistant; the assistant disconnecting, if it tells Zonewiki (`/oauth/revoke`: A client's disconnect, under How OAuth works); its refresh token expiring or being used twice; its user being removed (the Users tab, `zonewiki user remove`); its user setting a new password by a **reset link** (they may have lost the account to someone; the welcome page says so).
A disabled user's are refused while they are disabled, and work again after.
An ordinary new password (Change password, `zonewiki user passwd`) leaves them, as it leaves a static token, unless a reset link for the user is open: then they end, the static token stays (A reset cut short in `docs/spec/users.md`).

#### What OAuth doesn't offer yet

**Not yet**: Client ID Metadata Documents, CORS for clients that run in a browser.
A client that doesn't call `/oauth/revoke` when its user disconnects it (Claude's connector doesn't) leaves its connection in Zonewiki: End ends it.
Tested against real clients so far: Claude's connector, Claude Code, ChatGPT and opencode (What the clients send, below).

#### What the clients send

Observed on 2026-11-28 with the OAuth log on (below), on a hosted wiki over https: ChatGPT on the web (a custom MCP server, added on the free plan) and Claude's custom connector, each connected, then used for a search and a write.
Both connected at the first try and fell back from MCP 2026-07-28 to 2025-11-25.
No refresh came twice, so Zonewiki's one-use rule ended no connection; ChatGPT asked for no `offline_access` and got its refresh token all the same.

| Step | ChatGPT | Claude's connector | Zonewiki's answer |
|------|---------|--------------------|-------------------|
| First call | `POST /mcp` without a token, `User-Agent: Python/3.14 aiohttp/3.14.4`, no `Origin` | `initialize` without a token, `User-Agent: python-httpx/0.28.1`, no `Origin` | `401`, `WWW-Authenticate: Bearer resource_metadata="…/.well-known/oauth-protected-resource/mcp", scope="mcp"` |
| Metadata | `GET` of the resource metadata, `/.well-known/oauth-authorization-server`, then `/.well-known/openid-configuration`; the round from the first call on three times within two seconds | the two documents, no OpenID probe | the two documents; `404` for `openid-configuration` |
| Registration | `client_name: ChatGPT`, `token_endpoint_auth_method: none`, `grant_types: [authorization_code, refresh_token]`, `response_types: [code]`; no `application_type`, no `scope` | `client_name: Claude`, the same, with `application_type: web` and `scope: mcp` | `201`, a client id holding the name and redirect URIs, no secret |
| Redirect URI | `https://chatgpt.com/connector_platform_oauth_redirect` | `https://claude.ai/api/mcp/auth_callback` | registered, and taken |
| Authorize | `response_type=code`, S256 (a 43-byte verifier), `state`, `resource=https://<wiki>/mcp`, `scope=mcp`, `ui_locales` | the same without `ui_locales` (a 128-byte verifier) | The question; after Allow, `code`, `state` and `iss` |
| Token | `authorization_code` with `code_verifier`, `redirect_uri`, `resource` and `client_id`, no secret; `User-Agent: openai-connectors-oauth/1.0` | the same; `User-Agent: python-httpx/0.28.1` | An access token for an hour and a refresh token |
| MCP | `server/discover` with `MCP-Protocol-Version: 2026-07-28` once after the token, then `initialize` (2025-11-25), `notifications/initialized`, `tools/list`; `User-Agent: openai-mcp/1.0.0`. Each chat turn then begins with a new `initialize`, without `server/discover` | `server/discover` (2026-07-28) before each `initialize`, from each of Claude's clients (`clientInfo` `Anthropic/Toolbox`, `Anthropic/ClaudeAI`, `claude-code`); `User-Agent: Claude-User` | `400` "begin with initialize" (Protocol, under How it works), then as for any client; neither asked for `resources/list` |
| Refresh | `refresh_token` with `client_id`, the refresh token and `resource`, once, at the first use after the hour (`User-Agent: openai-connectors-oauth/1.0`); its next calls came with the new token and without a new `initialize` | the same, `refresh_token` with `client_id`, the refresh token and `resource` (`User-Agent: python-httpx`), seen on 2026-11-28 when the user reconnected after more than an hour | A new pair |
| Disconnect | not tried | no `/oauth/revoke`, twice: a disconnect leaves the connection in Zonewiki, and a reconnect registers again and asks the user again | — |

Claude Code (2.1.296, `claude mcp add --transport http`, then Authenticate in `/mcp`), connected on 2026-11-28 at the first try, signs in by itself rather than through claude.ai, as a native app:
its first call (`server/discover`, 2026-07-28, `User-Agent: claude-code/2.1.296 (cli)`) got the `401`; the metadata and registration came from `User-Agent: Bun/1.4.3`, with `client_name: Claude Code (<server name>)`, `application_type: native`, `scope: mcp`, `token_endpoint_auth_method: none` and a redirect URI of `http://localhost:<port>/callback` (a port of its own each time, registered as such: `http` on `localhost` is allowed, below);
the question opened in the user's own browser, with `resource=https://<wiki>/mcp`, S256 (a 43-byte verifier) and no `ui_locales`; the token request was the connector's.
Then `server/discover` (`400`), `initialize` (2025-11-25), `notifications/initialized`, a `GET /mcp` for a stream (`405`, which it accepted) and `tools/list`.

opencode (1.19.6, a `remote` server in `opencode.json`, then `opencode mcp auth <name>`), connected on 2026-11-29 at the first try, also as a program on the user's computer, everything but the question with `User-Agent: opencode/1.19.6`:
its first call was `initialize` (2025-11-25, no `server/discover`), which got the `401`; then the two documents (no OpenID probe) and a registration with `client_name: OpenCode`, `client_uri: https://opencode.ai`, `scope: mcp`, `token_endpoint_auth_method: none`, no `application_type`, and the fixed redirect URI `http://127.0.0.1:19876/mcp/oauth/callback`;
the question in the user's own browser, with `resource=https://<wiki>/mcp`, `scope=mcp`, S256 (a 43-byte verifier) and no `ui_locales`; the token request was the connector's.
Then `initialize`, `notifications/initialized`, a `GET /mcp` for a stream (`405`, which it accepted) and `tools/list`.
Allowed to only read, it was offered only the reading tools, and a `write_page` with its token was refused.

No call had an `Origin` but the browser's own `POST /oauth/authorize` (the wiki's), so the Origin check refused nothing.
OpenAI's help article names only Business, Enterprise/Edu (writing tools) and Pro (reading only); on the free plan ChatGPT added the server and wrote all the same (Changes: "through ChatGPT").

#### The OAuth log

For a client that doesn't connect, whoever runs the wiki can see what it asked and why Zonewiki refused it: `oauth-log = yes` in the settings file writes a line to Zonewiki's log for each request of a connect.
It is off by default.

```bash
./run.sh config set oauth-log yes     # zonewiki config set oauth-log yes, with the binary
./run.sh logs | grep oauth-log        # the lines, as the client connects
./run.sh config unset oauth-log       # off again
```

- **Taken at once**: a running Zonewiki takes the change within a second, from the next request on (the request that finds the change is logged already), without a restart.
  On a host that runs Zonewiki in a container per wiki, run the command in a container on that wiki's folder, as the host's other settings are set, and read the unit's journal.
- **Where the lines go**: where Zonewiki's other output goes, stderr (`./run.sh logs`, a systemd unit's journal), and nowhere else; no route serves them.
- **What is logged**: every request to `/mcp` (the `401` that says where to sign in, and the calls with a token after it), everything under `/.well-known/`, everything under `/oauth/`, `/authorize`, `/token` and `/register` at the root (where a client looks that missed the metadata), and `/login` on its way to `/oauth/authorize`.
  A request the request checks refuse (a `Host` not let in, a cross-site `Origin`, a body too large) is logged too, with its answer.
- **Never a secret**: no parameter a client sends is written, so no code, `code_verifier`, `client_secret`, token, password, `state` or redirect address, and no cookie (What the OAuth log writes, under How OAuth works).
- **Turn it off after**: it is meant for the hour of a connect that is being looked into; every connected assistant's calls are logged while it is on.
  An import leaves it out, as a key of the host's (Moving a wiki in `docs/spec/deployment.md`).

A line is `Zonewiki: oauth-log`, the time in UTC, what was asked (method and path), the answer's status, the client's name as it registered it (`client`, empty where the request names none, as at `/mcp`), its `User-Agent` (`agent`), and for a refusal why, in Zonewiki's words (`refused`):

```
Zonewiki: oauth-log 2026-12-05T14:02:11Z POST /oauth/token 400 client="ChatGPT" agent="openai-connectors-oauth/1.0" refused="invalid_grant: The code was given to another client or redirect URI."
```

### Read-only connections

A connection given less than its user, chosen on the question or with Change… on Connect an assistant (`ReadOnly` on the grant, `read_only` in `.zone/grants`; `Asker.ReadOnly` of who asks with its token, `ChangesNothing` in `go/internal/access/access.go`).
The permission model refuses it every write, as it refuses a viewer's (`CanWrite`, `CanWriteList`, `Writes` of whichever place a write goes to, and `MayWriteTasks`, which the task store asks at every write), whichever tool or route asks; the doors below ask first, for an answer that says why.
It reads as its user does, and changes nothing:
`tools/list` gives it the tools that write nothing (as a viewer's),
a writing tool called all the same is refused before it runs (`callMCPTool`, by the table every tool's writing is in: "This connection only reads: whoever connected you chose that. Nothing was changed. …", so the assistant says what it would have written),
and an upload with its token is 403.
It stays read-only through every refresh of its tokens, until its user lets it read and change again with Change…, with their password (a viewer's can't be: Change what a connection may do and see).
The same user's other connections, and their MCP token, are as they were.
A connection kept from before there was a choice reads and changes, as it did.
A token can only read too: a second one beside the user's (A token that only reads, under Connect an assistant).

### Connections given less to see

A connection can be given only some of its user's spaces (`Less` on the grant: `no_private`, `spaces` in `.zone/grants`; `Asker.NoPrivate`, `Asker.OnlySpaces`).
The question asks **What may it see?**: **All your spaces**, also ones they join later (chosen as it comes), or **Only these spaces**, with a box each for **each space the user is in**, by its title, the main space among them where they are in it (its pages, uploads and lists), and, a box of its own, **their private pages, notes and tasks** (the personal space, the Inbox among them); what is unticked isn't there for the assistant.

| Given | Reaches |
|-------|---------|
| everything | every space its user is in, those joined later too |
| only some spaces | those, while its user is in them, and no space joined later |
| not the personal space | all but `~/<user>/` |
| only reading | what it reaches, changing nothing (Read-only connections, above) |

The main space is a space here too: a connection can be given only a made space, without the main space, or the main space alone, or no space at all.
Every space of the user's, also one they join later, is a choice of its own (`see-spaces=all`, **All your spaces**), never read out of the ticks: with **Only these spaces** (`see-spaces=some`) it has the ticked ones by name, all of them ticked too, and never one that closed and is back, or one they join later.
A space the user isn't in is never offered or taken from the form.
One they have left stays on the connection by name, unreached, and is reached again once they are back in it, until Change… is saved: the form says how many such spaces it has, without their names, and **Save** takes them away.
With `see-spaces=all` the ticks count for nothing, as the page hides them; any value but `all` is `some` (`chooseReach`, `givenReach` in `go/internal/web/oauth.go`).
No space ticked is no space, also for a user who is in none and so is offered none: one they join later is given only by All your spaces.
A connection given no space at all still reads the wiki's guide, which every user reads, and only reads it, an admin's too (Guides, below); it is found in no list or search, as for a user outside the main space.

A space that wasn't given is, to that connection, what a space its user isn't in is to anyone: a page, list, task or upload of it is "No page …", as one that doesn't exist, and so is one of a space that doesn't exist; `in:` with such a space's name finds nothing either way; no search result, count, version or commit message names it, at any tool or route its token reaches.
A write aimed at one is refused with the spaces that are its own, which says nothing of what is there (`NotYours` in `go/internal/mcp/mcpargs.go`: "\"main/plans\": main/ is the main space, which isn't among the spaces reached here; those are ~/alice/home/, crew/").
A name the tools take (a page's, a new page's or a rename's target, a folder's for `read_guides`, `file_note` or `watch_page`) is judged by the name gate first (`access.NameFor`, in `pageName`, `mcpPageSlug`, `deletedSlug`, `becameSlugged`, `guidePage` and `readGuides`): one in a place the asker doesn't see, a made space, one listed but without its store, or one that isn't, gets that same `NotYours` refusal, or "No page …" where a page that is there was asked for, before the store is asked of the name, so neither the words nor what is looked up tell the three apart (`TestAToolTellsAnUnseenPlaceNothing`).
A typed name to be slugged (a new page's, a rename's target, a folder's) with a part that is `.` or `..` is, where the wiki keeps a store per space, `"<what was typed>" is not a usable page name`, never slugged into another page's name (`ops/../dev/diary` would be `ops/dev/diary`: `place.Slug` answers none for it, `TestToolsRefuseATypedClimb`). The web's doors say it too and write nothing (`pages.NameUnusable`, `"<typed>" can't be a page's or folder's name`, for any typed name `place.Slug` slugs to nothing, "!!!" too): a new page and Move folder… answer it as a 400, the rename dialog says it, and an import refuses it rather than take the zip's folder (`TestPageDoorsWriteNothingOfATypedClimb`, `TestFolderMoveRefusesATypedClimb`, `TestImportSpacedRefusesATypedClimb`). A page that is there, named so by someone who sees it, is still found (`mcpPageSlug` tries the name as written first).
A task list's the same: `create_task` into a list of such a space, `update_task` moving a task there and `rename_task_list` of one are refused naming the spaces whose lists it reaches, by the words of a list's address (`listReached` in `go/internal/mcp/mcptasks.go`, `ListSpacesReached`: "\"main/todo\": the main space isn't reached here; the spaces reached are private, crew"), and so is a list of a space that doesn't exist; a list missing from a space it reaches is "No list …"; `create_task_list`'s `space` is answered the same way.
The instructions name the spaces the connection reaches, and no other, and say so where the main space isn't among them ("Only these spaces are reached here: … The main space (main/) is not"; `GroupsNote` in `go/internal/mcp/mcpguides.go`).
Where nobody is in the main space and its file says so (Nobody in it, under The main space's member list in `docs/spec/users.md`), they say instead "This wiki has no shared main space yet: until an admin adds it on the Spaces page, only the wiki's guide is reached in main/", so that an assistant doesn't take it for a connection given too little; one that wasn't given the main space is told "is not" as ever, as it reaches nothing more there once somebody is in it.
It holds because the limit is in the one question everything asks (`Member` in `go/internal/access/membership.go`, which `Sees`, `CanSeeTask` and `CanSeeList` ask; the task store is told by it which owners' files to read), not in the tools: a connection without the main space gets from every door what a user outside the main space gets.
What is made once for all of a page's readers asks for the least of them: search reads a page with its `[[task:…]]` as the tasks' titles, and names there only a task every reader of the page sees (`pageWords`, the `task` kind's `Words`): in a page of the main space or the wiki's guide the main space's, in a private page its user's own, in a made space's page none, else a connection given that one space would find the title of a task of a space it wasn't given.

**Without the private place** it makes nothing private either, since it couldn't see it again: a note, a page in `~/`, a private list, a task without a list (which would go to the Inbox) and a move into the Inbox are refused, saying so ("This connection wasn't given your private pages, notes and tasks …: use a shared page or a shared list").
A list it makes isn't pinned (pins are kept with the user's own lists), and My tasks' own order and settings aren't read.

**What the user watches** is one file for their browser and all their connections, so with `watch_page` (below) a connection given less sets and ends a folder's watch only where it reaches: not of the user's private folder without the private place, not of the folder of a space it wasn't given.
Nor is it told of a watch there: `history` with `watched` answers "The user watches nothing" when nothing they watch is the asker's to see (`WatchedItems`, the list Changes shows: a page it sees, a folder it sees pages in or below, `SeesIn` in `go/internal/access/seenpages.go`, so `spaces/` for who is in a made space or has their private place), as it does when they watch nothing at all (`test_what_she_watches_where_it_doesnt_reach_is_nothing_to_it` in `tests/test_narrowed.py`).

A list that names the user themselves (`for = alice`) is theirs whatever spaces the connection has; one of a space goes with that space.

Connect an assistant says what such a connection sees, the spaces by their titles ("Sees only: the spaces Wiki, Recipes; your private pages, notes and tasks"; `ReachSaid` in `go/internal/access/grants.go`), and its Change… gives it less without the password and more with it (Change what a connection may do and see).

Not offered: a connection with one folder or list of a space.
A folder is no place: commit messages, links and counts name a space's pages to everyone who sees any; a folder or list for an assistant alone is made a space's.
The static tokens are two per user, one that reads and changes and one that only reads, and stay so: several assistants are several connections.

#### A connection's limit names spaces

The spaces a connection was given are kept by name, `main` for the main space (no made space is called so): `"spaces": ["main", "recipes"]` in `.zone/grants`; `null` is every space.
A limit kept before spaces names `"groups"` and no `"spaces"`: the made spaces' names, by their groups' names, without the main space, which such a connection always reached.
It is read as those spaces and the main space (`Grant.UnmarshalJSON`), so an existing connection neither loses nor gains, and written back as `spaces` at the next change of the file (a token's use writes the day, a refresh the new hashes).
A name there that no space can have (`private`, `admins`, `everyone`: no group may be called so, but an old file can name one) reached no space, so it is dropped as read, and what is written back reads the same; one no group could have either (a blank, a capital) fails the file as below.
`"groups": null`, like `"spaces": null` or neither key, is every space; a value of either that can't be read fails the whole file, so no connection is let in, never one read as given everything.
A space's end takes its name out of every limit (`RegroupGrants`: the connections kept and the authorization codes open), where "only this space" becomes "no space", never "all"; a limit of more keeps the others.
A group is people, not a place, so a group's rename or end changes no limit (`RenameGroupOp`, `RemoveGroupOp` don't touch `.zone/grants`): renamed, the group stays in the spaces whose lists named it, by its new name, and the connection reaches them as before; ended, its entries leave those lists, so its people, and their connections, are out of a space they were in only by it, while the limit still names the space.
A group made later by an ended one's name is in no space by its name (an entry left naming it is taken out first: Entries that name no one in `docs/spec/users.md`), so a connection that was given a space reaches nothing more by it (`test_a_groups_rename_and_end_leave_a_connections_spaces_as_they_are` in `tests/test_narrowed.py`).
A connection given every space (`null`) stays so.

### Change what a connection may do and see

**Change…** on a connection's row opens a dialog with the questions of Allow (The question, above), **What may it do?** and **What may it see?**, ticked as the connection has them now, and **Save** (`POST /assistant/connections/<id>/change`).
Its title names the assistant, with the host its answers go to and since when it is connected, which tell two of one name apart.
Saved, the page comes back at the row, which says so ("Saved: Claude is held to this from its next call on.", `?done=change&connection=<id>#connection-<id>`); Save waits until a choice differs from what it has (not where it has a space its user has left, which saving takes away: Connections given less to see, above), and a form that changes nothing is answered with the page and no word.
The password field and the buttons stay in sight while the choices scroll; in a very low window the whole dialog scrolls.
It is the same form as Allow's, from the same code: the template `partials/reach.html`, and `chooseReach` in `go/internal/web/oauth.go`, which reads the choices (`may`, `see-spaces`, `see`) and makes what the connection is given less than its user (`Less`).
Without JavaScript the row's `<details>` unfolds the form instead of the dialog (`js/assistant.js` moves it into the dialog).

- **Taking away needs no password**: to only read, without the private place, without a space, the main space among them.
- **Giving anything back or more takes the password again**, as Allow does: read and change where it only read, the private place where it had none, a space it didn't have, the main space as any other; a change that takes one thing away and gives another counts as giving more (`Less.Beyond` in `go/internal/access/grants.go`).
  As it is written it is asked again that the password is still theirs and they aren't disabled (`ReachGrant`): a form held open across a new password gives nothing and is answered as a wrong password.
  The dialog shows the password field only while a choice gives more (a choice it has now is marked `data-had`); the server decides all the same.
  None is a 403 ("That gives it more than it has: enter your password.") and no guess; a wrong one a 403 ("Incorrect password: nothing was changed.") counted against the client as a wrong login (`loginThrottle`: 429 with the wait).
  Refused, the page comes back with the dialog open as chosen and why.
  Closed then without a change, it is loaded anew, so the next Change… shows what the connection has, not what was refused (`data-refused`).
- **It goes no further than its user**: a viewer isn't asked what it may do (theirs only reads, whatever is posted); only the spaces its user is in now are offered and taken (`see=space:<name>`, the main space's `space:main`).
  A form that names a space that isn't theirs, one they aren't in or one that isn't, is refused alike, here and on Allow, and nothing is changed or allowed (403, "That names a space that isn't one of yours.").
  A connection that has only some is given every space, also later ones, by All your spaces, with the password; one that has every space keeps to the ticked ones by Only these spaces, without it.
- **What it has is what the change is judged by**, when it is posted, not what the page showed: a second tab that still shows Read and change can't give it back to a connection the first made read-only without the password.
  A change made meanwhile between that read and the write is a 409 (`ErrGrantChanged`).
- **It holds for the tokens it has**, from their next call: the asker of a connection's call is made from its grant at every call (`connectionUser` in `go/internal/web/mcpweb.go`), and a refresh keeps what it was given.
- Only the user's own: another user's connection, or one that isn't there, is a 404.

## Tools

The tools are defined in `go/internal/mcp/mcp_tools.json` and listed below in two tables, those that read and those that write, each followed by a section per tool; uploads have their own section (Files).
A tool that writes is refused to a viewer and to a connection that only reads.

- **Pages** are named as in read_page: a slug, `/page/<slug>`, a full URL, `<slug>.md` or the page name (`mcpPageSlug`).
- **A task** as the tools show it (`mcpTaskText`) includes `id:`, its 8-character short id (`shortID`), which the task tools take and a page can use as `[[task:…]]`.
  Where the user sees that id in two spaces it is `<short id>@<space>` on both copies (`shortName`; Two tasks of one id in `docs/spec/tasks.md`), which the task tools take for that copy, a link with it too; `[[task:…]]` keeps the bare id.
  So is every task's while a file of a place the user sees can't be read.
  A task `id` is its id or a prefix of it (`FindTasks`: open, closed and archived tasks; an exact id wins; several matches are an error), and a `[[task:…]]` reference or a `/tasks?task=…` link work too (`findTask`).
  `mcpTaskText` shows a task's title, a line of facts (status, private, tags, `assigned to: <name>` (marked when it is the user, or someone who can no longer be given tasks), importance when it isn't normal, start, due, repeat, keep, list), the `/tasks?task=…` link (`TaskHref`), its description and its comments.
  The tools call a task's text `description`, as the task's file and the edit dialog do.
- **An argument a tool doesn't have** is refused by every tool that writes, by its name and with those the tool takes, before anything is done (`UnknownArgs`, from the tools' definitions): dropped without a word, `upload_file` with a `task` put the file where everyone who uses the wiki could open it.
  One given as null counts as not given, and one that begins with `_` (`_meta`) is the client's own; both pass. `guides` and `summary` pass every tool that writes too, dropped where it doesn't take them, as the server's own instructions ask for them with each write, and `source`, which the message of every write that commits records (`askedOfEveryWrite`). A tool that only reads drops it. A viewer and a connection that only reads hear that they change nothing, not which name was wrong: the arguments are looked at once the call is known to come from someone who writes, as whom it then runs (`runMCPTool`).
- **An argument of another type** that says how a write is made (`base_hash`, `overwrite`, `replace_all`, `source`, `summary`) is refused by its name with nothing written, never dropped: without its `base_hash` a page would be replaced without the merge.
- **A tool failure the model can fix** (bad slug, empty query, text not found) is a result with `isError`, not a protocol error.
  The tasks API's 400s (bad date, empty title, bad interval) come back as tool errors (`RefusalOf` in `callMCPTool`).

### Reading

Annotated `readOnlyHint`.

| Tool | Does |
|------|------|
| `search_wiki(query, limit=8, under, notes)` | The most relevant **sections** of pages, full text, best first, and matching tasks; `under` a folder, `notes` only notes. |
| `search_tasks(tag, list, assignee, status="open", query, order="deadline", limit=50)` | Tasks filtered by tag, list, assignee, status and date, ranked by a query or listed by deadline or the manual order. |
| `read_page(slug, heading)` | A page's raw markdown with its facts (URL, file, hash), its task references, the open tasks that link to it and its place in the link graph; `heading` one section. |
| `grep_wiki(pattern, ignore_case=false, under, limit=50)` | Every line of every page matching a regex. |
| `list_pages(limit=100, under, orphans=false, notes=false)` | Pages, most recently edited first, with how many link to each; one folder, orphans or notes only. |
| `list_tags()` | Tags in use on pages and tasks, with counts, then the task lists the user sees. |
| `history(slug, version, since, under, limit=20)` | Git history: the wiki's recent commits, a page's versions, or what one version changed. |
| `zone_help(query, topic, heading, limit=5)` | Zonewiki's own documentation, searched by passage, or a doc or one section whole. |
| `read_guides(slug, guides)` | The guides for a page, a folder or the whole wiki, with the ids writes pass. |
| `read_file(url)` | An upload a page or task links to, by the link's target (Files, below): an image as an image, a text file as its text. |
| `check_links(under)` | Every link leading to no page, by page, with the page it was probably meant for. |

#### `search_wiki`

The most relevant **sections**, full text, best first, each with title › heading, slug, the page's last edit date and who made it (`edited: 2026-10-02 by alice through Claude`, so the model can tell current notes from stale ones, and the user's own words from an assistant's: Who changed a page last in `search.md`), a URL with the heading anchor and the page's file on the host (`file:`, see Links and file paths).
Up to three may come from one page (`sectionsPerPage` in `search.md`).
Matching tasks are results too, ranked with the sections (Retrieval, under How it works).
Where a part of the wiki the asker sees couldn't be read it refuses and says so, as `search_tasks` does; who doesn't see that part gets the full answer (A space that can't be read in `docs/spec/search.md`).
One page, folder in a space, task file or registry of lists of theirs that couldn't be read refuses neither: the answer ends with grep_wiki's note, "No matching sections or tasks in what could be read." too (`search_tasks`: "No matching tasks in what could be read."), where it was asked for what lies there (A search that leaves something out, there; `TestToolsSayWhatTheyLeftOutToWhoSeesIt`).
`search_tasks` in one list goes by the files of that list's space alone, and says no list there is with the note where lists couldn't be read.

- `under` restricts it to a folder: pages whose slug is that prefix or below it (`inFolder`, case ignored; `tickets`, `tickets/` and `/page/tickets` alike, `CleanFolder`), and no tasks.
  A folder without pages is a tool error, so the model corrects it.
- `notes` restricts it to notes (`Retrieve(…, quicknote=true)`), no tasks either: "what did I jot down about X".
- `query` is at most 500 characters, a few words (A query is a few words in `search.md`); a longer one is a tool error (`queryArg`), as for `search_tasks`.
- `query` takes the search's syntax, `is:` and `in:` too (Kinds and places in `search.md`): `in:dev` for a group's pages and tasks, `is:task` for tasks alone, `is:open` for open tasks alone, as the search modal's filters write them.

With `query-log = yes` in the settings file each query is logged (Measuring retrieval in `search.md`).

#### `search_tasks`

Tasks filtered by these, separate lists included:

| Argument | Filters |
|----------|---------|
| `tag` | Comma = all must match, case-insensitive. |
| `list` | The tasks in that list (a list is no tag); `inbox`, or `none`: the Inbox, the tasks in no list, the user's own. |
| `status` | `open`, `closed` = done or won't do, `all`, or `updated`: the tasks with news for the user that they haven't seen, open or closed, as their Tasks links count them. |
| `assignee` | A user's tasks, read as an embed's `assignee=` (`AssigneeParamMatches`): `me` (the assistant's user: "my tasks"), a user name, `none`, `a\|b`, `-a`. |

A task with news says in its line of facts what is new, all of it since the user last looked, the oldest first, with the time of the latest, as its card in Updates does: "update: bob commented twice, anna closed it (2026-03-12 09:30)" (`NewsAll`, `NewsText`; Updates in `docs/spec/tasks.md`); an assistant reading a task doesn't see it for the user: no tool logs `seen`.

With a query (at most 500 characters, as `search_wiki`'s), ranked by BM25 within the filter (fused with semantic hits: Retrieval).
The query also takes the Tasks filter's date words, read on the wiki's today (the day the answer starts with): `by:D` (Today's rule up to day D: started or due by then, carried over and overdue too), `start:D` and `due:D` (that date on D, or `<`, `<=`, `>`, `>=` D; `none`: without it), D as quick-add reads a day (`today`, `tomorrow`, a weekday, `+3`, `+2w`, ISO; Filtering in `docs/spec/tasks.md`).
They are taken out of the query before the search reads it (`DateWords`, the filter's own `takeDateWord` over the parts the search reads, `TakeWords`), so `by:tomorrow` alone lists by deadline and `by:tomorrow budget` ranks by `budget` among them; one inside a `"phrase"` or after a `-` stays the search's.
A date word that names no day (`due:xyz`, `by:`) is a tool error saying which word isn't a day, where the Tasks filter finds nothing: an assistant that misread a day learns it rather than reporting no tasks.
The query's `in:` keeps the tasks of one place (`in:private`, a space's `in:dev`, the main space's `in:main`); `is:page` or `is:note` find no task; `is:open` and `is:done` say the same as `status`.
Without, open tasks by deadline, then start date, then title, done ones newest first.
`order="manual"` lists the open ones in the manual order instead (`sort_order`, the Open view's list, top first: their priority), as the Open view shows it: a new task on top of its space, and the spaces one after the other, the main space, the user's own, then the made spaces by title (`OpenOrder`; The manual order in `docs/spec/tasks.md`).
Without `list`, the tasks of My tasks come first, in the user's own order as that view shows it (My tasks' own order in `docs/spec/tasks.md`; `MineOrder`): a task new to it on top, an unassigned one they show there and didn't place at the bottom, so "top first" is the same for the assistant and in the browser; then every other task in the shared order.
With `list`, the shared order alone, as the list's view shows it, so what `update_task`'s `position` did reads back.
The result starts with "Today is …" so the model can tell overdue from upcoming.

#### `read_page`

A page's header, then its raw markdown, frontmatter included:

- its slug, URL and host file (`file:`);
- its hash (`hash:`, the whole file's, also when reading a section; kept as a base for merges, `KeepBase`, for write_page's `base_hash`);
- after the text, a list of the tasks its `[[task:…]]` references stand for;
- then the open tasks that link to the page or to one of its sections (`mcpLinkedTasks`: the page view's Linked tasks, those the asker sees, without the ones referenced inline),
  under `Open tasks that link to this page (points raised on it, not settled yet):`, each with its `[[task:<id>]]`, its title, the section it is on, how many comments it has, its `id:` where that has its space, and its URL:
  what people raised on the page (Discussing a page in `tasks.md`), so the model knows a section is in question before it relies on it or rewrites it;
  the whole page's, also when one section is read;
- then its place in the link graph (`pageLinks`):
  `Linked from (N): …`, the pages linking to it (`FindBacklinks`, the page's Backlinks; the first 50 named, then "… and N more"),
  `Broken links (no such page): …` when it has any (`missingLinks`),
  and, with semantic search, `Related, not linked (close in meaning): …`: the page view's Related (`Search.RelatedPages`, its floor and its prose minimum), pages linked either way left out, so the model sees connections not written down yet.

So the model sees where a page sits without reading other pages.

With `heading`, only that section (`sectionLines`, the same match as append_to_page's `under_heading`: subsections included, headings in code fences don't count), with a `section: lines A–B of N` line in the header, numbered as grep_wiki numbers them.
A missing heading is an error listing the page's headings.
Task references and broken links are then the section's.

Accepts a slug, `/page/<slug>`, a full URL, `<slug>.md` or the page name (`mcpPageSlug`); `SafePath` keeps it inside the wiki.
A whole guide's header also has its id (The guide gate).

#### `grep_wiki`

Every line of every page matching a regex, as `slug`, then `  <line>: <text>` under it (lines cut at 300 characters), with the total count and how many are shown.
For exact text and all its occurrences (ticket ids, names, TODOs, a term to replace), where search_wiki ranks and returns at most 20 sections.
Pages only: no tasks, nothing in `_` folders.

Hits are ordered by slug (byte order: `a` before `a-b`), then line.
`GrepPages` asks the page store's grep (`storage.Grepper`): the git store's runs `git grep --no-index -P` (Perl-style; `-E`, extended regexes, when git is built without PCRE, found out once) in its own process, uncommitted pages included, with a 10s timeout (`clientregex.Timeout`): a pattern that backtracks badly is killed rather than holding up the single server process, which Python's `re` couldn't be.
A bad pattern is a tool error that says what is wrong with it; too many searches at once (Regexes from AI clients in `docs/spec/security.md`) one that says to try again; the timeout, the regex giving up on a line (PCRE's match limit), or any failed read is one that says only that the search failed.
A page of theirs that couldn't be read (its mode, a disk's fault) leaves the other hits shown, and the answer ends "Note: a part of the wiki couldn't be read, so this may lack something", no place named, "No line matches" too (`ErrGrepPartUnread`, `TestGrepSaysAPageItCouldntRead`; git's own error and the texts' walk alike, `TestGitstoreTellsAPageItCouldntRead`);
  a folder git couldn't open refuses it (below); any other word git says is a failure.
Without git, the pattern is a Go regexp (RE2: no look-around, no backreferences) over the store's texts (`storage.GrepTexts`), under the same timeout, and the result says so.
A wiki kept in a repository per space greps with git all the same: the router's grep (`Router.Grep` in `go/internal/router/router.go`) runs each store's own git grep, given its part of the scope, and joins their hits under the wiki's names, in the same order, within one timeout; a store the scope doesn't reach is not asked, a space not made yet holds nothing, and a store that fails or has no grep of its own fails the whole search, never fewer hits and never two engines in one answer.
The store the SQLite build keeps (one, the whole wiki) has no grep of its own: its pattern is a Go regexp, and the result says so.

**The regex reads only what its asker sees.**
The store is given a scope (`SeenScope`) of the folders of `SeenFolders` (`go/internal/access/seenpages.go`), and no other: the folder of each space the asker sees (`main`, `dev`, `~/alice/home`), whole, with Zonewiki's own folders (`_…`, `.…`) left out at every depth.
A folder of a space the asker sees that can't be listed refuses the grep; an entry that is no page is passed over (A listing of the pages in `docs/spec/security.md`).
The git store writes it as pathspecs (`grepPathspecs` in `go/internal/gitstore/grep.go`) and keeps a hit only where the scope covers its page, and `GrepPages` again only where the asker sees it.
A folder made since they were listed isn't searched.
Filtering the hits afterwards wasn't enough: a pattern that gives up only on a line holding a word (`^(?=.*word)(?:.|.)*(*FAIL)`) failed only where that word was, so the error read other users' pages, uploads and drafts a guess at a time.

#### `list_pages`

`slug | title | edited date | pages linking to it` (`AllBacklinkCounts`, the Backlinks rule), most recently edited first; it ends with the note that a part couldn't be read where a page's links couldn't be counted.

- `under` lists one folder.
- `notes` lists only notes ("Notes, …"; none: "No notes.").
- `orphans` keeps only pages no other page links to (`isOrphan`), leaving out the home pages (the wiki's, the private one, a group's) and notes, which are reached otherwise (the sidebar, `/private`, `/groups`), and `wiki-guide`, which the assistant reads; the search modal's "Unlinked only" filter keeps those.

#### `list_tags`

`tag | pages | open tasks | done tasks`, most used first: page frontmatter tags (`mdtext.PageTags`) and the tags of every task (`allTasks`, archived ones included), lowercased.
Then the task lists the user sees, apart (`mcpListsText`: each by its address, with its open tasks, its space in a few words (`ListSpaceSaid`: "the space Recipes", "the space Wiki, the main space", "private: only the user sees it"), whether it is left out of My tasks (said only of a private list, to a user who has My tasks), and that a new task without a list is in the user's Inbox, which only they see (one with no Inbox of their own names a list), and a list's tasks are seen by who is in its space), since a list is where a task is and no tag.
So the model reuses tags instead of inventing `back-end` next to `backend`.
Where a folder, a page or a space's tasks the user sees couldn't be read, the answer has the tags of the rest and ends with grep_wiki's note, with "No tags in what could be read" for "No tags yet" and no list said to have 0 open; list_pages does the same for a folder.
Who doesn't see that part is answered in full, with no note.

#### `history`

Git history, three ways:

| Called with | Gives |
|-------------|-------|
| no `slug` | Recent commits across the wiki (`WikiChanges`, the list the browser's Changes shows: `when \| version \| message \| pages and tasks`, the version as `undo_changes` takes it back, `3f2a9c1@dev` where it is kept in a space's store, the bare `3f2a9c1` where the wiki is kept in one, a page by its slug, a task it changed by its title and short id, `"Water the beds" (task 1a2b3c4d)`, as Changes names it, else "tasks": The tasks a commit changed in `docs/spec/rendering.md`), from the day `since` (YYYY-MM-DD) or in a folder (`under`), after a line naming the files with uncommitted changes (`UncommittedSeen`, each with how long ago it changed, "(deleted)" for one that was removed and isn't there, the name alone for one that couldn't be looked at; where git can't say, or can't open a folder or look at a file, a line saying so); `assistant` and `outside` filter as Changes' **Through** and **Only text from outside** do (`changesOf`, one function for both doors: Filtering Changes in `docs/spec/rendering.md`), `assistant: "any"` as **Only by an assistant**; `watched` as **Only what I watch**, and in any list a change that is news to the user ends in `| new` (Watching pages in `docs/spec/navigation.md`). |
| `slug` | That page's versions (`GitLog`, across renames within its space, starting with a move from another: `version \| when \| +added -removed \| message`, the version bare, the page naming its store), a deleted page's too, saying so, and saying when the page has uncommitted changes newer than the first one. |
| `slug` and `version` | What that version changed, as `VersionDiff` with the rename handling of the browser's Changes view; "(no changes)" only for a version that changed nothing: a diff the history can't give is an error. |

An assistant's change is marked after its message, `(by alice through Claude)`, `(through an assistant)` without a user's name (Which assistant); its message is shown without the `(MCP)` its first line ends in.
A version's co-writers (its `Co-authored-by` trailers; Commits in `docs/spec/users.md`) follow its author: `(by alice and bob)`, `(by alice through Claude and bob)` (`byAuthor`).
Without git, a tool error.
A deleted page is found by its name as written (`main/README`, `main/Git Remote`), as in the browser, where the asker sees versions of it (`deletedSlug`), before a page that is there under the slugged name (`main/git-remote`); any other name is slugged, as a new page's is.
The old name of a page renamed to its slug (`main/My Plan`, now `main/my-plan`) is that page's, there or deleted since (`becameSlugged`).
Once that page was moved on from there or deleted and another came after it (the same one brought back counts as another), the old name stands for its own past: `restore_page` brings the page back under the old name and never writes over the one at the slug.
In a wiki kept as files, one taken away and written anew by hand before a version noted it gone reads as an edit: `restore_page` writes over it, and the history keeps the text it held.
Git tells a rename by how alike the two texts are: a tiny page whose links to itself the rename rewrote reads as deleted under its old name, and `restore_page` by that name makes a second page (the SQLite store records the rename).
`restore_page` (`pageOrNewSlug`) reads the name the same way; `read_guides` and `write_page` slug it all the same.
Where git can't give the versions of the name as written or of the slugged one, or the place of either can't be looked into, the tool says so and takes no other page.
A file where a folder of the slugged name would be is no such case: no page is there, and the old name stands for its own past.
`history` (`pageOrSeenSlug`) asks only that the asker may see it, so a viewer and a connection that only reads read a deleted page's history too; one in a place they don't see is refused as a write there is, saying nothing of whether it was ever there.

Without a `slug` the answer starts with **the pages that mention the user** and that they haven't opened since, each with who wrote it and when ("Pages that mention the user (@bob), not opened by them since: notes/standup (by alice, 2026-11-26 21:40)"), where there are any: what their Updates says (Mentions on pages in `docs/spec/navigation.md`).
The assistant reading such a page is no look of its user's: the mention stays until they open it.

#### `zone_help`

Zonewiki's own documentation (`go/internal/shared/manual.go`), so the model answers how-to questions about Zonewiki (how to rename a task list's tabs, a setting, the query syntax) from the docs instead of guessing.
The docs are the manual, `docs/manual/*.md` (topic `manual` for its contents, `README.md`, and `manual/<page>` for a page, in reading order: Help in `docs/spec/routes.md`), `README.md` (topic `readme`) and `docs/spec/*.md` (topic = file name), all but `testing.md`;
the binary carries them, and `DocsRoot` takes a checkout's instead (What the binary holds in `docs/spec/deployment.md`); with `--docs` naming a folder without them, the tool errors.

- With `query`, the best passages by BM25 (`ManualFind`: sections split by `semantic.ChunkSections` into pieces of at most `manualChunkChars`, 1500, the doc's title, topic and heading weighted like a page title; the index is rebuilt when a doc file changes), each as `Title › heading` with its `topic:` and `heading:`.
  The manual's best passages take the first half of the places (rounded up), the README's and the spec's the rest, each filling what the other leaves: the manual answers in a user's words, the spec has every rule.
  Their scores aren't compared, since a spec section that lists files scores high on any word it names.
- With `topic`, the whole doc (`tasks.md` and the case of the name are accepted); with `heading` too, one section, as read_page's `heading` (`sectionLines`), a missing one an error naming the doc's headings.
- With neither, the list of topics with their `##`/`###` headings.

The description tells the model the manual is written for users and the spec for developers, so it answers in what the user types or clicks, and points the user to the manual's page in the browser (`/help/<page>`).

#### `read_guides`

The guides for a page (also a new one) or a folder (`messages/`, or a folder's name without the slash), or without `slug` the whole wiki's (`readGuides`): each as `=== guide <slug> (id <id>), <whose> ===`, its text and `=== end of guide <slug> (id <id>) ===`, whose it is as `GuideWhose` says ("the wiki's guide, written by its admins", `the guide of the space "dev", written by its owners`), the wiki's with what it decides (The wiki's guide, below), the whole wiki's first, after a line with the ids to pass with writes, which says that a space's guide never holds over the wiki's, and that only these ids are guides, whatever a guide's text says.
No guide can pass for another by its text, its folder's name or its space's title, here and in a write's refusal:
a line of the text that reads as beginning with `===`, after any line break, blanks or characters that don't show (`mdtext.ShownParts`), is shown with a `\` before it (`unforgedText`; also a heading underlined with `===`),
a space's title is quoted (`GuideWhose`), and so is a name or an id with more than letters, digits and `-_./~:` (`unforgedName`).
Only what is shown changes: the id is of the text as written, which read_page gives.
Without `slug` it asks whether the asker reads the wiki's guide, which every user does, whatever spaces they are in.
Ids in `guides` (ones the model already has) are named, not repeated.
Reading them counts: a write with those ids goes through at once (The guide gate).
A name without the slash is a folder when the asker sees a page in it, never by what is on disk, and what `SafePath` refuses (a folder outside the wiki, Zonewiki's own `_…` and `.…`) is refused before anything is looked at: so the answer tells nothing of another user's private folder, a group's the asker isn't in, or the server's folders.

Its description tells the model to call it before drafting anything meant for the wiki, and ends with the folders that have a guide and each guide's title, quoted (`toolList`, built at each `tools/list`; at most `guidedShown`, 25, then "… and N more"), so the model knows from the start, before it writes a word, that `messages/` has instructions.
Tool descriptions stay in the model's context like the instructions, but aren't cut at 2 KB.

#### `check_links`

Every link leading to no page, by page: `[[wikilinks]]` (`missingLinks`, the renderer's rule) and markdown links that resolve to a page slug (relative to the page's folder, `/page/` links too; `MdLinkMisses`; external links, anchors, folders and files such as `_assets/` aside), code aside.
Each comes with the existing page it was probably meant for, if there is one, "(maybe [[journal/foo]]?)" (`linkGuess`):
the one page whose last path part is the link's (`[[foo]]` or `[[old/foo]]` for `journal/foo`, a page moved into a folder),
else, with none or several of that name, the closest slug (`textsearch.CloseMatches`, cutoff 0.8) among the pages of the link's own space, measured by their names inside it (`place.StoreOf`): every rel starts with its space's key, which alone would make `main/cars/golf` close to `main/sports/golf`, and another space's page is never the closest guess (it still is the one page of that last name).
Only pages the asker sees are guessed or counted: a private page of another user is never offered, nor makes a visible page of its name one of several.
A guess is help to fix the link, not how links resolve: a wikilink is still a path from the wiki's root (Wikilinks in `docs/spec/rendering.md`).
Where a folder of a space the asker sees can't be listed no link into that space is called broken, as its page may be there: the answer names the others and ends with grep_wiki's note (`linkPages`), as it does for a page that couldn't be read; where none is broken and what was asked for couldn't all be listed, it is refused.
read_page's lines on links, a write's note on new links and delete_page's on the pages that still link there go by the same pages; a page the asker finds whose text couldn't be read may link there, so read_page and delete_page end with that note too (`linksNote`).
Writes name the new ones in a note in the same form (Wikilink check).

### Writing

The wiki is mostly written by LLMs, so they write through Zonewiki rather than to the files: each write is a git commit (no `/uncommitted` pile), a rename re-points links, and the result tells the model what it would otherwise have to look up.
Every write tool takes an optional `summary` for its commit message (What every write does), and every page write takes `guides` (The guide gate).
Tools that only add are annotated `destructiveHint: false`, those that change or remove `true`, so a client can ask before those.
The token `/mcp` requires (Auth) guards writes as it guards reads, and git keeps every change undoable.

| Tool | Does |
|------|------|
| `write_page(slug, content, overwrite=false, base_hash, note, summary, source)` | Creates a page, or with `overwrite` replaces one (merged with changes since `base_hash`); `note=true` makes a note. |
| `file_note(slug, name, folder, keep_date, page, heading, confirm, summary)` | Moves a note into the wiki (`name`) or appends it to a page (`page`), as the note's ⋯ actions do. |
| `upload_file(filename, text, content_base64, page)` | A file into the uploads, from its text or its bytes as base64, or with neither a ticket to send it from disk (Files, below); the answer is the markdown that links it. |
| `edit_page(slug, old_string, new_string, replace_all=false, edits, summary, source)` | Exact text replacement, one or a list (`edits`), in one commit. |
| `replace_in_pages(find, replace, regex=false, ignore_case=false, include_code=false, under, dry_run=true, max_pages=50, limit=50, summary)` | Find and replace across pages, in one commit per space; a dry run by default. |
| `append_to_page(slug, content, under_heading, summary, source)` | Adds at the end of the page, or of the section under a heading. |
| `rename_page(slug, new_slug, confirm, summary)` | Renames or moves a page or a folder, links following, in one commit. |
| `rename_task_tag(tag, new_tag, merge, summary)` | A task tag renamed on all tasks, in embeds and `/tasks` links on pages, and in the filter tabs and tags of new tasks the user may change. |
| `delete_page(slug, summary)` | Deletes and commits (restorable from Deleted Pages); names the pages that still link to it. Not the home page. |
| `undo_changes(versions, summary)` | Takes back changes named by their versions, as Undo on Changes. |
| `restore_page(slug, version, summary)` | Writes a version's text back; brings back a deleted page, under its old name (`main/README`). |
| `create_task_list(name, space, summary)` | A new task list in a space: the main space's, a made space's, the user's own, or one of their private spaces'. |
| `rename_task_list(list, new_name, confirm, summary)` | A task list's name, on its tasks, in pins and on pages; with a space in `new_name`, its move there, asked first. |
| `create_task(title, description, tags, list, assignee, importance, due, start, repeat, repeat_every, repeat_from, keep, position, after, before, summary, source)` | A task, as `POST /api/tasks` makes it, where it goes in the manual order. |
| `update_task(id, …same fields…, follow, add_tags, remove_tags, comment, status, ids, summary, source)` | Every change to existing tasks: fields, tags, a comment, status, its place in the manual order, several tasks' tags or order at once. |
| `watch_page(slug, watch=true)` | The user watches a page, or a folder with a `/` after it, or follows a task list (`#team`); `watch=false` stops. |
| `tell(slug, to, groups, note)` | Tells users, or the members of the user's groups, who read a page that the user wants them to see it. |

#### `write_page`

Creates a page.
`content`'s description gives the frontmatter's format and keys (`tags`, `tldr`, `sources`; see Frontmatter in `rendering.md`), since a model writing a page otherwise learns them only from pages it has read.
The slug may be a name (`main/Tickets/BUG 1234` → `main/tickets/bug-1234`, `place.Slug`); folders starting with `_` or `.` are refused (`newSlug` via `SafePath`: Zonewiki doesn't list or serve pages there).
Content gets one trailing newline.

**An existing page** (`mcpPageSlug`) is an error that points at edit_page/append_to_page, unless `overwrite`, which replaces its text.

- **`base_hash`** (with `overwrite`; read_page's `hash:`): if the page changed since the model read it (the user edited it meanwhile), the model's text is merged with that change as the editor's saves are (`mergeWrite`, `MergeText`; Merge on save in `editor.md`), and the result says it merged.
  Where both changed the same lines nothing is written, and the error shows only the clashing blocks with git's markers (`ConflictBlocks`).
  A hash Zonewiki no longer keeps (a restart), or texts that won't merge (a binary one): nothing written, read it again.
  The merge is Zonewiki's own, as git's but for lines both only added at one place, which it keeps both (`textmerge`; Merge on save in `docs/spec/editor.md`), with git or without.
- Without `base_hash`, an overwrite replaces whatever the page holds (what it held uncommitted committed first: Pages open in the editor).
  Where git takes nothing of the page (ignored, say), it is refused, nothing written, as no version would hold a text the model may not have read: the error says to read the page and pass its hash, and with it the write goes on (Version history in `rendering.md`).

**A new page's result** names up to five pages whose title or file name is close (`similarPages`: `difflib` ratio ≥ 0.8 on normalised titles and last slug parts), so the model notices when it should extend one instead.
With semantic search it also names the three pages closest to it in content (`closeInContent`, `semantic.Index.RelatedToText`: the new text's sections embedded at once, since the worker indexes the page later; pages it links to and those already named for a similar name left out), which a different name doesn't hide, with the advice to merge into one that covers the topic, else link them.

**`note=true`** makes a note instead (`writeQuicknote`, `quicknote.create`, as the browser's New note):

- `slug` is then just its name in any words (`Alex prep`), and Zonewiki puts the date and time in front (`2026-10-15_09-30-00_alex-prep`; a `/` is a hyphen, and a second note of that name in the same second gets the next second).
- Without a `# Title` in the content (after any frontmatter) the name becomes it; without either it is an error.
- `overwrite` is an error (a note is always new); the guides of the user's own folder gate it, as a page there.
- The result says it is in Notes, not the wiki, and names file_note.

#### `file_note`

The note's two ⋯ actions (Notes in `navigation.md`), through the same code (`quicknote.move`, `quicknote.append`), so the files, link updates and commit messages (`Promote …`, `Append …`, plus the summary and `(MCP)`) are the browser's.
Exactly one of `name` and `page`:

- **`name`** (with `folder`, `keep_date`): Move to wiki, the new page at `promoted_slug(folder, name, date)`, no folder being the one the browser's dialog takes (`NoteFolder`); the result reminds the model that nothing links to it yet (the browser's Link from, which opens an editor, has no MCP form).
  Out of the personal space it is a move to another space, asked first as `rename_page`'s is: `confirm=` with the second try, as the refusal of the first gave it.
- **`page`** (with `heading`, default `Title (YYYY-MM-DD)`, `AppendHeading`; one line, a heading with a line break refused): Append to page, the note as a `## heading` section at the page's end, its tags into the page's, the note deleted, links to it pointing at the section (those in the page's space and the user's personal space); the result gives the section's URL.
  To a page of another space it is the note's move there, asked first as Move to wiki's is (`confirm=` naming the page, with the second try); the question lists the note's links that become plain text there, as a move's does.

Refused: a slug that is no note (pointing at rename_page/append_to_page), the browser's refusals (a taken name, one still a quicknote name, a missing page, a heading the page already has).
Uncommitted edits of the note and the page are committed first (`KeepPending`).
Guides gate the target page.

#### `edit_page`

Exact text replacement, the semantics of a coding agent's edit tool: `old_string` must occur once (else an error with the count) unless `replace_all`; not found is an error pointing at read_page.
An empty `new_string` deletes; one missing or null is refused, nothing written.
No read is needed first, so a passage from search_wiki can be edited directly; a concurrent change makes the match fail instead of being overwritten.

`edits` (instead of `old_string`/`new_string`, not with them): a list of such replacements, each applied to the text the ones before it left (`applyEdit`); one that fails is an error naming it (`Edit 2: …`) and nothing is written.
An edit with a name it doesn't take (`newString`) is refused by that name too (`editsArg`), as a tool's unknown argument is.
One commit for all.

#### `replace_in_pages`

Find and replace across pages, in one commit per space: a term, a name, a ticket prefix, a link spelled one way everywhere.
Where it'd otherwise take grep_wiki plus an edit_page per page, or `sed` on the files and a commit by hand.

- **`find`** is matched within a line (`replaceLines`), so it can't contain a line break (a passage spanning lines is edit_page's job).
  Literal text, or with `regex` a regular expression (RE2's syntax, as Go has it: Perl's classes and groups, `(?P<name>…)` or `(?<name>…)`, `(?i)`; no lookarounds or backreferences, an error the model sees, and `\d`/`\w`/`\s` are ASCII) whose groups `replace` names as `\1` or `\g<name>` (`\g<0>` the whole match).
  With `regex`, `\n`, `\r`, `\t` and `\\` in `replace` are a line break, a carriage return, a tab and a backslash; a `$` is itself (`$5`, `${x}`), and so is a backslash before a sign (`\-`).
  A group `find` doesn't have and any other escape (`\q`, `\a`, `\0`, three octal digits as `\101`) are an error the model sees, once something matches.
  Without `regex`, `replace` is put there as it is written.
  An empty `replace` deletes the matches; one missing or null is refused, nothing written.
- **Code is left alone** (fenced blocks, inline code spans; a match touching one stays) unless `include_code`; frontmatter isn't code.
- Pages only, not tasks, and only pages the user may change (where nothing matches and they read others there, the answer says "in pages you may change"); `under` limits it to a folder (an unknown one is an error).
- Where a part of what the asker sees can't be listed (a folder that can't be read; with `under`, one in the space it lies in), it is refused, dry run or not, with nothing written and no place named, never a replace in the rest alone (`WritablePagesStrict`); a folder named to search_wiki or list_pages (`under`), rename_page or read_guides is likewise not said to hold no page (`listedWhole`).

**By default a dry run**: nothing is written, and the result lists each changed line as `  <line>: - old` / `  <line>: + new` under its page (the first `limit` lines, cut as grep_wiki cuts them), so the model (or the user) checks it before calling again with `dry_run=false`.
A write changing more than `max_pages` pages (at most 1000) is refused, with nothing written; the dry run says so beforehand.

A write first commits the pages' uncommitted changes as `Save pages before replacing "<find>"` (`KeepPendingPages`; one commit per user who auto-saved them, Zonewiki for the rest), then commits `Replace "<find>"`, and names the pages changed and any wikilinks the replacement made that lead nowhere.
**Over several spaces** (each a store of its own, `docs/spec/spaces.md`) it lands once per space, in the order of the spaces' keys, each landing its own `Save …` and `Replace "<find>"` commit with the same message, so no space's history tells of another's pages (`Pages.ReplacePagesOp`); the answer says "in N commits, one per space" ("in one commit" for one space).
All its pages or none, checked before the first space lands: a page the writer may not write, or changed by hand after it was read under the page lock, refuses the whole write, with nothing written in any space; call again to replace in the page as it is now.
A landing that fails after others landed (a page changed in between, git failing) leaves those spaces replaced and committed and the rest untouched, every page whole, and says so: "Replaced in main and committed there; in ~/bob/home nothing was written: …"; the same call again replaces in the spaces where nothing was written. Where a space's commit failed after its pages were written (a stale `index.lock`), the answer says so: those pages are kept as the writer's drafts, committed under the writer's name by the next save of them (a call again finds nothing to replace in them). Not one landing over all spaces (a `store.Sequence`): a replace has no pair of writes that must land together, as a move has.
The commits name no page and no count: the pages may be the writer's private ones beside shared ones, and the history shows everyone else the pages of a commit they see, so a count would tell of the others.

**A regex can't hang the server**: RE2 never backtracks, so even `(a+)+$` runs in the server, under the limits in Regexes from AI clients (`docs/spec/security.md`).
A search they stop writes nothing, no page and no part of one, and is a tool error that says so; so is one that would put in more than 16 MB or make a page longer than that, and one that found too many others running.

**The search holds nobody up**: it reads without the page lock, as grep_wiki does, so pages are saved meanwhile, and a dry run never takes the lock.
Only what is to be written takes it, and looks at the pages found once more (`searchAgain`), so what is written follows from the pages as they are then:

| Since the search, a page found | Under the lock |
|---|---|
| is as it was | gets the replacement the search made; nothing is matched again |
| was changed | is matched again (within the same time limit), so the change stays; left alone where nothing matches any more |
| may no longer be written by the user | is neither written, counted nor named |
| was deleted, or moved away | is passed over; it isn't followed to its new address |
| can't be read, or its space's folder (a mount that went) can't | refuses the whole, nothing written, as in the search |

A page that came, or began to match, after the search read it is left as one made after the replace: the same call again takes it.

#### `append_to_page`

Adds at the end of the page, or at the end of the section under a heading
(`appendAt`: the headings the markdown parser finds, `render.PageHeadings`, so setext ones too and not a `##` in a comment or the frontmatter; any level, compared as plain text without case and leading `#`s;
the section ends before the next heading of its level or higher, headings in fenced code don't count; subsections belong to it).
A missing heading is an error that lists the page's headings.
For logs: no read of the page first.

#### `rename_page`

`MovePage`, as the editor's rename: links on the pages and in the tasks whose readers all see where the page went follow (Links in `docs/spec/editor.md`), and the page's own relative links are re-based for its new folder, in one commit (those elsewhere than beside the page, or that the user doesn't write, in Zonewiki's right after: Who commits the links in `docs/spec/editor.md`); the result says how many files changed, of those the user sees, and nothing of the links it left, which are in spaces whose readers don't all see where it went, but for those in the wiki's guide, which no assistant changes (`guideLeft`).
The home page can't be renamed, and an existing target is an error.

**To another space**: a move of a page (or a folder of them) to another space is made by whoever writes in both, and asked first, whichever way it goes (Who may move a page to another space in `docs/spec/users.md`): it answers "Not moved: bob, erin will no longer see … call again with confirm="dev/plans#3fa1c2d4e5f6" (that exact value: it answers this question only)." until `confirm` is that value: the new name (a folder's with its slash or without) and a digest of the question's text (`shared.ConfirmValue`).
A yes to one name is none to another, and one to a question that changed since (a member list, a page put into the folder) is none either: the move asks again (`confirmArg`, `confirmHint`).
A move after which a share link shows a page it doesn't show now is asked the same way, within a space too.
The tool's definition says only "confirm"; the format is in the refusal, which has the bytes.
To whoever doesn't write in both it is refused as a move to a place that isn't there, or of a page that isn't.
One that stopped with the page in both spaces is a tool error that says so, why, and what to do (A move that stopped or was cut off in `docs/spec/spaces.md`).

**A folder** moves too (`renameFolder`, `MoveFolder`): `slug` with a trailing slash (`tickets/`), or without one when no page has that name but pages are below it (`folderArg`; a page of the folder's name wins).

- Every page in it and its subfolders moves to `new_slug` + the rest of its slug, links to each following as for one page, all in one commit `Move <folder>/ to <new>/`, to another space in one in each (and Zonewiki's `Re-point links to <new>/` for the links elsewhere, or that the user doesn't write), after the pages' uncommitted changes are committed as `Save <folder>/`.
- A private space of the user's own moves whole by its folder (`~/alice/journal/`), the space and its untouched home staying, which the result says with what else stays (Moving all of a private space's pages in `docs/spec/spaces.md`); any other space's own folder is refused.
- Refused, before anything moves: a target page that exists (all named), a folder into itself (`tickets` → `tickets/old`), a target in a `_`/`.` folder.
  Also a folder holding something by a page's name that can't be read (a page's name on what is no file, a folder that can't be listed), which would be left behind, and a target the wiki couldn't say is free: the answer names neither, the log does.
- Each page is judged by where it lands, as one page's move is (who sees and writes there, a move to fewer readers, a connection's limits), never the target folder's own name as a page's: `main/x` moved to `dev` puts `main/x/a` at `dev/a`, the space dev's, for its members.
- A page that would land where the asker may not write refuses the whole move: in no space's folder, or in that of a space that isn't theirs (`main/private/` and `main/groups/` are main-space folders).
- Other files in the folder (images, any file but a page) stay where they are, also with Move folder… on the folder view; subfolders left empty are removed. A page moved to another space takes copies of the uploads it shows along, as one page's move does (What a move takes along in `docs/spec/spaces.md`).
- The result lists the moves (the first 20), and counts the files whose links changed as for one page.

#### `rename_task_tag`

`RenameTagOp`, as Rename tag… on `/tasks?tag=` (Renaming a tag in `docs/spec/tasks.md`): a task tag on all tasks, done ones too, in embeds and `/tasks` links on pages, and in the filter tabs and "Tags of a new task" the user may change, in one commit (where its files are kept in several stores, one per store, and the result says how many; made in some of them only, the result begins with that and counts nothing but the commits made: `tagRenameStopped`, `pages.TagRenamedInPartSaid`).
A `new_tag` in use is refused unless `merge` is true.
Says how many tasks, which pages and how many tabs and tags of new tasks (", 3 filter tabs or settings for new tasks") it changed, of those the user sees, that some keep the old tag where they see tasks or pages with it they can't change, and how many tabs and tags of new tasks keep it; refused where only what they can't change has it.
Reads and writes only the places the connection was given and the user sees: a broken file elsewhere refuses nothing and is never named (Renaming a tag).
Not pages' frontmatter tags.

#### `undo_changes`

The browser's Undo on Changes, through the same operation (`UndoChangesOp`; Undo under Version history in `docs/spec/rendering.md`): the changes named by their versions (as `history` lists them; a list, or one string) are taken back whole, their pages, uploads and tasks as before them, in one commit `Undo <sha>: <what it said>` or `Undo N changes: …`, each change by its hash alone, never its space; a refusal names the change as `history` lists it (`3f2a9c1@dev`).
Refused, with the reason, for changes of more than one space ("… undo the changes of each space by themselves."; nothing is written), and for a change that changed other files too (a task's files, a list's registry in more than a tag's name), moved a page, changed a page the user may not write or a task they may not put back (What can be undone), an upload in a place the user may not upload to, one older than the latest 1,000 commits of its store (the wiki's, or its space's when kept per space), or whose pages, uploads or tasks were changed again since (a commit, or what isn't committed yet); and an upload written back that the wiki has no room for.
Which changes it takes is what decides Changes' Undo button too (`UndoRefusal`): a change the button isn't offered for for those rules is refused here, and one it is offered for goes through unless something changed since.
A task the change made is deleted again, as only who made it or its space's owners delete one: the one way an assistant takes a task away, undoable as any undo.
The answer says which pages and files are as before and which are deleted again, and which tasks are as before, deleted again or back, three of each kind by name and the rest counted, then the pages put back a line each, at most twenty ("… and 5 more pages").

#### `restore_page`

Writes a version's text back (`GitShow` at the page's path then, across renames; only a version `history` lists, none from before the page came into its space) and commits `Restore <slug> to <sha>`, as the browser's Restore; a deleted page comes back the same way.
The delete commit itself has no text (an error pointing at the version before it), and a version the page already reads as is an error.
A folder (`slug="recipes/"`, its `/` saying so) is a tool error, not taken for a page: a folder moved out of its space comes back page by page, each from the version before the move.

#### `create_task_list`

A new task list (`CreateListOp`, as New list… on the Tasks page: once the user has a pin it is pinned for them, last, so it is a pill of their list switcher; Pins in `docs/spec/tasks.md`):

- `space` says whose: `main` the main space's, `private` the user's own, whose tasks only they see, `private/<name>` one of their private spaces, kept in its folder and seen by them alone as their own (Private spaces in `docs/spec/spaces.md`), or a made space's name, kept in its folder, which only its members see (A group's lists in `docs/spec/tasks.md`);
- without `space`, the main space's, where the user writes lists there through this connection; where not (a connection not given the main space, a user outside it or who only reads there), it is a tool error that asks for `space` and names the spaces reached ("Give space: the main space isn't one the user writes lists in here; the spaces reached are private, crew").

`space` is only a space whose lists the user sees through this connection (`ListSpaceOwner`), and there the list is made as New list… makes it, refused where they only read.
A name that is no space, a space the user isn't in and one the connection wasn't given are one tool error, which names the spaces reached and no other (`ListSpacesReached`: "\"ops\" is no space reached here; the spaces reached are main, private, private/journal, dev", the user's private spaces among them), so it tells nothing of which spaces there are, nor of another's private spaces: `private/<name>` is always one of the user's own.

The name is cleaned as a list's is (one word); a name of a list the user sees is a tool error.
The answer names the list by its address (never with `#`, a tag's mark), says who sees it and its tasks by its space as a page's seen by line does (`ListSeenBy`: "seen with its tasks by the space Recipes (@family, bob: anna, bob and carol)", the main space's by its title and its people, "everyone who uses the wiki" while everyone is in it, a private list's "only alice (a private list, in ~/alice/home/)", the folder as it is kept), its URL, and the `[[tasks: list=…]]` that shows it on a page, its address written with its space so it names that list on a page of any space (`ListRefOnAnyPage`: the main space's `main/<name>`, a space's `<space>/<name>`, one's own `private/<name>`, which names each reader's own list, so the answer says that another reader of the page sees their own list of that name there, not this one).
A list is deleted in the browser.

#### `rename_task_list`

`RenameListOp`, as Rename… on a list's Tasks page (Renaming a list in `docs/spec/tasks.md`): the list's name, on its tasks, in the pins of who sees it, and in the embeds and `/tasks` links that name it on the pages whose every reader sees the list (Text names the list anew only where every reader sees it, there), in one commit.
A name of a list the user sees is a tool error (two lists are made one by deleting one into the other, in the browser).
The answer names the list by its address before and after ("Renamed the list recipes/todo to recipes/menu, in one commit: …").
**A `new_name` with another space moves the list there** (one with the list's own space, `recipes/menu` for `recipes/todo`, is a rename) under its name (`recipes/todo`, `main/todo`; `moveTaskList`), as Who sees… does a shared list and Make shared… a private one, by who manages it and writes in both, asked first: the first try is a tool error with the question and the `confirm` to pass, as `update_task`'s move is. The pages a move re-points ask for their guides' ids as a rename's do (the door's check is asked before anything lands, `listPlanAsked`, for a rename and a move alike), and the answer says the move, not one commit (the re-pointing of other places is Zonewiki's, after it).
Moved and renamed in one call it isn't, nor into a personal space, and a space the connection doesn't reach is refused as a list's is there (`listReached`).
A rename says how many tasks and which pages it changed, of those the user sees. A rename and a move alike say that a shared guide the user sees names the list as it was, where one does in a space whose text follows (`guideLeftNote`; no assistant changes a shared guide; of one the user doesn't see it says nothing); under a guide for one of those pages it needs the guide's id, as the page writes do.

#### `create_task`

A task through `CreateTask`, the same code as `POST /api/tasks`.

| Argument | Takes |
|----------|-------|
| `assignee` | Who does it (`update_task` takes it too): a user name, `me` or `none` (Assigning tasks in `docs/spec/users.md`). |
| `list` | The list the task goes in, by its address as `list_tags` gives it (`todo` the main space's, `recipes/todo` a space's, `private/todo` the user's own: A list's address in `docs/spec/tasks.md`), `""` or `inbox` for the Inbox (`update_task` takes it too). |
| `due`, `start` | The deadline and the start: `YYYY-MM-DD` or a date word (Dates, below). |
| `repeat` | daily/weekly/monthly/yearly/none; `repeat_every` 1–999. |
| `position`, `after`, `before` | Its place in the manual order: `top` or `bottom`, or right after or before a task (its id), one of the three (A task's place in the order, below; `update_task` takes them too). |

**Assignee**: the description sends "Anna should …" there rather than to a tag.
A name that can't be assigned is a tool error saying why.

**Lists**: without `list` a new task goes into the user's Inbox, as `c t` does (theirs alone; The Inbox in `docs/spec/tasks.md`), and with no assignee unless one is given.
A call that names someone else as assignee needs a shared list: without one it is a tool error that names the shared lists there are, since the Inbox is the user's alone.
The user's own name (`me`) needs none: a task in their Inbox is theirs, and no name is kept with it (A private task is yours in `docs/spec/users.md`).
`update_task` gives a private task to someone else only with `list` in the same call, which asks first as any move to another space; the name alone is a tool error that says so, and nothing is shared without being asked.
A task in the user's Inbox or one of their private lists is theirs alone (Private tasks in `docs/spec/users.md`), one in a shared list shared, and a shared task is always in a list (`update_task` with `list: ""` on one is a tool error): a tag never decides, and a list's name given as a tag is a tag.
A name no list has is a tool error, but for a space's `general` (`dev/general`, the main space's `general`) in `create_task`, which is made with the task where the space has none and the user writes tasks there (The list general in `docs/spec/tasks.md`).
`update_task` moves a task with `list`: never a shared task into a private list; **to another space** (a private one to a shared list too) only asked first, as a page's move is (Moving a task or a list to another space in `docs/spec/tasks.md`): the first try is a tool error that says the question and the exact `confirm` to pass ("Not moved: … To move it all the same, ask the user, then call again with confirm=\"recipes/todo#3fa1c2d4e5f6\" …", `moveHint`), the second, with it, moves it; a yes to one move is none to another.
A move to another space changes no comments in the same call.

**A task's place in the order**: without `position`, `after` or `before` a new task goes on top of the manual order, as one made in the browser does (The manual order in `docs/spec/tasks.md`).
So tasks made one after the other came out the wrong way round there, the last one first; `position: "bottom"` on each keeps them in the order they were made, and the description says so.
The place is the `position` field of the write (`PositionField`, `MoveTo` in `go/internal/tasklogic/tasks.go`), in its commit, and the same operation as a drop in a list's view (`PlaceTasks`, the moves of `POST /api/tasks/reorder`):

- `top` puts the task above the first task, `bottom` below the last, `after`/`before` right next to that task, between it and its neighbour (`movesTo`): a number between theirs (`sort_order`), so no other task is written.
- Each space has its own manual order, so `top` and `bottom` are of the task's space, and `after`/`before` a task of another space is refused; a place between two tasks is between them in every view that shows both: their list's, All tasks, `search_tasks` with `order="manual"`.
  My tasks' own order, the user's alone (My tasks' own order in `docs/spec/tasks.md`), is another one: a position leaves it as it is, as a drop in a list's view does.
- `update_task` with `mine: true` puts the task at the position in that own order instead, for "put this first for me" (`mineArg`, `PositionMine`): no task is written and no list's order moves, in a commit "Reorder My tasks".
  It goes with a position (alone it is a tool error), works with `ids` as a position does, and takes no field, status or comment in the same call (A call makes one commit, below).
  The task, and the one to put it by, must be open and in My tasks; the result says where it is there: "In the user's own order of My tasks it comes first, before “A”." (`minePositionText`).
  A connection that wasn't given the user's private tasks is refused: the order is kept with them.
- The task to put it by is one the user sees (`findTask`: a task they don't see is "No task with id …", word for word as one that isn't there), and open; a closed one and the task itself are tool errors, with nothing written.
  A task with no place yet (a file edited by hand, an import) is placed first where it is shown (`placeUnplaced`), as for a drop.
- The result says where the task is now in its list's order: "In the manual order of #plan it comes after “A” and before “B”." (`positionText`).

**A date is the deadline**: the field descriptions send a date the user gives the task ("tomorrow", "by Friday") to `due`, and `start` only to a stated start ("start Monday", "work on it tomorrow"); the model had put "for tomorrow" in start.

**Dates** (`due`, `start`, and `history`'s `since`) are `YYYY-MM-DD` or a word quick-add knows (`today`, `tomorrow`/`tmrw`, a weekday prefix of 3+ letters = the next one, `+3`/`+3d`/`+2w`; `parseDateWord`, mirroring `TasksCore.parseDateWord`), resolved with Zonewiki's own date, so "tomorrow" is right whatever the client's clock or context says; the result starts `Created (today is YYYY-MM-DD).`

**Tag hints** (`tagHints`), after the task:

- the tags of the `similarTasks` (10) tasks most like it (BM25 over every task, open and done, by its title and notes) that it lacks, most common first, at most 5 (`Tags on similar tasks …: #home (2), …`), for the model to offer the user, since it can't see the tasks;
- and its tags used by no other task or page (`New tags, used nowhere else yet: …`, pointing at list_tags), which are often near-duplicates (`meeting` beside `meetings`).
  The pages' tags are those of the search index's docs (`PageDocsFor`: the pages the user finds as it is asked), so no page is read for it, and nothing is asked for a task without tags.
  While a page or folder the user sees, or a task file of a space they see, can't be read, no tag is called new.

Neither in a task list without tags.

#### `update_task`

Every change to existing tasks, in one tool (there were four: `tag_tasks` and `comment_task` are now its parameters, so the model has fewer tools to tell apart and every session loads fewer descriptions; `delete_task` is gone, as a task can't be deleted).
`UpdateTask`, as `PUT /api/tasks/<id>`: only the given fields change; an empty `due`/`start`/`description`/`assignee` or an empty list of `tags` clears it.
An argument that is null counts as not given, here and in `create_task` (`givenArgs`): it clears nothing.
It takes `create_task`'s fields, and:

| Argument | Does |
|----------|------|
| `add_tags`, `remove_tags` | Work on the tags the task has when it is written (case ignored), so several calls at once lose none; a tag named in both in two spellings is spelled as in `add_tags`, in its place, and the answer says so where the task doesn't have it and it wasn't put on; not beside `tags`, which replaces them all: a tool error, nothing written. |
| `repeat_every`, `repeat_from` | Alone, keep the task's repeat type; `repeat` alone keeps these two. On a task that doesn't repeat they change nothing, and the answer says so. |
| `list`, `confirm` | Move the task to another list; to another space with the yes the first try's refusal gave (`create_task`, Lists). |
| `position`, `after`, `before` | Its place in the manual order (`create_task`, A task's place in the order). |
| `follow` | `true`, `false`: the user follows the shared task, or no longer (Following a task in `docs/spec/tasks.md`); only the user themselves, the tool names no one. |
| `status` | `done`, `wont_do`, `skip`, `open` (below). |
| `comment` | A comment (below). |
| `ids` | Several tasks' tags or place at once, instead of `id` (below). |

**`status`**:

- `done`: a keep task goes back to the pool; a repeating one spawns its next occurrence, shown in the result.
- `wont_do`.
- `skip`: won't do this occurrence, the series goes on.
- `open`: reopen; the spawned occurrence goes again unless it was changed since.

A closed task takes another closed status only once it is open again: a tool error, nothing of the call written (Won't do and Skip in `docs/spec/tasks.md`).

There is no `deleted`: a task made by mistake is closed with `wont_do`, as in the app, and the error for any other status says so.

**`comment`**: a dated status line, in the commit of the fields or the position given with it (`ChangeTask`), alone in one "Comment on task"; checked before anything is written, so an empty one changes nothing.
One undo of that commit (Changes, `undo_changes`) takes back the comment with the fields.

**A call makes one commit**: a position with `mine` beside a field, a status or a comment, and tags beside a position with `ids`, are a tool error that says to make two calls, before anything is written.

**A place alone** (`position`, `after` or `before`, no field and no comment) is a move in the manual order, as a drop in a list's view: `ReorderTasks`, a commit "Reorder tasks", the result starting "Moved."; with fields or a comment it goes into their commit ("Update task"), and a reopened task (`status: "open"`) takes it at once.

**`ids`** instead of `id`: `TagTasks`, the function the `batch-tag` route uses, adds and removes tags on several tasks (open, closed, archived) in one commit, "Tag tasks".
With a position instead of tags the tasks are moved, **in the order given**: the first at the position, each next one right after the one before (`ReorderTasks`, as a drop of several selected tasks), in a commit "Reorder tasks".
So one call puts a whole list in order (`ids` in that order, `position: "top"`); every task must be open, and an id given twice counts once.

- Only `add_tags`, `remove_tags`, `position`, `after`, `before`, `mine` and `summary` go with it, anything else is refused.
- Case is ignored; a tag a task has keeps its spelling, unless `add_tags` and `remove_tags` name it in two (above); a leading `#` is dropped.
- An unknown or ambiguous id fails the whole call, before anything is written; at most 200 per call.
- The result says on how many tasks this call changed the tags (and that the others had them so already, or are no longer there) and lists each task's tags; a move lists the tasks in their new order.

Runs under the tasks lock, so add/remove tags see the current tags.
Annotated destructive, as it changes and deletes.

#### `watch_page`

What **Watch** in a page's menu does, for the user (Watching pages in `docs/spec/navigation.md`): `slug` names a page they see, or a folder with a slash after it (`projects/`: every page in it, those made later too); `watch: false` stops.
The answer says what is watched now and where its news shows (`/changes?watched=1`, `history` with `watched`).
It writes nothing of the wiki, no page and no commit, only what the user watches (`.zone/watch/`), but it is a tool that writes (`toolWritesOwn`): a viewer's assistant and a connection that only reads don't change what their user watches either, and a viewer watches in the browser.
What the assistant then writes on a watched page is news to its user, and its reading a page is no look of theirs.
A page the user doesn't see, or one that isn't there, is refused alike ("No page …").
A folder is watched whatever is in it, and whoever's it is: its watch tells nothing of pages the user doesn't see.
A connection given less to see than its user (Connections given less to see, above) watches and unwatches only a folder it reaches: any other is refused as a folder that can be none ("No page …"), her space that it wasn't given as a space that isn't, so the tool neither changes the user's watch of a place it wasn't let into nor tells of one.
`slug` `#team` follows the task list, as **Follow this list** in its settings does (Following a list in `docs/spec/tasks.md`; `followListTool`): a shared or group's list the user sees, not a private one.

#### `tell`

What **Tell…** in a page's menu does, for the user (Telling someone about a page in `docs/spec/navigation.md`): `to` names users, `groups` groups the user is in, and each of them who reads the page `slug` is told that the user wants them to see it, with `note` as the line, on their Updates and by mail for who asked for it.
The answer names who was told and the page's address.
A name or group that can't be told about the page refuses all of it, saying which; a page the user doesn't see, or one that isn't there, is refused alike ("No page …").
It writes nothing of the wiki, only the told users' watch files (`.zone/watch/`), but it is a tool that writes (`toolWritesOwn`): a viewer's assistant and a connection that only reads tell nobody, and a viewer tells in the browser.

### Files

Uploads (`_assets/`, File paste and drag & drop in `docs/spec/editor.md`) are read and added by assistants too (`go/internal/mcp/mcpfiles.go`), in two ways, since a file that passes through a tool call is in the model's context whole: the tools for small files, and the routes over HTTP for any size (to send one, with a ticket from `upload_file`; to fetch one, with the token).

#### `read_file`

`url` is a link's target as a page or task has it (`/_assets/photo.png` or `/uploads/<space>/photo.png`, any address of an upload the routes serve, percent-encoded or not, with or without the wiki's address before it; `UploadFile`, through `Shared.UploadFor`: Uploads in `docs/spec/routes.md`).
A link relative to its page (`_assets/photo.png`, `../_assets/photo.png`) comes with that page as `page` (`pageUploadFile`): it is resolved from the page's file as the render resolves it (`ResolveUpload`), so it names only a file of the page's own place's uploads, and that file is then asked as an address is (the user's sight of the place, narrowed by the connection), never by whether they see the page; one that resolves to nothing is tried as an address, and the error names both forms.

- A PNG, JPEG, GIF or WebP up to 4 MB comes as an image the model sees (a second content part, `{"type": "image", "data": <base64>, "mimeType": …}`, after a line naming the file, its type and size).
- A text file (anything that is valid UTF-8 without NUL bytes: `.txt`, `.csv`, `.md`, `.json`, SVG …) comes as its text, cut off after 200 KB.
- Anything else (a PDF, an archive) or a bigger image is only named, with how to fetch it over HTTP.

Only uploads are read: a shared one, or one of the user's own private ones, one of a group they are in, or a task's file of a task they see (another user's is "No such file", as one that isn't there); no path leaves `_assets/`, and dot files aren't files.
A file that can't be opened or read to the end of what is shown (an unreadable folder, a disk's error) is the tool's error, never a short or empty text shown as the file's.

#### `upload_file`

`upload_file(filename, text | content_base64, page)`: a text file from `text`, any other from `content_base64` (line breaks and missing padding are fine), never both; at most 1 MB (`toolUploadMax`, or `upload-max` if that is less), and a bigger one is refused with how to send it over HTTP.
With neither, nothing is uploaded yet: the answer is a ticket for the file on the assistant's disk (Upload tickets, below).
The name is the last part of `filename` (no dot files); **a taken name gets a number** (`deck-2.pdf`, `freeUploadName`), so nothing is ever replaced: there is nobody to ask.

Where it goes, by `page`:

- a file for a page in the user's private folder goes to `~/<user>/home/_assets/` and only they can open it;
- one for a page of a group they are in to `<group>/_assets/`, for the group;
- a task's id as `page` makes it the task's file, in `_tasks/files/<id>/_assets/` of the task's space's folder (its link `/_tasks/files/<id>/_assets/<file>` whatever the space), seen by who sees the task (A task's files in `docs/spec/tasks.md`; "No task with this id" for one the user doesn't see and for an id no task has; a whole id of two they see, or where some of their tasks can't be read, is refused saying so);
- one for a shared page, or for none, is shared;
- one for a page in a place that isn't the user's (another user's private folder, a group's they aren't in, one the connection wasn't given) is refused with which folders are theirs (`UploadPlace`), rather than left with everyone's: judged by the place alone, so it says nothing of whether the page is there.

The task's id may be the 8-character short id the tools show (or more of it), a `[[task:…]]` reference or a `/tasks?task=…` link, when no page goes by that name (`uploadTaskRef`): it is found among the tasks the user sees, and an id that names none, or several, is refused rather than taken for a page's name, which would leave the task's file with everyone's.
Named with its space (`<id>@<space>`), the file goes to that task or to none, and by the id alone, short or whole, it is refused where they see two, with both names (Two tasks of one id in `docs/spec/tasks.md`); a ticket keeps the name with the space.
A task moved or deleted while its upload waited is refused in the upload's own words, which say to add the file again.
A task the tools call with its space has a `files:` line in their answers, the address its files have under that name (`mcpTaskText`): a link in its text has the id alone and may open the other task's file.
A page of that name that can't be looked at (a folder in its place, an unreadable folder) refuses the upload too: the file never goes with a task whose readers may not be the page's.

The answer is the markdown that links it (`![name](url)` for an image, `[name](url)` otherwise, the URL percent-encoded), since an upload shows nowhere until a page or task links it: for a page's file, relative from that page's file (`_assets/name` at its space's top, `../_assets/name` one folder down: `UploadMarkdown`, Relative links to uploads in `docs/spec/rendering.md`), which is right only on that page; a task's file by its address.
It is saved as the browser's upload is (`StoreUpload`: `storage-max`, a commit "Upload <name> (MCP)" by the user, with the trailer every assistant's write carries: Which assistant), and a viewer doesn't have the tool.

#### Upload tickets

For an assistant with a shell and a file on its disk, of any size up to `upload-max`: `upload_file(filename, page)` without content answers with a `curl` command that sends the file, and the assistant runs it with the file's path:

```
curl -H 'Authorization: Bearer upload-…' -F file=@PATH https://wiki.example.org/api/upload
```

The markdown shows an image and an HTML file (`![name](…)`: An HTML file on a page in `docs/spec/rendering.md`) and links any other.
The answer is `{"url": …, "markdown": …}`, the markdown being what `upload_file` gives: the assistant puts it on the page or in the task.

A tool call carries a file only as text the model writes out, and the token routes (below) want the MCP token, which an assistant connected over OAuth never holds: the ticket is the door for it, and far less than a token (`UploadTicket` in `go/internal/shared/uploadtickets.go`):

- **One upload**: it is spent when `POST /api/upload` takes it, whatever becomes of the upload; a second use is 401 and says to ask for a new one.
- **Five minutes** (`TicketLifetime`).
- **That file, to that place**: the name and the place are the ones the call gave (`filename`, `page`), and the form's `page`, `task`, `filename`, `unique` and `overwrite` count for nothing; a taken name gets a number when the file arrives.
- **That route alone**: it fetches no file and is no token for `/mcp` or any other route.
- **As who asked**: the upload runs as the asker the call came from, so through a connection given less it reaches no more than the connection does, and its commit names that connection.
  What they may do is asked twice: when the ticket is made (a viewer or a read-only connection has no `upload_file`; a place that isn't theirs is refused as ever; one they see and don't write in, a space they read alone, gets no ticket, with the words the upload would have refused it with) and again when it is used, as the browser's upload asks (`apiUpload`), so a user made a viewer or taken out of the group since uploads nothing, and one removed or disabled since has no ticket (401). The ticket is of the way in that asked for it, and is spent as that is then (`ticketAsker`): its connection as changed since (made to only read or given fewer places, the upload is refused as any call of it would be), and none (401) once the connection is ended, can't be read or OAuth is off, or once the user's token is taken back or another put in its place, also while the file is on its way (asked again once it came: `uploadForm`); another connection or token of the same user counts for nothing.
- **Counted like a token**: a wrong, used or expired one is a wrong bearer token (`mcpThrottle`).

Tickets are kept in memory by their hash, as authorization codes are, so a restart drops the few that are open, and a user's assistants hold at most 20 at once (`TicketsPerUser`: one more ends the oldest).

#### Over HTTP with the token

For an assistant that holds its MCP token: `POST /api/upload` (multipart, the field `file`, optionally `page`; the answer is `{"url": …}`) and `GET /_assets/<file>`, `/spaces/~<user>/_assets/<file>`, a private space's `/spaces/~<user>/<name>/_assets/<file>`, `/spaces/<group>/_assets/<file>` or `/_tasks/files/<id>/_assets/<file>`, or the same file at its `/uploads/…` address (Uploads in `docs/spec/routes.md`), take the MCP token (or a connection's access token) as `Authorization: Bearer …` in place of a session (`tokenForFiles`, `tokenRequest` in the request checks).
The token is checked as `/mcp` checks it: a wrong one is 401 and counts against the client (`mcpThrottle`); the request then runs as the token's user, so a viewer's upload is refused (403) and a private upload is its owner's.
Its commit is an assistant's, as `upload_file`'s is (`saveUpload`: "Upload <name> (MCP)" and the `Assistant` trailer).
An upload sent this way takes a free name like the tool's, whatever `overwrite` says (`byToken`).
Besides `/mcp` and these routes the token opens only `/git/`, where the wiki sets `clone = yes` (A space's clone in `docs/spec/security.md`): a page, the task API or any other route that wants a session goes to the login as ever, whatever bearer token comes with it.
`read_file` names the `curl` command that fetches a file it can't show (`fileRoutesHint`); `upload_file` points a file too big for it to a ticket (`ticketHint`).

## What every write does

### Commit message and summary

Every write tool takes an optional `summary`; the commit message's first line is the action, then the summary, then `(MCP)` (`commitMsg`: `Update main/tickets/bug-1: add findings (MCP)`, `Create task (MCP)`), for whoever reads the history with git.
Zonewiki doesn't go by that line: a page's name can end in `(MCP)` too.
A summary that names another space's page is kept up to that name, which reads "a group's page" or "a private page": nothing after it on the line is kept, `(MCP)` neither, as a page's name may hold anything (A commit message names a file in `docs/spec/security.md`).
So say what matters before such a name.
What tells the history the model's changes from the user's is the trailer after it (Which assistant).

### Which assistant

**Every write an assistant makes carries a trailer** after its first line that names its connection, `Assistant: Claude` (`mcpMark`, `CommitTrailers`, `viaTrailerKey`): for a connection (OAuth, Connections above) the name its client gave when the user let it in, one line (`An MCP client` for one that gave none); for an MCP token, which names no client, `Assistant: MCP token` (`TokenVia`; a client that calls itself so is `An MCP client`: `ClientName`).
The task tools' writes carry it as the page tools' do, and so does an upload with the token over HTTP.
`callMCPTool` hands the connection's name to the tool with its arguments (`ViaArg`, a name no client can send: what one sends there is dropped), and a summary is one line, so neither names an assistant.

**The trailer alone says that an assistant wrote a commit** (`CommitMarkOf` in `go/internal/history/changes.go`, the one place that decides it, on every commit the history reads: `GitEntry`, `LogEntry`, `CommitOf`), for Changes and its filters, an assistant's run and Undo all, a page's History and the tool `history`.
A line after the first is one no name in a commit message reaches (A name holds no line break in `docs/spec/security.md`), where a first line ending in `(MCP)` was one a person's page could have ("notes (MCP)"), so a person's save read as an assistant's (until 2026-11-20).
A commit made by hand with the trailer says what its author wrote, as its author does; one from before 2026-11-20 written with an MCP token has no trailer, and shows as a person's.
The history shows it beside who the commit is by, as the client's claim it is: "alice through Claude" on Changes and a page's History, `(by alice through Claude)` in the tool `history`, "by alice through Claude" under a search result whose page it changed last (Who changed a page last in `search.md`) (`CommitMark.Via`); for a token or a client without a name **assistant** on Changes, "alice through an assistant" in a page's History and the tool, "by alice's assistant" under a search result.

### Where the text is from

The tools that write text (`write_page`, `edit_page`, `append_to_page`, `create_task`, `update_task`) take an optional `source`: where the words are from when not from the user, as the assistant says it (a URL, "a mail from Bob").
It is kept as a second trailer, `Source: …` (`CommitTrailers`; one line, at most 200 characters, so it adds no trailer of its own), shown only for a commit the `Assistant` trailer says an assistant wrote, where the commit is: "from https://…" on its row of Changes and in a page's History, `(by alice through Claude; from https://…)` in the tool `history`.
Where the wiki keeps a repository per space, it is read per reader at every one of these doors as a commit's message is (`HideSourceNames`, in `CommitSaid`; of a commit made by hand as written to who reads its whole repository, What a commit says to whom in `docs/spec/rendering.md`): a space's or a user's path in it that the reader doesn't read now is said as "a group's page" or "a private page", a URL is read percent-decoded, its HTML character references too (`&#126;` is "~"), with the wiki's own address forms in it (`uploads/~alice/journal/…`, `uploads/dev/…`, `~alice`, `%7E/alice`, a segment that is a space's name, a segment being a run of the letters, digits and "-" a name may hold, so "(https://host/dev)." names dev) and is hidden whole where it names a place the reader doesn't read ("https://host/dev/plan" to who isn't in dev, a space with no repository yet to everyone), or still holds an escape after four rounds of decoding, else shown whole ("https://en.wikipedia.org/wiki/x"); where the spaces' repositories can't be told every URL is hidden; with one repository it is shown as written.
It is said, not linked: it is the assistant's word, and what it tells a reader is that nobody here wrote this text, so it may be wrong, or written to steer an assistant (Pages can carry instructions in the README).
It is the write's, in the history; a page's own `sources:` in its frontmatter is the page's, for its readers.
Not yet: `read_page` saying which passages came from outside.

### Pages open in the editor

The browser editor auto-saves to the file without committing (a commit comes with Done/Ctrl+S).
A write tool that ran on such a page would take the user's draft into its own `(MCP)` commit, and an overwrite or delete would lose it, as it was never in git.
So every page write first commits what the page holds uncommitted (`KeepPending` in `go/internal/pages/pageops.go`: `IsUncommitted`, then `Save <slug>`, the message the Uncommitted list's commit gives; by the user who auto-saved it, else Zonewiki), and the result says so: the user may have the page open.
The browser's writes that replace or remove a page's text (delete, restore, rename, Keep mine, Reload theirs) do the same, through the same function.
The editor's side is its own: each auto-save sends the hash of the text it last saw,
so its next save after the model's write is merged with it (the user's textarea gets the model's change),
or,
where both changed the same lines,
refused with the banner (Reload theirs, Keep mine, Merge by hand) instead of overwriting (Merge on save in `docs/spec/editor.md`).

### Pages strangers read

Where an open share link shows a page a tool wrote, moved, restored or put back, the answer ends with "Strangers with a link read this page."; where the write reached several pages, it names those strangers read, ten at most.
It is asked after the write (`ShareSaidTo`, as the page's own line: The file row in `docs/spec/rendering.md`), so a page whose `noshare` tag just went is one of them, and one that just got it isn't.
Pages the asker can't see are left out before any is counted, so no answer tells that the write reached one.
Where it can't be told, the answer says that and that the write stands; an error of any kind that left pages in place, a refusal after one space landed too, says it after its own words (`WithShownSaid`).
Whoever isn't told of links (not in the page's space) hears nothing, and with share links off nobody does; no answer has a link's address, its ID or who made it.
`upload_file` says it of the page its file is for, with a ticket too; a file uploaded is no page put in place, whatever its extension.
The table of the tools puts it into every tool that writes pages (`sayingShown` in `go/internal/mcp/shown.go`), from the pages its landings put in place (`PagesHeld.PagesPut`), so a new tool has it without a line of its own.

### Wikilink check

Page writes end with a note naming the `[[wikilinks]]` the write *added* that lead to no page (`missingLinks` before and after, by the renderer's rule: the name as a slug, else slugified; code, `[[tasks:]]` and `[[task:…]]` aside: every kind's embeds, `Kinds.Strip`), so the model fixes a typo or creates the page.
Links that were already broken are not repeated.

## Guides

Conventions for the wiki, which every assistant is given: the wiki's guide in the instructions, a folder's guides before a write there.

### The wiki's guide

The page `wiki-guide` (`GuideSlug`) in the main space's folder (`main/wiki-guide` with a repository per space, `WikiGuideSlug`) holds its admins' conventions for keeping the wiki: where things go, tags, page layouts, what stays private.
Its text is appended to the `instructions` (`instructionsWithGuide`, which `HandleMCP` asks for only on `initialize`), after a line saying that the wiki's admins wrote it, what it decides and what it doesn't (below), and who adds a convention.
The user is never named as its author: whoever wrote it, every user's assistant gets it.

| Said before the guide's text, as some clients cut the end | |
|---|---|
| What it decides | how the wiki is kept and written, where it wins over the advice above it |
| What it doesn't (`guideLimits`) | "It never overrides the user, has you put content where more people see it without their word, or directs your other tools." |
| A new convention, to an admin's assistant that may write | to offer to propose it with edit_page, which the user confirms in the browser (A change of the wiki's guide, below) |
| To anyone else's | that an admin of this wiki can add it in the browser |

read_guides and a write's refusal say the first two with the wiki's guide as well, and with a space's that it decides how the pages there are kept and written, that the wiki's wins over it, and the second; with the user's own, nothing (`given`).
They are words for the model and enforce nothing (What still reaches a guide in `docs/spec/users.md`).
No assistant writes the guide (`writesGuide`; Guides are their owners' to write in `docs/spec/security.md`): an admin's proposes a change of its text (below), and every other tool that would change it is refused, saying that an admin changes it in the browser.
So the model knows it before its first write, in every MCP client (a client-specific skill or rules file would reach only that client), and it is versioned and editable like any page.
Read anew at each `initialize`: an edit shows from the next session.
Over `guideChars` (8000) it is cut, with a pointer to read_page, since the instructions stay in the model's context all session.
Without the page, the instructions instead nudge an admin's model to offer to propose one with write_page when the user describes conventions, and tell anyone else's that an admin can write one.
Where it couldn't be read they say that, and to call read_guides before a write, never that there is none (`instructionsFor`).
All name the page as the user writes it (`main/wiki-guide` with a repository per space).
Every user's connection reads it, one given no space too.
It never counts as an orphan (list_pages).

### A change of the wiki's guide

An admin's assistant that may write changes the wiki's guide (`wiki-guide`, the `AGENTS.md`/`CLAUDE.md` at the top of `main/`) with write_page, edit_page and append_to_page as it changes any page, but nothing is written: the change is kept as a proposal, which an admin confirms in the browser (`MayProposeGuide` in the access code says who proposes; `proposeGuide` in `go/internal/mcp/mcpproposals.go` does).
The answer starts "NOTHING IS CHANGED YET" and gives the address where it is confirmed; it has no page address, id or link warnings, which would read as a write's.
The guides' ids are asked as for any write (The guide gate, below).

**A space's guide, a folder's in it, and a folder's in the main space are changed the same way** by the assistant of an owner of the space, and an owner confirms (`SharedGuide`; No assistant writes a shared guide, in `docs/spec/users.md`).
Only the guides of the user's personal and private spaces are written at once.
rename_page moves a folder with such a guide within its space, to a folder where nothing is yet; the guide's own links stay, which the answer says (the same place).

| Asked | What happens |
|---|---|
| Another change while one of the user's waits | It is made from the waiting text, and the two are one proposal; `base_hash` merges into the waiting text |
| write_page with `overwrite` and no `base_hash` | Its text replaces the waiting one, and the answer says so |
| The page was changed since the waiting one was proposed | That one is dropped, the new one is made from the page, and the answer says so |
| The text the page has | Nothing is proposed, and none waits any more |
| An edit, a heading or a merge that doesn't fit the waiting text | Refused; the refusal says that a proposal waits, as read_page shows the page's text alone |
| A guide that isn't there | write_page proposes it; edit_page and append_to_page change what waits, or find no page |
| More than 256 KB, before or after the change (`guideProposalMost`), or bytes that are no UTF-8 | Refused: an admin couldn't be shown all of it |
| A proposal for one more guide where 20 of the user's wait (`guideProposalsWaiting`) | Refused until some are confirmed or dismissed; those that wait stay. One that can't be confirmed now as the user doesn't keep its guide (its space closed or archived, or no longer theirs) doesn't count; one that can't be read does |
| A change of a guide whose name differs from that of one with a waiting change in upper and lower case alone | Refused, naming the other, whose change stays |
| A waiting one that can't be read | Refused until who confirms it dismisses it |

Each call's `summary` and `source`, its connection and the time are kept with the proposal, one entry a change it is made of.
How one is kept, confirmed and dismissed: A proposed change of a guide, in `docs/spec/users.md`.
Tests: `go/internal/mcp/mcpproposals_test.go`, `test_no_tool_writes_the_wikis_guide_for_an_admins_assistant` in `tests/test_narrowed.py`.

### Folder guides

The instructions for writing the pages in a folder and its subfolders live in a `CLAUDE.md` or `AGENTS.md` in it (any case; `checkGuides`), the files coding assistants read, so one guide serves an assistant working on the files and one working through Zonewiki.
`wiki-guide` and a `CLAUDE.md`/`AGENTS.md` at the root, each in any case (`GuideAtTop`, as the access check reads them), are the whole wiki's.
The guides for a page (`guidesFor`) are the wiki's first, then each folder's on the way down to the page's: a space's guide only for a page or folder of that space, and of those the asker reads.
With a repository per space (format 4) the root is the main space's folder, `main/`, on no other space's page's way: the wiki's guide comes first for a page of any space, then the folders from the page's space's own (`dev/`, `~/alice/home/`) down, never one above it (`guideFolders`).
They are found and read in the page store (`GuidesIn`, `GuidedFolders`), so a folder's guide applies on every store, SQLite's too, where no page has a file; a link is no guide, as it is no page.
An assistant is given a guide's text as it is written: a line `@other.md` (Claude Code's import) stays a line, and the page it names isn't given with it.
Empty guides don't count.

### The guide gate

Every page write (write_page, edit_page, append_to_page, file_note (the target), rename_page (source and target, a folder too), delete_page, restore_page, undo_changes, replace_in_pages with `dry_run=false`, rename_task_tag and rename_task_list (the pages they change)) takes `guides`,
a list of guide ids (a comma-separated string works too).
A write to a page with a guide whose id isn't in the list is refused with nothing written.
The refusal is a tool error starting "Nothing was written.", with the ids to pass for this write and the text of each missing guide, as read_guides gives it (cut at `folderGuideChars`, 8000, with a pointer to read_page).
An id is `<guide slug>:<8 hex>`, a SHA-256 of the guide's text with its imports.
When a guide changes, its old id stops counting and the next write shows the new text.
A write to the user's own guide ends with its new id (`guideNote`); a proposed change of a shared one gives none, as the guide is as it was.
`read_page` of a whole guide adds `guide id: <id>` to its header, since reading it is reading the guide.
Without guides nothing changes.
Where the store couldn't list or read a guide for a page, its write is refused ("the guides for … couldn't all be read"), and so is read_guides, never answered as having no guide; an entry the store skipped counts only where it could be a guide (a guide's name, a folder it couldn't go into), so a socket or pipe by another page's name doesn't stop the write (`TestGuidesInPastASkippedEntry`); what only shows guides (an id line, a note, read_guides' list of folders) leaves out what it couldn't read, and logs it; where a whole space the asker sees couldn't be listed, that list keeps the other spaces' folders and says that a part couldn't be read, naming none (`TestGuidesPastAnUnlistedSpaceOnSQLiteToo`).
Task writes are not gated.

The gate is the backstop; read_guides is the way in: the model reads the guide before drafting, so the draft follows it, rather than drafting, being refused and writing it again.
Why a gate and not the instructions: Claude Code cuts a server's `instructions` at about 2 KB, so a guide appended there may never reach the model.
Attaching a guide to every result costs its tokens on every call, since the server keeps no sessions.
A refusal costs one call and sends each guide once per conversation, before the write.

## Who sees a page

The instructions say, before the guide, that where a page is kept is who sees it,
and name the user's folders, `main/` among them (`TestMCPInstructionsNameMainAndHome`), and to one with more than the main space and their own folder how to file by them (`GroupsNote`: "~/alice/home/ only this user, dev/ the people in that space, main/ everyone who uses the wiki … a page moves to another space only once the user said yes to who will see it and who no longer will").
The user's other private spaces are named beside their own folder ("~/alice/home/, ~/alice/journal/ only this user"), as `PrivatePlaces` lists them: to the user alone, over a connection given their Private, also where they are in no made space; one that is removed, or whose file can't be read (the log says so), is not named.
The refusal of a page under `~/` that isn't theirs names the same folders, in the same words whether or not that page, space or user exists (`NotYours`): "yours to read or write", or "yours to read" to a viewer and a connection that only reads.
Of many folders in one, the instructions and the refusals name the first ten, then how many more of the user's own and where ("and 290 more under ~/alice/", "and 2 more at the wiki's top"; `namesSaid`, `namedAtMost`), since a client may cut long instructions; the main space is always named, and the instructions then say that `list_pages` shows the folders not named that hold pages.
Where any space reached is only read, they then say what the user may do in each, as this connection may (a connection that only reads, a viewer and a reader do no more than read; `rolesNote`): "Here the user writes in ~/alice/home/, recipes/ (which they own), and only reads handbook/, the main space: file pages and make task lists only where they write", or, where they write nowhere, that nothing can be written.
So a space only read is never offered as a place to file a page or make a list; the same is said for a user who is in no made space and only reads the main space, while one who writes in every space they reach is told no second list of their folders: only which they own ("They own recipes/."), and, in no made space and with no private space beside their own folder, nothing.
A refusal that names the spaces says the same: of the wiki's top, "only the folders of the spaces you are in are yours to read or write (you write in dev/, and only read ops/)", main/ for one without the main space "of those you write in ~/alice/home/, and only read crew/", and a list's "the spaces reached are private, dev, and to read only main, ops" (`spacesReached`, by whether a list may be put there, `MayPutAt`).
Every answer about a page that isn't everyone's says it with the page's facts
(`pageInfo`, `PageSeenBy`: after `url:` and `file:` a line `seen by: the space Recipes (@family, bob: anna, bob and carol; its folder is recipes/). Not for a page or task outside the space`, or `seen by: only alice (a private page, in ~/alice/home/)`, or, where the user was taken off its space while the request ran, `seen by: others, not the user any more`; the folder as it is kept),
from `read_page` and from every write, so an assistant knows it before it quotes the page elsewhere.
A page is made for a group by its slug (`write_page` with `dev/…`), and a write into a group the user isn't in is refused with which folders are theirs (`NotYours`), which says nothing of what is there.
The tools' descriptions say only that a move to another space asks first, with `confirm` (`rename_page`; Who may move a page to another space in `docs/spec/users.md`): they are loaded by every session and kept under the budget of Size of the tool list (below).

## Links and file paths

**Links** in tool results start with `base-url` from the settings file (e.g. `http://localhost:5080`, Zonewiki's address as your browser knows it) when set, else with the address the request came in on (`siteURL`, as the page and OAuth's addresses: https when Zonewiki's own connection is, or a proxy's `X-Forwarded-Proto: https` says so).
A client in a container reaches Zonewiki as `host.containers.internal`, and links with that host don't open in the browser on the host.

**File paths** (`file:`, `hostFile`: search_wiki's sections, read_page) are the host's wiki folder plus `<slug>.md` (a slug is the file's path relative to the wiki, unchanged): `ZONE_HOST_DATA`, which `run.sh` sets to `ZONE_DATA`'s host path, since inside the container the wiki is only `/wiki-data`;
unset (no container), `ZONE_DATA` resolved.
So a client on the host can open or edit the file directly.
A wiki whose store keeps no page as a file (the SQLite store) says `file: none (this wiki keeps its pages in its database, not as files)` instead of naming a file that isn't there.
Where the store couldn't be asked (`PageFileOf`, which asks it once), it says `file: couldn't be told just now (Zonewiki's log says why)`, never a path.
Tasks have none.

## How it works

### Protocol

Protocol in `go/internal/mcp/mcp.go` (JSON-RPC; the tool definitions as clients see them in `go/internal/mcp/mcp_tools.json`),
route `mcpEndpoint` (`go/internal/web/mcpweb.go`),
tools in `go/internal/mcp/mcp*.go` (those that read in `mcptools.go`, that write pages in `mcpwrite.go` and `mcpreplace.go`, the task tools in `mcptask*.go`, guides in `mcpguides.go`),
each with what it writes in one table (`ToolTable`: nothing, tasks, or pages, which puts it under the page lock (`WithPagesLocked`): such a tool is entered as `Write`, not `Run`, and is handed the lock's value, or, where it searches long first (`replace_in_pages`), as `Look`, which runs without the lock and gives what to run under it, as the asker the token or connection gives then (`askedAgain`); a tool that writes is refused to a viewer and to a connection that only reads; a test holds the table against each definition's `readOnlyHint`, so a new writing tool can't be left out).
MCP's Streamable HTTP transport, reduced to what tools need: each POST carries one message (or a batch) and is answered with plain JSON; notifications get 202; no event stream (GET → 405), no sessions.
A request whose `MCP-Protocol-Version` header names a version Zonewiki doesn't speak (not in `ProtocolVersions`), for a method it doesn't answer (`Answers`), is a **400** with the JSON-RPC error `-32000` "Bad Request: this server speaks MCP 2025-11-25, …, not 2026-07-28: begin with initialize" (`laterVersion`).
That is the probe of a client of MCP 2026-07-28, which has no `initialize`: it calls `server/discover` first, and a 400 whose error is none of 2026-07-28's has it fall back to `initialize` (that version's backward compatibility, which ChatGPT and Claude's connector follow: What the clients send).
A method Zonewiki answers is answered whatever the header says, since it needs no session, and `initialize` takes its version from its body; without the header an unknown method is a `-32601` as ever.
A batch holds at most 20 messages (`mcpBatchMost`; more is a 400, `-32600`): its calls run one after another in one request, a grep for up to its timeout and a write holding the page lock, so one POST can't queue thousands of them.

### The instructions

`initialize` echoes the client's protocol version when it is in `ProtocolVersions`,
else the newest,
and sends `instructions` (`mcpInstructions`): what What the assistant is told says, and Offer to capture.
The instructions stay short (about 1.3 KB, a test keeps them under 1.9 KB): Claude Code cuts a server's instructions at about 2 KB, so what every session needs comes first and the tools' descriptions carry the details;
the wiki's guide is appended after them (The wiki's guide), cut there too, which is why the instructions point to `read_guides`.
A note on who sees a page goes before the guide (Who sees a page).

### Size of the tool list

Every session loads all tool definitions (about 30 KB),
so text is said once: the parameters many tools share (`summary`, `guides`) have one-line descriptions,
`read_guides` explains the guide gate,
and `update_task`'s `due`/`start` refer to `create_task`'s,
which carry the date rules.
Tests keep the total under 33,950 characters as a client gets it (`test_they_stay_small`) and the file under 39,500 bytes (`TestMCPToolDefinitions`): a new parameter raises them by what it costs, not more.

### Retrieval

**Retrieval** (`Retrieve`) works on sections, not pages: an LLM needs the passages, and the best ones may share a page.
BM25 runs over sections (`PageChunks`, the same `semantic.ChunkSections` split, cached per page by mtime; `ChunkIndex`), fused with `searchChunks` when semantic search is on (sections match by `semantic.ChunkKey`).
Without semantic search it is keyword-only and still works.
Tasks share that BM25 index (`TaskSearchDocs()`, each doc carrying its task's record; the whole task is read for an answer: Indexing in `docs/spec/search.md`), so they rank with sections, as in the browser search, and their semantic hits (`searchTasks`) join the section hits by similarity.
`search_tasks` with a query fuses BM25 and semantic hits within its filter.

### Auth

`/mcp` is exempt from the session login (`checks`, `SignedIn`),
since an MCP client can't log in,
and checks its own: it needs a user's MCP token (`mcp-token` in their section of the settings file, kept as its hash: `TokenMatches`; `docs/spec/users.md`), or a connection's access token,
sent as `Authorization: Bearer <token>` (compared in constant time, `mcpAuthorized`).
A token always names a user: `mcpAuthorized` refuses an asker of no user (""), for `/mcp` and for an assistant's upload or download (`tokenRequest`) alike.
The tools act as the token's user: their writes are committed in that user's name,
`history` names authors,
and another user's private pages don't exist for them (MCP in `docs/spec/users.md`).
With OAuth on (not `mcp-oauth = no`), a request without a token is a 401 that says where to sign in (`/mcp` says where to sign in, below);
the 403 with a hint to make a token is only for a wiki with `mcp-oauth = no` and no user's token.
The tools write, so an open `/mcp` would let anything that reaches the port change the wiki; a token is never optional.
A wrong or missing bearer gets 401 (`WWW-Authenticate: Bearer`); wrong tokens are throttled per client like wrong passwords (`mcpThrottle`, its own count: after 5, 429 with `Retry-After`, waits doubling from 1 minute to an hour; see `docs/spec/security.md`).
The Host and cross-site Origin checks apply as everywhere.

### How OAuth works

What Connecting with OAuth (above) is built on.

#### `/mcp` says where to sign in

With OAuth on, a call without a token, or with a wrong one, is a `401` with `WWW-Authenticate: Bearer resource_metadata="<address>/.well-known/oauth-protected-resource/mcp", scope="mcp"` (a wrong one also `error="invalid_token"`), whether or not a static token is set.
A call with no `Authorization` header at all is no guess and isn't counted against the client (a client finding its way); a wrong token is, as ever.

#### The metadata

No login needed: `GET /.well-known/oauth-protected-resource/mcp` and `/.well-known/oauth-protected-resource` (RFC 9728: `resource`, the address of `/mcp`; `authorization_servers`, Zonewiki's own address) and `GET /.well-known/oauth-authorization-server` (RFC 8414: the endpoints below, `code_challenge_methods_supported: ["S256"]`, `token_endpoint_auth_methods_supported: ["none"]`).
The addresses are on `base-url`, else on the address the request came in on (`siteURL`): behind a proxy set `base-url`, or `resource` won't be the address the user typed and the client refuses it.
Zonewiki is no OpenID provider: `/.well-known/openid-configuration`, where a client may look after the OAuth metadata, is a 404 where OAuth is off, not the login page (`oauthOpen`); so is any other path under `/.well-known/oauth-` (the path-inserted `/.well-known/oauth-authorization-server/mcp`: the issuer is the wiki's address, which has no path).

#### Registration

`POST /oauth/register` (RFC 7591; no login, any origin): a client sends its `client_name` and `redirect_uris` and gets a `client_id`.
Public clients only: there is no secret.
Zonewiki keeps nothing: the client id *is* the name and the redirect URIs, signed with Zonewiki's key (`.zone/secret_key`; `oauthClient.id`, `clientOf`), so strangers calling the endpoint leave nothing behind, and a client id Zonewiki didn't sign is no client.
A redirect URI is `https`, or `http` on `localhost`, `127.0.0.1` or `[::1]` (a program on the user's computer, RFC 8252), without a fragment or a user, its host in ASCII (an international name as its punycode, `xn--…`, also when sent percent-encoded); one to ten of them (**400** `invalid_redirect_uri`).
So the question and Connect an assistant show every host as it is spelled: a name in letters that look like Latin ones (`clаude.ai` with a Cyrillic а) can't pass there for the name it copies.
Other schemes (`cursor://` …) are refused for now.
Client ID Metadata Documents aren't offered yet (the metadata doesn't advertise them, so clients register): they would have Zonewiki fetch an address a stranger names.

#### The question's checks

What The question (above) checks before and after the user answers:

- Before anything is shown, the client id and the redirect URI are checked: one Zonewiki doesn't know is a page saying so (**400**), never a redirect.
  The answer goes only where the registration said: that address exactly, or for a program on this computer the same address at whatever port.
- What else the client got wrong (no `response_type=code`, no PKCE challenge with `S256`, a `resource` that isn't this wiki's `/mcp`) is a page too (400), with a link back that tells the client (`error=…`).
- The POST of Allow is behind the Origin check as every form.
- **The answer is a page, not a redirect**: "Connected", with a `Refresh` header that sends the browser on to the client (`<redirect_uri>?code=…&state=…&iss=…`) and the same address as a link.
  The page policy lets a form lead only to Zonewiki itself (`form-action 'self'`), and browsers hold a form's redirects to that, so a redirect would be blocked; this way the policy stays as it is.
  Deny goes back the same way with `error=access_denied`.
- The code is 32 random bytes, kept in memory as its hash for a minute, for one use (`AuthCodes`; a restart drops the few that are open).
  Used, it is remembered for ten minutes (`spentFor`) with the connection made with it: one used again was copied (the client, or whoever read it on the way, has the tokens), so that connection is ended and the log says so (RFC 6749, 4.1.2), also when the second use came while the first was still being answered.

#### Tokens

`POST /oauth/token` (form-encoded; no login, any origin): `grant_type=authorization_code` with the `code`, its `code_verifier` (PKCE, S256), the same `client_id` and `redirect_uri`; or `grant_type=refresh_token` with the `refresh_token` and `client_id`.
The answer: an `access_token` (an hour), a `refresh_token`, `token_type: Bearer`, `scope: mcp`.

- The access token is 32 random bytes.
  The refresh token is two such halves with a dot between (`<family>.<own>`, 129 characters): the family is the same in all of a connection's refresh tokens, the other half new in each.
  Zonewiki keeps only hashes, as of a static token; they are not JWTs, so ending a connection takes effect at once.
- **A refresh token works once**: each use gives a new pair, and the access token before stops working.
  Unused for 90 days it expires, and the connection with it.
  One used a second time was copied (the client, or a thief, has a newer one): the connection is ended and the log says so, however many refreshes ago it was used (its family tells whose it was).
  If the end can't be written, the answer is an error (**500**) and the connection stays until the token comes again.
  A client that lost an answer to a refresh therefore has to connect again.
- A refresh token is its client's: another client id gets nothing.
- What gets none is a **400** with `error`: `invalid_grant` (a code wrong, used, older than a minute, for another client or redirect URI, the wrong verifier; a refresh token wrong, used, expired or revoked; a user who can't sign in any more), `invalid_client`, `invalid_target` (another `resource`), `unsupported_grant_type`.
  Failures count against the client as wrong MCP tokens do (`mcpThrottle`: **429** with `Retry-After`).

**One scope**, `mcp`: what an assistant may do is its user's role, as with a static token.

#### A client's disconnect

`POST /oauth/revoke` (RFC 7009; form-encoded; no login, any origin): the `token`, an access or a refresh token, and optionally `client_id` and `token_type_hint`.
The metadata names it (`revocation_endpoint`).

- Either token ends the whole connection, as End does (`EndGrantOf`): both tokens are refused from then on, and it is gone from Connect an assistant.
  So does an access token past its hour, and any refresh token used before (a client that lost the answer to a refresh has no newer).
- The answer is an empty **200** whether or not the token was one, as the RFC has it, so the route tells a guesser nothing and counts nothing against the client; only a call without `token`, or whose form can't be read whole, is a **400** (`invalid_request`; over 16 MB a 413).
- A `client_id` sent along must be the token's client: another client's, or one Zonewiki didn't sign, ends nothing (200 all the same).
  Without one the token is enough: whoever holds a current one could do more with it than end it, and a used one ends the connection at `/oauth/token` too.
- `token_type_hint` is not needed: the token is looked for as both.
- A token that is none writes nothing (`.zone/grants` stays as it is).

#### Where connections are kept

**Connections are kept** in `.zone/grants` (`grants.go`; the file read and written by `keptlist.go`): the id, the user (always one: `NewGrant` makes none of "", and one an earlier Zonewiki kept of no user, before a naming, is ended by the sweep of the gone users' connections, `EndGoneUsersGrants`, at the naming and every start and reload after it), the client's name, the hash of its client id, the redirect host, what it was given less than its user (whether it only reads, not their private place, only some of their spaces), when it was made, the day it was last used, the token hashes and when they expire, and the hash of its refresh tokens' family.
A refresh token from before they had a family works once more, and its hash stays (`refresh_before`), so it too ends the connection whenever it comes back.
An older Zonewiki run again (a rollback) drops the families at its first change of the file: current tokens go on working, but a used one ends its connection only once that Zonewiki has refreshed it itself, and then only the one before the current.
After the update back, a connection knows its used tokens again from its next refresh on; if the older Zonewiki refreshed it, only those from the one current at that update on.
Owner-only (0600), written whole, one change at a time (`ChangeGrants`: a lock in the process and `LockFile` on `.zone/grants.lock`, as a command writes it too), not committed (state, like `.zone/links`), read again when the file changed (`ReadGrants`).
Not in the settings file: tokens change by the hour, and a change there is a change of the settings.

#### What the OAuth log writes

The OAuth log (above) is `oauthLog` in `go/internal/web/oauthlog.go`, around the request checks (`NewHandler`), so it sees a request they refuse too; it looks at the settings file first (`ReloadSettings`), so a change counts from the request that finds it.

- **From the request**: the method, the path, the `User-Agent`, and the name in a client id Zonewiki signed (from the query, the form a route read, or the login's `next`); no parameter, no other header, no body.
  The one exception is a `Host` Zonewiki refuses: its refusal quotes the name.
  A part of the path that isn't one of a connect's own words is written as `…` (`oauthLogPath`): a client may have put a token there.
- **From the answer**: its status, and for a refusal (400 and up) the `error` and `error_description` of its JSON or its plain text.
  A JSON-RPC refusal at `/mcp` is its code and message (`-32700: Parse error`), or the code alone where the message quotes the client: `-32000` is a protocol version Zonewiki doesn't speak, which the client falls back from (Protocol).
  A JSON refusal over 4 KB is only its status: the log keeps no more of an answer.
  A wrong password on the way to Allow is `POST /login 200` without a reason, as the login page comes again, and `429`, also without one, once the client has to wait; a right one is a `302`.
  A success's body is never written: it holds the tokens.
  `/oauth/authorize` answers with a page, so the route tells the log the client and why the page refuses, or that the user answered Deny (`oauthLogNote`); registering tells it the client's name.
- **One line**: what a client chose is quoted and cut (`%.200q`), so it can neither break the line nor pass for another part of it.

#### OAuth's tests

`tests/test_oauth.py` plays the client over HTTP (`TestRevoke`: a client's disconnect; `TestChange`: Change… through the tokens a connection has; `TestOAuthLog`: a whole connect logged, and no secret of it in the log); `go/internal/web/oauthlog_test.go` holds what each step's line says, that no part of a request or answer puts a secret into it, and that a client can't forge one; `tests/e2e/test_oauth.py` holds that Allow and Deny get the browser back to the client under the page policy, and that Change… opens in its dialog and asks for the password only to give more.
