# Tasks

Part of Zonewiki's spec (see `AGENTS.md` for the index).
Each feature says first how it is used, then how it works.
What the task app is built on (its code, how a page brings its tasks and keeps them current, its files, what a start does over them) is under How it works, at the end.

## The task app

The task app is at `/tasks` (a built-in page, `tasksPage()`), and any page can show it with `[[tasks:]]` (Task list embed).
Several task lists on one page work side by side, a list left open for days stays current, and what someone else changed shows within a minute (Keeping lists current, under How it works).

The Tasks page itself is `/tasks`; embeds are for custom views on ordinary pages (a tag's tasks, a list with notes around it).
Nothing links to a `tasks.md` page.

## Task list embed

`[[tasks:]]` on a line by itself embeds the full task app inline.
Syntax: `[[tasks: param=value param2=value2]]`.

The colon makes it an embed: `[[Tasks]]` stays a link to a page called Tasks.
Case doesn't matter (`[[Tasks:]]`), nor a space after the colon (`[[tasks:list=shop]]`).
(`TasksRE`, `EmbedArgs`.)

```markdown
[[tasks:]]
[[tasks: tag=urgent view=open group=day]]
[[tasks: view=open]]
[[tasks: list=groceries tag=weekly]]
[[tasks: list=mine view=today]]
[[tasks: list=groceries view=open]]
[[tasks: list=mine group=list]]
[[tasks: tag=work group=none]]
[[tasks: list=team view=open group=person]]
```

| Parameter | Values | Default | Says |
|-----------|--------|---------|------|
| `list` | a list's address, `inbox`, `mine`, `all` | `all` | Its source: which tasks it shows, with whose tabs and settings (Embedding a list) |
| `tag` | comma-separated tags | — | Only tasks with these tags (Filtering an embed) |
| `assignee` | `me`, a user's name, `none` | — | Only the tasks of that user (Filtering an embed) |
| `view` | `open`, `closed`, a tab's name | the source's Opens on (Which tab a page opens on) | Which tab it opens on |
| `group` | `none`, `day`, `person`, `list` | by the tab | How the tab it opens on shows its tasks (Views) |

**Every task view shows one source**: a list, the Inbox, My tasks or All tasks.
`list=` names it, in an embed and in an address alike: `list=shop`, `list=inbox`, `list=mine`, `list=all`; **without `list=` it is All tasks**, as `/tasks` is.
`tag=` and `assignee=` are filters on top of it.
The source's tabs and settings are the embed's: a box of a source shows its tabs on every page alike (Saving and editing tabs).

**An embed says which tasks it shows and how this page looks at them, nothing else** (`onPage` in `go/internal/web/tasksembed.go`): which tasks by `list`, `tag` and `assignee`; how by `view` and `group`.
What the tasks shown are, their tabs and WIP limits, a new task's tags and keep (Settings), is said once, where they are: a list's in the list's settings, My tasks' and the Inbox's in yours, All tasks' in All tasks'.
An embed's own `new`, `keep` or `pin` (from before) is ignored, and stays as written.
`mine=1`, `labels=`, `limit=` and `plan=` are no params of an embed: one there is ignored, and stays as written.

The params can be changed without editing the page: List settings… in the ⋯ menu of the embed's toolbar (see Settings).
In the editor, the formatting bar's Task list button shows the same dialog, with which list the embed shows, to write the embed or change the one the cursor is on (Task list dialog in `docs/spec/editor.md`).

### Embedding a list

`list=<name>` shows that list: the tasks in it, with the list's own settings (see Lists).
A new task made there goes into it.
On a shared page the name is the shared list; on a page in your private folder your own list of that name first.
A name no list has shows a line that says so, with a button that makes the list (A list that isn't there).
`list=inbox` shows the Inbox, the tasks in no list: whoever looks their own (Lists → The Inbox; `list=none` says the same).
The name is cleaned like tags, lowercased (`CleanList`).

`list=mine` shows My tasks, whoever looks their own, with their tabs and settings, and a new task made there goes into the Inbox; to a viewer, who has no My tasks, it shows All tasks with its tabs (Viewers in `docs/spec/users.md`).
`list=all`, and an embed with no `list=`, is All tasks, with its tabs and settings.
`inbox`, `none`, `mine` and `all` name no list: no list is called so (List names).
A new task made in an embed of no list (a `tag=` filter, a `view` or `group` too) on a page of the main space or of a made space starts in that space's `general` (`data-new-list`, `embedNewList` in `go/internal/web/tasksembed.go`; `newTaskList` in `tasks.js`), where the reader may put a task there (`MayPutAt`), so that what is typed on a page is seen by its readers; the list is made with the first task when the space has none (The list general), and the List field offers it before (`data-new-list-pending`).
An embed filtered by person (`assignee=`, whatever it names) is a personal view, as My tasks: a new task made there is its typist's, in their Inbox, wherever the page is.
On your own pages and your private spaces' pages, for a reader who doesn't write tasks in the page's space (a viewer, who isn't in an everyone-reads space), and in a preview or sharing mode, it is your Inbox, as the line under the title says (Where a new task goes).
Over the settings of what an embed shows, its `view`, `group`, `tag` and `assignee` are this page's.

### Filtering an embed

`tag=` pre-filters by tag: comma = AND, pipe `a|b` = OR, a leading `-` excludes (`tag=work,-mary`).
The chips are locked (the page says what it shows); new tasks get the single tags, but a task's tags stay editable.

`assignee=` shows only the tasks assigned to that user; `me` is whoever looks at the page, so one page shows each user their own, and `none` those no one has (Assigning tasks in `docs/spec/users.md`).
It is joined as `tag` is: `a|b` either's, a leading `-` not theirs (`assignee=-anna`).
The chip is locked, and a new task here is assigned to the one user it names.

### Which tab and how

`view=` names the tab the page opens on: Which tab a page opens on says which words it takes, and what comes before it.

`group=` says how the tab the box opens on shows its tasks (Views): one list (`none`), the Plan board by start date (`day`), a section per assignee (`person`) or per list (`list`); over that tab's own grouping, and over the source's The Open tab shows.
It says nothing of which tab: `view=open` alone opens the Open tab as `group=` says, or as the source sets it.
The control beside the tabs still changes it, while the page is open.
A view that doesn't offer the one named (By person for one alone in the wiki) shows Plan on the Open tab and one list on a filter tab.

### The address of a task list

A task list also takes `?tag=`, `?view=`, `?search=`, `?from=`, `?assignee=`, `?task=`, `?new=1` from the URL (`tasks.js` reads them): `?tag=` and `?from=` arrive as chips of the filter field, `?search=` as its text; `?new` (whatever its value) opens the new-task modal in one embed only, one of My tasks or of the Inbox if the page has it, else the first.

**The tab shown is in the address of `/tasks`** (`keepAddress` in `js/taskview.js`): choosing a tab, a grouping or an order writes them there in place (`history.replaceState`), without a new entry in the history.

| Part | Says |
|---|---|
| `view` | the tab: `open`, `closed`, or a filter tab's mark (`TasksCore.tabMark`, a hash of its name) |
| `group` | how it shows its tasks: `none`, `day`, `person`, `list` |
| `order` | a sort chosen in the Order menu: `due`, `created`, or `manual` on a tab that sorts by itself; not there without one |
| `back` | in Closed: the tab it was opened from, named as `view` names it |

- **A filter tab's name is never written into an address by the page**, whoever's tab it is: a copied link and the browser's history would show it.
  The mark hides it from a glance only: a short or common name can be guessed from its mark.
  A link that names a tab (`view=next_2_days`) goes on working; once open, the page's address has the mark in the name's place.
  A name goes before a mark, and a mark no tab has (someone else's view, a tab renamed or deleted) is passed over, as a name no tab has is; in `back`, Closed then shows every closed task of the list.
- **`task` goes once a tab, a grouping or an order was chosen**: the link's task may not be on the tab shown.
  Until then a reload and a copied address select it.
- Everything else in the address (`list`, `tag`, `search` …) stays as it was written.
- **A reload, Back and Forward** from another page, and the address copied into another browser tab show the same tab, grouping and order; of Closed also the tab whose words it takes and which its link goes back to.
  Back doesn't go through the tabs chosen on the page.
- The other tabs keep their grouping and their order while the page is open; after a reload they are as they open.
- **Another list, or `/tasks` opened anew** (the list switcher, the sidebar, the address bar) opens as Which tab a page opens on says, whatever was chosen there before.
- A list embedded in a wiki page writes nothing into the page's address and remembers nothing: after a reload it opens as at first.

### Tasks and pages

A task links to a page with a `[[wikilink]]` (or `/page/` link) in its title or description, which lists the task under the page's "Linked tasks".
The other way round, a page shows one task inline with `[[task:<id>]]` (Task references in `docs/spec/rendering.md`).
There is no `page` field: `page` in embeds or API bodies is ignored.

### Discussing a page

A point on a page ("is this still right?") is a task that links to the page: there are no comments on pages, and nothing is written into the page.
So a discussion has what a task has: comments, `@name`, an assignee, followers, news and mail, a list that says who sees it, and an end, when it is done.

| To | Do |
|---|---|
| raise a point on a page | **Discuss…** in the page's ⋯ menu |
| raise one on a section | the speech bubble by its `##` or `###` heading (shown when the heading is hovered) |
| quote a passage | select it on the page first: it goes into the description as a quote, and from the menu the point is on the section the selection starts in |
| see what is raised | the page's **Linked tasks**, and the tasks sign with their number at a section's heading; the comments sign and a number say how many comments a task has |
| answer | click the task there: its dialog opens on the page, with its comments |
| settle it | complete the task: it leaves the page |

Discuss… opens the dialog of a new task, with the link to the page (`[[/main/garden]]`, `[[/main/garden#Beds]]`: with its space, as the task's list may be in another; `linkFromAnywhere` in `js/mdtext.js`) and the quote in its description, and the title for the point.
The task has no start date: it is planned by whoever takes it.
**A point is for the page's readers**, so the List field asks for a list others see, as a task for someone else does (Where a new task goes):
"A point on a page is for its readers: choose a list in List.", the Inbox and your private lists off ("Only you see it: a point on a page is for its readers"), and Save without one says so.
Nothing is chosen for you.
Who sees the point is who sees its list, not who sees the page: a point on everyone's page in your group's list is your group's.
On a group's page, a list that others see says so under the title: "Adds to the list team: the main space sees it. That is more people than see the page (the space Developers)." (by the space's title)
(another group's list: "Not the same people as see the page (the space Developers).").
Its List field offers the page's space's lists first, then the others, each with its space (A list's address); New list… there is for the page's space unless you choose another (For, in Making a list).
Nobody is told by a point alone: name who should answer in **Assignee**, or with `@name` in the text (Mentions), or let them follow the list (Following a list).

Discuss… is there for who may make tasks, on a page others read (`mayDiscuss` in `go/internal/web/views.go`):
not on a private page or a note (a task of your own that links to it is made as any task is), not for a viewer, and not in sharing mode.
A link to a page in any task does the same, however the task was made: an assistant raises a point with `create_task` and the link in `description`, and reads the points on a page with `read_page` (`docs/spec/mcp.md`).

How: `js/discuss.js`.
The menu's entry carries the page's slug, title and group (`data-page`, `data-title`, `data-group`, the group's space's title `data-group-title`), and the page's space as a list's address names it (`data-list-home`: main, private, a space's name); the headings' buttons (`.heading-discuss`) are added there.
A section is linked by its text where that names the heading (`[[page#Section]]`: `headingId` of the text, in `js/mdtext.js`, is the heading's id), else by a markdown link to `/page/<slug>#<id>` (a second heading of one name, a name with a bracket).
The dialog is the task app's (`openNewTask` in `js/actions.js`: the page's task app, or the hidden one), opened with `about` (the page's title, group and space), which makes `js/tasklistfield.js` ask for the list (`discussing`, in `syncTarget`, `askForList` and the save).
A quote is at most 600 characters.
After the save the page asks for itself again and takes from the answer its Linked tasks (at its end and in the right column) and its sections' `☑ N` (`refreshLinked`);
from then on it does so whenever a write changed the tasks (`zone:counts` with another `data-tasks-word`), so what the dialog of a linked task changed shows too.
Tests: `tests/test_page_discuss.py`, `tests/e2e/test_discuss.py`.

## Dates

A task has two independent dates; changing one never moves the other.

| Date | Field | Means |
|------|-------|-------|
| Due | `due_date` | The deadline; only a past due date makes a task overdue |
| Start | `start_date` | The day the task becomes available, and the commitment to work on it: having one makes a task *planned* |

A past start date is not overdue, it means "available since" (cards show "since Sep 21").

**A date is kept as `YYYY-MM-DD`**, its month and day zero-padded (`due_date`, `start_date`, `last_done`): every comparison of dates, in the server and in the browser, compares the text, so `2026-1-5` would sort after `2026-10-01` and be on no day's tab.
The API reads a month or a day of one digit and keeps it padded (`CleanDay` in `go/internal/tasklogic/tasks.go`; Task API in `docs/spec/routes.md`), and so does an import or an undo that brings a task back (`sanitizeSnapshot`); quick-add and an assistant's `due`/`start` take `YYYY-MM-DD` with two digits each, or a date word.
Dates stored unpadded by the API before 2026-11-20 aren't rewritten at start: only a client sending such a date by hand could have made one (the browser and the MCP tools always sent two digits), and setting the date again mends it.

The edit modal's "Days before due" is just another way to enter the start date (`start = due − N`) and is not stored; the dialog shows it once asked for ("+ Days before due", with a due date).

### A start after the deadline

A start after the deadline is usually a slip, but not always (a late task planned for next week), so it is never forbidden, only questioned.

Every quick way to set a start date is one function, `startOn(ids, day)` in `js/taskselect.js` (the Plan board's drop on a day, ⋯ Start today/tomorrow and Pick start date, the card's 📅 picker, **f**/**F**, **0**–**7**, the selection bar, a swipe): it takes one task or the selection,
comes with one undo ("Starts Tomorrow · Undo", "3 tasks start tomorrow · Undo"),
leaves a task that starts that day already as it is (nothing toggles),
and asks "Move the deadline too?" (`confirmDeadlineMove`, through `startsAfterDeadline` → `planOnDay`) for a task whose deadline the day passes: Move deadline sets both dates,
with undo;
Cancel writes nothing.
An overdue task started today doesn't ask, on the board too: that is catching up on a missed deadline (swiping right never asks for that reason).

The edit modal shows a hint under the dates instead (`syncDateWarning`): "Starts after its deadline", with a button that moves the other date (the deadline, or the start when Due was moved before it).
It doesn't block saving.

### Locale

`locale` in the settings file (a BCP 47 tag like `de-AT` or `en-GB`) says how dates read and the day weeks start on, in the browser's `Intl` (no locale data in Zonewiki).
Unset: US-English dates and weeks from Monday (an explicit `en-US` starts them on Sunday).
Only dates: Today, Tomorrow, Tmrw, the shortcuts' labels and the rest of the UI stay English.

`LoadSettings` refuses a value that isn't a tag shape (`localeRE`);
`layout.html` puts it on `<body data-locale>`,
and `js/taskutil.js` (`LOCALE`, `DATES`) passes it to `tasks-core.js`'s helpers: `shortDate` (every date a card, a toast and the dialog write that isn't Today, Tomorrow or Yesterday: `formatDate` in `js/taskutil.js`, so a card's ⏰ and 📅, "since …", Closed's "done:" with the ISO date as its tooltip, history, comments; "Oct 5" or "5. Okt.", the year added when it isn't this year; or ISO, below),
`fullDayLabel` (the Plan board's days after Tomorrow),
and the date picker's month title (`monthTitle`),
weekday heads (`weekdayNames`, two letters) and first column (`weekStart`: `Intl.Locale`'s week info, Monday where the engine has none).
The task chips on pages are rendered by the server in US English inside `<time class="local-date" datetime>`, which `localizeDates` (`js/util.js`) rewrites in the locale: on the page view, a re-rendered chip, the editor's preview and the search modal's preview.

### ISO dates

`date-format = iso` in the settings file (the only value; anything else is an error in the settings file) writes dates `2026-10-05` (ISO 8601) wherever the locale would write them (`<body data-date-format="iso">`, `TasksCore.dateSettings` → `{ locale, iso }`): `shortDate` gives the date itself,
always with its year;
the Plan board's days and the picker's tooltips are the locale's short weekday and the date (`fullDayLabel`, `longDayLabel`: "Mi 2026-10-21").
The calendar's month title, weekday heads and week start still follow the `locale` setting.
The server writes the task chips' dates as ISO itself (`shortDate`), so `localizeDates` leaves them.

## Task fields

| Field | Type | Description |
|-------|------|-------------|
| `id` | UUID string | |
| `title` | string | Required; links in it work on the card (Title links) |
| `description` | string | Markdown, rendered as a page's text (Description); `- [ ] item` lines are checkboxes |
| `tags` | string[] | One word each (Tags) |
| `list` | string | The list the task is in, by its address in the API (`shop`, `private/gifts`, `dev/plans`), by its name in its file; no key in the Inbox (A task's list) |
| `space` | string | A space's task: the space's name; no key for the main space's and your own (where an imported task goes: Where imported tasks go) |
| `assignee` | string | Who has it; no key for no one (Assignee, maker and followers) |
| `followers` | `["dan", "alice"]` | Who follows it; no key without one (Following a task) |
| `created_by` | string | Who made it (no key: made before the wiki was named, or written by hand); not taken from a write (Assignee, maker and followers) |
| `due_date` | `"YYYY-MM-DD"` / `null` | Deadline (Dates) |
| `start_date` | `"YYYY-MM-DD"` / `null` | Start date (Dates) |
| `created_at` | ISO datetime | |
| `closed_at` | ISO datetime / `null` | |
| `sort_order` | number / `null` | Place in its space's manual order (The manual order); a new task gets one on top |
| `recurrence` | `{ type, interval, from, day?, lead? }` / `null` | The series (Repeating tasks) |
| `spawned_from` | string / `null` | A series' occurrence: the id of the completed task that spawned it |
| `wont_do` | bool | Closed undone: archived like a completed task, shown with "✗ won't do", never spawns a next occurrence |
| `keep` | bool | Keep task: completing it doesn't archive it (Keep tasks) |
| `importance` | `"high"`, `"low"` | No key for normal (Importance) |
| `last_done` | `"YYYY-MM-DD"` / `null` | A keep task's last completion, shown on its card as "✓ Sep 21" |
| `comments` | `[{ id, at, by, text }]` | Oldest first, uncapped; `by` where the comment has an author (Comments) |
| `history` | `[{ at, event, by?, from?, to? }]` | What happened, oldest first, capped (History) |

`sort_order` is the place in the manual order (Open's list, Today's, and inside Plan's sections); Today and Plan have no order of their own.
`spawned_from` lets undoing a completion remove exactly the occurrence it spawned.

### Tags

A tag is one word; `taskmodel.CleanTags()` cleans tags on every write, read and restore: inner whitespace → `-`, leading `#` dropped, empties removed, case-insensitive duplicates collapsed.
Tag inputs sanitize as you type (`TasksCore.sanitizeTagInput`), leaving deletions alone.
A tag sorts tasks; it never puts one in a list.

### A task's list

In its file `list` is the list's name, after the tags (`"list": "shop"`), and no key at all when the task is in the Inbox (see Lists).
Which list of that name is the task's file's to say: a task in a user's files is in one of their private lists (without `list`: in their Inbox), one in a space's files in that space's (`TaskListRef`).
So a name has to be unique only within one registry, and nobody learns another user's names from it.
The API's task (`APITask`) says the list's address instead (A list's address: `"list": "dev/plans"`, `"private/gifts"`), which a snapshot of it carries back.

A write takes a list by its address (A list's address: a plain name is the main space's), `""`, `null` or `inbox` for the Inbox (not for a shared task, which is always in a list, nor for an asker with no Inbox of their own, "Only a signed-in user has an Inbox: name a list": 400); a name no list has is a 400.
Where the lists of the space it names can't be read, who sees that space gets a 503 instead (`ListUnread`), and nothing is written; so for an import into such a list or of tasks that name one, Pin and Follow, and an assistant's tools ("The tasks' storage can't be read right now; try again"); who doesn't see the space reads what they always do.
The API also answers `"private": true|false`, from where the task is kept; `private` in a write is a 400 that points to `list`.

### Assignee, maker and followers

`assignee` is the user the task is assigned to (Assigning tasks in `docs/spec/users.md`).
No key at all when there is none: in the file and in the API's answers, so a wiki that assigns nothing keeps its files as they were.
A write takes a user's name, `me` (whoever writes) or `""`/`null`/`none` (no one); a leading `@` and the case don't matter.

`created_by` is the user who made the task (`Task.CreatedBy`, set by `CreateTask`, carried on by a series' next occurrence). An admin's import keeps the file's; any other imported task is made by who imports it (`importedBy`).
No key in the file without one (a task from before the wiki was named, or written by hand): no task file is rewritten to add the keys.
It is not taken from a write.

`followers` are the users who follow the task (Following a task): told of its news as who made it is, without it being theirs to do.
In the order they came; no key at all without one.
It is no field of a write: `follow: true|false` in a write adds or removes whoever writes.
The API answers those who see the task.

## Repeating tasks

A task with a due or start date can repeat: **Repeat** in its dialog (asked for with "+ Repeat"), then **Every …** ("Every 2 weeks") and **From done**.
Completing an occurrence makes the next one; **Skip** (⏭) closes it and makes the next one too (Won't do and Skip).

| Key | Values | Says |
|-----|--------|------|
| `type` | `daily`, `weekly`, `monthly`, `yearly` | The step |
| `interval` | 1–999 (`taskmodel.RecIntervalMax`) | How many steps |
| `from` | `"due"` (default), `"completion"` | From the series' calendar, or from the day it was done |
| `day` | a day of the month (monthly, yearly) | The series' day of month |
| `lead` | days | The start→due gap, while a spawned start was clamped to today |

The series is driven by the primary date (`due_date`, else `start_date`).
`from: "due"` is calendar-aligned.
`day` keeps a monthly series on its day, so Jan 31 → Feb 28 → Mar 31; it is kept on re-save unless the type changes, and moving the primary date re-anchors it, however it is moved (edit modal, date picker, a drag onto a day, MCP).
An undo that moves a date back brings the old `recurrence` back whole, applied after the date rules, so the series keeps its `day` and `lead`; not where either date was changed since (An undo takes back its own change only).
A keep task never has one (`keep` clears it).

### The next occurrence

Completing a recurring task spawns the next occurrence, stepping from the previous primary date (or today with `from: completion`) until ≥ today; month steps clamp to the month's last day.
The occurrences keep the gap between the two dates, but a new occurrence's start date is never before today (it can't have been available before the previous one was done); when that clamps it, the series remembers the gap in `recurrence.lead` for the next occurrence.
`lead` is stored only while a spawned start was clamped to today; editing either date drops it, an unchanged modal re-save keeps it.

A series without any date (only the API makes one) gets a due date.
The next occurrence stays in its list (so a private one stays private), keeps the title, description, tags, place in the order, assignee, followers, importance and maker, and carries the series' history on (History); it starts without comments (Comments of a series).
The one write that moves the task into another space and closes it (completed or skipped) puts the next occurrence on top of the new space's order instead (`PutOnTop`): the place it had was the old space's.

Un-completing removes the spawned occurrence while it is untouched (`UntouchedSpawn`); one you changed since stays.
Untouched means: its title, description, tags, importance and repetition are the reopened task's, it has no comment and no follower that one hasn't, it is on the day its `repeat` entry says, and its history ends with that entry.
Entries after it that only say where it was put (`moved`, `listed`, `shared` and the `assigned` a sharing adds) don't count where the reopened task's history has them too and both were in one list before the write: their list went, or was made shared.
Nor does a place given to it in the manual order.
One in another list than the reopened task was in stays too, unless it is a shared one and the reopened task's history says that this one was moved since it was closed: a move between private lists leaves no entry, so which of the two somebody moved can't be told, and a second occurrence is better than a lost place.
Closing the reopened task again (done or skipped, by any door) spawns no second one while the series goes on from the first: it is open, or it is closed and the occurrences after it lead to an open one (`nextMade`, which follows `spawned_from`, so also renamed, archived or in another list).
Where they are all closed the series has stopped (its last one closed as won't do, or its repeat taken off before it was done), and closing the reopened task spawns a next one.
Where that isn't certain one is made, as a series that ends unseen is worse than a duplicate: an occurrence on the way to the open one is deleted or in a space you don't see, another owner has a task of the same id as one of them (an open first one in the task's own space counts all the same), or a task file can't be read (which the log says).

## Views

A view's tabs are its source's (Task list embed): **Open**, every open task, and any number of filter tabs, saved filters such as **Today** (`by:today`), or none (Saving and editing tabs).
A link under the list opens **Closed**, the closed tasks.
A view says which tasks each tab shows and how it draws them, and has one name for each: `view=` is `open` (the Open tab), `closed` or a filter tab's name; `group=` is `none`, `day`, `person` or `list`.
These are the names in embeds, in links (`/tasks?view=open&group=person`), in the registries and in the settings dialog (Which tab a page opens on, Which tab and how).

| Tab or view | Shows | Section |
|-------------|-------|---------|
| Open | Every open task: one list, the Plan board, by person or by list | Open as one list, The Plan board, By person and By list |
| A filter tab | The open tasks its words pass, drawn as Open draws its own; Today, what is to do now, is one | A filter tab's rules, Today |
| Closed | The closed tasks, a page at a time; a link under the list, no tab | Closed |

Which tabs a view shows is the server's (`tabsOf` in `web/tasksembed.go`), from the registries (The registry):

| View | Its tabs |
|------|----------|
| My tasks (`/tasks?list=mine`), and a `list=mine` embed on any page | Your `mine_tabs`, else Open and Today (A new user's Today; `TabsOf`); the default to one with no private folder; to a viewer All tasks' (Lists → My tasks). In an embed each reader gets their own, never the page writer's: a page is rendered for each request, and no page's HTML is kept (`Cache-Control: no-store`) |
| All tasks (`/tasks`, `list=all`), and an embed of no list on any page | Everyone's `all_tabs`, only to who sees the main space (anyone else the default), then your own `all_tabs`, merged as Saving and editing tabs says (`AllTabs`, `MergeTabs`) |
| A list's page, and a `list=` embed of it | The list's own set (its entry's `tabs`, else the default), then your own tabs of it (your registry's `list_tabs`, under the list's address), merged as on All tasks (`ListTabs`) |
| The Inbox (`/tasks?list=inbox`), and a `list=inbox` embed | Your `inbox_tabs`, else the default |
| Updates | The default |

**The default is Open alone** (`DefaultTabs`): a source shows a filter tab only where its set holds one, but for the Today My tasks starts with (Lists → My tasks).

A filter tab is Open with a filter (`st.tab`, set in `tasks.js` and `js/tasktabs.js`: its index, name, words, limit, grouping and sort): it shows the Open tab's tasks that pass its words and the filter field's both (its words are no chips in the field).
Its tooltip says them ("Filter: by:today #work").
It draws them as the Open tab draws its own (`st.activeView`: `open` one list, `plan` the board by what `st.cut` says, `closed`), so the grouping below works on every tab, each keeping its own choice.
Closed, opened from a filter tab, takes its words but its date words (`undatedWords`): it shows those tags, lists and people, and its link has no number; on `/tasks` the address has which tab it was (`back=`), so a reload of Closed still takes its words.
A tab is asked for by a word (`tab:<i>` the filter tab of that index, from 0; `open` or `plan` the Open tab drawn that way, `closed`); `tabWordOf` makes that word of a `view=` where a page opens.

### A filter tab's rules

What was Today's alone is a rule of each filter tab, from the days its date words cover (`TasksCore.tabDays`; `daysOf` in `js/tasktabs.js`), read on today's date each time, so `by:+1` moves on at midnight.
`by:D` covers today to D; a `start:` word the days it compares, never before today; `due:` words leave the start free; several words narrow each other.
A tab is undated without a `start:` or `by:` word (a `due:`-only one too), with `start:none`, or with a word that names no day or days that don't meet; an undated tab covers every day, as Open does.

| Rule | On a filter tab | Code |
|------|-----------------|------|
| A new task's start | The first day the tab covers; none on an undated tab | `tabStartDay`, `js/taskfields.js` |
| A new task's tags | The tab's single tags, with the filter field's | `js/taskchips.js` |
| Swipes | As on Today where the tab covers today alone (left unplans, right does nothing); else as on the Open tab drawn the same way | `oneDay`, `takesToday`, `js/tasktouch.js` |
| Plan | Offered but where the tab covers one day (on Today every task is today's) | `oneDay`, `groupsOffered` |
| Empty | "Nothing planned for today" on today alone, "Nothing planned for <day>" on another single day, "Nothing planned up to <day>" its last day, "Nothing planned from <day>" when it has no end, "Nothing here." undated; where its last day is today a **Plan your day** button opens the Open tab by day (`data-goto-tab`) | `tabEmptyWords`, `renderEmpty` |
| WIP limit | Drawn as one list, a warning at the tab's limit; on the board a day at it is flagged | The WIP limit |
| Grouping and sort | The tab's own, as it was saved, else Flat and the manual order; the tab a page opens on takes the embed's or the link's `group=` | The tabs and the Open tab's control, Sorting |

### The tabs and the Open tab's control

A segmented control (`.view-tabs`, one button per tab in the set's order: Open `data-view="open"`, each filter tab `data-tab="<i>"` with `data-tab-filter`, `-group`, `-sort`, `-limit`, `data-tab-own` for one of your own on All tasks or a list and `data-tab-over` for one of those in the place of everyone's); by default **Open** alone; **Add a tab…** in a tab's menu adds one (Adding a tab).
The control carries each set the view has as a save's `was_tabs` wants it (`data-tabs-mine`, `data-tabs-inbox`, `data-tabs-shared`, `data-tabs-own`) and which you may save (`data-tabs-whose`: `mine`; `inbox`; `own`, `shared`; each exactly where its save would pass, `TabsRefused`).
Where the tab shown has a menu (`data-menu` on it), it carries a **▾** (`data-tab-menu` on the control): a click on it opens the menu instead of switching to it again; a tab with no menu for the viewer (everyone's Open, to a member) has no ▾, and a click on it does nothing (Saving and editing tabs). The click still reaches the page, so its popups close as for any other.
On phones the tabs' control spans the full width.

A tab shows its tasks one of a few ways (`activeView`, and `st.cut` in `js/taskview.js`): as one list, or in sections (the board): by start date, by person or by list.
The control right after the tabs picks one (`.tasks-cut`, a segmented control of `<button data-group>`, the current one `aria-pressed`; outside the toolbar: it modifies the tab shown).
So it is quieter than the tabs: a frame without dividers, 26px high (30px on a touch screen), the current one shaded in it as the current tab is (`--picked`); each button takes a click at the row's full height.
It shows on every tab where there is something to choose (Today of one person without lists is one list, and has no control).
**d** goes through its choices;
not `p`, which starts presentation mode on a page with an embedded tasks.

| Choice | `group` | Sections | A drop on a section | Offered |
|--------|---------|----------|---------------------|---------|
| **Flat** | `none` | none: one list, the manual order | ranks | always |
| **Plan** | `day` | Unplanned, Today, Tomorrow, the weekdays, Later (the board, below) | sets the start date | but on a filter tab of one day (A filter tab's rules) |
| **By person** | `person` | Unassigned, You, then everyone else who has tasks here, A–Z | assigns | with someone else in the wiki (The team's doors in `docs/spec/navigation.md`), where tasks have assignees: not in My tasks, a private list or your Inbox |
| **By list** | `list` | Inbox, then each list with tasks here, your own before the shared ones | moves the task there | where the view holds several lists (My tasks, All tasks, a tag's view) and the wiki has a list |

One person without lists sees Flat and Plan, and **d** flips between them.
A control of named choices rather than a dropdown: each is one click, the one shown is seen at a glance, and "Plan" names what the board by day is for.
"Flat", not "List": a list is a place a task is in (Lists), and By list, beside it, means that.

The Open tab's default is the source's `group` (Plan without it; `data-init-group`), set in the settings dialog (The Open tab shows).
A filter tab opens with its own `group`; without one it opens Flat (`none`).
An embed's or a link's `group=` is over both, on the tab the page opens on (Which tab and how).
A choice is the tab's while the page is open, and on `/tasks` the shown tab's is in the address (The address of a task list), so a page opened anew is back at the default (`viewFor`, `defaultGroup`); one the view doesn't offer is Plan on the Open tab and one list on a filter tab (`groupsOffered`).
With more than two choices the control is `.tasks-cut--more`.
On a phone the control has the line under the tabs, with the Order (The header).

### Which tab a page opens on

A page opens on the first of these that names a tab: the URL's `?view=`, the embed's `view=`, the source's Opens on, the leftmost tab.
The server hands the embed's own `view=` (`data-init-view`) and the source's Opens on (`data-source-view`) apart (`embedViews` in `web/tasksembed.go`).

**What `view=` names**, in a link, an embed or Opens on:

- `open` is the Open tab, whatever its name, and `closed` the Closed view, which has no tab; also where a filter tab has that name, and in any case (`view=Open`; `viewWord` in `tasksyntax.go`, for a link `TasksCore.viewNamed`).
- Any other word (in an embed or a setting 1 to 30 characters, `_` for a space) is the first filter tab of that name among those the box draws, any case, `_` and a space alike and a run of them as one: `view=next_2_days` opens **Next 2 days** (`OpenedTab`; for a link `TasksCore.tabNamed`).
- A word no tab has (a tab renamed or deleted since) is passed over, as if it weren't there; the server logs an embed's or a setting's (`OpenedTab`), but not for a set the reader isn't shown.
- `focus` and `plan`, views until 2026-11, count in an embed or a setting as no `view=`, a tab of that name or not, and aren't logged; a link's names a tab as any other word does.

**A source opens where its Opens on says** (`view` in its settings: Settings): a list's for everyone who sees it, All tasks' for everyone, My tasks' and the Inbox's for you alone.
Without one it opens on its leftmost tab, Open where nothing moved it.
No code picks a tab by the kind of source: My tasks opens on Today because its Opens on says so, as a new user's does (Lists → My tasks).

**A reload (F5) keeps the tab** on `/tasks`, as the address has it (The address of a task list).
So a task opened from a link (`/tasks?task=…&view=open`) and then left for Today is still on Today after F5; the link's task is then not selected again either.
Any save of the settings or of a set of tabs takes the tab, its grouping, its order and a link's `task` out of the address (`openAnew`), so the page opens as just set.

**The source key** (`sourceKey` in `tasks.js`) is what the folded sections are remembered by: `<path>|<source>|<tag>|<instance>`, the source the list's ref, `mine` for My tasks or none for All tasks.
`/tasks` shows each of them at one path, and a choice in one is not the other's.

**Tab**/**Shift+Tab** cycle through every tab: on the Tasks page, and on any page while a task is selected or the focus is in the list; a page that only embeds a list keeps Tab for the next link or field.

### Saving and editing tabs

My tasks' tabs are yours; All tasks' are everyone's set, changed by the main space's owners, and each user's own beside it.
A list's page and a `list=` embed draw its own set and yours (`data-tabs-list` its address, `data-tabs-whose` `shared` for who manages it, `own` for who may save tabs of their own, `OwnRegistryRefused`), edited as All tasks' are.
Their saves name the list by `data-tabs-list` (`{list}`, `{list, own: true}`), never All tasks' sets nor a name taken from elsewhere.
A list's view whose tab control lacks `data-tabs-list` offers no edit at all, rather than save to All tasks'.
A `list=mine` embed on a page draws the reader's own My tasks tabs and edits them as My tasks does (`data-tabs-whose` `mine`, saves `{mine: true}`), whoever wrote the page.
The Inbox's tabs are yours, as My tasks' are, on `/tasks?list=inbox` and in a `list=inbox` embed alike (`data-tabs-whose` `inbox`, saves `{inbox: true}`).
An embed of no list draws All tasks' sets and edits them as `/tasks` does.
What the page offers is what `data-tabs-whose` names, which is where the save would pass (`js/taskeditabs.js`); the save decides (Saving settings).
A tag's rename changes it in the filters of the sets you may save, too (Renaming a tag).

| Where | You save |
|-------|----------|
| My tasks | Its tabs (`mine`), with a private folder and where you may write your own tasks |
| The Inbox | Its tabs (`inbox`), as My tasks' |
| All tasks, as an owner of the main space | Everyone's tabs (`shared`), and your own (`own`) with a private folder |
| All tasks, anyone else with a private folder | Your own tabs (`own`) |
| A list, as who manages it | The list's tabs (`shared`, `{list}`), and your own of it (`own`) with a private folder; a private list's tabs are the list's alone |
| A list, anyone else who sees it, with a private folder and not a viewer | Your own tabs of it (`own`, `{list, own: true}`) |

**Your own tabs of All tasks or of a list are shown after everyone's** (`MergeTabs`).
One named as one of everyone's filter tabs (in any case) takes its place, for you: later changes to everyone's don't reach you.
One named as everyone's Open entry is left out, though it is saved: no save checks it (on All tasks that would read the shared registry).

**Save as tab**, at the end of the filter field while it holds words of yours, asks a name in the **Save as tab** dialog.
For a tab without a filter there is no disk: add any preset with **Add a tab…** (Adding a tab), then take its filter out and choose its grouping and order with **Edit…** in its menu.
It is a disk (`.chip-input-save`, named "Save as tab"), and its hover says what it does ("Save this filter as a tab"): the words would take the room the filter is typed in.
The tab gets the filter field's words (not the page's own, locked ones), the grouping shown (`none` for one list) and the sort shown (none for the manual order), and goes last, into the set it is for (Who a new tab is for).
The dialog says what it saves ("The filter “#work”, grouped and in the order shown, as a tab of My tasks."; on a list "as a tab of this list, for everyone" or "as a tab of yours on this list", as Just me / Everyone stands).

#### Who a new tab is for

**A new tab asks who it is for** where there is a choice: the **Save as tab** dialog and the **Add a tab** menu (Adding a tab) show **Just me** / **Everyone**, **Just me** chosen when they open.
There is a choice where you may save both the shared set and your own (`data-tabs-whose` holds `shared` and `own`): who manages a shared list, on the list; an owner of the main space, on All tasks.
**Just me** puts the tab into your own tabs, shown to you alone; **Everyone** into the shared set, for everyone who sees the list or All tasks.
So nothing goes to everyone unasked, and what is shared is a choice made on the screen.
Neither chosen (no value the page knows) is no set: nothing is sent, never everyone's.
**Just me** with the name of one of everyone's tabs (not Open): the dialog says, before the save, that yours takes its place and later changes to everyone's don't reach you; a preset of such a name opens the dialog with it first, where the name can be changed, rather than being added at once.
**Rename…** of a tab of your own says the same as the new name is typed, when it is one of everyone's.
Where there is no choice the tab goes where it can and the dialog says where: your own, to who may not change the shared set; My tasks' and the Inbox's, which are yours; a private list's, whose set is yours alone; the shared set, to one who may change it but has no private folder (Zonewiki's own account).

#### Adding a tab

**Add a tab…**, last in the menu of every tab, opens a menu at that tab that adds one from presets:

| Item | Adds |
|------|------|
| **Today** | `by:today`: started today or earlier, due today or overdue (Today) |
| **Tomorrow** | `by:tomorrow` |
| **Next 7 days** | `by:+7` |

It is not a button beside the tabs: the header's one main button is **New task**.
The filter field's words are saved by **Save as tab** (Saving and editing tabs), not from this menu.
It is offered wherever a tab can be saved (`data-tabs-whose`), on a page's embed too: not to a viewer, not in sharing mode, not on Updates, and not in a page's preview or an old version.

A preset is added at once (but for Just me over a name of everyone's: the dialog first, Who a new tab is for), last, under its name, with no grouping, sort or limit of its own, to the set Just me / Everyone at the top of the menu picks where there is a choice (Who a new tab is for); the page loads again on it, as after any save.
On All tasks with no set of everyone's saved yet, the page draws the default (Open alone) as everyone's set (`data-tabs-shared`), so Everyone adds the first tab after Open.
A preset whose name the set has already (in any case) is refused as any save of a name taken, in a notice.
So Today, deleted, is three clicks away again.

A tab's menu is a click on the tab shown (its **▾**), or a right-click, the menu key or Shift+F10 on any tab (`Tab: <name>`):

| Item | Does | Offered |
|------|------|---------|
| **Rename…** | Asks a new name | on every tab of a set you save |
| **Edit…** | The **Edit tab** dialog: Name, Filter (empty: every open task), Shows (As the view does, Flat, Plan, By person, By list), Order (As the view does, Manual, Due date, Created), WIP limit (1–99, empty none) | on a filter tab; on Open, Name and WIP limit alone |
| **Move left**, **Move right** | Swaps it with its neighbour in its set | where it has one there; not on, nor toward, a tab of your own in the place of everyone's, where the move would show nothing |
| **Delete** | Takes it out | on every filter tab of a set you save |
| **Add a tab…** | Adds a tab from a preset (above) | last, after a line, on every tab where a tab can be saved |

Open is an entry of its set like the filter tabs: it is renamed, moved and given a WIP limit (**Edit…** with Name and WIP limit alone), never given a filter, a grouping or a sort, and never deleted.
Any filter tab can be deleted: a set with Open alone is a set (Today, deleted, stays deleted).
On All tasks, to who may not change everyone's tabs, a filter tab of everyone's offers of these **Edit…** alone, with its name fixed: it is saved as a tab of your own of that name ("Saved as a tab of yours of this name: it takes the place of everyone’s, for you.").
Everyone's Open has **Add a tab…** alone there.
A list does the same with its own set, to who doesn't manage it.
**Use everyone's tabs**, in the ⋯ menu while you have tabs of your own on All tasks or on a list, takes them all out.
Edit starts from the tab as its set has it, or as its button shows it where no set the page has holds it (the default tabs one who isn't in the main space sees).

A change sends the whole set (`TasksCore.tabsAfter` makes it; one save at a time).
The server alone checks it (`CheckTabs`): a refusal's reason stands in the dialog, which stays open with what was typed; without a dialog (a preset, a move, a delete), or with that one closed meanwhile, it is a notice.
After a save the page loads again on the tab saved (by its mark in `view=`; after Delete, and on a wiki page, as the view opens), without the grouping and the order chosen before.
When the set was changed elsewhere meanwhile (409 with `tabs_changed`) a notice says "The tabs were changed elsewhere meanwhile: here they are as they are now." and the page loads again; another refusal is said in the dialog, or for a move or a delete as a notice.
With another dialog open by the time the answer comes, or the same one opened again, the page doesn't load over it: a notice says that the tabs, or a list's settings, are saved and that a reload shows them.
Signed out meanwhile, the tabs aren't saved: that the page's user is no longer signed in (Whom a page was opened for in `docs/spec/security.md`) stands there like any refusal's reason, and Save after signing in writes them.
The settings dialog says it the same way and keeps what was chosen; of a list's settings on a page, saved in two parts, the list's own may be saved already, and Save again writes both.

### Open as one list

**Flat** (`open`) shows every open task as one list, in the manual order (The manual order): a new task on top, where you see it, and wherever you drag it, there it stays.
Open has no filter for unplanned tasks: those are the Plan board's Unplanned section, where dragging to a day plans them.
A leftover `unplanned=` embed param is ignored.

### Sorting

An **Order** menu in the toolbar (`select.tasks-sort`, on every tab, however it is drawn; not in Closed) picks **Manual**, **Due date** or **Created**; **o** cycles them.
In the manual order it is an icon (two arrowheads; its hover names it and its entries): the order one drags in needs no words in the toolbar.
In My tasks the first entry reads **My order**: the manual order there is your own (My tasks' own order).
So the tab you land on says which order you drag in.
Due sorts by deadline, nearest first (overdue on top), tasks without one last, each in Open's order within (`TasksCore.byDeadline`); Created newest first (`TasksCore.byCreated`).
They answer "what is due soonest" and "what came in lately", which the manual order doesn't.

A sorted list is flat: Due under **By deadline** and **No deadline**, Created under **Newest first**.
On Plan the sections stay (the board still places tasks by start date) and each is sorted inside; Unplanned's overdue and Today's carried-over lists stay by deadline and by start.
Nothing reorders in a sort, since the manual order is only edited where it is shown: a list doesn't drag, on Plan no section is `ordered`, so a card dropped on another card is a drop on its section (dragging between days still plans), and Ctrl+Shift+↑/↓ only says to press `o` until Manual.

**A sort shows**: while the tab is sorted the Order menu is marked (the accent's border and tint; `.tasks-sort--on`, set by `applySort` in `js/taskview.js`) and says by what (**Due date**, **Created**, in bold); its first entry, **Manual** (**My order** in My tasks), goes back.
So a task that doesn't drag has its reason on the screen, and the way out in the same menu.
The mark is the shown tab's, as the sort is: Open sorted leaves Today's Order an icon.

Each tab has a sort of its own, and a filter tab saved with one (its `sort`: `due` or `created`) opens sorted by it (Saving and editing tabs).
A choice in the dropdown is the tab's while the page is open, and on `/tasks` the shown tab's is in the address (`order=`: The address of a task list): it survives a reload, and a page opened anew starts in each tab's own sort, else the manual order, again.
A sort answers a passing question, and the manual order is the one you drag in, so a sort picked last week doesn't decide what you see today.
Manual picked on a tab that sorts by itself is kept as `manual`.
A filter tab's is its own (however it is drawn; `sortTab` in `js/taskview.js`), the Open tab's one for its list (`open`) and one for its board (`plan`): Open sorted by deadline leaves Today, which is worked top to bottom, in the manual order.

### The Plan board

**Plan** (`view=open` with `group=day`) is a day board grouped by start date (`TasksCore.bucketKey`): Unplanned (no start date), Today (with the tasks **carried over**: started on an earlier day and still open, `TasksCore.isCarried`), Tomorrow, the next weekdays, Later.
Unplanned is first because planning starts there: its cards are dragged onto the days just below, not up past the whole week.
Later and Unplanned always show.

**Overdue has no section**: a missed deadline shows on the card (red), and the task sits where its start date puts it (an earlier start or today: Today; a later one, accepted in the edit modal: that day).
Only a deadline today puts a task without a start date on Today.
Unplanned's header counts its overdue tasks in red (`· 2 overdue`, `.board-day-overdue`; `boardBuckets` gives Unplanned its `overdue` list), shown even when it is folded, so folding can't hide them.

Dropping a card on a day sets its start date, on Unplanned clears it, on Later opens a date picker (min today+7).
A drop on a task's own heading does nothing, except Later's, which opens the date picker to choose another later date.
A drop on a day after the task's deadline (`planOnDay`, through `startsAfterDeadline`;
not an overdue task dropped on Today) asks "Move the deadline too?" (`#task-deadline-modal`): Move deadline sets start and due to that day,
with an undo toast restoring both;
Cancel writes nothing (A start after the deadline).
An empty section is only its header row, its name muted (min 2rem, 2.75rem on coarse pointers), which takes the drop; nothing grows when a drag starts.

Day headers show a count, in bold with a warning sign at the limit.
Each day's header also says how many tasks are **due** that day, wherever their cards sit (`2 due`, in the colour of a deadline today, `.board-day-due`; Unplanned's `2 overdue` in that of one past; `boardBuckets` gives each day its `due` list): the board places cards by start date, so without it a deadline would be invisible until its day.
A click (or tap) on it, or on Unplanned's overdue count, lists those tasks in a menu (a bottom sheet on phones; `headerTasksMenu`), and picking one selects its card; the tooltip names them too.

The board is Open grouped by day: every section is its share of the manual order, and Flat is what's left of Open: ranking across days.

#### Folding

A section with cards folds from its header: a click anywhere on the header (`.board-day--foldable`, `data-fold`;
the label with its ▾ chevron is the button, `.board-day-fold` with `aria-expanded`, for the keyboard and screen readers;
only the due or overdue count opens its own list) hides its cards,
the header with its counts stays (`.board-day--folded`).
Typically Unplanned, so a long backlog doesn't push Today off the first screen.
A folded section still takes drops (its header is the drop target), and its cards aren't rendered, so j/k, Ctrl+A and the selection skip them.
Folding is remembered per task list in this browser until its user signs out (`localStorage` `zone-tasks-folded:<source key>`, a JSON list of `foldId`s: a day by its distance from today, `day1` for Tomorrow, so it stays folded as the days pass; the other sections by name).

It never hides what you look for: while the viewer filters every section shows (without fold buttons; `userFiltering`: their own words, not the locked chips of a `list=` or `tag=` embed),
and a task that has to be seen unfolds its own section (`unfoldFor`): a `?task=` link,
a new task,
a pick in a header's due or overdue list.

#### Order on the board

In Manual (see Sorting) inside every section tasks are in Open's order (`TasksCore.byOpenOrder`, over several spaces `openOrder`, shared with Open), and they can be reordered there, which edits that one order (there is no Plan order): plan tomorrow in the evening and put it in order on the spot.
A card dropped on a card of a day or Later (`data-ordered` on the header) lands above or below it by the pointer, a line showing where (`dropSide`, `.task-drop-before`/`-after`, mouse and touch);
on another day it also starts the task there (`planOnDay`, so a deadline it passes still asks), start date and place in one move.
Dropped on a Later card from elsewhere, it asks for the date as on Later's heading and lands where Open's order puts it.
Ctrl+Shift+↑/↓ moves the selection one place within its section, never out of it (`planKeyMove`).
Moves follow Open's rules, through Open's own code (`planSectionIds`, `placeShown`, `orderKeyMove`): as on Today, only the moved tasks change place in the full order and hidden tasks keep theirs (`TasksCore.placeInOrder`).

#### Unplanned

Unplanned is the backlog, ranked while planning: it reorders like a day.
A card from elsewhere dropped on an Unplanned card unplans it (as on the heading) and lands where Open's order puts it.
Its header still counts the overdue tasks, most overdue first (Due date sorts the whole board by deadline).

#### Carried over

Carried over has no section: those tasks are on the Today tab already (a past start means available), so they are today's load, and the board's Today section holds them, in Open's order with the rest, so Today reads as Today does and its count and limit include them.
A slipped plan stays visible without a section of its own: Today's header counts the carried-over tasks,
muted,
before its due count (`3 carried`, `.board-day-carried`; `boardBuckets` gives Today its `carried` list, the longest-slipping first; a click lists them, `headerTasksMenu`, shown even folded).
Their cards don't repeat it: "since Mon" shows under the pointer, as a start of the section's own day does (`startSaid` in `js/taskrender.js`), and in the open task; on touch only there.
Committing to one again is optional: dropping it on Today's heading (its own section, but `dropOnBucket` starts it today: `recommit`) or swiping it right starts it today, which takes the badge away.

### By person and By list

By person and By list are the board with another key (`TasksCore.personBuckets`, `listBuckets`; `boardBuckets` in `tasks.js` picks by `st.cut`): the same sections with counts, folding, the manual order inside a section, Order's sorts and the 200-card window; a section's header says how many of its tasks are overdue, in red, with their list on a click.
What is the day's alone stays the day's: the WIP limit's flag, the due and carried counts, Later's date picker.
**1**–**7** and **0** plan the selected tasks there as on every tab; dragging onto a day needs Plan.

On Today a section holds the tasks of the day: By person is who does what today, a team's morning; By list what each list has on.
On a list whose tabs have a Today, `[[tasks: list=team view=today group=person]]` and `/tasks?list=team&view=today&group=person` open it; a view's `group=day` is one list there.

#### Sections by person

**Unassigned** (what no one has, a former assignee's included: `assigneeIs` `none`) and **You** (the tasks assigned to you, and your private ones) are always there, as where a task is let go and taken; then a section for each other user who has tasks in the view, `@name`.
A card dropped on a section's header is that user's (`dropWrite` → `assignTasks`, the function the Assign… dialog uses: one `batch-update`, a toast "1 task assigned to bob" with an undo that leaves no trace; the mail goes as for any assignment); on Unassigned, no one's.
Dropped on a card there, it is assigned and takes that place in the manual order, as a drop on another day's card starts the task there.
A private task is yours: it is under You, Unassigned doesn't take it ("A private task is yours: only a shared task can be no one's"), and dropped on someone else's section it asks for a shared list (the move dialog, "Give 1 task to bob: choose a shared list"), which shares it there and gives it to them (A private task is yours in `docs/spec/users.md`).
A card there doesn't repeat who has it (a former assignee's name still shows, struck through).

#### Sections by list

The **Inbox** is always there, first; a list without tasks in the view has no section (**m** moves a task to any list).
A drop moves the task (`moveTasks`, the function Move to list… uses, with its undo).
A private task dropped on a shared list asks first, as any move to another space (the server's question in "Move it to another space?", `#task-share-modal`: Moving a task or a list to another space), and is then assigned to you, as the move dialog does it;
a shared task is never taken by a private list or the Inbox ("A shared task stays shared": the section doesn't light up, `refusesDrop`);
a task leaving a group's list for one more people see asks the same (Moving a task or a list to another space).
A card there has no list chip.
A task's section is the list its `list` names, known to the page or not: the page reads the lists you see once (`data-lists`) and the tasks again every minute (`zone:tasks-changed`), so a list renamed, made or moved where you see it since then is a section of its own after the others, named as the task names it, with its space as any list (`listLabel`, A list's address), with no lock, taking no drop (the page doesn't know who sees it), and a card dragged out of it goes back into it with Undo; only a task in no list is in the Inbox, and a reload shows the list as any other.

### Today

**Today** is a filter tab like any other, `by:today`: in My tasks' set for a new user (Lists → My tasks), one of **Add a tab…**'s presets (Adding a tab), renamed, moved, edited and deleted as any filter tab.
`view=today` opens the tab named Today, where the source has one (Which tab a page opens on); nothing else looks for it, nor for a set's first filter tab.

It is what you're working on now (`by:today`, as the filter reads it: started today or earlier, or due today or overdue, as `TasksCore.isFocus` says; on the board: Today, its carried-over tasks included, and overdue tasks wherever their start date puts them).
It is Open filtered: one list in the same order (`byOpenOrder`), so there is one manual order, and ordering on Today orders Open (The manual order).
That fits a shopping list: Open is the shop's order, Today today's list, and an item added on Today (on top) is dragged into place among today's items, which places it in the shop's order.
Due and overdue tasks have no section of their own: they keep their place in the order, marked by their date's colour, weight and icon (Look).
Today has no order of its own besides the start date: a start date is the one commitment.

Its rules are those of a tab of today alone (A filter tab's rules): a new task made there starts today, a swipe left unplans, there is no Plan, and empty it says "Nothing planned for today" with **Plan your day**.
With a limit it warns when it reaches it ("⚠ 6 tasks in Today (limit: 5)").
The Tasks links' due count goes by Today's rule on the server (`tasklogic.TaskFocus`), whatever tabs My tasks has (Counts in `docs/spec/navigation.md`).

### Closed

**Closed** is not a tab but a link under the list (`#task-closed-link`, `Closed (N) →`, count from `/api/tasks/closed-count`, refreshed after every write): it is seldom looked at, and a tab would put it beside what is done every day.
While it shows, the lines above the list that are about its open tasks ("4 unassigned", Given to others, what the view is for) aren't (`.tasks-shows-closed`, `markActiveTab`).
In Closed, the link reads `← Back to <tab>`, naming the tab it returns to.

It holds the tasks that are closed: done, and closed undone (won't do), which is why it isn't called Completed.
That is its name everywhere: where people read it (the link, the view's heading, the settings dialog), in the params (`view=closed`), the routes (`/api/tasks/closed`), the files (`closed.json`), a task's `closed_at` and the code.
Nothing is kept of the older name: `completed.json` and `completed_at` are no task file and no field of Zonewiki's, and a page's `view=completed`, a link with it and a client asking the old routes get what an unknown view or route gets.

While the filter has any word (`TasksCore.filterActive`: text, a tag, a name, `list:`, `from:`, `!`, `is:updated`, `is:following`, a date word) or the embed a tag, the link has no number (`Closed →`): the total would read as what the filter leaves, and counting the matches would take every closed task of the year to the browser for a number.
The view's own list, the locked `list:` chip of a list's view, of a page's embed of it or of the Inbox, is no such word: the count is of that list already (`scopeQuery`), so the link has its number (`scopeWord` in `js/tasktabs.js`).
The filter carries over into Closed, so a click shows the closed tasks it matches.

**Closed shows a page, which the server answers** (`GET /api/tasks/closed?limit=`, `Store.ClosedPage` in `go/internal/taskfiles/closed.go`, `loadClosed` in `js/taskdata.js`): of the year's closed tasks of the list's scope that the filter field's words take, the latest closed first, the first 50, and how many there are (`{tasks, total}`).
**Show more (N remaining)** asks for 50 more, a change of the filter asks again (a moment after the last key: `closedStale`), and a link to a closed task (`?task=`) gets that task among them however far down.
The server reads the filter as the browser does (`ParseTaskFilter`, `taskFilter.Matches` in `go/internal/tasks/tasksyntax.go`: every word of Filtering), and looks through the year's tasks without copying them, so it copies and sends the page alone (at most 2,000 at once, `closedPageMax`): a team's year of closed tasks is too much for one answer.
Without `?limit=` the route still answers every closed task of the year the user sees.
`/api/tasks` returns open tasks only, so closed tasks are fetched only when Closed is opened (`fetchClosed`, one request at a time); `tasksGen` refetches if `fetchTasks` replaced the list meanwhile.

Closed's heading has a **year switcher** (`.closed-years`, years from `/api/tasks/closed-years`, shown when there is more than one) for the yearly archives;
`?year=YYYY` opens that year (search links to archived tasks carry it), and going back to a tab returns to this year (`setClosedYear`).

### The manual order

**Every open task has one place in its space's manual order** (`sort_order`), which Open's list, Today and every Plan section show (`ORDERED` in `js/taskorder.js`, `TasksCore.byOpenOrder`): **a new task goes on top** (`CreateTask` in `go/internal/tasks/tasks.go` gives it the place above every task of its space, `position: top`), so what was just captured is where you look, and it stays where you put it.
There is no state of "not ranked yet" and no label in the list: a list reads top to bottom, and a task is moved where it belongs.

**Each space has its own order, of its tasks** (the main space's, a made space's, your own; a task's owner, `manualOrder` in `go/internal/tasklogic/tasks.go`).
A move places a task among its space's tasks alone, so it writes that space's files and no other's, and a space's numbers are its own: none is worked out from, or tells anything of, the tasks of a space you aren't in.
Two tasks of one space stand the same way round in every view that shows both, for everyone who sees both.
A view over several spaces (All tasks, a tag's view, a person's, `search_tasks` with `order="manual"`) shows them **space by space, each in its order**: the main space first, then your own, then the made spaces by title (by name between two of one title; `TasksCore.openOrder` in the browser, `OpenOrder` in the server, both run through `go/testdata/order_cases.json`; the page names your made spaces in that order, the body's `data-space-order` from `SpaceOrder`).
Grouped (by day, person or list) each section keeps its tasks in that order.
My tasks is the one view with an order of its own, yours, across spaces (My tasks' own order): there the Order menu says **My order**.

A task dropped on a task lands where the pointer is: above it on its upper half, below it on the lower half, a line in the gap on that side, with a dot at its left end, showing it while dragging (`dropSide`, `.task-drop-before`/`-after`, mouse and touch; `orderDrop`).
Ctrl+Shift+↑/↓ moves the selection one place (`orderKeyMove`).
Over several spaces a task moves among its space's tasks: dropped on a task of another space, or moved by the keys past one, it stays where it is (`sameSpace` in `js/taskorder.js`; in a board's section a drop on another day's, person's or list's card still writes what it writes there); a drag never changes a task's space.
Only the moved tasks change place in the full order: each goes right after the visible task now above it (or right before the one below, when first), and every task the view or filter hides keeps its place (`placeShown`, `TasksCore.placeInOrder`).
So on Today, sorting in one item never shuffles the catalogue around it.

A task without a place (`sort_order` null: a file edited by hand, an import, an older Zonewiki) shows on top, newest first, and the next move places it there for good (`placeUnplaced` in `go/internal/tasklogic/tasks.go`), before the move itself, so nothing jumps.
`search_tasks` with `order="manual"` reads the order the same way (`OpenOrder`).

#### A move is saved as a move

A list tells the server each moved task with the task now before it and the next one after it that didn't move (`TasksCore.orderMoves` in `tasks-core.js`, `placeShown` in `js/taskorder.js`; `POST /api/tasks/reorder` with `moves: [{id, after, before}]`), and the server gives the task a number between those two's as it has them by then (`PlaceTasks`, `placeBetween` in `go/internal/tasklogic/tasks.go`; `sort_order` is a number, not a count), writing no other task.
So a list that is stale in someone's browser doesn't put its old order back over what a colleague ranked meanwhile; neighbours that are no longer in that order leave `after` to say where, and a neighbour of another space counts as none.
The new order shows at once; a move not saved says why, and the list goes back to the order before the first move still on its way, then, once the last of them is answered, to the server's, since another of them may have been saved (`moveAnswered`).
My tasks' order, which is one user's own, is changed by moves too, so that a phone doesn't put its old order back over what was ranked at the desk (My tasks' own order).

**A move is the only way an order changes.**
No route takes an order whole, and none a place as a number: a `sort_order` sent with a task (one read earlier and sent back) is left aside, a new task goes on top, and a place is given as a position (A position in the order) or a move.
(A deleted task imported again keeps the place it had: `POST /api/tasks/import`.)
A task that goes into another space (its list moved there, the task moved to a list there, a list deleted into one there) goes on top of that space's order, as a new task there does, several in the order they had (`PutOnTop`); a write that gives the task a position puts it there instead.
A closed task that goes into another space leaves its old space's order (`sort_order` null, `LeftItsSpace`), and reopened it goes on top of the new one's (`PlaceReopened`); the next occurrence a repeating task's write makes there goes on top of it too.
A move places the tasks without a place of its own task's space only, so it writes no other space's files.

#### Making room

A task put between two gets the number halfway between theirs, so after some twenty tasks put into one spot the numbers there are used up.
Room is then made around that spot only (`makeRoom` in `go/internal/tasklogic/tasks.go`): the tasks crowded there, as few as give every two of them some distance again (twice as many at each try), get new numbers in the order they are in, and every task farther away keeps its own.
So a team that ranks in one place writes the tasks there, not every task of its space, and never a task of another space: room is made among the space's own tasks, in the ranker's commit.

#### A position in the order

A task can also be given its place by naming it: `position` on `POST /api/tasks` and `PUT /api/tasks/<id>` (Updating a task in `docs/spec/routes.md`), and an assistant's `create_task` and `update_task` (`position`, `after`, `before`; `create_task` in `docs/spec/mcp.md`).
`top` puts the task above the first task, `bottom` below the last, `{after: id}` and `{before: id}` right next to that task: the server finds the neighbour on the other side in the order it has, and the task gets the number between the two as a drop does (`movesTo`, then `PlaceTasks`), in the write's own commit.
Several tasks given one position (an assistant's `update_task` with `ids`) go there one after the other, in the order given, as a drop of several selected tasks.
The task to put it by must be open, and one the user sees: one they don't is refused in the words for a task that isn't there.
It must be in the same space as the tasks put by it (each space has its own order): one of another space is refused, with nothing written.
`top` and `bottom` are of each task's own space.
The place holds in every view that shows both tasks; My tasks' own order is left as it is, as a drop in a list's view leaves it.
An assistant's `update_task` with `mine: true` puts the task at that position in My tasks' own order instead ("put this first for me"; My tasks' own order).

### Long sections

A long section draws its top (`windowed`, `DRAW` = 200 in `js/taskrender.js`): a list or section of more than 200 cards (Open's or Today's list, a sort's group, a Plan section) draws its first 200 and a row **Show N more** (`[data-draw-more]`), which shows that section whole from then on (`st.drawAll`).
A section's count is of all its tasks, the filter searches all of them, and a task that has to be seen (a `?task=` link's, a new one: `unfoldFor`, `st.mustDraw`) shows its section whole.
All tasks of a large wiki is thousands of cards, and a list is read from its top.

### No hiding

Every open task is always reachable from its own tasks (Open or Plan) and from search.
Dates decide where a task appears, never whether.

## Settings

**List settings…**, the first item of the list's **⋯ menu** (on a wiki page the ⋯ of the embed's toolbar, `#task-more-btn`; on the Tasks page the page's own ⋯ beside the heading, The Tasks page's ⋯ menu), opens **List settings** (`#task-settings-modal`, `js/tasksettings.js`): what the list is and how it opens.
A setting is kept where it belongs: what the tasks shown are with them (a list's own with the list, My tasks' and the Inbox's with you, All tasks' for everyone), how a page looks at them in that page's `[[tasks: …]]`.
Tabs are no field of it, their names and WIP limits neither: they are saved and edited on the tabs themselves (Saving and editing tabs).

**On a list's own page (`/tasks?list=<name>`) the dialog has two parts**, each shown only with something in it (drawn by `templates/tasks_page.html`; the other dialogs have the fields alone):

| Part | What it has | For whom |
|------|-------------|----------|
| **The list** | the line that says whose these settings are; **Name**, with **Rename…**; **Who sees it** (the space's name, "Only you" for a private list; not in a wiki without users), with **Change…**, on a private list **Make shared…**; then the fields below | who manages the list |
| **Only for you** | three boxes, each where it can be chosen: of a shared list **Follow this list** (Following a list) and **Show its unassigned tasks in My tasks** (Show unassigned in My tasks), of any **Pinned** (Pins) | who may write tasks |
| the foot | **Delete…**, at the left, apart from Save and Cancel | who manages the list |

**Rename…**, **Change…**, **Make shared…** and **Delete…** open their dialogs over this one; Cancel there comes back to it.
They load the page again, so while something here is changed and not saved they are off, with "Save your changes first" as their hover.

| Field | Setting | Whose | |
|-------|---------|-------|---|
| Opens on | `view` | the page's embed; the source's on `/tasks` | The tab it opens on (below) |
| The Open tab shows | `group` | the page's embed; the source's on `/tasks` | Flat (one list), Plan (the board by start date), By person or By list: those the view offers (and the one set) |
| Tags of a new task (on request) | `new` | the list's; All tasks' | Comma-separated, in place of the filter's single tags; empty: the single tags the view shows |
| Keep tasks (on request) | `keep` | the list's | New tasks there are keep tasks: the edit modal's box starts ticked (Keep tasks) |
| Leave out of My tasks (on request) | `home` | the list's | `off`: its tasks are not in My tasks nor in the Tasks links' count (Leave out of My tasks). Offered on a list that is yours: a private one |
| Shows only the tags (on request: Filter by tag) | `tag` | the page's embed | The filter: `a,b` both, `a\|b` either, `-a` without |
| Shows only the tasks of (on request: Filter by person; with someone to assign to) | `assignee` | the page's embed | `me` whoever looks, a user's name, `a\|b` either, `none` no one's, `-a` not theirs |

**Opens on** offers the tabs every viewer of the setting has, by their names: Open, written as `open`, and the filter tabs, written as their names (`view=Next_2_days`).
Your own are offered only on My tasks and the Inbox themselves; a `list=mine` or `list=inbox` embed offers Open alone, as it draws each reader's own tabs, which the page's other readers don't have.
Closed is offered only where the page says `view=closed`.
On a page, a `view=` naming none of these (a `list=mine` box's own tab, a tab no longer there) is offered as written, so a Save leaves it unless Opens on is changed.
Empty it reads **The leftmost tab**, on a page **Default** (the source's Opens on).

### What each view offers

While a space's tasks can't be read, the views and task chips leave them out for who sees that space (`Store.Open`, `ClosedPage`: lenient); a search is refused instead, but for one task file that can't be read in a folder that can (A space that can't be read in `docs/spec/search.md`).
Each of those reads says to its caller whether it left something out (`OpenWhole`, `ClosedPage`'s `whole`; `Req.TasksPart` for a request's own), going by the places its user sees alone: one they don't see is never read for them, so it can't show.

**A task list then says so in one line above its tasks**: "Some tasks couldn’t be read just now, so some may be missing here." (`.tasks-part`), in sharing mode too.
It names no list and no space, nor how many; who doesn't see the place gets the answer they always get.
An empty view says "No tasks in what could be read." meanwhile, and Updates shows its Tasks with the line, not that all is read.
The chips and the counts (the sidebar's, the switcher's, Closed's) stay without a word.
- It goes by the read that made the list shown: `Zone-Tasks-Part: 1` on the answers of `/api/tasks`, `/closed`, `/closed-years` and `/closed-count` (`sayTasksPart`), `"part"` with the tasks a page brings along (`tasksInitial`). So a file of closed tasks is told on Closed (and on Updates, which has those closed lately), not on Open. Any place its user sees counts, whichever list is shown.
- Closed goes by its years' answer too: where an earlier year's file can't be read, this year's view has all its tasks but no button for that year.
- It comes and goes as the list loads again, with no reload of the page. While it shows, the minute's poll loads the lists again whatever the word says (Keeping lists current): a file that can be read again leaves the word as it is.
- An embed of a list whose space's lists can't be read has the same line in its place, not that the list isn't there (A list that isn't there); it shows the list again when the page is loaded again.

| View | Fields | For whom |
|------|--------|----------|
| A list (`/tasks?list=`, or a page that shows it) | all but the filter on `/tasks?list=`; on a page the tab, the grouping and the filter are the page's (the list's own fields only for who manages it), Opens on **Default** where the page names no tab (where the list opens), never the list's own Opens on as if the page named it | everyone who sees the list, or only you for a private list |
| An embed of no list, of All tasks, of My tasks or of the Inbox (`[[tasks: tag=work]]`) | Opens on, The Open tab shows and the filter, written in its `[[tasks: …]]`; the rest is its source's, set there | everyone who sees the page |
| All tasks (`/tasks`) | Opens on, The Open tab shows, Tags of a new task | everyone |
| My tasks (`/tasks?list=mine`) | Opens on, The Open tab shows | you alone |
| The Inbox (`/tasks?list=inbox`) | Opens on, The Open tab shows | you alone |

No view offers a WIP limit or tab names: they are each tab's (The WIP limit, Tab names; `has` in `settingsForm`).
The dialog shows what is changed most: Opens on and The Open tab shows.
The other fields show only when set as the dialog opens (`[data-field]`, `showField` in `settingsForm`);
for the rest a line of quiet words under the fields offers each the view has, "+ Tags of a new task", "+ Filter by tag", "+ Filter by person", "+ Keep tasks", "+ Leave out of My tasks" (`.task-add-fields`, as in the task dialog): a click shows the field and puts the cursor in it, and ticks a box (Keep tasks, Leave out of My tasks), since asking for it is asking for that.
**Pinned** is on the list's own page alone, under **Only for you** (Pins).
The line above Save says whose the settings are: the list's, for everyone (or "which only you see" for a private list), or the page's; on a list's own page it stands under the heading **The list**, so the choices only for you aren't read as everyone's.

### The WIP limit

A WIP limit (work in progress) is a tab's, Open's too: its `limit` in its set, set by **Edit…** on the tab (Saving and editing tabs).
The tab shown warns at this many tasks while drawn as one list ("⚠ 6 tasks in Today (limit: 5)", with the tab's name), and on the Plan board a day section with at least this many has its count in bold, with a ⚠ titled "Over the limit (6/5)" (`.board-day--over`): the shown tab's limit, on the Open tab Open's own (`LIMIT` in `tasks.js`).
A tab without one has none: no tab borrows another's.
A number outside 1–99 is refused (`CheckTabs`).

### Tab names

A tab's name is its `name` in its set, Open's too, given by **Rename…** or **Edit…** (Saving and editing tabs): a shopping list's tabs can read **Catalogue** and **Shopping**.
Only the words change: `view=open` stays the Open tab, and a filter tab's `view=` is its name (Which tab a page opens on).
The browser reads the names back from the buttons (`tabLabel`) for the "← Back to …" link, Opens on and the ⟲ tooltip.
A list's, My tasks' or All tasks' settings hold no `labels` nor `limit` (the tabs say both): one written by hand is kept as a key Zonewiki doesn't know, read by nothing (`ListSettingKeys`).

### Not which list it shows

`list=` isn't in this dialog (it is in the editor's, where the dialog writes the embed: `.Editor` in `task_settings_dialog`).
Another name there would show another list, which reads like a rename and isn't one; a list is renamed by **Rename…** in its settings on `/tasks?list=<name>` and made by **New list…** in the ⋯ menu there.

### Where there are no settings

No List settings…: the editor's preview, an old version, a page from the uncommitted list (only a page view renders its own file: `RenderOpts.EditSlug`) unless it shows a list you may change, a name no list has, the headless app, a viewer, sharing mode; nor a list's own page for who neither manages it nor has a choice of their own about it.
Of those, a viewer's list on `/tasks` or on a page view keeps its ⋯ menu, with Export tasks (Export and import); the preview, an old version, the headless app and sharing mode have none.

### Where settings are kept

The app says where its settings go in `data-settings-*` on `.tasks-app`, from `buildTasksEmbed`: `-page`, `-index`, `-raw` and `-embed` for an embed's `[[tasks: …]]` on a page, as written there; `-list` and `-list-set` for the list shown: its ref and its own settings as JSON; `-all` for All tasks, `-mine` for My tasks, `-inbox` for the Inbox, `-home` where Leave out of My tasks is offered.
Each place is saved to by its own marker alone (`js/tasksettings.js`): a view with none of them has no List settings…, so nothing goes to All tasks, everyone's, for want of another marker.
My tasks' and the Inbox's dialog is drawn only where their save passes (`OwnRegistryRefused`: a private folder, and one's own registry writable), so not to an asker with none.
Where its tabs go it says on the tabs' control (`data-tabs-*`: The tabs and the Open tab's control).

| What | Kept in | Example |
|------|---------|---------|
| A list's own settings | the registry (The registry), wherever the dialog was opened: on `/tasks?list=<name>` or on a page that shows the list; they hold wherever the list shows | `{"name": "shop", "view": "Shopping"}` |
| An embed on a page | that `[[tasks: …]]`: the tab, the grouping and the filter, and nothing else | `[[tasks: tag=work view=open]]` |
| All tasks (`/tasks`) | the shared registry's `all` (`AllParams`, `SetAllParams`), the main space's: for who is in it, anyone else gets the defaults; changed by the main space's owners (`setsAllTasks`), as they manage its lists; no pin and no filter (`AllSettingKeys`) | `"all": {"view": "open", "group": "none"}` |
| All tasks' tabs | everyone's in the shared registry's `all_tabs`, changed by the main space's owners; your own in your registry's `all_tabs` | `"all_tabs": [{"name": "Open", "open": "1"}, {"name": "This week", "filter": "by:+6"}]` |
| My tasks (`/tasks?list=mine`) | your registry's `mine` (`MineParams`, `SetMineParams`, `MineSettingKeys`; one with no private folder has none to set: 400), for you alone; no pin and no filter | `"mine": {"view": "Today"}` |
| My tasks' tabs | your registry's `mine_tabs` | `"mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today", "limit": "5"}]` |
| The Inbox (`/tasks?list=inbox`) | your registry's `inbox`, as `mine` | `"inbox": {"view": "open"}` |
| The Inbox's tabs | your registry's `inbox_tabs`, as `mine_tabs` | `"inbox_tabs": [{"name": "Open", "open": "1"}, {"name": "Next 7 days", "filter": "by:+7"}]` |

My tasks' dialog says "For My tasks: yours alone.", the Inbox's "For your Inbox: yours alone."
What Zonewiki mails you about your tasks is not a setting of My tasks or of any list: it is on the **Notifications** tab of your Settings (Mail, under News on your tasks).

### Saving settings

**On a list's own page Save sends each part that was changed to where it is kept** (`saveEach` in `js/tasksettings.js`): the list's settings as below, **Follow this list** to `POST /tasks/follow-list`, the unassigned to `POST /tasks/mine-unassigned`, **Pinned** to `POST /tasks/pin-list`.
All are sent, one refused or not. With one refused the dialog stays open and says which wasn't saved and why; what was saved counts as kept, so a second Save doesn't send it again, and the page loads again once the dialog closes.
Each part counts as saved only by its route's own answer (the settings' `{"ok": true}`, a choice's redirect to the list): at anything else (a proxy's page, no answer) the dialog says "Can't tell whether that was saved" and stays open.
One saved but not committed is said so ("Saved, but not committed to the history …") and counts as saved: the next Save, or Cancel, loads the page again.
An answer that comes once the dialog was closed and opened again changes nothing in the open one, which sends only what was changed in it.

The dialog sends only what was changed (`changedParams`) to `POST /api/tasks/settings` (`tasksSettingsRoute`), and the tabs send a set of tabs (`js/taskeditabs.js`), each to its place:

| Body | Writes | Commit |
|------|--------|--------|
| `{list, set}` | a list's settings (`SetListSettingsOp`) | "Change the settings of list #<name>" |
| `{page, index, was, set}` | an embed on a page | "Change the task list's settings on <slug>" |
| `{all: true, was, set}` | All tasks | "Change the settings of All tasks" |
| `{mine: true, was, set}` | My tasks | "Change the settings of My tasks" |
| `{mine: true, was_tabs, tabs}` | My tasks' tabs, in your registry's `mine_tabs` (`SetTabs`) | "Change the tabs of My tasks" |
| `{inbox: true, was, set}` | the Inbox's settings, in your registry's `inbox` | "Change the settings of the Inbox" |
| `{inbox: true, was_tabs, tabs}` | the Inbox's tabs, in your registry's `inbox_tabs`, as My tasks' | "Change the tabs of the Inbox" |
| `{all: true, was_tabs, tabs}` | everyone's tabs of All tasks, in the shared registry's `all_tabs`: as `{all: true, was, set}`, its owners alone (`AllTasksRefused`) | "Change the tabs of All tasks" |
| `{all: true, own: true, was_tabs, tabs}` | your own tabs of All tasks, in your registry's `all_tabs`; `tabs: []` takes the key out (nothing is written where there is none) | "Change your tabs of All tasks" |
| `{list, was_tabs, tabs}` | a list's shared tabs, in its entry's `tabs` in its registry (`SetListTabs`): as `{list, set}`, who may manage the list alone | "Change the tabs of list #<name>" |
| `{list, own: true, was_tabs, tabs}` | your own tabs of a list you see, in your registry's `list_tabs` under the list's address (`SetOwnListTabs`); `tabs: []` takes the key out | "Change your tabs of list #<name>" |

`set` maps a setting to its new value, `""` taking it out; `was` is an embed's params as the dialog saw them.
A body names one place: one naming several (`{inbox: true, all: true, …}`, `{list, mine: true, …}`) is refused (400) before anything is read (`namesOnePlace`), as a set of tabs naming several is (`namesOneTabSet`).
So saving without a change writes nothing, and a param the dialog doesn't know stays as written.
The server checks each value (`CheckEmbedSettings`: one word without `[`, `]` or a backtick; `view` a view, `group` one of `none`, `day`, `person`, `list`, `new` cleaned like tags, `keep` a yes, `home` `off`, `assignee` words of the filter; a list takes only its own settings, `ListSettingKeys`, an embed only an embed's, `EmbedSettingKeys`: `list` and `pin` are refused; no view takes `labels` nor `limit`, `MineSettingKeys`, `AllSettingKeys`).

A set of tabs is sent whole: `tabs`, a list of `{name, open, filter, group, sort, limit}` as the registry keeps them (values text, `open` `"1"` or `true`), with `was_tabs`, the set as the page showed it (`data-tabs-*`; the default, Open alone, until one is saved).
A body without `was_tabs`, or with something other than such a list in either, is refused (400).
`tabs` goes with nothing else: with `set`, `page`, `index` or `was`, without exactly one of `mine`, `inbox`, `all` and `list`, or `own` without `all` or `list`, the body is refused (400) before anything is read.
My tasks', the Inbox's and your own tabs are refused, before any registry is named, to a visitor, a viewer or a read-only connection (403), who is told that alone, and then to one with no private folder or a connection not given it (400), as every write into your own registry is (`OwnRegistryRefused`: pins, My tasks' order, both views' settings); everyone's to who isn't in the main space (404) or doesn't own it (403).
A list's shared tabs are refused as its settings are (`listForManage`): a list you don't see, one there is none of and the Inbox are no list (404); one whose tasks you may not write (a viewer, one who reads its space alone) or that you don't manage is refused (403).
Your own tabs of a list are refused as your own tabs of All tasks are, before any list is read (`OwnRegistryRefused`); then a list you don't see, one there is none of and the Inbox are no list (404), in the same words; a private list has no own tabs, its tabs are the list's alone: they are refused (400), and own ones stored before it was made private are neither drawn nor deleted (`ListTabs`).
Where the lists of the space the name means can't be read, whether there is one can't be told: who sees that space gets a 503 (`ErrCorrupt`'s words) instead of "no list", for any name in it, and who doesn't the same 404 as ever (`ListUnread`); so for a list's settings, and its rename, delete, share and move.
Who sees a list may save their own tabs of it, one who reads its space alone too: they are in your registry and shown to you alone.
Such a save changes the list's key alone: every other key stays, also one of a list Zonewiki couldn't read just then, never pruned; a `list_tabs` that is no object refuses it (503) and stays as it is.
Then the set is checked (`CheckTabs`, below), and under the task files' lock `was_tabs` is compared with a strict read of the one registry written (`TabsIn` of `ReadListsStrict`; a list's, `ListTabsOf` of its entry; your own of a list, `OwnListTabs`): anything else is a conflict (409, "The tabs were changed meanwhile. Reload the page and try again."), and a registry that can't be read is never read as no tabs: the save fails with a 503 (`ErrCorrupt`'s words), as a save of My tasks' or All tasks' settings does.
A list whose entry is gone from its registry meanwhile is a conflict too (409, `msgListsChanged`), never an entry added; the same set again writes nothing.
A list's entry whose `tabs` is no set of tabs (a hand edit) shows the default, and a save from it replaces it.

| A set (`CheckTabs`) | Takes |
|---------------------|-------|
| `name` | 1–30 characters, trimmed, without `[`, `]`, a backtick or a line break; unique in the set, in any case |
| `open` | the Open entry: a name and a `limit`, nothing else |
| `filter` | at most 300 characters, the same; kept as typed |
| `group` | `none`, `day`, `person` or `list`, never on Open; empty: Flat |
| `sort` | `manual`, `due` or `created`; empty: the manual order |
| `limit` | 1–99, on Open too; empty: none |
| My tasks', the Inbox's, a list's and everyone's | the Open entry once and 0–12 filter tabs |
| Your own of All tasks | 0–12 filter tabs, no Open |

An embed's params are rewritten in place (`SetEmbedParams`, `SetEmbedArgs`): a param keeps its place,
a new one goes last,
one written twice is written once;
the rest of the page is untouched.
Opens on is written as `view=` (`open`, a tab's name), and what the Open tab shows as `group=`: each when it was changed or was written already (`changedParams`); on a page both are the page's, on `/tasks?list=` the list's.

A page is changed in one commit (`ChangePageOp`: what it held uncommitted is committed first), a registry in one commit, each in the words above.
When the `[[tasks: …]]` is no longer as the dialog saw it (the page was edited meanwhile), nothing is written: 409, "The page has changed since.
Reload it and try again."
Other refusals: 400 with the reason, 403 for a viewer, for a list you don't manage and for All tasks by who doesn't own the main space ("The settings of All tasks are changed by the owners of the main space"; they get no settings dialog there), 404 for a page or a list you can't see; the dialog shows the message.
After a save the page loads again without the tab, the grouping and the order chosen on it, so the list opens as just set (`openAnew`).

## Export and import

A list's tasks can be saved as a file, to keep a copy, move a list to another wiki or hand it to someone.
**Export tasks** and **Import tasks…** are in the list's **⋯ menu** in the toolbar, under List settings… (`#task-more-btn`, `.tasks-more-btn`; the cards' menu, `showMenu` in `js/taskmenu.js`, a bottom sheet on phones; the code in `js/tasksettings.js`).
The ⋯ menu is there for whoever sees the tasks, not only where a list has settings (`Menu` in `buildTasksEmbed`): not in sharing mode, nor in the headless app or for a name no list has.
**Export tasks** is in it for whoever sees the tasks, a viewer and a list's member who doesn't manage it too (the route answers what they see);
**Import tasks…** for who may write the tasks (`data-writes`: not a viewer), as the route asks: `MayWriteTasks`, and `CanWriteList` for the list imported into.

### Export tasks

**Export tasks** (`GET /api/tasks/export?list=&tag=&assignee=`, `?list=mine` for My tasks, `?lists=` for several; `apiExport`) downloads `zone-tasks-<list>-<date>.json` (`all` for All tasks, `my-tasks` for My tasks;
the name goes into `Content-Disposition` quoted and escaped, `mime.FormatMediaType`, as the list's name is the request's): the tasks the list shows (its `list=` and `tag=`, not what is typed in the filter field),
open and closed of every year,
each as the API shows it,
with its description,
dates,
recurrence,
comments and history: `{"zone_tasks": 1, "list": "shop", "tag": "", "exported_at": "…", "tasks": […]}`; each task says the list it is in (`list`).
It holds the shared tasks and your own private ones, marked `"private": true`: what you see, read as any view reads them (`Store.ReadAllStrict`, which holds up no task write while it reads).
Where a task file or the lists of a space you see can't be read there is no file but "A part of the wiki you see couldn't be read" (500, `MsgPartUnread`): an export is a backup, and one that lacks tasks would look whole.
Nor is there one while a space's own file, or the folder of them, can't be read (`PlacesTold`): who is in that space can't be told, so everyone reads the same words, which name no space; of a private space, its user alone.
While only some lists or spaces can't be read, an export of lists that were found is still given (`TestAnExportIsRefusedWhereASpaceMayBeMissing`).
Who doesn't see that space gets the export of a whole wiki (`TestTaskViewsSayThatTheyLackTasks`).

### Import tasks

**Import tasks…** (`POST /api/tasks/import`, `apiImport`): pick such a file, and a dialog (`#task-import-modal`) says what it holds ("Import 12 tasks from “shop.json”") and asks for a tag of your own; **Import** adds its tasks to the list the menu was opened in, Cancel nothing.
In a view of no list the dialog says where they go, to who has an Inbox (`#task-import-where`): "Each task goes into the list it names. If you have no such list here, it goes into your Inbox, tagged #imported."
A file that holds no list of tasks is refused at once, in a notice; one with no tasks says "Nothing imported: the file has no tasks.", and one whose tasks are all here already "Nothing imported: the tasks are already here."
A task left out because files under its id are, or may be, in another space's folder (`TaskFolderElsewhere`, A task's files) isn't here: it is counted apart (`elsewhere` in the answer) and said so, without naming the space ("Nothing imported: 1 was left out: files under its id may be elsewhere in the wiki.").
A viewer can't import (403).

The notice says what happened ("Imported 12 tasks; 3 already here.") and has **Undo** (also Ctrl+Z, for the few seconds it shows; `showUndo`): the tasks just added are deleted again (`/api/tasks/batch-delete` with the `ids` the import answered).
It has no Undo where you may not delete every task the import added (`kept` in the answer, asked as the delete asks: `mayDeleteEach`): an admin's import keeps the file's makers, so in a space the admin writes in but doesn't own, only its owners can delete them all (their maker can delete a task of their own).
Its last part says how many went to your Inbox instead of where they asked (`inbox` in the answer; the tag, below): "Imported 12 tasks; 3 already here; 2 lost their assignee; 3 went to your Inbox, tagged #imported: private, assigned to no one."
One commit, "Import N tasks"; tasks that go into several spaces are one in each, whose N counts that space's own (`importSays`): its readers don't learn how many you brought in elsewhere.

A file that isn't an export (no `tasks` list, a task without a title, or one whose `private` is neither true, false nor null, or whose `private` or `space` is written in another case, `"Private"`, `"SPACE"`: who may see it can't be told, `audienceUnread`) is refused whole (the server's reason shows in the dialog), as is one with more than 10,000 tasks (`importMax`); a bare JSON list of tasks is taken too, so a file written by hand or by a script needs only `[{"title": "…"}]`.
A task's dates come in as the API keeps them (`YYYY-MM-DD`, a month or day of one digit padded: Dates); one that is no day comes in as none.
Closed tasks arrive closed.

#### Where imported tasks go

They go into the list the menu was opened in, whatever list they were exported from, so a `shop` export imported into `groceries` shows up there, and they get the tags a new task there would (`new`, or the single tags the view shows); their own tags stay.
In a view of no list (My tasks, All tasks, a tag's view, an embed of no list on any page) each goes into **the list it names**, when you see that list and it is as private as the task was (`placeSnapshot`); otherwise into **your Inbox**, private and assigned to no one, never into a list it didn't name (no `general` is made or picked for it).
A plain name of an older export with `space` is that space's list, without it the main space's; with a `space` that is a user's own (`~/ann/home`) or no text, a shared task's list can't be told, and it goes into the Inbox.
A space you aren't in, a closed one or one that isn't there, and a list that isn't there, are all the same: the task is in your Inbox, and nothing tells you which it was.
A task put there **gets the tag `#imported`** (`importedTag`; one that has it in any case keeps its spelling), so you can filter by it and move them together, but for a task that asked for the Inbox: one that names it (`inbox`, `none`), or a private one that names no list; so an export of your own Inbox comes back as it was.
On a shared list's view every private task gets it, whatever it names; on the Inbox's or a private list's view none does.
The tag is an ordinary one: it stays when the task moves, where the list's readers see it.
A list you see but can't write refuses the whole import; so does a task that needs the Inbox when you have none (400) or the connection wasn't given your private place.
What can't be read (a list's registry, a space, a task file) refuses it too (503), and is never taken for a list that is gone.
A task's text comes in as it is: a plain link in it (`[[beds]]`) is read from the space the task is in, so in your Inbox it may name nothing, or another page, until the task is in a list of its space again.
`private/<space>/<list>` names a list of your own private space of that name, whoever exported it: another user's file goes into your space's list, or where you have no such space or list, or it is removed, into your Inbox; an import makes no space and writes into no removed one.
Imported on the Inbox's view, every task goes into the Inbox: yours alone, without an assignee (an importer with no Inbox of their own is refused: 400).
A task exported private stays private, wherever it is imported: into a shared list it goes to your Inbox instead; into a private list of yours every imported task is private, as a new one is.
A task that names an assignee and comes in as no one's is counted, and the toast says how many ("…; 2 lost their assignee"; `unassigned`): someone who can't be given tasks here (no user of this wiki, disabled, a viewer, or one who doesn't write in the space of the list it goes into, whether or not the task was in this wiki before), or any name on a task that goes into the Inbox or a private list. The tasks tagged `#imported` are not counted again: their part of the notice says it.

#### A task keeps its id

One whose id is in the wiki already is skipped: importing the same file twice adds nothing, and a file exported here brings back only what was deleted since (an id that isn't a UUID is replaced).
A taken id is told also to somebody who can't see the task: that it is taken, and no more (not its title, list or space).
The ids are every owner's, a closed private space's too, read strictly (`Store.IDsLocked`, `Store.TakenLocked`): while a task file of any owner can't be read, whether an id is free can't be told, and the import and an undo that brings a task back are refused (503, "task storage temporarily unavailable", which names no space), never let through to make two tasks of one id.
So it is while a made space's file is a link, a folder or can't be looked at, or the spaces' files can't be listed, or its file is gone and its folder still there (`Store.UnlistedSpaces`; put the file back, or move the folder out of the wiki's), or the folder of a space on `.zone/repos` isn't there (a disk not mounted; `Store.ReposAway`) (`closedTaskSpaces`): such a space is no store, and its tasks would read as none.
A new task is still made then, under another id where its own can't be told free (A task's files).
An admin's import keeps the occurrence before it (`spawned_from`); anyone else's has none, or a `[[task:…]]` of a closed task would stand for it (Names in comments and history).
So a list can't be duplicated within one wiki this way.

#### A tag of your own

The dialog's field (optional; `also`) gives the imported tasks a tag too, on top of the list's, to find the batch again later (`from-anna`); cleaned like any tag, several comma-separated.

#### Names in comments and history

`importedBy` (in `go/internal/tasks/taskby.go`): a non-admin's import keeps their own name on a comment or a history entry and blanks everyone else's (by no one), as the file could say anything, also where the task was in this wiki before; an admin's keeps the file's names (a wiki moved, a backup put back; Who made a change in `docs/spec/users.md`).

## Interaction

How a task list is worked with: its header, the filter, opening and editing a task, the quick actions on a card, selecting several, dragging, and the cards themselves.

### The header

Tabs, how the Open tab shows its tasks, the filter button (a funnel), the **Order** and **New task** sit on one line, every control 34px high (`--control-h`; the frame around the choices beside the tabs is drawn 26px high), with no line under them.
The filter field is not on it: it opens on a line of its own below (The filter's line).
The tab shown is shaded, and has a caret where a click on it opens its menu.
**New task** is the tasks' main action and filled; in a page's task list it is a plain button.
The **Order** is an icon until a sort is on, so the header has one shape on every list.
Where the line is too short (`js/taskfit.js`, `data-fit` on `.tasks-header`), the header gives up, in this order, **New task**'s words (`label`: a plus stands for them), then tabs, from the last on and never the one shown.
They go under **More ▾** at the line's end (`.tasks-tabs-more`, `data-folded` on the tab), a menu of them; one picked there is shown and comes back on the line.
Only when the tab shown is so long that it alone leaves the toolbar no room does the toolbar take a line of its own (`wrap`): there the tabs' line holds every tab that fits (the rest under **More ▾**), and the label is back.
So a list with many tabs, or a few with long names, keeps one line.
It is measured, not set by the window's width: a list's column is as narrow on a wide screen as the details beside it make it, and what crowds it is its tabs and a sort's name.
The tabs' line counts the Open tab's Flat/Plan control too, so it stays beside the tabs.
On a phone none of this runs: its header is the one below.

On a phone (≤640px) the tabs share their line with the filter button, ⋯ and a plus (accessible name "New task"), tabs 36px high inside their frame and choices 38px, as on any touch screen.
Tabs with more than their room scroll sideways, the chosen one in sight and a fade at an edge with more beyond it (`scrollTabs` in `js/scrollhint.js`, as the settings' tabs).
The line under it holds what the tab adds (how it shows its tasks, the Order), and the filter's line comes after it.
Where nothing is grouped or filtered (Today, most days) the list starts right under the tabs.

#### The filter's line

The filter field shows only while it is used, by the same rules at every width (`showFilter`, `syncFilterShown` and `closeWhenLeft` in `js/tasktabs.js`):

| The filter | Under the header |
|------------|------------------|
| not asked for, nothing filtered | nothing: the list starts there |
| not asked for, on a page whose box has `list=`, `tag=` or `assignee=` | the list's name with the list sign, then those words (`shop #work @none`), quieter than the viewer's own, which follow on the same line; the **×** is there for the viewer's alone |
| asked for: a click on the filter button (`.tasks-filter-btn`, "Filter (/)"), or `/`, `#`, `@` | the field (`.tasks-filter`), the cursor in it |
| left with words in it, or set by what isn't the field (an address with `?tag=`, `?search=`, `?assignee=` or `?from=`) | the words as one line of text (`.tasks-filter-line`), a long one cut with an ellipsis and whole in its tooltip, and an **×** that clears them |

A click on the words, or Enter with the focus on them, opens the field again.
The field closes with a second click on the button, with Esc (an open completion takes the first), and when the focus leaves it for elsewhere: not for its own chips, buttons and completion, nor for the **Save as tab** dialog, which gives the focus back.
A press of the mouse elsewhere closes it only once the button is up, so the click lands on what it was made on; the words' line is as tall as the field, so one in the other's place moves nothing.
While the list is filtered the button is shaded and its sign in the accent colour (`.tasks-filter-on`).
Closed opened from a filter tab keeps the tab's tags, lists and people, and says so only by its "← Back to" that tab.
Only the viewer's words mark the button (`viewerFilter`), and **Save as tab** saves the same.
A page's own (`boxList`, `pageWords`: an embed's `list=`, `tag=` and `assignee=`) are said on the line alone, also where the page's heading says the list's name: it need not, and one rule is easier to read; a screen reader hears "Set by the page" before them, the tooltip says it too.
A filter tab's words are said by the marked tab, and on `/tasks` the list's name by the heading: neither is on the line.
The page's are locked chips in the field once it is open, and one typed again isn't said twice, as it narrows nothing.

### Filtering

The **filter field** (`#task-filter-search`, `TasksCore.parseFilter`/`matchesFilter`) narrows the list to what its words say:

| Word | Shows |
|------|-------|
| text | the tasks with it in their title or description |
| `#word` | the tasks with that tag; several `#words` must all match |
| `#a\|b` | the tasks with either tag; a pipe that is part of a tag is written `\\|` |
| `-#word` | the tasks without that tag (`-#a\|b`: with neither) |
| `list:shop` | the tasks in that list, by its address (`list:recipes/todo`, `list:private/todo`, `list:main/shop`; a plain name is the main space's, in a page's embed its page's space's: `TasksCore.parseFilter`'s `home`, `data-list-home`); `list:a\|b` either; a list is no tag, so `#shop` doesn't find it, and a list word is cleaned as a list's name (`CleanList`, the browser's `listWord`): a `#` is no part of an address, so `list:#shop` is `list:shop`, hyphens at its ends go (`list:shop-`), a slash with no space before it leaves a plain name (`list:/shop` is `list:shop`, as `ParseListAddress` reads it), and `list:#` and `list:main/` name no list and find nothing (`-list:main/` leaves nothing out), in the server's filter and the browser's alike, and on Closed, which the server filters as the browser sends it (`filterAddresses`) |
| `-list:shop` | the tasks not in it |
| `list:inbox` | the tasks in no list, the Inbox, as `list:none` says too |
| `!high` (or `!`), `!low` | the tasks of that importance |
| `is:updated` | the tasks with news for you; none in sharing mode |
| `is:following` | the tasks you follow (Following a task) |
| `from:anna` | the tasks anna made (`created_by`); `from:me` your own, `from:a\|b` either's, `-from:anna` not hers; a private task is its user's own making |
| `@anna` | the tasks assigned to anna; `@anna\|bob` either's, `-@anna` not hers, `@me` yours, `@none` no one's (Assigning tasks in `docs/spec/users.md`) |
| `by:fri` | the tasks for today by that day: a start date or a due date on it or before (Today's rule, `isFocus`/`TaskFocus`, up to that day), so carried-over and overdue ones too |
| `start:fri`, `due:fri` | the tasks with that date on that day |
| `due:<today`, `due:<=+3`, `start:>tomorrow`, `start:>=2026-10-03` | the tasks whose date compares so with the day; one without the date doesn't match |
| `start:none`, `due:none` | the tasks without that date |

A date word's day is one quick-add reads (`ParseDateWord`, `TasksCore.parseDateWord`: `today`, `tomorrow`/`tmrw`, a weekday, the next one, never today, `+3`, `+3d`, `+2w`, `2026-10-03`), read on today whenever the filter runs, so a saved `by:+1` keeps meaning up to tomorrow:
on Open and Today the browser's today (`todayStr()`), as the Today tab counts it;
on Closed the wiki's (`Today()`), where the server filters the page, and the browser doesn't read the date words again (`tasksInView`);
in `search_tasks`' query the wiki's too (`DateWords`; `search_tasks` in `docs/spec/mcp.md`).
Its prefix is of any case; a word whose day is none (`due:xyz`, `by:`, `by:<today`, `by:none`) finds nothing, in the server's filter and the browser's alike (`takeDateWord`, `TasksCore.dateWord`; `search_tasks` refuses it, naming the word); several must all hold; a leading `-` (`-by:today`) leaves it text.

The filter button opens it (The filter's line), as do `/` and `#`, which starts a tag; with someone else in the wiki `@` opens the field and starts a name, and typing one suggests `me`, `none` and who has tasks here.
Esc leaves the field, which closes it.
Its tooltip lists the syntax (the date words too), `is:updated` too where there is Updates (any name, not in sharing mode), and `is:following` with someone else in the wiki, where Follow is.
While it holds something of yours (text, or a chip the page didn't set) an **×** at its end (`.chip-input-clear`, "Clear the filter") empties it: the text and your chips go, a page's locked chips stay, and the cursor stays in the field.

Typing a `#word` (or `-#word`) suggests tags of the tasks the other tag words leave visible (free text is ignored for this).
Embed `tag=`/`?tag=` become a query via `TasksCore.tagParamToQuery`, and `/tasks?from=me` arrives as that word.
New tasks get the filter's single tags.

#### A click on a tag

A click on a tag of a card adds it to that list's filter as a chip (`filterByTag` in `js/taskchips.js`), beside the words there, and chooses no task; the field stays closed, and the filter's line says it.
A tag the filter requires already changes nothing; one it leaves out (`-#a`, `-#a|b`) is taken out of that word first; beside a choice (`#a|b`) the tag comes as a word of its own, which narrows the choice to it (`TasksCore.requireTag`).
A tag with a pipe of its own is written `\|` there, by the field's completion and by a tag's rename in an embed's or a link's `tag=`; the server reads both the same (`tasksyntax.FilterParts`).
By touch it is as with the card's list: the first tap selects the card, a tap on a tag of the selected card filters.
Shift+click and Ctrl+click select cards there as elsewhere on the card, and a card is dragged by its tags too; a press that moves more than 4px before it is let go (selecting text) does nothing, while a click by script, as assistive technology makes, always counts.
A tag is underlined only under the pointer (its tooltip "Filter by #a") and is no stop of the Tab key: the keyboard's way is `#`, which opens the field and suggests the tags.
Who only reads a list filters it so too; where a list has no filter (Updates with few cards) its tags are plain words.

#### Tag chips

In the filter field and the edit modal's Tags field a completed tag becomes a chip in front of the typed text (`chipField` in `js/taskchips.js`; `.chip-input` box wrapping the input, `.tag-chip`).
A chip can't be edited, only removed: Backspace at the start of the field removes the last one, its × any.
Filter chips are whole filter words (`#a`, `-#b`, `#a|b`); the query is the chips plus the text (`filterQuery()`), and `?tag=`/`[[tasks: tag=…]]` arrive as chips.

In the Tags field (and the bulk tag dialog's) a completion, a comma or a space (typed or pasted: `#a #b, c` gives three tags; `chipsOnSeparators`) makes a chip, with no separator left behind, so several tags go in at once;
tags are one word each, so a space ends one rather than becoming a `-` (other tag inputs still turn spaces into `-`).
In the Tags field Enter with no suggestion open makes the typed tag a chip instead of saving (Enter on an empty field saves); Save takes the chips plus a half-typed tag (`editTags()`).
Leaving the field (Tab, a tap elsewhere) makes the typed tag a chip too (its `change` event).
On a phone the keyboard's action key is an Enter there (`enterkeyhint="enter"`), as on a desktop:
Chrome on Android makes it Next in a form, which moves to the next field without a key event, so a typed tag stayed text.
The list hangs under the whole box.

#### Tag completion

Tag completion (`attachTagAc`: filter, Tags field, title `#tag` shorthand, bulk tag dialog `t`/`T`) ranks by `TasksCore.rankTags` (exact, prefix, substring, in-order letters; then usage count, then A–Z).
A tag there already is offered only when typed whole: it comes first and adds nothing, so no longer one is taken in its place (with `T`, one turned off already stays off); in the filter such a word offers nothing, so Esc closes the field.
The best match is pre-highlighted so Tab/Enter completes it, ↑/↓ pick another; Esc closes only the list, and Shift+Tab goes back a field without completing.
In the Tags field and the bulk tag dialog a tag may be typed with or without its `#` (`tagWordOf`): `#wo` and `wo` suggest the same tags, a lone `#` lists the most used, and the chip is the tag without it.
Keys are handled in the capture phase.
The list is every completion's (`completionListbox`, Wikilink autocomplete in `docs/spec/editor.md`), under the field and as wide as it.

### The edit dialog

It is where a new task is made, and where a task opens that has no details beside the list (The details beside the list): in a narrower window, on Updates and in an embed.
A double-click anywhere on a card opens it (title and description too; only its controls, the checkbox, buttons, links and date chips, keep their own), as do Enter on desktop and Edit… in the menu.
On touch the first tap selects the card (also showing a cut-off title whole, see One line per task) and a tap on the selected card opens it (`pressedSelected`, noted at `pointerdown`, since touch's compat mousedown selects before the click;
pointer type of the last `pointerdown`;
a double tap's `dblclick` is ignored, so it is just those two taps).
It is centred with `inset: 0; margin: auto` and **no transform** (a transform would clip `position: fixed` popups like the date picker), scrollable, with a sticky action bar; at ≤640px full screen.

The fields are Title, Description, Tags, then one line of small boxes that wraps (`.task-props`), each with its name inside, in grey before its value (`.task-prop`, a `<label>`, so a click anywhere in it reaches the field): List (while there are lists), Due, Start and Importance, which every task shows.

| Field | Shows | |
|-------|-------|---|
| Title | always | Quick-add's shorthand at its end, on a new task (Quick-add) |
| Description | always | Markdown, with Edit and Preview (Description) |
| Tags | always | Chips (Tag chips) |
| Assignee | where someone else can be assigned (`canAssign`: a team and an assignable other, not only viewers); on a shared task who has it, empty reading "No one"; on a private task your name, with no × | A field of its own after Tags (Assigning tasks in `docs/spec/users.md`). On a private task another name asks for a shared list (A private task is yours, there) |
| List | while the wiki has a list you see | One choice (The List field) |
| Due, Start | always | (Dates) |
| Importance | always | High, Normal, Low (Importance) |
| Days before due | only when asked for ("+ Days before due"), never on opening; not offered without a due date | Another way to set Start, which shows the result (Dates) |
| Keep after done | when set as the dialog opens, or asked for ("+ Keep after done", which ticks it) | Keep tasks |
| Repeat | when set as the dialog opens, or asked for ("+ Repeat"); not offered for a keep task | Last, on a line of its own (`.task-prop-group`), so the two fields a chosen repeat adds come beside it and Repeat stays where it was clicked. Without a date it shows, but off, and the line under the boxes says why ("To repeat, a task needs a due or start date.", `#task-edit-rec-note`) |
| Every … ("Every 2 weeks"), From done | only once a repeat is chosen | (Repeating tasks) |

Under the boxes a quiet line offers the ones not shown (`.task-add-fields`: "+ Repeat", "+ Days before due", "+ Keep after done"): a click shows the field and goes to it (`showField`), and ticks Keep, since asking for the box is asking for that.
A field stays for as long as the dialog is open, also emptied again; a line with nothing left to offer is gone.
Under the dates a hint says when the start is after the deadline (A start after the deadline).
Saving a task into another list removes it from a view of its old list, with a notice that says where it went (When a task leaves the view).

The dialog's last parts are History (History) and Comments (Writing a comment), after every field.

### The details beside the list

On the Tasks page a selected task's details stand beside the list, where there is room for both: from 60rem beside the sidebar (960px at the usual text size, about 1260px of window; a larger text needs more) (`.task-panel` in `tasks_page.html`, `js/taskpanel.js`).
The list is at most 48rem wide (768px), the panel 26.25 to 37.5rem (420 to 600px); it stays in sight and scrolls on its own.
The width is said once, in CSS (a container query on `main`, Tasks beside their details in `style.css`); the script asks only whether the panel is displayed.
Under it, on Updates and in an embed there is no panel, only the dialog.

The panel has the dialog's fields, comments and keys, and a task is edited in it.
A double-click, Enter, Edit…, Tell… and 💬 lead into it (`showInPanel`): to the title, or the comment field for the last two; a second tap opens nothing over the page and brings up no keyboard.
New opens the dialog at every width, and so does a task whose row isn't drawn.
A description opens drawn, as its card has it, since a task is read more often than changed; **Edit**, F2 or a click into it goes to the field (Edit and Preview).
Who only reads the task can type, tick, upload and save nothing there (A task you only read).

It looks like a sheet to read: the title at 24px (on a touch screen too, whose fields and ⋯ are as high as a finger needs), a line for each field with its name before it (List, Start, Due, Importance, the others shown, Tags, Assignee), then the description and the comments.
A field's frame shows under the pointer and with the focus, always on a touch screen and in high contrast; the description being written and the comment field keep theirs.
Tab goes from ⋯ to the title and then in this order (CSS `reading-flow`; a browser without it keeps the dialog's), and what it reaches is scrolled clear of the foot, however high that is, also in a narrow window, where the page scrolls and not the panel (`measureFoot` in `js/taskpanel.js`).
**⋯** beside the title is the menu of this task alone, also when several are selected (a row's ⋯ is then the selection's), and leaves what is typed alone; it is off while the task has left the list.

| Selected | The panel |
|---|---|
| One task | its details; a change from outside comes into them (A task changed while the panel shows it) |
| Several, or some in selection mode | "3 tasks selected" |
| None, or the one shown went (closed, moved, filtered) | "Select a task to see it here." |
| While the dialog is open | "The details are back here once the dialog closes." |

It follows the selection (`follow`) after every drawing of the list and change of the selection; under a press or a drag it waits, and follows where that is cleared.
A task counts as seen once it stood there for a second in a tab that is looked at, so `j` through ten tasks has seen none of them.
Choosing a task leaves the keys the list's; with the focus in the panel (Enter, a click anywhere in it) they are the panel's, and Esc gives them back, what is typed staying.
They never fall from the panel to the page, where the next Space would complete a task: when what had the focus in it goes (another task shown, the foot's button, a field drawn as words, a comment deleted), the panel itself has it (`holdKeys`) and does nothing with the keys until Esc.

The app has one form, which stands in the dialog or in the panel: two hosts of `js/taskedit.js`, whose head says what one gives.
Each opening moves the form (`openIn`) and is told from the one before by identity.
The dialog keeps the form until its save is answered (Two people on one task).

#### Saving in the panel

Nothing is saved by itself: **Save** and **Discard** stand at the panel's foot once something differs from the task (a half-typed tag or name, a comment being written and a file still uploading count), and go when it is typed back; before that there is only **Won't do**.
Ctrl+S, Ctrl+Enter and Enter in the title save too; a comment's Add and Follow save at once, as in the dialog.

What isn't saved keeps the panel on its task (`unsaved` in `js/taskedit.js`), whatever becomes of the selection: another row, several, none, a filter, a tab, a refresh, a task that left the list.
There is one door (`openIn`), and it opens the form on nothing else meanwhile; who chooses another row, or New, is asked (Choosing another task with unsaved text).
Saved or discarded, the panel follows the selection again.

- **While a save is out** the foot says "Saving…" ("Waiting for a file…" while one uploads, when a second Save goes on without it) and Discard is off. The fields can be typed in: what is typed meanwhile is still to be saved, and stays. A row or New chosen meanwhile waits for the end (the opening's `next`), and the foot says so: "Saving, then “Paint the shed”…"; a later one takes its place.
- **A save that isn't taken whole** (no title, a name that is no one, a comment or the task refused, no answer) leaves everything as it was typed, and forgets what waited.
- **A comment typed on while it is saved** goes on as an edit of that comment. Save pressed meanwhile waits for the comment, then saves the rest.
- **A box ticked in the description** counts as unsaved at once; where it is in the text is asked of the server, and Save waits for the answer. Without one the box goes back and a notice says "The box wasn’t changed. Try again."
- **A save without an answer** (the network gone, a page that isn't the task, an error of the server's) may have arrived all the same: the next Save loads the list first, and what is there of it counts as saved. Without a list either: "Not saved: no answer from Zonewiki". Until then it counts as not saved, also typed back to what was there.
- **A comment's Cancel** drops it, also while its Add waits for a file, and a file still uploading into it is linked nowhere ("“one.txt” wasn’t attached: you cancelled the comment.").
- **Discard** opens the task as it is: the fields, the comment, also one whose Add waits for a file, and the uploads are dropped ("“one.txt” wasn’t attached: you discarded the changes.").
- **In a window made narrow** a panel with something not saved stays, above the list, until it is saved or discarded, and as long as the focus is in one of its fields; it is never printed.
- **Leaving the page** asks first, in the browser's words, also while a refused save's text waits for its task (`beforeunload`). Sign out asks in its own words (What the browser keeps of a user's text in `security.md`).

#### Choosing another task with unsaved text

"“Order screws” has changes that aren’t saved." **Save**, **Discard**, **Stay**: a dialog over the page (`#task-leave-modal`, `askToLeave` in `js/taskpanel.js`), each time.
There is one way to another task, `leaveFor` in `js/taskedit.js` (`chooseTask` in `js/taskselect.js` where it is to be selected): at once with nothing unsaved, at the end of a save under way, else by the question.

| Asks | Asks nothing, and the panel stays on its text |
|---|---|
| a click or tap on another row, a right-click, its description or comment sign, a double-click, Edit…, Tell…; `j`/`k`, `↑`/`↓`; a task from a section's count | several selected, selection mode, `Ctrl+A`, `Esc`, the filter, a tab, Closed, folding, Won't do or a tick on a row, a drag |
| New (also `n`, `c t`) | choosing the panel's own task, which also forgets what waited for a save |

- **Stay** (`Esc` too): nothing has happened, and the focus is where it was: a mouse press on a row, or on its ⋯ and then Edit…, had taken the caret from the panel's field, which gets it back (not by touch, where the keyboard would come up).
- **Discard** is the foot's, then the panel goes to the task chosen.
- **Save** is the foot's in all: the question closes, the act waits, and what a Save says or asks shows as it does there. An end that keeps the text (no title, a refusal, no answer, a change from outside still to be answered) forgets the act; what was typed on meanwhile is asked about. With nothing unsaved any more (the same change came from outside), it goes to the task chosen at once.
- A task only read by now offers Discard and Stay.

With a mouse the click asks, not the press, which may become a drag.
The focus starts on Stay; for 400 ms presses and keys answer nothing, and a key held down never does, so neither a double-click nor what was being typed does; the second click of a double-click on an answer does nothing to the row under it.
What waits for a save is dropped at its end if you did something else since: selected other tasks, typed in a field outside the panel, opened a dialog or a menu (`movedOn`).
A row gone by the time its act runs (filtered, closed, moved) is left alone.

#### A task changed while the panel shows it

By someone else, in another tab, or by your own key or tick on its row: after each drawing of the list the panel merges the task with what is typed (`mergeOpening` in `js/taskmerge.js`; `TasksCore.mergeOpened` decides field by field, Repeat and Keep after done being one).

| The field | What happens |
|---|---|
| Not changed outside | nothing |
| Nobody typed in it here | it takes the new value; the focus, the caret, the scrolling and an open History stay |
| The same was typed here, or a save from here without an answer had sent it | it counts as saved; what was typed on stays |
| Something else is typed here | the panel's foot asks |

The foot says "The description was changed outside this panel." with that text, **Take it** and **Keep mine**, above Save, a line for each such field.
Take it puts the text shown into the field; Keep mine lets Save write over it, and over it alone: changed once more, it is asked about again.
Save sends nothing while a line is open, and says so.
The server refuses a title or description changed since the list was last loaded (Two people on one task): the list is loaded, and the foot asks; where nothing is left to ask, the save goes out once more.
Any other field changed by someone in that time is overwritten, as with the dialog.

A comment being edited is asked about the same way ("The comment was changed outside this panel."): the panel loads the task before it sends the edit, once more where the server refuses it as changed since (Who may change a comment), and sends none it couldn't compare ("Comment not saved: this task is no longer in this list. Copy what you typed.").
Deleted elsewhere meanwhile, a changed one is added as a new comment.
A closed task (one just ticked keeps its row) isn't in the list's answer: it is asked for by its id among the closed ones (`loadFor` in `js/taskdata.js`).
Take it on a text a file is still uploading into ends the upload ("“one.txt” wasn’t attached: you took the other text.").
The comments and History are drawn again only where they changed, and not while a comment is edited in its place; a comment being written keeps its field, focus and caret.

Nothing is merged while a save is under way (its answer is, at its end) or an input method is composing.

| What was typed stays, and | The foot says |
|---|---|
| the task left the list (closed, moved): Save still tries | "This task is no longer in this list. What you typed isn’t saved yet." |
| it left and its text was changed too | "This task was changed and is no longer in this list. Copy what you typed." |
| it can only be read by now: the fields take nothing more, there is only Discard | "You can only read this task now. What you typed isn’t saved: copy what you need." |

While Closed is loaded again, or can't be, it keeps the tasks it shows, so the selection and the panel stay.

#### The List field

The List field (`#task-edit-list`, `fillLists` in `js/tasklistfield.js`) is one choice.
It shows once the wiki has a list you see; a first list is made with New list… on the Tasks page or Move to list….
Its choices are the lists you see, each with its space (A list's address: the main space's first, then the others by space and name) and, but for the main space's, who sees it ("Journal / todo: only you", "Recipes / todo: its members see it": a menu holds text alone, and a title may begin with a lock), first **Inbox** (with 🔒, where it is off for a shared task), and last **New list…**.
A task in a list the page doesn't know yet (Sections by list) has that list too, after the Inbox, named as the task names it (with its space); Save leaves its list alone unless the field changed.

**New list…** asks for a name in a small dialog over this one (`.list-new-modal`, `openNewList`; **For**, as on the Tasks page: Making a list, your own space off for a shared task, which stays shared) and makes the list at once (`POST /api/tasks/lists`, pinned as one made in the dialog that moves tasks: The move dialog); the field then names it, and the task goes into it with Save.
A name that won't do is said in that dialog; Cancel or Esc leaves the field as it was.
The list is made by the server's answer, so a dialog closed before it comes (Esc on the small one, or Cancel on the task's and another opened meanwhile) still gets it made, and offered from then on, but no List field takes it: the task stays where its field said, and a notice says "The list “shop” was made; no task was put in it." (`opening` in `js/taskedit.js`).

A new task starts in the list of the view it was made in, else in the Inbox (Where a new task goes); choosing another moves the task.

A task is as private as its list (Private lists): for a shared task your private lists are off.
Under the fields a line says who will see the task when that changes or is private (`syncListNote`): "Private: only you see this task." for a task in a private list or your Inbox (a new task says who sees it under its title instead), "Who is in the main space will see and change this task. It can’t be made private again." for a private task about to leave for a list of the main space ("The members of the space hiring …" for a made space's) (Save then asks the server's question first), and the lines of a task leaving a group's list (Moving a task or a list to another space).
A shared list for a task of yours also puts your name in Assignee, once (`sharedByEdit`): it stays in your My tasks unless you take the name off.

#### Tab order in the dialog

Tab goes from field to field: Title, Description, the comment field while it is shown (and its Add once something is written), Tags, Assignee when it is shown, List, Due, Start, Importance, the fields shown of Days before due, Keep and the repeat fields, the buttons of the line that offers the others, then Save, Cancel, Won't do.
What isn't a field of the task is no stop (`tabindex="-1"`) and has its own key or the mouse: Edit | Preview (F2), the formatting bar (Ctrl+B/I/K), Write a comment… (Alt+C) and the comment field's Cancel (Esc), a comment's ✎ and × and the links and boxes in comments, History.

#### Several tasks at once

The dialog of a new task can take several titles (`openEditModal` with `titles`: the editor's Make task on several lines, Task references in `docs/spec/rendering.md`): it lists them ("One task per line; the fields below apply to all of them.", `#task-edit-batch`), and Save makes one task per title with the fields shared.
Each title's shorthand is shown as Save will read it, again whenever the List field changes (`drawBatch` in `js/taskquick.js`): in a private list you chose, an `@name` is text.
A line for someone else (its `@name`, else the Assignee field's name; yourself counts as no one) on a private list needs a shared list, as one task does (`batchNeeds`): the line says "· needs a shared list", List is marked with the private lists off, and Save stops at List ("A task for someone else needs a shared list") before the dialog closes, so nothing is sent and what was entered stays.
Once no task needs a shared list any more (the name taken off, a shared list chosen), List's word goes with the mark (`askForList`), for one task too; Save checks again either way.
Save reads whom a line's `@name` may name once, before the first task is sent (`saveBatch`): the tasks are made one after another after the dialog closed, and a dialog opened meanwhile (the next Make task, another List) doesn't change how the rest are read.

### Quick-add

A new task's title takes trailing shorthand (`TasksCore.parseQuickAdd`), like `Call Bob tomorrow #work due:fri`:

| Word | Sets |
|------|------|
| `today`, `tomorrow`/`tmrw`, a weekday (the next one, never today), `+3`/`+3d`/`+2w`, `YYYY-MM-DD` | Start |
| `due:` + the same | Due |
| `#tag` starting with a letter | A tag, always, whatever lists there are: a list is named with its space by a slash, never by `#` (A list's address), and a new task's list is chosen in the List field; the completion offers the tags in use |
| `@name` of a user who can be assigned, or `@me` | With someone to assign to (the Assignee field), the assignee (anything else stays in the title) |
| `!` (or `!high`), `!low`, as words of their own ("Call Bob !", not "Call Bob!") | Importance |

Only trailing words count, and shorthand that would empty the title is ignored.
`#task-edit-quick` previews the result.

The fields follow the title (`followTitle` in `js/taskquick.js`): Start, Due, Importance and Assignee show what the title's words say as they are typed, and what they showed before once the word is gone, so the dialog never says two things.
A field changed by hand takes its word out of the title (`byHand`, `TasksCore.dropQuickWord`) and keeps what the hand gave it: with "Call Bob tomorrow" typed, picking Friday in Start leaves "Call Bob".
Tags stay words of the title until Save (the line under it names them): the Tags field holds the ones you put there.

### The date picker

The date picker (`openDatePicker`) has a row of shortcuts above the month,
counted from today,
not from the current value: **Today**,
**Tmrw**,
**+2d**,
**Mon** (next Monday),
**+1w** (`QUICK`, `.dp-quick-btn`; short labels so all five fit one row, the accessible name says it in full and the tooltip with the date, e.g. "Next Monday: Mon, Oct 5", in the `locale` setting (Locale); below the month only Clear; the current value marked, ones before the picker's `min` disabled).
They commit like a picked day, so the card's 📅 asks about the deadline as usual.
The month's title, weekday heads and first weekday follow the `locale` setting (Monday without one).
It is positioned after every `draw()` (below the anchor, else above, else inside the window; never past a screen edge).
A press outside only closes it: `pointerdown` in the capture phase, then `swallowNextClick` eats that press's mouse/click events, so a tap can't also hit what's underneath.

### A task's link

**Copy link** in a task's ⋯ menu puts the task's full URL in the clipboard (`TaskHref`, as `TaskLinkNamed` builds it: `/tasks?task=<id>&view=open`, `view=closed` (with `&year=` from an earlier year's archive) for a done task, `&list=` for a task in a list, `&list=inbox` for one of your own Inbox; the bare id, which tells nothing of a space, or the task's name where the link's own list, or All tasks for a link without one, has two of the id; never the name of a private task, nor of one in a list the page doesn't know).
A copy of the id in another space isn't in the link's list, nor in the Inbox, so the link opens the one it was copied from; to anyone else `list=inbox` is their own Inbox.
Paste it anywhere: chat, mail, a page.
`?task=<id>` selects, scrolls to and flashes (`.task-flash`) that task; a missing task, or one the tab doesn't show, gets a notice and nothing is selected.
A `<id>@<space>` that isn't in that space (moved since) opens the task of the id the reader sees elsewhere, with the notice "The task of this link was moved, or this is another copy of it."
A newly created task is flashed the same way when the view shows it.

### A task you only read

A task of a list the user sees and doesn't write (a space they read alone, `CanWriteList`; marked `reads` in the page's lists, `listChoice`, so the browser knows it task by task, in My tasks and All tasks too: `writesTask` in `js/tasklistrules.js`) is offered to read, as the server would refuse every change anyway:
its card has its box greyed and unticked by a click or Space, and its dates and Skip open nothing (`.task-reads`); it isn't dragged or swiped;
its ⋯ menu has **Open…** and **Copy link** alone (no single-task Follow);
its dialog shows it as it is, the description rendered, with nothing to change, save, follow or comment on, and **Close** (`setReads` in `js/taskfields.js`; a file or URL pasted or dropped on its fields is not uploaded and asks for no name);
the keys that change a task (Space, Del, `f`, `F`, `0`–`7`, `i`, `t`, `m`, `a`, the reordering ones) do nothing while one such task is selected, and the selection bar's actions are off (`selectionWrites`).
A view of one such list, on the Tasks page or embedded in a page, has no **New** (and `n` opens nothing: `data-reads`), and its "N unassigned" doesn't offer to take one.
Following and pinning the list stay.

### Two people on one task

The dialog remembers the task as it opened and **Save sends only the fields changed in it** (`changedFields`, `opened` in `js/taskedit.js`; the repeat's three together, a private task's assignee with the list that shares it), so a deadline, a tag or an assignee someone else set meanwhile is not written back as it was.
Nothing changed, nothing is sent.
Of the tags Save sends what was put on and taken off in the dialog (`add_tags`, `remove_tags`; `TasksCore.tagsChange`), never the list, so a tag someone else added meanwhile stays and one they took off stays off;
one spelled anew (`Work` for `work`) is in both, which spells it so in its place, and doesn't bring it back where someone took it off meanwhile;
a new order of the tags there is no change: a tag keeps its place, one added comes last.
The undo of a save takes back that save's own tags the same way (An undo takes back its own change only).
Fields merge that way; a text can't.
A changed title or description goes with what it started from (`was: {title, description}`; `TextUnchanged` in `go/internal/tasklogic/tasks.go`), and when the task's text is another one by now the write is refused whole (409, "Someone changed this task's description while you were editing it. …"): the dialog stays with what was typed still in it, to copy (beside the list the panel asks: A task changed while the panel shows it).
Both are compared as the dialog's fields give them, line ends as `\n`, no blanks around the text and no line break in a title: a text the API or a file edited by hand keeps otherwise counts as unchanged. Any other difference is a change, blanks and empty lines within the text too.
**The dialog stays open until Save is answered, and closes only when it was taken** (`saving` in `js/taskdialog.js`). Until then its fields take nothing (`inert`) and stay where they are; after half a second it says "Saving…"; a second Save sends nothing, and no other task's form opens.
Cancel and Esc ask then ("Zonewiki hasn’t answered yet: this may still be saved. …"), and leaving the page does. Closed all the same, the answer is a notice ("Saved: “First”", "“First” wasn’t saved: …") and touches no other dialog.
Refused, or without an answer, the fields are free again with all that was typed and the focus where it was, and the reason stands above Save until the next answer (`notTaken` in `js/taskedit.js`; in the details beside the list too); leaving the page asks.
Where the server says that there is no such task (its own 404, by the words "Not Found") the reason is "Not saved: the task is not there any more, or not yours to change. It may be in another list now. Copy what you typed."
After a save of an existing task without an answer the next Save loads the list first, and what arrived of it counts as saved, as beside the list; but not where it moved the task to another space, whose new name that answer would have told: the next Save says the reason above.
A new task keeps the id it was sent with, and the editor's Make task still waits for it, to write its reference; made though its answer was lost, it is found at the next Save, and each field that differs from any it was sent with is saved to it, the repeat's three together, and with a list whose it is, no one's too (`typedSince` in `js/taskdata.js`).
Cancel or Esc after such an answer deletes it, if it was made, also where it was changed elsewhere meanwhile, and a notice says so where that fails ("Not deleted, so maybe still in your tasks: “Paint the door”"; `giveUp`). One closed while its Save is out may be saved, as the question said, and is never deleted, nor is one whose Save was taken.
A comment refused, or without an answer, once its dialog was closed (it may wait for a file) is kept in the page's memory (`kept` in `js/taskedit.js`, lost on a reload), a notice says "Your comment on “First” wasn’t saved: it comes back when you open the task again.", and the task's next opening shows it in its field ("Your comment on “First” is back: it wasn’t saved yet."), an edit as one of its comment; not where it arrived though its answer was lost, told by one more comment of the user's with that text than before it was sent.
Of a task moved here to another list meanwhile the notice adds where it is ("The task is in team now."). Of several each comes back at an opening of its own, the oldest first.
While one is kept, leaving the page asks.
It belongs to the task's name with its space, and never comes back in another copy of the id.
Where the server says that there is no such task (at a proxy's 404, or a file it can't read, a 503, the comment waits, as it does where only the name from before a move made here is gone), where the user deletes it on the page, or opens it and may only read it by now, the notice says "Your comment on “First” wasn’t saved: the task is not there any more, or not yours to change." It stays until its × is pressed, and has **Copy what you typed** (`textsLost`). Then the comment is forgotten, and leaving doesn't ask about it.
`PUT /api/tasks/<id>` takes `was` from any client; without it a write is as it always was.

### Notices and undo

Rejected writes show the server's error as a toast (`showNotice`).
A task's write that gets no answer (the network gone, the server down; to the form's Save none within 20 seconds), or a 200 that isn't the task (a proxy's page), says "Not saved: no answer from Zonewiki" and counts as refused, as does an error of the server's without words of its own (`createTask`, `updateTask` in `js/taskdata.js`).
One after the session ended, or under another user's (Whom a page was opened for in `docs/spec/security.md`), says that the page's user is no longer signed in and counts as refused too, as does one sent to the sign-in page ("Not saved: this needs signing in. …"): the dialog keeps what was typed, and Save after signing in writes it.
A toast shown while a modal dialog is open goes into the dialog (`placeToast`), since in `<body>` it would sit under the dialog's top layer and its Undo couldn't be clicked; when the dialog closes the toast moves back to `<body>`.

**One undo at a time** (`showUndo`): only the latest action's undo is live,
from its toast's Undo or Ctrl+Z.
An action arms its undo when the server has answered that it is saved, so one refused says why and nothing else (`withUndo`, for an action that is one write), and drops the previous undo as it starts saving (`dismissUndo`),
so a quick Ctrl+Z in between does nothing instead of undoing the action before.
An undo that is refused, or gets no answer, says why and is offered again, unless another action's is by then (`triggerUndo`); a chip's, and Undo on Updates, likewise.
An undo leaves no trace in the task's history (History).

### The task's ⋯ menu

Every card has a ⋯ button (`.task-menu-btn`, always shown, three dots drawn as an SVG (`ICONS.more`) so they sit on the line's centre in any font).
**Right-click** on a card opens the menu too (`openTaskMenu(id, anchor, {x, y})` at the pointer, selecting the card; a link in the card keeps the browser's menu), and from the keyboard the menu key or **Shift+F10** on the selected card.
A popover on desktop (tasks shortcuts suspended while open), a bottom sheet at ≤640px.

Its rows are in groups with a line between them, the same groups in the same order on every task, so a row is found by its place and not by reading down the menu:

| Group | Item | On | Does |
|-------|------|----|------|
| The task | Edit… | every task | The edit dialog |
| Its time | Start: Today, Tomorrow, Pick… | an open task | The start date (A start after the deadline) |
| | Start: Unplan | an open task with a start date | Clears it |
| | Due date… | an open task | The date picker the card's ⏰ opens, for the deadline |
| | Skip this occurrence | an open recurring task | Won't do and Skip |
| Where it is, and whose | Importance… | an open task | High, Normal, Low in the menu's place, the task's own ticked (Importance) |
| | Move to list… | an open task | The move dialog |
| | Assign… | an open task, where the dialog has its Assignee field (a team with someone else to give it to; so the `a` key) | Assigning tasks in `docs/spec/users.md`; a private task is yours, and for someone else asks for a shared list |
| | Follow / Unfollow | with someone else in the wiki, a shared task | Following a task |
| What ends it | Won't do | an open task | Won't do and Skip |
| | Reopen | a closed task | Opens it again |
| | Delete for good… | a closed task you may delete | Deleting a task for good |
| Its link | Tell… | with someone else in the wiki, a shared task, not a viewer | The task's dialog, its comment field open with `@` typed: who the comment names is told (Mentions) |
| | Copy link | every task | A task's link |

**Start** is one row: the word, then its dates as small buttons side by side (named Start today, Start tomorrow, Pick start date… and Unplan for a screen reader and in their tooltips).
**Due date…** is one row and no such row of buttons: a deadline is set far less often than a start, and a card without one shows its ⏰ only under the pointer, so the menu is where it is always found.
A group none of whose items is there has no line either (a closed task's menu has nothing of its time).

Where there is a keyboard (a mouse's pointer, hover), a row whose action has a key shows it at its right, dimmed: Enter, **i**, **m**, **a**, Del; the start buttons name theirs in the tooltip (**f**, **F**, **0**).
**↑**/**↓** go from line to line, the Start row being one line entered at Today, **←**/**→** along that row, **Enter** picks, **Esc** closes.

How it is built: `openTaskMenu` in `js/taskmenu.js` gives `showMenu` its groups (`grouped` drops what isn't there and puts a `'-'` between the rest); a row of buttons is `{ row, items }`, a key the fourth of an item (`data-key`, drawn by CSS with an empty alternative text, so it is no part of the button's name); its title and labels are text, a task's title too (`html`, HTML in the browser is escaped by default in `docs/spec/security.md`).
The menu has no entry for selecting several tasks: that is Shift+click and Ctrl/Cmd+click with a mouse and a long press on a phone (Selecting several tasks).

On a card in a selection of several the menu offers the selection's actions instead (The selection bar), grouped the same way: Tag…, Move to list…, Assign…; Start today, Unplan; Done (or Reopen), Won't do.

### Completing a task

The checkbox completes the task at once, and so does **Space** for the selected task and Space or **Done** for several.
A recurring task makes its next occurrence (Repeating tasks), a keep task goes back to the pool (Keep tasks).

**A ticked task stays where it was**, ticked and struck through, so the list doesn't move under the next tick and what was done shows.
Unticking it (its box, Space) takes the tick back: the task is open again as it was, with no trace in its history, a keep task with its dates, and a repeating task's next occurrence goes.
Several completed at once also have their toast's Undo.

The ticked tasks leave together, and are under Closed from then on:

- when the view shows something else: another tab, grouping, sort or filter (typing in the filter counts), and when the page is loaded again;
- ten minutes after the last tick or untick, once nothing is in the user's hands (a mouse button held down on the list, a drag, a menu, a dialog).

While it stays, a ticked task is no task to do: a section's count, the Today limit and a header's due, overdue and carried-over lists leave it out, it isn't dragged, swiped or moved in the order, and its ⋯ menu is a closed task's (Reopen).
A repeating task's next occurrence shows beside it where the view holds it.
Updates keeps a closed task's card anyway, so a task ticked there is its closed card at once.
Won't do and Skip close at once, with their undo toast (Won't do and Skip).

**How it works.**
`tickTask` (`js/taskdata.js`) saves the completion (`PUT`) and keeps the task as it was before in `st.ticked` (id → task); `completeMany` does the same around its `batch-complete`, and holds the closed tasks it answered (`holdClosed`).
The views draw `shownTasks()`, the tasks held with a ticked one as it was, so it keeps its section, its place in the order and its filter match; everything that acts on a task reads the task as the server has it (`st.tasks`).
`untickTask` reopens it (`completed: false`, a keep task's fields alone, with what the tick changed: `undoOfClosing`), but not where it was closed again since: its card then stays ticked (The undo of a closing takes back that closing only).
`render()` drops the ticked tasks when what the view shows is another thing (`tickedHere`), the timer when its ten minutes are over (`letTickedGo`, which waits while `app.busy()`).
A reload of the list (another embed's write, the tab shown again) keeps them and the closed tasks held for them, but one that is open again on the server (reopened somewhere else).

### Checklists and subtasks

A checklist item in the description (`- [ ] item`, as on a page) is a real checkbox in the card's description.
Ticking it works as on a page: `POST /api/tasks/<id>/toggle-check` with `{ key, on }` makes the box ticked or not, as `on` says (one that is so already writes nothing; `render.ToggleNthCheckbox`, numbered as `renderNotes` renders them, from the same parse: Checkbox index mapping in `docs/spec/editor.md`; a description has no frontmatter, so a leading `---` block is text and its boxes count) and records when,
`<!--d:YYYY-MM-DDTHH:MM:SS by:<name>-->`,
shown as a date chip that names who ticked unless it was the reader (Task list checkboxes in `docs/spec/editor.md`);
unticking takes the date out.
The card carries a key per box (`data-task-keys` on `.task-desc`, kept with the notes' HTML in `js/tasktexts.js`), and a tick sends its box's,
so notes changed elsewhere since the card was drawn have the item it showed ticked, or none (A page changed since the view loaded in `docs/spec/editor.md`; `render.TaskOfView`):
then nothing is written (409), a notice says "The task's notes changed, so nothing was ticked. Look at them again, then tick.", and the tasks are read anew, so the card shows the notes as they are; an Undo refused so isn't offered again.
An undo toast follows ("Checked “…” · Undo") once it is saved; the requests are chained (`saveNoteCheck`), so an undo never overtakes the tick it reverts.
Each tick is a change of the description like any other (a commit).
The task's own checkbox is `.task-checkbox input`, and a page's own checklist next to a task list is the page's (`js/page.js` leaves the task app's boxes alone), so they never mix.

The checklist items in a task's description are its subtasks (`subtaskCounts` in `js/taskutil.js`, counted as the description renders them: not in code).
A card's signs are line icons (`js/icons.js`), written here ⏰ due (its clock is filled once overdue on a page's task chip, not in a row), 📅 start, ↻ repeats, ⟲ keep, ⏭ skip, 📝 description, 💬 comments, ☑ subtasks, ⚠ over the limit, 🔒 private and 👥 shared; each has its name for a screen reader ("Due", "Overdue", "Private") or its button's.
A card with subtasks says how many are done, "☑ 1/3" (`.task-subtasks`, in the text's colour once all are, `.task-subtasks-done`), where a card with another description has 📝: the line hides the description, and a click on it opens them as 📝 does.
Completing a task with a subtask still open asks first ("“Plan trip” has 2 open subtasks.", **Complete anyway** or Cancel; `confirmOpenSubtasks`, `#task-subtasks-modal`): from the task's checkbox and Space (`tickTask`), and once for several selected tasks (Space, the selection bar's Done; `mayComplete`), where Cancel keeps the selection.
Won't do, a task chip's checkbox on a page and an assistant (MCP) don't ask.

### Won't do and Skip

A task is closed, not deleted.
A task that won't be done is closed undone with **Won't do**: it goes to Closed with "✗ won't do", spawns no next occurrence, and can be reopened from there.
Won't do is in the ⋯ menu, in the edit modal (the button at the right of Save and Cancel, an open task's only; what was typed in the modal is dropped), on the **Delete** key and, for several selected tasks, in the selection bar and their menu (`wontDoMany`: one `batch-complete` with `wont_do`, one undo that reopens them; closed tasks in the selection stay as they are).
Cards have no ✗ button.

**Skip** (⏭, recurring only) archives as won't-do and spawns the next occurrence, the first after today (`spawnRecurring(…, skip)`): a daily task three days overdue comes back tomorrow, not as a card for today, so a skipped backlog leaves Today.
Completing catches up to today instead.
Both show an undo toast; reopening a skipped entry removes its spawn (while untouched, as for un-completing).
Reopening has an undo too, which closes the task the way it was closed (`closedAs` in `js/taskdata.js`): a done one is done, a won't do is won't do and makes no next occurrence, a skipped one is skipped, with the next occurrence the reopening took away made again.
Of several reopened at once the done ones go back in one `batch-complete`, each other one in a `PUT` of its own.
Closed another way by someone since, the task stays as they closed it, and a notice says so (not of a done one among several, which the batch passes over).

A closed task is reopened before it is closed another way: Won't do on a done one, Done on a won't do, Skip on either is refused, whole, with whatever else the write sends ("The task is already done: reopen it first"; `closedOtherwise` in `go/internal/tasks/tasks.go`), and the browser says so in a notice and reads the tasks (or the chip) anew, as the page still showed the task open.
The status it has already is no error and changes nothing (a second click on Skip, a tick on a page drawn before).

### Deleting a task for good

Who made a task, and its space's owners, can delete it for good: **Delete for good…** is in a closed task's ⋯ menu (`mayDelete` in `js/taskmenu.js`, its space's owners told by the list's `owns` in the page's lists, `listChoice`), for a task made by mistake, or shared by mistake.
It asks first, has no undo, and takes the task out of its file in a commit ("Delete task"); the wiki's git history keeps what it was, as it keeps a deleted page.

Who may (`MayDeleteTask` in `go/internal/tasks/tasks.go`; `DELETE /api/tasks/<id>` and `batch-delete` answer 403 "Only who made a task, or its space's owners, delete it" otherwise): who made the task (`created_by`), its space's owners (`OwnsTasksAt`: the main space's at first the admins, `admins:owns`; an admin not among a space's owners deletes none of its tasks, and one not in it sees none), its user for a private one, and any writer of its space for a task nobody is known to have made (no `created_by`: one made before the wiki was named, or written by hand; on a wiki used before it was named that is every older task of the main space, and no file is rewritten to give them a maker).
Others have seen a shared task, so anyone else closes it.
The same routes take back what was just made: the tasks the page editor created (their maker's), and an import's (the importer is their maker; an admin's import keeps the file's makers, so in a space the admin doesn't own its Undo is refused, and Undo on Changes too).
Of two owners' tasks of one id (files copied by hand, a pull, a backup put back) a deleted one can't be put back while the other is there: an import skips it, as any whose id is here, and the undo from Changes is refused as of a task changed since; it is in the history until the other is gone.
An assistant (MCP) deletes no task, but for one a change of its user's made, by undoing that change (`undo_changes`), which is itself undone as easily.

### Setting dates quickly

The ⏰ (due) and 📅 (start) chips on a card open a date picker.
**f** starts the selected tasks today,
**F** tomorrow.
**1**–**7** start them on that day of the Plan board (1 today, 2 tomorrow, … 7 six days ahead; **1** is **f**, **2** is **F**),
**0** unplans them,
on every tab and for several selected tasks at once (`startOn`: one batch with one undo; a task whose deadline the day passes asks "Move the deadline too?" on its own, after the others).
So planning works from the keyboard: walk Unplanned with j/k (Shift to take several) and press a day's number, however far the board puts it.

### Selecting several tasks

A click (mouse) selects one task (`selectedId`, `selectedIds`, `anchorId`);
**Shift+click** or **Shift+↑/↓** (j/k) selects the range from the anchor;
**Ctrl/Cmd+click** adds or drops one task (and becomes the anchor);
**Ctrl/Cmd+A** with a task selected takes every task shown (what the filter leaves; without a selection it stays the page's select all);
**Esc** clears it (an expanded task collapses first).
A re-render keeps the selected tasks still shown.
A write of several leaves out those no longer there (or seen), and the page says how many: "Not changed, as not there any more, or not yours to change: 1 of 3 tasks" (`answeredOf` in `js/taskutil.js`); of a completion or a reopening "as closed already, not there any more, or not yours to change" ("open already"), which the server doesn't tell apart. The toast counts the others, and its Undo is of them alone; with none left there is no toast.
On several selected tasks **Space** completes (or reopens) them all, **Delete** closes the open ones undone (won't do), **t**/**T** open the bulk tag dialog, and **Ctrl+Shift+↑/↓** moves them.
On a phone a long press starts selection mode (Touch).

### The selection bar

While several tasks are selected, or in selection mode, a bar is fixed at the bottom of the window (`#task-selbar`, `.tasks-selbar`, `syncSelBar`): "N selected" (in selection mode with none "Tap tasks to select"), then:

| Button | Does |
|--------|------|
| **All** | Selects every task shown (`selectAllVisible`; disabled when every task shown is selected) |
| **Tag…** | The bulk tag dialog (Tags on several tasks) |
| **List…** | The move dialog (Moving tasks between lists) |
| **Assign…** | With someone to assign to: who has them (Assigning tasks in `docs/spec/users.md`) |
| **Today** | Starts them today (`startToday`) |
| **Unplan** | Clears their start dates (`startOn(ids, null)`, as the **0** key); shown while an open selected task has a start date (`anyPlanned`) |
| **Done** | Completes them (`completeMany`, as Space); **Reopen** when every selected task is closed, which also hides Today and Won't do |
| **Won't do** | Closes them undone (`wontDoMany`, as the Delete key) |
| ✕ | Clears the selection |

**Today** is one `batch-update` for the open ones not starting today, one undo putting back each one's start date and history; today is never after a deadline still to come, and starting an overdue task today is the catch-up case, so no deadline question.
**Unplan** is one `batch-update` for the open ones that have one, one undo putting them back.
Toasts move up above the bar.
The **⋯ menu** of a card in the selection (its button, a right-click, which then keeps the selection, or Shift+F10) offers the same for all of them, titled "N tasks" (`runSelectionAction`).
With several task lists on a page only the active one's bar shows (`claimInstance`).
At ≤640px the bar spans the bottom edge in place of the phone tab bar (hidden while it shows): "N selected", All and ✕ on top, the actions as buttons sharing the width under them (on a second row when one doesn't hold them), ≥44px tall; the page end and toasts keep clear of it.

### Tags on several tasks

**t**, or **T** to remove, on the selected tasks (or Tag… in the selection bar) opens the bulk tag dialog (`openBulkTagModal`, `.bulk-tag-modal`).
It lists every tag the selection carries (`TasksCore.selectionTags`, case ignored, most common first),
each a three-state box (`role="checkbox"`, `aria-checked`): on every task ✓,
on some – ("2 of 3", left as it is),
on none (struck through, the tag goes).
A click or tap cycles all → none → some, back to some only where the tag started so.
The field below adds tags as chips (`chipField`; completion from every tag in use, one every selected task has only when typed whole; a comma makes a chip).
Opened with T, the field has no chips: it completes to the selection's own tags and turns the completed one off.
Enter or Apply sends only the changed rows plus the typed tags (`TasksCore.bulkTagChange`) in one `batch-tag` request, a half-typed tag included; nothing changed sends nothing.
The dialog closes once the server took them: refused, or without an answer (a 200 that isn't the tasks, a proxy's page, is none), it stays with what was typed, the reason in a notice.
Until then it takes nothing but Cancel and Esc.
The toast names the change ("#work added to 3 tasks", "#old removed from 2 tasks", else "Tags changed on N tasks"; counting only tasks whose tags changed), or where tasks went if the change took them out of the view; its Undo takes back on each task what the change did there (`undoMany`) in one `batch-update`, so a tag someone else added or removed since stays so; a tag put back comes last.
On touch the field is not focused while there are rows to tick, so the keyboard waits until it is tapped.

### Drag and drop

A card is dragged with the mouse, or on touch after a long press (Long-press drag); where it is dropped says what changes:

| Dropped on | Changes |
|------------|---------|
| a card on Open or Today | its place in the manual order (The manual order) |
| a day of the Plan board | its start date, and within a section its place (The Plan board) |
| a section By person | who has it (Sections by person) |
| a section By list | its list (Sections by list) |

The dragged card stays in its place, faded, and the pointer carries a small chip with its title (`dragChip`), not a copy of the card:
a copy as big as the card sat over the place it would land and hid the line that marks it.
With the mouse the chip is the browser's drag image (`carryChip`, `setDragImage`), below and right of the pointer; on touch it is above the finger (Long-press drag).
Where it lands in an order is a line on the divider at that side of the card dropped on, with a dot at its left end (The manual order).
The line is on one card at a time and changes only when that card or its side does (`markDrop`): it stays while the pointer crosses the card's insides, whose `dragleave`s bubble up to the card, and where the list itself is under it, no card (beside a heading); a drop there lands at the line, with the mouse and on touch.

Wiring: `wireCards` per card, the same on the Plan board (`setupBoardDragAndDrop`) and in a plain list (`setupDragAndDrop`), told what a drop does; plus the board's list-level handlers attached once.

### Cards

The same markup for every card (`taskHTML`, tasks.css "Cards"), laid out by the list's width: from 40rem as here, narrower and on phones as below.
The first line: checkbox, title (as wide as it needs, at least 6rem; cut off with …, whole and wrapped on the expanded card), the tags right after it, in a wide list who has it in a column left of the dates, markers and dates at the right end (`.task-meta` sits in the line). ⋯ stands left of the dates with a mouse in a list of 40rem and more, elsewhere last.
**Nothing jumps on hover**: what is always shown stays put, 📝 and 💬 after the tags, markers and dates at the right end; ⋯ and the expand button have their room beside it (left of it in a wide list with a mouse, so the dates end at the row's end) and, with a mouse, show on hover, on the selected card and with the focus inside (by opacity, so a key or a screen reader gets there), on touch always; what else hover adds (⏭, the empty ⏰ 📅, at 80% opacity, full on their own hover) appears left of it (first in `.task-meta-right`, CSS `order`).
A task with a description shows 📝 (`.task-has-notes`) on every card, since its line hides the description.

Under the line of a card whose details are open (One line per task): the description, then, under a small "Comments" heading (`.task-card-comments-label`) that says where the description ends, the latest 3 comments, newest first (`.task-card-comments`; "N earlier…" opens the modal at the comments).
The description is plain text under the title, the task's own; only the comments have bars (Comments on a card), so the bar says which is which.
The open card ends with room before the next task (`.task-details`: padding below).

**Every card shows every tag**.
In a list of 40rem and more (640px; a narrower one is below) the title and the tags share the line when all of them fit beside the whole title (`.task-meta` is `display: contents`, its parts are the row's grid items);
else they all go to a line of their own under it, as wide as the row, and wrap there (`.task-tags-below`), while 📝, 💬 and news stay on the first line by the title, which is cut off with … only if it is too long without them.
CSS can't keep those on the first line when the tags leave it, so `js/taskrows.js` measures the rows that have tags, all in one layout, when they are drawn and when the list's width changes.
**Who has it** stands there in a column at the right, just left of the dates, muted and without its @ (which a screen reader still reads), so the names line up down the list; a long one is cut off with …, its tooltip has it whole.
The column is the left of the dates' (`--who`), and that has one width in every row with a name, in every group: what the widest dates and markers among them need (`--ends`), at least a date's room (`--dates`), at most 18rem or what leaves the title its 6rem (`--most`), past which a row's dates wrap under each other.
The dates still end at the row's end, and a row no one has keeps no room for a name.
`js/taskrows.js` measures it in the same layout as the tags, so it follows a change, a filter and a list that comes into view.
Dates and markers are never clipped, and there keep to one line at the right end while the title has its 6rem and the signs and the name their room beside them; short of that they wrap under each other, each whole (`white-space: nowrap`), so ⋯ stays in the row.
CSS works that out from the list's width (`.tasks-list` is a size container, `.task-meta-right`'s `max-width`), taking 5rem for the signs, 13rem with news in words.
The title, the tags beside it, the name and the dates' first line stand on one line, in a page as on `/tasks`: the text sizes and line heights are the row's own, not the page's.
The first line has one fixed height (`--line`), expanded or not, so expanding a card moves nothing on its line.
Empty date placeholders (⏰ 📅 to set one) show on hover, left of the dates; with a mouse their room, and ⏭'s, is kept while hidden (`visibility`), so hovering a card that is short of room rewraps nothing; touch, which has no hover, sets dates in the modal or from ⋯.
A double-click anywhere on a card but its controls opens the modal (titles are edited there, not in place).

On the Plan board by day a start that is its section's own day isn't repeated on the card: it shows as an empty date does, under the pointer, and is changed there.

On phones (≤640px) the line is too short for title and dates,
so the title has the first line to itself (beside the checkbox and ⋯, which keeps its finger-sized target without making the line taller),
tags,
markers and dates go to a second line with the card's whole width,
and a card with none of them stays one line, a private one's lock at its end (`.task-meta--bare`);
rows are ≥44px as a whole.
There every tag shows: the tags flow in that line (`display: contents`) and wrap onto more lines rather than drop out, the dates following the last tag at the right end, or on the next line when they don't fit beside it, and wrap there too when they are wider than it.

In a list narrower than 40rem beside a mouse or on a tablet (as beside a task's details up to a window of about 1430px, or at a larger text) a row that fits stays one line, 39px high: title, tags, then dates at the right end, a long title cut off down to 10rem.
Where they don't fit beside that (or beside a shorter title, whole), tags, markers and dates go to a second line as on a phone, with the row's whole width, the dates under ⋯ too where they need the room, so a row with a list, two tags, two dates, a repeat and a box is two lines; only tags, an assignee and dates that one line can't hold take another.
CSS alone does it (a container query on `.tasks-list`): the row is a line of flex items that wraps, the checkbox and ⋯ lie in its padding; how tags and dates flow is said once, for it and the phone.

### One line per task

Every card is its first line (title cut off with …, description and comments hidden; 📝 says a line has a description, 💬 N that it has comments).
It is the only way a list shows: there are no full cards, and no switch (`compact=1` in an embed and the **v** key do nothing).
Tags that don't all fit beside the title go under it rather than drop out (Cards).
Rows stay ≥44px on touch.

#### Expanding a task

Selecting a task (a click, arrows, j/k; `setSelected`) shows its whole title (`expandedId`, `setExpanded`, `.task-expanded`),
wrapped,
when the line cuts it off (`titleCut`),
and nothing more: description and comments stay hidden,
so you can read through tasks and the list stays short;
the previous one closes.
A task whose title fits stays a line (on touch the first tap only selects it).

Its details (the description, the latest 3 comments;
`detailsOpen`, `.task-details`, `toggleDetails`) open only on request: a click or tap on the **expand button** (`.task-expand-btn`, a chevron left of ⋯, turned up while open, `aria-expanded`;
only on lines with a description or comments, though every line keeps its room so the dates end at the same place),
on 📝 or on 💬 (each toggles them; 📝 is a button, finger-sized on touch without making the line taller),
or **→** / **l** on the selected task (one selected, with a description or comments);
**←** / **h** closes them and keeps the whole title.
**Opened, they stay open on the way** (`detailsMode`, `expandSelected`): the next selected task (j/k, a click, a tap) shows its details too, the previous one's closing, until they are closed (the button, ←/h, Esc); a task without any shows its whole title as usual.
An open task's line doesn't move.

**Enter** opens the modal; on touch the first tap selects and expands, a tap on the selected task opens the modal.
**Esc** collapses it, details and all, and ends `detailsMode` (the next Esc clears the selection), until another task is selected; several selected or none close it too.
It survives re-renders (`taskHTML` adds the classes); switching tabs resets it (`collapseAll`).
Double-click still opens the modal directly.

#### Nothing moves under a click

A mouse press on another card leaves the expanded one open (above or below it: collapsing one above would pull the pressed card up under the pointer;
one below closes the same way, for one behaviour) for the double-click window (`COLLAPSE_DELAY_MS`, 400ms;
`collapseLater`) and then collapses it with a short height animation (none with reduced motion),
so a double-click's second click still lands on the card the first one selected.
Each press of it selects that card again, which doesn't restart the wait.
A pressed card is also not scrolled into view when it expands (`pressedCard`; it is in view already, and scrolling would move it from under the pointer).
When the list is drawn again (a tick, a write, news from elsewhere), the selected card is scrolled into view only if the drawing moved it while it was on screen (a key sent it to another day or place; `selectedBox` in `js/taskrender.js`):
one scrolled away from stays where it is, so a tick elsewhere doesn't jump the list to it.

#### Nothing moves under a drag

A mouse press selects its card at once but expands it only when the button comes up (`pressPending`, cleared by `dragstart`):
a press that starts a drag leaves the card a line, so what is dragged is the line you took, and the cards around it keep their places.
The card expanded before stays open while the drag lasts and closes after it (`finishCollapse` waits while `draggedId` is set), so the drop targets don't move under the pointer.

#### Nothing moves under a pressed button

The browser turns a mouse press that moves a few pixels into a drag, and drops the card on whatever is under the pointer when the button comes up.
So from the press on, before any drag has begun, the list holds still (`st.pressed`, set by a left button's `mousedown` on the list):
the card expanded before stays open (`finishCollapse` waits), the ticked tasks stay, and news from elsewhere doesn't draw the list again (both ask `busy()`).
Otherwise a slow click on one card, while a tall expanded card above it closed, dropped the pressed card as many places down as the list had slid up.
The press ends when the button comes up (`mouseup`), with the drag it became (`dragend`: a drag has no `mouseup`),
and at the first mouse move with no button down or when the window loses the focus (a `mouseup` that never came: the button let go outside the window, or taken by the browser's own menu), so a list never waits for good.
A press on a control of a card (its box, a box in its notes, a button) is that control's and never a drag: the card isn't draggable for that press (`pointerdown` in `tasks.js`), so a hand that moves while it presses still ticks.
A link or a picture in a card, dragged, is dragged as itself (to another tab, say): it picks no card up (`dragstart` asks that its target is the card), and Open shows no line for it and takes no drop.

### Look

A task is a flat row: no frame, no ground, a thin line under it (`--divider`), 38px high with a mouse and 44px on touch.
Under the pointer its ground is `--btn-bg`; a selected one has `--row-picked` and a 2px line in the accent inside its left edge (the list clips what sticks out), with forced colours a frame (High contrast in `style.css`).

**Colour is for what is due today or overdue, nothing else** in a row. The rest is the text's colour or muted (`--muted`), never an opacity, so it keeps 4.5:1 on every ground, light and dark:

| | Colour | Weight | Icon |
|---|---|---|---|
| due later | muted | 400 | clock, "Due" |
| due today | `--due` | 500 | clock, "Due" |
| overdue | `--overdue` | 500 | clock, "Overdue" |
| a start, today's too | muted | 400 | calendar, "Start" |

- Due today and overdue differ by their words too, not by colour alone: "Today", or a day past, and the icon's name. Neither is bold: in a list with many overdue tasks that singled out none.
- What a task has (📝 or ☑, 💬) follows its title and tags (`.task-tags-right`); who has it and its dates stand at the row's end (Cards).
- High importance is a bold **!**; a low task's title is muted and lighter, as is a task's read since on Updates; a closed one's is muted and struck through.
- The list, tags, the lock, 📝, 💬 and the person are muted, your own name in bold.
- News (**new**, **bob commented**) has a neutral ground or frame.

A section's heading (a day, a sort's, Closed) is the text's own size in bold on a line, without capitals; an empty day's is muted.
A section that folds has a caret after its name: under the pointer, with the focus, while folded, and always on touch.
Every card of a list looks alike: a new one is told by its place, on top, not by a frame of its own.

## Title links

A title can carry links: `[[wikilinks]]`, `[label](url)` and bare URLs show as links on the card (`linkifyTitle`; one to another site opens in a new tab, `class="task-link"`; a link to anything but the web, mail or the wiki, e.g. `javascript:`, stays text).
Pasting a URL into the title asks for its name, as in the description and the editor (`pasteUrlAsLink`, the same dialog): a name makes `[name](url)`, none (or Cancel) the bare URL; pasted over selected text, the text becomes the label.
`[[` and `[text](` complete pages there too, and `:name` emoji (Emoji in `docs/spec/editor.md`).
Where a title is plain text (the ⋯ menu, toasts, the subtasks and deadline dialogs: `plainTitle`; search results, task chips, Linked tasks: `mdtext.PlainTaskTitle`), links are reduced to their labels.

## Description

A task's description is markdown, edited and rendered as a page's text.

### How a description renders

The description renders with the page renderer (`renderNotes`, `POST /api/render-notes`), so headings, lists, checklists, tables, code (highlighted), quotes, callouts, images, wikilinks, `[[task:…]]` chips and the dates a ticked checkbox records look as on a page; lines in a row make one paragraph, as on a page.
Not what only a page has: frontmatter, `[[tasks:]]` embeds, ✎ per section; headings get no ids (they would clash with the page's anchors).

In the card the description takes a card's scale (`.task-desc.page-content`: headings the size of the text, tighter spacing, wide tables and code scroll, bullets and checklist boxes in one column a box wide (`--mark`), both centred in it and on the lowercase letters of the first line;
the bullets are drawn there (`li::before`), since a list marker's place depends on the font;
text starts at the same place with a box or a bullet, and the first box at the description's edge);
an image or a diagram opens enlarged (Enlarging an image or a diagram in `docs/spec/rendering.md`).

Comments render the same way, in the cards and the modal (`.task-comment-body`, at the description's scale),
but keep their lines: a line's end is a line break (`Env.LineBreaks`), so a comment typed on three lines shows on three.
In the modal a line separates each comment from the one before it; on a card each comment hangs on a bar of its own down its left (`border-left` of `.task-card-comment`), with a gap before the next, so the bar's end shows where a comment ends.
A checkbox in a comment can't be ticked in the modal or the panel (`renderComments`): only a description's saves its tick.

### Editing a description

The edit modal's Description field is as tall as its text (`fitNotes` in `js/tasknotes.js`): two lines when empty, growing as the text does up to 45% of the window's height, where it scrolls.
It has the page editor's markdown helpers (`markdownEditor` in `js/mdedit.js`): its formatting bar (`#task-edit-format`, without Make task, which is the editor's; shown only while the field has the focus, in the place of the "Description" label on the line above the field, which is as tall as the bar, so nothing moves; in a narrow dialog (≤640px) or under a finger on a line of its own under the label, where it scrolls sideways, an arrow over each edge with buttons beyond it, as the editor's bar has: How the bar fits in `docs/spec/editor.md`),
Ctrl+B/I/K,
Ctrl+Shift+X,
`[[` / `[[task:` / `[text](` completion, snippets (`/date` + Tab), list continuation on Enter, Enter on a selection makes it a wikilink, file paste, drop and attach (an upload as in the editor, kept by the task: A task's files), URL paste.
Tab moves on to the next field unless it expands a snippet (the editor's Tab indents; a modal needs Tab between its fields).
The modal's Save and Cancel stay: nothing is saved while typing.

### Edit and Preview

Two buttons at the right of the line above the field, or **F2** in the modal (`setNotesPreview`; not shown for an empty description that isn't being written in, which has nothing to preview), switch between the field and a preview.
Preview shows the description as the card will (`/api/render-notes`) in place of the field, no shorter than it and as tall as what it shows, up to the field's 45% of the window, where it scrolls.
It is tinted, outlined and labelled PREVIEW at its top (stays while it scrolls), so it is never taken for the field.
Ticking a box in it ticks the item in the text, at the mark the server said that box is at, and records when and by whom, as on the card (`toggleCheckboxText` in `js/mdtext.js`, mirroring `mdtext.ToggleCheckbox`; local time; Checkbox index mapping in `docs/spec/editor.md`), so the preview shows the date chip; unticking takes the date out.
The hidden field can't take the browser's undo; unticking undoes it.
Edit goes back to the field, focused.
**A click or tap into the preview** does the same, in the dialog and the panel (`switchOnClick` in `js/tasknotes.js`; the pointer is a text field's there), with the caret where the click was:
at that place of the line clicked where the markdown has the line's words just as often as the preview shows them (`clickedPlace`), else at the text's end.
A link, a checkbox, a button and a fold's title keep their own click, and a click with a modifier or another button, one that selects text (a drag, a double-click) and a scroll don't switch.
A mouse's click waits 300 ms for a second one, as a double-click selects a word, and does nothing if the focus is elsewhere by then (`Esc`, another task).
A tap, or a pen's, switches at once, as a phone shows its keyboard only for a focus in the tap itself; which it was, the click says (`pointerType`), or the press before it in a browser whose clicks don't.
A task only read has no Edit, and a click does nothing there.
The dialog always opens in Edit, the panel beside the list in Preview where there is a description.

### Where the HTML comes from

The task app asks the server for the texts it hasn't rendered yet, in one request (`renderTexts`, `renderedHtml` in `js/tasktexts.js`; `{ notes: [...], comments: [...] }`), and keeps the HTML per text for the page's life, shared by every task list app on it.

A long list renders a text when it is opened (over 150 tasks: `LAZY_FROM` in `js/taskdata.js`, `lazyTextsFrom` in `go/internal/web/tasksembed.go`): the page brings such a list's tasks without their texts' HTML, and the list doesn't ask for all of them; a card's description and comments have their places empty and marked (`data-lazy`, not shown), and opening its details fetches that task's texts and draws the list again (`setExpanded` in `js/taskview.js`).
So no card shows markdown as plain text, and All tasks of a large wiki doesn't render and carry every description to show a list of titles.

Loading tasks (`fetchTasks`, Closed) and each write wait for it before drawing, so cards never flash plain text (the tasks a page brings along come with their HTML: A page brings its tasks along); a text that arrives some other way shows as plain text until its HTML is there (`htmlOf`), and a failed request caches nothing.
Code is highlighted once, when the HTML arrives.

## History

The server logs what happens to a task in its history (`LogEvent` in `go/internal/tasks/tasklogic.go`; the task's `history`, oldest first).
Only these events; title, tag or order edits are not logged.

| Event | Logged when | `by` | `from` / `to` |
|-------|-------------|-------------------|---------------|
| `created` | a new task; not a series' next occurrence (below); its first dates and first assignee are part of it, not changes | who made it | |
| `start`, `due` | the date actually changes (`applyTaskFields`) | who changed it | the dates, `null` none |
| `done` | the task is completed, a keep task too (whose cleared start date and deadline are part of it: `keepDone`) | who completed it | |
| `reopened` | a closed task is reopened | who reopened it | |
| `wontdo` | the task is closed undone: Won't do, the Delete key, a list deleted with its open tasks closed | who closed it | |
| `skipped` | an occurrence of a series is skipped (⏭) | who skipped it | |
| `repeat` | on a series' next occurrence, as the one before it is completed or skipped ("Repeats: next Oct 3") | whoever completed (or skipped) the occurrence before it | `to`: the next occurrence's date (its due date, else its start) |
| `assigned` | the assignee changed (`ApplyAssignee`), also when a task you share is given to you (`sharedBy`) | who assigned it | the users, `null` no one |
| `mentioned` | a comment or the description names a user with `@name`, on a shared task: a name the text didn't have before, not oneself, only one who sees the task's list (`logMentions`; Mentions) | who wrote the text | `to`: who was named |
| `described` | a write changed a shared task's description (not when it is made); several in a row by one user are one entry, at the latest (`logDescribed`) | who changed it | — |
| `shared` | a private task made shared: moved out of a private list, or its list made shared (`sharedBy`) | whoever did it | |
| `moved` | a shared task goes to another space's list, alone, with its list, or as its list is deleted into one there (`changesPlace`; Moving a task or a list to another space) | who moved it | neither space is named |
| `listed` | a task made before comes into a shared list, whatever way: filed from an Inbox or a private list, moved from another list or space, its list deleted into this one, imported (`logListed`); beside `shared` or `moved` where its space changes too. Not a new task (`created` says it), nor one whose list moved or was made shared with it | who put it there | neither list nor space is named ("Added to a list") |
| `private` | never now: older tasks may show it from when tasks could move the other way | | |
| `seen` | a user opened the task while it had news for them: one a user, the latest; kept beside the tasks, in `.zone/seen/`, not in the task's file, and answered as part of the history (What you have seen) | who looked | `to`: the last comment the look saw (a comment's id, `-` for a task without one) |

(Who may be given a task: Assigning tasks in `docs/spec/users.md`.)

The edit modal shows it in a closed **History** section (newest first, with a count; the time reads "12 Mar 09:30 · alice", with who did it where the entry names one, `commentStamp`), (`.task-edit-extras`).
Creation is the oldest entry; tasks from before the log get one from `created_at`.
There is no separate "Created:" line.

### What the history keeps

Each entry is `{ at, event, by?, from?, to? }`: `at` is `YYYY-MM-DDTHH:MM`, `by` the user who did it, where there is one.
The history is capped at 30 entries (`historyLimit`) beside the entries a task is read by for good, which are never dropped: `created`, the last `assigned`, the last `shared` and the last `listed` (`CapHistory`: who made it, who has it, who shared it, who put it into its list), and the `listed` before that last one: a write that moves a task on so keeps the entry that was its last, by which the later of two copies is told (`newer`, The task files).
Of the others the earlier `listed` go first, then the oldest: a task moved from list to list loses no other entry for it.

Each event records who did it (`by`, the user every write function is given; written only when there is one, so an entry from before the wiki was named stays by no one; an undo's snapshot keeps it, `cleanHistory`);
a recurring task's `repeat` is by whoever completed the occurrence before it.

A recurring task's next occurrence carries the series' history on (with the `done` or `skipped` just logged) plus a `repeat` entry ("Repeats: next Oct 3"), so the series reads as one log; it gets no `created` of its own.

### An undo from Changes

Undo on Changes (and an assistant's `undo_changes`) puts a task a change changed back as it was before it, whole, its history too (Undo in `docs/spec/rendering.md`): the task's History then reads as it did before the change, no "reopened" for a completion undone, no entry for the undo.
The undo is a commit like any other, in Changes with the task named, and can be undone, which brings the change, and its entries, back.

### An undo takes back its own change only

What someone else, or another tab, changed on the task since stays; where that is a field the undone step wrote too, the notice says so: "Not undone, as changed since: title, due date".
Of several tasks it counts them: "Not undone, as changed since: 1 of 3 tasks" (one not there any more, or no longer seen, is among them).
A field that is as it was before the step already needs no undo, and isn't named.
An undo's own write offers no undo again where it takes the task out of the view, only the notice of where it went.

So the browser never puts back a field as it knew it.
The answer to a task's write (`PUT`, `batch-update`, `batch-tag`, `batch-complete`) has in `undo` what that write changed (`Undo` in `go/internal/tasklogic/undo.go`), taken under the files' lock: each changed field with its value before and after, the tags put on and taken off, and the history's entries it added or replaced.
The undo sends that back as it came, as the field `undo` (`undoWrite`, `undoMany`; beside the status and `takes_back` for a closing), and the server makes it a plain write of what still stands (`TakenBack`), so who may write the task, the question before a move to another space and the mail are as for any write.
The answer names in `kept` the fields it left, never what is in them.

- Tags go one by one: one spelled another way since stays, and is named as `tags`.
- A series and its two dates go together: its `day` and `lead` go back only while both dates are as the step left them, else only how it repeats, if the step changed that.
  Where the due date goes back alone and can't say the `day` (31, on a February 28th), `recurrence` is named as left.
- The list of a private task that the step shared isn't in it, nor its history's `shared` and `listed`: a shared task stays shared.
  Nor is who the sharing gave it to (`sharedBy`; the dialog's Save leaves out the user's own name, put there by its List field or by them), or it would be no one's; an assignee the step itself named goes back.
- An `undo` no write answers (empty, a field it doesn't know, a value left out) is refused (400), nothing written.
  Sent twice, it brings nothing back twice.

The undo of a comment's delete puts back that comment alone, at its place (after the comment it followed, by its time where that is gone too), under the files' lock; what was added, changed or deleted since stays, whoever undoes (`takenBack` in `go/internal/tasks/taskby.go`, `CommentUndo`).
The answer to the `DELETE` has it in `undo` as `comment`, and the undo sends that as any other, but in a write of its own: with a field beside it, a move among them, it is refused (400).
The server believes it only as the comment this user deleted from this task, to the letter (its id, time, author, text and place, noted in memory as it goes: `rememberDeleted`), so nobody writes a comment under another's name by it, nor brings back one someone else took away, also not by an older undo of their own (any write of Zonewiki's that takes a comment off its task, alone or with the task, forgets the earlier deletes of it: a new delete, an undo in Changes, the task's own delete or its move to another space, `forgetTakenOff`; the delete of a comment that wasn't on the task then can still be undone), nor puts one on another task imported under the id of a deleted one (`forgetTasks`), nor on another space's task of that id, so the undo is refused too once the task moved to another space; after a restart it is refused, with a notice.
Where another comment has the id by then, or it came back and was changed, that one stays, and `kept` names `comment`.

The undo of a reopening closes the task again, that of a followed task unfollows it, and a checkbox in the notes has an undo of its own.

### Undo leaves no trace

An undo takes the entries its step added out of the history and brings back those it replaced (`undoHistory`), and nothing the undo itself changes is logged; the entry of a field that stays, as it was changed since, stays too.
A write may also send a whole `history`, applied last (`CleanHistory` validates it), replacing what that request logged.
What someone else did in the meantime stays in the history, and so does the closing of a task that is still closed (`knownHistory`): an undo takes back only what its user did.
An import keeps it too.
The undo of a reopening (Won't do and Skip) and that of several closed at once do log (`done`, `wontdo`, `skipped`; `reopened`).

### The undo of a closing takes back that closing only

An undo that reopens a task (of a tick, Won't do, Skip, several closed at once, a page's task chip; for a keep task, the undo of its done) is refused where the task was closed anew since, by anyone, the same user in another tab too: "The task “…” was closed again since: undoing would take that along."
Nothing of it is undone then, that closing, its entry in the history and the next occurrence stay, and the undo isn't offered again.
So is the undo of a click that found the task closed by someone else already.
Of several, those still closed by the undone step are reopened, and the notice counts the others: "Not undone, as closed again since: 1 of 3 tasks".
A task open again already has no closing to lose, and reopening by hand (Reopen, or a write that names no closing) opens any.

The undo names the closing in `takes_back` (`closingOf` in `js/util.js`, made of the task as the write that closed it answered it): its `closed_at`, its entry in the history (`at`, `event`, `by`), and how many like that entry there were (`times`).
The server compares it with the closing the task has as the write reads it, under the files' lock (`closedAnew` in `go/internal/tasklogic/closing.go`); one that names nothing it can read (`null` too) matches none.
Undo on Changes and `undo_changes` refuse the same case by a rule of their own: a task changed again since.

## Comments

A comment says what happened on a task, dated: a quick status line ("called Bob, waiting", "Alex: 6 people") or several lines.
A comment is markdown, rendered as the description is (How a description renders): paragraphs, lists, code, links, `[[task:…]]` chips.
Unlike a description, a comment keeps its lines: Enter starts a new line and the comment shows it (a `<br>`), without the blank line a new paragraph takes.
Comments are not part of the History: they are never capped, undo of other changes never touches them, and adding or editing one logs no event of its own, only `mentioned` for each user it newly names with `@name` (History).

### Writing a comment

Comments are the edit dialog's last section (`renderComments` in `js/taskcomments.js`), after every field of the task and History, set apart by a line: they are saved at once and not with Save, whose bar stays at the dialog's bottom edge.
Hidden for a new task; the list is newest first and as long as it is (the dialog scrolls, not the list).

Under the heading is a line that looks like an empty field, **Write a comment…** (`.task-comment-open`, a button): a click puts the real field in its place, a text field of a few lines that grows with its text, focused.
**Alt+C** shows the field too (or goes to it), from anywhere in the modal of a task that has been made.
Enter starts a new line; **Ctrl+Enter** (or Add) saves the comment at once, not with Save, so Cancel never loses one, and puts the field away; Esc (or the field's Cancel) puts it away without saving, and doesn't close the modal.
In the details beside the list Esc keeps a text typed, new or changed, and gives the keys back to the list; only an empty or unchanged field is put away.
The field has the description's markdown helpers (`markdownEditor`): lists go on, `[[` completes pages, Ctrl+B/I/K, a pasted URL asks for its name, a pasted or dropped file is uploaded.

✎ edits a comment in place: the same field takes the comment's place, with its text (Save or Ctrl+Enter saves, Esc cancels without closing the modal; beside the list as above); × deletes it with an undo toast; a delete refused or with no answer leaves the comment in the list, with a notice ("Comment not deleted…").
A comment still in its field is not lost: the modal's Save saves it with the task, and ✎ or × on another comment saves it first.
A comment refused, or sent with no answer (the network gone, or a page that isn't the task, a proxy's: "Comment not saved: no answer from Zonewiki", `commentWrite`), stays in its field, focused, with a notice saying why; the modal's Save stops there too, the dialog open, and the same button saves it once there is an answer.
Signed out meanwhile, a comment's save or delete is not done either: the notice says so (Whom a page was opened for in `docs/spec/security.md`), and the field keeps its text (the list its comment) for another try once signed in.
A dialog cancelled while its comment is being saved still saves the comment, but nothing else: what Save was to save after it is dropped, as Cancel says, and a dialog opened meanwhile is left alone (`opening` in `js/taskedit.js`); a comment refused then is kept (above).
One that waited for a file whose link would make it too long is saved without the link, and the notice says so (`writeClosed`): its text is in no field any more.
Every opening of the dialog, a new task's too, is its own (`opened`, a new object every `openEditModal`): an answer that comes after a wait is used only in the opening it was asked in, and an opening since leaves what is typed there alone.
The text comes back with a file's line ends (`CommentText`: `\r\n` becomes `\n`).

A comment has at most 2,000 characters, counted as it is stored: trimmed, in Unicode's characters (so 😀 is one, not JavaScript's two).
A longer one is refused, never cut: "A comment has at most 2000 characters, this one has 2001"; over MCP before anything else of the same `update_task` is written.
The field takes a longer text whole, typed or pasted, and Add, Ctrl+Enter or Save says the same (`commentTooLong` in `public/tasks-core.js`) with the text still in the field, before anything is sent.
A longer comment that is there already (written into the file by hand) stays whole over every write of its task, and so does one that comes back: an undo's, an import's (`CleanCommentList`); an edit of it is held to the limit.

### Who may change a comment

A comment is its author's (`MayChangeComment` in `go/internal/tasks/taskby.go`): ✎ and × show on your own comments, × also to the task's space's owners (`OwnsTasksAt`; the list's `owns` in the page's lists), who may delete any; a comment by no one (from before the wiki was named, or written by hand) is anyone's to edit or delete: on a wiki used before it was named that is every older comment, and none is rewritten to give it an author.
A `by` written by hand that is no text (`null`, a list) is someone's all the same, never no one's (`commentBy` in `go/internal/taskmodel/task.go`): it shows as it is there, and only the space's owners delete the comment.
The routes answer 403 "Only its author changes a comment, and only they or its space's owners remove it" otherwise.

An edit says the text it started from (`was: {text}`), and where the comment is another by now, edited in another tab or, by no one, by someone else, the server refuses it (409, "Someone changed this comment while you were editing it. …"), compared under the files' lock as a description is (`CommentUnchanged` in `go/internal/tasklogic/tasks.go`; Two people on one task): nothing is written, and what was typed stays in its field.
An edit to the text the comment has already is no conflict (sent again as its answer was lost), and one without `was` (an older page's) is written, as a description without it is.

A comment written into the task's file by hand may have no id.
The API names every comment all the same: such a one goes by an id made from its time and text as the file has them (`NamedComments` in `go/internal/tasklogic/tasklogic.go`), the same at each reading, which writes it nowhere; the next write of the task's comments writes it with that id.
So a page changes and deletes it as any other (`TaskComment` in `go/internal/tasklogic/tasks.go`).
Changed in the file meanwhile it goes by another id: a change by the one before is refused (404, "This comment isn't there any more as you saw it, …"), nothing is written, an edit's text stays in its field, and no other comment is taken for it.
Once the page has loaded the task again (the panel does before each save), its edit is one of a comment that is gone and is added as a new comment, beside the changed one.
Two alike go by one id, and a change of either is refused with what to do; the next write of the comments gives each a new one, also where one of them has that id in the file, so the one before names neither.
An edit of one of them that is sent only after such a write, its dialog closed or from the panel, is therefore added as a new comment, and both stay as they were.

### Comments on a card

A `💬 N` button (`.task-comments-btn`) sits after the tags; its tooltip is the latest comment with its time.
A click on it opens or closes the line's details (One line per task), which list the latest 3 (`commentCardHtml`): a comment of one line on the line of its time, as a status line reads; any other (several lines or paragraphs, a list, code) under its time.
"N earlier…" leads to the modal.

### Comments of a series

Comments stay on their occurrence: a recurring task's next occurrence starts without comments (the history is carried on, and capped; comments have no cap, and a copy of all of them in every occurrence would grow without end).
It names the occurrence before it (`spawned_from`), and its dialog's History ends with a link there, **The occurrence before →** (`.task-history-before`), where those comments are.

### Comments in search and MCP

Comment text is part of a task's search text (`TaskSearchDocs`, so semantic search too), a comment counts as activity for `edited:`/`after:`/`before:` (`LastActivity`), and `mcpTaskText` lists them after the description under "Comments:" (`- YYYY-MM-DD HH:MM (bob): text`, `- YYYY-MM-DD HH:MM: text` for one by no one, a comment's following lines indented under its first).

### How comments are kept

They are kept in `comments` (`[{ id, at, by, text }]`, oldest first;
`id` 8 hex chars, or 16 where it was made for one without (Who may change a comment), `at` `YYYY-MM-DDTHH:MM`, "" for one written into the file by hand without a time, which stays all the same; text written up to `commentMax` = 2000 characters;
`by` the user who wrote it, written only when there is one (`docs/spec/users.md`), so a comment from before the wiki was named stays by no one;
an edit keeps it;
shown after the time, "12 Mar 09:30 · alice", `commentStamp`).

`POST /api/tasks/<id>/comments`, `PUT`/`DELETE …/comments/<cid>` each return the task, for open and closed tasks alike (`findForWriteLocked`).
No write sets the whole list: `PUT /api/tasks/<id>` with `comments` is refused (400, also from a page loaded before that rule), and the undo of a delete puts back the one (An undo takes back its own change only).
`CleanComments` validates an import's, dropping entries without a text and renumbering duplicate ids.

## News on your tasks

What happens on your tasks is told to you, in the app and, where you ask for it, by mail (`NewsFor` in `go/internal/tasks/tasklogic.go`, its cases in `go/testdata/news_cases.json`; `go/internal/news/notify.go`).
The server alone has the rule: wherever it answers with tasks, each carries its news for who asks (`news`: `CardOf` in `go/internal/tasklogic/tasklogic.go`, put in by `APITask`): the latest (`kind`, `by`, `at`, and `ago`, how long ago that was in words, by the wiki's clock), all of it in words (`said`) and the latest comment among it (`comment_by`, `comment`).
There is no `news` where there is none, for a visitor, in an export, and in sharing mode, where what others wrote to you isn't shown.
Nothing else says there that a task has news either, a number included: `is:updated` and the scope of Updates (`?updates=1`) match no task (`newsReader` in `go/internal/web/tasksapi.go`), and the counts have no `new`.

### Whose news it is

You have to do with a task that you are assigned, that you made (`created_by`) or that you follow (`followers`: Following a task); a mention reaches you whatever the task.
Only shared tasks: a private one has nobody else.

A task has news for you when the latest of these is someone else's and after the last thing you did on it (anything of yours in its history but `moved` and `listed`, or a comment of yours; who moves a task, or a whole list, needn't have read it):

| News | For |
|------|-----|
| It was given to you (the last `assigned` entry, or `created` for a task made with your name on it, while it is open) | its assignee |
| A comment | who has to do with it |
| A mention of you | who is named |
| It was closed or reopened | who has to do with it |
| Its due date was set, moved or taken away (`due`) | who has to do with it |
| Its description changed (`described`) | who has to do with it |
| Its start date was set, moved or taken away (`start`) | its assignee alone |
| It was given to someone else, or someone took it (an `assigned` entry whose `by` is its `to`) | who made it or follows it |
| Someone added it to a list you follow (`added`: the last `listed` entry, or `created` where there is none) | who follows the list (Following a list) |

A due date or a description that came with giving you the task (by the same person, in the same minute) is part of that: the task given, not three things.
A start date is folded and kept below **new** as they are.
One changed after it was given to you and before you opened it is told in Updates ("bob gave it to you · bob changed the due date"), but the card still says **new** (`headline`).
Not a tag, the title or the order: they are noise.
A start date is when its assignee plans to begin: news to them when someone else changes it, since it moves the task in or out of their Today, and to nobody else, since their own planning is theirs.
A due date moved is when you have to act, and a description rewritten is what you have to do: both change the task under you.
History entries are in order and comments are; between the two the minute decides, and within one minute a comment of your own or your look at the task counts as the later one.
A look names the last comment it saw (`Look.Comment`; the `seen` entry's `to` in the API's answers: a comment's id, `-` for a task without one), and every comment after that one is news, whatever the minute: one written a moment after you looked is not lost.
A look that names no comment (an older one), or one whose comment is gone, goes by the minute.

### Following a task

**Follow** in a shared task's ⋯ menu and in its dialog (**Unfollow** the other way; a toast with Undo) makes you one of its followers (`applyFollow` in `go/internal/tasks/taskfields.go`, `Task.Followers`), and from then on you are told what its maker is told: a comment, closed, reopened, its due date or description changed, given to someone else or taken.
It is not yours to do for that: it is in no My tasks, and with news it is in Updates, as what you gave away is.
At a team's size most of what matters to you is neither assigned to you nor made by you: a task your work waits for, one of your team's.
The dialog names the followers above History ("👁 Followed by you, bob"; `renderFollow` in `js/taskcomments.js`), and the button there is saved at once as a comment is (`setFollow` in `js/taskdata.js`).
A series' next occurrence keeps them.
`is:following` in the filter lists what you follow; an assistant's `search_tasks` says "the user follows it", only while the follow counts (`FollowedBy`: who only reads the task's space is told nothing).

Who follows is kept in the task (`"followers": ["dan", "alice"]`, in the order they came; no key without one), so the rule runs from the task alone, in the server and the browser, the mail asks the task whom to tell, and git keeps it; a follow is a write of the task's file and a commit, by who follows.

| Rule | |
|------|---|
| Only yourself | A write says `follow: true` or `false` and names no one (`PUT /api/tasks/<id>`, `update_task`), as nobody writes under another's name; `followers` is no field of a write |
| Only a shared task, by a user | A private one has nobody else: 400 ("A private task is yours alone: there is no one else's news to follow …"); an asker with no name: 400 ("Only a signed-in user follows a task"); a viewer: 403 |
| Following is a look | What was said before is no news to who starts to follow, so their look is noted with it (`MarkSeen`) |
| Nothing in the history | That someone follows is news to no one |
| Kept after the task | The look, and a followed list's task unfollowed (Following a list), are kept in your own files once the task is written (`Own` in `go/internal/tasks/ownkept.go`): a write refused, a batch's too, leaves them as they were |
| Not kept is said | Where such an unfollow, or a look you took back (Mark unread), couldn't be kept, the answer is an error (500, or the tool's) that says so and that the rest of the change is saved; a look noted in passing is only logged |
| Nothing follows by itself | Not who commented, not a former assignee; a mention reaches whoever is named anyway |
| Only who writes in its space is told | A follower who is none of its list's members anymore (a list narrowed, a group left), or who only reads its space now (where they couldn't let the task go: that writes its file), stays in the file, is not among the names the API answers nor found by `is:following` (`followersTold`), and has no news, count or mail of it; writing there again, they follow as before. Following a list stays a reader's own (their watch file), and a mention reaches them |

### Following a list

**Follow this list** in a shared or group's list's settings (**List settings…** on the Tasks page, Only for you) makes you follow every task in it, those added later too: you are told what who follows a task is told (a comment, closed, reopened, its due date or description changed, given to someone else or taken), and also that someone else **added** a task to it ("bob added it").
Every way in counts, once: a task made there, filed from an Inbox or a private list, moved from another list or space, put there as its list was deleted, or imported.
It is told that it was added, never from where, and only to who sees the task now, as all news.
A task filed and given to you in one go is only given to you, and one its filer took by filing it is only added; a series' next occurrence isn't added again, and a task that was closed before it came isn't told.
A list that moves to another space with its tasks tells its followers of none of them.
A move from before Zonewiki logged `listed` is no news.
It is opt-in: being one of a list's members follows nothing, since most of a team's list is someone else's work, and a badge that counts all of it stops meaning "something needs you".
What happened in the list before you followed it is no news: following starts then, it reads nothing for you.
A task you follow with its list says so in its dialog ("👁 Followed by you (with the list team)"), and its **Unfollow** (in its ⋯ menu or dialog) is of that task alone: the rest of the list stays followed, and **Follow** takes it back.
`is:following` lists those tasks too, and an assistant's `search_tasks` says "the user follows it with its list".
An assistant follows a list for its user with `watch_page` and `#team` (`docs/spec/mcp.md`).

How: what you follow is yours, as what you watch is (Watching pages in `docs/spec/navigation.md`): your watch file, `.zone/watch/<user>.json`, has `lists` (each by its place and name, `"#team"`, `"@sales#leads"`, with the minute you began, as a history entry writes it) and `unfollowed` (the ids of the tasks you unfollowed in them); no commit, nothing in the list's registry or its tasks (`go/internal/tasks/listfollow.go`).
The news rule is given that minute for the task's list (`ListSince`), and counts what came from then on (`NewsAllIn`; the cases have it as `list_since`).
The browser has it too (the list's `following` in `data-lists` and the ids in `data-unfollowed`, `people.listSince`), for `is:following` and a task's **Unfollow**.
The server keeps an index of who follows which list, made again when a watch file changes (`ListFollowsLocked`), so the rule asks no file per task.
A comment's mail goes to who follows the list as to who follows the task (`tellComment`, `ListFollowers`); there is no mail of its own for a task added: the morning's mail has it with the rest.

| Rule | |
|------|---|
| Only a shared or group's list, by a user | A private list has nobody else's news: refused, and its settings have no Follow this list; an asker with no name, or a visitor, follows none |
| By who may change tasks | As a task is followed: a viewer (to whom no task is given) doesn't (`MayWrite`), and their menu has none |
| Only who sees it | A list you don't see is no list to follow ("No list #…", as one that isn't there); one moved to a group you aren't in tells you nothing, the rule asks the task |
| The list renamed or moved | Who followed it follows it by its new name and place (`listFollowsMoved`), moved to another space only who sees it there: anyone else lets go of it, as of a page moved where they don't see it; deleted, nobody follows it. Where the change failed and could be taken back only in part, and the list is still there by its old name, they stay with it (`listStands`), as with one whose move or delete stopped with it in both places. A watch file that couldn't be read is read again then, and its user goes along; where it still can't be, or can't be written, theirs stays at the old name, and the log says whose |
| Not kept is said | Where your watch file can't be read or written, following a list and unfollowing it answer an error (500, or the tool's) that nothing was changed (`KeepWatches`) |
| Following again | Keeps nothing of before: it starts anew, and forgets the tasks unfollowed in it (those found gone too); one whose task can't be found because a task file can't be read stays unfollowed (`Store.FindEachStrict`: the task files read once for all of them) |

### Updates

**Updates** (`/updates`) is where the news is: a page of its own, reached by the bell from every page (Updates in `docs/spec/navigation.md`: the page, the bell, its count).
Its **Tasks** section is the task app in its Updates mode, described here: **every task with news for you** (`UpdatesFor`), wherever it is and whatever its dates,
the ones that aren't yours to do among them: what you gave away (someone commented, it was done), what mentions you, what you follow, a task closed this month or last.
It is not a view of Tasks and has no entry in its list switcher (a place there that left Tasks for a page without its lists jumped; the bell is on every page): `/tasks?updates=1`, where it was, redirects there.
My tasks and the lists show what is to do, and no news but the mark on a card (The marks and the counts).

What you see and do there:

| | |
|---|---|
| The cards | the latest news first; the cards are the tasks' own, so a task is opened, commented, ticked off as anywhere |
| What happened | on a line of its own under the card's: **all of it since you last looked**, the oldest first, and how long ago the latest was (the exact time when you point at it): "bob commented twice · anna closed it  2 hours ago" |
| What was said | under that line, the latest comment among the news, as plain text, two lines at most: most news is a comment, and it is read without opening the task |
| Reading one | opening the task (its dialog or its details) marks it read, as everywhere; **Mark read**, at the right end of the line that says what happened, does so without opening it |
| **Mark unread** | on a card you read, in the place of **Mark read**: your look is taken back, and the task has the news it had |
| **Mark all read** | beside the page's heading, while there is news: all of them read at once, with the page's other news; it then says **Undo**, which puts them back (Updates in `docs/spec/navigation.md`) |
| A task read | stays where it was, muted, its mark quiet, **until you leave the page**: nothing goes away while you look, and what you just read can be opened again |
| Nothing there | no Tasks section: the page shows the kinds of news that have some, and one line when there is none at all |
| The filter button | from eight cards on; fewer need none, and the header shows only while something filters them (`?search=`) or the field is open (`/`) |

It has **no tabs, no order of your own and no new task**: nothing is dragged or ranked there, no Closed link, no settings, export or import.
A task given to you is also in My tasks, as before, where it is ranked; Updates only says that it came.

**The line says everything, not only the latest**, so several things on one task need no sorting into kinds: a task is one card, and its line is as long as what happened.
What one person did several times in a row is said once with how often ("bob commented twice", "bob commented 3 times"), and a comment that mentions you is "bob mentioned you" alone.
The words: **gave it to you**, **commented**, **mentioned you**, **closed it**, **reopened it**, **gave it to someone else**, **took it**, **changed the due date**, **moved the start**, **changed the description**, **added it** (to a list you follow).
A card in Updates has no small mark beside your name (The marks and the counts): the line says it.

**From My tasks a line leads there** while there is news, "2 updates for you →" (`.tasks-updates-note`, under the heading; kept current with the counts by `js/chrome.js`);
in a wiki without lists, which has no switcher, the line is on `/tasks`.
The Tasks links don't come back to Updates (it is looked into, not worked in): they keep going to the view shown before it (The Tasks link in `docs/spec/navigation.md`).
For one not signed in there is no news and no such view, and in sharing mode it isn't shown: `/tasks?updates=1` goes to `/tasks`, and there is no bell (`hasUpdates`).
No embed shows it (`[[tasks: updates=1]]` is All tasks).

#### How Updates works

It is a scope of its own, as My tasks is (`UpdatesScope` in `go/internal/tasksyntax/tasklists.go`; `paramsScope`, `queryScope`): `GET /api/tasks?updates=1` and the page's data block answer the open tasks with news and the closed ones of this month and the last (`ViewTasks`, `RecentUpdates`), each only where you see the task.
The task app shows them as one view (`data-init-updates`; `st.activeView` is `updates`, which no tab names, `initUpdates` in `tasks.js`; the tabs, the grouping, the order, New task and the Closed link aren't shown: `tasks.css`), sorted by the time of the news (`inViewOrder`).
What a task had when it came is kept while the page is open (`st.news`, `app.newsOf`): a task read since has no news by the rule, and is still in the view (`inScope`), drawn with the news it had (`.task-read`, `.task-news-read`); a reload of the list (another tab's write, the minute's check) keeps those cards as they are held (`fetchTasks`).
**Mark read** is `markSeen`, **Mark all read** `markAllSeen`, each a `seen` in `PUT /api/tasks/<id>`, for who may write tasks (`data-writes`); **Mark unread** and **Undo** are `markUnseen`, a `seen` that is false, which takes the user's last look back (What you have seen).
The page's button is the page's (`js/updates.js`): it asks the task app to read or put back its tasks (`zone:updates-read`, `zone:updates-unread`), and the task app says after every draw how many cards it holds and how many are unread (`zone:updates-tasks`, `tellUpdates` in `js/taskrender.js`), which the Tasks section's heading and the filter field go by.
The line is the `said` of the task's `news` (`NewsText` in `go/internal/tasklogic/tasklogic.go` of `NewsAll` in `go/internal/tasks/tasklogic.go`; `.task-news`, with `.task-news-what`, `.task-news-when` and `.task-news-comment`, a row `news` of the card's grid in `tasks.css`): `NewsAll` is the rule of the news (The marks and the counts) keeping everything it counts, by the minute, where `NewsFor` keeps the last; a comment comes with its text, of which the card gets one line of at most 400 characters.
What `search_tasks` says of a task is the same two.

### The marks and the counts

On its card a task with news says the latest of it (before your name), in every view but Updates, whose cards say all of it on a line (Updates): **new** for a task just given to you (`.task-new`; its tooltip says who gave it and when), and in words for anything else, **bob commented**, **bob mentioned you**, **anna closed it**, **anna reopened it**, **anna gave it on**, **anna took it** (`.task-update-mark`).

Opening the task takes it away (`markSeen` in `js/taskdata.js`; `seen` in `PUT /api/tasks/<id>`, `updateTaskLocked`): when you open its dialog or its details, the browser says so and Zonewiki notes your look.
So the mark goes when you have looked, and whoever gave you the task reads in its History that it arrived ("Seen · anna").
For a task that has no news for whoever opens it, `seen` notes nothing.
**Mark read** and **Mark all read** in Updates see a task without opening it, and **Mark unread** and **Undo** there take that look back (Updates).
No time takes it away: a task given to you weeks ago and never opened is the one that needs the mark.

The bell counts them with the page's other news (Updates in `docs/spec/navigation.md`; `TaskCounts.New`, `UpdatesFor`), on every page: every task with news for you, wherever it is, and also one closed this month or last (`Store.RecentClosed`: the current closed files and last month's archives, which a page view may read; an older archive is never read for it, so news on a task closed longer ago isn't told).
Neither the Tasks links nor the pills have that number: they count what is due alone.

### Mentions

`@name` in a comment or a description, of a user who can be given tasks (not in code, not the `@` of a mail address), is logged in the task's history as `mentioned` (`mentionsOf`, `logMentions`), with who was named, by who wrote it; it is news to them, on a task they have nothing else to do with too.
A description, and a comment that is edited, logs only the names it didn't have before; who an edited comment names now is mailed as by a new one, and nobody else is told of the edit (`changeComment`, `TaskWrite.Edited`).
Putting a deleted comment back, an undo from Changes and an import tell nobody.
In a group's list only its members are mentioned (Assigning in a group's list).
In a task's description and comments such a name is a chip, as on a page (Mentions in `docs/spec/rendering.md`), and `@` in those fields offers who a task can be given to (Mentions in the editor in `docs/spec/editor.md`).

### Mail

Mail goes where you asked for it (`mails`, `MailKinds`): four kinds, each a box under **Mail me when** on the **Notifications** tab of your Settings (Notifications in `docs/spec/users.md`: the page, who has which boxes, where the choice is kept), **none ticked until you tick it**.
The tab is there where Zonewiki sends mail (the deployment's mail server, `ZONE_SMTP_*`, or its mail folder: Mail in `docs/spec/deployment.md`), and a mail goes out only to your `email` in `.zone/config`: an address you confirmed on the same tab, or one sign-up or an admin's `zonewiki user email NAME ADDRESS` set (Mail addresses in `docs/spec/users.md`).

| Box | Mail | |
|-----|------|---|
| a task is given to me | `tellAssigned`: "bob gave you a task: <title>" | several given in one write one mail, "bob gave you N tasks" |
| someone mentions me (@name), on a page or in a task | `tellMentioned`: "bob mentioned you: <title>" | with the comment, where one names you (a description isn't in the mail); on a page `pageMentionMail`, with the page's link (Mentions on pages in `docs/spec/navigation.md`) |
| someone comments on a task I have, gave or follow | `tellComment`: "bob commented: <title>" | with the comment; not to who it mentions, who gets that mail |
| the day starts: what is new on my tasks, which pages I watch changed, and what is due today | The morning's mail, below | once a morning, and only one that has something |

The first three come with the task's link, by its name (`/tasks?task=<id>@<space>`, `taskPath`: its reader may see another copy, and sees the task, so its space), where Zonewiki knows its address (`base-url`), sent in the background (a write doesn't wait for the mail server; a failure is in Zonewiki's log), never for what you did yourself.
They go out once the task is saved, also where only its commit failed ("Saved, but not committed", `saved` in `go/internal/tasks/ownkept.go`); a write refused or taken back mails no one.
Of one made in part (a batch over two spaces that stopped after the first, a move that stopped with the task in both), those tasks are mailed at once that are in their files as written (`inTheirFiles`):
made again, as a batch's answer says, it finds them given already and mails about the others alone (`TestChangeTasksStoppedBetweenSpacesIsMadeAgain`).
Each mail's last line says why it was sent and where to turn it off: the Notifications tab, by its link where Zonewiki knows its address (`MailFooter`).
A viewer, to whom no task is given, has the mention's alone of these three, for a page that names them.

### The morning's mail

One mail a morning with what a day starts with, for who ticked **the day starts** under **Each morning** on their Notifications tab.
It is not about tasks alone: it has the pages you watch that changed, too.
It works beside the other three: who wants one mail a day and no more unticks those.

| Part | Holds |
|------|-------|
| **Updates on your tasks** | the tasks whose news came since the last morning's mail, the latest first, each with the line Updates shows ("bob commented twice · anna closed it") and its link; then how many more have news from before, not read yet, and the link to Updates. Where some of the tasks you see couldn't be read when the mail was made, also ones that can be by its end, a line at its top says so, for what is due too, and names no space, list or task; it sends no mail of its own. What came on them meanwhile is on Updates once they can be read, and in the mail only among those from before |
| **Mentions** | the pages that mention you since the last mail and that you haven't opened, the latest first, each with who wrote it (but on the wiki's guide, for who doesn't read its past: Mentions on pages in `docs/spec/navigation.md`) and its link; then how many more from before, and the link to Updates |
| **Guides for you and your assistants** | the rows Updates has (When a guide changes in `docs/spec/navigation.md`): a row a space, the wiki's guide its own, with each guide whose last change you haven't looked at, when it changed and its link, and who changed it for who reads its past. One from before the last mail is named too, as "not looked at yet": a morning with that change alone sent no mail. Where whether one changed couldn't be read, a line says so, naming a space only to who is in it |
| **Pages you watch** | the watched pages, but those guides, changed since the last mail that have news for you, A–Z, each with who changed it and its link; then how many more changed before and aren't looked at yet, and the link to the watched changes (Watching pages in `docs/spec/navigation.md`). Where some of the pages you watch couldn't be read when the mail was made, also ones that can be by its end, a line says so; it sends no mail of its own. What changed there meanwhile is on Updates once they can be read, and in the mail only among those changed before |
| **Due today** | the tasks of My tasks due today; one no one has (Show unassigned in My tasks) says "unassigned", under Overdue too |
| **Overdue** | those due before, the longest first, each with its date |

**A morning with nothing sends nothing.**
A mail goes out when something is new since the last one (an update, a mention on a page, a watched page changed) or a task is due today.
What is only overdue, or was told before and not read, comes along with such a mail but sends none of its own: it would be the same mail every morning.
Nor does a change of a guide: it comes along, and is on Updates for everyone who reads it.

**It reads nothing for you**: a task or a page is read when you open it, not when a mail named it, so the app shows the same news until you look.
A part names 20 tasks or pages and counts the rest.
Your private tasks are in it, by their titles, as My tasks has them: it is your own mail, to your own address.

**When**: once a day, from 7:00 in the wiki's time (its `timezone`, which an admin sets: The wiki's timezone in `docs/spec/users.md`; unset, the server's), the first time Zonewiki looks after that, and no longer from noon: a Zonewiki that starts in the afternoon sends no morning's mail to someone who is at their desk by then.
A Zonewiki that sleeps while nobody uses it (Started by systemd, asleep when idle, in `docs/spec/deployment.md`) sends it when something starts it in the morning: it says when in `.zone/wake` (When to be started, there), and sleeps again a minute after the mails are out when nobody came meanwhile.
A user whose address is confirmed in the morning, or who turns the mail on then, gets that morning's within the minute.

#### A viewer's morning's mail

Nothing is given to a viewer, so the mails about tasks have nothing to tell them; the morning's mail does: the pages that mention them, and the pages they watch that changed.
They tick it where anyone does, on the **Notifications** tab of their Settings: **pages I watch changed, or a page mentions me**.
Their mail holds **Mentions**, **Guides for you and your assistants** and **Pages you watch**, never a task (a viewer has no My tasks: what is due would be the whole wiki's), and goes out only on a morning a watched page changed or a page named them.
It goes to a confirmed address, as every mail, and not to a viewer who is disabled or waiting for approval.

How: the choice is kept as anyone's (How the choices are kept in `docs/spec/users.md`); `MailChoices` gives a viewer the kinds `mentioned` and `digest` (`MayViewerDigest` in `go/internal/people/users.go`).
`digestFor` leaves the tasks out for whoever can't be given one.

#### How the morning's mail works

`go/internal/news/digest.go`: `StartDigests` looks every minute, from the start on (`sendDigests`), for each user who `mails` the kind `digest` and wasn't looked into today.
`.zone/digest.json` keeps, a user, the last day looked into and the moment up to which they were told (`{"alice": {"day": "2026-11-25", "at": 1764054000}}`, out of git, owner-only); it is written before the mail goes out, so a mail is rather lost than sent twice, and the first mail tells of the last 24 hours.
While that file is there but can't be read, who was told what isn't known: nobody gets a mail, it isn't written over, and the log says so once per cause; each look reads it again, and one deleted is a first start's (`loadDigests`).
One that reads but holds something else (empty or cut off by a crash of the host, as it isn't synced to disk) is a first start's too, said in the log, and written anew: at worst a second mail that morning, where else nobody would get one until an admin mends it.
A round can last, as each mail waits for the mail server: each user's mail and the address it goes to are worked out of the one set of settings in effect as their turn comes (`digestMail`), so who was removed or disabled since the round began gets none, and one whose address changed gets it at the new one.
`digestFor` asks everything as the user the mail goes to (`AsUser`): `UpdatesFor` and `NewsAll` for the tasks (the rule of Updates), `WatchNewsFor` for the pages (the rule of the count), `GuideShown` for the wiki's guide, `MineFilter` for what is due, `OpenWhole`, `RecentUpdates` and `SeesUnreadTasks` for the line that some couldn't be read; nothing in it that they don't see, and nothing of a task or page they see no longer.
While the mails go out Zonewiki doesn't exit for being idle (`DigestsRunning`, `idleLongEnough`).
After each look the loop leaves `.zone/wake` as `nextWake` says (`WriteWake`); a change to the settings has it look at once (`kickDigests`), and a user's change of which mail they get writes the file itself (`SetMineParams`).
A mail that fails is in Zonewiki's log, and not sent again.

### What you have seen

What you have seen is yours, not the task's (`go/internal/tasks/taskseen.go`): a look is kept in Zonewiki's folder, `.zone/seen/<user>.json` (`{"<task id>": {"at": "2026-11-15T09:30", "after": "…", "comment": "…"}}`: when, which entry of the task's history was its last then, since a history's times are to the minute and what happens after a look within its minute is news, and the last comment it saw), out of git, one look a user and task.
A file that can't be read is no looks and is never written over: it is read again at your next look, and no look is kept until it reads. A look, or one taken back, that can't be written doesn't count either: what is in memory is what the file says (`setLook` changes a copy). The log says either once, not at every look, until it goes through. One that isn't JSON (a write a crash cut off) is written anew. Where the folder can't be listed, each user's file is read at their own next look; until then, or a restart, their old news shows as new and nobody sees that they have seen a task.
A look keeps the one it took the place of (`before`; an empty one where there was none), which is what taking it back restores (`unseeTask`, the `seen` that is false: Mark unread and Undo on Updates); a look taken back can't be taken back again.
It writes no task file, makes no commit and changes no list's word: nobody's list loads again because someone looked, and no reader is a commit's author.
The news' rule reads the looks with the task's history (`historyWithSeen`), and the API answers them there as `seen` entries, so a task's History has them; a history a client sends back (an undo) is kept without them (`sentHistory`).
Once a file names over 300 tasks, a look takes those out that are known to have no news anymore: closed for two months, or gone (`withoutNews`).
A task that can't be read or seen just now (its file unreadable, its space closed) keeps its look, or everything on it would be new again afterwards; and while a task file can't be read, a closed space's too, no task counts as gone. The file stays over 300 where that leaves it there.
Lost with Zonewiki's folder, tasks show their news again and nothing else happens.
A `seen` entry in a task's own file (written by hand) is none: looks are only those in `.zone/seen/`.

## Importance

A task is of **high**, **normal** or **low** importance (`importance`, Task fields); normal is what a task is unless something says otherwise, and says nothing anywhere.

On a card it is a mark before the title, on its line (`importanceMark` in `js/taskutil.js`, `.task-importance`): **!** in a warm red for high, **↓** in grey for low, whose title also steps back (lighter, not bold).
Normal shows nothing.
It marks, it doesn't sort: no order changes with it.
The manual order is where a task's rank is; importance says what must not be forgotten, or what may wait, wherever the task stands.

| Where | How |
|-------|-----|
| The edit modal | Importance: High, Normal, Low, after the dates |
| A task's ⋯ menu | **Importance…**, which shows the three levels in the menu's place, the task's own ticked |
| The keyboard | **i** on the selected task or tasks (`setImportance` in `js/taskselect.js`: one task by `PUT`, several by `batch-update`) |
| A new task's title | `!`, `!low` (Quick-add) |
| The filter | `!high` (or `!`) and `!low` |
| The API | `importance` in `POST`/`PUT /api/tasks` and `batch-update`: `"high"`, `"low"`, or `"normal"`, `""` or `null` for normal; anything else is 400 "importance must be high, normal or low" |
| Assistants (MCP) | `create_task` and `update_task` take `importance`, and a task's line of facts says "importance: high" (or low) |

The ⋯ menu and **i** come with one undo, as every quick action does (Notices and undo): the toast ("High importance", "3 tasks of low importance") and Ctrl+Z give each task its importance back; tasks of that importance already are left alone.

A file edited by hand is read leniently (`CleanImportance`: case and spaces aside, anything else is normal).
A recurring task's next occurrence keeps it; so does an export.

## Keep tasks

A task with `keep: true` is never archived: ticking it off means "done for now, back to the pool".
It suits a shopping list used with the task app's views: Open is the catalogue of staples, starting items today puts them on a Today tab (the actual shopping list; **Add a tab…** in a tab's menu adds one: Adding a tab), and ticking one off sends it back to Open.
Cards mark keep tasks with ⟲ (`.task-keep`).
A list's setting Keep tasks (`keep`, List settings…) makes new tasks there keep tasks.

Completing a keep task (`keepDone`, in `PUT` and in `batch-complete`) clears its start date and its deadline, and sets `last_done` to today; it stays in the open tasks' file with the same id, tags, description and place in Open's order, and Closed stays empty.
Closed can't reopen it: unticking its card, while it still shows ticked (Completing a task), puts back the fields the done changed (`undoOfClosing`), and so does the Undo of several completed at once.
**Won't do** retires a staple.
Keep and Repeat both say what happens after done, so they exclude each other: `keep` clears `recurrence`, and the edit modal doesn't offer Repeat while "Keep after done" is checked (a Repeat that shows is off, and the line under the fields says "A keep task does not repeat.").

## Lists

**A list is a place a task is in; a tag sorts tasks.** A task is in exactly one list and has any number of tags.
Five sentences say all of it:

1. A task is in one list.
2. A list is in a place, as a page is: yours alone (private), a group's, or everyone's (shared); everyone has one list built in, the **Inbox**, where a new task goes unless it is made in a list or names one.
3. A shared task can be assigned to one person who sees it.
4. **My tasks** is what is yours: the tasks in your own lists, and the shared tasks assigned to you (and, where you choose it, a shared list's unassigned ones).
5. A pin is a shortcut: a pill in your list switcher.

A list has a name, an entry in the list switcher with its counts (below), settings of its own (the tab it opens on, whether new tasks are keep tasks …), tabs of its own, and a place: a private list and the tasks in it are yours alone, a group's its members', a shared one everyone's.
You make one with **New list…** on the Tasks page (or in the dialog that moves tasks to a list, or in a task's List field), put a task in it with the **List** field of its dialog (or **Move to list…**), and show it on any page with `[[tasks: list=<name>]]`.
A page shows a list; it doesn't make one: editing the embed away, or deleting the page, changes nothing of the list, and a list is deleted only by **Delete…**, which asks where its tasks go.
Tags go across lists: `[[tasks: tag=sam]]` on Sam's page shows every task tagged so, whatever list it is in.

### Making a list

**New list…** (`#list-new-dialog`; `POST /tasks/new-list`, `CreateListOp` in `go/internal/tasks/tasklists.go`) asks for the list's name and makes it: an entry in the registry, in one commit (`Create list #shop`).
A name can't hold `[ ] , | = / "`, a backslash, a control character or a lock sign (`checkListName`, List names; a space or line break becomes `-`).
No page is written.
The dialog has **For**: which space the list is for, **of the spaces you write in**, each asked of its place (`newListPlaces`: `MayPutAt`, never the account's role): **The main space: its members see it** (the main space's title instead where one is set and you are in it: `MainLabel`), each other space you are in and write in, by its title ("Recipes (recipes): its members see it": A group's lists), **Only you** (a list of your own), and each of your private spaces besides the personal one where you may make a list, as the Private menu names it, "🔒 Journal: only you" (`private:<space>`; `NewListPrivateSpaces`: `PrivateSpaces`, so none to a connection not given Private and none whose file is gone or can't be read, each asked as `CreateListOp` asks, `newListOwner` and `MayPutAt`; never another user's space).
A space you aren't in, or only read, is never offered, nor named: the For that names one is refused as one there is none of.
**It starts on the space of the view it is opened from** (`newListFor`): on the Tasks page of a space's list that space, in an embed on a page of a space the page's space (`data-list-for`), Discuss… the page's; otherwise the main space if you write there, else your own. In the List field of a private task (not one assigned to someone else, which needs a shared list) and in the dialog that moves only private tasks it starts on your own, **Only you** (in the List field of a task in a private space's list, and in the dialog that moves private tasks all in one private space's lists, that space, `private:<space>`): nothing is shared by not looking.
A private space's list's view and a page of a private space start on that space (`listFor`, `homeFor`: `private/<space>` is `private:<space>`); a shared task can't choose your own or any of your private spaces (`privateFor` in `js/taskutil.js`).
Back from a refusal the dialog reads For as `CreateListOp` takes it (`newListPlace`), so a name taken in a private space is refused as taken there ("There is a list #todo already"), never checked against your own lists.
In the browser an address is taken apart as the server does (`listParts` in `tasks-core.js`, `ParseListAddress`, both run through `go/testdata/address_cases.json`): cleaned as a list's name, `private/<space>/<name>` strictly in three parts with a middle part a private space can be called, as typed but for ASCII case, every other at its first slash, never its last; a private space's list reads "Journal / todo" (`listLabel`).
Every door that makes a list has it, the same choices and the same start: the Tasks page's New list…, the List field's (Fields), the move dialog's (`#new-list-for`, The move dialog), Discuss…'s (Discussing a page); **Create the list #<address>** under a missing embed makes the list the address names (A list that isn't there).
Then the list opens (`/tasks?list=<name>`).
Nothing else changes by it: new tasks still go to the Inbox, and the tasks there stay.

**The new list is pinned for you**, last (until you have chosen, with the lists that have a line: Pins), so it is a pill at once and not out of sight under More: in the list's commit where the pin is in the list's own registry; for a list of a space, the pin is in your own registry, committed right after the list's as Zonewiki's (`Pin a new list`), as no commit holds files of a space only some of its readers see (`listFilesApart` in `go/internal/tasks/tasklists.go`, `LandApart` in `placelanding.go`).
A stop between the two leaves the pin written but not committed, in effect as it is read; the next commit of your registry takes it along.
Undo takes neither commit: a registry is no change it undoes.
(`pin=0` in the form leaves the list unpinned; no dialog sends it.)
An assistant makes a list with `create_task_list`, the same operation: once its user has a pin, the list is pinned for them, last (not for a connection that isn't given its user's private place: the pin is kept with their own lists).

Refused, back in the dialog with the reason: no name, a name with a character lists don't take (List names), a list you already see ("There is a list #shop already"), `general` or a name that looks the same in a space you don't own (The list general; `POST /api/tasks/lists` and `create_task_list` answer it as a 400).
A tag of that name is a tag: making a list takes no task into it.
Under an embed of a list that isn't there, **Create the list #<name>** does the same.

### List names

A list's name (`CleanList`, `checkListName`) is one word, lowercase, spaces `-`, a leading `#` dropped, at most 60 bytes, none of `[ ] , | = / "`, a backtick or a line break (they mean something in an embed or a ref).
No list can be called `inbox` or `none`, which name the Inbox (below), nor `mine` or `all`, which name My tasks and All tasks (Task list embed); `CheckListName` refuses them as a new name, a rename's or a move's.
No name holds a lock sign (🔒, 🔓, 🔏 or 🔐, `mdtext.HasLockSign`), which marks what only one person sees: New list… and Rename… refuse it, a private list's too, as that one can be made shared, and **Make shared…** and **Who sees…** (an assistant's move too) bring no list that has one from before to other people (`broughtNameRefused`): rename it first.
Where it is, a list that has one already, made before, written by hand or brought by `zonewiki import`, stays as it is and is used as any other until it is renamed.
Where a registry holds a list under `inbox`, `none`, `mine` or `all` all the same (written by hand), for who sees it the name is the list, as with `inbox`.
`general` (or a name that looks the same) is given to a list by whoever may make or manage lists there, but the list is its space's owners' then (The list general, below).
A new name is kept composed (NFC: `café` typed with a combining accent is the `café` of a keyboard that has é).
**A name is unique in its space, not across the wiki** (`regTaken`), and so is its look: names that are one in their compatibility form, in lower case (NFKC, `listNameKey`: a full-width `ｔｅａｍ` is `team`, `ﬁ` is `fi`), are one name, so New list…, a rename, Make shared… or Who sees… refuses a name that looks like a list's of the space it is or goes to ("There is a list #team already").
In every other space the name is free: the main space, a made space and your personal space can each have a `todo`, and a refused name never says that a list is in a space you don't see.

### A list's address

A list is named with its space by a slash (`ListAddress`, `taskaddress.go`): that is its **address**, how it is named in URLs, pins, embeds, the filter, the API's and the tools' `list` and the browser.

| Written | Means |
|---------|-------|
| `todo` | the list `todo` of the space it is read in: on a page that space's (an embed's `list=` and a `list:` in its filter, `ListOnPage`); where there is no page (the Tasks page, `/tasks?list=`, the API, a tool, a pin, the Tasks page's filter) the main space's |
| `recipes/todo` | the list `todo` of the space `recipes` |
| `private/todo` | the list `todo` of your personal space |
| `private/journal/todo` | the list `todo` of your private space `journal`: strictly three parts, the middle one a private space's name (`privateSpaceAddress`); anything else after `private/` is cut at its first slash as ever, a name no list has |
| `main/todo` | the list `todo` of the main space |

A plain name never falls back to a list of another space: what a name means doesn't depend on which other lists there are (`ResolveListIn`).
A list of a space you aren't in is no list: its address says what a name no list has says.
`private/<space>/` is always the reader's own private space of that name, so another user's, a space removed or whose file can't be read, and any to a connection not given Private are no list alike: the lists are only those of the owners the store reads for the asker (`listRegistries`, `Store.Owners`), and the space a word names is seen only where `SeesTasksAt` says so (`ListSpaceOwner`).
An address is matched in any ASCII case (`Private/Journal/todo` is `private/journal/todo`), but a space's name that cleaning (`CleanList`) changed in more than that (`private/my journal/todo`) names no private space.
Where there is no page a list is written as `ListRef` writes it (`ListInfo.Ref`, the keys of `TaskLists(user)`): the main space's by its name, your own as `private/<name>`, a private space's as `private/<space>/<name>`, a space's as `<space>/<name>`; a page writes its own space's by its name and the main space's from another space as `main/<name>` (`ListRefOn`).
A task's `list` in its file is the list's name, its folder says the space (A task's list); the API's task says the address.
A wiki from before addresses has the names on its pages and in its pins rewritten into addresses at its upgrade to spaces, each into the one that names to every reader what it named before (The task lists' names in `docs/spec/deployment.md`).

**The Tasks page shows every list but the main space's with its space**, where a person reads it: a task's list on its card in a view of several lists, the List field, the dialog that moves tasks, the pills, More and the sidebar, a list's heading, the notices and tooltips say the space's title before its name, "Recipes / todo", and your own "Private / todo", with the space's name where two of your spaces have one title, "Private (home) / todo" (`MarkLabelTo`; `listLabel` in `js/tasklistrules.js`, `Server.listLabel`); the main space's is its name alone.
So two lists of one name in different spaces read apart everywhere, and as you see the list, the space it names is one you are in.
Where a list is typed or linked it is its address (`/tasks?list=recipes/todo`, `list:recipes/todo`).
The pickers offer the main space's lists first, then the others by space and name.

### A list that isn't there

An embed of a list that isn't there (`noListHTML`, `tasks_no_list`; also `/tasks?list=<address>`) shows in the app's place a line, "There is no list #<address>.", and **Create the list #<address>** with a link to the tasks tagged with its name (`/tasks?tag=<name>`).
The button makes the list the address names there (`NewListAt`): a plain name in the page's space (on the Tasks page the main space's), `recipes/<name>` in recipes, `private/<name>` in your personal space, `main/<name>` in the main space, so the embed then shows it.
It is there only for who may make that list (asked of the place: `CheckNewList`); to who may not, or whose address names a space they aren't in, the line is the one a space there is none of gets, with no button.
While the lists of the space the address names can't be read, the list may be there: who sees that space reads the line of the task lists instead (What each view offers), with no button, and `/tasks?list=` is refused (`listsUnread`); who doesn't reads that there is no such list, as always.
Nothing else on the page changes.

### Private lists

A list is private (yours alone), a space's, or the main space's: whoever sees a list sees its tasks.
**Private and shared are said of lists, not of tasks** (Private tasks in `docs/spec/users.md`): a task in a private list, or in your Inbox, is yours alone and is kept in your files; a task in a group's list or an everyone's one is shared.
**A shared task is always in a list**: there is no place that is everyone's and nobody's.
A new task may start in any list.

**A shared task never goes into a private list nor into an Inbox** ("A shared task stays shared": others have seen it), by any route or tool.
**A private task leaves for a shared list** as any task leaves its space: asked first, who will see it (Moving a task or a list to another space); its History then says `shared` and `listed`.
Out of a private list into your Inbox, or the other way, it stays private, and nothing is asked.
A private list can be made shared with **Make shared…** (Making a list shared), its tasks with it; a shared one never private.

Every reader asks `CanSeeList` (through `TaskLists(user)`, which gives only the lists a user sees), every write to a list or to a task in it `CanWriteList` (`go/internal/access/taskaccess.go`): whoever sees a list and may write tasks changes its tasks, and the list itself (its name, its settings, deleting it) is its owners' and its space's owners' (`CanManageList`; Who manages a list).

### A group's lists

A shared list is everyone's or a group's, as a page is (Group pages in `docs/spec/users.md`): **a group's list is kept in the group's folder** (`<group>/_tasks/`: its registry `lists.json` and a folder per list, as `_tasks/` holds the shared ones; a group's folder being a space whose member list names the group), so who sees it and its tasks is whom that list takes in, by the one rule for places (`OwnerPlace` in `go/internal/access/place.go`, `Sees` in `go/internal/access/membership.go`): a group made of groups (`@product` for who is in dev or in design: Groups in `docs/spec/users.md`) counts as it does for pages.

Its members see the list and its tasks, and change them.
To anyone else it is no list, as another user's private list is: no pill, no entry under More, no task of it in All tasks, My tasks, a tag's view, the counts, search, Linked tasks, a `[[task:…]]` chip, an export, the history, or an assistant's answers; its address (`/tasks?list=<name>`) and an embed of it say what they say of a name no list has, and a write that names it or one of its tasks finds nothing.
An admin is no member by being admin, as an admin sees no private page; they can put themselves on the space's member list or in a group it names, which its members see where its row on Spaces unfolds (Making and managing a space in `docs/spec/users.md`).
A wiki not named yet has no group: a group's folder is no one's then, and nobody reads its lists (`SeesTasksAt`).

#### Making a group's list

You make one with **New list…** (For: a group you are in; an assistant's `create_task_list` with `space`), and its owners move it with **Change…** beside Who sees it in its settings (`#list-for-dialog`, `POST /tasks/list-for` with `for`: `group:<g>` or empty for everyone; `SetListPlaceOp`): to everyone, or to another group of theirs, its entry to that place's registry and its tasks' files to that place's folder, in one commit ("Move list #hiring to the group hiring", "… to everyone").
A group is offered only to who is in it (`cleanGroup`): a list they moved elsewhere they wouldn't see.
A private list goes to a group with **Make shared…**, whose For offers your groups beside everyone (`ShareListOp`), never through everyone on the way.
Change… and Make shared… offer only the spaces you write in (`SpacesWritten`): neither a space you read alone nor the main space when you only read it; nor does Delete… offer a list you only read to take the tasks.
**What names a moved list follows it as a rename does** (Renaming a list; `MoveListTo`, the same plan, `newListPlan`): the `list=` of embeds and the `?list=` of links on pages and in tasks' text, and the pins, become its address there (`dev/todo` becomes `ops/todo`, a plain `todo` on a page of ops), only where every reader sees it there, and in the mover's personal space; elsewhere the old address stays and names no list. A shared guide where it would follow keeps the old address when an assistant moves the list, and the assistant is told so of those its user sees, as after a rename (`GuideLeft`). The list's own tasks go with it, so their text is read where it goes and names it there, in the move's own write (`ownTextMoved`), never before it: the history of the space it leaves holds it as it was there, and no file of the space it leaves names its new place.
Nothing is written before the landings, as for a rename: the move itself lands first, by the mover (both registries, its tasks moved, the pages and tasks re-pointed in the space it goes to that the mover writes: `landListPlace`), a commit in the space it goes to, then one in the space it leaves (How a move between two spaces is made in `docs/spec/spaces.md`); then each other space lands in one landing of Zonewiki's (`Re-point links and pins to a moved list`, `LandApart`), the mover's personal space and the re-pointed text of the space it leaves too, each file expecting the read it was planned from.
Refused before its own landing (a hand edit since, a file that can't be read or written), the move leaves nothing anywhere: the list stays where it was and no space names its address there (`TestAMoveRefusedAtItsOwnLandingLandsNoOtherPlace`, `TestAMoveWhoseRePointingFailsMovesNothing`); a store's failure is said as the lists not saved, never in the store's words.
Where it stops with the list in both places (`ErrListMoveInPart`, `TestListMoveMadeInPartNotSaved`), who follows the list, its pins and what names it elsewhere stay with the original.
Once it is made, its last commit failed or not, who followed it and sees it there follows it there, and the other spaces land after it; one of them refused keeps the old address there alone, said in part only to who sees that space (`TestAMoveWithAnotherPlaceRefusedFollowsTheList`); either way a space's text names only what every reader of it sees.
My tasks' settings name no list, so nothing there changes.

A list doesn't move to a place that has a list of its name, or one that looks the same ("There is a list #plans in the main space already. To make the two one, delete this one and move its tasks there."), a `general` too: two lists are never made one; the dialog's check refuses it as the move does.
A place's `general` moves as any list; the next task of that place that loses its list makes it a new one (The list general, below).
A move to another space asks first, always (Moving a task or a list to another space): the dialog comes back with the question, "the list “hiring” will be seen by everyone and admins (the main space). Now @hiring sees it. New to it: bob and dana." (`for_to`, the place alone, from which the page puts the question again; a hidden `confirm`, the place and the question's digest, `shared.ConfirmValue`); Save again moves it, unless the question changed since (a member list, a task added to the list), which asks again.
Tasks given to someone who doesn't see the list there keep their names and count as no one's (Assigning in a group's list), as do those given to someone who only reads there, whom the question names (Moving a task or a list to another space).

#### Assigning in a group's list

Its tasks are given only to the members who write in its space, not to one who reads it alone (`ApplyAssignee`, `WritesIn`: "bob isn't in the space hiring: a task of its list #hiring is given to one of its members", "bob only reads the space hiring: a task of its list #hiring is given to one who writes there"): Assign…, the Assignee field and the title's `@name` offer them (`members` in the lists a page carries, `listMembers`, `assignableIn` in `js/tasklistrules.js`; and `writers` with the people, `WritersSaid` in `go/internal/access/membership.go`, `writesIn` in `tasks-core.js`: for each space where some only read, who writes there, of those who can be given tasks at all, said by the smaller of the two sets, so a page carries it once per space; for the main space, whose lists carry no `members`, also where someone who can be given tasks isn't in it, and then always by who writes there). The Assignee field, its struck-through name and the List field's choices say why in the server's words (`TasksCore.notWriterWhy`: "bob isn't in the space hiring", "bob only reads the space hiring"); of a main space whose readers the page isn't told, where the two can't be told apart, "bob doesn't write in the space Wiki". A mention of anyone who doesn't see the list is text: no news, no mail; one who reads it alone is mentioned and told.

Who no longer writes in the list's space no longer has its tasks (`AssigneeGone` in `go/internal/tasks/tasksyntax.go`, `TasksCore.assigneeGone` with `people.members` and `people.writers`): someone who left the group, a list moved to a group they aren't in, a member who reads the space alone now. A closed or archived space's tasks stay whose they were; a closed space's are seen by no one until it is reopened.
The task keeps the name and **counts as no one's**, in nobody's My tasks (nor its due count, nor the morning mail's due items: `MineFilter`, `TasksCore.inMine`), as the task of someone who can no longer be given tasks does: the name struck through on the card ("Assigned to bob, who doesn't see this list anymore: it counts as no one's", or, where he is still among the list's members or it names none, why as the dialog says it, "bob only reads the space hiring, whose list it is: the task counts as no one's": `TasksCore.notWriterWhy`) and in the dialog, under Unassigned By person, in the list's "N unassigned", found by `@none` and still by `@bob`, said so to an assistant; so it comes up where the team looks for what nobody has, and is handed on.
Nor is it news to them as the one who has it: no "gave it to you" in their Updates or its count, no comment's mail as its assignee (in `go/internal/tasks/taskfields.go` `toldRoles`, which `NewsFor` asks of its reader alone, and `TaskAsTold`, what the comment's mail reads, by the same rule); a mention still reaches them.
Nobody is unassigned by it: back in the group, their tasks are theirs as before.
(A name kept on a task its bearer can't see, and shown as theirs, would be a task that looks taken care of and isn't.)

### Moving a task or a list to another space

**A task or a list moves to another space as a page does** (Moving a page to another space in `docs/spec/users.md`): by whoever writes in both spaces (a list: who manages it, Who manages a list), **asked first, always**, with who will see it and who no longer will, in the page question's words (`spaceMoveQuestion` in `go/internal/shared/movequestions.go`, the sentence `crossingSaid` shares with pages):

| The move | The question |
|----------|--------------|
| to fewer people | "carol and vera will no longer see “Sow”, moved out of the main space: in garden, alice and bob see it." |
| to more | "“Sow” will be seen by everyone and admins (the main space). Now alice and bob see it. New to it: carol and vera." |
| some lose it, others gain it | "bob will no longer see “Sow”, moved out of garden, and carol will: in yard, alice and carol see it." |
| the same people | "“Sow” moves to wide, and the same people see it there: everyone sees it, as everyone and admins see it now." |
| out of your personal space | "“Sow” will be seen by everyone and admins (the main space). Now alice sees it. New to it: bob, carol and vera." |

A list is named "the list “beds”", the tasks Delete… moves "every task of “mine”".
Who only reads the space it goes to counts among who sees it there, so is neither who loses it nor who gains it on that account; but a task is given only to who writes in its space, so where what moves is given to someone who only reads there, the question says so after its sentence (`ReadersAmong`): "In yard, carol can only read: tasks given to them will count as no one's." Who isn't in that space at all is named among who loses it.
Within one space it asks nothing.
There is no further rule for a move to fewer people: who made the task, an admin or a space's owner moves it as anyone who writes in both spaces does.
Into a personal space nothing moves (a shared task stays shared); a space the mover isn't in, a closed one (but to who may reopen it, who is told it is closed) and one that doesn't exist answer alike ("No list #…" for a task, "You aren't in a space called …" for a list), with a yes or without.
Both are held where a write sets a task's list (`applyList` in `go/internal/tasks/taskfields.go`): a shared task put into a private list or the Inbox is refused, and a private task leaves for a shared list only with the yes to the question (`confirm`); an assistant's `share`, the yes before the question, is refused.

**The yes is to that move alone** (`AskError`, `ConfirmValue`): the address of the list it goes to, `#`, and a digest of the question, what moves (the task's id, the list's address and the ids of the tasks it takes along, where they go), who gains and who loses it, by name, and both member lists with their roles.
A yes to one task is none to another, one to a list none to another list, and a member list or a task added since asks again.
The API answers a move without its yes 409 `{"error": the question, "confirm": the yes}` (`PUT /api/tasks/<id>`, `batch-update`), and the same write with `confirm` moves it; an assistant is told the question in the refusal of its first try and passes `confirm` with the second (`update_task`, `rename_task_list`); the dialogs come back with the question and send the yes (Who sees…, Make shared…, Delete…).

**A move between spaces is a write of its own**: beside the undo of a comment's delete it is refused, so the space's history holds the task as it was there before the move; a `batch-update` names each task once for the same reason.
Other fields may change in the same write, and **the move is said first**: the commit reads "Move task to another space" ("… and complete task" where it closes it too; "Move tasks to another space" for a batch; `MovedMessage`), and the task's History "Moved to another space" (`moved`; "Made shared" for a private task's), neither naming a space, as both spaces read them.
**An undo doesn't move a task between spaces** ("The task … was in another space: move it back instead, which asks first."), as an undo of a page's move doesn't.
Between your personal space's lists and Inbox and your private spaces' lists it does where the SQLite store keeps them, in one version: all of them are yours alone, and the undo asks of both as any write does (`MayUndoTask`). With a repository for each, such a move is two commits like any other, and neither is undone alone (What can be undone in `docs/spec/rendering.md`).

**In the browser the question is the server's**: every write that moves a task (the move dialog, a drop on a list's section By list, the edit dialog's List, giving private tasks to someone) goes out without a yes, and its 409 puts the question in "Move it to another space?" (`#task-share-modal`, `confirmMove` in `js/taskmenu.js`, the words as text: a space's title is its owner's free text), Yes sends the write again with it (`askedWrite` in `js/taskutil.js`); several tasks moved at once are asked one by one, Cancel moves none.
Before that, the move dialog's row says "more people will see it" or "fewer people will see it" (`widens`, `narrows` in `js/tasklistrules.js`), the edit dialog's line "Who is in the main space will see and change this task. Now only the members of the space hiring do." or who will no longer see it.
That more people will see it goes by the lists' addresses, so it is said too where the space's lists couldn't be read for the page; who will no longer see it can't be told there, and is left to the server's question.

#### What the space a task left keeps

**A task or a list that moves to another space is gone from the space it left**: the mover writes in both and was asked first, and nothing of it stays there but its history: Changes shows the move ("Move task to another space"), and the commit before it holds the task as it was there.
The space it left can't take it back; a move back is a move, asked again.
A `_tasks/movedout.json` that an earlier Zonewiki wrote there at each move is left on disk as it is: no write, route or tool reads it.

#### How a group's list shows

The heading says it: people beside the list's name, "The group hiring's list: only its members see it and its tasks (anna, bo, …)", the sign a group's page has (the lock is what is yours alone: a private list).
Its pill and its entry under More carry the people icon and say whose it is (`TaskPlace.Group`; their tooltips add "(the space Hiring's: only its members see it)", by the space's title), a task's list chip on a card reads "Hiring / plans" after the people, and its tooltip names its members.

It is pinned like any other list: for who made it, and for anyone else once they pin it; until then it is first under More and in the sidebar, among **Your lists**.

#### How a group's list is kept

Who sees a task is decided by where it is kept (Storage): a group's lists and tasks are the task store's owner `@<group>` (`taskmodel.SpaceOwner`, `Store.Dir`), whose files are in the group's folder, and the store reads and writes a user's groups' files with theirs (`Store.Owners`, through `Places`: `taskPlaces`, the made spaces the asker is in, as in `SpacesFor`), so a reader never sees, and a write never touches, the files of a group its user isn't in (a task of such a group in a write is refused by the store itself, `byOwner`).
A private space's tasks are the owner `<user>/<space>` (`taskmodel.PrivateSpaceOwner`), whose files are in the space's folder, `~/<user>/<space>/_tasks/` (`OwnerFolder`, read back by `FolderOwner`), never in its user's personal `_tasks/`; the store reads them with the user's own (`Store.Owners`, through `Places` too: the spaces whose file is there and read under the settings the request runs under, for a user who has their Private, so a connection not given it has none), and the place they are kept in is the private space's, seen by its user alone (`OwnerPlace`); a space whose file is gone or can't be read is no one's (`SeesTasksAt`; Remove closes its lists so, A private space removed in `docs/spec/spaces.md`), its files left as they are, and no one writes its tasks (`MayWriteTasksAt`).
Its lists are its user's alone, by `private/<space>/<name>` (A list's address), and a plain list name on a page of the space means the space's own list (`Place.ListsOwner`), its user's own being `private/<name>` there; where the space's file is gone or can't be read (or its user's space files, or the folder of all space files, can't be listed) its folder is no one's and its plain names name no list, never the personal space's (`ListsOwnerAt`).
Its user makes one by New list…'s For `private:<space>` (the routes' and the task API's `for`), `create_task_list`'s `space` `private/<space>` and the button under an embed of a plain name no list has on its pages (`NewListAt`); each is `CreateListOp` with `private` and the space's name (`newListOwner`), which takes only a space of the asker's whose file is there (`ListSpaceOwner`): any other name, another's space, a removed one or one whose file can't be read, is refused alike ("You have no private space called journal"), never made among the personal lists instead; a connection not given Private is refused as it is for any private list (`msgNoPrivate`), before any space is looked at, so its answer doesn't change by the name either.
Its tasks are their user's own as the personal ones are: no assignee, no followers, no mail or news to anyone (each asks `Task.Private`), in My tasks, `me` to their user (`assigneeIs`: their place is the asker's own), and a rename of a tag of theirs reaches them (`TagOwners`); a shared task never goes into its lists ("A shared task stays shared").
What holds every user's tasks (the search index, a task found by its id) asks `CanSeeTask`, which asks the task's place (`OwnerPlace`); `CanSeePath` hides the group's folder in the history, as it hides its pages.
A group's rename or end moves nothing: the space keeps its name, folder, lists and tasks (A group renamed in `docs/spec/users.md`); a space's lists and its tasks in no list close with it, seen by no one until it is reopened (A space closed in `docs/spec/users.md`).

In search its tasks have the group's own index, as its pages have (`PlaceOfDoc` in `go/internal/search/searchindex.go`; Who searches what in `docs/spec/search.md`): they are in no index but its members', so their words, counts and lengths take part in no one else's ranking and a typo of a word only the group has suggests nothing to anyone else.

A commit about it that writes what everyone sees too (a list moved into the group writes the shared registry) is told in Zonewiki's words, "Change tasks", to who doesn't see the space's file it wrote (What a commit says to whom in `docs/spec/rendering.md`).
**A list's name reads as written** in any other message and in a source, to every reader: whoever writes `#hiring` on a page's commit says it to who reads that page.
The tasks' word leaves it out for anyone else (`Store.Word(who, …)`): a write to it doesn't make their browser load its lists again.

### Who manages a list

**A shared list has owners** (everyone's or a group's; `"owners": ["anna"]` in its entry, `List.Owners` in package `taskfiles`, `ListInfo.Owners`): who made it, with **New list…** or by making a private list shared.
**Its owners and its space's owners manage the list**: rename it, delete it, set its settings (`CanManageList` in `go/internal/access/taskaccess.go`, its space's owners `OwnsTasksAt`; `listForManage` in the operations).
A space's owners are those its member list makes owners (`OwnedBy`: a user named, through a group, or `admins`), as a connection's limits let them; the main space's first list says `everyone:writes, admins:owns`, so there the admins own it.
An admin is no owner of a space by being an admin: a list of a space an admin isn't in is no list to them, and a space whose owning entries take in no one is an admin's to hand on (Making and managing a space in `docs/spec/users.md`), not everyone's to manage.
**Everyone else who may write tasks changes its tasks and leaves the list as it is** (`CanWriteList`): its List settings… have no Rename…, Delete… or settings of the list for them, only what is their own (Settings), and the routes and tools answer 403, "#ops is bob's list: its tasks are yours to change, the list itself (its name, its settings, deleting it) is theirs and its space's owners'."
Among a hundred people a list isn't everyone's to rename or delete.
A list from before owners has none: it is its space's owners' ("#old is changed by the owners of its space …"), and so is every list called `general`, however it was made or came by its name (The list general, below).
A private list is its user's.

| Action | Who may | In the browser | Route | MCP tool |
|--------|---------|----------------|-------|----------|
| Make a list | whoever may write tasks | New list… (the Tasks page's ⋯ menu, the List field, the move dialog), Create the list #<name> | `POST /tasks/new-list`; `POST /api/tasks/lists` (the List field and the move dialog) | `create_task_list` (with `space`) |
| Rename it | its owners and its space's owners (a private list: its user) | List settings…, Rename… | `POST /tasks/rename-list` | `rename_task_list` |
| Delete it | its owners and its space's owners (a private list: its user) | List settings…, Delete… | `POST /tasks/delete-list` | — |
| Change its settings | its owners and its space's owners (a private list: its user) | List settings… | `POST /api/tasks/settings` (`{list, set}`) | — |
| Move it to everyone or a group | who manages a shared list and writes in that group's space | List settings…, Change… beside Who sees it | `POST /tasks/list-for` | `rename_task_list` with a `new_name` that names the space (`recipes/todo`) |
| Make it shared | a private list's user | List settings…, Make shared… (everyone, or a group of theirs) | `POST /tasks/share-list` | `rename_task_list` with a `new_name` that names the space (`recipes/todo`) |
| Pin or unpin it, for yourself | whoever sees it and may write tasks | List settings…, Pinned, or the sidebar's menu and edit mode (Pins) | `POST /tasks/pin-list` (`pin`: `1`, `first`, `0`) | — (`create_task_list` pins the list it makes) |
| Show its unassigned tasks in your My tasks (a shared or group's list) | whoever sees it and has My tasks | List settings…, Show its unassigned tasks in My tasks | `POST /tasks/mine-unassigned` (`show`: `1`, `0`) | — |
| Follow it, for yourself (a shared or group's list) | whoever sees it and may write tasks | List settings…, Follow this list | `POST /tasks/follow-list` (`follow`: `1`, `0`) | `watch_page` with `#name` |
| Reorder the pins | whoever may write tasks | dragging the pills, or the rows of the sidebar's edit mode | `POST /tasks/pin-order` | — |
| Change its tasks | whoever sees it and may write tasks (`CanWriteList`) | the task app | `/api/tasks…` | `create_task`, `update_task` |

A viewer does none of these.

#### The Tasks page's ⋯ menu

The ⋯ beside the heading of `/tasks` (`.page-menu-btn`, on every view of it; the page's ⋯ menu, `#page-menu`, with `js/pagemenu.js`) is the page's one such menu: the toolbar's ⋯ is not shown on this page.

| Item | Where |
|------|-------|
| **List settings…** | first, where the view has settings (Settings); a list's name, who sees it, following it and Delete… are in there |
| **Use everyone's tabs** | while you have tabs of your own on All tasks or a list (Saving and editing tabs) |
| **New list…** | every view, for who may write tasks |
| **Rename tag…** | a tag's view, `/tasks?tag=<tag>` (Renaming a tag), for who may write tasks |
| **Export tasks**, **Import tasks…** | last: Export for whoever sees the tasks, Import for who may write them (Export and import) |

The view's own actions (`[data-tasks-action]`) are shown and run by `js/tasksettings.js` where the view has them.
New list… and Rename tag…, as the buttons in a list's settings, open a dialog with a form the server answers (`data-dialog`; a refusal comes back with the message in the dialog).
Not in sharing mode; a viewer's has Export tasks alone (`Menu`, `Write` in `tasksPageView`; none for a name no list has), and the pills don't reorder for them.
The ⋯ of an embed on a wiki page offers the view's own actions only: List settings…, Use everyone's tabs, Export tasks and Import tasks….
The Updates page has **Mark all read** beside its heading (Updates).

#### Renaming a list

**Rename…** (`#list-rename-dialog`; `POST /tasks/rename-list` with `list` and `new_name`; `RenameListOp`) changes in one commit (`Rename list #shop to #food`) the list's name in its registry, the `list` of its tasks (open, closed, archived), the users' pins of it, and where pages and tasks' text name it: the `list=` of `[[tasks: …]]` embeds and the `?list=` of links to `/tasks`.
What of that lies in another space (users' pins in their own registries, pages and tasks of other spaces, your personal space's too, or of the list's that you don't write) is committed right after as Zonewiki's, `Re-point links and pins to a renamed list`, one commit per space (`listFilesApart` in `go/internal/tasks/tasklists.go`, `LandApart` in `go/internal/shared/placelanding.go`), shown only to who sees that space; each commit's `Task:` trailers name only the tasks of its own space it changed.
Nothing is written before the landings (`ApplyListRename`): the list's own space lands in one landing by you, all or none (its pages, its tasks filed into the folder of the new name, its registry), then each other space in one landing of Zonewiki's, each file expecting the read it was planned from, so a hand edit since refuses that landing, never overwritten.
The list's own landing refused (a hand edit since, a tasks file of its space that can't be read), nothing lands anywhere, and no other space names an address no list has (`TestARenameRefusedAtItsOwnLandingLandsNoOtherPlace`); placed, committed or not, who follows the list follows it by its new name, and the other spaces land after it, also where its commit failed (`TestAListRenameNotCommittedStillLandsOtherPlaces`); taken back only in part (`ErrTakeBack`), with the list still in its registry by its old name or that registry unreadable, the other spaces keep the old name, as who follows it does (`TestAListChangeTakenBackInPartKeepsItsFollowersWhereItStands`).
Another space whose landing is refused keeps the old name there, its pins too, and only who sees that space is told it was not saved there (`MadeInPart`: logged in those words; an assistant reads "saved in part", the web says so in a 500: `saidSaved`); a tasks file there that can't be read at its landing is left as it lies, the rest of that space landing (`TestARenameWithAnotherPlaceRefusedFollowsTheNewName`, `TestARenameTellsAnUnreadOtherPlaceOnlyWhereSeen`).
Zonewiki stopped between these landings (a list's move has them too) leaves the old address in the spaces still to come, their pins too: no start finishes them, and nobody is told.
Only what names that list is rewritten, by its address (A list's address): an embed is read in its page's space, a link to `/tasks?list=` (and a pin) as where there is no page, so a plain `todo` on a page of `recipes` is `recipes/todo` and is renamed with it, and the main space's `todo` or another space's stays; the new name keeps the spelling the text had (`main/todo` becomes `main/chores`, `todo` `chores`).
Code stays as written, and so do a tag of that name, `tag=` and `#word` in prose.
An assistant renames a list with `rename_task_list`, the same operation.
A name the list's space has already is refused: two lists become one by deleting one into the other.
**Text names the list anew only where every reader sees it**, as a moved page's links follow (What a move does to links in `docs/spec/spaces.md`; `FollowsInto`, `newListPlan`): on the pages and in the tasks of its own space, of each space whose members all see it (every space, for a list of a main space everyone is in), and in the personal spaces of who sees it, the renamer's too; and the pins of everyone who sees it.
A page or a task of a space some of whose readers don't see the list keeps the old address, which reads as a name no list has, for everyone alike: so no page, diff or commit tells anyone of a list they don't see (a main-space page's `dev/board` stays when dev's `board` becomes `plank`).
A guide keeps its text unless the renamer writes it (an assistant writes no shared one, and is told of those its user sees), and an assistant's connection given less to see renames only where it sees.
A private list's is renamed only in its owner's personal space.
Refused with nothing changed: a tasks file, a registry or a page that can't be read, a listing of the pages that fails or skips a folder it can't go into (`PartPages`, `TestARenameRefusesAFolderItCantList`: the pages there would keep the old address; a page's name on something that is no file, which has no text to rewrite, is left out, as a list shown leaves it out), and a registry changed by hand since it was read (`pendRegistries`).
Only the spaces whose readers all see the list are read for it, so a space that can't be read refuses the rename of those lists alone (of a list of the main space, whose name every space's pages may hold, for everyone).
A page there that its user doesn't see, whose space can't say what is uncommitted or commit it first, keeps the old address, in the log alone: a refusal would tell that a page there names the list (`keepListPages`); the rest of the rename or move is done.
Text not yet in git is committed first (`KeepPendingPages`); where that fails in the list's own space or in one its user sees, the rename or move is refused with nothing changed.

#### Deleting a list

**Delete…** (`#list-delete-dialog`; `POST /tasks/delete-list` with `list`, `to`, `close` and `confirm`; `DeleteListOp`): the list goes, in one commit (`Delete list #shop`; the pins it drops from users' own registries in Zonewiki's `Unpin a deleted list` right after, one per user: `listFilesApart`); **its tasks stay**, open and closed ones, in the list `to` names.
Once the delete is placed, committed or not, nobody follows the list any more, whatever the unpins' landings do (`TestADeleteWithAFailedUnpinLetsGoOfTheList`), nor where the list is gone and only a part after it isn't made, whose pins go too (`TestANewListHasNoFollowersOfTheOneBefore`, `TestAPinOfAListGoneInPartGoes`); taken back only in part (`ErrTakeBack`), with the list still in its registry or that registry unreadable, its pins and who follows it stay (`TestAListChangeTakenBackInPartKeepsItsFollowersWhereItStands`); a store's failure is said as the lists not saved, never in the store's words.
Where its tasks go to another space (another store), the list leaves its registry only after they are in place there (`withRegistries` in `go/internal/taskfiles/writes.go`): refused before that ("The lists have changed since. Reload and try again."), the list is still there with its tasks and a second try deletes it (`TestARefusedDeleteOfAListCanBeTriedAgain`).
Within one space the same order holds in its one landing, so a kill leaves no task on a list that is gone; where `general` is made for its tasks, the registry is written twice, first with `general` and the list still in it, then without the list (`TestARegistryLandsSoThatEveryTaskKeepsAList`, `TestMoveKilledDeletingAListLeavesNoTaskWithoutOne`).
Where it stops or is cut off before the list is taken away, the list stays with its tasks, byte for byte, and the tasks are in both spaces (A move that stopped or was cut off in `docs/spec/spaces.md`); the answer to one that stopped is "The list isn't deleted: its tasks may be in both lists", with why and what to do (`ErrListPartly`, `TestADeleteRefusedPartWayKeepsTheList`, `TestADeleteNotCommittedKeepsFollowersAndPins`).
Who follows the list and the pins of it stay then; a list made, or one renamed or moved to a name, starts without the followers an earlier one of that name left.
Where the list is gone from its registry and a later part didn't land (a task of a third space is filed with the change), the answer to the delete is "The list is gone, but some of its tasks may be in both their old and their new place", with why and what to do (`ErrListGone`, `TestADeleteLeftAfterItsListIsGoneSaysSo`); no address says it.
An empty list whose registry was changed by hand in that moment stays too, and a second try deletes it (`TestAnEmptyListsDeleteBesideAChangedRegistryIsTriedAgain`).
With none named, a private list's go to your Inbox (they stay private); a shared list's to the list `general` of the list's own space, the main space's or a space's, made there for them when there is none (a shared task is always in a list, and it never leaves its space unasked: The list general).
The dialog offers those first: "Your Inbox", "#general" (a space's "#dev/general"), "The Inbox (no list)", then the other lists ("#name (private)", or "(shared)" when deleting a private list; one of another space by its address, "#dev/todo"), those of the list's own space before the others.
`general` itself (or its space's list whose name looks the same) with tasks in it is deleted only with another list named for them, since its tasks would go to itself ("A shared task is always in a list: name the list the tasks of #general go to"); its dialog offers no default but the other lists, and with no other shared list it says "No other shared list".
Into a list of another space by name they go as a move there does, asked first (Moving a task or a list to another space: "every task of “mine” will be seen by …"; `delete_to`, from which the page puts the question again, and a hidden `confirm` naming that list with the question's digest, so a yes counts for it and that question alone); the commit, in the history of who sees that list, names the list that was the space's only to who sees the space's tasks: it wrote the space's files, so anyone else reads it in Zonewiki's words, "Change tasks" (What a commit says to whom in `docs/spec/rendering.md`).

**Close its N open tasks as won't do** (`#list-delete-close`, `close=1`; offered while the list has open tasks, not ticked): for a list that is over, its open tasks are closed undone in the same commit, as Won't do closes one (Closed shows them with "✗ won't do", and they can be reopened from there), so they aren't left open in another list or in none.
No task is deleted by it.
A shared list's tasks can't go into a private one; a private list's go to a shared list as a move to another space does, asked first.
Pins of it go; pages keep their embeds of it, which then say that there is no such list.

#### Making a list shared

**Make shared…** (a private list; `#list-share-dialog`; `POST /tasks/share-list`; `ShareListOp`) moves the list to the shared registry and its tasks to the shared files, in one commit (`Share list #gifts`), each with `shared` in its History, asked first as any list's move to another space (a hidden `confirm`, the place and the question's digest).
Refused while a list of the space it goes to has that name ("There is a list #gifts in the main space already: rename yours first, or delete it and move its tasks there"), and for a name with a lock sign (List names).
Change… asks the same of where a list goes (`listMoveAsked`), and a taken name is the same refusal at both.
Where the lists of the space it goes to, or the tasks that go along, can't be read, both refuse before the question, "task storage temporarily unavailable, please retry", nothing written.
There is no way back.

### The Inbox

**The Inbox** (`InboxRef`, `IsInbox` in `go/internal/tasksyntax/tasklists.go`, `InboxOwner` in `go/internal/tasks/tasklists.go`; `inboxView` in `tasks.js`) is the list every user has without making it: **the tasks without a `list`**.
**A new task goes there unless it is made in a list's view or names a list**: from `c t`, New task, My tasks' **New task**, an assistant's `create_task`, `POST /api/tasks` without `list`; one made in an embed of no list on a page of the main space or a made space starts in that space's `general` instead (Embedding a list).
It is yours alone, with one user too (the task is kept in your files, `~/<user>/home/_tasks/`): what you capture is seen by nobody until you file it.
There is no shared Inbox: one with no private folder of their own (Zonewiki, a visitor) has none, and a write that would put a task there is refused ("Only a signed-in user has an Inbox: name a list", `inboxRefused` in `go/internal/tasks/tasklists.go`).
An Inbox shows only the tasks in no list of its user's own files, their private spaces' too (`InScope`, by `InboxOwner`; `inScope` in `tasks.js`, for a page that shows another list beside it): a shared task in no list, which no door writes but a file changed by hand or the tasks from before the wiki was named can hold, is in no one's Inbox; All tasks shows it (What a start does).

**Filing** is moving a task to a list: the List field, **Move to list…**, `m`.
Into a shared list that shares it (asked first: Moving a task or a list to another space), and Zonewiki then **assigns it to you** unless the write says who has it (`sharedBy`, whatever door shares it: Private tasks in `docs/spec/users.md`; the dialog shows the name, to be taken off; the move dialog sends it), so what was yours stays in your My tasks unless you say otherwise.

Its view is `/tasks?list=inbox`, headed **Inbox** (with a lock), the second pill of the list switcher; a line under the heading says what it is for ("New tasks land here, and only you see them. Move one to a list to file it; in a shared list who is in its space sees it.", for an Inbox of no one's, `InboxOwner`'s shared owner, "New tasks land here, in no list. Move one to a list to file it.").
It is a source of its own: its own tabs and settings, yours (the tab it opens on, Plan; `inbox_tabs` and `inbox` in your registry, Where settings are kept), Open alone until you add a tab, a locked chip **Inbox** in the filter field (the filter word `list:inbox`), and a new task made there is in the Inbox.
A task filed from there leaves the view, with the notice a list's view has.
On a page, `[[tasks: list=inbox]]` shows whoever looks their own.

It can't be renamed, deleted, shared or pinned, and has no entry in a registry's `lists`.
**`none`** names it too (`list=none`, `list:none`, `search_tasks(list="none")`).
In a wiki that has a list called `inbox` or `none` (written by hand into a registry), the name is that list's.
There is no Inbox for a viewer (they make no task), nor in sharing mode, where what is private isn't shown.

#### The list general

A shared task that loses its list goes to the list **`general`** of its own space, made there for it when there is none (`GeneralListName`, `GeneralFor`, `EnsureGeneralLocked`), or to its list whose name looks the same (`listNameKey`: a full-width `ｇｅｎｅｒａｌ`), so that none is made beside it: a list deleted without naming another.
A new task named into a place's `general` before it has one is the same: the list is made with the task, in its commit, with no owners (`writtenList` in `go/internal/tasks/taskfields.go`, `writeNewTaskLocked` in `go/internal/tasks/tasks.go`), by whoever may write tasks in the space, a member who doesn't own it too.
An embed of no list on the space's pages starts its new tasks there (Embedding a list), and `POST /api/tasks` or an assistant's `create_task` naming `dev/general` makes it so.
It is made only as `general` of a place that isn't yours alone (a wiki not named yet answers nothing but its setup page, so it makes no task at all): any other name no list has is refused as ever ("No list #dev/plans"), and so is a space's `general` named by who isn't in the space, in the same words, which say nothing of the space; a viewer is told they don't write there.
Where the space's registry can't be read the task is refused, and nothing is written.
So a space's task never lands in the main space's `general`, nor in another space's.
**Every place has its own `general`**, whatever the others have, as any name is one list's in its space only.
A space's is named with its space, `dev/general` (A list's address), the main space's `general`. Who isn't in the space never sees it.
Before, a space's was named `general` by its members (a start of Zonewiki 0.8 named their pins of it with its space, once); a pin made since, a page, an embed (`[[tasks: list=general]]`), a link or an assistant's words that say `general` name the main space's.
Otherwise **`general` is a list like any other**: whoever may write tasks in the space makes one called so, or one whose name looks the same (New list…, Create the list, the List field's New list…, `create_task_list`), and who manages a list renames it so or brings it into the place (Who sees… or Make shared…).
The server's own making of it (above) stays, whoever's delete, undo or new task caused it.
Its owners rename a `general` away, and it moves to another space or is deleted as any list; a name that looks like a list's of its space is refused as ever (List names, above).
A list called `general` has no owners of its own (a name that looks the same, `listNameKey`, counts as `general` here: the lost tasks go to it, `isGeneral`), however it is made or came by its name (a list deleted into it, a new task, a start, New list…, a rename): it holds the tasks of whoever's list goes or comes back, so it is its space's owners' (Who manages a list), who can take its tasks elsewhere and delete it.
So who renames their list to `general`, or brings one of that name into a space, hands it to the space's owners: they don't manage it after, nor rename it back themselves.
Owners an older Zonewiki wrote into a `general`'s entry (who deleted a list into it) are not read (`CanManageList`), and a rename away from `general` or a name that looks the same writes the entry with none (`PlanListRename`), so they don't come to manage the list under its new name.

### My tasks

**My tasks** (`/tasks?list=mine`; `MineFilter` in `go/internal/tasks/listviews.go`, `InMine` in `go/internal/tasksyntax/tasklists.go`, `TasksCore.inMine` in the browser) is your home view, the one the Tasks links open (until you switch to another view: they come back to that one, The Tasks link in `docs/spec/navigation.md`) and their badge counts.
It shows **what is yours: the tasks in your own lists (your Inbox, your private lists), and the shared tasks assigned to you**, wherever they are.
Under the heading a line says what it holds: "Your own tasks and what is assigned to you.", and the lists left out, as links (`listLinks`); with lists whose unassigned tasks you show (below) it is "Your own tasks, what is assigned to you, and what is unassigned in Recipes.", the lists links too.

An unassigned shared task is its list's, not yours, unless you show that list's in My tasks (Show unassigned in My tasks): it is in the list's view and in its pill's counts, and the list's heading says how many there are ("3 unassigned", a link to them; A list's backlog). Taking one (assigning it to yourself: `a`, Enter) puts it in My tasks.
So My tasks is as short for one of a hundred as for one alone, and nothing is in everyone's.
Assigned to you is the task's `assignee`; an assignee who is no user anymore (or disabled, or a viewer now) is no one.

**A viewer has no My tasks**: no task is given to them, so what is theirs would be every task, which All tasks shows (Viewers in `docs/spec/users.md`).
One rule says who has My tasks: an admin or an editor (`access.HasMyTasks`, asked as `Tasks.HasMine`); a viewer, a visitor and a name the settings don't know have none.
Without it My tasks is drawn as All tasks, its tabs, heading and settings (`SourceScope` reads `list=mine` as every task): the Tasks links go to All tasks and count it, the list switcher has no My tasks, a list says nothing of being left out of it, `/tasks?list=mine` goes to `/tasks` with the rest of its query, a `list=mine` embed shows All tasks with its tabs, and an export or `GET /api/tasks` of `list=mine` answers All tasks.
My tasks' settings and tabs stay refused to a viewer (403), as every write of theirs.
With no list in the wiki it is every task, and there is no such view: `/tasks?list=mine` goes to `/tasks`, where the Tasks links go then.
On a page, `[[tasks: list=mine]]` shows it to whoever looks.
`/tasks?mine=1`, the address of before (bookmarks, mails already sent), redirects to `/tasks?list=mine` with the rest of its query.

It is one task app: the cards' list chips say where each task is (a task in the Inbox has none), and a new task there goes into the Inbox.
A task that leaves by a change of its assignee or its list gets the notice a list's view gives ("Saved; it no longer shows here.").
Its settings are its own, and yours (Where settings are kept): the tab it opens on, Plan; its tabs are yours too (Saving and editing tabs).
Zonewiki assigns nothing by itself, but a task of your own that you share: it is yours to do unless you say otherwise.

#### A new user's Today

**A new user's My tasks has Open and Today, and opens on Today**: what is yours to do now first, and everything one click away.
They are a default (`fillMine` in `go/internal/tasks/listviews.go`): shown to who has My tasks while their registry (`~/<user>/home/_tasks/lists.json`) has no `mine_tabs` key, and written nowhere until they save tabs or settings of My tasks, which writes both as they are then.
So a Today renamed, moved or deleted stays so, a set with Open alone is kept as it is, and so is **Opens on** changed.
A registry that can't be read shows Open alone, and a save is refused.

#### Leave out of My tasks

`home=off`, a list's setting (List settings → "+ Leave out of My tasks"; `ListInfo.LeftOut`), is for a list of your own whose tasks don't belong there: a catalogue of staples, a someday list.
Its tasks are in its own view only, and not in the Tasks links' count.
It counts for a list that is yours (a private one); a shared list's tasks are in My tasks by their assignee, so the dialog doesn't offer it there.

#### Show unassigned in My tasks

**A shared list's unassigned tasks can be in your My tasks**: the box "Show its unassigned tasks in My tasks" in the list's settings, under Only for you (`SetMineUnassignedOp`; `POST /tasks/mine-unassigned` with `list` and `show`: `1` or `0`).
It is yours alone, a choice per list, and off until you make it: the list's settings and everyone else's My tasks stay as they are.
It adds the tasks no one has, those the list's "N unassigned" counts (a former assignee's too: `AssigneeGone`), never one that is someone else's: a task somebody takes leaves your My tasks, one you take stays.
They are in it as your own are: in its counts and on the Tasks links, in My order, in the export, `list=mine` of the API and the morning's mail.
**Each says "Unassigned"** on its card, where a name would stand (On the card in `docs/spec/users.md`), and in My order they are under what you ranked until you place them (My tasks' own order).
Offered to who has My tasks, on a shared list whose space isn't archived (`OffersMineUnassigned`; nobody is given tasks there, so all would count as no one's); a private list and the Inbox have none, their tasks are yours already.

It is kept as pins are, in your registry (`mine_unassigned`, the lists' addresses), and follows a list's rename, move and delete with them.
It shows only what you see (`TaskLists` marks the lists you see, `ListInfo.MineUnassigned`): a list of a space you left, or that is archived or closed, gives no task and is named nowhere, and does again when it is back; a connection not given your private place reads none of it.

#### Given to others

"Given to others: 3", in the line under the heading (`.tasks-given`; `GivenToOthers`, `GivenHref` in `go/internal/tasklogic/tasklogic.go`), links to the open shared tasks you made that someone else has: All tasks filtered `from:me -@me -@none`, By person (`/tasks?view=open&group=person&from=me&assignee=-me,-none`; `?group=` names what the board's sections stand for, for a link).
They are not yours to do, so they are not in My tasks nor in its counts; this is where you see what you are waiting for, who has it, and whether it arrived (its card says "new" until its assignee opened it).
Not shown when there is none.

#### My tasks' own order

My tasks' manual order is its own, and yours: the shared order (a task's `sort_order`, its space's) is for everyone who looks at a list, a team's ranking of its backlog; what you rank in My tasks, across lists and spaces, is your sequence and moves nothing in any list.
Until you rank something there it is the order a view over several spaces shows (The manual order: space by space; `MineOrderOf` in `go/internal/tasksyntax/tasklists.go`).
The screen says which order you are in: in My tasks the Order menu's first entry is **My order** (its tooltip: "My order is yours alone: ranking here moves nothing in a list"), everywhere else **Manual**.

A task new to My tasks (one just given to you, a capture) is at the top, newest first, until you place it, whatever its place in its list; your next move places it there for good.
Until you rank something in My tasks it is the shared order of your tasks, so nothing moves on the day.
**A task no one has, there because you show its list's unassigned ones, is at the bottom**, newest first, below what you ranked, also before you ranked anything: a long backlog doesn't push your own tasks down.
Dragged to a place it keeps it, whoever has it then.
One you take that has no place is on top, as any new one (in the shared order, if you ranked nothing yet); one you let go that has none goes to the bottom.
A move gives these tasks a place only where it needs one: the moved one, and those left above a task put down among them (so at the bottom, all of them); those below it stay without.
A task that is closed or gone is in no order.

**A task you don't see just now keeps its place**: one of a space that is closed, one whose file can't be read, one a connection limited to some spaces wasn't given.
A move is made in the whole saved order, not in what is shown: a task put after another comes right after it, so before the unseen ones that followed it; one put before another comes right before it, so after the unseen ones that preceded it; one put first comes before them all; and the unseen ones stay in their order.
At the bottom is right after the last task the mover sees.
One that never had a place in the order has none to keep: it is new when you see it (on top), also where the first move of all was made without it.
Who moves learns nothing of them: the order they get, and what they are refused, is as if there were none, and a move that names one is one that names no task.

An assistant reads and writes it as you do: `search_tasks` with `order="manual"` and no list lists your tasks in it first, a new one on top as in the browser, and `update_task` with `mine: true` gives a task its position there (A position in the order; `PositionMine`).
Without `mine` an assistant's position is in the shared order, not in this one.

How it works: the order is kept as task ids in your registry (`"order"`; `MineOrder`, `ReorderMine` in `go/internal/tasks/listviews.go`), written by `POST /api/tasks/reorder` with `mine: true` and `moves` in a commit "Reorder My tasks": no task is written.
The moves are a list's (`{id, after, before}`): each moved task goes right after the one named `after`, else right before `before`, else first, in the order the server has (`moveIDs`), so a view that is stale on one device doesn't put its old order back.
A move writes the whole order (`MineOrderToSave` in `go/internal/tasksyntax/tasklists.go`): an id leaves it only when who moves sees that its task is closed, never because it wasn't read; that of a deleted task stays, and shows nothing (that no space has it, a closed private one too, only a read of every space's files would tell).
A registry of yours that can't be read refuses the move, and nothing is written.
The page gets the places alone (`MinePlaces`: `"order"` in `tasksInitial` and in `GET /api/tasks?with=order`, `null` where you ranked nothing) and sorts by the same rule as the server (`TasksCore.mineOrder`, in `openOrder` of `tasks.js`), so the list, Today and the Plan board's sections work in My tasks as everywhere, and a task given, taken or let go in the open page is at once where the server has it.
A task reopened there has the list read again: whether it kept its place only the server knows.
One table of cases runs through the server's rule and the browser's, and what a move saves (`go/testdata/mineorder_cases.json`; `MineOrderOf`, `MineOrderMoved`; `mineOrder`, `withoutUnplaced`).
A connection that wasn't given your private tasks can't change it: it is kept with them.

#### One rule in server and browser

The page gets the lists left out (`data-init-out`), those whose unassigned tasks are in it (`data-init-unassigned`) and that it is My tasks (`data-init-mine="1"`: only who can be given tasks has it, so assignment always counts), the routes take the scope as `?list=mine` (the closed tasks' count and years, the export), and one table of cases runs through both (`go/testdata/mine_cases.json`).

### The list switcher

On a phone `/tasks` opens with a row of pills above its heading (in a wider window the lists are in the sidebar: its lines, or the menu of its Tasks icon; The lists in the sidebar, below) (`.tasks-places` in `templates/tasks_page.html`, `taskPlaces` and `taskMore` in `go/internal/web/tasksembed.go`, `js/listsrow.js`),
on the page's white sheet with it (`.tasks-places-group`: one white capsule with a border, the pills inside it without one, the current one shaded).
**My tasks is the first pill, then the Inbox; a pinned list is a pill; a list that isn't pinned is under More.**
In order: **My tasks** (above), whenever there is a row;
**Inbox** (`data-place="inbox"`; for who has one, `HasInboxFor`; tooltip "Inbox: new tasks land here", for your own "… (only you see it)");
then **the pinned lists** in their order,
then **More ▾**.
**The row says which pills are views and which are lists**: My tasks and the Inbox each start with their icon, the sidebar's (a person, a tray; `.tasks-place-view`, drawn by `tasks.css` from `data-place`),
a hairline follows them (`.tasks-places-rule`),
and the lists come after it: the pins (`.tasks-place-pinned`, tooltip "Pinned list <name>"), each its name, with its space but the main space's (A list's address), and More.
A pinned list has no pin on its pill (what stands after the rule and before More is pinned); a private one has a lock (tooltip "… (only you see it)"), a group's the people icon.
The Inbox, always yours, has its tray and no lock, as in the sidebar.

The heading names what is shown: **List: <name>** (with its space, "List: Recipes / todo", and a lock for a private one), **My tasks**, **Updates**, **Inbox** or **All tasks** (the window's title likewise).
Every list's pill or link goes to `/tasks?list=<ref>`: the list with its settings,
and as its **Backlinks** every page that embeds it (`listPages`: any `[[tasks: list=<name>]]` outside code on a page you may see that shows this list, A–Z by title; at the end and as the breadcrumb's `← N` chip, as on a page view on a small screen).

**Only `/tasks` has it**: a page that embeds a list shows the list, as any embed does, and no switcher, so the Tasks module and the wiki's pages stay apart; the pages are a list's Backlinks.
With no list there is no switcher.
Another user's private list is not in it.

**In sharing mode it names every list**, as out of it, but not the Inbox (The Inbox), and so does all else that names a task's list: a card, a heading By list, a page's box, a `[[task:ID]]` chip and its completion, a message.
A list's name is no content (Sharing mode in `docs/spec/navigation.md`).
The setting **Hide when sharing**, which hid a list's name, is gone: an entry's `noshare` is a key Zonewiki doesn't know, read by nothing and kept as the file has it, and no save sets it.
A page in sharing mode that asks for its switcher again (a list made there) keeps the one it has when sharing mode was turned off in another tab meanwhile, until it is loaded again.
The counts are hidden then as on the module links.
A refusal of the tasks' API reads the same with sharing mode on and off, the lists and spaces it names included.
On `/tasks` the New list… dialog answers with the name just typed ("There is a list #recipes already").

**The row is one line**: with more pills than fit, it scrolls sideways, the current pill brought into view (`js/listsrow.js`),
and an end with pills out of sight that way fades into the capsule (`.more-before`, `.more-after` on `.tasks-places`, set by `fadeEnds`; overlays, since a mask on the scrolling line would hide More's panel too), so the row says it goes on.
The pills are finger-sized under `(pointer: coarse)`.
On a phone (≤640px) the line under the heading that only says what the view is isn't shown (one with a link in it, N unassigned or the lists left out, stays: `.tasks-list-home:not(:has(a))`), so the first tasks are on the first screen.

#### The counts on the pills

Each pill but More carries **one number: what is due today or overdue** there (a list's own, `countTasks` over the list: everyone's tasks in it); no pill counts news (The marks and the counts: that is the bell's); the Today count is on the Tasks module links alone, where it is the day's load (`.tasks-place .module-focus` is not shown);
the current one is shaded (`aria-current`): My tasks on `?list=mine`, the Inbox on `?list=inbox`, the list on `?list=<ref>`, More for a view under it, none for a name no list has.
`js/chrome.js` keeps the counts current with the Tasks link's (`refreshDueBadge`: `GET /api/tasks/due-count?places=1` adds `places`, each pill's counts by its key: `list:<ref>`, `mine`, `inbox`).

#### More

**More** (`.lists-more`, a `<details>`; its pill is the summary, `.lists-more-btn`) opens on a click a panel under it (`.lists-more-panel`) of links, a line each:
**each list you see and haven't pinned**, the main space's first, then the others by space and name, each with its space (A list's address), a private one with a lock,
in two groups, each under its word when there are both (`TasksMore.Lists` and `Others`, `.lists-more-head`): **Your lists** (your private ones, your groups' lists, and the lists for everyone that hold an open task assigned to you), then **Other lists** (for everyone, the rest): among forty lists of a company the few that are yours come first, and the find field goes over both (a group's word goes with its last list);
then **All tasks** (`/tasks`: every task you see, in whatever list).
No counts on the lists in it, and **no number on the pill**: what is yours to do is in My tasks.
Escape and a click elsewhere close it.
It names the view the page shows when that is one of its own: on an unpinned list the pill reads that list's name, on `/tasks` (and a tag's view, which is All tasks with a filter) "All tasks", and it is the shaded one; else it reads "More".
It is there for a viewer and in sharing mode too (the page's ⋯ menu isn't), so it is no menu of the page's but links.
The panel hangs under the row, as wide as it; More is scrolled into view as it opens (the row, not More, places the panel, since the pills' line scrolls and would clip it).

With 8 lists or more under More (`moreFilterFrom`) a field at the panel's top finds a list (`.lists-more-filter`), focused when it opens; what is typed leaves the lists whose name has it (All tasks stays), and Enter opens the first.

#### A list new to you

A list under More that this browser hasn't shown before, so one someone else made, or an assistant (a list you make in the browser is pinned), has "new" beside its name (`.lists-more-new`; `zone_lists_seen` in the browser's `localStorage`), and More a dot (`.has-new`) until it is opened.
The first visit knows every list; a list is known once it was a pill, was under More when More was opened, or in the strip's menu when that was, had its line in the sidebar on the screen, or was the page's view (`data-shown-list` on the sheet).
It is the browser's memory, not the wiki's: another browser marks it again.

#### Dragging the pills

A pinned list's pill dragged with the mouse to another place among the pinned lists puts the pins in that order (`data-reorder` on the row, for who may pin; `POST /tasks/pin-order`, `PinOrderOp`), in one commit ("Reorder the pinned lists").
A pin whose list you don't see just now (its space closed or unreadable) stays pinned, at its place in the row: only the others change places (`PinsReordered`).
Where your registry can't be read it is refused.
The row and the sidebar's lines keep one order: a drag of a pill or in edit mode moves both, and a refused save puts both back.
Let go outside the row, it goes back.
My tasks, the Inbox and More stay where they are.
With a finger there is no dragging (it scrolls and taps).

#### The lists in the sidebar

**The lists stand in the sidebar, under Lists, the same on every page** (`tasksLine` in `go/internal/web/sidebar.go`, `lists_rail` in `templates/partials/task_lists.html`; `.nav-lists`, `.lists-rail`), wherever the sidebar shows its names, so also where it is opened over the page.
A wiki without lists has All tasks alone.
**The row of pills shows only where the phone's tab bar does** (up to 640px), and without scripts at every width, as no menu of lists opens then.
Where the sidebar is the strip (collapsed, in a window of 641 to 1023px, beside the editor's preview) its Tasks icon opens the menu of all of them (The Lists section in `docs/spec/navigation.md`).
The page is its sheet alone, at most 48rem wide, where a page's is, with no right column at any width: a list's Backlinks, which a page has there, are the breadcrumb's `← N` chip and stand under the list.
From the top:
**the views**, My tasks, the Inbox and All tasks (no list of their own);
**the pinned lists** in their order;
**the list on screen**, where it isn't pinned; and until you have chosen every list, over ten five of them (The Lists section in `docs/spec/navigation.md`), the main space's first;
The ⋯ of the heading opens the menu of the lists that aren't pinned (Pins, below).
The current view's line is shaded, and it alone.
Lines are the sidebar's own;
the names start in one line with the other lines', with no pin (their place says it), and a list's lock or people after its name (the Inbox, always yours, has none there).
**Every line starts with a small icon**, so they read as places at a glance: a person for My tasks, a tray for the Inbox, a stack for All tasks, and for every list the list icon its chip has (A list on screen);
in the text's colour, as the sidebar's other icons (masks in CSS, `.lists-rail-item::before`, `--rail-icon`; nothing in the HTML).
The row of pills has the views' icons alone (a list's pill is its name): The list switcher, above.
My tasks, the Inbox and the pins carry the pills' counts, kept current with them (`js/chrome.js` refreshes `.lists-rail-place` by `data-place` too), from the counts the wiki keeps (`KeptCountsFor`), so a page reads no task for them while none changed; the other lists none, as under More.
The lines can't be dragged: their order is changed in edit mode (Pins, below).
A list new to this browser has "new" beside its name there and in the menu of the heading's ⋯ as under More, and counts as seen once its line, More or that menu has shown it; until then the ⋯ has the dot too.
A sidebar longer than the window scrolls, the current line brought into view, the user button at its end.

### Pins

**A pin is a shortcut**: the list is a pill of your list switcher, a line of your sidebar and among the first in the strip's menu, and nothing else (`PinnedLists`, `PinListOp`; `POST /tasks/pin-list` with `list` and `pin`: `1`, `first` or `0`, anything else refused).
It doesn't say what is in My tasks (that is whose a task is), nor where a new task goes (the Inbox, or the list in view).
You pin in the menu of the sidebar's ⋯ and unpin in its edit mode (below), or with **Pinned** in the list's **List settings…** (Settings), also on a phone, which has no sidebar: a pin puts the list last (the first with the lists that have a line), an unticked one goes;
**Pinned** is ticked only for a list you pinned, so until you have chosen it isn't, though the list may have a line; the pills can be dragged (Dragging the pills); `pin=first` puts it first ("Pin list #shop first"), which no menu sends.
**The ⋯ at the right of the heading Lists has every list you see that isn't pinned, to go to and to pin, and Edit the pinned ones, to unpin and to put in order**, on every page (More, and choosing the lines, in `docs/spec/navigation.md`), for who may pin (not a viewer, nor in sharing mode, who have the names alone).
The lists are called as on their lines ("Recipes / todo"), with their lock or people, the main space's first, then the others by space and name (`listPlaces`, which More takes the unpinned ones from).
A tick sends `POST /tasks/pin-list`, a new order `POST /tasks/pin-order`, with `drawn=1`, the path it is on (`at`) and the view of the tasks shown there (`place`), so a new pin goes last; the answer (`pinnedLists`, `lists_drawn`) is the lines, the menu (the strip's too) and edit mode's rows, and on `/tasks` the row of pills, which `js/listsrow.js` puts in the old ones' places; **Pinned** in the shown list's settings follows.
It doesn't make a list the view last shown.
While some of the lists can't be read the section says so ("Some lists can't be read now"), and the lines are drawn without them.
A change is kept then once you have chosen; a first one is refused, in List settings too, as which lists have a line can't be told (`pinsBegun` in `go/internal/tasks/listviews.go`).
A list made on the page (`zone:list-made`) comes into the lines the same way: it is pinned already, so asking for its pin once more changes nothing.

**A list you make in the browser starts pinned**, last: with New list…, the List field, the move dialog.
Until you have chosen which are pinned, the lists that have a line in your sidebar are pinned with it, in the same write, so that none goes (`linedLists` in `go/internal/web/sidebar.go`); while lists, spaces or your own registry can't be read it is made without a pin (a private list, which that registry holds, is refused then), and you are told: on the list's view after New list… on the Tasks page, else in a notice (`leftUnpinned` in `go/internal/web/listsweb.go`).
A list an assistant makes for you (`create_task_list`) is pinned, last, once you have a pin, also of a list its connection doesn't see or that is gone.
While you never chose it isn't, as the assistant doesn't know your sidebar: up to ten lists it has a line anyway; nor where you chose none, so an assistant gives you no line.

**Never chosen and none chosen are two**: a registry without `pinned` is of who never chose, whose sidebar has the lines above; `"pinned": []` of who unpinned the last one, or whose last pinned list was deleted: no list has a line then but the one on screen, and all are under More and in the ⋯'s menu (`PinsChosen`).

#### All tasks

**The line All tasks can go from the sidebar**: unticked in edit mode, it is in the ⋯'s menu, whose pin brings it back (`PinAllTasksOp`, `POST /tasks/pin-list` with `view=all`).
On its own page it has its line all the same, in the strip's menu and under the phone's More always, and where there is no list it is the only line and stays.
It is kept in your registry (`"all_hidden": true`, no key while it shows) and is no choice of lists: who never chose still has the lines above.
A viewer has the line even where the registry says so, from when they could pin: they couldn't get it back; in sharing mode it stays hidden, as that ends.
Who may not pin, a viewer or anyone in sharing mode, has no Edit to get a line back with: while none of their pins gives a line, their sidebar has the lines of who never chose, whatever the registry says, and nothing is written (`newTasksLine` in `go/internal/web/sidebar.go`).

**Pins are the user's own**: in their registry (`pinned`, in order); one with no private folder has none, and pins nothing (400).
Nobody pins for anyone else: a user who has pinned nothing has no pins, and finds their lists under More (Your lists first) or in the sidebar.
A connection not given its user's private place pins nothing (its user's pins are kept with their own lists).
Pins in the shared registry from before the wiki was named (or from an older Zonewiki's "Pin for everyone") are no one's: no user reads them.

### Where a new task goes

The edit dialog of a new task says it under the title (`.task-edit-target`, `syncTarget` in `js/tasklistfield.js`), and who sees it: "Adds to your Inbox: only you see it.", "Adds to the list team: the main space sees it.", "Adds to the list hiring: only the space hiring sees it." (a made space's list), "Adds to the list diary: only you see it.".
It follows the List field (a `#word` in the title is a tag: Quick-add).
In an embed of no list on a page of the main space or a made space the field starts with that space's `general` (Embedding a list): "Adds to the list general: the main space sees it.", "Adds to the list Recipes / general: only the space Recipes sees it.", in the warning's colour while that `general` isn't there yet, before anything is saved; **🔒 Inbox** or another list can still be chosen.
The move dialog (List…, Move to list…) and an existing task's List field don't offer that `general` until it is there: the server makes it for a new task only (`pendingList` in `tasks.js`).
Hidden when editing a task and for several titles at once.

**A task for someone else needs a shared list** (`askForList`): a private task is yours alone, so on a new task in the Inbox or a private list, naming someone else (the Assignee field; the title's `@name` and a view's `assignee=` while the task is in the Inbox that nobody chose a list for, `autoInbox`) makes the List field ask for one.
The line says why, in the warning's colour: "A task for bob needs a shared list: choose or make one in List." ("someone else" while the name is half typed).
**The List field is where the list is chosen**: it is marked in the same colour (`.task-prop-warn`), shown if it wasn't, and only the lists that person sees can be chosen in it: the Inbox and your private lists are off, and a list in whose space they don't write (its tooltip says why: "bob isn't in the space hiring, whose list it is", or "bob only reads the space hiring, …"); **New list…** stays, and its **For** says who sees the list it makes (Making a list).
The line has no picker of its own (it had the lists as buttons until 2026-11: a second one beside the field).
A task being edited asks the same, the line under its fields (A private task is yours in `docs/spec/users.md`).
**Nothing is chosen for you**: a task goes where somebody looked, and no list is remembered from the last task.
Taking the name away takes the question away.
**Your own name asks nothing**: a task in your Inbox is yours as it is (a view's `assignee=me`, the title's `@me`), so it stays there, private, and is saved without an assignee.
With no shared list the field has New list… alone to choose, which makes one, and Save without a shared list says so on the List field ("A task for someone else needs a shared list").
An assistant's `create_task` for someone else with no shared list is refused, naming the shared lists; `POST /api/tasks` likewise answers 400 ("A private task is yours: to give it to bob, put it in a shared list in the same write (list; asked first, as a move to another space is)").
With the user's own name both make the task in the Inbox, theirs, with no name kept.

### Moving tasks between lists

A task moves to another list with the List field of its dialog (The List field), **Move to list…**, **m**, or a drop on a list's section By list; filing a task out of the Inbox is such a move (The Inbox).

#### The move dialog

The selection bar's **List…**, **Move to list…** in a card's ⋯ menu (for the selection or that one task) and the **m** key on the selected tasks open it (`openBulkListModal`, `.bulk-list-modal`): "Move 3 tasks to a list" lists every list you see (each with its space, as the List field), **Inbox** (with 🔒) and **New list…**.
A click on a row moves the tasks at once (↑/↓ go through the rows, Enter picks, Esc or Cancel leaves).
The move sets each task's list in one `batch-update`; its tags stay.
The row of the list every selected task is in is ticked and has the focus; a list only some are in says how many ("1 of 3").

A task is as private as its list (Private lists): the rows of your private lists, and the Inbox's, are off while a shared task is selected ("a shared task stays shared"), and a row that would take a private task to a shared list says so ("shares it with the main space", for a made space's list "shares it with the space hiring", then "…, assigned to you" where you are among those a task can be assigned to), and the move is asked first as any to another space; Zonewiki gives it to you: a task of yours that you file stays in your My tasks (assign it to no one, or someone, afterwards).
Rows for a list more or fewer people see say so too (Moving a task or a list to another space).

One undo puts every task back in its list ("3 tasks moved to list “work”", "3 tasks moved to the Inbox"), but those that were private and are shared now: that can't be taken back, so a move of only such tasks has a notice and no undo.
The selection stays, as after Tag…; in a list's own view the moved tasks leave it.

#### Giving private tasks to someone

The same dialog is the second step of giving a private task to someone else (`openBulkListModal` with `giveTo`: after **Assign…**, or a drop on their section By person; A private task is yours in `docs/spec/users.md`).
It reads "Give 1 task to bob: choose a shared list", says under it that the task is private, that whoever sees the list will see and change it and that it can't be made private again, and lists only the shared lists bob sees and **New list…** (no Inbox, no private list, and the new list is a shared one).
A click shares the tasks there and makes them bob's in one write (`giveTasks`); there is no undo for it, as for any move that shares.

#### A new list for the tasks

**New list…**, the last row, makes a list and moves the tasks into it, so the dialog is there with no list too (then Inbox, ticked, and New list…).
The rows give way to the list's name (`.bulk-list-form`, `#new-list-name`), **Create and move** (or Enter) and **Back**; a name that won't do is said under it and the dialog stays ("There is a list #shop already").
It asks **For** (`#new-list-for`, as New list… on the Tasks page: the spaces you write in, starting on the view's, on your own when only private tasks are selected), your own space off while a shared task is selected (and when giving tasks to someone); for a list others see with a private task selected, a line says that who is in the space of the list will see it and that it can't be made private again.
The list is made as New list… on the Tasks page makes it (`POST /api/tasks/lists` with `name` and `for`, `apiNewList`: `CreateListOp`; it answers the list as the task app knows its lists, with its space and the space's title), pinned, last, in a commit of its own before the move's, and the page stays: every task list on it knows the new list at once (the `zone:list-made` event, `tasks.js`), and on `/tasks` the list switcher (the row and the left column) is drawn again with it (`js/listsrow.js`).
The toast says "3 tasks moved to the new list “shop”"; its undo takes the tasks back and leaves the list, which **Delete…** removes.

### A list on screen

A list is marked as one wherever it shows: a list icon (an SVG mask in CSS `::before`, `--list-icon`) and a tooltip, in the filter also a faint tint with the icon in the accent colour (`listTooltip`: "List", "List (private: only you see it)", "The group hiring's list: only its members (…) see it and its tasks"; the Inbox's "In your Inbox: only you see it", an Inbox of no one's (`InboxOwner`'s shared owner) "In the Inbox: in no list").
A card shows its list as such a chip before its tags (`.task-tag-list`), but in a view of that one list and By list, where the section says it.
On a card the chip is a link to the list (`/tasks?list=<name>`): a click opens the list, Ctrl+click or a middle click opens it in a tab, and it is underlined only under the pointer, so a card stays as calm as its tags.
Like a link in a title it keeps its own click: it selects nothing, and a double-click on it opens no dialog.
On touch it sits in the line a thumb taps to select, so the first tap on it selects the card, as a tap on the title does, and a tap on the selected card's chip opens the list (`pressedSelected`, The edit dialog); a swipe or a long press may start on it, as on a date chip.
In selection mode a tap or click on it adds or drops the card, like any other.
The chip in the Move to list… dialog is a label, no link.
In a list's view the filter field holds a chip without × for it (`list:<name>`, shown as its name; `chipField`'s `locked`, `.tag-chip-locked`; Backspace skips it), so the open field always shows what the page says; an embed's `tag=` and `assignee=` words are locked the same way, and a URL `?tag=` stays removable.

#### When a task leaves the view

A save that takes a task out of view says where it went: "Saved to list “…”." when it left for a list (`listMovedNotice`), else "Saved; it no longer shows here." (`leftViewMessage`).
Both are undo toasts (`offerUndoLeave`): undo takes back what the save changed (An undo takes back its own change only; not the list of a private task the save shared) and reloads the tasks, since the task left `tasks`.
A new task created out of view only gets the notice.

#### A list's backlog

Under a shared list's heading (with someone else in the wiki), **N unassigned** (`.tasks-unassigned`; `tasksPageView.Unassigned`; its tooltip "The tasks of this list that no one has: take one with a, Enter") links to the list's Open tab filtered by `@none` (`/tasks?list=<ref>&view=open&assignee=none`, the Open tab as this browser tab last showed it, else Plan): all the open tasks no one has, a former assignee's included, not only those Today shows.
A list left out of My tasks says so there too ("Left out of My tasks", a link).

## A task's files

A file pasted, dropped or attached in a task's dialog (its description, a comment) is the task's: **kept in its space**, in `_tasks/files/<task id>/_assets/` of the space's folder (`<name>/_tasks/files/…` for a made space's task, `~/<user>/home/_tasks/files/…` for a private one, `_tasks/files/…` at the top for the main space's: `TaskFilesFolder` in `go/internal/place/folders.go`), and **seen by who sees the task** (`PlaceOfTask` in `go/internal/place/place.go`, `SeesTaskCopy` in `go/internal/access/membership.go`; `serveUpload`, also as `/uploads/_tasks/<id>/<file>`), 404 for anyone else as for a file that isn't there.
Its address is `/_tasks/files/<id>/_assets/<file>` whatever space keeps it: the route finds the file by the task of the id its reader sees (`Shared.UploadFor`), so a task's text links its files without naming a space, and the link stays good when the task moves. An id that is no folder's name (`place.TaskFolderRE`: `../lists`) keeps no files (`KeptFolder` refuses it), so no path of an upload leads out of the task's folder.

**Two tasks of one id, each in a space of its own, keep files of their own**: a task's place always says whose task it is (`Place.Copy`), and who sees that one sees its files, whatever the other space has (`TestEachSpacesTaskOfOneIdHasFilesOfItsOwn`).
The address by the id alone shows each reader the file of the task they see; who sees both gets the first's, in the order of the spaces, that has a file of the name, and a file there that can't be looked at is a 404, never the other's (`TestAnAddressOfATasksFileIsTheReadersOwnTasks`, `TestAFileThatCantBeLookedAtIsNoOtherTasks`).
`/uploads/_tasks/<id>@<space>/<file>` names one of them (the space's slashes as they are, `…@~/alice/journal/scan.png`; the older address takes no space) and never shows another's: a space the reader isn't in, one there is none of, a task not there and a file not there are the same 404. It tells the space's name, so no task's text gets it, nor an upload's answer.
Only as they are shown do the notes and comments of a task its reader calls by `<id>@<space>` have it, so that each of the two shows its own `scan.png`: a link or an image, in raw HTML too, to a file of that id alone names the task's space there (`taskUploadLinks` in `go/internal/web/render.go`, `TestACopysNotesShowItsOwnFiles`).
Where that task has no such file the link stays as written and opens the other's; where that can't be told it names the task's. A bare address as text (an autolink) stays too.
As one address is another file to another reader, a task's file has an `ETag` of where it is kept, its time and its size, and no `Last-Modified` (`serveOpened`): a browser that keeps one reader's file is never told that it holds for the next, whose own may be older (`TestEachReaderGetsTheFileOfTheTaskTheySee`).

**An upload names its task**: `<id>@<space>` that one, or none ("No such task"); the id alone the one its sender sees (`TaskUploadPlace`).
Where they see two, or one and some of their tasks can't be read, it is refused (409) with the names of those they see, and where they see none and some can't be read, saying that; nothing is written, as the first would show it to that one's readers (`TestAnUploadGoesToTheTaskItNamesOrNone`). A space they don't see changes nothing and isn't told of.

**An upload waits for its task's move**: it lands under the task files' lock (`holdTaskUploads` in `go/internal/pages/uploadstore.go`), which a move and a delete hold from their read to their commit, its bytes received before.
Whether its sender sees the task in the space it was sent to is asked again there: moved to any other space or deleted meanwhile, or in a file that can't be read, the upload is refused ("The task was moved or deleted meanwhile, so the file wasn't uploaded. Add it again."), nothing written (`TestAnUploadWaitsForItsTasksMove`).
It doesn't follow the task, whose new space may be a wider one than the file was sent to, nor goes to another task of the id.
Where the move stops and leaves the task in both spaces, the file is with the one it was sent to, in the space the task was to leave, and not with the new one.

**A task that moves to another space takes its files along** (a list of another space, a private task shared, a list moved, shared or deleted into another space's `general`, an undo of such a move): in the move's one landing each upload in its folder is moved into the new space's folder, after the task files, and the folders it leaves empty in the space it left are taken away (`carryTaskFiles`, the task store's `Carry`, which every write of the store calls for the tasks it filed under another owner), so who sees the task sees its files and nobody of the space it left finds them there.
Kept in another store (the space has its own repository), each upload goes as a copy of its bytes with the new copy of the task, and is taken away from the old space with the old copy or after it, in that order, so a stop between them leaves it in both, never in none (`carriedUpload`, `TestTaskCarryingUploadsKilledKeepsTheOldCopy`); the copy is on disk before the old upload goes, whatever `ZONE_SYNC` says, so a crash of the host loses neither (`TestSequencePartsEndAtABarrier`); where the copy can't be written the move is refused, nothing written, so no task lands without its files (`TestTaskCarryingUploadsFolderNotWritableRefused`), as is one out of a folder Zonewiki can't write in (Refused before anything is written in `docs/spec/spaces.md`), and where the old upload can't be taken away all the same the move stops, task and upload in both (`TestTaskCarryingUploadsRemovalFailsKeepsBoth`). Two tasks with files may be swapped between two such spaces in one write: wherever that stops, each task is in one of the two at least, its files beside it (`TestTaskCarryingUploadsSwap`).
A move refused after the copies landed, as the new space's task file changed meanwhile ("The lists have changed since"), leaves the tasks where they were and the copies in the new space: in its history for good, where its members, whom the move was to show the files anyway, can read them, and in its folder, where they are no one's (below) and stay (`TestTheCopiesOfARefusedMoveStayNoOnes`).
A file of the same name already in the new space's folder (an upload since, or one a stopped move left, the task moved back) is kept beside it under a free name (`scan-2.png`), said in the log, and the moving one takes the name, which the task's text links; one with the same bytes is kept once (`carriedUpload`, `TestACarryOntoAFileThereKeepsBoth`).
No file fails alone: one that can't go (a file put there while the move lands among them) refuses the move, nothing written.
A folder of the task's files that can't all be listed refuses the move before anything moves, never read as "no files"; what in it is no upload (a link, a file beside `_assets/`) stays, said in the log.
A move within a space (another list, a list renamed) moves nothing.
**The files' history doesn't cross spaces**, as a page's doesn't (What a move does in `docs/spec/users.md`): what the history holds under a space's `_tasks/files/<id>/` is that space's past, read by who is in that space, whether or not they see the task now (one moved away, one deleted for good), and by nobody else, the task's readers in another space neither, by any door to the past (Changes, the history, an undo; `seesTaskFilesPast` in `go/internal/access/taskfilespast.go`, `CanSeeInHistory`, one answer for every version).
Only that space's tasks' files are ever committed there: a new task's dialog's wait in their uploader's own space (below).
What the history holds in the main space's `_tasks/files/` is the main space's past, every version of it, those from when every task's files were kept there, whatever its space, too: in a wiki Zonewiki 0.8 moved into `spaces/`, which this release starts all the same, every member of the main space reads there the files the private and the group tasks had before the move.
On disk a task's files count only in the folder of the space the task is in: a copy anywhere else (one made by hand, one a stopped or refused move left, a file a wiki of Zonewiki 0.8 kept in the main space's) is no one's.
No start moves or removes such a leftover, and none is named in the log: its address and an assistant's `read_file` look in the folder of the task's space alone, and no search finds it; that space's history and the admin's export and backup hold it, as any file there.
While it lies there an import skips the task once it is deleted (`TaskFolderElsewhere`, below); the undo of the delete from Changes brings it back all the same, with its own files. A move of the task to that space keeps it beside the task's own.
An admin who wants it gone deletes `_tasks/files/<id>/` in the folder of the space the task isn't in, once the task is there no more, and with git commits that in the space's repository: no start commits a task's file taken away or put there by hand.
A move whose files can't go along (in the folder they go to, something that is no folder where a folder goes, or no file where a file goes) is refused before anything is written, the task and its files where they were ("The task's files can't go with it to #team: something is in the way in dev/_tasks/files/…. Nothing is moved", 409, which names the task's folder there and never a file, as a file's name is content (sharing mode); `mayCarryTaskFiles`, which asks the store, on git as on SQLite, and refuses as well where it can't list either folder whole: "The task's files can't all be read, so they can't go with it to #team. Nothing is moved"; one task's move after its question is said yes to, a list's (moved, shared, or deleted into another space's list) before its question, for the first of its tasks it finds, so its dialog can say it, a new task's as it is made, whose dialog's files wait in their uploader's own space, and an undo's between its user's own spaces as any refusal of an undo); one cut off all the same (a kill, a crash) leaves every file whole, with the task in the space it left, the new one, or both.
A move back takes the files back with the task, also one by the notice's **Undo**.
A file attached before task files were kept apart (in `main/_assets/`, as every file before a wiki's first user, or in `~/<you>/home/_assets/` for a private task) stays where it is.

The dialog sends the task's id with an upload (`task`, `markdownEditor`'s `task` option); for a new task it makes one up, says so (`new=1`, its `newTask` option) (a version 4 UUID) and creates the task with it (`id` in `POST /api/tasks`: only an id of that form that no task has), so the files pasted before the first Save are the task's from the start.
A new task is sent with such an id also without files (`createOf` in `js/taskedit.js`): a create that got no answer may have been made, and Save again is then refused as an id there is (a 400 in plain text), never made twice.
While a space's tasks, a closed private space's too, or its folder of tasks' files can't be read, or a made space's file can't be told apart (above), whether that id is free can't be told, and a second task of another space's id would hide that one's files or show them: the task is then made all the same, under an id the server makes, unless its uploader claimed the dialog's id with a file before and no task has had it since (`dialogIDLocked` in `go/internal/tasks/tasks.go`, `OwnUnsaved`), and the dialog goes on with the id in the answer.
Only then a create sent twice may make two tasks, since the first is not found by the id sent.
An id that a task in a space that can be read has is refused as ever.
Who is in the space that can't be read can be refused every task write meanwhile, a new task too (503).
On any refusal of an id whose create got no answer the dialog looks for a task of that id (`GET /api/tasks`); found, it is taken as made, as an answer would have been: "“Paint the door” was made when Zonewiki didn’t answer.", the list shows it, and the editor's Make task gets its reference.
That id also says whether the dialog still shows the task the files were added to (`uploadFiles` in `js/mdedit.js`): opened on another one while they upload, it gets no link and none of the files still to come, and a notice names each file that wasn't attached.
The same holds for the description and the comment field alike once the dialog the upload began in was closed ("“one.txt” wasn’t attached: its dialog was closed.") or opened again, on the same task too ("… the dialog was opened again."): each opening is its own (`markdownEditor`'s `opening` option, `whyEnded` in `js/taskedit.js`; for the panel: Saving in the panel), and the file stays on the server linked nowhere, as after any Cancel.
A comment put away (its Cancel, Esc) ends its uploads, in the dialog as in the panel ("… you cancelled the comment."), and nothing of it is saved, also where Add or Save waits for the file: that Save goes on at once without the comment, and a ✎ that waited opens nothing. While its request is out Cancel does nothing.
One added in a dialog closed meanwhile is saved by itself once its file is there; an edit only while the comment is still the text it began from, else "Comment not saved: it was changed meanwhile.", its text kept (`writeClosed` in `js/taskcomments.js`; Two people on one task).
A comment begun in the dialog while its Save waits is saved with it, after its own files.
Save waits while a file uploads into the description or the comment field (`uploadsDone`, from `markdownEditor`), the dialog open, so the text it saves holds the file's link, never its placeholder (`[one.txt]()`); a file put in while it waits is waited for too, one that fails takes its placeholder out and the save goes on.
A comment's Add waits the same way. An upload that doesn't end holds Save no longer than the next press: a second Save (or Add) while one waits saves at once without the files still uploading, their placeholders taken out (`skipUploads`), and a notice names each ("“one.txt” is still uploading: saved without it."); ending later, they link nowhere, and no timer is used (the wait is the opening's, `opening` in `js/taskedit.js`).
A comment whose Add (or Save) was pressed is saved even if the dialog is cancelled, or opened again, while it waits: with the text as it was when pressed, the file's link once the upload ends, or without the placeholder when it failed (`linksFor`); its upload then links into no field and says nothing.
Until there is a task of that id (the dialog is open), its files wait in their uploader's own space (`~/<user>/home/_tasks/files/<id>/`, committed there as that space's past, never in the main space's folder; one without a space of their own attaches nothing before the first Save) and go to the task's space with the commit that makes it; until then they are who put the first one there's alone, as their private place is (`ClaimUnsaved`, `UnsavedBy`, never a closed private space's task's id, nor one whose task may be in a task file that can't be read, `Store.IDTaken`: a record in `.zone/unsaved-files.json`, out of git, forgotten after 30 days, as of a dialog closed without a Save): nobody else opens them, adds a file or replaces one, and the history names them to nobody else.
While that file is there and can't be read, whose those files are can't be told: nobody opens them, no upload claims an id, a new task sent with an id that has files gets another, and the file isn't written over; the log says so once per cause, and mending or removing the file ends it.
**Only an upload that says the task is new claims an id** (`new=1`, `TaskUploadPlace`); its uploader's later ones go there without the word too.
Any other for an id no task has is refused as for a task the user doesn't see ("No such task", 404), whether the id was never a task's, a deleted one's or is one in a space they aren't in, and nothing is written:
else a file sent to a deleted task would take its id, and an import that brings the task back would leave it out (`TestAnUploadToADeletedTaskClaimsNoId`).
The dialog of a task deleted meanwhile says it in an alert, takes the placeholder out and keeps the text; an assistant's `upload_file` never claims one.
An upload refused for its name, or for what it holds, claims nothing.
A claim ends as any landing places a task of its id, whoever wrote it: made, imported, moved or brought back by an undo (`taskfiles.Store.Filed`, told by every landing of task files, and `DropUnsaved`).
A landing refused leaves it, and one in place only in part (a failed write that couldn't be taken back, files another git put back, a move across stores whose later part didn't land) ends only those of the tasks its files hold now: a task that wasn't saved keeps its uploader's files.
Where the record can't be written then, the claim has ended all the same while Zonewiki runs, and the log says that the file still has it.
A start ends each claim whose id a task has (`KeepUnsaved`, for a stop between the two), and while a space can't be read it keeps the others as their uploader's files alone: they don't prove an id free, so a new task sent with one gets another id, without those files.
Made, the task's readers see them; created with an id whose folder is another's, or a deleted task's in any space's folder, the task is refused ("There is a task with this id already").
While a space's task files can't be read, a task found under exactly its id in another space keeps its files: who sees it opens them and adds to them, in its own space's folder alone, also where the space that can't be read has a task of the same id (`Store.FindInEach`); who sees the space that can't be read too adds to them by the task's name with its space alone (above).
Whose the files of an id found nowhere else are can't be told then (`FindStrict`'s error), as the task may be in what can't be read: they are no one's, seen by no one, the uploader of a dialog's files too until the task is made (`SeesTaskCopy`, `waitsForTask`), and a file for a new task is refused: as for no task ("No such task") to who doesn't see the space that can't be read, and to who does saying that some of their tasks can't be read, naming no space; whether a space's folder holds an id's files is asked of the store (`TaskFolderAnywhere`: the files under the id in each folder `TaskFilesFolders` names, then a `List` of its `_assets`), and a folder it can't look into or reaches through a link counts as holding them, as does anything under `_tasks/files/<id>/` the store never names (an inner repository's `.git`, a `.zone`: its `Entries` says it didn't see all).
Once there is no task of that id any more (deleted for good; the files stay in its space's folder, for the undo), they are no one's, its maker's neither, until the undo brings the task back.
Never a visitor's.
A task imported (Import tasks) whose id has files in another space's folder than the one it goes to (a deleted task's, a dialog's not saved) is skipped, as one whose id is here: it would take those files up (`TaskFolderElsewhere`), and so is every one while a space's folder can't be listed; the files in the folder of the space it goes to it takes up.
A task's id in another case is no task's (`Find` matches it, `SeesTaskCopy` refuses it): on a file system that ignores case (macOS, Windows) it would name the task's folder, so nobody reads or puts a file by it, and no imported task takes an id another task has in any case (`IDsLocked`).
An assistant's `upload_file` takes a task's id as `page`.
A file's history is its folder's space's (above).

## Renaming a tag

**Rename tag…** in the ⋯ menu of `/tasks?tag=<tag>` (`#tag-rename-dialog`; `POST /tasks/rename`; the MCP tool `rename_task_tag`; `RenameTagOp` in `go/internal/content/tagrename.go`) changes in one commit (one landing of yours, every file resting on the stamp of its read, Writes in How a page write is made in `docs/spec/rendering.md`) the tag on every task (open, closed, archived) and, on pages and in tasks' text, the `tag=` and `new=` of `[[tasks: …]]` embeds and the `?tag=` of links to `/tasks`, and with them the tag in the filters of tabs and in the "Tags of a new task" you may change (below).
Where the files it changes are kept in several stores (the main space's and a made space's, each its own repository), it is one commit per store, each in the same words without the summary or source an assistant gave (A change across several repositories in `docs/spec/rendering.md`), each marked `Zone-Step: <id>` with one id and naming only its own store's tasks (`store.LandSequence` of the kind `tag`, every part a rewrite; `TestTagRenameAcrossStores` in `go/internal/content/tagrenamestores_test.go`). In one store it is one commit, unmarked.
**Stopped between two spaces** (a commit that fails, a file changed meanwhile) it leaves the tag renamed in some of them, and says that the others keep the old tag, why, and to rename it again, where a space's part isn't committed after Commit All (`TagRenamedInPartSaid`): the browser on the new tag's view (`renamed=`), `rename_task_tag` at the head of its answer ("Tag #old isn't renamed to #new everywhere. …"), counting the commits made alone, not the tasks and pages it was to change (`TestRenameTaskTagStoppedSaysWhy`).
Cut off there by a kill nobody is told; either way the rename made again takes what is left (`TestMoveKilledRenamingATagLosesNothing`).
A list is no tag: one of that name, its embeds and its links stay.
Code stays as written, and so do a `#word` in prose and the `tags:` in pages' frontmatter, which sort pages rather than tasks.
Case doesn't matter in matching: `Shop` and `shop` are one tag, and renaming a tag to its own name evens out how it is spelled.

A name already in use (a task you see has that tag) merges the two, so it asks first: the dialog comes back saying so with a **Merge** button (editing the name takes that back; its yes names the name and the offer's digest, so it merges into that name alone), and the MCP tool wants `merge: true`.
A task with both tags ends up with one.

Refused, with nothing changed: a tag you don't see anywhere, an empty name, a name with `[ ] , | =` (they mean something in an embed), a backslash at its end (a pipe after it there would be the name's own) or a line break (`mdtext.HasLineBreak`: written into every page the rename writes, it would end a line there), or pages that can't be listed, a folder among them ("Nothing was renamed: the pages can't be listed", never read as no page naming the tag: `TestATagRenameRefusesPagesItCantList`, `SeenPagesStrict`), or a tasks file or page that can't be read, or one changed after the rename read it ("Nothing was written: “p” was changed meanwhile."; a task file's: "Nothing was written: the tasks were changed meanwhile. Try again.", naming no file; the browser's dialog comes back with the name typed), never written over.
Text not yet in git is committed first (`KeepPendingPages`).

**Tabs and "Tags of a new task"**: the rename changes each one that names the tag where its own save would let you (`tasks.PlanTagSettings`, asked per setting): a list's tabs and tags if you manage the list, All tasks' if you may change them, your own tabs of My tasks, the Inbox, All tasks and lists.
Your own tab of a list whose tasks you only read keeps the old name, as those tasks do, and so does a setting the new name doesn't fit (a filter grown too long, a character it can't hold).
Other people's own tabs are never read, changed or counted; nor is a tab you keep of a list that is gone, private or not seen by you.
In a filter the tag is renamed as a word of its own (`#a`, `-#a`, `#a|b`), whatever its case; every other text of the tab, and a tab no reader takes, stays byte for byte (`tasksyntax.EditTagSettings`).
A tag only such a setting names can be renamed too, and the new name in a setting alone is no merge.
The lists' registries (The registry) land with the tasks and pages, last in each store's commit; one you see that can't be read, or that changed since it was read, refuses the whole rename, one you don't see is never read.
After a stop between two stores, a registry changed before the start leaves that whole store on the old tag, its tasks too, never written over.
Where all spaces share one store, a rename that changes a tab of your own is one commit with your registry in it: others read it as "Change tasks" (`CommitSaid`), as where it changes a private task of yours.
Undo of the rename gives these settings their old text back as well and leaves the rest of the registry as it is; it is refused, nothing written, where one was changed since or you may no longer change it.
The dialog says beforehand how many you see and can't change ("2 filter tabs or settings for new tasks that you can't change keep the old name.", `#tag-rename-kept`, `Content.TagSettingsKept`): for who may write tasks alone, never in sharing mode, and not where a registry can't be read (the rename then refuses).
Afterwards the new tag's view (`kept_tabs=<how many>`, not said in sharing mode) and the MCP tool's answer say how many kept it: "2 filter tabs or settings for new tasks keep the old tag: you can't change them, or the new name doesn't fit there"; the tool also says how many it changed.
Both count only what you see, and name no list, tab or space.

A tag on anything shared that you see (a shared task, an embed on a shared page) is one name for everyone, so the rename reaches the tasks and pages of every space you write in; the tasks and pages of a space you aren't in, another user's personal one too, keep the old tag, as nothing is written there in your name.
A tag only you see stays yours: another user's private tag of that name is another tag and isn't touched.
What you see but can't change (the tasks and pages of a space you only read, or of an archived one, its owner's too) keeps the old tag too, and you are told so: the new tag's view (`kept=1`) and the MCP tool's answer say "Tasks or pages you can read but not change keep the old tag", beside what they say of a rename made in part (`pages.TagRenamedInPartSaid`).
Where only such would change, the rename is refused, before a merge is offered: "The tag can't be renamed: all it would change is in tasks, pages and tabs you can read but not change" (in the browser's dialog, and by the tool); where only settings the new name doesn't fit would, as a name a tag can't have.
Neither gives a number of them or names a space, and a space you don't see brings neither: you are answered as if its tasks and pages weren't there (`go/internal/content/tagrenamekept_test.go`).
A tag only someone else has is refused as if it didn't exist, a new name only they use is no merge for you, and the answer counts only the tasks and pages you see.
The rename reads only what you see: the task files of the places whose tasks you see (`SeesTasksAt`, a closed space's none) and the pages you may read (`CanSee`, listed over `SeenScope` alone; with a store per space only the stores you see are listed at all), and writes only among those (`TagOwners`, cut to the same places).
A broken or unlisted tasks file, or a page that can't be read or listed, among them refuses the whole rename, nothing written in any store, never read as one without the tag; one in a place you don't see is never read, so it refuses nothing and is never named, and that place keeps the old tag as it would anyway (`TestTagRenameSeenSkipsAnUnseenBrokenStore`, `TestTagRenameSeenRefusesABrokenSeenFile` in `go/internal/content/tagrenameseen_test.go`).
A connection given less than its user (an assistant's, `Asker.Narrowed`) is asked the same: it reads and writes only the places it was given (`TestTagRenameSeenNarrowedToDev`).
Across stores the rename is not atomic to readers: between its parts a reader sees the tag renamed in some stores only, as above.

## Touch

On a phone there is no hover, Shift or Ctrl: a long press selects or drags, a swipe plans, and targets are finger-sized.

### Touch targets

With a mouse (`hover: hover`) ⏭ shows only on hover, for the selected card, or with focus inside, left of the dates (right-click opens the menu too);
under `(hover: none)` ⏭ is hidden (the ⋯ menu has it);
⋯ is always shown.
Under `(pointer: coarse)` buttons,
checkboxes and chips get finger-sized targets (a checkbox's label reaches into the card's padding and the gap before the title, without moving the box, so a tap just beside it ticks the task instead of selecting the card; a press on the label never selects, with a mouse either),
fields use 16px text (no iOS zoom),
and cards that can be dragged can't be text-selected, nor give iOS's long-press callout (`.task-item[data-drag]`).

### Selection mode

On a phone, there being no Shift or Ctrl, a **long press** on a card let go without moving starts selection mode (`selectMode`, `.tasks-selecting`) with that card selected, and shows the selection bar even with one task or none ("Tap tasks to select", the actions disabled).
A tap or click anywhere on a card adds or drops it and does nothing else (a capture-phase click handler on the list: the checkbox doesn't complete, links don't open, no editor, no expanding); each card's checkbox becomes a round mark, filled with a tick on selected cards, and ⋯ is hidden.
No long-press drags, swipes or mouse drags while it lasts.

It ends with ✕,
Esc,
another tab,
Done or Won't do (Tag…, Today and Unplan keep it, for a next action),
or the browser's back (a phone's back gesture): entering pushes a history entry (`tasksSelect` in its state),
`popstate` ends the mode,
and ending it otherwise goes back past that entry,
so back then leaves the page as before.
A background reload keeps the selected tasks still shown.

### Long-press drag

350 ms without moving over 10px picks a card up and selects it (without scrolling).
A chip with the card's title (`.task-drag-chip`, as with the mouse: Drag and drop) follows the finger, above it where the finger doesn't cover it (below it near the top of the screen; `placeChip`), the page auto-scrolls near the edges, and release drops through the same code as a mouse drop (`touchDrop` adapters registered by each render; list touch listeners attached once).
A touch `pointerdown` sets the card's `draggable` to false (mouse sets it back; cards are marked `data-drag`), and native `dragstart` is cancelled for touch, because Android Chrome and iOS Safari otherwise start their own HTML5 drag mid-gesture.
Moving over 10px earlier is no long press: up or down a normal scroll, sideways a swipe where the card has one (Swipes) and nothing where it hasn't; a finished drag isn't a tap.
Let go without having moved over 10px, the long press starts selection mode with that card instead of dropping it; where nothing drags (Closed, or a view without dragging) the press only selects the card (`holdCard`), letting go starts selection mode, and moving over 10px first cancels it.
The browser's own long-press menu is suppressed on a card while a touch gesture runs.

### Swipes

Swipes (`swipeActions`; they may start on a date chip, which sits on the first line where a thumb starts, a mere tap still opening its picker) only move tasks in and out of Today (a filter tab of today alone swipes as Today, any other as the Open tab):

| Swipe | Does | Where |
|-------|------|-------|
| Right | Start today (on Plan also a carried-over task, committing to it again) | Open, the board |
| Left | Clear the start date | Today, the board (by day, person or list) |

No action, no movement (e.g. right on a Today task, left on an unplanned or due task).
A mostly sideways move (|dx| > 1.5·|dy|, over 10px) drags the card and reveals the label (`data-swipe-label`); past `min(110px, 30%)` it arms (`.task-swipe-armed`), and release starts the task through `startOn` (A start after the deadline), with its undo toast.
Under `(pointer: coarse)` cards have `touch-action: pan-y`; `.tasks-list` has `overflow-x: clip`.

## Keyboard shortcuts

| Keys | What they do |
|------|--------------|
| **g a** | Go to `/tasks`, all tasks |
| **g t** | Go where the Tasks link goes (My tasks, or the view you were on last) |
| **c t** | A new task in your Inbox, starting today: from any page and the same on every one (Modules → New task from anywhere in `docs/spec/navigation.md`) |
| **n** | The list's own New task |
| **j** / **↓**, **k** / **↑** | Select the next / previous task (from the last back to the first) |
| **Shift+j/k**, **Shift+↑/↓** | Take the tasks passed along (Selecting several tasks) |
| **Shift+click**, **Ctrl/Cmd+click** | Select several tasks: a range, one more (Selecting several tasks) |
| **Ctrl/Cmd+A** | With a task selected: every task shown (Selecting several tasks) |
| **Esc** | Collapse the expanded task first, then clear the selection (in selection mode: end it, Touch) |
| **Enter** | Edit the selected task (in its details beside the list, else in the dialog) |
| **Space** | Complete it, untick one just ticked, or reopen a closed one (on several selected, all of them) |
| **Delete** | Close the selected open tasks as won't do (a task is never deleted); with Ctrl/⌘ it is the page's Delete page, and the tasks stay as they are |
| **→** / **l**, **←** / **h** | With one task selected that has a description or comments: open / close them; open, they stay open as j/k move on (Expanding a task) |
| **f** / **F** | Start the selected tasks today / tomorrow, on every tab |
| **1**–**7**, **0** | Start them on that day of the Plan board (1 today, 2 tomorrow …), unplan them; on every tab |
| **i** | The importance of the selected task, in turn high, low, normal; several selected all get what follows the one selected last (Importance) |
| **t** / **T** | The selected tasks' tags: add, remove (Tags on several tasks) |
| **m** | Move the selected tasks to a list |
| **a** | With someone to assign to: assign the selected tasks (Assigning tasks in `docs/spec/users.md`) |
| **Shift+F10** / menu key | The selected task's ⋯ menu (on several selected tasks, the selection's) |
| **Ctrl+Shift+↑/↓** (or **Ctrl+Shift+J/K**) | Move the selected tasks within the manual order (in a sort, a notice says to press **o** until Manual; Sections) |
| **Ctrl+Z** | Undo what was just done to a task, while its notice shows (not while a dialog is open, nor in a text area or a text field such as the filter, where Ctrl+Z undoes the typing) |
| **o** | On every tab: the order, manual, by deadline, newest first (Sorting) |
| **d** | On every tab: how it shows its tasks, in turn: one list, Plan, by person, by list, as far as the view offers them (The tabs and the Open tab's control) |
| **Tab** / **Shift+Tab** | The next / previous tab (on the Tasks page, or on another page while a task is selected or the focus is in the list; Closed is not in the cycle) |
| **/** | Opens the filter field (Esc closes it) |
| **#** | Opens the filter field, starting a tag |
| **@** | With someone else in the wiki: the filter field opens, starting an assignee's name |
| In a suggestion list: **↑**/**↓**, **Tab**/**Enter**, **Esc** | Pick, take, close (Tag completion) |
| In a chip field: **Backspace** at its start | Remove the last chip (Tag chips) |
| In a menu or a list dialog: **↑**/**↓**, **Enter**, **Esc** | Go through the rows, pick, close |
| In a task's ⋯ menu, on the Start row: **←**/**→** | Along its buttons |
| In the edit modal: **Ctrl+Enter** or **Ctrl+S** (**Cmd** on a Mac) | Save the task (Ctrl+Enter in the comment field saves the comment) |
| In the edit modal: **Alt+C** | Go to the comment field (a task already made) |
| In the edit modal: **F2** | Switch the description between Edit and Preview |
| In the edit modal: **Enter** in Tags or Assignee | Make the typed word a chip rather than saving |
| In the edit modal: **Tab** | The next field (Tab order in the dialog) |
| In the edit modal: **Esc** | Cancel: close without saving |
| In the details beside the list | the edit modal's keys, but **Esc**: back to the list, discarding nothing |

The shortcuts dialog (`?`, The shortcuts dialog in `docs/spec/navigation.md`) lists these keys in four groups (select, act on the selected, plan the selected, view) and the edit modal's in a fifth; a key added here goes there too.

While a menu, a dialog or the sidebar lies over the page (`covered`), these keys do nothing to the tasks, nor while one of the sidebar's links or buttons has the focus: Enter and Space there do what it does.
The sidebar's own button, which has the focus once the sidebar closed, keeps Enter, Space and Tab alone.

The tasks' keydown runs before the page's shortcuts, so while a `g`/`c` prefix waits for its second key (`keyPrefix` in `js/util.js`) the tasks leaves that key alone: the t of **c t** or **g t** never opens the bulk tag dialog on a selected task.

## How it works

What the task app is built on: its code, how a page brings its tasks and keeps them current, which tasks a view takes, the lists' registry, the files, and what a start does over them.

### The code

Server side is `go/internal/web/tasksapi.go` (the `/api/tasks/*` routes, `tasksRoutes`),
`go/internal/tasks/tasks.go`, `taskfields.go`, `taskbatch.go` and `taskundo.go` (the writes, which the MCP tools share) and `go/internal/web/tasksembed.go` (the embed's HTML, `taskCounts`) on top of `go/internal/taskfiles` (the files: where they are, read and written under one lock), `go/internal/taskmodel` (a task and its file's format) and `go/internal/tasks/tasklogic.go` (recurrence, completing, history, comments, task backlinks) and `go/internal/tasks/tasksyntax.go` (the syntax in page text).
Client side is `tasks.js` (DOM, one instance per embed, its parts in `js/task*.js`: The task app's modules in `docs/spec/rendering.md`) plus `tasks-core.js` (pure logic, tested under Node).

Whose tasks and lists are is a type, `taskmodel.Owner` (`go/internal/taskmodel/owner.go`): everyone's (`SharedOwner()`), a user's (`UserOwner(name)`) or a made space's (`SpaceOwner(group)`).
It is a struct whose text is unexported, so only those constructors make one.
It is written as text in one way (`String`: `""`, the user's name, `@<group>`), and `ParseOwner` makes an owner of such text; only `GobDecode` reads one from text (the search's saved records of a task archive; no file holds an owner: Storage), and no `UnmarshalText` reads one from JSON, and it answers what is asked of it (`Shared`, `User`, `Group`, `Personal`, `Private`).
Owners compare (`==`), sort (`Compare`), key a map and are written in JSON (`MarshalText`) as their text does.
The zero `Owner{}` (a field never set) is no one's: every question answers false for it, it is written `<no owner>`, never the shared owner's `""`, and that text is read back as it (`ParseOwner`), `Check` refuses it (`taskmodel.ErrNoOwner`), and so do the task store where an owner's files are read strictly or written, `MayWriteTaskFiles`, JSON and gob; `OwnerFolder` files it in no one's folder, so its place (`OwnerPlace`) is no one's.
Where an owner is read from a path or an address and none is there (`FileOwner`, `ListsOwner`, `FolderOwner` with `ok` false), the answer is the zero `Owner`, not the shared one.
Outside that file the compiler refuses an owner converted from or to a string or spelled as a constant, and nothing takes an owner's text apart or spells text into a constructor (`TestAnOwnerIsAskedNotSpelled`, Guards in `docs/spec/testing.md`): the task store, the access code and the rest make an owner with the constructors and ask its methods, and who sees an owner's tasks is `OwnerPlace(owner)`'s question (`go/internal/access/place.go`).
"@" alone, which no door makes, is no group's and a user's to `User` and `Personal` (where its files would be, whose its list is) but not to `Private` (whether a task says it is private, which goes by the text's first letter), and `UserOwner("")` (no user) is the zero `Owner`, no one's, never the shared owner.

### The embed's HTML

`go/internal/tasks/tasksyntax.go` holds the syntax, `go/internal/web/tasksembed.go` the HTML: `TasksRE` finds the directive and `ParseTasksParams()` parses its `key=value` pairs.
`processTasksEmbeds()` (the `tasks` kind's view, `tasksView`) swaps each one for a numbered placeholder before rendering, and `injectTasksEmbeds()` replaces each `<p>PLACEHOLDER</p>` with `buildTasksEmbed()`'s HTML (`templates/tasks_embed.html`) afterwards.
The embed passes its params as `data-init-*` attributes; it carries no script: `tasks.js` (an ES module `zonewiki.js` imports on every page) starts every `.tasks-app` on load (`initTaskApps`, marking each `data-ready`).
Element ids get a `-<n>` suffix after the first embed, so a page can hold several.

**Headless instance**: `buildTasksEmbed(…, headless)` renders the app hidden, for pages that only need its edit modal (the editor's Make task, Task references in `docs/spec/rendering.md`).
`openEditModal(null, opts)` takes, besides `tags`, a starting `title`, `description`, `start_date` and an `onCreated(task)` callback; `titles` instead of `title` is batch mode (one task per title, the fields shared, `onCreated` gets the array).

### A page brings its tasks along

A page view with a task list (and `/tasks`) carries, once, the open tasks its lists show (`scopedTasks`: those of any of the lists' scopes, so My tasks or one list doesn't carry every open task the user sees; a list of every task, All tasks or a tag's view, takes them all) as `GET /api/tasks` answers them
and their notes' and comments' HTML and the notes' `keys` as `POST /api/render-notes` would (`tasksInitial`: a `<script type="application/json" class="tasks-initial">` data block, which no browser runs; `<`, `>` and `&` in it are `\u` escapes, so no task's text ends it).
The block is the first child of the page's first list's own element (`.tasks-app`), where `js/taskdata.js` looks for it: not by an id, which a page's raw HTML could give one of its elements first, handing the lists tasks of its own whose notes' "rendered HTML" would go into the cards as it is; and a page's raw HTML makes no `<script>` (Raw HTML in `docs/spec/rendering.md`).
**Up to 150 tasks** (`lazyTextsFrom`): a page whose lists show more brings none of them, and each list asks for its tasks when it starts, as below.

A team's All tasks is megabytes of JSON; a page is sent as it is, while **what `GET /api/tasks…` answers goes gzipped** to a browser that takes it (`gzipTasks`, `writeJSON` in `go/internal/web/server.go`: an answer of 1 KB or more).
Only those answers: they hold the user's text and nothing secret beside it (no token, no form's field), which is what compressing the two together would give away; pages go uncompressed.

The lists the page starts with draw from it, each from its own copy, with no request (`initialTasks` in `js/taskdata.js`, `keepRendered` in `js/tasktexts.js`), so the list is there when the page is rather than two round trips later.
Every later load asks the server for the list's scope (`GET /api/tasks?list=`, `?lists=`, `?list=mine`: `scopeQuery`; the server's rule is the one `inScope` has in the browser), and so does a list that starts later (a preview's, the hidden one a page without a list fetches for its dialog): `initTaskApps` forgets the tasks once the page's lists have started.

### Keeping lists current

Several embeds per page work: each instance keeps its own task array, and a write in one refreshes the others (`refreshOtherInstances`).
Every instance also reloads on `visibilitychange` and bfcache `pageshow`, so a tab left open for days shows current tasks and today's day sections.
`refreshIfIdle` skips the reload while a drag, swipe, ⋯ menu or edit modal is in progress.
A reload whose answer a write of a task overtook (`updateTask` answered while the tasks were on their way) is from before the write, and asks again (`wrote` in `fetchTasks`), so it never puts a task back as it was.

**What someone else changed shows within a minute**, without fetching tasks to find out: the server has a word for the tasks a page holds (`TasksWord`, `Store.Word`: the start's time and a count of the writes to those lists' files and to the registries the user reads; not a file changed by hand), which `GET /api/tasks` and `GET /api/tasks/due-count` answer in the `Zone-Tasks` header and a page's own tasks bring along (`"word"` in `tasksInitial`).
It says nothing of what changed in those lists.

**It is of what the page holds**: a page whose lists each show one list (or an Inbox) names them (`?held=a,b`, `pageScopes` in `js/chrome.js`), and a write to another list, or to another user's own tasks, leaves its word as it is; a page that holds more (My tasks, All tasks, a tag's view) has the word of every list its user sees.
So among a hundred people a list isn't loaded again all day for writes it doesn't show.

The page keeps the word of the tasks it holds (`<body data-tasks-word>`, `js/taskdata.js`); the due count it asks for every minute while it is used (`refreshDueBadge`, `whileUsed`) says the server's, and when that is another one the lists load again (`zone:tasks-changed`, `refreshIfIdle`; a list that was busy is told again the next minute).
After the page's own write the word is taken as its own.

**A long list of every task loads again at most every five minutes** (All tasks or a tag's view with more than 150 tasks; `EVERY_MS`, `holdsEvery` in `tasks.js`): in a team some task changes every minute, and such a list would load all of them again each time.
It is told once and loads when five minutes have passed since it last did; coming back to the browser tab, and the page's own writes, load it at once, as any list.

### Scopes

Which tasks a view takes (`inScope`, `paramsScope`; `inScope` in `tasks.js`):

| View | Takes |
|------|-------|
| a list (`list=<name>`) | the tasks in that list |
| the Inbox (`list=inbox`) | those in none |
| My tasks (`list=mine`, `MineScope`) | what its rule says (My tasks); to a viewer every task |
| several lists as one (`?lists=a\|b`, a request's: the task API's and Export's, no embed's) | those in any of them |
| All tasks (`list=all`, an embed with no `list=`, including `/tasks`, URL `?tag=` notwithstanding), a `tag=` embed, the main Closed count | every task |

A task tagged `sam` belongs on a Sam page whatever list it is in, so a `tag=` embed takes every task.
`ScopeFilter` gives a scope's tasks for a user.
The due count is My tasks'.

### The registry

The lists are in `lists.json` beside the task files (`go/internal/taskfiles/lists.go`; `ListsName`), the shared ones in `_tasks/lists.json`, a user's private ones in `~/<user>/home/_tasks/lists.json`, read and written under the task files' lock, atomically, committed to git.
A group's lists are in its folder's own registry, `<group>/_tasks/lists.json` (How a group's list is kept).

```json
{
  "lists": [
    {"name": "shop", "view": "Shopping", "keep": "1", "home": "off", "tabs": [
      {"name": "Catalogue", "open": "1"},
      {"name": "Shopping", "filter": "by:today", "limit": "8"}
    ]},
    {"name": "task", "tabs": [
      {"name": "Open", "open": "1"},
      {"name": "Today", "filter": "by:today"}
    ]}
  ],
  "pinned": ["task", "shop"],
  "mine_unassigned": ["task"],
  "mine": {"view": "Today"},
  "inbox": {"view": "open"},
  "order": ["0b7c…", "9e21…"],
  "all_tabs": [
    {"name": "Next 2 days", "filter": "by:+1", "group": "day"}
  ],
  "list_tabs": {
    "task": [
      {"name": "Mine", "filter": "@me"}
    ]
  },
  "mine_tabs": [
    {"name": "Open", "open": "1"},
    {"name": "Today", "filter": "by:today", "limit": "5"},
    {"name": "Work", "filter": "#work", "sort": "due"}
  ],
  "inbox_tabs": [
    {"name": "Open", "open": "1", "limit": "20"}
  ]
}
```

That is a user's registry; the shared one has `all` (All tasks' settings) and `all_tabs` (everyone's, with Open) in place of `mine_unassigned`, `mine`, `inbox`, `order`, `mine_tabs` and `inbox_tabs`.

Each list is one line: its name and its settings (`view`, `group`, `keep`, `new`, `home`), with `owners` where it has them, their values text as an embed writes them, a setting that isn't set no key.
Each tab is one line too: `name`, `open` (`"1"`, the Open entry) or `filter`, `group`, `sort`, `limit` (`EncodeTabs`), in the order the control shows them; the tabs keys come after the others, A–Z, as unknown keys do.
So a list or a tab can be added or changed by hand in one line, and a commit shows the one that changed.
A list's shared set of tabs, `tabs`, is the one part of its entry on lines of its own, a tab a line, so a commit shows the tab that changed.

| Key | Holds |
|-----|-------|
| `lists` | The lists, a line each |
| `pinned` | A user's pins in theirs (Pins); the shared one's from before the wiki was named is read by no one |
| `mine_unassigned` | The shared lists whose unassigned tasks a user has in their My tasks (Show unassigned in My tasks), spelled, renamed and dropped as pins are |
| `all_hidden` | `true`: the user took the line All tasks out of their sidebar (All tasks) |
| `mine` | The settings of My tasks (a user's own) |
| `all` | The settings of All tasks (the shared one) |
| `order` | The manual order of My tasks, as task ids (the same owner as `mine`) |
| `inbox` | The settings of the Inbox (a user's own) |
| `mine_tabs` | My tasks' tabs (a user's own), a tab a line; without it My tasks shows Open and Today (A new user's Today) |
| `inbox_tabs` | The Inbox's tabs (a user's own), a tab a line |
| `all_tabs` | The tabs of All tasks: everyone's in the shared one, a user's own in theirs (no Open entry), a tab a line |
| `list_tabs` | A user's own tabs of lists (in theirs): an object keyed by the list's address as pins keep it (`todo`, `dev/todo`, `private/todo`), a set a key, a tab a line |

A view without its tabs key shows the default, Open alone (`TabsIn`, `DefaultTabs`, `ListTabsOf`), and nothing is written for it; a user without `all_tabs` has no tabs of their own on All tasks.
A list made by Zonewiki, by New list… or as the space's `general`, has its `tabs` stored from the start, Open alone (`NewListEntry`).
A list's `tabs` is read as everyone's of All tasks, when the list is drawn (`ListTabsOf`); a key of `list_tabs` as your own of All tasks, with no Open (`OwnListTabs`).
`list_tabs` is changed a key at a time, never written whole: every other key keeps its value as the file has it, byte for byte, be it no set of tabs (written by hand), and a key is looked up by the address exactly as Zonewiki writes it (another spelling is kept, never shown).
A `list_tabs` that is no object is left as it is (logged), and a save of your own tabs of a list refuses on it (`SetOwnListTabs`), never replacing it; `null` counts as none.
A list's tabs follow it: its `tabs` go with its entry when it is renamed, moved or shared, and go when it is deleted; the keys of `list_tabs` are renamed and dropped as pins are (`RenameRefs`, `DropRefs`), in the registries of who sees the list where the rename, move or delete reaches, and a registry whose tabs alone change is written too.
A key renamed onto one already there (a stale key of a list gone) takes its place.
The delete of a list in a private space drops its pins and tabs in its user's own registry too.
A tab that is wrong (written by hand) is left out and logged, and a set is mended as a save would be refused, never dropped whole: of several Open entries the first is kept, of two tabs with one name the first (one left out claims no name), of more than 12 filter tabs the first 12, filter tabs without Open get the default's Open first, your own tabs of All tasks keep no Open; what is left out is logged.
A set with Open alone is a set, kept as it is (`tabsFrom`).

**Older wikis**: a wiki of format 2 kept a view's tabs in `labels`, `limit` and `view`; this release doesn't open such a wiki (The data format in `docs/spec/deployment.md`).

A setting in `mine` or `all` whose value is none of its values (`"view": "focus"`, a name from before, written by hand) is left out and logged, the settings beside it stay (`ValidSettings`: My tasks keeps its `group` with a wrong `view`); the next save of those settings writes them without it.
It is read leniently (a value of another kind as text, a list without a name left out, a name twice once, unknown keys kept and written back A–Z: `"mine": true` is no settings, a `default` of before 2026-11 is a key Zonewiki doesn't know) and written in one format; a file that is there but unreadable refuses every write (`ReadListsStrict`: never an empty registry, which would drop every list).

### Storage

The tasks are plain JSON files in the wiki, committed to git; this is where they are and how Zonewiki reads and writes them.
They are JSON because markdown can't safely hold their dates, lists and comments.

#### The task files

- `_tasks/lists.json` is the lists' registry: the shared lists with their settings and the settings of All tasks; each user's own in `~/<user>/home/_tasks/lists.json` (their private lists, their pins, their settings of My tasks), and each group's in `<group>/_tasks/lists.json` (its lists). It is no tasks file (The registry).
- The tasks' files live in the `_tasks/` folder (each user's private tasks in `~/<user>/home/_tasks/`, and a group's lists' tasks in `<group>/_tasks/`, the same files: Private tasks' files, below): open tasks in `tasks.json`,
  closed ones in `closed.json` (flat JSON arrays, committed to git on change).
- **Each list has its files in a folder of its own**, `lists/<name>/` in its owner's `_tasks/` (`_tasks/lists/shop/tasks.json`, `closed.json`, `closed-YYYY-MM.json`; `dirOf` in `go/internal/taskfiles`); the tasks in no list (an Inbox's) are in `_tasks/` itself.
  The main space's file of those is made, where it is missing, only by a write that holds main-space tasks: a write of another space's tasks alone holds no file of the main space, so its commit tells the main space's readers nothing (`writeOpenLocked` in `go/internal/taskfiles`; `TestChangesTellNoOneOutsideOfTheFirstTasksOfAPlace`).
  A file is written whole and kept whole in git at every change, so a write costs what its list weighs, not what the wiki weighs (the bench, `tests/bench_tasks.py`: The bench in `docs/spec/testing.md`, measures it at a team's size; Packing the repository in `docs/spec/deployment.md` keeps the repository small).
- Which list a task is in is still the task's to say (its `list`); the folder is where a write files it.
  A read takes every folder of an owner (`dirs`), so a task found in another list's folder (a file moved by hand) is read all the same and filed where it belongs by the next write of its owner's tasks, or at start.
- A task that moves to another file (another list, its open file to its closed one and back, a month's archive) moves between two files in one commit (to another space in two, one in each: How a move between two spaces is made in `docs/spec/spaces.md`), and the file that takes it is written before the one that loses it, so a write killed halfway leaves it in two files, never in none, and one task in two files is one task to every reader, in its newer state (the copy whose history goes on from the other's, whatever the times in it say, as the clock may have been set back: it has the other's last entry; where neither does, as in copies changed by hand, or where one write described a task just described by the same user and closed or reopened it, which only moves the last entry's time, by the history's last change, then its number of changes, then the closed one: `newer`), in its owner's open or closed files (`unique`, which of two equally new copies takes the one whose list the registry has: a rename stopped part way leaves such two) as in its open file and its closed one (`oneOfTwo`; a reader of the open tasks looks at the open files and this month's closed ones, `twice`, not at an earlier month's archive; a write and `Store.All`, which read the archives anyway, look at those too); the next write of it leaves it in one file.
  So a closed task both in `closed.json` and in an archive of its owner is in the Closed view once, its newer copy (of two as new the one whose list the registry has, else `closed.json`'s), in the year that copy was closed; the list, its page, its count and the years offered read it the same way (`closedOfYear`; `TestAClosedTaskInTwoFilesIsInItsYearOnce`).
  A year's view reads `closed.json` and that year's archives alone, so two archives of different years that both have the task show it in both years, and where an earlier year's archive has the newer copy, `closed.json`'s still shows in its own year, until the next write of it: telling would take reading every archive for each view.
  The same id in the files of two owners is two tasks, in the Closed view as in the lists.
- **Two tasks of one id** (a copy by hand, a pull, a move that stopped) are told apart by their space, `<id>@<space>` (`TaskRefText` and `ParseTaskRef` in `go/internal/place/links.go`, the one place it is made and read).
  The browser is given it for every task (`APITask.Full` in `go/internal/tasks/taskalias.go`; a page's linked tasks' `data-task` too), so a task's name changes only when it moves to another space, never because another copy comes or goes, or a file breaks or heals.
  It tells nobody of a space they don't see: who sees a task sees the space it is kept in, and the task's `space` says it as well.
  Assistants, and the links to a task (a chip's, a search result's, a page's linked tasks', Changes'; `recent_changes` names a task so too), have it only where its reader sees both, on both copies, asked over the open, closed and archived tasks of every place they see (`TaskNames` in `go/internal/tasks/taskname.go`), so a copy keeps its name when the other is closed.
  While a file of a place they see can't be read and what is in it was never read since the start, that can't be told of any task: each is then called `<id>@<space>` to them too, and the lists and the writes go on (`TestTheTasksGoOnBesideAnUnreadArchive`).
  The name can't reach another task meanwhile, and for who doesn't see that place nothing changes; a write by the name of a copy in the unread file is refused as one of a file that can't be read, never answered as of no task.
  A write or a read by that name takes that copy alone and leaves the other as it is (`TestAWriteByACopysNameKeepsTheOther`, `TestEachTaskRouteTakesTheCopyNamed`); a batch takes both where both are named.
  A write by the bare id takes the first the user sees, the order included, and is refused where they only read that one; one of several (tags, complete) takes the first they may write (`FirstOfIDs`).
  A delete by the bare id is refused (409) where the user sees two, with both names, and deletes nothing, alone or among several (`whichTask` in `go/internal/tasks/tasks.go`, `TestADeleteByAnIDThereTwiceIsRefused`): a page loaded before there were two would delete the other one.
  It counts only what they see: beside a copy they don't see, or a file that can't be read, the delete goes on as of the only one.
  A space left out because its own file can't be read (who is in it isn't known then) counts as one whose copies they don't see: the other copy has the bare id meanwhile.
  A name whose space the user doesn't see, or there is none of, is no task's, in the same words.
  A move made on the page is followed by what the page holds of the task, in its other lists too: the rows, the selection, the open form, what a refused save had typed, a comment still waiting for its file (`js/tasknames.js`, `tests/test_task_names.py`), until the server names a task by the old name again.
  A task moved to another space elsewhere (by someone else, in another tab) isn't followed: under its name there is none any more, so the form left open on it says that it is no longer in this list, a save is refused, and what was typed stays there to be copied out, or, the form closed by then, is offered by a notice (Two people on one task). Neither it nor a write goes to another copy of the id.
  An upload's `task` takes the name too, and the bare id only where it tells which is meant (A task's files).
  The page sends the name the form showed as the files were added, for each of them and again after the question about a taken name (`uploadTask` in `js/tasknotes.js`), so a file never follows a task that moved meanwhile, though the page knows it by then. A new task's upload sends its id alone.
  The bare id stays in `[[task:…]]`, the address of a task's file in its text, the order of My tasks (the two have one place there), watches and what was looked at.
  A write goes in two rounds (`writePlanned`, over the files `plan` says each task goes to): first every file with what it gains and still with what it loses to another file (a file that only loses stays as it is), then those that lose one without it; so a task closed or reopened, a move whose file in the space it enters fails, a task closed in an earlier month and two tasks that swap files in one write all stay in a file.
  A file that loses a task and can't be read when the write comes to it (changed on the host since the write read it) refuses the write rather than being taken for empty.
  A write that moves nothing is one round, and reads no archive nor any file but those a write of its tasks reads anyway (the open files and this month's closed ones, parsed already: A write of tasks reads their own files, below).
- **A write of tasks is all or none**: its files are handed to the wiki's store as one landing (`landTasks` in `go/internal/taskfiles`, the store's `Land`), which puts every file in place or none: a write that fails at any of its files (a full disk, a sync the disk refuses) changes nothing, and is said as a write that couldn't be saved.
  One the store placed and then couldn't finish says so instead (`landingSaid` in `go/internal/web`, by what `pagefiles.LandingLeftBy` reads of the error, the task API's 500 (New list…'s, its form's and the settings' too) and an assistant's tool alike, for a page's write as for a task's, the error in the log): a take-back that failed itself (`storage.ErrTakeBack`), or a change made in some of its places only (`pagefiles.MadeInPart`), "Saved in part, not committed: check it (Zonewiki's log says what failed).", one some of whose files were changed before its commit (`storage.ErrPutBack`) "Not saved whole: its files were changed meanwhile or may not be safely on the disk. Check it, then do it again (Zonewiki's log says more).", and one placed and not committed (`storage.ErrNotCommitted`, or a `WriteError` of a change made) "Saved, but not committed to the history (Zonewiki's log says why)."; neither names a path of the server, though the store's own error names the folder it kept the old files in, or a file it couldn't write (`TestATaskWriteThatFailedAfterPlacingSaysWhatItSaved`, `TestARenameTaskListOnAFullDiskSaysNoPath`).
  A move of tasks to another space that stopped isn't saved: "Moved only in part: a task may be in both its old and its new place", with why and what to do (A move that stopped or was cut off in `docs/spec/spaces.md`; `ErrInBoth`, `stoppedAnswer` in `go/internal/taskfiles`; `TestATaskWriteUncommittedAcrossSpacesIsNotSaved`).
  Where all is in place and only the last part's commit is missing it is "Saved, but not committed", as is a write in one space.
  Every branch of a joined error is read, "in part" first, and a change not made beside one placed and not committed is "in part" too; a change not made alone stays its own whatever it wraps (`TestLandingSaidReadsEveryBranchOfAJoinedError`).
  What was saved is said before a refusal or an unreadable file among what failed (a new list's pin, refused by the user's own home): either alone says that nothing was (`TestANewListWhosePinIsRefusedIsSavedInPart`).
  An assistant's `create_task` so failed is given the task it made after those words, so a retry finds it rather than makes it twice (`TestASavedCreateTaskNamesTheTaskItMade`).
  A task file left so is no page's draft: the exit's `CommitDrafts` commits it as the next task write's catch-up would, under the task files' lock ("Save tasks not committed before", by whoever wrote it, a `Task:` trailer for each task it changed), so the next writer's commit carries only their own tasks; a task's upload or a registry left so is committed as any draft, in its writer's name (`TestCommitDraftsCommitsAFailedTaskLandingInItsWritersName`).
  A file whose tasks can't be read is committed in its writer's name all the same, apart and without `Task:` lines, and one writer's failure stops no other's: each is logged, and every writer's files are tried (`LandTaskDrafts`, `TestCommitDraftsGoesOnPastAnUnreadableTaskDraft`).
  A task file or `lists.json` a killed run left uncommitted has no draft after the restart: the next start commits it the same way, before its other commits and in Zonewiki's name, since who wrote it was in that run's memory (`CommitLeftTaskFiles`, `TestAStartCommitsATaskFileLeftUncommitted`); so on SQLite, which keeps a draft's writer in the database and so names them beside it (`Co-authored-by`, `TestSQLiteAStartCommitsALeftTaskFileFirst`); pages and a task's other files stay uncommitted.
  One Zonewiki itself left so (a start's filing, `ArchiveOldClosed`) is committed at the exit as Zonewiki's, never in a user's name (`TestCommitDraftsCommitsZonewikisOwnTaskDraftAsZonewikis`), and so by the next task write's catch-up while Zonewiki runs (`TestTheNextTaskWriteCatchesUpZonewikisOwnFailedLanding`).
  Both commit the files as they are through the task store's own landing (`Store.Land`, a Landing of `Also`), never as files written above the store.
  What was written with it above the store (a list's registry, an undo's pages) is committed alone where the store refuses the landing before placing anything (a file changed by hand, busy) or takes back all it placed (a full disk), as where the write's plan is refused: never left on disk uncommitted.
  Its rounds are the landing's order; where it changes the files of more than one owner, or where a file both gains and loses tasks (two tasks that swap files, a close beside an edit in the same open file, a recurring task's close, an undo that reopens one task and closes another), the last file of the first round is a barrier (`storage.Write.Durable`: every file before it on disk, bytes and folder, before any after it is placed), and such a file is named once before the barrier and once after it: one write of its last text would place it before the file that gains what it loses, and a kill between would leave that task in no file.
  Between owners the last file of the second round is a barrier too, so every loss, a removed file's folder among them, is on disk before the write is said done, and a sync that fails there takes the write back whole (`TestAFailedSyncOfARemovalFailsTheMove`).
  Without a barrier (every file only gains or only loses) each file is named once, with its last text, the losses after the gains.
  A file made new is a barrier of its own where Zonewiki doesn't sync (ZONE_SYNC off): one a crash left empty would refuse every write after.
  Each file it overwrites or removes is landed only if it is still the file the write read (its stamp, `storage.Expect`), and a file it makes only where none is: a file changed by hand meanwhile refuses the write in the words of a file that can't be read ("please retry"), never overwritten; the write rests on the caller's read for it (`ReadForWriteLocked`, `ReadTasksForWriteLocked`: the stamps of the files of the spaces it writes in, `baseOwner`), so an edit made after that read refuses it too, even one that only reformats a file the write reads again; a file the write can't read (other than not there) refuses it too, never taken for missing nor for unchanged, and so does a folder whose archives can't be listed or that holds a link in an archive's name, never taken for one without archives (`archivesOf`, `TestAWriteRefusesWhereTheArchivesCantBeListed`).
  Only a kill (the process, the host) can stop it part way, and leaves a task in two files at worst, never in none (`TestAWriteStoppedAtAnyFileLosesNoTask`, `TestATaskWriteStoppedByTheFaultPoint`); a take-back that fails itself (`storage.ErrTakeBack`) leaves it so too.
  **One owner's files keep one task of an id**, so a task isn't filed where its owner to be has another of its id, open, closed or in an archive: a move of a task, of several, of a list or of a deleted list's tasks is refused whole, nothing written, by whichever door (`oneOfEachID`, `TestAMoveBesideATaskOfTheSameIDIsRefused`): "Nothing was written: there is another task with the same id where this one would go, and only one of the two could be kept there. Delete one of them, or leave them apart."
  So is one closed in a month whose archive there, which the write reads only to file it, holds the other (`joined`, `TestAnUndoOfAnArchivedMoveKeepsTheOneThere`); the owner's own older copy of the task there gives way (`TestAnArchivedTaskReplacesItsOwnOldCopy`).
  It is asked after the right to write there, so only who sees that owner's tasks is told; an undo of a move is refused so as one changed again since.
  Within one owner the next write of it leaves it in one file (`unique`, `oneOfTwo`); two owners' tasks are never made one: each stays until it is deleted.
  Where the two in one owner's files aren't alike (a hand copied a task's block and changed it; the list apart, which is the file's to say), the write or the start's filing that drops one first commits the task files holding them as they lie, where the newest version lacks one of them (`keepDropped`, `keepTaskText`, `TestADroppedTwinIsInTheHistory`); then the server's log says once the id, by file and place which is kept and which isn't, and that its text is in the space's history, never the text itself.
  Where that commit fails or can't be told, the write is refused, nothing dropped, and a start leaves that owner's files for the next (`TestADroppedTwinThatCantBeCommittedRefusesTheWrite`, `TestADroppedTwinWithAnUnreadableHistoryRefusesTheWrite`); a wiki without a history makes the write, and the log says the text is gone.
  Identical copies are one task: nothing is committed or logged for them, and a write that drops none runs no more git than before (`TestADroppedTwinIsKeptFirstAndLogged`).
  The files of a task filed under another owner go along in the same landing, after its task files, all or none with them (`Carry`), to the owner whose files didn't hold its id before, never to a third with a task of that id (`sides`, `TestAMovedTasksUploadGoesWhereItGoes`); a landing refused or taken back moves none, and one across two stores killed between leaves the task and its files in both.
- **A list's registry lands with the write that changes it**: a write of a registry (`WriteListsOf`, a list made, renamed, moved, deleted, a pin, the settings of My tasks or All tasks) is pending in the write in progress, not on disk, until it lands, first in the landing of the write's tasks (a barrier: the registry on disk before the task files naming its lists are placed; one that only takes a list away after the files its tasks go to: Deleting a list; a renamed list's after the files its tasks go to and before the first one taken away, so a rename stopped before it leaves the old name with its tasks: `registryBetween`; of a moved list's two, the one it leaves last: `registryLast`), or alone where the write has no tasks (`CommitFilesLocked`, `commitLists`); each expects the file as it was at its first write, so a hand edit since refuses it, the edit kept (`TestAPendingRegistryLandsExpectingTheFileAsItWas`).
  While it is pending, the registry's readers read its text (`ReadLists`, `ReadListsStrict`, `RegistryStamp`, `StrictRegistry` and so `OwnerHolds`), but nothing keeps what they read of it: the spaces' list names aren't kept by its word (`RegistryPending`), and one that never lands (its write refused or failed) is dropped at the lock's end, logged, the readers' word changed, the file as it was (`TestAPendingRegistryNeverLandedLeavesTheFileAsItWas`, `TestTheSpacesListNamesNeverKeepAPendingRegistry`).
  A reader outside the task lock may so briefly see a registry change that has not landed yet, and one that is then dropped: an accepted window (2026-12-13), the same on the git and the SQLite store.
  What its user is told follows from what the landing placed: placed but not committed is "saved, not committed"; refused before anything was placed is not saved, never "not committed" (a hand edit since: "The lists have changed since. Reload and try again."; a full disk: "the change of the lists is not saved", never the store's text, which may name a path on the server, `TestARenameTaskListOnAFullDiskSaysNoPath`), and a refused registry beside what else the op saved (a rename's pages, another place's pin) is "saved in part" (`listsLanded`, `TestListsLandedRefusedBeforeWritingSaysNotSaved`). A new list placed but not committed keeps its creator's pin (`TestListsLandedNotCommittedKeepsTheCreatorsPin`). A rename whose own landing isn't placed keeps the list's name, and nothing of another place lands (Renaming a list).
  Other users' pins and other spaces' registries a list's write changed land apart, as Zonewiki's, one landing per space, asking no room (`LandApart`); a move's re-pointing of links in other places (`LandPlace`) asks no room either, as an edit doesn't.
- A list's file left without a task is removed, and its folder with it; a list's rename files its tasks into the folder of the new name in the rename's commit, one landing with the rename's pages and registries (`PlanFiledLocked` and `WithPendingLocked`, the registries pending till then; an owner whose files can't be read refuses it whole).
  A list's name that is no folder's name (a dot first, a path separator: none a list can be given, but a file edited by hand may say so) has no folder: its tasks stay with those of no list.
- `atomicfile.Write` creates the folder, so a new wiki gets it on the first write.

#### Closed tasks by month

`closed.json` holds those closed in the current month (and any without a usable date), `closed-YYYY-MM.json` those of an earlier month (only such a name is an archive).
So completing a task writes a month's closed tasks, not a year's: a file is written whole and kept whole in git at every change, and in a large wiki a year's is megabytes.
Write routes read the closed files they need (Reading and writing) and `planClosed` files each task by its completion month, writing only files whose tasks changed, and removing an archive left without a task; startup does the same (`ArchiveOldClosed`) for a month's end without writes, one landing per store (the store an owner's task folder lies in), each all or none and a whole write of its own, in the stores' order; an owner whose folder is no store's is left alone and is an error; one refused or taken back is logged and tried again at the next start, the other stores' still landing (`TestArchiveStoresOneLandingPerStore`, `TestArchiveStoresFirstUnreadable`, `TestArchiveStoresSecondUnreadable`, `TestArchiveStoresOwnerOfNoStore` in `go/internal/taskfiles/archivestores_test.go`; a start without git, `TestArchiveStoresStartWithoutGit` in `go/internal/tasks/archivestores_test.go`).
So archived tasks can be edited, reopened and tagged like any other; Closed shows them by year (see Closed), reading that year's files.

#### Reading and writing

All mutations go through one lock (`TaskFiles.Lock`, `go/internal/taskfiles`) and atomic writes (temp file + rename, `go/internal/atomicfile`); the server handles requests concurrently.
**A read waits for a write's files, never for its commit** (`Store.view`, `Hold`, `Release`): a write holds the lock from its read to its commit, one write at a time;
readers (`Open`, `All`, the Closed readers) don't take it.
They share a second lock, which a write holds alone while the wiki's store places its files, under the store's commit lock (the landing's `Placing`), and lets go before git runs; code that writes a task file itself calls `Hold` first, and a write that finds it held gives it back before it asks for the commit lock and takes it again for its files, so a reader may see what such code wrote just before the write's files, never a task between two of them (`TestAReaderInTheHeldViewsGapFindsEveryTask`; `commitLists` and `Unlock` give it back at the latest).
Taking it waits for the readers that hold it, under the commit lock, so every landing of the wiki waits as long: a save can wait for a wiki-wide task read (an export, an archive search: `ReadAllStrict`, `EveryStrict`, `All`, `Find` of an id in no open file) to finish, seconds only on a very large wiki whose archives aren't parsed yet (the search index's task records read the files without it).
So a reader sees every file of a write or none (a task that moves between two files is never in neither), and a page view doesn't stand still while someone's task is committed, nor while a commit waits for the packing: every page view computes the Tasks links' counts.

**A write of tasks reads their own files** (`ReadTasksForWriteLocked`; for one task `ReadTaskForWriteLocked`, `findForWriteLocked`: a change, a completion, a comment, a ticked subtask; for several a batch, `batch-update`, `batch-complete`, `batch-tag`, and a delete): the open tasks and the closed tasks of the files that hold one of them (this month's files are looked through for each, open or not, so a task left in its open and its closed file by a write that stopped between them is healed by its next write; then the archives, the newest first, until each task is found; a task no file has makes it look through them all, without copying them).
A task that isn't found is no task's only where every file could be told: beside a folder that couldn't be listed, or a closed file or archive that is there and can't be read or is a link, the write is refused with "please retry", so a delete never answers done for a task it couldn't look for (`TestAnIDNotFoundBesideAFailedFolderIsRefused`); so is a reorder that names one (`ReadOpenStrict`).
So is a change by id while a file that says which places you have can't be read (a space's, or the folder of them), where a list only leaves the place out:
  it would answer done for a task it didn't look for, so an id found in none of the places left is refused in the same words whether a task elsewhere has it or that can't be told, and one that no task has is gone as ever (`hiddenElsewhere`).
  Four doors don't say "please retry" there, and write nothing to that task: the order of My tasks leaves it where it was (204), an assistant's change finds no task with that id, a file put on it on the web is answered "No such task" (404), and a position beside it, given with a new task or a change, is told as closed or not there.
One that is found is written, an archive that can be read included.
A batch that names a task by an empty id is refused (400, nothing written), as nothing tells which of the tasks without an id it means (`IDList`, `TestABatchNamesNoTaskWithoutAnID`).
It writes whole only the closed files it read; a file it has to put a task into (this month's, for one just completed) is read then, so nothing is written without what it held (`planClosed`).
**A write empties, removes or replaces only what it read itself**: it lists each space's folders once, as it reads, and is planned by that listing (`writeRead`), so a folder that couldn't be listed, a file made since and a space joined since stay as they are (`TestAWriterLosesNothingWhicheverListingFails`).
A write that would put a task where such a file is, or that rests on a read that failed or that its own landing has used up, is refused with "please retry" (`ErrChanged`); one that read nothing is an error of the code (`errUnread`), never planned by the files there.
What a write leaves alone in a space its user only reads is told by that listing too (`readAgain`), so a link or a failed folder there refuses none of their other writes (`TestAReadersWriteBesideALinkGoesThrough`).
So a change doesn't read and copy every closed task of the wiki's years, and an archive that can't be read stops only the writes that need it.
While closed tasks wait to be filed (a month has ended: `unfiledIn`), a write reads every closed file (`readEveryFor`) and files those in the store of one of its tasks, where each of its places' files can be told and read; else they wait on, and it reads its tasks' own files (`filesNow`), so a damaged archive doesn't stop every write from the first of a month; of two owners' tasks of one id it takes the same one as ever (`asLooked`).
Those of another space's store wait for a write of that space or the next start:
a write that changes tasks of one store alone leaves the files of the others as they are, where it would only refile, reformat or sort them or drop one of two tasks of an id (`refiled`), so it is one commit and can't stop halfway for them (`TestAWriteOfOneSpaceFilesNoOther`).
One that changes tasks of several anyway (a move, a list's delete into another space) files the others' along with it.
What needs every task reads everything still: an import and the undo of a delete (for the ids there are), an export, a list's rename or delete, a private list shared.

**A write writes only its user's places** (`byOwner` in `go/internal/taskfiles`): a write hands over every open task its user sees, each with its owner, and one of an owner that isn't the user's (`Store.Owners`: the shared files, their own, their groups') is refused: no question per list.

**A commit names the tasks it changed** (`Store.Touched`, handed to `Land` with the files): as a write replaces or removes a file, the store keeps what the file held (as it knows it, no read: `note`) and what it writes, and at the commit the tasks whose two differ (`Task.Same`, or the owners of their files: the owner is in no file), or that are in only one, are the write's: a task made, deleted, changed or moved to another list or owner; not one that only went into its month's archive.
Where the write's files lie in several stores (a task moved between spaces kept in two), each store's commit names only the tasks whose old or new copy is in its files (`Touches.In`), and says "Change tasks", with no summary or source.
Such a move takes the old copy away only once the new one is committed; stopped or cut off between the two, it leaves the task in both spaces (A move that stopped or was cut off in `docs/spec/spaces.md`).
While it is landing (readers wait for each commit's files alone), who reads both spaces sees the task in both, never in neither (`TestCrossReadAMovingTaskIsReadWhereItLies`).
No read hides or merges tasks of two owners: the lists, Closed and its archived years, the updates and search take each as it lies (`TestBothOwnersTasksOfOneIDAreRead`, `TestATaskInTwoPlacesIsFoundTwice`), and a write of one leaves the other's file as it is, byte for byte (`TestAWriteByACopysNameKeepsTheOther`).
Where a record in `.zone/sequences` can't be read, or they can't be listed, every task write is refused as it lands, in the words of any write then (`pagefiles.SequenceUnread`; A space's operation left open in `docs/spec/spaces.md`); reads go on as ever.
Zonewiki writes them into the commit's trailers, `Task: <id>` (The tasks a commit changed in `docs/spec/rendering.md`), so Changes names them without reading a task file, and Undo knows which tasks a later commit changed.
A landing of pages that takes task files along (a tag's rename, an undo, a move's or an append's landings, the mover's and each other place's) names the tasks they change the same way; a list's rename, which writes task files itself, names none.

**A file whose tasks a write didn't touch costs a comparison** (`holds` in `go/internal/taskfiles`): the store knows each file's tasks as it parsed or landed them (`settle`, by the stamp the landing gave each), and a write compares what it would write with that (`Task.Same`) before it reads or encodes anything.
Changing an open task doesn't read or encode the closed files.

**The task files are read through the store** (`Store.Storage`, the wiki's `storage.Files`; a write of tasks lands through it, a start's filing and a list's rename stay on the disk until B6.3b2b, the registries until B6.3b3): every task file and registry is looked at, opened and listed by its path in the wiki, under the store's file rule (an owner's `tasks.json`, `closed.json`, `closed-YYYY-MM.json` and `lists.json` in its `_tasks/` folder, the first three in a list's folder there: `taskfiles.TaskRel`, access's `fileOK`; nothing else under a `_tasks` folder but a task's uploads).
The store reads through no link: a task file, a list's folder, the `lists/` folder, an archive or the `_tasks/` folder reached through a link is an error, never "not there", so a strict read refuses it (`ErrCorrupt`) and a lenient one shows none of it, whatever lies at its end (`TestATaskFileReachedThroughALinkIsNoTask`); a list's folder is one that holds something, as git keeps folders (`taskFoldersOf`, by the store's `Entries`).
An owner's task folders are listed by one walk of the store's `Entries` (`taskFoldersOf`: the folder, each list's folder, their archives, each file with its stamp), which a write's `Files`, an export and a view's `Stamp` take whole: the stamps are the walk's, so the counts' word costs no look at a file more (measured in its commit).
What an owner's folder holds, for a space's end, move or share (`OwnerHolds`, `StrictRegistry` in `go/internal/taskfiles/ownerholds.go`), is read through the store too: a link to the place's folder or on the way (the store's `List` of it), the `_tasks/` folder or `lists/` a file or a link, a link among the tasks or in a list's folder, a folder the walk couldn't enter, and a registry that can't be read or isn't a list of entries are `UnreadableTasks` naming it, never "nothing", so no end or move goes ahead on them (`TestOwnerHoldsNamesWhatItCantRead`).
A name the store won't name is no "not there" either: a list whose folder's name `storage.CleanRel` refuses (`git~1`, `zone~2`: what some disk reads as `.git` or `.zone`, which a list's name may be) keeps its tasks in that folder all the same, and since the store hands out nothing of it (its `Entries` names the folder as one it didn't see), a strict read of its owner's tasks is `ErrCorrupt`, so every write that reads all of them, or puts one into that folder, is refused and the folder's tasks are kept; a write that would make such a folder is refused before it writes, and so is any task file the store doesn't take for one (`fileRel`; `TestAListFolderTheStoreWontNameKeepsItsTasks`). Every owner's task files are ones it takes (`TestEveryOwnersTaskFilesAreTheStores`).

**A file is parsed once** (`readFile` in `go/internal/taskfiles`): every page view reads the open tasks (the Tasks links' count) and a write reads every file it needs, so a file's tasks are kept as parsed, by the store (`Store.parsed`, by the file's path in the wiki), and handed out as copies (`Task.Clone`: a reader may change its own) until the file is another one: its stamp (`storage.Stamp`: on a disk its change time, size and inode) is not the stamp of the read that parsed it (Zonewiki's own writes, which keep what they wrote by its new stamp, `writeTasks`; a hand edit).
Write paths use a strict reader that fails with `taskfiles.ErrCorrupt` (503) on an unreadable file instead of treating it as empty and wiping every task.
The task API's 503 says `ErrCorrupt`'s own words ("task storage temporarily unavailable, please retry"), as MCP's "try again" does: what wraps it, a file's path among it, goes to the log alone (`tasksRoute`, `TestTasksRouteSaysCorruptStorageWithoutThePath`).
A place's `lists/` folder that can't be listed (`taskFoldersOf`) is the same 503, and the MCP tools' "try again", for every write that reads all of that place's tasks (`readOwnerStrict`): a list's deletion, its move or share to another space, an undo of a delete, an import, whether a space or user still holds tasks, and a start's filing; a task put into or moved into one of its lists is refused too where that list has a file (it wasn't read, so it is never written with only the new task: `notRead`); a task already in one isn't seen, so it can't be changed, deleted or placed until the folder can be listed, and the write that names it is told to retry.
A link in the place of a list's folder is refused for the same writes of all tasks, and nothing is written through it, but it keeps no other list from being written and hides no task: what it leads to is none of Zonewiki's (`TestAWriteBesideALinkGoesThrough`).
What goes over every task file (`Files`) stops the same way, before it writes, where a lists folder or a list's own folder (its archives) can't be listed: a list's or a tag's rename; an export (`ReadAllStrict`) is refused too (Export tasks), never a file without that folder's tasks; a page's rename, done before its tasks' links, re-points those it can read and says links were left (`LinksLeft`); the search and a page's task chips go without that folder's tasks, as the views do (`TaskRecords`, logged once per change of the files).
A write of a task outside that folder (the Inbox's file, another place's) goes on, and the views show the tasks of the files they can read, its lists' not among them; the log names the folder, once while it stays so (`saidUnlisted`).

**An archive nobody read for ten minutes is no longer kept parsed** (`archiveKept`, `forgetOldArchives`: looked for when a file is parsed and after each write); the open tasks and this month's closed ones stay.
The Closed link's number is counted by looking at what is parsed, without a copy of the year's tasks (`CountClosedInYear`, `lookAt`), and so are the closed tasks with news for a page's user (`RecentClosed`).

**The counts are kept per user until the files change** (`KeptCountsFor`, called in `go/internal/web/tasksembed.go`, `Store.Stamp`): the Tasks links' counts, which every page view shows and every open page asks for once a minute, and the list switcher's, by place.
They are counted anew when a task file or registry the user reads is another one (its stamp, so a change by hand counts, and Zonewiki's own writes by their number, so two within one tick of the clock are two; a file the store can't look at, other than not there, by a word that is never the same twice, so a page never takes what it can't read for unchanged), when the day is another one, or the settings are.
A look at each file (`Stamp`), not a read.

#### Private tasks' files

A user's private tasks (Private tasks in `docs/spec/users.md`) are kept apart from the shared ones, and nothing reads them for anyone else.

Shared tasks are in `main/_tasks/` (`tasks.json`, `closed.json`, `closed-YYYY-MM.json`, each list's in its folder `lists/<name>/`: The task files, above); a user's private ones are in the same files and folders in `~/<user>/home/_tasks/` (`TaskFiles.Dir(owner)`), created on their first private task, beside their lists' registry (`lists.json`: their private lists and their pins).
A task's file says whose it is: the task's `Owner` (`taskmodel.Owner`, The code, above) is not written into it, it is set from the folder a task was read from (`eachOwner`), and the API shows it as `"private": true|false`.
Nor is it in a registry, an export or the search index's saved records (`.zone/index/tasks/`, where whose the tasks are is the archive's folder): an owner's text is kept only as the start of a followed list's key in a user's watch file (`@sales#leads`, `ListFollowKey`).
A write that puts a task in a list sets where it is kept (`applyList` in `go/internal/tasks/taskfields.go`), and the task moves between the files in one commit.
Ids are random UUIDs, unique across all files; importing a deleted task again never takes an id another file has (`TaskFiles.IDsLocked`) and puts it back where it was (`placeSnapshot`, Private tasks in `docs/spec/users.md`).

Every reader takes the user and reads the shared files and theirs (`go/internal/taskfiles`, the wiki's store `TaskFiles`, made by `newTaskStore` in `go/internal/access/accessstruct.go`; `Owners(user)`: `Open`, `All`, `ReadForWriteLocked`, `ClosedInYear`, `ClosedYears`, and on top of them `FindTasks`, `ResolveTaskRefs`, `FindTaskBacklinks`);
Zonewiki itself (`""`) reads only the shared ones.
A write splits the tasks by owner (`byOwner`) and writes the files that changed, all in one commit; a task can only be written by its own user, since another user's is never read for them.
One lock (`TaskFiles.Lock`) for all files' writes, and a second one that readers share and a write holds while it replaces its files (`Open` for `GET /api/tasks`, `All`; Reading and writing, above): a task that is shared moves between two files, and a read between their writes would miss it.
What Zonewiki does over every task list covers every user's files (`EveryOwner`): the closed tasks' filing by month at start (`ArchiveOldClosed`), a page move's links in tasks (`landTheirs` over `EveryTaskFile`, a removed private space's too), a shared list's rename, the search index (`Every`, filtered per user by `CanSeeTask`, `HiddenDoc`).

#### The files' format

The files are JSON (`go/internal/taskmodel`): a list of tasks,
two spaces of indent,
text as written (no `\u` escapes but those JSON needs),
each task's fields in one order (`id`, `title`, `description`, `tags`, `list` (only when it is in one), `assignee` (only when it has one), `created_by` (only when it says), `followers` (only when it has some), `start_date`, `due_date`, `created_at`, `closed_at`, `wont_do`, `keep`, `importance` (only when it isn't normal), `last_done`, `sort_order`, `recurrence`, `spawned_from`, `history`, `comments`),
every field written,
also when empty (`null`, `[]`, `false`),
then any keys Zonewiki doesn't know (from an older version or a hand edit),
A–Z,
their values kept as they were.
A file is read leniently: a value of the wrong kind is its field's default (a number or a bool where text belongs is its JSON text, so an `id` of `7` is `"7"`; only `true` is true), so an odd file still reads and a write never refuses it for that.
A write changes only the files whose tasks changed, so commits show only what changed.
A file in another format (hand-edited: keys in another order, unknown keys not A–Z) is written in this one when one of its tasks changes; the tasks' values stay as they were (`1.0` reads `1`).

Request bodies are validated (`jsonObject`, `AsStr`, `AsInt`, `AsStrList`, `IDList`): bad input is a 400 with JSON `{ error }`, never a 500.
Numeric strings are accepted for integers; `tags` may be a comma-separated string.
Reads clean the tags (`jsonobj.TextList`, `taskmodel.CleanTags`), since a file edited by hand may have `"local llm"` or `#work`.

### What a start does

A start files the closed tasks of a month that ended into its archive (Closed tasks by month), in a commit of its own ("Archive closed tasks", one per store): `FileEndedMonths` in `go/internal/tasks/tasksetup.go`, `ArchiveOldClosed`.
It does so for the owners where some wait for it (`Unfiled`: a look at this month's closed files, never at an archive), so a start doesn't read the tasks of the wiki's years; the files of an owner it files are written as any write writes them.
Before that it commits what an earlier run left uncommitted (Reading and writing), a file edited by hand while Zonewiki was down among it, as it lies.

**A task file edited by hand is read as it is, and mended by the next write of its tasks** (`TestHandEditedTaskFilesWaitForTheNextWriteOnEveryStore`), whether Zonewiki was running or not: a task in another folder than its list's is in its list and goes to its folder then, and of two tasks of one id one is read, and kept by that write (The task files, above).
Only the years of **Closed** go by the files: a closed task that lies in the archive of another year than it was closed in is shown under no year until then; search and All tasks have it (`ClosedInYear`).
A shared task that such a file has in no list stays in none until someone gives it one: All tasks and search show it, and My tasks its assignee.
Undo in Changes doesn't put a task back into no list ("…a shared task is always in one, and Undo doesn't put it back so. Put back by hand what the change shows as removed.").

#### Older data

A start takes nothing over from what an older Zonewiki wrote: no task file, registry or page is renamed or rewritten for it; a wiki in an older format is refused (The start's refusals in `docs/spec/deployment.md`).
Until 2026-11-20 starts did: closed tasks' `completed.json`, `completed-YYYY.json` and `completed_at`; a year's archive, `closed-YYYY.json`; lists declared by pages (`[[tasks: list=…]]`) and pinned by `pin=`, and All tasks' `_tasks/settings.json`; the Inbox (a list `private` that took new tasks, one called `inbox`); the views' names of before 2026-11; a registry's `version`; lists for some (`"for": […]` in a list's `list.json`).
Such files are no longer read as they were (a `closed-YYYY.json` is no archive, a `completed_at` no field of Zonewiki's, a registry's `version` is dropped).
A wiki last run by a Zonewiki of then is started once with Zonewiki 1caf0d78 or older (its git history) first.
