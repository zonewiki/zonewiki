# Navigation, modules and notes

Part of Zonewiki's spec (see `AGENTS.md` for the index).

How you get around Zonewiki: the search modal and its page list, the folder view, Deleted Pages, the modules, the sidebar and the top of every page (the top actions, the phones' tab bar, the Tasks counts, the status badges), watching pages, sharing mode, notes, keyboard shortcuts and presentation mode.

## Page List

`GET /pages` redirects to `/`.
The search/browse UI lives in a modal dialog, not a dedicated page.

### Search modal

Opened via the "Search" nav button or **Ctrl+P** (⌘P on Mac), closed with **Esc** or clicking the backdrop.
Backdrop click detection: `e.target === searchModal` (not coordinate comparison — coordinates break with `<select>` dropdowns).

Page data is loaded lazily on first open from `GET /api/pages-list` (JSON: slug, title, links, mtime, and whose and what it is: private, group, note) and cached for the session.
Each list item shows the page title and slug — dates are not shown in the modal.
The title keeps its width, up to 70% of the row (wrapping past that); the slug takes what is left and is cut at its start (`…-file-name-end`, `direction: rtl` around a `<bdi>`), so a long file name never squeezes the title to a few letters and the file name's end stays in sight.

### Recently visited

With nothing typed, the list starts with **Recently visited**: the views visited in the tab, the latest first (the navigation trail, The breadcrumb below), then the pages under **Pages** (`.section-label` rows in `#modal-page-list`, `visitedPages` in `js/search.js`).
Each entry is the title and address it had at the visit, query included (a folder view, a tasks view: whatever the trail recorded), and nothing is fetched for it; the view on screen is left out, and so are the modules' own pages, which the module switcher has: home, Notes, `/tasks` and where the Tasks link goes, and your private home.
It shows under every sort, not with **Unlinked only**, and not in sharing mode (Around the page); typing anything hides it, and the title filter takes over.
A hidden page is never in it: its view has no trail stop.
The trail is read with `readTrail()`, so it is its user's alone.

### Moving through results

The first entry is highlighted (with no title match, the first content match once it arrives), so with nothing typed **Enter** opens the view visited last.
**↑/↓** moves the highlight across both page results and content match cards; **Enter** opens the highlighted item.

### The filter

The filter input instantly narrows the list by title/slug (`titleMatch`: the better `fuzzyScore` of the title and the **file name**, the slug's last part scored on its own, so a file name starting with the query counts as a match at the start;
a match reaching into folder names only scores `FOLDER_PENALTY` less, since ".../2026-05-26_alex-1on1/prep" is not the page "alex" names).
After 150ms debounce it fetches `/api/search` for full-text **Content matches** with excerpts shown below the page list.
A line above the results says when some may be missing, as a part of the wiki couldn't be read (A search that leaves something out in `docs/spec/search.md`).

#### Several words

With **several words** (`wordsScore`) each must fuzzy-match within one word of the title or file name, and all must match; the scores add up.
Matching the whole input as one letter sequence let "alex again" find its letters spread over "Add alert exporter tag handling".
A single word still matches across the whole title.

#### Ties

**Ties** in the fuzzy score are common (every title starting with the query scores the same),
so `tieBreak` orders them: notes last,
then fewer folders in the slug,
then the shorter name.
"alex" lists the top-level `alex-morgan` before notes three folders down and the note `…_alex_prep`,
instead of alphabetically.

### Sort by

**Sort by** — Recently edited (default, so an empty query works as a quick switcher), Title A–Z, Title Z–A, Most linked.
It applies while the query is empty; a sort picked by hand is remembered in `localStorage` (`zone-search-sort`).

### Unlinked only

The **Unlinked only** checkbox keeps pages with zero incoming wikilinks,
in the title list and in the Content matches: the modal sends `/api/search?…&unlinked=1`,
and the server keeps only such pages,
no tasks (`doSearch` takes the link counts, the same as the list's, `AllBacklinkCounts`) before it cuts the results to 15.
Where a page's links couldn't be counted, so that a page shown may be linked after all, the dialog says that a part of the wiki couldn't be read (A search that leaves something out in `docs/spec/search.md`).
Toggling it re-runs the content search.

### Filters

A row under the input (`.search-filters`) narrows the results by kind and by place:

| Control | Writes | Shown |
|---------|--------|-------|
| **All** · **Pages** · **Tasks** · **Notes** (chips) | `is:page`, `is:task`, `is:note`; **All** none | always; **Tasks** and **Notes** not for a public wiki's visitor |
| **Where** menu: **Anywhere**, **The main space** (its title where one is set and you are in it, `pageShell.MainLabel`), **🔒 Private**, **👥 *title*** for each of your made spaces (`pageShell.Groups`, `SpacesFor`, shown by `pageShell.SpaceTitles`) | `in:main`, `in:private`, `in:<space>`; **Anywhere** none | in sharing mode too |
| **Unlinked only** | `&unlinked=1` (Unlinked only, above) | always |

**The query is the filter** (`withFilter`, `queryWhere` in `js/mdtext.js`): a chip or a pick in the menu replaces the query's `is:` (or `in:`) with its own, at the end, and puts the cursor back in the input;
typing `is:…` or `in:…` presses the chip or picks the place (several kinds press none, a place the menu hasn't leaves it blank).
A task's status (`is:open`, `is:done`) has no chip and stays when a chip is clicked; with one, the title list is empty, as pages have no status.
So what filters is in sight, can be typed, and goes along in **All results →**, and the server applies it as any query's (Kinds and places in `docs/spec/search.md`).

**The title list follows it** in the browser: `/api/pages-list` says of each page whether it is a note (`note`), private (`private`) or a group's (`group`), and `acceptsWhere` in `js/mdtext.js` keeps those that pass, as the server's does;
any filter leaves the built-in pages out, and **Tasks** leaves the title list empty, since tasks aren't in it.

### Search mode

**Search mode** (`#search-mode`, right of the controls) is a green dot (`--working`) that says Content matches are found by meaning too.
The dot is a **?** without the question mark (The ?, below: `"Dot" true`), named "About search by meaning"; hover, a tap or a key opens its explanation.

| State (`SemanticStatus`) | Shows |
|--------------------------|-------|
| on | a filled dot: results are found by their words and by meaning |
| indexing (the wiki isn't embedded yet, e.g. after a start with a new model or chunking) | a hollow dot: until that is done, by words only |
| off, failed, or the last search got no answer or an error | nothing, for a screen reader neither; a failure is in the server's log |

The page renders the state as `data-state`, every `/api/search` response says the current one in `X-Zone-Semantic`, and `js/search.js` follows it and words it (`SEARCH_MODES`), so "indexing" turns into "on" with the next search.
When the dot goes, its open explanation closes, and the focus, if on it, goes to the search field.
A press on the dot or its explanation leaves the focus in the field, so typing goes on; Tab reaches the dot.
Escape closes the explanation first, then the dialog.

### Built-in pages

`apiPagesList()` adds entries for pages that are no `.md` file, marked `builtin`; entries may carry an `href` for targets that are not `/page/<slug>`:

| Entry | Slug, href | When |
|-------|------------|------|
| "Tasks" | slug shown as `/tasks`, `href: /tasks`: the built-in tasks page | always |
| "Notes" | slug `/notes`, href `/notes` | always |
| "Help" | slug `/help`, href `/help`: the manual (Help in `docs/spec/routes.md`) | always (not for a visitor) |
| "Import pages" | slug `/import`, href `/import`: a zip of notes (Importing pages in `docs/spec/editor.md`) | for who may write (not a viewer, not a visitor) |
| Changes | `href: /changes` | git only |
| "Deleted Pages" | `_deleted` | git only |

Tasks and Notes are modules, linked from the sidebar, Help is in the user menu and the shortcuts dialog, and Import pages is rare enough to type for, so the empty-query list leaves them out (each is found by typing: Notes matches searches for "notes").
Changes and Deleted Pages, also marked `special`, are pinned above the pages whatever the sort, set apart by a stronger rule (`.page-list-special`).
Typing matches all six like any other entry; "Unlinked only" leaves them out.

Special pages (starting with `_`) are not filtered out of the search modal or backlink counts but are treated as regular pages otherwise.

### Preview pane

The **preview pane** (≥1100px; `showModalPreview` in `js/search.js`): the modal widens (up to 1180px, 76vh) into results on the left and the highlighted result on the right.
A page (a link `pageOfHref` in `js/util.js` reads as one) comes from `GET /api/page-preview/<slug>` (`pagePreviewPath`, asked by `askJson`; `{title, html}`: rendered without its H1, heading ids as `data-pid` so they don't clash with the page underneath, task list embeds as *(tasks)*; cached per slug while the page is open),
scrolled to the result's `#anchor` section,
its `hl` words marked (`markTerms`, shared with the opened page's highlights).
A task, the tasks or a built-in page shows its result card.
It updates 80ms after the highlight settles.

## The folder view

**`/folder/<path>`** shows a folder: its subfolders first, each with how many pages it holds (its whole subtree), then its pages with their title, summary line and the day of their last edit.
It is how a space's pages are found without a search or a link: its table of contents.

- **The breadcrumb leads to it**: every folder crumb of a page (and of the view itself) opens that folder's view, and a private or a space's crumb (a lock and **Private**, people and **dev**) its place's top.
  A page or folder of the main space starts with the main space's crumb (its title, or **The main space**, as `/folder/main` itself is named: `MainLabel`), which opens `/folder/main`, so a page at the top, the home page too, has a way to a folder view; only for who is in the main space.
  A folder its asker would find nothing in (its view answers 404) is a plain word, not a link (`buildBreadcrumb`).
- **A space's top is its folder**: `/folder/<name>` for a made space, `/folder/~/<user>/home` for your personal space, and `/folder/main` for the main space, where its crumb leads (`/folder/` is no folder).
- **Sort**: by name (the page's title, A–Z) or, with `?sort=edited`, by last edit, newest first; a link above the list switches, and a subfolder's link keeps the order. The subfolders stay A–Z.
- **The index first**: a folder's `index` page heads its list whichever the order, and the view lists it; it doesn't open it in place of the folder.
- **The summary line**: the page's frontmatter `tldr`, or else the first line of its text below the title that is no heading, fence, table or embed, without its markdown, at most 200 characters.
- **Its guide**: a made space's own folder, and `/folder/main`, has a line that leads who is in the space to its guide, where there is one (Finding a guide in `docs/spec/users.md`).
- **New page here**, where the asker writes in the folder's space (`MayMakePageIn`), opens `/new?in=<folder>`: the new-page form with the folder named, which then decides the space (no For menu); `POST /new` with `in` makes `<folder>/<name>`, asked as every new page is.
  At the main space's top it opens `/new` as it is.
  The form names the folder asked for or isn't offered: left without it, it would make the page in the main space, for all there to see.
  A folder the asker finds nothing in is answered as its view is (a 404, or a 500 in the words of `partUnread` where that can't be told, as a part of the wiki couldn't be read: `FolderFound`, asked by both; never the 500 in sharing mode, which would tell of a folder it hides), and one they only read by a 403.
- **Share link…**, for a folder in a made space or the main one (not the space's top), where share links are on: for who may make one or sees one that shows it, not in sharing mode (Share links in `docs/spec/security.md`).
- **Move folder…**, beside it, for a folder in a space (not a space's top, which `POST /move-folder/` answers 400, but for that of a private space of the asker's own: Moving all of a private space's pages in `docs/spec/spaces.md`) where the asker writes (`MayMakePageIn`) and writes in some space, not in sharing mode (its question names the folder's first page A–Z, a noshare one too): a dialog with the spaces they write in (`FolderTargets`: the main space, the made spaces they are in, their personal space, as Move to space… offers them, each with who sees it in words: "🔒 Journal: only you", "dev: its members see it", `WhoSeesText`), the folder's own chosen, and the folder's path in the one chosen, its own path to begin with.
  On a private space's top the space itself isn't among them; the personal space is chosen to begin with, where no one new sees the pages, and the path is the space's name.
  `POST /move-folder/<folder>` moves its pages there by the assistant's folder move (`rename_page` on a folder, `MoveFolderOp`), nothing of its own:
  each page asked where it is and where it lands, a move to other people asked first with who will and who no longer will see them (Who may move a page to another space in `docs/spec/users.md`), links following only where every reader sees where they went, the history cut at the move; of the folder's other files only the uploads its pages show go along, as copies, into another space, and the rest stays where it is (the assistant's folder move in `docs/spec/mcp.md` says which).
  A question or a refusal goes back to the view with the folder asked of alone (`?move_to=`), where the dialog opens and says it again from it (as a page's Rename… does); its **Yes, move it** carries the yes to that question (the folder and the question's digest), so a question changed since (a page put in the folder, a member list changed) asks again.
  The dialog opened again holds the target asked about, the space chosen and the path in it (none for a space's top), so the yes goes where the question said; sent with another space or path it is no yes, and the move asks about that one.
  A target in no space the dialog offers (a form gone stale, an address made by hand) is said there in place of its question, the folder's own space chosen: "That is none of the places to choose from: choose one of these" (`folderMoveAsk`).
  Where the target can't be checked (a file that can't be read), a page's, a list's and a tag's dialogs too open with "Nothing was changed: …", as the write itself answers it, and the log has why (`comebackOf`).
  The same path in the folder's own space renames the folder.
  A move of all of a private space's pages goes on to the new folder with `?said=<code>`, by which the view tells the mover, in fixed words, that the space is still there and what stayed in it.
  The code is signed for the mover and the folder (`moveSaidCode`): to anyone else the view says nothing, as to anyone in sharing mode, and the code tells them neither whose space it was nor which.
  That the parameter is there does tell something: that the folder's pages came from somebody's private space, all of them at once.
  So the script takes it out of the address once the line is said; without JavaScript it stays until the next click, and a link copied before that has it.
  Where the target is in no space offered (one they no longer write in, no folder in the main space), the dialog says the refusal and holds what it opens with.
  Where the space it would open with isn't offered (the space's file broke since the view was asked for), none is chosen and the browser asks for one (`choose_space`): left so, it would send the first, the main space.
  A page of the folder the asker sees but doesn't find in it (in sharing mode one not for sharing) moves with it, as it does for the assistant, and the question may name it as it names it to the assistant.

Who sees what is the page list's rule, read from the same list the search modal reads (`ListFolder` over `PageFiles`, no store of its own):
each page through `HiddenPage` (a page of a space the asker isn't in, the wiki's guide to who isn't in the main space, and in sharing mode a page not for sharing), and only the pages of the space whose folder holds the folder.
A subfolder is shown only for a page the asker finds in it, and its count counts only those, so no folder's name comes from a hidden page's path.
A folder the asker finds nothing in, a hidden one or one that isn't, answers 404, byte for byte alike.
Where a folder of the space it lies in couldn't be read, it answers an error (500) instead, only to who sees that space.
A visitor of a public wiki reaches it (visitorRoutes) and finds the main space's pages alone.
`ListFolder` gives the whole subtree's pages on request (`FolderAsk.Deep`); the view shows one level.

## Deleted Pages

**`/page/_deleted`** — special auto-generated page listing all pages that exist in git history but not on disk (deleted pages), newest deletion first.
Each entry shows title, slug, deletion date, and a one-click Restore button that calls `POST /restore-deleted/<slug>/<sha>` with the deleting commit: it brings back the page as it was last before that commit (`DeletedVersion`, `RestoreDeletedOp`: the file at that name, so a version of that place alone, and only one its asker reads in the history, `CanSeeInHistory`, as for every door to the past), also where the name's history no longer reaches it (a page renamed to the name since, whose history follows its own past), and only while no page is at the name (its History restores a version of that one); `/restore/` refuses the deleting commit itself, which has no text of the page.
The title opens that same last version (`/revision/<slug>/<sha>`), with the same Restore.
Where a share link would show the page then, the line says beside Restore "Strangers with a link read it once it is restored, unless its noshare tag hides it.", or that it can't be told, to whom the page's own line would (The file row in `docs/spec/rendering.md`); so do that version and the prompt below.
The list and the prompt go by the page's name alone; that version's view asks its text too (`HidesItself`): it says nothing where a `noshare` tag of its own will hide it, and leaves the "unless" out elsewhere.
Only a page is listed, as the wiki finds pages on disk (`deletedPageName`): no `.md` file in a folder beginning with `_` or `.` (uploads, a task's files in `_tasks/files/` at the top and in every space), neither by the list nor by the prompt below.
A line, its title and the prompt are shown only to who reads that last version in the history (`CanSeeInHistory`, `readsDeleted`, which `DeletedPagesFor` asks for the list, `DeletedTitle`, `LastDeletion`); to anyone else the name answers as one that never had a page.
A page moved to another space is listed in the space it left, as a deleted page there (What those left out keep in `docs/spec/users.md`); a rename inside one space is not.
What the history holds in `private/` and `groups/`, from before `spaces/` (in format 4 `main/private/` and `main/groups/`), is read as any main-space path, a page deleted there too (History from before spaces/ in `docs/spec/users.md`).
Only available where the wiki keeps a history (`Config.Caps.History`).
Navigating to a deleted page's URL directly also shows a restore prompt instead of redirecting to the editor; its Restore is the list's (`/restore-deleted/`), of the page the list offers for the name (`LastDeletion`: the newest commit that took a page of that name out of its place), and with none there is no prompt.
It is in the search modal as "Deleted Pages" (Built-in pages, above).
Only the spaces whose past the reader may see are asked (`PastFolders`): where one of them can't be read the page is a 500 that says so and names no space (`MsgPartUnread`), never an empty list; for everyone else that space changes nothing.

The list is read from the whole history once after Zonewiki starts (every commit, which takes seconds in a long one), and after that only from what was committed since (`ListDeletedPages`, which keeps it by space; a history rewritten is read anew, and one a commit lands in meanwhile is read again, three times in all before the page is refused); the titles, from each page's last version, are asked of git in one call and kept.
It keeps each name's latest delete and the renames since (git finds the renames either way, to tell them from deletes), and whether a rename left its place is asked as the list is shown, so a change of the users counts at once; a name is listed by its newest event that took a page out of its place, so a rename inside it hides no older delete (that was a page of its own).

---

## Modules

Zonewiki's modules are lines of the sidebar, on a phone tabs of the bar at the bottom.
They are (a field each of `sidebar` in `go/internal/web/sidebar.go`, from which the sidebar and the phone's bar are both drawn, each in its own order: The order):

| Module | Home | Who has it |
|--------|------|------------|
| **Wiki** | pages, home `/`; called by the main space's title | everyone in the main space; who isn't has the logo, leading to `/`, and no line (The main space in `docs/spec/spaces.md`) |
| **Spaces** | a made space's home `/groups/<name>`, or `/spaces` | whoever is in a made space (Group pages in `docs/spec/users.md`) |
| **Private** | your private home `/private` (`docs/spec/users.md`) | signed in, not a viewer |
| **Tasks** | My tasks (`/tasks?list=mine`), else `/tasks` (a viewer's, a wiki without lists); once you switched lists, the one you were on | signed in, not a visitor |
| **Notes** | quick notes, `/notes` | signed in, not a viewer |

A visitor has Wiki alone; a viewer has Wiki and Tasks, and Spaces when in a made space (`sidebarOf`).

### The order

The sidebar has, from the top (`sidebar` in `templates/partials/sidebar.html`):

1. **Notes**, alone;
2. the section **Spaces**: Private and your other private spaces (The Private line), a thin line, the wiki by the main space's title and the made spaces' lines (The Spaces line), last "⋯ 5 more", which opens those without a line (More, and choosing the lines);
3. the section **Lists**, last, as its lines are the ones that change: what stands above it is in the same place on every view (The Lists section); it ends as Spaces does.

The headings of both have a ⋯ at the column's right edge, over the right end of the lines, to choose the lines (More, and choosing the lines).

The thin line (`.nav-sep`), short and from where the names start, so it isn't taken for a section's, is there only with lines on both sides of it: not for a viewer, who has no private spaces, nor for who sees no Wiki and is in no made space.
The folded section and the strip don't show it, and a screen reader doesn't read it.
A public wiki's visitor has the wiki's line alone, in no section.
The phone's tab bar has two groups by kind, a divider between them: the pages, **Wiki · Spaces · Private**, and your tools, **Tasks · Notes** (`module_tabs` in `templates/partials/modules.html`; `Apart`).
Private and Notes each carry a lock (`.module-lock` in the line): Private's icon is it (The Private line), Notes has a small one beside its own (tooltip "Notes: only you see it"; `notesLine`).
Tasks is in neither a shared nor a private group: it shows the shared tasks and your own private ones, and its home may be in your folder.

### The Spaces line

**With one made space the line is called by its title** ("Recipes", with its name where another space you are in, the main one or a private one, has that title, `MarkLabel`; under the wiki's line in the section Spaces, the people icon before it; a long title is cut with an ellipsis) and goes to that space's home (`/groups/<name>`, tooltip "Recipes: anna, bo and carol see its pages").
**With several, or one beside private ones, each has a line** (`.nav-space`, `nav_spaces` in `templates/partials/modules.html`), called by its title, with its name only where another space you are in has that title, the main space's counting only if you are in it (`MarkLabel`, as its breadcrumb), and going to its home, in the order of their names, so a line keeps its place from one page to the next.
**Until you choose, up to ten spaces besides the personal and the main one, private and made together, each have a line, over ten (`spacesFew`) at most five private and five made ones** (`linesMost`): of the made ones the space on screen always, then the ones this browser opened last, the rest by name (`shownOf`).
**You can pin the ones you want, however few they are, or none**: from your first choice on the lines are exactly the pinned ones, in the order you gave them, and after them the one on screen, private and made ones each in their half.
With none pinned there is no line but the fixed ones and the last, "⋯ 5 more".
Which have a line is said in one place, for spaces and lists alike: `withLines` in `go/internal/web/sidebar.go`, given each half of a section (`named`); it says too which are ticked in edit mode.
**Those without a line are behind the section's last line, and which have one you choose from the ⋯ at the right of the heading** (More, and choosing the lines, below), the private ones first, a thin line, the made ones; from its menu **Manage spaces…** goes to Spaces.
Neither the wiki nor the default private space is in either: their lines always show.
A made space is called in both by its title with its name where they differ ("The garden (garden)": `SpaceLabel`; a title is anyone's to give, so two of one title are told apart), a private one as on its line; its lock is read out as Private.
A tick sends `POST /api/pin-space`, a new order `POST /api/pin-space-order` (`go/internal/web/spacepins.go`), whose answer is the section from the server's own templates (`pinned_lines`).
The pins are yours alone, a viewer's too, and are kept in your watch file (`pins`, in their order; without it you never chose, `[]` is none chosen; How watching works, below) by the space's folder, so your private `journal` (`~/anna/journal`) and a made space `journal` are two.
What can be pinned is what edit mode has a row for, so an archived space can't be; every other name is answered alike, whether there is such a space or not.
A pin of a space you left, or that is closed or archived, shows nowhere; it is kept, and works again when you are back.
A space deleted for good takes its pins along.
Where none of your pins is of a space you are in any more, no space has a line: the lines from before your choice don't come back.
With one made space beside private ones its line can go too (the strip keeps its icon, `data-strip`), and the thin line hides where nothing shared stands under the private ones (`Parted`).
With one such space, until you choose, there is its line alone, and nothing to choose: the heading's ⋯ has Manage spaces… only.
The strip has one icon for the made ones, Spaces (`.module-link[data-module="spaces"]`): with one the line itself, with several an icon the strip alone shows, which opens a menu of the made ones, each leading to its home, called as in edit mode, and last **Manage spaces…** (`.spaces-menu` with `data-module="spaces"`, in the same code; without JavaScript the link goes to `/spaces`; tooltip "Your spaces").
The menus list exactly the made spaces you are in, but the archived ones (`MenuSpaces`): those you only read too, never a closed space (Closed on Spaces lists it to who may reopen it), nor one of others' for an admin outside it (Spaces shows those); a made space's line is always one of theirs.
An archived space is named by the breadcrumb of its pages alone, on those too.
**In the strip's and the phone's menu the spaces this browser opened last come first**, the latest at the top; the others follow in the order of their names (`byRecent`, `nameSpaces`), so the space you mostly work in is at the top of them; the find field stays first and **Manage spaces…** last.
How it works: viewing a page of a made space, its home or one of its folders (`/folder/<path>`) sets the cookie `zone-recent-spaces` (`__Host-zone-recent-spaces` over HTTPS: The preference cookies in `docs/spec/security.md`; `rememberSpace` in `go/internal/web/sidebar.go`; a long-lived cookie, a year, as the space you work in is the same from one session to the next; `HttpOnly`, `SameSite=Lax`, `Secure` over HTTPS) to the last eight spaces' names, joined by dots, that space first.
Signing out, signing in, and the first request with a session that ended elsewhere (signed out on another browser, run out, its user removed), or with none left at all, a public wiki's too (the browser drops the session cookie after 30 days, these live longer) clear it and `zone-tasks-place` (`forgetRemembered`): both name spaces, which the next person on the browser may not be in.
The cookie is the browser's word, not the server's: it only orders, and chooses for a line, spaces `MenuSpaces` gives you in that request, so a name in it of a space you left, one ended, one of another user signed in on the same browser, or one that doesn't exist changes nothing in the menu or the lines and is never said back (writing it keeps only names of spaces you see); a cookie with a name no space can have (`SpaceNameOf`), or more than eight, is ignored whole.
The server orders the menu, so the order is the same without JavaScript.
**The menu of the spaces without a line opens on a find field ("Find a space…"), the strip's and the phone's menus with more than ten spaces in them** (`spacesFew`; as More on the Tasks page does with lists): typing keeps the spaces whose title or name has what is typed, in any case (**Manage spaces…** stays, the line between the halves goes once one has nothing left), ↓ goes to the first left and ↑ to the last (the field is in the arrows' round, to type again), **Enter** opens the first, Esc closes; the field is empty at each opening, and a long menu scrolls under it.
With several made ones the link itself goes to `/spaces`, the list of your spaces with their member lists (`spacesRoute`, `spaces.html`): what Ctrl+click, **g g**, the phone's tab and a browser without JavaScript get; with one they all go to that space's home, as the line does.
A page in a space's folder, and Spaces, make it the current module (Groups, which is people, is no module's); the phone's tab bar has the tab too, always under the word Spaces.

### The Private line

**Your default private space, the personal one, heads the section Spaces and goes to `/private`; your other private spaces have a line each under it, A–Z by title** (`namePrivate` beside `nameSpaces` in `go/internal/web/sidebar.go`; Private spaces in `docs/spec/spaces.md`), which of them as The Spaces line says.
**Its line is called by its title**: Private until you give it another on Spaces, or where its title can't be read, and with its name, "Private (home)", where another space you are in has that title (`MarkLabel`, as its breadcrumb).
**Its mark is a filled lock, the other private spaces' an outline of the same colour**; its tooltip is "Your default private space: only you see it", whatever its title.
In the strip's menu its row has the same mark and tooltip, and is the first (`.default-space`); a screen reader reads its title, then that tooltip, and the lock not as well.
The phone's tab says Private whatever the title, and so do the addresses.
On the strip, which has no such lines, Private itself opens a menu of them: the Spaces line's menu, markup, script and styles (`.spaces-menu` with `data-module="private"`), the default one first, then the other private spaces A–Z by title, each a lock and its label (`MarkLabel`: its title, with its name where it is also another space's title or Private), leading to its home (`HomeURL`), with the find field over ten; no list at the end and no order by last opened (no second cookie).
The phone's Private tab opens the same menu; without JavaScript both go to `/private`.

### More, and choosing the lines

Going to a space or list and choosing which stand in the sidebar are two things, in two places; both are one template and one script for spaces and lists (`moreMenu` in `go/internal/web/sidebar.go`; `nav_more`, `nav_dots`, `more_menus` in `templates/partials/modules.html`; `js/navedit.js`).

**To go to one without a line, click the section's last line, "⋯ 5 more"** (`.nav-more`): shaped as the others, but smaller and lighter, the dots where their icons are, the number that of the spaces or lists without a line.
It isn't there when each has one, nor in a folded section or on the strip.
It opens a menu of just those (`.spaces-menu` with `data-module="more-spaces"` or `"more-lists"`): a find field, which has the focus, and the names, each a link.
The menu opens beside the sidebar where there is room (`beside` in `openMenu`, `js/util.js`), else under or over the line, and never past the window's edge.
↓ and Space open it as Enter does; ↑/↓ go from name to name; Enter in the find field opens the first left; Esc closes and returns the focus.

**To choose the lines, click the ⋯ at the right of the heading, then Edit** (`.nav-dots`; with a mouse it shows on the heading's line, with the focus and while its menu is open, on a touch screen always, lighter).
The menu opens under the ⋯, right-aligned with it, so it stays within the column.
The menu of Spaces has **Manage spaces…** too.
Edit is there from two spaces or lists on, and once you have chosen also with one, so that its line can come back; for who may pin: lists not for a viewer, nor for anyone in sharing mode, where Lists has no ⋯.

**In edit mode the section's lines give way to a row for each space or list** (`.nav-edit`, `.is-editing` on the section): a find field, **Done**, then the rows, none a link, a tick on those with a line of their own.
The ticked ones come first, in their order, the others after them by name; of spaces the private ones stand above the thin line, each half in an order of its own.
Private, Wiki, My tasks, the Inbox and All tasks aren't in it: they always have their line.
A ticked row is moved by its handle: dragged with the mouse or a finger, or with ↑ and ↓ on it. While something is typed in the find field the handles are gone.
A row stays in its half, and the sidebar scrolls along at its ends.
Done stays in sight in a long list.
**Done** and Esc leave edit mode (Esc first lets go of a row being dragged), and so do folding the section, a window in which the names no longer show, and Edit in the other section: one is open at a time.
The heading's ⋯ isn't there meanwhile.
While it is open the task keys do nothing, wherever the focus is (`js/taskkeys.js`).

**Before the first change the lines you have are ticked, and the first change pins them with it**, so no line goes that you didn't untick.
The page sends the ticked ones along (`shown`), and the server takes them only while you never chose (`PinsBegun` in `go/internal/shared/pins.go`), in the one write that makes the change: of two tabs the second changes what the first saved.
With the last one unticked none is pinned, and it stays so: no line is left but the fixed ones.
A list made in the browser keeps the lines the same way (Pins in `docs/spec/tasks.md`); else a space is pinned in edit mode alone, a list there or with **Pinned** in its **List settings…**, a phone's only place for it.

**Each change is saved at once and shows on the page without a reload**: its answer is the lines, the number, the menu and the rows as the server draws them for the view the page is on, so an open editor and the view of the tasks last shown stay as they are.
What was pinned, made or deleted elsewhere shows with the next answer.
The changes go one after another (`changes` in `js/navedit.js`), a list made on the page and a dragged pill among them, and an answer is drawn only when no later change waits and no row is being dragged, so an older one never undoes what the page shows.
A change that is refused says why, and the rows are again as last answered; without an answer for 20 seconds, or with one that isn't those lines (a proxy's sign-in page), it says "Can't tell whether that was saved".

**Where some spaces or lists can't be read, the section says so** (`.nav-unread`), as the number and the rows may then lack some.
A first change is refused meanwhile: a line that can't be shown would be lost by it.
Once you have chosen a change is made: a pin of what can't be read stays.
Where your watch file can't be read, Spaces says "Your pinned spaces can't be read now" (`PinsUnread` in `go/internal/shared/watchfile.go`), has the lines from before a choice, and no Edit until it can.

**Without JavaScript the last line is a link**, that of spaces to `/spaces` (as the heading's ⋯ of Spaces is; Lists has none), that of lists to `/tasks`, where the row of pills then shows at every width (`@media (scripting: none)`), as its More has every list; the strip's Tasks icon is its link then too.

### The Tasks link

The Tasks link goes to **My tasks** (`/tasks?list=mine`; Lists → My tasks in `docs/spec/tasks.md`): one task app of what is yours: the tasks in your own lists (your Inbox, your private lists) and the shared tasks assigned to you, and the unassigned ones of the shared lists you choose.
In a wiki without lists the link goes to `/tasks`, which is the same tasks, and a viewer's to All tasks, `/tasks`, since a viewer has no My tasks (once they switched lists, it comes back to the one they were on, as below) (`tasksLine`).
A link or bookmark to `/tasks?mine=1`, the address of before, is redirected to `/tasks?list=mine`.
Its counts are of My tasks (Counts, below).

**Once you switched lists it comes back to the one you were on.**
Open a list, go to the wiki, press **g t** or tap the phone's tab: you are on that list again.
The strip's icon has the same link, which Ctrl+click follows; a click opens the menu of the lists (The Lists section).
The link goes to the view of the list switcher `/tasks` showed last in this browser — My tasks, the Inbox, a list or All tasks, without the tab or filter it had; never Updates, which is a page of its own — on every page, the phone's tab bar and **g t** too; the `/tasks` page's own link already names the view it shows.
It goes to My tasks (a viewer's to All tasks) again in a new browser session, and whenever you no longer see that view there: a list deleted or no longer shared with you.
A list's address that names no list (`/tasks?list=nosuch`) changes nothing.

How it works: `tasksPage` sets the cookie `zone-tasks-place` (`__Host-zone-tasks-place` over HTTPS: The preference cookies in `docs/spec/security.md`; `rememberTasksPlace` in `go/internal/web/sidebar.go`; a session cookie, `HttpOnly`, `SameSite=Lax`, `Secure` over HTTPS) to the switcher's key of the view (`mine`, `inbox`, `list:<ref>`, `all`).
The cookie holds nothing but that key, and `PlaceHrefFor` asks each time whether the user sees the view now (`ResolveList` on the lists they see, `HasInboxFor`), so a cookie that names a list someone else's, or one gone, links nothing.
A cookie, not the browser's storage: the server draws the link, so it is right at first paint and in a browser without JavaScript.
A new task goes to the **Inbox** (your own, private; The Inbox in `docs/spec/tasks.md`).
The lists you pinned are pills of the list switcher, and nothing else (Pins in `docs/spec/tasks.md`; `PinnedLists`, from your pins in your lists' registry, in their order; `PinnedListsFor(rq)` looks them up once per request).
Your other lists and all tasks are one click from there, in the task app's **list switcher** (Lists in `docs/spec/tasks.md`).
`/tasks` stays the view of every task that search results, task links and `g a` open.

### The Lists section

**The section Lists has the same lines on every view**: My tasks, the Inbox and All tasks, then the lists that have a line, and last the ⋯ with them all (`tasksLine` in `go/internal/web/sidebar.go`, `lists_rail` in `templates/partials/task_lists.html`; The lists in the sidebar in `docs/spec/tasks.md`), in sharing mode too, but for the Inbox.
A viewer has no My tasks and no Inbox, and All tasks has the count there; a wiki without lists has All tasks alone, with the count, and no ⋯.
**Which lists have a line goes by the rule for spaces** (`withLines`): once you have chosen, be it none, the pinned ones and the one on screen; before, all up to ten, over ten five, the one on screen always, then the one this browser showed last, then the first.
The Tasks link itself (`.module-link[data-module="tasks"]`) is the strip's icon, and what **g t** follows; where the sidebar shows its names these lines stand for it.

**On the strip, which has no lines, the Tasks icon opens a menu of the lists**, from every page, as Spaces does (the same markup, script, keys and find field, over ten rows): My tasks, the Inbox, the pinned lists in their order, the other lists you see, the main space's first, then by space and name, and All tasks.
Each is a link, with its lock or people; the views and the pins have the counts of the Tasks page's row, kept current with them; the current one is shaded, a list new to this browser has "new" beside its name, and opening the menu makes it seen.
It has exactly what that row and its More have, for a viewer and in sharing mode too, and nothing to manage: choosing the lines is the open sidebar's.
With Ctrl or the middle button, and without JavaScript, the icon is the link to the view shown last; so it is in a wiki without lists, which has nothing to switch to.
The phone's tab opens no menu: its Tasks page has the row of pills.

How it works: it is the menu of the last line ("⋯ 5 more", `data-module="more-lists"`), which has a row for the lists with a line too (`switchRows`; `.has-line`, hidden there), so a page carries each list's link once more only where it has a line.
Opened by the icon (`data-all`) it shows them all.
A pin or a list made on the page draws it again with the lines.
Opened by the icon it scrolls to the current row (`toCurrent` in `js/chrome.js`), the focus staying on the find field or the first row.
Where some lists can't be read, its first line says so, as the section does; a screen reader reads it as the menu's description (`aria-describedby`).

### The user menu

The **user menu**, opened by the **user button** (a round initial, with the name beside it where the sidebar shows names) at the sidebar's foot, on a phone at the top right, has who is signed in, then its items in groups, a line between them (`.task-menu-sep`, as in a task's ⋯ menu):

1. what changed: **Changes** (`/changes`, **g c**; with git: Version history in `docs/spec/routes.md`) and **Watched pages** (every change to what you watch; which of them are news is on Updates; Watching pages, below);
2. the settings: **Settings** (the settings pages, below) and **Admin** (admins; Managing users in `docs/spec/users.md`);
3. **Help** (the manual, `/help`: Help in `docs/spec/routes.md`), **Wiki guide** (the page `main/wiki-guide`, for every signed-in user where it is there: Finding a guide in `docs/spec/users.md`) and, where the deployment takes reports, **Report a problem…** (Reporting a problem, below);
4. **Sign out**.

A group with nothing in it is left out, with its line (no git: no Changes and no Watched pages).
An item with a shortcut shows its key at its right where there is a keyboard (`data-key`, as a task's menu does, no part of its name): **g c**, **?**.
It opens over its line, inside the window (scrolling in a low one); Esc closes it and gives the button the focus back.
On a phone the button is at the right end of the breadcrumb's row and opens the same menu, as a sheet from the bottom edge: Changes, Settings, Admin, Help and Sign out are there, and nothing of them in a row of the page's own (Top actions, below).

Past the first-run page everyone has a name, so the menu always has its user button; the setup page of a wiki not named yet has no menu.
A public wiki's visitor has no menu, only **Sign in**.
The menu is one template (`module_menu` in `templates/partials/modules.html`) and there for everyone but a visitor (`Account` in `sidebar`).

### Reporting a problem

Where whoever runs Zonewiki set an address for it (`ZONE_REPORT_TO`: Problem reports in `docs/spec/deployment.md`), every signed-in user, a viewer too, has **Report a problem…** in the user menu, on a phone in the same menu.
Its dialog takes:

| Field | |
|---|---|
| **What went wrong?** | Required, at most 10,000 characters |
| **Reply address** | Required; filled in with the user's confirmed mail address, and theirs to change |
| **Screenshot** | Optional: a PNG, JPEG or WebP file the user picks, at most 5 MB. Zonewiki takes no picture of the screen itself. The file goes as it is, with what a photo holds besides (often the place it was taken): the dialog says so beside the field |

**What gets sent**, folded, shows the rest of the mail word for word:

- from the server: Zonewiki's version, the wiki's host name, the user's name. The form can't say these otherwise;
- from the browser: the page's path (no query, none of its text, and "…" for the token of a welcome or a confirmation link), the browser's name for itself, the screen's and the window's size, and the last five errors of the page's scripts since it was loaded.
  Of an error only its name (`TypeError`) and its place go, never its message, which can quote a page's text or a search.
  The place is the path of one of Zonewiki's own scripts (under `/public/`) and the line; for an error from anywhere else, or one whose stack doesn't tell its message from its places for certain, there is none.

Nothing else is added: a wiki holds what its users wouldn't publish, and whoever runs it is often not one of them.
So the user sees all of it before it goes, and a page's text goes only if they paste it.

**Send** says that the report is on its way once the mail server (or the mail folder) has it, or why it isn't; what was typed stays in the dialog until then.
While it is on its way the fields can't be changed; the dialog may be closed, and its next opening on the same page says how it went.
Leaving or reloading the page meanwhile would lose the text and the answer, so the browser asks first (`beforeunload`), and only then; Sign out asks as for any text not saved.
A form that takes longer than 5 minutes to come, or waits as long for the user's report before it, isn't sent, and the dialog says so (Slow clients in `docs/spec/security.md`).
After five reports in a row a user waits a minute before the next, then twice as long each time, up to an hour, as after wrong passwords; a day without one clears it, and so does an exit of a Zonewiki that exits when idle (The counts in `docs/spec/security.md`).

`POST /api/report` (`go/internal/web/report.go`, the browser's part `public/js/report.js`) answers only a signed-in user, one held at "confirm your address" too (Requiring a mail address in `docs/spec/users.md`); without the setting it isn't there.
It reads the form part by part, each up to its limit, and tells the picture's kind by its bytes.
The form has five minutes to come; after it the user is looked up again, and one disabled, removed or signed out meanwhile is sent to sign in, as anyone who isn't.
Text, address and picture are neither stored nor logged; with the mail folder the mail's file is there until it is sent.
A report that couldn't be sent is logged by the step it failed at and the mail server's reply code (`store.MailFailure`), never by the server's words, which may quote the report.
Tests: `go/internal/web/report_test.go`, `tests/test_report.py`, `tests/e2e/test_report.py`.

### The settings pages

**Settings** in the menu opens the pages about you, which show each other as a row of tabs above their heading (on a phone the row scrolls sideways, the open tab in sight, a fade where it goes on):

| Tab | Page | Who has it |
|-----|------|------------|
| **Assistant** | Connect an assistant: your MCP token and your assistants' connections (`/assistant`, `docs/spec/mcp.md`) | everyone |
| **Password** | Change password (`/password`, Signing in in `docs/spec/users.md`) | whoever signed in with a password of their own: not a shared account |
| **Notifications** | your mail address, set and confirmed, and what Zonewiki mails you (`/notifications`, Notifications in `docs/spec/users.md`) | a user of a wiki that sends mail |
| **Appearance** | light, dark, or as your device, for this browser (`/appearance`, Light and dark in `docs/spec/rendering.md`) | everyone |
| **Groups** | your groups, and where you make one (`/groups`, Groups in `docs/spec/users.md`) | everyone |
| **Spaces** | your spaces, and where you make and manage one (`/spaces`, Making and managing a space in `docs/spec/users.md`) | everyone |
| **Usage** | how much the wiki is used, as counts a day (`/usage`, Usage in `docs/spec/users.md`) | admins |

Settings opens the first, Connect an assistant: the one a new user looks for.
The breadcrumb of Connect an assistant, Change password, Appearance and Usage says Settings; Groups and Spaces keep their own (Spaces is also the Spaces line's page: The Spaces line).
Help and Sign out are not settings and stay in the menu, as Admin does: it is about the wiki's people, not about you.

How it works: each tab is a page of its own at the address it always had, so a link to one, the back button and a browser without JavaScript need nothing new, and there is no `/settings` route.
`settingsTabs` in `go/internal/web/views.go` says which pages who asks has; the page shell carries them (`Settings`) for the menu, and the view that is one of them says which (`shell{settings: …}`, `SettingsTab`), for the row (`settings_tabs` in `templates/partials/settings_tabs.html`, the admin page's `.admin-tabs`).
With fewer than two pages there is no row and no Settings: the menu names the one page.
Everyone with a name has at least four (Assistant, Appearance, Groups, Spaces), so that is only a safeguard.
**One look**: the settings pages and the admin page's tabs are `.sheet.settings` (`style.css`):
the tabs (the current one shaded), the page's heading, a line on what the page is for, then its parts;
three sizes of text (the page's, help and what stands beside at .85rem, labels and table heads at .8rem), links in the link colour, code in the mono face,
and buttons and fields in the page's font, not the browser's own for controls.
**Which texts a page shows** is judged text by text, so that what is left is read:

| The text | Where it goes |
|----------|---------------|
| says what its label, button or heading says already, or what the manual explains | out, or down to the words that are new |
| is needed once, to know what a choice means: who may read, write or own, what Listed does | behind the **?** beside its label or heading |
| warns before a risky or lasting step: Close…, Leave…, private for good, that admins see a space and can add people | stays in sight beside the step |
| is an error, a state (without an owner, listed, Asked, archived) or a question before a change | stays in sight |

A fact about a thing listed (who is in a space, its address) goes into what the row unfolds, never behind the **?**, and whoever could read it before still can.

**The ?** (`help_tip` in `templates/partials/help_tip.html`, `.help-tip` in `style.css`, `js/helptip.js`): a small round button named "About" and what it explains, described by its text.
`{{template "help_tip" (dict "ID" "help-listed" "About" "Listed" "Text" "Every user sees …")}}` puts it after a `<label>` or a heading, never inside, where its words would join the label's name; `ID` is the page's own id for the text, one per use (a row's with the row's name in it).
Its text is plain, a sentence to three, without a link: what has to be clicked isn't help.
It opens while a pointer rests on it or on its text, and by a click, a tap, Enter or Space, which keep it open; Escape, a click elsewhere, Tab or another one closes it.
It is the browser's popover, over everything on the page, so without JavaScript a click opens it too, in the middle of the window; `js/helptip.js` adds the hover and places it under its button, or above where only there is room, inside the window's sides.
On a touch screen the button takes a tap 44px across.
With `"Dot" true` it shows a green dot in place of the question mark (`.help-dot`), as in the search dialog (Search mode).

**New …** (`.settings-new`; Invite user on the admin page): a page's form that makes one more of what it lists is a `<details>` right after the heading, its button on the heading's line at the right end.
The form has an id (`#new`), which a link opens it by, and after a refusal the page comes with it open, the reason above it and the fields as they were sent.
Groups has an admin's form for a group of groups in it too, under the other.

**A row's forms** (`.groups-list`, `.group-manage`): a space, a group and a token (Assistant) are a quiet row each, what it is at the left and at the right the button, **Manage…** or **Leave…**, a `<details>` that unfolds the forms under the row, across its width; the last button stays where it was.
On a phone (up to 640px) the name has who is in it under it, and the button is at the right of the two; only a closed space's two buttons wrap.

Tests: `tests/test_settings_pages.py`, in a browser `tests/e2e/test_settings.py` and `tests/e2e/test_appearance.py`, the ? in `tests/e2e/test_help_tip.py`, and from the menu `tests/e2e/test_private.py`.

### The team's doors

What is for working with others shows only to someone who isn't alone in the wiki: `team` in `go/internal/web/views.go`, true when another user is in the settings, not disabled and not a pending sign-up (a viewer counts: they read and are told); false for a visitor and for no name.
The page shell carries it (`pageShell.Team`, `<body data-team="1">`), and so do the routes that draw a door themselves.
Behind it: the **@** chip of the task filter, **Follow** and **Tell…** on a task, **Follow this list**, **Discuss…** (Page menu in `docs/spec/rendering.md`), the **By person** tab, the Unassigned line, and the **By** filter of Changes.
The assigning doors need someone assignable besides who asks too (`CanAssign`: not a viewer, disabled or pending): the Assignee field, **Assign…** in a task's menu, **a**, and the editor's task settings' Assign.
What the data holds shows all the same: a task's assignee and followers, an `@name` or `from:` typed into a filter.
Kept for one alone: **Invite people** for an admin (the way out of being alone), the Groups and Spaces tabs, the search's Where menu.
The page reads the settings once: a user added after it was drawn brings the doors at the next page load.
The server decides who may do what anyway; the flag only hides doors.

### Current module

`currentPlace()` names each view's: `/tasks` → tasks; `/notes`, a note and its history → notes; a page or folder in one of your private spaces, the private home included → private; one in a made space, and the settings tab Spaces → spaces; every other settings tab (`shell.settings`, so a new one too), the admin pages, `/search`, `/updates`, `/login` and `/oauth/authorize` → none; everything else, a place you don't see too → wiki.
`layout.html` puts it on `<body data-module>` (not in the editor).
The server marks the matching `.module-link`s `aria-current="page"` (`sidebarOf`), so the highlight is there at first paint.
Among the lines of spaces it is the line of the space on screen (`currentPlace`), and the strip's **Spaces** or **Private** is `aria-current="true"`, which only the strip shades, as it hides the line (`LineCurrent`).
With several, no space's line is on `/spaces` and on a page of an archived space, only the strip's **Spaces**; the line called by your one made space is current on its pages and, where you are in no other space, on `/spaces`, never on a page of an archived one.
The phone's tab, which only says Spaces, is current for all of these.
In the section Lists it is the line of the view `/tasks` shows, none for an address that names no list.
So one line of the sidebar is shaded, never two; none on a view of no module (Search's results, the settings pages).

### The sidebar

The **sidebar** (`sidebar` in `templates/partials/sidebar.html`, `nav.sidebar.module-switch`, a landmark named Zonewiki; the phone's tab bar is Modules) stands at the window's left on every view but those before a login (`shell{noActions: true}`: no module links, so no sidebar, and no room kept for it).
From the top: the logo with the word Zonewiki, leading to `/`, and 🌐 beside it (`.remote-badge`) with `ZONE_ALLOW_REMOTE`; in the same row at its right **Updates**, a bell with how many things are new (`.top-updates`; Updates, below), and the button that collapses it (`.sidebar-toggle`; Collapsing the sidebar, below); **Search** with its shortcut (`.top-search`, Ctrl+P; `.top-search-key`, `⌘P` on a Mac); then the modules (The order), a line each (`nav_item`), the current one shaded, in sections.
At its foot: the **user button** (`.top-user`; The user menu), or a public wiki's visitor's **Sign in** (`.top-signin`).
Wiki is called by the main space's title (its whole title the tooltip); who isn't in the main space has no such line.
Its modules and places are what `sidebarOf` gives and nothing else: once per view, in `page`.
On `/tasks`, and nowhere else, all the task lists stand under Lists (The lists in the sidebar in `docs/spec/tasks.md`).

| Window | Navigation |
|---|---|
| to 640px | none: the tab bar at the bottom (Action bar, below), the logo at the breadcrumb's start, and at the top row's right end the bell and the user button, or Sign in (Top actions, below) |
| 641 to 1023px | a **strip** of icons, 3.5rem, each line's name its tooltip and read by a screen reader (`.module-label`, hidden from sight), the counts and Notes' lock at the icons' corners, the bell under Search, the initial or Sign in's icon at the foot |
| from 1024px | 14.5rem, with the names; the strip once it is collapsed |
| the editor with its preview beside it, below 1600px | the strip, so the text and the preview (at least 20rem) have the room |

**CSS alone decides**, by the window and by the class the server puts on `<html>` for a collapsed one: `--nav-w` on `:root` is its width, `body` is padded by it and `main` centres in the rest, so every view stands beside it alike and nothing moves after the first paint.
Its look goes by its own width, not the window's (`container: nav / inline-size`): the strip is the base, the names come in `@container nav (min-width: 12rem)`.
It is `position: fixed` from under a notice to the window's foot and scrolls on its own; print has none, and no room for it.
The bell is one link, in the row's order in the markup; the strip moves it under Search (`order`), and Tab follows what is seen (`reading-flow`; a browser without it goes to the bell before the sidebar's button there).
The menus of spaces and lists (`module_menus`, `.spaces-menu`) stand right after its `nav`, not in it: a size container would place their fixed boxes, and **Tab** from an open one closes it and goes on to the page.

**"Skip to the page"** (`.skip-link`) is the first thing Tab reaches from 641px, and shows only then: it leads past the sidebar to the top bar (`#the.page`, an id no heading's can be).

#### Sections and folding

A thin line sets each section (`.nav-section`: Spaces, Tasks) apart, on the strip too.
**Its heading is a button that folds it**, and unfolds it again: a click, or **Enter** or **Space** with the focus on it (`aria-expanded`).
Folded, a section keeps the line of the view on screen alone, or none, and Lists' heading shows the due count its lines had.
The arrow after the name shows under the pointer, with the focus, while the section is folded, and always on a touch screen.
The strip has no headings and shows every icon, whatever is folded.

- **Remembered** in the cookie `zone-nav-folded` (`foldCookie`; The preference cookies in `docs/spec/security.md`), for a year: the folded sections' keys (`spaces`, `tasks`) joined by dots, cleared when none is; any other key (`private`, of a section there was) counts for nothing.
  The server reads it (`navFolded`) and draws the sections folded, so the first paint is right.
- A section the view doesn't have (Spaces for a viewer in none) keeps its place in the cookie.
- Without scripts a heading does nothing; the sections go by the cookie.

#### Collapsing the sidebar

The **Sidebar** button at the right of the logo's row, or **b**, collapses the sidebar to the strip and opens it again (`js/sidebar.js`; `aria-expanded` says whether the names show).
What it does depends on whether there is room for the names beside the page, which the script asks the stylesheet (`--nav-fits` on `:root`), so no width is written twice:

| Room | Windows | The button |
|---|---|---|
| yes | from 1024px, but not beside the editor's preview below 1600px | the page moves, and every page after is drawn the same way |
| no | the rest from 641px | the sidebar opens **over the page** (`.sidebar.over`), which stays where it is; nothing is remembered |

- **Remembered** in the cookie `zone-nav` (`navCookie`; The preference cookies in `docs/spec/security.md`): `1` while it is collapsed, cleared when it is opened.
  The server reads it and puts `nav-collapsed` on `<html>`, so the first paint is right.
- **Over the page** it covers what is fixed there (the selection bar), with a backdrop (`.sidebar-backdrop`) that takes every click beside it; menus and dialogs open over it.
  **Esc** closes it (the focus goes to the button), so do a click beside it, the focus going elsewhere, a window wide enough, the preview closing, and leaving the page.
  The Tasks page's keys do nothing under it; beside it, **Enter**, **Space** and **Tab** on one of its lines or buttons are that one's, with a task selected too.
  A menu opened from it isn't elsewhere: Esc closes the menu first, then the sidebar.
- A line or heading with the focus that goes with the names (a task list's) leaves it to the button.
- **b** does nothing while you type, in a presentation, or with a dialog, a menu, the page's contents (**On this page**) or a date picker open.
- Without scripts the button stays hidden and the sidebar goes by the window's width and the cookie; a page before a login has neither button nor class, a phone shows neither.

### The breadcrumb

The breadcrumb shows where the view is, as the server draws it, and no script adds to it: the place or the main space, the folders, the page.
On a phone the logo stands before it, the way home (`.breadcrumb-home`); from 641px the sidebar has it.
Where the row has no room for every name (a deep folder; the row, as wide as a sheet, leaves a few names next to the top actions, a phone fewer), the folders in the middle leave it, the outermost first, and a plain "…" stands in their place, until each name left shows whole or at least 72px of it (A narrow breadcrumb in `js/chrome.js`, `.crumb-off`, `.crumb-more`); the first crumb, the nearest folder, the page and what follows it (History, a version) stay, and a wider window shows the folders again.
The folders are the crumbs the server marks `.crumb-folder` (`Crumb.Folder`, a link or a plain word alike).
A folder left out is out for a screen reader and the keyboard too (`display: none`, so Tab never lands on a link that isn't seen), and the "…" is `aria-hidden`.
Deleted Pages and Uncommitted Changes are in no space: their breadcrumb starts with their own name (`builtInBreadcrumb`).
The main space's crumb is a link wherever its view would list something for the asker, also on a page not made yet (`buildBreadcrumb` asks `FoundFolder` for the top, a walk of the main space's pages, never into `spaces/`, up to the first one found), and a plain word where that view would answer 404.

The navigation trail, the last six views visited in the tab (each view with a `data-slug` on its breadcrumb), is recorded by `js/chrome.js` with its title and, for a place's own folder, the place's sign (`data-sign`), and shown in the search modal, not in the breadcrumb (Recently visited, above); Delete goes back to the page before it.
A page's key there is its slug, a view's one that is no page's (`/uncommitted`, also that of a page opened from Uncommitted Changes; `_deleted`, `folder:recipes`), so a page and a view never take each other's place.
The trail is its user's: it is kept in `sessionStorage` with who visited (the body's `data-user`), and who signs in next in the same tab starts a trail of their own, never seeing the pages (nor their titles) of the one before, which may be in a space they aren't in.

### Top actions

The **top bar** (`.top-bar` in `layout.html`, first in `<main>`) is one row of flex items: the breadcrumb (a view's block `crumbs`), the status badges and the top actions, which end on the content's right edge; the path takes the room they leave.
The breadcrumb comes last in the markup and first in the row (`order`), so Tab reaches the uncommitted count and the Sharing chip before the path.
Its height is one CSS variable, `--top-bar-h` (the 2.25rem row and a .5rem band above and below it, which its margins take back).
While the editor is open (`body.editing`, at every width) the whole bar sticks where it is (`--top-bar-top` from the window's top, below a wiki notice; the page's colour above and beside it covers what scrolls there), so it doesn't move when the text scrolls; what sticks under it (the right column, the markdown format bar, the preview) starts below it, and what the browser scrolls to, the visual editor's caret too, stops below it (the root's `scroll-padding-top`).
That padding also takes the editor's bar (`--edit-bar-h`, on a phone too) and a line more, so the line typed on or moved to with the arrows stays in view; no script measures the caret.
Where the path has less room than its separators and "…" need (about 641px), it runs on under the badges and the top actions, which lie over it on the page's colour and keep their clicks.
A view without a path (search, a new page) has the bar over its top, out of the flow, at `main`'s padding (`--main-pad-top`, `--main-pad`, set on `:root`); a view without the top actions has no bar row (`display: contents`): on desktop its badges and 🌐 lie over the row's place, out of the flow, so its content starts where it would without them.

The **top actions** (`templates/partials/top_actions.html`, `.top-actions`) sit at the top bar's right end: **Sharing** (`.top-sharing`, an amber chip with the eye, `aria-pressed="true"`), only while sharing mode is on, a click turns it off (see Sharing mode).
It takes no room while it is off: it is switched now and then, and the switch on is **S**.
Without it the element stays, empty: CSS tells the pages before a login by its absence.
The row's last item, the chip or the uncommitted count, ends on the content's right edge, on a page right before its Edit and ⋯, which end there (Page header in `docs/spec/rendering.md`); the chip has a fixed width, so the row's width doesn't depend on the font.
There are no "new" buttons on desktop: a new note is `c n` (`openNewNote`), a new task `c t` (`openDefaultTask`); the row stays calm, and phones have both in the action bar.
**On a phone (≤640px) the bell and the user button** (a visitor's **Sign in**) are at the right end of the breadcrumb's row; Search is in the tab bar, and the Sharing chip is a desktop's.
They are in the markup once, as the sidebar's own children: there its `nav` has no height, everything else in it is `display: none` (for a screen reader too), and these lie over the row's end (`position: absolute`, below a notice), scrolling away with it.
`.top-actions` keeps their room, by what is there (`--top-end`, by `:has()`), so the path ends before them.
While the editor is open neither shows: the editor's Preview, Done and ⋯ have their place (The editor's bar in `docs/spec/editor.md`).
So a phone's page starts with the top bar, with no row above it: the row is as high as the button (2.25rem, a finger's size).
They replaced the round New and Search buttons in the bottom-right corner, so desktop toasts have the bottom corner to themselves again.

### New task from anywhere

`openDefaultTask` in `js/actions.js` (`c t`, and the phone's **Task** tab outside the tasks module, where it presses the view's New task: The Task tab, below): the task goes into your Inbox and starts today, so it is on My tasks' Today.
**`c t` is the same on every page**: it presses no list's **New task** (a list's own new task is **n** or its New task).
It opens a task list app's edit modal for a task in the Inbox (`openEditModal` takes `list`, `tags`, which replace the filter's even when empty, `keep` and `start_date`): the page's own task app (an embed, `/tasks`, the editor's hidden one),
or on a page without one a hidden one loaded on demand (`loadHeadlessTasks`: `GET /api/tasks/headless`, the headless embed without its scripts, then `tasks-core.js` and `tasks.js`; once per page),
so you stay on the page and a toast says "Added “…” to your tasks".
Should loading fail, where the Tasks link goes (or `/tasks`) opens with `?new=1`.
The dialog says which list the task goes to (Where a new task goes in `docs/spec/tasks.md`).
**g t** goes where the Tasks link goes (`tasksLinkHref`: where the Tasks module link points, else `/tasks`).

### New pages

A new page comes from a link to it (a missing wikilink opens its editor, `docs/spec/rendering.md`); from a note and its **Move to wiki**, which asks what links to it; or from a folder view's **New page here** (The folder view), which the folder view lists unlinked.
There is no other New page button and no shortcut (browsers keep Ctrl+N for a new window), a place's home included:
a private or a group's page starts from a link on a page of that place, which makes it there (A new page from a link in `docs/spec/spaces.md`), or from `[[` completion's offer of a page there.
`/new`, the form for a page's name, is left for a browser without JavaScript, and is what New page here opens.

### Action bar

The **action bar** (`action_bar` in `templates/partials/modules.html`, `nav.action-buttons`) is the phone's: three groups set apart by dividers (`.action-sep`), as on desktop:

- the modules (`.action-module`, each drawn by `nav_item`; signed in a divider between Wiki · Private and Tasks · Notes);
- the two "new" actions (`icon_new_note`, `icon_new_task`; on desktop only their shortcuts), **Note** (`.action-new-note`, a new note, `openNewNote`, `c n`) and **Task** (`.action-task`, a new task);
- and **Search** (`.action-search`, Ctrl+P, `openSearchModal`).

Navigation and actions apart, so the "new" buttons say what they make instead of a bare +.
Hidden on desktop (the sidebar).
At ≤640px it is a bottom tab bar across the full width: Wiki · Tasks · Notes | Note · Task | Search (signed in Wiki · Private | Tasks · Notes | Note · Task | Search, Private with a lock icon, Notes with a small lock at its icon's top right: `.action-lock`),
icon over label (the Wiki tab's is the logo's drawing as a line icon: the open frame with its small square; it says Wiki whatever the main space's title, which is its tooltip, and who isn't in the main space has no Wiki tab),
the current module in the accent green,
each at least 44px.
The Tasks tab's counts stand right of its icon, due above Today, centred on the icon; they may reach a little past the tab's edge, clear of the next tab's icon (at ≤360px, seven tabs ~40px wide, the pills are narrower), and the tabs keep one width, the icons evenly spaced.
`shell{noActions: true}` omits it, and the editor and the login page leave it out.
On phones it is hidden via CSS `:has()` whenever an input/textarea/select has focus, because the on-screen keyboard owns the bottom edge then, and `main` gets extra bottom space so the bar never covers the page's end.

#### The Task tab

**Task** (`js/actions.js`): in the tasks module it clicks the task app's own **New task** (`#task-add-btn`, My tasks' or the Inbox's (`data-home`) on a page with one), so the view's tags and dates apply; elsewhere it adds a task to your tasks as `c t` does (`openDefaultTask`).

#### Taps on the bar

A tap on the bar acts on its `touchend` (`item.click()`) and cancels the browser's own click (`preventDefault`; a long press over 500ms or a move over 10px is left to the browser).
Firefox for Android as an installed app, its toolbar scrolled away, draws the bar lower than it lays it out, so a tap on the strip under the labels landed below the bar's box, on the page (on the tasks a card, selected and scrolled into view).
So the tab is found by position, in capture listeners on `document` before the page sees the touch: a touch on the bar, or below its box where nothing covers the bar (`elementFromPoint` at its bottom edge; a menu's bottom sheet or a dialog does), goes to the tab nearest its x.

### Counts

The Tasks links (sidebar and tab bar) carry counts of My tasks (`.module-counts`), each hidden at zero.
They replaced the separate due badge at the top left.

#### What they count

| Count | Class | What |
|-------|-------|------|
| Due | `.module-due`, orange | tasks due today or overdue |
| Today | `.module-focus`, muted | tasks for today by Today's rule (`TasksCore.isFocus`: started, or due today or earlier), whatever tabs My tasks has |
| New | `.module-new`, filled in the accent | how many tasks have news for you (`UpdatesFor`: given to you, commented on, a mention, closed or reopened …; News on your tasks in `docs/spec/tasks.md`), open or recently closed: such a task often has no date and is in neither of the others. **Not on the Tasks links** nor on My tasks: it is part of the bell's count (Updates, below) |

`taskCounts()` counts My tasks (`MineFilter`), which is every task in a wiki without lists, and, for a viewer, who has no My tasks, what All tasks shows them.

#### How they show

**They show one number** (CSS, `.module-link .module-focus`): what is due.
How much is for today is in the link's tooltip, like "Tasks: 5 for today · 1 overdue · 1 due today" (`taskCountsTitle`, in the page and in the counts' answer), and a Today tab, where a view has one, says its own.
What is new for you is not a count of Tasks: Updates' bell has it (Updates, below).
The other counts are still in the page, for the tooltip and the list switcher's pills, which keep their numbers.

#### How they stay current

The server renders them into the page (`taskCountsOnce`, once per request, into `partials/modules.html`), since filling them in by a fetch after the page had painted made the link change width on every load (flicker).
`refreshDueBadge` in `js/chrome.js` refreshes them from `/api/tasks/due-count` every minute while someone uses the page (`whileUsed` in `js/util.js`: a key, the pointer or a scroll since the last time; a tab nobody is at asks nothing), on tab focus, on a back/forward-cache restore and after tasks writes (`tasks.js` calls it).
An error's answer leaves the numbers and the tooltip as they are.

### Status badges

The **status badges** (`.top-badges`) are the uncommitted count and, in a view without the top actions, Sign in (below).
The uncommitted count is asked from `/api/uncommitted` when a page loads, when its tab comes back and every 30 seconds while someone uses the page (`whileUsed`, as the Tasks counts above).
The tasks' due count is on the Tasks module links (Counts, above).

They are in the top bar (Top actions, above).
The remote 🌐 (`.remote-badge`) is in the sidebar, beside the logo; a view without one has it in the top bar.
On desktop they sit at the top row's end, before the Sharing chip, centred on the row.
The row aligns to `main`'s side padding (`--main-pad`): the path starts on the content's left edge, the last item ends on its right edge.
At ≤640px they are in the breadcrumb's row too, left of the bell and the user button, and 🌐 is hidden, since on a phone remote access is a given.
The path gives the count its room once it shows, and the row keeps its height, so nothing moves down or up when the count comes after the page is drawn.

**A view without the top actions** (the pages before a login: Top actions are not there) has no menu, so there the badges hold **Sign in** for a public wiki's visitor.
On a phone such a view keeps a row of its own for them above its content (the bottom edge is the keyboard's or the tab bar's); the row keeps its height whether the count shows or not.
Who is signed in has no Sign out there: it is in the menu of the page one comes back to.

---

## Updates

**Updates** (`/updates`) is the one place that says what is new for you, whatever it is about: a page of its own, outside Tasks.

| | |
|---|---|
| The bell | in the sidebar's top row, left of the button that collapses it, on the strip under Search, on a phone at the top right, on every page: `.top-updates`, a link to `/updates` |
| Its number | how many things are new for you (`updatesCount`), on the bell's corner (`.top-updates-count`); no number when there is nothing, and the bell stays |
| The page | a section a kind of news, **only the kinds that have some**, each heading with how many of its rows are unread (`.updates-count`); the numbers add up to the bell's. Its sheet is as wide as any view's without side columns (Notes, Changes) |
| **Mentions on pages** | the pages that name you since you last opened them, the latest first: the page's title (its heading) and the folder it is in, who wrote it, how long ago (the exact time when you point at it), and under them **what the text says where it names you**, a line or two. The row leads to the page, at the name (Mentions on pages, below). A page someone told you of is a row here too: "**anna** wants you to see this", and under it the line she wrote; it leads to the page (Telling someone about a page, below) |
| **Asks to join** | who asked to join a space you own, within a day: the space's title, "**carol** asks to join", how long ago, and under them where to add them; the row leads to Spaces (Ask to join in `docs/spec/users.md`) |
| **Pages you watch** | the watched pages others changed since you last looked, the latest change first: the page and its folder, who changed it and how often ("bob and carol changed it · 3 changes"; an assistant's change says so), how long ago, and **What changed**: everything since you last looked as one diff, from the version you saw (A diff in `docs/spec/rendering.md`). At most 30 pages are listed, then how many more, with the link to all of them. Without git there is no such section (Watching pages, below). Where some of them couldn't be read, a line at the top says so |
| **Guides for you and your assistants** | the guides others changed since you last looked, watched or not, a row a space (When a guide changes, below). The wiki's guide: "**The wiki's guide** was changed by alice · 3 changes", how long ago, **What changed** and its page behind the whole row. Any other row, and the wiki's where more than one of its names changed, says "Recipes: 3 guides changed" and unfolds into its guides, each with its title, its name, who, when and **What changed**, the latest 30, then "And 12 more". Who changed it, how often and **What changed** only for who reads the guide's past. **Mark read** takes the whole row, those not listed too, and the row counts as one. What couldn't be read, a line at the top says |
| **Tasks** | the tasks with news for you: the task app in its Updates mode, embedded as a page embeds a task list, so a card is opened, commented and ticked off as anywhere (Updates in `docs/spec/tasks.md`: what a card says, reading one, a task read) |
| A row | all of it leads to its page (a row of several guides has a link each, and leads nowhere itself), not the title alone (**What changed** and **Mark read** stay their own) |
| Reading one | opening it (the page, what changed, the task), or **Mark read** at its right end, which reads it without opening it. What was read stays where it was, dimmed, until you leave the page |
| **Mark unread** | on what you read there, in the place of **Mark read**: it is news again, as it was. A mention, a guide or a watched page can be made unread for a day after **Mark read**, and only what **Mark read** read: what you opened is read |
| **Mark all read** | beside the heading, while there is news: everything read at once, the mentions, the guides, the watched pages and the tasks' news. It then says **Undo**, which puts back what it just read, and only that, until something else is unread or you leave the page |
| Nothing new | one line, **You're all caught up.** (not while some pages you watch, some guides or some tasks couldn't be read), and no empty section. The page explains nothing else: its sections say what they hold, and every change to what you watch is the user menu's **Watched pages** |
| It stays true | while the page is open, a mention, or a guide's or a watched page's change that comes in shows without a reload, when the bell's number is asked again (every minute, and after a write); coming back to it with the browser's Back, it is loaded again, so what you opened from it is gone |
| **g u** | goes to Updates from any page (Keyboard Shortcuts, below) |
| Who has it | whoever is signed in, a viewer too; not in sharing mode (what others wrote to you isn't shown), not a visitor. Without it `/updates` goes to the home page and there is no bell |

It is grouped by kind, not one list by time: a kind is read as a whole, as in the morning's mail.
The list switcher of Tasks has no entry for it, as it is no view of Tasks (Updates in `docs/spec/tasks.md`); `/tasks?updates=1` redirects here.

How: `go/internal/web/updates.go` (`updatesPage`, `updatesCount`: the tasks with news, the mentions, the rows of guides and the watched pages with news together), `templates/updates.html`; the bell is the page shell's (`pageShell.Updates`, `partials/sidebar.html`), and its number comes with the Tasks counts every minute and after a write (`updates` in `GET /api/tasks/due-count`, `refreshDueBadge` in `js/chrome.js`).
**The rows** are `MentionsShown` (`go/internal/news/mentions.go`: `shownTitle` reads the page's heading, `mentionSaid` the line that names the user, as plain text, at most 240 characters around the name) and `WatchedShown` (`go/internal/news/watch.go`: `changesSince` reads the page's latest 50 commits back to the one seen, for who changed it, how often, and the version the diff starts from), and for the guides `GuideShown` (When a guide changes, below).
**Reading**: `POST /updates/read` reads the mentions (`mention`, once a page) and the watched pages (`watched`) it names (Mark all read names every row; a form that names none is refused, 400); what it took is kept in the user's watch file under `read` (`MarkReadUndo`: the mentions as they were, and what the user had seen of each page before), for a day after the last of them, and `POST /updates/unread` puts back from there what it names (`MarkMentionsRead`, `UnreadMentions`, `ReadWatched`, `UnreadWatched`).
Where the watch file can't be read or written, both answer 500, never 204, and the page says "Not saved" (`updatesMarked`).
A page opened is read for good: nothing of it is kept.
The tasks' news the task app reads itself (Updates in `docs/spec/tasks.md`).
**In the browser** `js/updates.js` keeps the page: the sections shown, their counts, the line for nothing new, the heading's button (**Mark all read**, or **Undo** with what it read: the rows' slugs and the tasks' ids; what a refused Undo didn't put back stays in it, to be tried again);
the task app says how many cards it shows and how many are unread (`zone:updates-tasks`), and reads or puts back its tasks when asked (`zone:updates-read`, `zone:updates-unread`, each answered with the tasks' ids).
`refreshDueBadge` says the counts it got (`zone:counts`), and when the bell's number without the tasks' is not the number of unread rows, the rows are asked for again (`GET /updates?rows=1`: the template `updates_rows` alone) and put in the place of those shown, a row read here kept after them.
Tests: `test_updates_is_a_page_with_the_tasks_that_have_news` in `tests/test_task_notify.py`, `test_a_row_says_the_page_its_folder_and_what_was_written` and `test_a_mention_is_marked_read_and_unread_again` in `tests/test_page_mentions.py`, `test_updates_says_everything_since_you_looked` and `test_a_watched_page_is_marked_read_and_unread_again` in `tests/test_watch.py`, `test_updates_rows_are_read_unread_and_undone` and `test_updates_sheet_is_as_wide_as_other_views` in `tests/e2e/test_task_assignee.py`.

### When a guide changes

A guide steers the assistants of everyone who reads it (Guides in `docs/spec/users.md`), so each of them is told when someone else changed it, on Updates and in the morning's mail (The morning's mail in `docs/spec/tasks.md`), a viewer too, whether they have an assistant connected or not.
It is a kind of news of its own, not a watch: nobody has to watch a guide for it, it is not among what **You watch N things** lists, and nobody can turn it off, an admin neither.

| | |
|---|---|
| Which guides | the wiki's, by each of its names at the top of the main space (`main/wiki-guide`, `main/AGENTS`, `main/CLAUDE`, in any case); a made space's, at its top and in its folders; those of the main space's folders |
| A guide of your own | no news: in your personal space or a private one it is yours and your assistant's alone. A watch of it tells as of any page |
| Who is told | of the wiki's guide every user; of a space's who is in that space now, and nobody else, an admin neither |
| **A row a space** | "Recipes: 3 guides changed", with each of them in it and one **Mark read** for all; the wiki's guide, "The wiki's guide changed", is a row of its own, also beside the main space's folders'. The bell counts a row as one. What is read is kept a guide |
| What is said of each | which page, when, who changed it and how often since you last looked, and what changed since then; to who never looked the last change alone |
| To who doesn't read the guide's past | that it changed and when, never who changed it, how often, or what: the wiki's guide, to who is outside the main space (The wiki's guide's past outside the main space in `docs/spec/users.md`) |
| Who never looked at it | is told, once: a new user learns that there is a guide, who joins a space that it has some, all in one row, and after an upgrade nobody misses a change |
| Who leaves a space | is told nothing more of its guides; back in it, only what changed meanwhile. An archived space's are told while you still see it, a closed one's to nobody |
| Your own change | no news, and it takes away what was, as on a page you watch; your assistant's change is news |
| A rename or a move to where it is a guide again, a restore, an undo, a commit made by hand | a change like any other, whatever its date: news is a last change that isn't the one you last saw, so one dated before that, or after one of a clock that was ahead, is told too. One that a merge by hand brought in can be missed, or told twice, where Zonewiki starts again before you looked: its first look at the history goes by date and passes over merges |
| **A guide that is gone** | not told: deleted, or renamed to a name that is no guide, it steers nobody any more. A change of it not yet read is gone with it; made again, it is news. One deleted by hand in the wiki's folder is gone once that is committed |
| **Not committed yet** | an edit steers the assistants as soon as it is saved, by an auto-save too, before its commit; the news comes with the commit |
| Read | by opening the guide or what its last change did, or by **Mark read**, which reads up to the changes its row showed: one made since stays news, and a row shown long ago at worst makes more of them news again. Sent twice, the first counts, so **Mark unread** still gives back what was new; the button takes no second press while the first is under way. **Mark all read** on the watched changes reads none. What an assistant reads for you is no look of yours |
| Who watches it too | is told once, here: it is not among the watched pages' rows, their count or their part of the mail. Opening it reads it for both (the **new** mark in Changes, which goes by the watch's rule, times too), and beginning to watch it doesn't read it |
| Nothing is told | in sharing mode, to a visitor, and without git |
| **What can't be read is said** | "Whether the wiki's guide changed couldn't be read just now.", and "Whether a guide of Recipes changed …" a space, to who is in it alone, where its history can't be read; "Whether a guide changed …" where the pages' last commits aren't known yet. What was known before stays. A watch file that can't be read is no look, so the news shows, and **Mark read** fails; it fails too, for a watched page as well, while the last commits aren't known: what is news isn't either |

An assistant is told nothing of it: no tool lists this news.

How: `go/internal/news/guidenews.go`.
`guidesOf` says which guides an asker is told of (`Shared.GuideTold`, by `SharedGuide` in `go/internal/access/guidepages.go`: a guide whose place isn't a user's own; and who sees it now), and everything else goes over its pages.
It is asked with every page every user opens, so it reads no file and walks no list of pages: the names of the guides are kept beside the last commits and change with them (`guides` in `LastCommits`, `GuideCommits` in `go/internal/pages/lastchangeagain.go`).
`guideNews` is the rule, the watched pages' without the watch and its times (`Unseen`: the last commit isn't the one seen), by the same last commits and the same `seen` (How watching works, below), which for a guide is kept whether it is watched or not.
`GuideShown` gives the rows (`GuideRow`) and the lines, `GuideCount` how many rows they are, `ReadGuides` marks a row's guides read, each by its commit, and `UnreadWatched` takes that back for a day.
On Updates a row is `guide_row` in `templates/updates.html`; each of its guides has in `data-guide` the change it was shown with and its name (`<sha>@<slug>`), which **Mark read** sends (`guide` of `/updates/read`), so a change made since stays news, and a name or a change that isn't the row's reads nothing.
At most 30 guides a row are listed (`guidesListedMost`), as each costs a read of its page and, looked at before, of its history.

Tests: `go/internal/news/guidenews_test.go`, `test_a_changed_guide_is_told_to_everyone_and_marked_read` in `tests/test_watch.py`, `test_changed_guides_are_rows_of_updates` in `tests/e2e/test_task_assignee.py`.

## Mentions on pages

Write `@name` on a page, and that user is told: on their Updates, with a number on their bell, by mail if they turned that on (**someone mentions me (@name)** on their Notifications tab: Notifications in `docs/spec/users.md`), and in their morning's mail (The morning's mail in `docs/spec/tasks.md`).
The row and the mail lead to the page, at the name: the browser scrolls there and marks it.

| | |
|---|---|
| Who can be named | a user who reads the page, a viewer too; not one who is disabled or waiting for approval, and never yourself |
| On a private page, in a group's folder | only who sees it is told: nobody but you on your private page, a group's members on its pages. A name of someone who doesn't see the page is text, and says nothing to them or of them |
| On the wiki's guide | who is outside the main space, and doesn't read the guide's past (The wiki's guide's past outside the main space in `docs/spec/users.md`), is told that they were mentioned, never by whom, on Updates, by mail and by their assistant. **Tell…** names who told them: that is what they meant |
| What is a name | `@` and a user's name, at the start of a word; not in code, not the `@` of a mail address (as in a task: Mentions in `docs/spec/tasks.md`) |
| When it is told | when the page is committed with the name in it: the editor's **Done**, a section's edit, an assistant's write (told as its user's writing). Typing alone tells nobody: an auto-save isn't committed |
| Once | a name the page had before tells nobody again, however the page changes; taken out and written again, it does |
| Read | by opening the page, or **Mark read** on its row and **Mark all read** on Updates (which **Mark unread** and **Undo** there take back: Updates, above). An assistant reading the page for you is no look of yours |
| What tells nobody | an import of notes (its text was written elsewhere), a file changed on disk or pushed with git (Zonewiki didn't make the commit), a change of more than 20 pages at once (a folder moved, a tag renamed, a text replaced in many pages), a page that only moves |
| A page deleted, moved or narrowed since | its mention shows nowhere |

An assistant asked what is new is told too: `history` without a page names the pages that mention its user (`docs/spec/mcp.md`).
**In the text** such a name is a chip (`.mention`), on the page and in the editor's preview, your own name filled (`.mention-me`): a chip says that the name tells someone.
A name that tells nobody (no such user, one who doesn't see the page) is the text it was, and so is every name for who isn't signed in: a public wiki's visitor isn't shown who its users are (Mentions in `docs/spec/rendering.md`).
**In the editor** `@` offers who can be named there (Mentions in the editor in `docs/spec/editor.md`).
Not built: a mention in a note or a file's name.

How: `go/internal/news/mentions.go`.
Every commit of pages goes through `Land` (a `store.Landing`), which reads `HEAD` before it commits and hands it to the hook `Committed` as the commit's parent; the hook (`committed`) asks who the changed pages named in that parent, nobody when there was none (`mentionsBefore`: all of them together, so a page that moves names nobody anew; a page whose text there couldn't be read, the history failing rather than having none, makes the whole commit tell nobody (a moved page is both its names, and the commit doesn't say which two), said in Zonewiki's log, so that no one is told of a mention twice), and who they name now (`tellMentions`); a name that is new, of a user who sees the page (`CanSee`, asked as that user), is noted in their own file, `.zone/watch/<user>.json` (`mentions`, by the page's slug: when, by whom, the commit), beside what they watch: no commit, nothing in the page.
A commit that tells reads one thing more before it, `HEAD` (`git rev-parse`); after it, only a page whose text has an `@` is compared.
A `Landing` with `Quiet` set is the commit that tells nobody (an import's, `PagesWrite.quiet`).
`MentionsFor` is what every door shows: the mentions of pages that are there and that the user sees, each with its writer only for who reads the page's past (`mentionBy`, which the mail asks too).
`MentionableOn` says who a text on a page can name, as its asker may know them: who sees the page (`SeersAmong`) and can be told; the chips (`MentionChips`) and the editor's list (`GET /api/mentionable`) ask it.
Tests: `tests/test_page_mentions.py`, `TestTheMorningsMailHasTheMentions` in `go/internal/news/digest_test.go`, `TestAMentionOnTheGuideNamesItsWriterToWhoReadsItsPast` in `go/internal/news/guidenews_test.go`, `test_updates_has_the_pages_that_mention_you` in `tests/e2e/test_task_assignee.py`.

## Telling someone about a page

**Tell…** in a page's ⋯ menu tells other people that you want them to see the page, without writing their names into it: you made a page and want them to know of it.
Pick people in **People**, and groups of yours in **Groups**, as pills; **A line to them** is optional; **Tell** sends it, and the page says who was told.

| | |
|---|---|
| Who can be told | who reads the page and can be told, as for a mention (`MentionableOn`: a viewer too; not one who is disabled or waiting, never yourself). The menu offers only them |
| A group | a group you are in (`SpacesFor`) with someone in it who reads the page: each such member is told. The menu shows who that is |
| What they are told | as a mention on a page: a row on their Updates ("**anna** wants you to see this", the line under it), a number on their bell, a mail for who ticked **someone mentions me (@name)**, the morning's mail's **Mentions** part ("anna wants you to see this", the line in quotes). The row and the mail lead to the page |
| Read | as a mention: opening the page, **Mark read**, **Mark all read** (Updates, above) |
| Nothing of the page | no commit, nothing in its text or its history; told again, the latest telling (or a mention) is what they see, once |
| The line | on one line, at most 500 characters |
| Who may | whoever is signed in and reads the page, a viewer too (it changes nothing of the wiki: `viewerWrites`); not in sharing mode, not a visitor. Your private page, or a note, has nobody else to tell: no **Tell…** |
| Refused | a name or group that can't be told about the page: nobody is told, and the page says which; a page you don't see, or that isn't there, is not found |

It doesn't give anyone the page: who reads a page is its place's (Private pages and Group pages in `docs/spec/users.md`); to give it to more people, **Move to space…** moves it.
To tell someone who is no user, **Copy link**.
On a task, **Tell…** in its ⋯ menu opens its comment field with `@` typed: a comment that names someone tells them (Mentions in `docs/spec/tasks.md`), and its history keeps it.
An assistant tells for its user with `tell` (`docs/spec/mcp.md`).

How: `go/internal/news/tell.go`, the route in `go/internal/web/tellweb.go`, the tool in `go/internal/mcp/mcptell.go`.
`POST /tell/{slug...}` (fields `user` and `group`, each one name or several separated by commas, and `note`) asks `TellPage`, which checks each name and group against `Tellables` and notes in each one's watch file a mention with `told` and `note` (`PageMention`), and mails it (`tellMail`), as `tellMentions` does for a name written on a page; back on the page `?told=` (the names told) or `?tell_error=` (a code: `nobody-else`, `none-named`, `refused`) is shown as a toast and dropped from the address (`js/pagemenu.js`): the code in the page's own fixed words, the names as the server hands them to it (`data-told` on the dialog, `TaskAsTold`): only where each is one who can be told of the page, as the dialog offers them, else none, so no words of a link are shown as the wiki's.
The dialog is `#page-tell-dialog` in `templates/partials/page.html`, its fields name pickers (`js/namepick.js`).
Tests: `tests/test_tell.py`, `TestTheMorningsMailHasThePagesYouWereToldOf` in `go/internal/news/digest_test.go`, `test_tell_tells_someone_of_a_page`, `test_tell_takes_a_name_still_in_the_box` and `test_tell_on_a_task_starts_a_comment_naming_someone` in `tests/e2e/test_task_assignee.py`.

## Watching pages

You watch a page, or a folder, and Zonewiki tells you when someone else changes it (with git: the news is the history's).
It is the pages' side of what following is for a task (Following a task in `docs/spec/tasks.md`): only yourself, nothing watches by itself, and you are told only of what you see.
A guide is told to who reads it without a watch (When a guide changes, above).

### Watching a page or a folder

| To | Do |
|----|----|
| watch a page | **Watch** in the page's ⋯ menu (**Unwatch** the other way) |
| watch a folder | open its changes (**In the folder** on Changes, `/changes?under=<folder>`) and press **Watch this folder**: every page in it and in its folders, those made later too |
| see what you watch | **Watched pages** in the user menu: the list **You watch N things** above the changes, each with **Unwatch** |

The list holds what you watch of what you see (`WatchedItems`): a page you see, and a folder you see pages in or below (`SeesIn` in `go/internal/access/seenpages.go`), so `spaces/` for who is in a group or has their private pages.
A watch of a folder you see nothing in (another user's, a group's you aren't in) isn't in the list; it is ended where it was set, on that folder's changes.
A page in a watched folder says so in its menu, **Watched with projects/**, which leads to the list where the folder is unwatched.
A watched page says so in the row above its title too, after "Changed …" (Changed, at the top right in `docs/spec/rendering.md`): an eye and **Watching**, which unwatches it at a click, or **Watched with projects/**, leading to that list; the editor doesn't.
A note has no Watch: it is yours alone.
An assistant watches for its user with `watch_page` (`docs/spec/mcp.md`).

### What is news

A watched page has news for you when its last change is someone else's, made since you began to watch and since you last looked at the page.

| | |
|---|---|
| Your own change | no news, and it takes away what was: you have seen the page you changed; own is what Zonewiki committed in your name (Commits in `docs/spec/users.md`), not a commit made by hand in your name with another address |
| Your assistant's change | news: what an assistant did for you is seen (its commit says so by its `Assistant` trailer) |
| A rename, a move, a restore, an undo | a change like any other, by who made it |
| A change not committed yet | none until it is committed: the news is the history's |
| A page you no longer see | none: not its changes, not that it moved there (`CanSee`) |
| Sharing mode | no count and no marks, as Updates isn't shown |

**Looking reads it**: opening the page, opening what its last change did (its diff, where Changes' rows lead, and Updates' **What changed**, which is that diff or the one of everything since you looked), **Mark read** on its row on Updates, or **Mark all read** there and on the watched changes (but a guide, which is read on Updates or by opening it: When a guide changes, above).
What an assistant reads for you is no look of yours.

### Where the news shows

- **Updates** has them under **Pages you watch**, and the bell counts them with everything else that is new for you, on every page and on a phone (Updates, above).
  The user menu's **Watched pages** has no count of its own, and its button no dot.
- **Watched pages** opens Changes with **Only what I watch** ticked (`/changes?watched=1`): the changes to the pages you watch and nothing else, with the other filters as ever.
  A change that is news is marked **new** (`.changes-new`), in the unfiltered Changes too.
- **Mark all read** beside the heading there, while a page you watch has news (a guide's doesn't count: it is on Updates), and on Updates.
- The morning's mail has them too, for who turned it on (The morning's mail in `docs/spec/tasks.md`).

### How watching works

What you watch is yours, not the page's (`go/internal/shared/watchfile.go`): `.zone/watch/<user>.json` (with the kinds of mail you turned on, Notifications in `docs/spec/users.md`, the pages that mention you, Mentions on pages above, and the task lists you follow, Following a list in `docs/spec/tasks.md`, the editor you last switched to, Choosing the editor in `docs/spec/editor.md`, and the spaces you pinned to the sidebar, The Spaces line above), out of git, written owner-only, gone with the last of them (a choice of no space is one).
A file that can't be read is no watches and is never written over until it reads; an empty one (0 bytes, a write a crash of the host cut off: watch files aren't synced to disk) is none, and the next change writes it again.
The folder of these files, where it can't be listed, is said in the log and tried again until it can be: nobody's watches are known meanwhile.

```json
{"watch": {"roadmap": 1764061200, "projects/": 1764061260},
 "seen": {"roadmap": {"at": 1764064800, "sha": "1a2b…"}}}
```

`watch` names a page by its slug and a folder by its path with a `/` after it, each with when the watch began (unix seconds);
`seen` names, for a watched page, the commit that was its last when you last looked (or began to watch it): its time and its hash, since the history's times are whole seconds.
Of a guide told without a watch it is kept for who doesn't watch it too, and a watch begun sets none (When a guide changes, above).
Beside them `read` keeps, for a day, what **Mark read** on Updates took (the mentions, and what you had seen of a page before), so that it can be unread again (Updates, above).
A watch makes no commit and changes no page, so nobody's page loads again because someone watches it, and no reader is a commit's author.
Lost with Zonewiki's folder, nobody watches anything, and nothing else happens.

**The rule** is asked of the pages' last commits, which Zonewiki keeps in memory for the search results (`LastCommits`, a field of `Wiki` in `go/internal/wiki/wiki.go`, filled by `go/internal/pages/lastchange.go`, by path: author, assistant, co-writers, time, hash), so the count costs no walk of the history:
`hasNews` for a page (`Covers`: the page's own watch or a folder's around it; `Newer`: after the watch began and after the commit seen, and not `OwnChange`: a version Zonewiki wrote for the watcher, no assistant's and with no co-writer but them, so what another wrote into their Done is news, told by the other's name, never the watcher's: `commitChangedBy`), `newsIn` for all of a user's.
With a watched folder every page's last commit is asked, with none only the pages watched.
While the history or the pages of a space can't be read (How who changed a page is known in `docs/spec/search.md`), `WatchUnread` says so to who watches something there and sees that space: one line on Updates and in the morning's mail, without the space's name; nobody else is told anything.
The bell counts nothing for it, and nothing there is marked seen, so its news show once it can be read again.
News known from before stay meanwhile, but not of a page that is no longer there.
`WatchCount` counts once a request, for the bell's number (`updatesCount`) and for `GET /api/tasks/due-count`, which answers `watched` beside the tasks' counts and `updates`, the bell's, so an open page asks once a minute, not twice (`refreshDueBadge` in `js/chrome.js`).

**The list** is Changes' own (`WikiChanges` with `ChangesOf.Watched`): git is asked for the watched pages and folders alone (`Watched.Pathspecs`), of a watched folder only its pages are listed (not its task files or uploads), and each file as its reader may see it, as ever.
`FreshFor` marks a row: it changed a page that has news, after the commit seen.

**The routes**: `POST /watch` (`page` or `folder`, `on=0` to stop, `back`) and `POST /watch/read`, both for a user alone (404 for a visitor).
A watch, or a mark of its news as read, that can't be kept, as your watch file can't be read or written, is a 500 (an error of the tool's) that nothing was changed, never said as done.
A change counts only once it is in the file (`ChangeWatches` changes a copy): a page looked at while the file can't be written keeps its news, and the log says why once.
A page must be one the asker sees, and there; a folder is any path pages can be in, and its watch tells nothing of what is in it.
An assistant's connection that was given less than its user sees (not their private place, or only some groups) names only a folder it reaches (`WatchesFolder`, which asks `CanSee` of a page in it): what a user watches is theirs, one file for all their connections, and a watch set or ended there would change something of a place the connection wasn't let into.
Every other folder is none to it (the tool's "No page …"; the route is a session's, which is never such a connection), whether it is its user's own, a group's they are in, or of no group or user at all, so the answer says nothing of their other places (`test_it_watches_and_unwatches_only_a_folder_it_reaches` in `tests/test_narrowed.py`).
A viewer watches as anyone (both are in `viewerWrites`): it changes nothing of the wiki.

**A watch follows its page**: a rename and a folder's move carry every user's watches and unread mentions along (`WatchesMoved`, from `MovePage` and `MoveFolder`), as the links follow, each user's only to a name they see, or would once they can sign in again (spaces/ itself, no one's place, for everyone: a watch of it lists only what its user sees below it; a page moved into a space they aren't in drops their watch, what they saw of it and their unread mentions on it: under the old name it would lead nowhere, or to a page made there later, and under the new it would name a space they aren't in); a group's rename moves nothing, so no watch.
A move within a space that is saved but not committed takes them along, one to another space that stopped does not; where one is in place only in part (a failed write that couldn't be taken back, files another git put back), the watch of a page still at its old name, and of a folder that still holds one, stays there (`namesMoved`).
With a folder's move, what follows is what moved: the watch of each page, of the folder itself, and of a folder in it that held a page that moved. A watch of a folder in it that held no page stays under its old name (`test_a_folders_move_carries_the_watches_of_what_moved` in `tests/test_watch.py`): nothing of it moved, and under the new name it could be a watch of a place the mover has nothing in (`x/ops/`, when `x/` moves to `groups`).
A watch of a private space whole stays on the space when all its pages move out, as it was meant for that space's pages alone.
The watch of a page there that was deleted before the move stays too, with what was seen of it: it is restored where it was.
Nor does a folder's watch follow from or to a name its mover couldn't have named to watch (`WatchesFolder`): an assistant's connection given less to see carries none to a folder it doesn't reach, nor away from one, `spaces/` itself among them (`test_a_folder_it_moves_takes_her_watches_along_and_names_no_other` in `tests/test_narrowed.py`).
A group's rename leaves every watch as it is (`test_a_rename_carries_the_groups_entries` in `tests/test_groups_own.py`).
A page deleted keeps its watch, for when it is restored.

## Sharing mode

For sharing the screen: the page on screen stays as it is, everything that shows *other* pages around it is hidden, and pages not for sharing are left out entirely.
Switched on by **S** (Shift+s; `toggleSharing` in `js/actions.js`); the user menu has no item for it: a shortcut is enough for a switch used now and then, and the menu stays short.
While on, a thin amber bar runs across the top and an amber **Sharing** chip sits at the top right (Top actions), which turns it off, as **S** does.
Off, nothing on the screen takes room for it: it is used now and then, for a call or a projector; the shortcuts dialog (`?`) lists **S**.
Phones have no switch (no top actions and no keyboard).
The state is a cookie (`zone-sharing=1`, a year; over HTTPS `__Host-zone-sharing`, `0` for a year when off, the name the page gives the script in `data-sharing-cookie`: The preference cookies in `docs/spec/security.md`), so the server knows it: `layout.html` renders `<html class="sharing">` from the first paint (nothing flashes on load), and switching reloads the page, rendered for the new mode.

### The other tabs

Turned on, sharing mode is on in every tab of this browser: each gets the amber bar, hides what is around the page and reloads by itself, so a page not for sharing that was open in one becomes "Hidden page" (`js/followsharing.js`).
Its scroll position, an open search and a filter typed go with the reload.
A tab where a reload could lose something isn't reloaded yet: its own page stays, also one not for sharing, under the bar.
It looks again every second, and reloads once nothing is left to lose: the dialog closed, the text saved (a reload that failed is tried again).
Until the server's answer is there the old page still takes keys, and would go with what is typed: the first key, press or input stops the reload (`window.stop`), as does the end of a press begun before it (a file dropped, a click), and it is asked again a second later.
The list of pages for `[[`, asked for again at the same time, may be stopped with it: it is asked for once more when `[[` next needs it.
A link just followed isn't cancelled by it: the browser's own `beforeunload` holds the reload off for 5 seconds.
It has no **Sharing** button till then (the server renders that): **S** turns sharing mode off there too, for the whole browser, but not while a text field has the keys.
`mayLose` in `js/unsaved.js` says what could be lost, in doubt yes:

| What could be lost | How it is known |
|--------------------|-----------------|
| the editor's text | the editor says so (`js/editor.js` by `askBefore` in `js/unsaved.js`): text not confirmed saved, a failed save that may have been written, a copy not replayed yet, something typed in an open box or being composed, a file uploading, the page being left, the editor still loading |
| the place of who is typing | the editor's tab has the focus: a saved editor reloads only without it, its undo steps gone |
| a task's dialog, a comment in it, any other dialog | a `<dialog>` is open, but the search and the shortcuts |
| the task form beside the list, a comment typed there, one kept | the page would ask before leaving (`asksToLeave`: a `beforeunload` it sends itself, as Sign out does) |
| a form filled in on the page (settings, Import) | a field differs from what it held once the page's scripts had run |
| the answer to a posted form, which holds what was typed | `data-posted` on `<html>`: a reload would post it again |
| a save under way | `sendWrite` has no answer yet, or had one within the last second |
| a form the browser is posting, a sign-out | its `submit`, not taken over by a script; Sign out held for the texts it posts first (`js/editcopy.js`) |

A tab that stays drops what its scripts got before: an open search and a link's card close, and the pages of the search, of the `[[` completion and of a note's **Append to page…** go (the event `zone:sharing`); search and completion ask the server again, which leaves the pages not for sharing out.
Names of people, spaces and task lists stay, and so does a message with its **Undo**: a name is no content.

The tab that switches tells the others by a `BroadcastChannel`; the message says only when to look, the cookie whether.
A tab that got none looks as its scripts run (it was loading just then) and when it is shown (frozen in the background, brought back by **Back**).
A page that loaded because of this and still isn't in sharing mode isn't reloaded again (`zone-followed` in `sessionStorage`, gone as it loads): a server that didn't read the cookie would make it a loop.
Turning sharing mode off tells no tab: one still in it shows too little, never too much, and is as before after a reload.
The sign-in page doesn't follow: nothing on it is to hide.
A file open by itself in a tab (`/uploads/…`, `/view/…`) runs none of Zonewiki's scripts and stays as it is until it is reloaded.

### Around the page

Hidden around the page (`html.sharing` in `style.css`):

- the backlinks chip,
- Backlinks / Linked tasks / Related / Links to / Files (side column and `.page-foot`),
- a link's preview card (`cardLink` in `js/linkcard.js` finds none): a pointer at rest would show another page by accident,
- a section's linked-task chips,
- the status counts (tasks counts on the Tasks links, uncommitted badge).

Task lists are named as ever, whosever space they are in: in the list switcher on `/tasks`, on cards, By list, in a page's box and in a `[[task:ID]]` chip (The list switcher in `docs/spec/tasks.md`).

Users and spaces are named as ever too, a name being no content: in the sidebar and its menus, in search's Where, on `/spaces`, the private ones included, in the people to assign a task to and By person, in the editors' `@` completion, in whose edits a page has not saved yet and who is editing it, and in what an upload is refused with.
The ⋯ menu alone has no **Move to space…** then, whose question may name pages (`shareOffer` in `go/internal/web/views.go`; **Make shared…** stays), and no **Share link…**, nor has the folder view (Who may do what with a share link in `docs/spec/security.md`).
A refusal of the tasks' API, of Undo in Changes, of Restore in Deleted Pages, of a commit in Uncommitted Changes and of an upload reads the same with sharing mode on and off: it names the user, the space, the task list or the tag it is about, since names are no content.
So does the answer to a move that stopped with what it moves in both places, which names both, also a page not for sharing's (A move that stopped or was cut off in `docs/spec/spaces.md`).
So does the refusal of a change across spaces for a file git ignores: it names the file, also a page not for sharing's, as this mode protects content and names show.
Two things stay unsaid while sharing: why Changes couldn't undo (`undo_refused`), as its reason may name a page, and which file not for sharing Commit All couldn't commit (Pages not for sharing, below).

The search modal lists nothing until something is typed (no recent pages, no Recently visited; nothing for ↑/↓ or the preview to reach), and the editor's `[[` page and task completion, and the visual editor's link dialog, wait for two letters.

### Pages not for sharing

Which pages are not for sharing is the setting `noshare` in the settings file (`docs/spec/users.md`), comma-separated, e.g. `noshare = #noshare, #people, main/people/, main/personal/`; don't quote the value.

| Entry | Hides |
|-------|-------|
| `#tag` | pages with that frontmatter tag |
| `folder/` | that folder and everything below it |
| a bare word | counts as a tag |
| unset | `#noshare` |
| set but empty (`noshare =`) | nothing |

A page's tag counts in any case, with its `#` or without (`tags: noshare`, `tags: "#noshare"`), and as one word of a longer tag (`#x #noshare`, `noshare # why`, `[noshare` never closed, `noshare policy`; words are split at blanks, at `, ; " '` and at brackets and quotes of any kind, curly ones too, so `noshare-policy` is a tag of its own and hides nothing; a tag of the setting with a blank in it counts only as a whole), whatever characters nobody sees are in it (a zero-width space, a soft hyphen) and however its accents are stored (`NoshareTag`, which the setting is read with too), also in a frontmatter that a byte order mark, empty lines or such characters stand before: such a page shows its frontmatter as text, but is not for sharing (`noshareTagged`).
`IsNoshare(slug)` (folders by slug, tags from the frontmatter read through the store, cached by the stamp of the text read), `HiddenPage(rq, slug)` = a page the user doesn't find, or sharing mode on and noshare; every door asks the two as one question (`ShownTo`).
When the setting names a tag, a page whose file can't be read (a folder or file without permission, a folder where the file should be, an I/O error: anything but the file's not being there) is not known to be for sharing and counts as noshare, everywhere below; that answer is not cached, so the page is shown again once its file reads. One exception, with no extra look at the file: a page already read and cached as not noshare keeps that answer while the store gives the same stamp, even if its file can't be read now (the text read had no such tag, so nothing is shown that sharing mode would hide); where the stamp can't be read either, the page counts as noshare.
A page with no file (a deleted one in Changes) has no tags to read: only a noshare folder hides it.
A share link never shows a page that is not for sharing, whether anyone is in sharing mode or not; a tag taken off opens it to who has a link to it or to a folder above, unasked (Share links in `docs/spec/security.md`).
A page at a name every store refuses whatever the name rules say (`storage.CleanRel`: `lost+found` at the wiki's top, a `.git` folder) is one the store won't read: it counts as noshare.

- Such a page's view, editor, history, revisions and diffs (`/diff`, `/diff-uncommitted`) show "Hidden page" (`hiddenPageView()`: neither title nor text, no trail stop);
- the history of a page shown now reads as out of sharing mode, from wherever the page came: a version from a noshare folder keeps its message, and a move out of there names the old name;
- `/api/page-preview` 404s (a link's preview card, `?card=1` and `/api/tasks/<id>/card`, for every page and task in sharing mode: `docs/spec/routes.md`);
- search (`doSearch`: `/api/search`, `/search`, Notes filter), `/api/pages`, `/api/pages-list`, Notes list, Deleted Pages, the uncommitted list, Backlinks, Links to and Related leave them out, and Changes every commit that changed one, or that is one repository's part of a move from or to one;
- the **Admin** page's row of a move cut off by a crash has their number in place of their names ("1 page not for sharing isn't named here"), also where only one of the two copies is not for sharing, and so has the mover's own on the **Tasks** page (A move cut off by a crash in `docs/spec/spaces.md`);
- a wikilink to one renders as its words without the link (`<span class="wikilink-hidden">`).

### Files not for sharing

An uploaded file is judged by its path in the wiki (`main/_assets/a.png`, `dev/_assets/plan.pdf`, a task's `dev/_tasks/files/<id>/_assets/a.png`), so it is not for sharing where a `folder/` of `noshare` holds the space's `_assets/`.
That is a whole space (`dev/`, `~/sam/`): a space keeps the files of all its pages in one folder, so those of a page with a `noshare` tag, or in a folder below the space (`main/people/`), still show.
A `.md` file that is no page (an uploaded one, or one put into a folder by hand at a name no page may have, `main/a:b.md`) is judged by its own text too: with a `noshare` tag in its frontmatter it is not for sharing, as a page with one (`fileNoshare` in `go/internal/pages/pages.go`); so is one whose ending has capitals (`plan.MD`), which is never a page.
Its tag is its own alone: `plan.pdf` still shows beside a tagged `plan.pdf.md`.
One that is there and can't be read counts as not for sharing while the setting names a tag; so does every one at a name the wiki's store reads no file by, as `main/a:b.md`, with the tag or without.

Opened by itself, at any of its addresses (`/uploads/…`, the older ones, `/view/…`), such a file shows "Hidden file" (`refuseUpload` in `go/internal/web/uploadsweb.go`), without its name and, where its folder is not for sharing, whether or not it is there; there is no way to open it but to turn sharing mode off.
A page on screen keeps the pictures, sound, film and frames it holds: whoever opened the page chose to show it.
What the file is asked for as decides (`opensByItself` in `go/internal/web/security.go`):

| The browser says | |
|---|---|
| `Sec-Fetch-Dest`: `image`, `audio`, `video`, `track`, `iframe`, `frame`, `embed`, `object`, `empty` | shown |
| any other, `document` and unknown words among them | hidden |
| no `Sec-Fetch-Dest` (plain `http://` but on localhost, an older browser), `Accept` missing or with `text/html` | hidden |
| no `Sec-Fetch-Dest`, any other `Accept`, `*/*` too (sound and film send it) | shown |

So over plain `http://` a PDF or an HTML file in a page's frame stays empty in sharing mode: its request can't be told from a click.
The answer is 403, not a page's 200: Firefox and Safari (and Chromium over plain `http://`) ask for a **Download** link's file as for one opened, and would save "Hidden file" under its name; so the download fails.
Chromium over HTTPS asks for one as `empty`, and saves the file.

Nor is such a file named in these places; there the rule holds for every file that is no page, an uploaded `.md` file and one put into the folder by hand too (`Pages.ShownFileTo` with its path):

- **Uncommitted Changes** has their number in place of their names ("2 files not for sharing"), and the badge leaves them out (`UncommittedShown` in `go/internal/content/commitall.go`).
  **Commit All** commits them all the same, after the others, and its question says how many ("also 2 not for sharing"); its answer counts them, and one that fails is told without its name, which is in Zonewiki's log.
  Pages not for sharing are neither counted nor committed there.
- **Changes** leaves out a commit that changed one, and in a page's history such a commit is told in Zonewiki's words (`ShownAt` in `go/internal/pages/pagelog.go`).
  The files the tasks and lists themselves are kept in (`_tasks/tasks.json`, `lists.json` …) don't count there: `noshare` hides no task.
  The commit's message names the file, as it is kept for later.

The MCP tools are not a browser and ignore sharing mode.

## Notes

Quick notes: written down now, filed into the wiki later (Move to wiki, Append to page).

### Making a note

**c** then **n** creates a note (see Keyboard Shortcuts); so do the phone's action bar's Note (see Action bar) and **New note** in the Notes page's header (`.notes-new`, also when there are no notes yet; not shown to a viewer).

The user types a title and submits → `POST /api/notes` → the server creates `<YYYY-MM-DD_HH-MM-SS>_<slug>.md` (local time;
in your private folder, `~/<you>/home/…`, so notes are your own: see `docs/spec/users.md`) with `# Title\n\n` (`CreateQuicknote`; a title is one line, one with a line break refused, `TitleRefused`, through the form and `write_page`'s note alike;
a `/` in the title is a hyphen in the name, so it makes no folder, and a second note of the same name in the same second takes the next second) and returns `{ slug }` → the browser navigates to `/edit/<slug>`.
The editor opens with the cursor under the title, ready for the body, as for a brand-new page: a page that holds only its `# Title` line (`onlyTitle` in `editViewOf`, `data-cursor="end"` on the textarea) starts with the cursor at its end; any other page at its start.

### Note filenames

**Note filenames** match `QuicknoteRE` (`^\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}_(.+)$`, optionally after `~/<user>/home/`) e.g. `2026-03-24_18-50-08_my-note.md`.
`IsQuicknote(slug)` identifies them: at the top of a user's private folder (a dated page at the top level, from before the wiki was named, is an ordinary page).

### The Notes page

**`/notes`** — special auto-generated page (no `.md` file on disk) listing your own notes newest-first with title and timestamp.
Not editable.

#### Filter

The **filter** (`#notes-filter`, `initNotesFilter` in `js/search.js`) is a box above the list that runs the search over notes only (`/api/search?notes=1`, `doSearch(…, quicknote=true)`),
so ranking,
stemming,
typos,
semantic hits and the query syntax (`"phrase"`, `-word`, `#tag`, `edited:` …) are the search's.
Matches show in ranked order with their excerpt (marked), linking to the matching section with `?hl=` highlights, plus a count ("2 of 30"); everything else is hidden.
`notes=1` lifts the limit to `NotesFilterLimit` (1000), so every match is listed.
The query is kept in `?q=` (`history.replaceState`), so Back returns to the filtered list and `/notes?q=…` links work.
Enter opens the first match; Esc clears the box (a second Esc leaves it); an empty box restores the newest-first list.
No filter when there are no notes.

### Move to wiki

**Move to wiki** (the note's ⋯ menu, `#page-promote-dialog`, `promote_dialog` in `templates/partials/page.html`; `POST /promote/<slug>`) gives the note a real name, so it leaves Notes.

#### The dialog

The dialog asks for a **folder** (a `<datalist>` of the existing ones where you may put a page, `FolderChoices`: none of a space you only read),
the **name** (pre-filled with the note's title, not its timestamped slug; a `/` in it is a hyphen) and whether to **keep the date** (`YYYY-MM-DD_` in front of the name, as in `conversations/2026-07-08_…`),
and previews the slug (`promotedSlug` in `js/mdtext.js` mirrors `place.PromotedSlug` in `go/internal/place/stores.go`, no folder being the one the field's hint names, below; its `toSlug` mirrors `mdtext.ToSlug`).
The page fields of both dialogs (this and Append to page) suggest from one `<datalist id="wiki-pages">` (`WikiPages` from `pageMenu`: every page but notes that you may change, none of a space you only read) and take a slug, `/page/<slug>` or a name (`PageFromInput`).
An empty name, a taken one or one that would still be a quicknote name goes back to the note with the name alone (`?promote_to=…&promote_link=…`) and the dialog open, the refusal said again by the server from that name (`promoteAsk`): no words of a request are shown in it.

**No folder named** (`NoteFolder` in `go/internal/pages/quicknotes.go`) is the main space's, and while nobody is in the main space (`NobodyInMain`) the user's private folder; the field's hint says which ("(the main space)", "(your private folder)"), and the page gives the same folder to the preview (`data-unnamed`).
While others are in the main space, no folder is still the main space's for who isn't in it too: they are refused, and name a folder.
Somebody put in the main space while the dialog is open makes the move one to another space: asked first of who is in it now, refused to who isn't.

#### Link from

**Link from** names the page to link it from, since a page in the wiki is almost always linked from somewhere;
`js/pagemenu.js` fills in the folder's `index` page while one exists (the home page `index` when the folder is empty, so a top-level page gets the paste step too), until you edit the field;
empty means no link.
With one,
Move first copies the new page's link (`[[slug|Title]]`, `mdtext.PageWikilink`) to the clipboard (`copyText`: the Clipboard API, or the copy command where it isn't available, as on plain http on the LAN; the form's `copied` field says whether it worked),
and after the move that page opens in the editor (`/edit/<page>?paste=<slug>&copied=1`) with a hint (`.paste-hint`, `pasteHint`): one row of a clipboard icon,
"Link copied.
Paste it where it belongs on this page." over the link (one line, cut off with …), Copy and ×, so you paste it where it belongs; the page itself isn't changed.
A page that already linked to the note (its link now following) opens the moved page instead.

#### What the move does

It is a rename underneath: links to the note follow on every page and in every task whose readers all see where it went, as a rename's (Links in `docs/spec/editor.md`), one commit `Promote <old> to <new>` (text the note held that wasn't committed yet is committed first, `Save <note>`, as before a rename), which the history calls "Moved from Notes".

### Append to page

**Append to page** (the note's ⋯ menu, `#page-append-dialog`, `append_dialog` in `templates/partials/page.html`; `POST /append/<slug>`) is for a note that belongs on an existing page (meeting notes on a person's page).
The dialog asks for the page (the shared `#wiki-pages` suggestions) and the section heading (`Title (YYYY-MM-DD)`, `AppendHeading`; `[`, `]` and `|` are dropped, they would break wikilinks to it).
A heading is one line: one with a line break (`\n`, `\r`, `\v`, `\f`, U+001C–U+001E, NEL, U+2028, U+2029: `mdtext.HasLineBreak`, where `SplitLines` ends a line) is refused, by the dialog, the route and `file_note` alike (`headingRefused`, before anything is committed), as it would put lines of its own into the page and into every link re-pointed at the section, on pages whose writers never typed them.
Refused (no page, the note itself, no heading, a heading with a line break, a heading the page already has) → back to the note with the page and heading typed alone (`?append_page=…&append_heading=…`), the dialog open with them in its fields; the page view says the refusal again from them (`appendAsk`), so no words of a link are shown in the dialog, and the page typed is in no sentence ("There is no page of that name").

#### What the append does

`mdtext.NoteAsSection()` makes the note a `## heading` section: its H1 goes, a tldr becomes an italic first paragraph (a line each), its sources a `Sources:` list at the section's end, its headings move down so the highest is `###` (fenced code untouched);
its frontmatter tags join the page's (`mdtext.AddFrontmatterTags`, adding the line or block).
The section goes at the end of the page,
the note is deleted (so Deleted Pages can restore it),
and links to it point at the section (`referenceWrites`, `taskReferences` → `RewritePageLinks(…, section)`: a link with its own `#anchor` keeps it, since the note's headings keep their text),
pages and tasks alike, wherever every reader sees the page appended to (elsewhere they keep the note's name, as a move's do: Links in `docs/spec/editor.md`),
in one landing, all or none, `Append <note> to <page>` (to a page of another space a commit in each: A note filed into another space in `docs/spec/spaces.md`; the note's text not committed yet first, `Save <note>`; the links elsewhere than beside the page, or that the user doesn't write, in Zonewiki's `Re-point links to <page>` right after, a landing per space: Who commits the links in `docs/spec/editor.md`); a hand edit of the page or the note after the append read them refuses it, nothing written ("Nothing was written: “<page>” was changed meanwhile. Open it again and write again.");
the page's history calls it "Note appended".
What the page held that wasn't in git yet gets its own commit first ("Save <page>"), as the note's does, by the dialog as by an assistant's `file_note` (`AppendQuicknote` keeps both: `KeepPending`), so the append's commit holds the append alone.

### Notes for assistants

**Assistants** (MCP) make, find and file notes too: `write_page` with `note`, `list_pages`/`search_wiki` with `notes`, `file_note` (see `mcp.md`).
Creating, moving and appending live in `go/internal/pages/quicknotes.go`, shared by the routes and the MCP tools.

### No daily notes

Daily notes (`/api/daily`, `/page/_daily`, `c d`/`g y`) were removed on purpose.
Existing `YYYY-MM-DD_daily.md` files are ordinary pages.

---

## Keyboard Shortcuts

Defined in the `keydown` listener in `js/shortcuts.js`.
Bare-key shortcuts are suppressed when focus is inside an `input`, `textarea`, `select`, or `[contenteditable]`, and while a dialog is open (`dialogOver` in `js/util.js`; the task list's keys too).
No dialog takes a key of its own from there.

| Shortcut | Context | Action |
|----------|---------|--------|
| **Ctrl/⌘+P** | anywhere | Open search modal |
| **g** then **h** | anywhere | Navigate: Home |
| **g** then **n** | anywhere | Navigate: Notes |
| **g** then **a** | anywhere | Navigate: all tasks (`/tasks`) |
| **g** then **t** | anywhere | Navigate: Tasks (its home) |
| **g** then **c** | anywhere | Navigate: Changes (with git; the user menu's **Changes**) |
| **g** then **u** | anywhere | Navigate: Updates (the bell) |
| **g** then **p** | anywhere | Navigate: your private home |
| **g** then **g** | anywhere | Navigate: your space's home, or the list of your spaces (in a made space) |
| **c** then **n** | anywhere | Create: note |
| **c** then **t** | anywhere | Create: task in your Inbox, starting today |
| **F2** | editor | Toggle preview pane |
| **Ctrl/⌘+S** | editor | Done — commit and go to page view |
| **Ctrl/⌘+B / I / K** | editor | Bold / italic / link (see Formatting bar) |
| **Ctrl/⌘+Shift+X** | editor | Toggle checkbox on current line |
| **Ctrl/⌘+Delete** | page view | Delete current page (confirmation dialog) |
| **b** | anywhere with the sidebar | Collapse or open the sidebar (see Collapsing the sidebar) |
| **Shift+S** | anywhere | Sharing mode on/off (see Sharing mode) |
| **e** | page view | Navigate to edit mode |
| **]** / **[** | page view | Next / previous section (`##`/`###`); see Next and previous section, below |
| **z** | page view | Fold every section, or unfold them all when all are folded (see Folding sections in `docs/spec/rendering.md`) |
| **p** | page view | Enter presentation mode |
| **Enter** | an image or a diagram | Enlarge it; then **+**, **-**, **0** and the arrows (Enlarging an image or a diagram in `docs/spec/rendering.md`) |
| **Ctrl/⌘+/** | anywhere | Show keyboard shortcuts and snippets (Vimium-safe) |
| **?** | anywhere | Show keyboard shortcuts and snippets (fallback) |
| **n** | a task list | The list's own New task (the task app's keys: Keyboard shortcuts in `docs/spec/tasks.md`) |
| **n** / **N** | page opened from search | Next / previous search highlight (wins over the task app's **n** while highlights show) |
| **Esc** | page opened from search | Clear the search highlights |

The Formatting bar is in `docs/spec/editor.md`.

### Next and previous section

**]** and **[** jump to the next or previous `##`/`###` heading, not a task list embed's (`jumpSection` in `js/shortcuts.js`): it scrolls to the top and its anchor goes in the URL.
The current one is the last heading scrolled past, as the side TOC marks it; `[` before the first goes to the top.

### The shortcuts dialog

A `<dialog id="shortcuts-modal">` (`templates/partials/shortcuts.html`), opened with `?` (or **Ctrl/⌘+/**), is a cheat sheet of every key Zonewiki answers:
the table above, the presentation's keys, the editor's (Formatting bar and Smart helpers in `docs/spec/editor.md`), the snippets, the task app's and its dialog's (Keyboard shortcuts in `docs/spec/tasks.md`) and the search syntax.
It lists nothing the code doesn't answer, and leaves out what who asks doesn't have: for a visitor **g p**, **g g** and **g u** (in sharing mode **g u** too); for whoever is alone in the wiki (`pageShell.Team` false, The team's doors) the tasks' **@**; for whoever has nobody to give a task to (`pageShell.CanAssign` false: alone, or beside only a viewer) **a** and the Assignee chip; for a viewer the Create group.
`tests/e2e/test_shortcuts.py` checks that every key the keydown handlers compare with is on a key cap in it.

Its groups (Anywhere, Go to, Create, Page, Editor, Snippets, Presentation, Image or diagram, Tasks: select, Tasks: act, Tasks: view, Tasks: plan, A task's dialog, Search) are short: key caps on the left, a few words on the right.
They flow into as many columns of 15rem as the screen is wide (CSS `columns`, a group never split), up to 1480px, so on a desktop (1280×720 and up) the whole dialog fits on screen without scrolling.
Where it doesn't fit (a phone, at most 640px wide: one column), the dialog stays inside the screen and scrolls within itself, its title and **×** staying at the top; Esc and a click on the backdrop close it too.
At the bottom are Zonewiki's version and build, and the links to Help (the manual), Connect an AI assistant, Change password, and Groups:
these are the menu's pages (The user menu, above).

---

## Presentation Mode

**Present** is in the page's ⋯ menu (see Page header) whenever the page has a heading.
Choosing Present (or pressing **`p`**) opens a fullscreen overlay (a white sheet filling the screen, in dark mode the sheet's dark tone; larger type, serif headings with a short accent bar, the progress in the accent).

### Slides

The article is split into slides at each `<h2>` and `<h3>` (`buildSlides` in `js/present.js`).
The first slide opens with the page's title, followed by any content before the first heading.
Folded sections (Folding sections in `docs/spec/rendering.md`) show on their slides.
The slide counter (`1 / N`) and a progress bar are shown in the control bar.

### Moving between slides

| Key | Action |
|-----|--------|
| **→**, **↓** or **PgDn** | next slide |
| **←**, **↑** or **PgUp** | previous slide |
| mouse wheel | one slide a turn |
| **e** (or the ✎ at the corner) | edit the slide's section (the whole page for the first slide); after the save the presentation reopens at that slide |
| **Esc** | exit |

There are no Prev/Next buttons.
One presentation shows at a time: **p** (or Present) while one shows opens no second over it, so one Esc ends it (`openPresentation`).
A reload reopens the presentation at the slide it was on, as coming back from the editor does (`sessionStorage` `zone_pres`: in that browser tab only, for that page only; Esc, or opening anything else of the app there, forgets it: another page, its editor, the tasks, a search).

### How slides are drawn

Slide content re-uses `.page-content` CSS so typography, code blocks, and links render correctly inside the overlay; the overlay sets `--bg` to the sheet's `--surface`, so what paints itself in the page's colour matches.
Syntax highlighting is re-applied via `hljs.highlightElement` when each slide is shown.
The Present menu item is hidden (via JS, `syncPresentBtn`) on pages with no headings.
