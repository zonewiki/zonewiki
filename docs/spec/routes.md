# Routes and page views

Part of Zonewiki's spec (see `AGENTS.md` for the index).

Every route the server answers, by area (pages, notes, search, history, uploads, private and group pages, accounts, assistants, the tasks page), the task API on its own, what a page view shows, and the side columns a page gets on big screens.

## Routes

Every route wants a session, but those that need none (`authExempt`): `/login`, `/logout`, `/setup`, `/signup`, `/password/forgot`, `/welcome/<token>`, `/share/<token>` where share links are on (Share links, below), `/public/…`, `/api/health`, `/mcp` (its own token), `/git/…` (a token alone, never a session: A space's clone in `docs/spec/security.md`) and an MCP client's OAuth calls.
In a public wiki (`ZONE_PUBLIC`; Public wikis in `docs/spec/security.md`) a visitor reaches the ones listed there without one: pages, the page list, search, history, uploads, and with `edit` the editor and a new page.
With `require-email = yes` a user signed in without a confirmed mail address reaches only `/notifications`, `/email` and what is under it, `/password`, signing out, OAuth's pages and `POST /api/report`, until they confirm one (Requiring a mail address in `docs/spec/users.md`).

A request for a part of a page (`Sec-Fetch-Dest`: an image, a style, a frame …) is answered 403 by every route but `/public/…`, the uploads', a share link's files and `/help/screenshots/…` (A part of a page comes from few routes in `docs/spec/security.md`).

### Addresses in format 4

A page's slug is its path from the wiki's folder: the key of its space, then its place in it (`place.StoreOf` reads the key from the slug).
Each space is a folder and a repository of its own (Each space its own repository in `docs/spec/deployment.md`), so the main space's pages are `main/<name>`, a made space's `<space>/<name>`, a user's personal space's `~/<user>/home/<name>` and a private space's `~/<user>/<name>/<page>`; the routes below spell them as `<slug>` and take them from `/page/` on.
The main space's home is `/page/main/index`.
Before format 4 the main space's pages had no prefix, a made space's were under `spaces/<name>/` and a user's under `spaces/~/<user>/`: those slugs name no page in format 4.
They answer as any address where nothing ever was, to everyone and at every door, the assistant's tools too, wherever the page is now (`TestAFormerAddressAnswersAsOneThatNeverWas`, `TestMCPAFormerAddressAnswersAsOneThatNeverWas`): a bookmark or a mailed link from before format 4 ends in a 404, or in the 400 of a bad name where the slug has a `~`.
The routes of the Spaces page (`/spaces/<space>/…`), the uploads' addresses and the pages the server makes (`/private`, `/groups/<group>`) keep their addresses.

### Slugs that name no page

A `<slug>` in a folder starting with `_` or `.` (`_assets/`, `_tasks/`, `.zone/`, `.git/`, `a/_drafts/` …) names no page: `PageNamed()` (`SafePath()`'s name rules) refuses it (also after `..`), so no route reads or writes a `.md` file there, even by direct URL (400, or 404 for the page preview).
These are the folders `IterPages()` skips.
Nor does a slug name a page through a symlink (a linked file or folder: 400), or with a `\`, a `:`, a folder or page name ending in `.` or a space, or one of Windows' device names (`aux`, `nul` …), which some file systems read as another name (A page is the file its name says in `docs/spec/security.md`); `IterPages()` lists none of them.
For a `:`, a device's name or a `~` outside the users' folder (`~alice/x`, as the users' folders were spelled before `~/`) the 400 says why (`NameRefused`), `/history/`, `/revision/` and `/diff/` as `/page/` does.
A page of a space the asker sees whose folder can't be read is none of these: the page, its preview, its editor and its past are 500 with "A part of the wiki you see couldn't be read …", a save or another change 500 with "Nothing was changed …"; who doesn't see the space gets the 404 of no page.
A file name starting with `_` (`_notes`, `a/_notes`) is still a page.

### No such page

The address of a page (its view, editor, history, a version, a diff), a folder or a space (`/groups/<space>`, `/private/…`) that isn't there, or that the asker may not see, is one 404 for both (`noSuchPage`).
Opened in a browser it comes in the frame of any page: the asker's own sidebar, "There is no such page, or you can't see it." and a link home.
The frame doesn't go by the address (the sidebar opens no space for it), and the answer repeats it in one link alone: a visitor's Sign in comes back to it, as on every view (`loginHref`).
A script's fetch (`Sec-Fetch-Dest: empty`), the API, a POST, and a frame that can't be drawn get the bare "404 page not found"; so do the settings, admin and help pages and any address of no route.
Over plain `http://` a browser doesn't say that a script asks (`docs/spec/security.md`), so a script gets the frame there.

### Pages and the editor

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/`                   | Redirects to `/page/main/index`; who isn't in the main space to `/private`, and a viewer while nobody is in it to `/spaces` (The main space in `docs/spec/spaces.md`) |
| GET    | `/page/<slug>`        | Render a wiki page (markdown → HTML); what it shows: The page view, below |
| GET    | `/pages`              | Redirects to `/` (browsing lives in the search modal) |
| GET    | `/folder/<path>`      | The folder view: a folder's subfolders with their counts and its pages, as the asker finds them; `/folder/` is no folder; 404 for a folder they find nothing in (The folder view in `docs/spec/navigation.md`) |
| POST   | `/move-folder/<path>` | Move folder… of the folder view: the folder's pages to `<space>/<path>` (fields `space`, a space's folder, `path` and `confirmed`; without `space`, or with an empty one, the path is read from the wiki's top, never as the main space's), by the assistant's folder move (`MoveFolderOp`); no path is the space's top, but in the main space, where it is refused; a space's own folder is a 400, but for the asker's own private space's; redirects to the new folder's view (with `?said=<code>` after all of a private space's pages, which tells the mover alone that the space is still there), or back with `?move_to=<folder>`, the refusal or the question said again from it; 404 for a folder of no page the asker sees, as for one that isn't |
| GET    | `/edit/<slug>`        | Show the in-browser editor for a page           |
| POST   | `/api/save/<slug>`    | Write page content to disk silently (no git commit, no redirect; with `done=1` committed: the editor's Done); used by the editor; its answers below |
| POST   | `/api/page-hash/<slug>` | An open editor's question whether the page changed: `{file_hash}`; with `hash` (the editor's) and the page changed since, also `content` (with `h`, the section of that heading line, and `start_char`, `end_char`) and `by`; and `editing`, the others with the page's editor open (`[{name, section, line}]`, none where no one is or nothing is told; `line`, 0-based in the asker's frame, the page or the section `h` heads, only to a writer of the page and only for a line noted at the page's hash now), after noting the asker as editing it, on the section `h` heads in the page and, with `at` (1 to 6 digits, a line of that frame) and `hash` the page's, in that line, or with `leaving=1` dropping that note (a POST, as it notes: behind the Origin check) (Who else is editing in `docs/spec/editor.md`); no page written, no use for the idle exit. Refused as `/edit/<slug>` refuses: 400 a bad page name (the refusal's words), 404 a page not there or not seen, 403 one the asker may not change (its read-only words), and in sharing mode a page not for sharing the Hidden page view, as HTML, which the editor takes as nothing to take (Live changes in `docs/spec/editor.md`) |
| POST   | `/api/toggle-checkbox/<slug>` | Tick or untick a checkbox in a page (its `key` and the state wanted, `on`); see Ticking a checkbox, below |
| POST   | `/api/editor-choice`  | The editor's switch keeps the editor turned to (`editor=visual` or `markdown`) as the signed-in user's, in their watch file, never a name the form gives: 204; 400 another value; 500 when their watch file can't be read (left as it is); 404 for who may not watch, a viewer's 403 (`viewerGate`), a visitor and a token without a session sent to `/login` (Choosing the editor in `docs/spec/editor.md`) |
| POST   | `/api/pin-space`      | Pin a space to the sidebar, or unpin it, for the signed-in user (fields `space`: its folder, `dev` or `~/anna/journal`; `pin`: `1`, `0`; `shown`, repeated: the spaces ticked on the page, pinned with it while the user never chose; `at`: the path of the view), kept in their watch file: the sidebar's section Spaces at that view, as HTML; 404 for every name its edit mode doesn't have, one answer whether there is such a space or not; 400 another `pin`; 500 when their watch file can't be read or written (left as it is), the refusals as `{error}`; 404 for who may not watch, a visitor sent to `/login`; a viewer's is taken (The Spaces line in `docs/spec/navigation.md`) |
| POST   | `/api/pin-space-order` | The user's pinned spaces in another order (fields `space`, repeated, in the order wanted; `shown`, `at` as above); nothing is pinned or unpinned but what `shown` begins with, a name that isn't pinned counts for nothing and is never said back; answers and refuses as `/api/pin-space` (More, and choosing the lines, in `docs/spec/navigation.md`) |
| POST   | `/api/preview`        | Render posted markdown to HTML (for live editor preview); `?page=` the page being edited (your own private page: its links to new shared pages are marked) |
| GET    | `/new`                | A form for a new page's name and whom it is for, of the spaces you write in (`SpacesWritten`: the main space and a space you only read aren't offered; `for=group:<name>`, `for=private` or `private=1`: where For starts, `for=private:<space>` a private space of yours, which For offers too, but to a viewer, who writes in none; a space it can't offer is refused as by the POST, and one that can't be told, as a space's file can't be read, is a 500 that names none: never the form with another space chosen, `ImportSpace`); no page links to it: a page is made from a link to it, and this is the way without JavaScript |
| POST   | `/new`                | Create `<slug>.md` (its title the name typed: one with a line break is a 400, `TitleRefused`) and redirect to it; `private=1` or `for=private`: in your private folder; `for=group:<name>`: in the folder of a group you are in; a `for` you can't choose (any more) is a 400 in Import's words (`ImportSpace`), the same whether the space exists; else in the main space's folder, a name typed with a folder (`dev/x`) as typed, refused where that is no space's folder you see; with `in` the folder decides and `for` says nothing |
| POST   | `/example-pages`      | Add example pages, from the Getting started panel: the tour's pages and the home page's line to them in one commit, then the tour; `for=private`: on the user's private home (Getting started, below) |
| POST   | `/relink`             | A missing page's link pointed at a page of its name elsewhere, the editor's Did you mean (`RelinkOp`); see below |
| POST   | `/rename/<slug>`      | Rename a page: moves the file, redirects to new slug; a name in another place is asked first (below) |
| POST   | `/delete/<slug>`      | Delete a page file; redirects to the page visited before it (`next`, from the trail), or `/`. Forbidden for `index`. |

#### Saving silently

`POST /api/save/<slug>` returns 200 `{ file_hash }`; for section edits `{ file_hash, start_char, end_char }` with updated anchors.
With `done=1` the save is committed too and the answer adds `done: true`; never for Keep mine (`overwrite=1`, `force_section`), a save set aside or left, or a replay, which don't commit the text (`TestOnSQLiteOrGitDonesSaveCommitsAndSaysSo`).
A clean merge with another's change (`merge=1`) adds `merged`, `by` and the merged `content`.
A conflict is 409 `{ error: "file_changed", file_hash, by, conflict }` (Merge on save in `docs/spec/editor.md`).
A page changed on disk between the save's read and its write (by hand) is a conflict too, nothing written: 409 `{ error: "file_changed", file_hash }`, the hash of the text it holds now.
A save without `file_hash`, Keep mine and Reload theirs on a page git takes nothing of are refused in words, a 409 in plain text, nothing written (Version history in `rendering.md`).
A save on leaving (`leaving=1`) refused and kept as its user's left draft adds `left: true` to its 409; `keep_left=1` answers 204 once kept (Leaving the page in conflict in `docs/spec/editor.md`).
A whole page's save on leaving (`leaving=1`, `keep_left=1`) of a signed-in user may carry `base`, the text of its `file_hash`, kept to merge from where the server forgot it (The texts merged from).
`replay=1` (the browser's copy of a save on leaving, posted again) that is the user's last save on leaving taken (its `content`, `file_hash` and section range alike) returns 200 `{ taken: true, file_hash }`, the page's hash now, nothing written; any other is saved as any save on leaving (The note of a save on leaving taken).
A save with no `content` field at all is refused with 400, nothing written (the visual editor posts none when it can't write its text); an empty `content` empties the page.

#### Ticking a checkbox

`POST /api/toggle-checkbox/<slug>` finds the item by its `key`, which the page view was given for it, and makes it as `on` says (`true` or `false`); without either it is a 400, nothing written.
It returns 200 `{ file_hash }`, also where the box was so already (nothing written), or 409 `{ error: "page_changed" }` when no item has the key: it is gone, or can't be told from another with the same line, or the page changed on disk between the tick's read and its write (nothing written) (Task list checkboxes in `docs/spec/editor.md`).

#### A missing page's link pointed elsewhere

`POST /relink` takes `slug` (the missing page), `on` (the page the link is on) and `target` (a page of the same last part the asker sees).
It points every link to `slug` on `on` at `target` and redirects to `target`'s page (Did you mean in `docs/spec/rendering.md`); 500 where the commit fails: saved but not committed.

#### Renaming into another place

A name in another place (who sees the page changes) comes back with `rename_name` (the name alone; the page view or editor puts its question again) until `confirmed` is the yes to that question, `<name>#<digest of its text>`; a question changed since is asked again.
`share_to=<name>#<digest>` from Move to space… and Make shared…, which showed that name's question, is the name and the yes at once, while that name is still one they offer.
A refusal comes back with `rename_name` too, the refusal said again from the name.

### Note routes

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/notes`              | Auto-generated index of all notes, newest first, with a filter box (`?q=`) that searches notes only |
| POST   | `/api/notes`          | Create a new note (`<timestamp>_<slug>.md`); returns `{ slug }`. |
| POST   | `/promote/<slug>`     | Move a note to the wiki (see Notes → Move to wiki): fields `folder`, `name`, `keep_date`, `link_from`, `confirmed`; redirects to the new page, or back with `?promote_to=…&promote_link=…`, the refusal or the question said again from them |
| POST   | `/append/<slug>`      | Append a note to a page as a section (see Notes → Append to page): fields `page`, `heading`; redirects to the section, or back with `?append_page=…&append_heading=…` (the page view says the refusal again from them) |

### Search and the page list

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/search?q=...`       | Full-text search results page (up to 50, with a count; `&unlinked=1` as for the API) |
| GET    | `/api/search?q=...`   | JSON search results (used by the search UI); its parameters below |
| GET    | `/api/page-preview/<slug>` | `{ title, html }`: a page rendered for the search modal's preview pane (heading ids as `data-pid`, no task list embeds) |
| GET    | `/api/page-preview/<slug>?card=1` | `{ title, where, sign, text, section, changed }`: the same page as a link's preview card, plain text; see below |
| GET    | `/api/pages`          | JSON list of all existing page slugs (for wikilink hints) |
| GET    | `/api/mentionable`    | `{ names }`: the users a text can name with `@name` so that they are told, A–Z, without who asks: with `?page=<slug>` who reads that page, without it who a task can be given to. Empty for a page the asker doesn't see and for a visitor (Mentions in the editor in `docs/spec/editor.md`) |
| GET    | `/api/pages-list`     | The search modal's page list: each page the user sees, plus the built-in entries; not for a visitor (Page List in `docs/spec/navigation.md`) |

`/api/search` takes `&unlinked=1`: only pages nothing links to, no tasks;
`&notes=1`: only notes (Notes page's filter; then `limit` goes up to 1000);
`&limit=N` (default 15, max 100).
The header `Zone-Search-Part: 1`: a part of the wiki the asker sees couldn't be read, so results may be missing, or in `/api/pages-list` links in its counts; no header where all could (A search that leaves something out in `docs/spec/search.md`).

`/api/page-preview/<slug>?card=1` renders nothing and answers plain text (`pageCard`, `go/internal/web/linkcards.go`), refused wherever the page's preview is, and in sharing mode for every page, with the 404 of a page that isn't there:

- `where`: the names of the folders the page is in, its space's first, as its breadcrumb says them.
- `sign`: that space's, by which the card draws it before `where`: `private` or `people` (`PlaceSign`), never read out of a title; left out for the main space's.
- `text`: the page's tldr, else its first paragraph (`render.Opening`), cut at 300 characters: at the last space among them, or in the middle of a word where that would leave less than half.
  Headings, lists, tables, quotes, code and images are passed over; a link gives its words and never its target, a bare address its host, and an embed or a `[[task:…]]` nothing.
- `&section=<a heading's id>`, the id the page gives it: `section` is that heading, its embeds left out, and `text` the section's first paragraph, never the tldr; without such a heading, the page's card.
- `changed`: when the page last changed, as the page says it ("3 days ago").
- `text`, `section` and `changed` are left out where there is none.
- A card, a page's or a task's, and its refusal are sent with `Cache-Control: no-store`: the same address answers by who asks.

`/api/pages-list` gives each page with `slug`, `title`, `links` (backlinks), `private`, `group`, `note` (a note: the search modal's Notes filter), `mtime`, `created`, `edited`, plus the built-in entries (Changes, Deleted Pages with git; Tasks, Notes).

### History and changes

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/history/<slug>`     | A page's saved versions, newest first (only when git is enabled; see Version history) |
| GET    | `/revision/<slug>/<sha>` | A page as one save left it (read-only), with ← Older / Newer → and Restore |
| GET    | `/diff/<slug>/<sha>`  | What one save changed in a page; with `?since=<sha>`, an older version of the page, what all the saves after that version changed together, as one diff (Updates' **What changed** for a watched page that changed several times); a `since` that is no older version of the page is left out of account |
| POST   | `/restore/<slug>/<sha>` | Restore a page to a prior version; creates a new commit |
| POST   | `/restore-deleted/<slug>/<sha>` | Deleted Pages' Restore and a deleted page's prompt: `<sha>` the commit that deleted the page or moved it away, the page's last version before it restored |
| GET    | `/changes`            | Changes: the wiki's commits, newest first, each as its reader may see it; `?user=`, `?assistant=1`, `?under=`, `?since=`, `?watched=1`, `?n=` (git only; see Version history) |
| POST   | `/changes/undo`       | Undo changes: `sha` (one, or several: an assistant's run of work), `back` (the list's address); see below |
| GET    | `/guide-proposals`    | Proposed changes of guides: those an assistant proposed that the asker may confirm, each whole; 404 for anyone else and in sharing mode (Confirming it in the browser in `docs/spec/users.md`) |
| POST   | `/guide-proposals/confirm` | Confirm the proposal `id`: its text is written to its guide; back to the page, which says so, or the page with the reason (404 no longer there, 409 can't be confirmed, 413 its page is too large by now to compare) |
| POST   | `/guide-proposals/dismiss` | Dismiss the proposal `id`, or one that can't be read by `who` and `page` |
| POST   | `/watch`              | Watch a page (`page`) or a folder (`folder`), or with `on=0` no longer; back to `back`, else the page (Watching pages in `docs/spec/navigation.md`) |
| POST   | `/watch/read`         | Mark all read: every watched page's news is read, no guide's (`/updates/read`); back to `back`, else the watched changes |
| GET    | `/page/_deleted`      | Auto-generated list of pages deleted from git history, with one-click restore (git only) |
| GET    | `/uncommitted`        | Uncommitted Changes: the files changed since their last commit that the user sees (git only; 404 without); a file moved by hand with `git mv` and not committed is two rows, its old name and its new one, as the history's `Unversioned` lists them (git status `--no-renames`), and so it is for a write that commits what is pending first (`KeepPendingPages`); only the spaces the user sees are asked, and where one of those can't say it is 500 with `MsgPartUnread` (a folder in one that git can't open, or a file it can't look at, is said under the list by no name, the log says which, and Commit all is refused); in sharing mode the files not for sharing are a number (Files not for sharing in `docs/spec/navigation.md`) |
| GET    | `/diff-uncommitted/<slug>` | What a page's uncommitted change is, against its last commit, asked of the store by the page's name (`PagePathKey`): on the SQLite store, which lands every write whole, "(no changes)"; 404 for a page that isn't there or a wiki without a history |
| GET    | `/api/uncommitted`    | JSON `[{ slug, title, filepath }]`: the uncommitted files the user sees (the status badge's count), in sharing mode none not for sharing; 500 `{ error }` where git can't say which they are (as `/uncommitted`; git's words in the log alone), never an empty list; what lies in a folder git can't open is left out untold here, as `/uncommitted` says it |
| POST   | `/api/commit-all`     | Commit every file the uncommitted list shows or counts (in sharing mode no page not for sharing) that the user may commit, each in its own commit; `{ committed, files }`, a file not for sharing in the number alone (400 without git; 500 `{ error }`, nothing committed, where a space the user sees can't be looked at: git can't say which files are uncommitted there or can't open a folder or look at a file in it, or whether the user sees one of them can't be read (its tasks, for a file waiting for a new task any space's tasks, in sharing mode the page itself); or where the file that says whose a space is, or their folder, can't be read, so that one of theirs may be missing. Every space is looked at before the first commit (`CommitAllFiles` in `go/internal/content/commitall.go`); the words name no space, the log says which. The lists above show what is left) |
| POST   | `/api/commit-file`    | Commit one: body `{ filepath }`; `{ success: true }`, 400 for a file that isn't uncommitted, 403 for one the user may not write, 500 where git can't say which are uncommitted in the part of the wiki the file lies in (no other is asked), or, for a file it doesn't list, where it can't open a folder the user sees |

Version history is in `docs/spec/rendering.md`.
`POST /changes/undo` makes the pages the changes touched as they were before them, in one commit, and goes back to the list with the commits alone, the undo's (`?undone=<sha>`, whole, with `@<space>` where it is kept in a space's store) or the changes not undone (`?undo_refused=<sha>`…, each the first 12 of a git id with the space kept, `3f2a9c1d0e4b@dev`, or of a text that is no version; `pages.UndoRefusedNames`; with `refused=<code>` where only the landing knew why, `landingRefusals`), and the list says what was done or why not again from them (`UndoneSaid`, `CheckUndo`), of commits the reader sees all of (where that check fails, the landing's refusal, or that nothing was changed: `undoRefused`), what was done only while the undo is the newest change the list shows and the reader's own (Zonewiki committed it in their name, Commits in `docs/spec/users.md`; it points to that row's Undo); no words of the address are shown.

### Uploads

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| POST   | `/api/upload`         | Upload a file (multipart, `file`); returns `{ url }` for insertion into markdown (the file's name percent-encoded): relative from the page's file for a file kept with its `page` (`_assets/a.png`, `../_assets/a.png`; Relative links to uploads in `docs/spec/rendering.md`), the address for a task's file or none; its fields below |
| GET    | `/uploads/main/<file>` | An upload of the main space, the same file as `/_assets/<file>`, for who is in the main space (a public wiki's visitor too: the one `/uploads/` route in `visitorRoutes`) |
| GET    | `/uploads/<space>/<file>` | An upload of a space, `<space>` as an address names it (`AddressedFolder`, exactly as spelled): `~<user>` a personal space's (the `~` as written or `%7E`), `~<user>/<name>` a private space's, a made space's name; the same file as the older address below, for who sees the space only |
| GET    | `/uploads/_tasks/<id>/<file>` | A task's file, the same as `/_tasks/files/<id>/_assets/<file>`, for who sees the task only |
| GET    | `/uploads/_tasks/<id>@<space>/<file>` | The file of the task of that id in that space (`dev`, `~/alice/journal`: its slashes as they are), for who sees that one only; 404 for anything else, never another space's |
| GET    | `/view/<an upload's address>` | An uploaded HTML file by itself, in a frame as large as the window (An HTML file on a page in `docs/spec/rendering.md`), for who gets the upload; 404 for anyone else and for any other file. `/view/uploads/main/<file>` is the one a visitor reaches |
| GET    | `/_assets/<file>`     | A shared upload |
| GET    | `/spaces/<space>/_assets/<file>` | An upload kept in a user's folder, `~/<user>/home/_assets/` (`<space>` is the personal space's name, `~<user>`, the `~` as written or `%7E`: `AddressedFolder`), for that user only, or in a group's (`<space>` is the group's name), for its members only (404 for anyone else, and for a folder that is no one's; Group pages in `docs/spec/users.md`) |
| GET    | `/spaces/<space>/<name>/_assets/<file>` | An upload kept in a private space's folder, `~/<user>/<name>/_assets/` (`<space>` is `~<user>`), for that user only: 404 for anyone else and for a `<name>` that is no private space of the user's, as for a file that isn't there |
| GET    | `/_tasks/files/<id>/_assets/<file>` | A task's file, for who sees the task only, from the folder of the space of the task of that id they see (404 for anyone else; A task's files in `docs/spec/tasks.md`) |

`POST /api/upload` takes:
- `page`: the page it is for (a private page's are kept in `~/<user>/<space>/_assets/`, a made space's in its folder's); 404 for a page of a place that isn't the user's, naming the folders that are; 403 with why where the user only reads the place, also a task's (moved there while the upload waited too);
- `task`: the task it is for, by its id or as `<id>@<space>` (kept in `_tasks/files/<id>/_assets/` of the task's space's folder; 404, "No such task", for a task the user doesn't see and for an id no task has; 409, in plain text, for an id alone where they see two tasks of it or some of their tasks can't be read);
- `new=1`: that task isn't made yet, `task` being the id its dialog made up: a file for an id no task has is kept for the uploader until the task is made with it (A task's files in `docs/spec/tasks.md`); an upload ticket's upload is never one;
- `unique=1`: a random name (a pasted screenshot);
- `filename`: the name to keep it under; a name already taken answers 409 `{ conflict: true, filename }` unless `overwrite=1` (an MCP token's upload gets a free name instead), and so does one put there or changed between the request's own look and its write (the request rests on the file it saw; a request with `overwrite=1` looks again, so a file uploaded while the user answered the question is written over); a file git takes nothing of is never written over (409 in plain text, with why), any other's bytes stay in the history; a name starting with `.` or holding a control character or a backslash is refused (400); a name the server can't look at (its folder unreadable, a link there) is refused as "can't be written now" (400), nothing written.

Every address of an upload, the `/uploads/` ones and the older ones, is read by one parser (`place.ParseUploadPath`), and its place is named by `Shared.UploadFor`, for who asks: the routes, the bearer match below, `read_file` and a page's Files ask it alike. `main` is no space's name (`SpaceName`), so `/uploads/main/` is the main space's alone, and `_tasks` none either. An address of any other shape (a made space's subfolder, more than a file after `main/`, an empty, `.` or `..` segment, a backslash) or of a space that is no place's (no such user, a private space the user doesn't have, a name only folded to a space's, `Main`) answers 404 as a file that isn't there does, never the main space's file of that name; so does a space or task the asker doesn't see. In sharing mode a file not for sharing, opened by itself, answers "Hidden file" (403; Files not for sharing in `docs/spec/navigation.md`). A visitor of a public wiki asking any other `/uploads/` address is sent to sign in.

`POST /api/upload` and the file routes also take an MCP token as a bearer token in place of a session, and `POST /api/upload` an upload ticket from `upload_file`, which says the file's name and place itself (Files in `docs/spec/mcp.md`).

### Importing pages

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/import`             | The form: what to zip per source, the Space the pages go into, of the spaces you write in, as for `/new` (`for=private`, `for=group:<name>` or `private=1`: where Space starts, as for `/new`, and refused as there), the folder in it, and a zip |
| GET    | `/import?id=<id>`     | The report of the user's waiting import, with Import and Cancel, as its upload's conversion made it (no second one); while the work on the zip goes on, how far it is; another's, or one gone, 404 |
| GET    | `/import/progress?id=<id>` | How far the work on the user's upload is, as JSON: `{step, done, total, unit}`, then `{report}`, its address, or `{error}` with the refusal's status; another's, or one gone, 404 |
| POST   | `/import`             | The upload (multipart: `file`, `folder`, `for`, the main space's `main`, or `private`; neither is the main space, an empty `for` alone no Space chosen, a 400): unpacked to wait, and answered with a 303 to `/import?id=<id>`; a refusal answers the form again with why and the Space picked chosen, or none, so that the browser asks for one, where that can't be offered or isn't known (a zip too big before its Space is read, an Import refused): never another. Sent with `Accept: application/json` (the form's script), `{"report": "/import?id=<id>"}`, or `{"error": why}` with the refusal's status |
| POST   | `/import/apply`       | Import (`id`): the waiting import written, in one commit; 303 to the folder's index page |
| POST   | `/import/cancel`      | Cancel (`id`): the waiting import removed, or the work on its zip stopped; 303 to `/import` |

Only who may write reaches them (403 for a viewer, the login page for a visitor), and a waiting import answers only its uploader: another user's `id`, or one past its hour, is 404.
`POST /import`'s body may be upload-max and 64 KB for the form's fields; Import runs under the page lock (`writesPages`).
What a user sees, the report and the waiting folder are in Importing pages in `docs/spec/editor.md`.

### Private and group pages

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/private`            | Your private home `~/<you>/home/index` (made on the first visit); 404 for a visitor and a viewer, who have none |
| GET    | `/private/{space}`    | The home of your private space of that name, `~/<you>/<name>/index` (made on the first visit); 404 for a name you have none of, another user's too |
| GET    | `/spaces`             | Your spaces, the main one first; the listed spaces you aren't in, by name, title and owners; the form that makes one, Manage… and Leave…; for an admin every space, the folders at the wiki's top that are no space (Making and managing a space in `docs/spec/users.md`); 404 for a disabled user and to who is no user (`noGroupsHere`) |
| POST   | `/spaces`             | Make a space (name, title, members); a taken name is throttled. With `for=me` (Only me) a private space of yours (name, title; members not read), its name checked against your own private spaces alone and not throttled |
| POST   | `/spaces/private/{space}/title` | Your private space's title, your personal space's with `home` as the `{space}`; 404 for a name you have none of, another user's too; 403 to a viewer (Private spaces, The personal space's file in `docs/spec/spaces.md`) |
| POST   | `/spaces/private/{user}/{space}/end`, `/restore` | Closing your private space, everything in it kept (under the page lock), and reopening a closed one, yours or, by an admin, another user's; both asked first, `confirmed` the yes; 404 for anyone else, for a name there is none of, and for a private space's file as the `{space}` of a made space's route (`~<user>%2F<name>`) (A private space closed in `docs/spec/spaces.md`) |
| POST   | `/spaces/{space}/delete`, `/spaces/private/{user}/{space}/delete`, `/spaces/private/{user}/delete` | Deleting for good a closed space, a closed private one or a removed user's, and a removed user's home (under the page lock): asked first, `confirmed` the yes and `typed` the word the question asks for; another word answers 400 with the question again, a yes to an older question the new one; 404 for who may not and for a space that isn't closed (A space deleted for good in `docs/spec/spaces.md`) |
| POST   | `/spaces/{space}/members`, `/title`, `/leave`, `/end`, `/restore` | Its member list (`members`, and `was`, the list the form was opened with: 409 where the space has another by now; asked first where it takes it from or shows it to anyone), its title, leaving it, closing it (asked first), reopening a closed one (asked first) |
| POST   | `/spaces/{space}/listed` | Marks it listed (`listed=yes`) or not, by its owners alone, while `listed-spaces` isn't `no` (A listed space in `docs/spec/users.md`) |
| POST   | `/spaces/{space}/ask` | Ask to join: tells the owners of a space listed to the asker who asks, then back to Spaces (`?asked=`); else not found, as for no such space (A listed space in `docs/spec/users.md`) |
| GET    | `/groups`             | Your groups: those you are in and those you own, with who is in each; the form that makes one, and Manage… for those you own; more for an admin (below); 404 for a disabled user and to who is no user (`noGroupsHere`) |
| POST   | `/groups`             | Makes a group (`name`, `people`): you are in it and own it; refused for a name that is taken, 403 for a viewer |
| POST   | `/groups/includes`    | What a group includes (`group`, `includes`: groups there are; `id`, `was`: the group and what it included when the form was opened, each group with its id, 409 where that isn't so any more); with `new=1` and no `id` or `was` it makes a group of groups; admins only, 404 for anyone else |
| POST   | `/groups/<group>/people` | Who is in the group by name, and its owners (`people`, `owners`; `id`, `was`, `was-owners`: the group, its people and owners when the form was opened, 409 where that isn't so any more: A form open while its group changes in `docs/spec/users.md`), for its owners and admins; 404 for anyone else |
| POST   | `/groups/<group>/rename` | The group's new name (`name`; `id` as for people): the settings and every space's member list that names it follow; nothing moves (A group renamed in `docs/spec/users.md`); for its owners and admins, 404 for anyone else |
| POST   | `/groups/<group>/remove` | Ends the group (`id` as for people), for its owners and an admin: its name leaves its people and every space's member list; a group has no pages, so nothing else is asked (A group ended in `docs/spec/users.md`) |
| POST   | `/groups/<group>/leave` | Whoever asks is no longer in the group: its name goes from their groups (a group named on them that has owners and that they don't manage; 404 otherwise) |
| GET    | `/groups/<group>`     | A made space's home `<name>/index` (made on the first visit of someone in the space who may write); 404 for anyone not in it (A group's home in `docs/spec/users.md`) |

For an admin `/groups` also lists every other group, what each includes, the form for a group of groups and the folders no one sees (Groups in `docs/spec/users.md`).
After a change the page says what was done (`?done=…&group=…`: the group's people, who is no longer in it), to who sees that group's people on the page anyway: who is in it, its owners and an admin.
To anyone else such a link says nothing, not even that there is such a group (`groupsDone`).

`POST /spaces/<space>/end` (Close…) and `POST /spaces/<space>/restore` (Reopen…) take `confirmed`, the yes to their question (A space closed in `docs/spec/users.md`). `POST /spaces/<space>/archive` takes `archived=yes`, or `no` to unarchive it (A space archived in `docs/spec/users.md`).

### Share links

There only while `ZONE_SHARE_LINKS` is on; off, each is an address of no route.
What they show, to whom and until when: Share links in `docs/spec/security.md`.

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/share/<token>`      | What the link shows, no login needed: its page, or a folder's start, the folder's `index` with the list of its other pages |
| GET    | `/share/<token>/page/<name>` | A page of a shared folder, named from the folder on (`days/one`); a page's own link has none |
| GET    | `/share/<token>/file/<name>` | A file that a shared page shows, as it was uploaded; `?on=<name>`: the folder's page that shows it |
| POST   | `/spaces/<space>/links` | Make a link to `target`, a page's slug, or with `folder=1` a folder's, for `days` (7, 30 or 90); answers with a piece of HTML for the dialog, which alone ever has the address |
| POST   | `/spaces/<space>/links/<id>/revoke` | End the link of that ID: `{"ok": true}` once it is written |

The first three answer one and the same 404 for every link, page and file they don't show, and 503 where it can't be told (What a share link answers in `docs/spec/security.md`).

The two POSTs want a session, as every write, and `<space>` is the space the page or the link is in.
Where no link is made, the answer says why: 403, in the words of any refused write, for who sees the page or folder and doesn't write there; 400 for other days, a guide, a page not for sharing, a whole space or a folder with no page to show; 409 with 50 open links in the space; 429 after 10 made in an hour.
A link whose page or folder can't be shared any more by the time of the answer, or not by its maker, is revoked again: 409, or 500 where it isn't known to be revoked.
For a page or space the asker isn't told of, one that isn't there, or a `<space>` that isn't the page's, it is 404, and in sharing mode too.
Revoking is 404 for who may not and for no such link alike, and 500 where it isn't known to be done.

### Signing in and accounts

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET, POST | `/login`           | The login page and its form (`username` and `password`); `?next=` the local address to go to after, a GET's query kept (A redirect goes only to Zonewiki's own paths in `docs/spec/security.md`); wrong passwords are throttled (429); before the naming, the gate's answer (`/setup`) |
| POST   | `/logout`             | Sign out: the session ends wherever a copy of its cookie is (`.zone/signed-out`); redirects to `/login` |
| GET, POST | `/setup`           | First run: a wiki not named yet, wherever it is reached from, names its first user here, then is signed in (First run in `docs/spec/security.md`); until then nothing but `/setup`, `/public/`, `/api/health` and `/logout` answers; once named, a redirect to `/` |
| GET, POST | `/signup`          | Sign-up (`email`): mails a link that makes the account (Sign-up in `docs/spec/users.md`); 404 while sign-up is off, a redirect to `/` for whoever is signed in |
| GET, POST | `/password/forgot` | Forgot your password (`who`: a name or mail address): mails a reset link to that user's confirmed address, the page the same whoever it names (Forgot your password in `docs/spec/users.md`); 404 without mail or `base-url` (before the naming the gate answers first), a redirect to `/` for whoever is signed in |
| GET/POST | `/welcome/<token>`  | An invite or reset link's page: choose a password, once (no login needed) |
| GET, POST | `/password`        | Change password: whoever is signed in sets a new one, with the one they have (Signing in in `docs/spec/users.md`); 404 to who is no user of the settings (`passwordOwner`) |
| GET, POST | `/appearance`      | The settings pages' **Appearance** tab: light or dark for this browser. POST takes `theme` (`light`, `dark`; anything else is Automatic), sets or clears the cookie `zone-theme` and goes back to the page; it writes nothing, so a viewer may too (Light and dark in `docs/spec/rendering.md`) |
| GET, POST | `/notifications`    | The settings pages' **Notifications** tab: your mail address, and under **Mail me when** a box a kind of mail. POST saves one box, `on` or `off` with its kind (`assigned`, `mentioned`, `comments`, `digest`), or with `all` the whole choice: `mail` once for each kind ticked, the others are off; anything else is a 400; kept with your watches, no password, no commit (Notifications in `docs/spec/users.md`); 404 where the wiki sends no mail, or for who is no user of it |
| POST   | `/email`              | Your mail address set (`email`, `password`) or removed (`remove=1`), with your password; it waits until confirmed (Mail addresses in `docs/spec/users.md`) |
| POST   | `/email/resend`       | Mails the confirmation link for the address that waits again; 404 when none does |
| GET, POST | `/email/confirm/<token>` | The link's page: GET shows whose address it confirms, POST confirms it; 404 for a link that doesn't work for who is signed in |
| GET    | `/usage`              | Usage: how much the wiki is used, as counts a day, for admins; 404 for anyone else (Usage in `docs/spec/users.md`) |
| GET    | `/admin`, `/admin/users` | The admin page, for admins (Managing users in `docs/spec/users.md`): `/admin` opens its first tab, Users; 404 for everyone else |
| POST   | `/admin/users/<name>/role`, `/groups`, `/disable`, `/enable`, `/remove`, `/reset`, `/revoke`; `/admin/users/invite` | The Users tab's changes, admins only (404 for anyone else); `/groups` takes `groups` and `was`, those the user was in when the page was opened, each with its id (A form open while its group changes in `docs/spec/users.md`; 409 where they are others by now) |
| GET    | `/admin/wiki` | The admin page's Wiki tab: the wiki's timezone, and what time it is there (The wiki's timezone in `docs/spec/users.md`), whether owners may list a space (A listed space there), the editor a page opens in (Choosing the editor in `docs/spec/editor.md`), and the wiki's guide to edit, or write, with that a change of it waits (Finding a guide in `docs/spec/users.md`); 404 for everyone but admins |
| POST   | `/admin/wiki/timezone` | Sets it (`timezone`: a name as `Europe/Vienna`; empty: the server's again); a name that is no timezone is a 400 and the page again |
| POST   | `/admin/wiki/editor`  | The editor a page opens in for who hasn't chosen (`editor=visual` sets `editor = visual`; `markdown`, the default, unsets it; another value a 400, the file untouched); redirects to `?done=editor` |
| POST   | `/admin/wiki/listed-spaces` | Whether owners may list a space (`listed=yes`: on, the default, which unsets `listed-spaces`; without it `listed-spaces = no`) |
| POST   | `/admin/users/<name>/email` | An admin sets a user's mail address (`email`; empty: none), not confirmed until its owner did (Mail addresses in `docs/spec/users.md`) |

`/setup`'s form has `username` (required), `password` and `again`; a form that won't do is 400.

### Assistants

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| POST   | `/mcp`                | MCP server for LLM clients (`docs/spec/mcp.md`). GET/DELETE → 405. |
| GET    | `/assistant`          | Connect an assistant: the MCP token of whoever is signed in and their token that only reads, made and revoked in the browser (`docs/spec/mcp.md`) |
| POST   | `/assistant/token`, `/assistant/revoke` | Make a new token (with the password again; shown once) or take it away |
| POST   | `/assistant/connections/<id>/revoke` | End one of your assistants' connections (OAuth) |
| POST   | `/assistant/connections/<id>/change` | Change what one of them may do and see (Allow's choices): less without the password, more only with it |
| GET    | `/.well-known/oauth-protected-resource`, `/.well-known/oauth-protected-resource/mcp`, `/.well-known/oauth-authorization-server` | OAuth metadata for MCP clients (no login; 404 with `mcp-oauth = no`; before the wiki is named the gate answers first, a `GET` with a redirect to `/setup` (First run in `docs/spec/security.md`); Connecting with OAuth in `docs/spec/mcp.md`) |
| POST   | `/oauth/register`, `/oauth/token` | An MCP client registers, and turns a code or a refresh token into tokens (no login, any origin) |
| POST   | `/oauth/revoke` | An MCP client's disconnect: the token it sends ends its connection (no login, any origin) |
| GET, POST | `/oauth/authorize` | An assistant asks to connect: whoever is signed in allows it, with their password, or denies it |

### Zonewiki itself

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/public/<file>`      | Zonewiki's browser code, styles and vendored libraries, as they are in `public/` or the binary's copy of it (What the binary holds in `docs/spec/deployment.md`; no login needed); `/public/<stamp>/<file>` the same, kept by the browser for good under today's stamp (How the browser keeps its code there) |
| POST   | `/api/report`         | A problem report (multipart: `text`, `reply`, `context`, `picture`), mailed to whoever runs Zonewiki; only there with `ZONE_REPORT_TO` (Reporting a problem in `docs/spec/navigation.md`) |
| GET    | `/api/version`        | `{ version, build }`: Zonewiki's version and build (see Version in `docs/spec/deployment.md`) |
| GET    | `/api/health`         | `{ ok: true }`, or 503 `{ error }` while the settings file's last change wasn't taken (Reloading in `docs/spec/users.md`); no login needed, for `zonewiki health` |
| GET    | `/help`               | Help: Zonewiki's manual, its contents first (see Help below) |
| GET    | `/help/<page>`        | A page of the manual (`docs/manual/<page>.md`) |
| GET    | `/help/spec`, `/help/spec/<name>` | The spec's list, and a spec file (`docs/spec/<name>.md`), where the manual links for the full rules |
| GET    | `/help/screenshots/<file>.png` | The screenshots the manual shows (`docs/screenshots/`) |

`/api/health` gives the error itself only to someone signed in on a named wiki, else (and before the naming, to everyone) a pointer to the log, as it may name users.

### Help

Zonewiki's manual, `docs/manual/`, is written for users: how to do things, in what they see and click, with links to the spec for the full rules.
`/help` shows it in the browser (`go/internal/web/help.go`, `help.html`), as a page is shown: the document's `#` heading as its title, its headings on the right on big screens, and at its end the pages before and after it.
The reading order is the contents' (`docs/manual/README.md`): the pages in the order its links name them, then any it doesn't name.
Links between the docs are written for the files (`tasks.md#views`, `../spec/users.md`, `../screenshots/page.png`, as they read on GitHub) and pointed at `/help/…` when shown.
It is linked from the user menu, the search modal's page list (Help, beside Tasks and Notes) and the shortcuts dialog (`?`).
Everyone who reaches the wiki reaches it, a public wiki's visitors too: it holds nothing of the wiki's.
The docs are the checkout's, or the binary's own copy of them (What the binary holds in `docs/spec/deployment.md`), so a binary run on its own has Help too;
with `--docs` naming a folder without them, `/help` says they aren't installed.

`zonewiki manual DIR` writes the same documents out as HTML fragments for a website (zonewiki.com's `/docs`): each document's body without a page around it, the links between them relative, the screenshots, and `pages.json` listing them with their titles in reading order.
The manual is also what `zone_help` searches first (`zone_help` in `docs/spec/mcp.md`).

A change users see updates its manual page in the same commit, as it updates the spec (`AGENTS.md`).
`tests/test_help.py` checks that every link in the manual leads to a document, a heading or a screenshot that is there.

### The tasks page and lists

| Method | Path                  | Description                                     |
|--------|-----------------------|-------------------------------------------------|
| GET    | `/updates`            | Updates: what is new for you, a section a kind: the pages that mention you, the guides that changed, the pages you watch that changed, and its Tasks section, which is the task app with the tasks that have news (Updates in `docs/spec/navigation.md`); in sharing mode and for a visitor a redirect to `/`. With `?rows=1` the mentions', the guides' and the watched pages' sections alone, as HTML without the page around them (an open Updates asks for them again) |
| POST   | `/updates/read`       | The mentions of you on the pages named (`mention`, once a page), the news of the guides named (`guide`, each `<sha>@<slug>`: up to that change, and nothing where it isn't one of a guide with news for you) and of the watched pages named (`watched`) are read, without the pages opened (Mark read and Mark all read on Updates, which names every row); with none named, 400 and nothing is read. Your own, no commit; 204, 404 for who has no Updates, or 500 where it can't be kept, or what changed isn't known yet |
| POST   | `/updates/unread`     | The mentions (`mention`), guides (`guide`, as `/updates/read` takes them) and watched pages (`watched`) named are news again, as they were (Mark unread and Undo on Updates): only what `/updates/read` read, within a day; anything else is left as it is. 204, 404 for who has no Updates, or 500 where it can't be kept |
| GET    | `/tasks`              | The built-in tasks page (`tasksPage()`): every open task, or a list, the Inbox or My tasks; see The tasks page, below |
| POST   | `/tasks/rename`       | Rename a task tag (fields `tag`, `new_name`, `merge`; the Rename tag… dialog of `/tasks?tag=<tag>`, Renaming a tag in `docs/spec/tasks.md`); see below |
| POST   | `/tasks/new-list`     | Make a task list, pinned for who makes it (fields `name`, `for`: empty for everyone, `group:<g>` for a group of theirs, `private`, `private:<space>` for a private space of theirs; `pin`: `0` leaves it unpinned); see below |
| POST   | `/tasks/rename-list`  | Rename a list (fields `list`, `new_name`; its Rename… dialog): its tasks, the pins and the pages' embeds and links follow; see below |
| POST   | `/tasks/delete-list`  | Delete a list (fields `list`, `to`, `close`, `confirm`; its Delete… dialog); see below |
| POST   | `/tasks/share-list`   | Make a private list shared, its tasks with it (fields `list`, `for`: empty for everyone, `group:<g>` for a group of theirs, `confirm`: the yes to its question; its Make shared… dialog); a refusal or the question back to the dialog (`&share_for=…`) |
| POST   | `/tasks/list-for`     | Move a shared list to everyone or to a group (fields `list`, `for`; its Change… dialog, beside Who sees it, its owners'; A group's lists in `docs/spec/tasks.md`); see below |
| POST   | `/tasks/pin-list`     | Pin a list for the user (last), put its pill first, or unpin it (fields `list`, `pin`: `1`, `first`, `0`); with `view=all` the line All tasks in their sidebar (`1`, `0`); see below |
| POST   | `/tasks/mine-unassigned` | Show a shared list's unassigned tasks in the user's My tasks, or no longer (fields `list`, `show`: `1`, `0`); see below |
| POST   | `/tasks/follow-list`  | Follow a shared or group's list, or no longer (fields `list`, `follow`: `1`, `0`; Following a list in `docs/spec/tasks.md`); redirects to the list |
| POST   | `/tasks/pin-order`    | The user's pinned lists in another order (the list switcher's pills dragged, or the sidebar's edit mode); 204, or with `drawn=1` as `/tasks/pin-list` |

#### The tasks page

`/tasks` shows the full main tasks (every open task, whatever list it is in), independent of the wiki's pages.
Every link to "the tasks" goes here (the Tasks module links without a task list home, search results, Linked tasks, `g a`).

- `?list=<address>` shows that list instead (its address: `todo` the main space's, `recipes/todo`, `private/todo`; A list's address in `docs/spec/tasks.md`), with its own tabs and settings (the tab it opens on, keep, …),
  and the pages that embed the list as its Backlinks (under the list).
- `?list=inbox` shows the Inbox, the tasks in no list, your own (Lists → The Inbox in `docs/spec/tasks.md`; `?list=none` too).
- A name no list has shows a line that says so (404).
  Where the lists of a space the asker sees can't be read, a plain name, or one with that space in it, may be one of those: "A part of the wiki you see couldn't be read" instead (500, `MsgPartUnread`), which names no space.
- A list is shown also where the pages of a space the asker sees can't all be listed: a line in the place of its Backlinks says that; where one page or folder alone can't be read, the line stands above them (Backlinks, below).
- `?list=mine` shows My tasks, your home view, as one task app (Lists → My tasks in `docs/spec/tasks.md`; in a wiki without lists a redirect to `/tasks` with the rest of the query: the tab, the grouping, the filter); to a viewer, who has none, All tasks.
- `?list=all` shows All tasks, as `/tasks` does.
- `?mine=1`, the address of before (bookmarks, mails already sent), redirects to `?list=mine`, the rest of the query kept.
- `?updates=1` redirects to `/updates`: Updates was a view here until it became a page of its own.
- `?view=`, `?task=`, `?tag=`, `?search=`, `?new=1` work as for any embed.

On a phone the list switcher sits above the heading: My tasks, the Inbox and the pinned lists as pills, the others and All tasks under More; this view's is the current one.
Where the sidebar's names stand beside the page the lists are lines there instead, under Lists (The lists in the sidebar in `docs/spec/tasks.md`).
The heading reads "All tasks", "My tasks" or "List: <name>".

#### The list forms

Each form goes back to its dialog when it refuses or asks, with what names its subject in the address (the name, the list, the place), never a message: the page says the refusal or the question again from those (`listMenuOf`), so no words of a link are shown beside a dialog's button.
A question's yes is `<name>#<digest of the question's text>` (`shared.ConfirmValue`), put again before the change: a yes to another name, or to a question changed since, asks again.

- `/tasks/rename` redirects to the new tag's view (`kept=1`: tasks or pages the user only reads keep the old tag; `kept_tabs=<how many>`: so many filter tabs and tags of new tasks do; both said there); a refusal back to the dialog (`?tag=…&rename_name=…`); a name in use offers the merge, `merge=<name>#<digest>` (`tagRenameAsk`).
- `/tasks/new-list` comes from the New list… dialog of `/tasks`, and from Create under an embed of a list that isn't there (Lists in `docs/spec/tasks.md`).
  It makes an entry in the lists' registry, then redirects to `/tasks?list=<name>` (with `unpinned=1` where it was made without its pin, which the list's view then says, while it has none); a name that won't do goes back to the dialog (`/tasks?newlist_name=…&newlist_for=…`).
- `/tasks/rename-list` redirects to the list by its new name, a refusal back to the dialog (`?list=…&rename_name=…`).
  A rename, a delete, a share or a move that was saved in part or not committed is a 500 in the task API's words (`landingSaid`), never sent back to a dialog of a list that may be no more.
  A move or a delete left in both places, or refused for a file git ignores, is a 409 that says so (A move that stopped or was cut off in `docs/spec/spaces.md`), not sent back either.
- `/tasks/delete-list`: the list's tasks go to the list `to` names or to none, its open ones closed as won't do with `close`; it redirects there, a refusal back to the dialog (`&delete_to=<list>`, with `&delete_close=1` for the box), a question too (open tasks there would be with someone who doesn't see it; `confirm=<list>#<digest>` goes on).
- `/tasks/list-for`: `for` is `group:<g>` (a group of theirs) or empty for everyone; the list's entry and its tasks' files go to that place.
  A refusal goes back to the dialog (`&for_to=<for>`), and so does a move that would take open tasks out of their assignees' sight, which goes through with `confirm=group:<g>#<digest>` (`everyone#<digest>` for everyone); who is no owner gets 403.
- `/tasks/pin-list` pins or unpins a list for whoever asks (`pin`: `1`, `first`, `0`), in their own registry; it redirects to the list, or with `drawn=1` answers the sidebar's section Lists as HTML, on `/tasks` (`at`) the row of pills too, for the view `place` (a refusal as `{error}`; Pins in `docs/spec/tasks.md`).
  `shown`, repeated, names the lists ticked on the page, which are pinned with it while the user never chose; a change without it has those with a line.
  Where that first pin can't be told, or the user's registry can't be read, it says so: a 503 in plain text, with `drawn` a 500.
- `/tasks/mine-unassigned` is whoever asks' own choice, kept in their own registry as a pin is (Show unassigned in My tasks in `docs/spec/tasks.md`); it redirects to the list, and a private list or another `show` is a 400.
- `/tasks/pin-order` takes every field `list` a ref, in the order wanted; the pinned ones among them come first, then the rest as they were, nothing is pinned or unpinned; a pin whose list the user doesn't see just now stays at its place in the row (Dragging the pills in `docs/spec/tasks.md`); `shown`, `drawn`, `at` and `place` are as for `/tasks/pin-list`.

## Task API

The JSON routes the task app and the editor call.
A task's fields, views and lists are in `docs/spec/tasks.md`.

| Method | Path                   | Description                                     |
|--------|------------------------|-------------------------------------------------|
| GET    | `/api/tasks`           | JSON list of all open tasks; the scope a view loads, below; the `Zone-Tasks` header is the word of the tasks answered |
| POST   | `/api/tasks`           | Create a task; returns JSON task object (201). |
| GET    | `/api/tasks/<id>/card` | `{ title, state, list, text, due, start, closed, today, comments }`: a task as a link's preview card, plain text; see Reading tasks, below |
| PUT    | `/api/tasks/<id>`      | Update a task's fields; see Updating a task, below |
| DELETE | `/api/tasks/<id>`      | Delete a task; returns 204. The task app never calls it (a task is closed undone, not deleted): it is for taking back a task just made. |
| POST   | `/api/tasks/<id>/toggle-check` | Tick or untick a checkbox in a task's description, recording when as on a page; body `{ key, on }` (`key`: the box's, from `/api/render-notes`, as on a page; `on`: ticked or not, as it is to be; 400 without either); returns the task, or 409 with nothing written when no box has the key: the description changed since it was drawn. |
| POST   | `/api/tasks/<id>/comments` | Add a comment (markdown, a line or several) to a task, open or done; body `{ text }`; returns the task (201). See Comments. |
| PUT    | `/api/tasks/<id>/comments/<cid>` | Change a comment's text (its time stays), body `{ text }`, with `was: { at, text }`, as it was read: 409, nothing written, where its text is another by now; one without an id is told by `was`, with the id it is to have as `<cid>` (Who may change a comment in `docs/spec/tasks.md`); returns the task. |
| DELETE | `/api/tasks/<id>/comments/<cid>` | Delete a comment, one without an id with the body `{ was: { at, text } }`; returns the task, with the delete's `undo`. |
| POST   | `/api/tasks/batch-delete` | Delete multiple tasks; body `{ ids: [id1, id2, …] }`; returns 204. Used only to undo an import and the tasks the page editor created. 403 from another user's editor, as `POST /api/tasks`. |
| POST   | `/api/tasks/batch-complete` | Complete/uncomplete multiple tasks; body `{ ids: [...], completed: bool }`; returns JSON array of updated tasks; see below |
| POST   | `/api/tasks/batch-tag` | Add/remove tags from multiple tasks; body `{ ids: [...], add: [...], remove: [...] }` |
| POST   | `/api/tasks/batch-update` | Change fields of several tasks in one commit; body `{ tasks: [{ id, ...fields as PUT takes them, history? }] }`; see below |
| POST   | `/api/tasks/reorder`   | The user's own order of My tasks, or a list's manual order; see Reordering, below |
| GET    | `/api/tasks/due-count` | `{ count, overdue, today, focus, title }`, and `new`: the counts on the Tasks links; see below |
| POST   | `/api/tasks/settings`  | The settings dialog's Save, for an embed, a list or All tasks; `{ok}` or a refusal; see below |
| POST   | `/api/tasks/lists`     | `{name, for}`: make a task list where the page stays, as `/tasks/new-list` does; see below |
| GET    | `/api/tasks/export`    | The tasks a view shows (`?list=`, `?list=mine` for My tasks, `?tag=`, `?assignee=`; none of them: all), open and closed, as a JSON file to save; 500 and no file where some of it the asker sees couldn't be read or, whoever asks, a space's settings file (Export and import in `docs/spec/tasks.md`) |
| POST   | `/api/tasks/import`    | `{file, list, tag, new, also}`: adds an export's tasks to a list; `{added, skipped, ids}`, with `elsewhere`, `private`, `inbox` (went to the importer's Inbox, tagged `imported`) and `unassigned` where they count any, and `kept: true` where the importer may not delete them all again (no Undo; Import tasks in `docs/spec/tasks.md`) |
| GET    | `/api/tasks/headless`  | A hidden task app (the headless embed, without its `<script>` tags), for a page that needs the edit modal (`c t`, the New task button; see Modules in `docs/spec/navigation.md`). |
| GET    | `/api/tasks/closed`    | Closed tasks of `?year=YYYY` (default this year; earlier years come from their archive file); the Closed view's page, below |
| GET    | `/api/tasks/assignable` | `{ users, me, writers }`: the users a task can be assigned to, A–Z, who asks, and by space who writes there, only where not everyone does (Assigning tasks in `docs/spec/users.md`). `users` holds who asks too where they can be assigned, so one user alone gets their own name (the team's doors don't read it: The team's doors in `docs/spec/navigation.md`). |
| GET    | `/api/tasks/closed-years` | `{ years }`: years with closed tasks, newest first, this year always included (Closed's year switcher). `?list=<name>` and `?list=mine` as for the count. |
| GET    | `/api/tasks/closed-count` | `{ count }` of tasks in the Closed view (current year), for its link. `?list=<name>` counts that list's, `?list=mine` My tasks'; without them, every task's (a leftover `?all=1` changes nothing). |
| POST   | `/api/render-notes`    | Task descriptions and comments as HTML (`renderNotes`): body `{ notes: [...], comments: [...] }`, answer the same with HTML, `marks`: where each note's boxes are, and `keys`: each box's key (Checkbox index mapping and A page changed since the view loaded in `docs/spec/editor.md`; see Description in `docs/spec/tasks.md`) |

Comments, Keep tasks and Sections, which the rows and sections here name, are in `docs/spec/tasks.md`.

### A task's id

Wherever a route takes a task's id (`<id>` in the path, `ids`, a batch's `id`, `moves` and `position`, `closed?task=`, `/tasks?task=`), it takes `<id>@<space>` too, the task of that id in that space alone; the space is its key (`dev`, `main`, `~/alice/journal`), its slashes escaped in a path (`%2F`).
A proxy in front that decodes or refuses `%2F` breaks these routes for the private spaces, whose keys have slashes: it is to pass the path on as it came.
Every task is answered with that form as its `id`; `order` (`with=order`) has the bare ids, as it is kept, and an export's file too. An import takes either.
A delete by a bare id they see in two places is refused (409) with both names.
A space there is none of, or one they don't see, is answered as an id no task has.
The upload's `task` takes either too, and is refused (409) by a bare id of two (A task's files in `docs/spec/tasks.md`).
How it is told: Two tasks of one id in `docs/spec/tasks.md`.

### Reading tasks

`GET /api/tasks` reads `_tasks/tasks.json` and each list's `_tasks/lists/<name>/tasks.json`.

- A task that has news for who asks has it as `news`, here and wherever else a task is answered but in an export (News on your tasks in `docs/spec/tasks.md`).
- `?held=a,b`: the lists the page holds, for the `Zone-Tasks` word.
- The header `Zone-Tasks-Part: 1`, here and on `/api/tasks/closed`, `/closed-years` and `/closed-count`: some tasks or lists the asker sees couldn't be read, so the answer may lack some; no header where all could (What each view offers in `docs/spec/tasks.md`).
- `?list=<ref>` (`inbox`, `mine` and `all` among them), `?lists=a|b`, `?updates=1`: those a view of that scope shows (what a task list loads); Updates' are the tasks with news for who asks, the closed ones of this month and the last among them.
- `?with=order`: `{ tasks, order }`, with the open tasks the user gave a place in My tasks, first to last (task ids; `null`: they ranked nothing). A task without a place isn't in it, neither one new to them nor an unassigned one they show there: where those stand is a rule (My tasks' own order in `docs/spec/tasks.md`).

`GET /api/tasks/<id>/card` takes a whole id (a chip's link has it) and answers plain text (`apiTaskCard`, `go/internal/web/linkcards.go`):

- `state`: `open`, `done` or `wontdo`; `list`: the list's address, as the task's chip names it: its space by name (`dev/todo`, `private/shop`), not by title.
- `text`: the first paragraph of the task's notes, as a page's card has it (Search and the page list, above); `comments`: how many it has.
- `due`, `start`, `closed` and `today` (the wiki's day) as `YYYY-MM-DD`; what the task has none of is empty.
- One and the same 404 for a task that isn't there, one the asker doesn't see, one whose file can't be read, and in sharing mode for every task.
- A public wiki's visitor is sent to sign in, as at every task route.

### Updating a task

`PUT /api/tasks/<id>` changes title, tags, due_date, start_date, completed, recurrence via `rec_type`/`rec_interval`/`rec_from`, keep, last_done, wont_do, skip.
`add_tags` and `remove_tags` change the tags the task has as the write reads it, where `tags` replaces them;
case is ignored and a tag there keeps its spelling, but one named in both in two spellings is spelled as in `add_tags`, in its place (one the task doesn't have isn't put on); named the same in both, it is taken off;
a `rec_…` field not sent stays the task's own.

- The two dates are independent: setting one never moves the other.
- `wont_do: true` archives the task without spawning a recurring instance; `wont_do: false` reopens it (removing any skip-spawned instance).
- `skip: true` archives the occurrence as won't-do **and** spawns the next instance.
- `completed: true` on a keep task does not archive it (see Keep tasks).
- `takes_back` makes the write the undo of a closing: `{closed_at, at, event, by, times}`; 409, nothing written, where the task has another by now (The undo of a closing takes back that closing only in `docs/spec/tasks.md`).
- `undo` takes back what another write changed: the `undo` of that write's answer, as it came; what was changed since stays, and the answer names it in `kept` (An undo takes back its own change only in `docs/spec/tasks.md`). The undo of a comment's delete goes in a write of its own.
  The answers of `PUT`, `batch-update`, `batch-tag` and `batch-complete` have it on each task they changed.
- `completed`, `wont_do`, `skip` and `keep` are `true` or `false`, anything else is refused (400, "completed must be true or false").
- `completed`, `wont_do` and `skip` ask for one status: two in one request are refused (400), and so is a closed task's change to another closed status (400, "The task is already done: reopen it first"), nothing written; the status it has already is no error (Won't do and Skip in `docs/spec/tasks.md`).
- A date is `YYYY-MM-DD`, `null` or `""` (none); a month or a day of one digit (`2026-1-5`, and the space before a day of one that strptime's `%Y-%m-%d` takes) is read too and kept padded (`2026-01-05`; `cleanDay`), since every date is compared as text; anything that is no day is refused (400, "Invalid date format, expected YYYY-MM-DD").
- `position` gives the task its place in its space's manual order in the same commit: `"top"`, `"bottom"`, `{after: id}` or `{before: id}` (A position in the order in `docs/spec/tasks.md`); `POST /api/tasks` takes it too, and without it a new task goes on top, as does a task the write moves into another space.
  A `sort_order` sent with a task is left aside: a place is a position or a move (Reordering, below).
  Only an open task has one, and the task named must be open, ranked and of the same space; anything else is refused (400) with nothing written.

### Several tasks at once

`POST /api/tasks/batch-complete` handles recurring spawn/cleanup; keep tasks stay open (see Keep tasks).
With `wont_do: true` the open ones are closed undone instead, as `PUT`'s `wont_do` does one: no next occurrence, a keep task archived too.
With `completed: false`, `takes_back` (`{id: closing}`, each as in `PUT`) leaves those closed anew since, and those it doesn't name, as they are; the answer has them too, still closed.

`POST /api/tasks/batch-update` gives each task its own fields, `add_tags` and `remove_tags` among them (a selection's Start today, the undo of a bulk tag or start).
Status keys (`completed`, `wont_do`, `skip`), `position` and `seen` are refused (400, nothing written; they go in the task's own `PUT`), and so is a task named twice: a second entry would ride beside a move to another space, checked against the space entered, and a move is a write of its own; ids no longer in the tasks are skipped.
It returns the updated tasks.
Where it changed one space's tasks and stopped before another's, it is a 409 that says to make the change again, or, where a task moved too, that it may be in both places (What the answer to a stopped move says in `docs/spec/spaces.md`).
Each change is one task's update (`changeTaskFields`): `was` makes a text changed meanwhile a conflict (409, nothing written), and who a description names now is logged and told.
A change that moves a task to another space without its yes (`confirm`, Moving a task or a list to another space in `docs/spec/tasks.md`) is 409 `{error: the question, confirm: the yes, id: the task}`, nothing written; `PUT /api/tasks/<id>` answers the same without `id`.

### Reordering

`POST /api/tasks/reorder` takes moves, one for each task moved, and answers 204:

| Body | What it does |
|------|--------------|
| `{ moves: [{id, after, before}] }` | Places each task between the two named, in the order the server has (what a list sends; The manual order in `docs/spec/tasks.md`) |
| `{ mine: true, moves: [{id, after, before}] }` | The same in the user's own order of My tasks: each task right after `after`, else right before `before`, else first; no task is written (My tasks' own order in `docs/spec/tasks.md`) |

`after` is the task now before the moved one, `before` the next one after it that didn't move; either may be null, and one of another space counts as null (each space has its own order).
A task without a place is placed where it is shown, on top of its space, before the moves are (`placeUnplaced`).
A body without moves is refused (400).
Nothing else changes an order here: an order sent whole (`order`) and a place as a number (`updates`, a task's `sort_order`) are left aside, since either would put what one browser had over what was ranked meanwhile.

### The due count

`GET /api/tasks/due-count` gives tasks due today + overdue, and tasks in Today, of My tasks (see Modules in `docs/spec/navigation.md`), `title`, the links' tooltip with these counts in words, and `new` when there are tasks someone else gave the user that they haven't touched yet (no key at zero, nor in sharing mode).
The `Zone-Tasks` header is a word that changes with every write of tasks or lists (Keeping lists current in `docs/spec/tasks.md`).
`?places=1` adds `places`, the same counts of each place in the list switcher by its key (`list:<ref>`, `mine`: My tasks, `inbox`: the Inbox; Lists in `docs/spec/tasks.md`).

### Settings and new lists

`POST /api/tasks/settings`: `{page, index, was, set}` rewrites the params of a page's `[[tasks: …]]`, `{list, set}` a list's own settings, `{all: true, was, set}` the settings of All tasks; `{ok}` or a refusal (400, 403, 404, 409, or 503 where a file it needs can't be read: Settings in `docs/spec/tasks.md`).

`POST /api/tasks/lists` is New list… in the dialog that moves tasks to a list (A new list for the tasks in `docs/spec/tasks.md`).
`for` is New list…'s For (`""` or `main` the main space, `group:<space>`, `private`, `private:<space>` one of the asker's private spaces); any other word is refused as a space one isn't in is, and `private: true` (for `"private"`) beside a `for` naming another space is refused.
It answers 201 `{ref, name, private, space, space_title, pinned}` (pinned beside the user's other pins, never as their first; on a wiki with a store per space also `store`, the space its tasks' texts link from; `unpinned`, why, in words for the page, where it was made without its pin), or a refusal.

Both answer an error as every task route does (`tasksRoute`): a refusal `{error}` (400, 403, 409; a 409 of tabs changed meanwhile with `tabs_changed`), a 404, 413 or 507 in plain text, 503 `{error}` where a lists' file can't be read, and 500 `{error}` for a change saved but not committed (The task files in `docs/spec/tasks.md`).

### Closed tasks

`GET /api/tasks/closed` with `?limit=N` is the Closed view's page, `{tasks, total}`: of the scope (`?list=`, `?list=mine`) and the filter field's words (`?q=`), the latest closed first, with `?task=<id>` that task among them (Views → Closed in `docs/spec/tasks.md`).

## The page view

Every page view includes the breadcrumb at the top, and at the bottom Backlinks, Related and Linked tasks.
Where a space the reader sees can't be read, their other pages still open, in the view and the editor: without Backlinks (and their chip) and Related, "The pages linked with this one couldn’t all be read just now, so some may be missing here." in their place, and a link to a page that couldn't be listed is drawn as a link, not as one to a missing page; who doesn't see that space gets the page whole and no such line. The store is asked of such a link only where it leads into a space the reader sees that couldn't be listed, so a link of an odd name (too long for a file) is drawn the same to everyone else.

### Breadcrumb

`The main space › Recipes › Cakes › Sponge` above the page header (on a phone after the green logo, which leads home; the sidebar has it otherwise: The sidebar in `docs/spec/navigation.md`).
It says where the page is: its space (the main space for who is in it, your private space, a space you are in), the folders, each leading to its folder view, and the page; a history, a version or a diff adds its own crumbs after the page.
Deleted Pages and Uncommitted Changes are in no space and start with their own name.
The pages visited are not in it: they are the search modal's Recently visited (`docs/spec/navigation.md`).
It stays on one line: the names shrink with an ellipsis, while the separators and the backlinks chip keep their size; where that leaves a name too narrow, the folders in the middle make way for a "…" (The breadcrumb in `docs/spec/navigation.md`).
A row that could not shrink once made the page wider than a phone, which pushed the full-screen tasks edit modal's buttons off-screen.

### Edits not saved yet

A page whose text was auto-saved and not yet made a version (a draft) says whose edits it is after "Changed …", in place of "— uncommitted" (Changed, at the top right in `docs/spec/rendering.md`):

A draft has writers, the last writer last (Another user's draft in `docs/spec/editor.md`); the row names them all:

| Who wrote the draft | The row says |
|---------------------|--------------|
| the reader, alone or with others | **Your edits, not saved yet**, **Your and bob's edits, not saved yet** · **Continue editing** (`/edit/<slug>`, where the reader may write the page) · **Save as a version** (the Commit form to `/api/commit-file`, where Commit shows, which makes the version in the reader's name, the other writers its co-writers) |
| others, not the reader | **bob's edits, not saved yet**, **alice's and bob's edits**, **alice's, bob's and carol's edits** · **see changes** (`/diff-uncommitted/<slug>`), the names as the page's history shows the users |
| others, of the wiki's guide, to a reader outside the main space | nothing of it: they don't read its past, which would name the writers (The wiki's guide's past outside the main space in `docs/spec/users.md`). Who among them wrote in the draft is told of their own edits alone |
| a public wiki's visitor among them | **a visitor** in the list (**A visitor's edits, not saved yet**, **A visitor's and bob's edits**), no name |

Who of the other writers has the page's editor open now (`Pages.IsEditingNow`, asked per writer; Who else is editing in `docs/spec/editor.md`) is said after the words: **alice's and bob's edits, not saved yet · bob is editing now**, **Your and bob's edits, not saved yet · bob is editing now**; where that is every writer and the reader is none of them, in their place: **bob is editing now** · **see changes**, **alice and bob are editing now** · **see changes**. A visitor is never told editing.

The writers are the store's noted ones (`Pages.DraftWriters`, from `Store.Draft`: on git a map read, no git status; on SQLite one query), read at every view; the rest of the row is `changeOf`'s, kept per change stamp (the words `draftBy` in `go/internal/web/viewpage.go`).
The row says "— uncommitted" as before where:

- no writer is noted: a hand edit on disk, Zonewiki's own write, on git a draft from before a restart;
- the store can't say who wrote it (no name rather than a guess, and never "Your edits");
- the draft differs from the page's newest version by ticked checkboxes alone (`Pages.DraftOnlyTicks`, read once per change and kept with it; where it can't be read, taken as ticks and not kept).

`Pages.DraftWriters` tells them only to a reader who sees the page (`CanSee`, as the view's `refusePage`), never to a visitor reading (who sees the text, no marker); the editor's file row has none (`draftOf`).

### Backlinks

A section at the bottom lists all pages that link to the current page (`FindBacklinks`, `PageLinkTargets`).
With no backlinks the section is left out.
While a page the reader finds, or a folder in a place they see, can't be read, the line "The pages linked with this one couldn’t all be read just now, so some may be missing here." stands above the section, or alone where there is none, on every page and list that shows backlinks (`ShownWith`):
it names no page and gives no number, and who doesn't see the page or folder gets no line, nor does sharing mode for a page not known to be for sharing (`IsNoshare`).
A link is a `[[wikilink]]`, or a markdown link that is relative (`page`, `../dir/page`, `page.md`) or absolute (`/page/<slug>`), with or without an `#anchor` or a title;
the forms a rename re-points.
A link in code or math (`mdtext.MaskCode`) shows as text, so it is none, as a rename leaves it too.
An embed (`[[tasks: …]]`, `[[task:<id>]]`, what the renderer embeds: `Kinds.IsEmbed`) names no page, so it is none either, whatever its words make; what only looks like one (`[[task:abc]]`) renders as a link and is one (`TestPageLinkTargetsLeaveTaskEmbeds`).
Of Linked tasks likewise: a task's `[[task:<id>]]` links no page (`TestFindTaskBacklinksLeaveTaskEmbeds`).

### Backlinks chip

When a page has backlinks, a `← N` chip sits at the right end of the breadcrumb (left of the top actions; hidden where the right column lists the backlinks).
On desktop, hovering it lists the linking pages (`.bl-tooltip`) and clicking jumps to the Backlinks section.
Touch devices (`hover: none`) have no hover, so there a tap toggles the list (`.bl-open`, delegated click handler in `js/chrome.js`) instead of scrolling down.
A second tap or a tap elsewhere closes it.
The hover rules are wrapped in `@media (hover: hover)` because a tap leaves `:hover` stuck, which would fight the toggle.

### Related

Only with semantic search on (see Search → Semantic search): up to 5 pages closest in meaning, leaving out pages already linked either way (`Search.RelatedPages`).
Absent when none clears the similarity floor.

### Linked tasks

Open tasks whose title/description link to the page.
Each entry is a single link to that task in the tasks (`/tasks?task=<id>&view=open`, plus `&list=<name>` for a task in a separate list — `TaskHref()`); links inside the task title are flattened to their labels (`mdtext.PlainTaskTitle`) so anchors are never nested.

A task linking to a section (`[[Page#Section]]`, or `/page/<slug>#anchor`; `FindTaskBacklinks` returns its `section` and `anchor`) names it after its title (`§ Section`, linking to the heading, named as the page's heading says),
and that heading gets a chip with the tasks sign and their number (`RenderOpts.SectionTasks`, a `<details>` after the heading, no JS) listing the section's tasks.

A task with comments says how many, in the section and in a heading's chip (the comments sign and "2", `.task-bl-comments`, `commentsNote`): what was said on a point raised on the page (Discussing a page in `docs/spec/tasks.md`).
For who may change the tasks kept where the task is, an entry carries the task's id as the API names it (`data-task`, `opensTaskHere`; the link has the bare id, or that name where the reader sees two of the id), and a click opens the task's dialog on the page (`openTaskHere` in `js/actions.js`):
in the page's task app when it holds the task, else in the hidden one once it has its tasks; on a page whose lists hold other tasks the link is followed.
A click with a modifier key, a viewer's and one in sharing mode follow the link.

### Getting started

The wiki's home page (`index`) with nothing below its title shows a **Getting started** panel under the page (`gettingStarted`, `go/internal/web/gettingstartedweb.go`; the `getting_started` template in `view.html`).
A new wiki's home page is just `# Home` (`ensureHomePage`, A new wiki in `docs/spec/deployment.md`), so this is what a new wiki opens on.
Empty means nothing but whitespace once the frontmatter and the title are taken off: a tag in the frontmatter still shows the panel, a line of text doesn't.

The panel is shown, never written: the page's file stays `# Home`, so search, history and an assistant reading the page see what the user wrote, and nothing is left to delete.
It goes as soon as the page says anything, with no setting and nothing remembered.
It is shown only to who may change the home page (not a viewer, a visitor or another user without write access to it), and never in sharing mode or from the uncommitted list.

| Item | Leads to | Shown |
|------|----------|-------|
| **Write your home page** | the editor of `index` | always |
| **Import from Obsidian, DokuWiki or Markdown** | `/import` (Importing pages in `docs/spec/editor.md`) | always |
| **Add example pages** | `POST /example-pages` (below) | while `tour/index` isn't there and the user may write it |
| **Connect an assistant** | `/assistant` | always |
| **Invite people** | `/admin/users#new`, the form open | to an admin, alone in the wiki too |
| **Read the manual** | `/help/getting-started` | always |

Under them, **Markdown in a minute** (a `<details>`, closed) lists the syntax a first page needs and links the manual's Writing.

#### Example pages

**Add example pages** writes the pages in `go/internal/wiki/examples/tour/` (built into the binary) into the folder `tour/` beside the wiki's home (`main/tour/` in a wiki kept in a repository per space, where the home is `main/index`; the names below are then under `main/`):
`tour/index` (what the tour is, what to do next, how to remove it), `tour/writing` (the Markdown, a table, callouts, code, a diagram, math, frontmatter), `tour/linking` (wikilinks, a link to a page not written yet, a section, backlinks) and `tour/tasks` (an embed of `tag=tour`, checkboxes).
With them it adds the line `- [[tour/index|A tour of Zonewiki]]` to the home page (`WithLineAdded`), so the tour is linked from somewhere and the panel goes.
All of it is one commit, "Add the example pages" (`ExamplePagesOp`, through `WritePagesOp`: one page there already or not the user's to write refuses all of it), so the **Undo** on its row in Changes takes the pages and the line back, and the panel shows again.
The route answers with the tour; when `tour/index` is there already (a second click, another tab) it writes nothing and opens it as it is.
Only who may write reaches it (403 for a viewer, the login page for a visitor).

#### On the private home, while nobody is in the main space

While nobody is in the main space (`NobodyInMain`: its file says `members =`), nobody opens the wiki's home, and `/` leads to `/private`, the private home of who has one, a viewer to `/spaces`.
An admin's private home (`~/<you>/home/index`) then shows the panel (`StartHome` in `go/internal/wiki/gettingstarted.go`), with words of its own (`getting_started_private`): that only they see the page, **Import from Obsidian, DokuWiki or Markdown** with their private space chosen (`/import?for=private`), **Add example pages**, **Read the manual**, and below them **Add the main space…** (`/spaces#main-space`) and **invite people** (`/admin/users#new`).
Anyone else sees no panel there, as they could open neither of the two; their private home offers the import (below), which the panel takes the place of for the admin.
With somebody in the main space no private home shows it.

Empty is here also the text Zonewiki made the home with (`PrivateHomeText`).

The example pages go into `~/<you>/home/tour/` and their line onto the private home, in one commit of the private space's own repository.
Their links hold there unchanged: a link in double brackets is read from the top of the page's space.
The form says it was on the private home (`for=private`), and the route writes to the private home of whoever sends it then, not to where `StartHome` leads by now: a panel still open when somebody came into the main space writes nothing there.

#### A new space's import

The home of a made space, of a private space or of the personal space (`~/<you>/home/index`) offers to import pages into it while the space holds no page besides its home: a box under the page, "This space has no pages yet.", with **Import pages**, a link to the form with that space chosen (`/import?for=group:<name>`, `for=private`, `for=private:<space>`; `SpaceImport` in `go/internal/wiki/imports.go`, the space's words `Access.HomeFor`).
Every page of the space counts, in its subfolders too, but not the pages of another space: a private space's pages are not the personal space's, though they lie in its folder.
The home's own text doesn't count, so the box stays while someone writes what the space is for, and goes with the first page more, an import's included.
Like the Getting started panel it is shown, never written, and nothing is remembered.
It is shown only to who may write the home and may choose that space on the import form (`ImportFor`), never in sharing mode, and never where the Getting started panel is.

## Side columns

From 1260px wide a page view has one column on its right, sticky: the page's contents above its connections.
The width is in the text's size (`78.75em`), so with the browser's text larger the column is wider too, and comes in a wider window.

### The page and its column

A page view (`viewPage`, `shell{wide: true}` → `main.wide`) is a grid (`.page-grid`): the page's sheet, up to 48rem, a gap of 2.5rem, and a column of 12.5rem (`aside.rail`), the three together in the middle of what the sidebar leaves of the window; where that is less than all of it (1260 to 1303px) the sheet gives way.
The page's sheet is as wide as other views' unless the page has a table, code block or image wider than the text;
then it is up to 60rem wide (`.sheet-wide`, `js/chrome.js`, measured before the first paint, as the script is `blocking="render"`, and whenever the content's size changes).
Once wide it stays so while the page is open, so folding the section with the wide block doesn't move the column.
The visual editor's sheet is as wide as the view's for a table or code block wider than the text (an image it shows as a chip), by the same rule (`sheetWidth` in `js/chrome.js`), but measured only as the visual editor comes and as the window is resized, so typing never moves it; the markdown editor's never is.
Every other view (Notes, search, settings) keeps the column's place empty beside its sheet, so its heading, the breadcrumb and the top actions stay where a page's are when switching modules; the top row is as wide as a 48rem sheet, over the middle of a wider one.
A page before a login has no column's place: it is in the middle of the window.
The Tasks page (`/tasks`) has no column at any width, but a task's details beside the list (The details beside the list in `docs/spec/tasks.md`), the two in the middle of the room and the top row over both: a list's Backlinks stand under the list.
The window's width alone decides.

### The column: On this page

The column starts with "On this page" (`.rail-toc`, `railToc`): the page's `##`/`###` headings (`###` a step in; frontmatter sources' "Sources" heading too, at the end) when there are at least `railTocMinHeadings` (3).
An entry is made from the heading as the render parsed it into `Env.TOC` (`tocLabel` in `go/internal/render/headings.go`), never cut out of the rendered HTML:
its text, its code, math, emphasis and strikethrough, a link as its text, a `[[task:…]]` as the task's title, images and raw HTML left out;
a heading written as raw HTML (`<h2>` in an HTML block) is none.
(Cut out of the article, with its links taken out by a pattern, a heading's raw HTML came out joined anew, past the defusing: `<<a>form` a form, No form in a page posts to Zonewiki in `docs/spec/security.md`.)
With fewer headings the column starts with the links.
Under the list **↑ Back to top** (`.rail-top`), shown once the page has scrolled a screen down; it scrolls up and drops a `#hash` from the URL.
Its room is kept while it is hidden, so the links don't move; without a list it stands after them.
`js/chrome.js` marks the section being read (`.active`, `aria-current="location"`): the last heading scrolled past (120px from the top, or below the bars where they take more: the markdown editor's), at the end of the page the last one in view.
The column is at most as high as the window, and the list and the links share it, each scrolling on its own: under a list the links take what they need up to half, the list the rest.
A fade marks the edge with more (`.rail-more-above`/`-below`, set by `js/chrome.js`, CSS `mask-image`), and the list scrolls in its box (never the page) to keep the marked entry in view.

### On this page, as a menu

Where the column doesn't show, a button **On this page** (`.toc-btn`, `toc_button`) opens the same list as a menu: before **Edit** in the top row below 1260px, in the manual too, and in the editor's bar, there beside markdown's preview at any width, as the preview has the column's place.
It is there for everyone who reads the page (a viewer, a visitor, in sharing mode), on a page with a list; in the editor always, which says "The list comes with three headings." while there are fewer.
The words show from 768px (`48em`); in a narrower window, and in the editor's bar at every width, it is an icon with the same name.
On a phone it is the first entry of the page's ⋯ (`.toc-item`, `pageMenuView.Contents`); where there is no ⋯ (the manual, a page from Uncommitted Changes) the button shows there too.

It opens the column itself (`.rail.open`, `openToc` in `js/chrome.js`), without the links: under the button, on a phone as a sheet from the bottom.
It is a list of links, not a `role="menu"`. The focus goes to the section being read; `↑`/`↓` and `Tab` move, and `Tab` past an end, `Esc` and a click outside close it, the focus going back to what opened it.
A choice goes there and closes it; so do another width of the window or of the page's column (`F2`), and a presentation starting.
While it is open `Esc` is its own, before the search highlights and a selection, and `b` and the task keys do nothing.
Without JavaScript there is no button.

### The column: the page's connections

Below, in a box of their own (`.rail-links`), are Backlinks,
Linked tasks and Related (the `link_sections` template with `copy`: the same sections with their ids as `data-id`; the anchors stay with the originals in `.page-foot`),
and **Links to** (`outlinks`: the existing pages this page links to, A–Z by title; only in the column),
so a page nothing links to still shows its connections,
and **Files** last (below).

### Files

**Files** (`files_section`, after **Links to** in the column and after the other sections in `.page-foot`, so below 1260px too) lists the uploads the page's text links to or shows, images included, in the page's order, each once, with its size: a link opens the file as its route serves it (inline or as a download).
Before each name a small line icon in the muted text colour says its kind (`icon_file` in `templates/partials/icons.html`, `data-kind`), by its extension, whatever its case (`fileKind`, not the host's mime table, which in the container knows no office types):

| Kind | Icon | Extensions |
|------|------|------------|
| `image` | a picture | png, jpg, jpeg, gif, webp, avif, svg, bmp, ico, tif, tiff, heic |
| `media` | a play button | mp3, m4a, ogg, oga, opus, wav, flac, aac, mp4, m4v, webm, mov, mkv, ogv, avi |
| `doc` | lines on a page | pdf, doc, docx, odt, rtf, txt, md, pages, ppt, pptx, odp, key, epub |
| `sheet` | a grid on a page | xls, xlsx, ods, csv, tsv, numbers |
| `archive` | a box | zip, gz, tgz, tar, bz2, xz, 7z, rar, zst |
| `file` | a page | any other, or none |

At the page's end the files are a line like the other sections', a comma after each but the last (after its size, so a wrapped line doesn't start with one).
A page has no files of its own (File paste and drag & drop in `docs/spec/editor.md`): an upload is the page's while the page links to it, as a page that moves takes along the uploads it links (`uploadCopy.body` in `MoveWithLinks`).
Its targets are the links, images and autolinks the render parses (`Env.Links`, `RenderOpts.Links`), so a link in code or in raw HTML is none;
a target counts when it names a file straight in an `_assets/` folder, as a path or with the wiki's own address before it (`pageFiles` in `go/internal/web/views.go`), not another site's.
Only the uploads the reader may open are listed (`UploadFile`, which an assistant's `read_file` asks too: a shared one, their own private ones, a group's they are in, a task's they see),
and a link to an upload that isn't there is left out just as one to another's, so the list says nothing of files the reader can't open;
one the store can't look at is left out too, and logged (`StatUpload`).
No files, no section.
Sharing mode hides it with the others.

### The text on the sheet

The page's sheet (`.page-col`, a size container) keeps header, meta row and text at the reading width (`--text-w`, 42rem: 672px, about 90 characters at 16px); the file row above the title reaches the sheet's corner.
The sheet is up to 48rem wide (`--sheet-w`) beside the sidebar, from 1024px its sides 36px and from 1320px 3rem; a sheet without a page's text (Tasks, Notes, Updates, the settings) has narrower sides, 1.75rem, so its lists and forms get more of it.
A code block, table or image alone in its paragraph (`<p class="img-block">`, marked on the parsed document by `zoneTransformer`) is as wide as the text unless its content needs more, then grows up to the sheet's width, centred on the text (`width: max-content; min-width: 100%; max-width: 100cqw`);
a table that can't be as narrow as that, or as the list item or quote it is in, scrolls in itself (`.table-scrolls`, `js/chrome.js`; in the visual editor by `style.css` alone), as every table does on a phone;
an image within a sentence stays inside the text.
A task list embed keeps the text width.
Text itself is never widened: longer lines read worse.

### What changes around them

Where the column shows, the sections at the page's end (`.page-foot`) and the breadcrumb's backlinks chip are hidden.
Below 1260px the page is the single column, with those sections at its end and the chip.
