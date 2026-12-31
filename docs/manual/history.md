# History and undo

Zonewiki keeps every version of every page, so nothing you or anyone else writes is lost for good
(but for pages [git ignores](#every-change-is-a-commit)).
This page shows how to look back at a page's versions, follow changes across the wiki,
and bring back an old version, a deleted page or the state before a change.

## Every change is a commit

Each space of your wiki is a git repository, and Zonewiki records each change as a git **commit**: a saved version with a time, a short message and an author.
These all make a commit:

- **Done** in the editor
- making, renaming, moving, deleting or restoring a page
- uploading a file
- an AI assistant's change
- an undo

Each commit is in the name of whoever made the change; an assistant's is in the name of the person it works for.

Two things write a page without a commit: auto-save while you type, and ticking a checkbox on a page.
Those are kept as [uncommitted changes](#uncommitted-changes) until the next commit of the page,
or until they sit 10 minutes untouched (2 for ticks alone): then they are committed in the name of whoever wrote them.

One kind of page has no versions: a page that git ignores, because a `.gitignore` file in the space's folder names it or its folder.
A page that was in git before the `.gitignore` named it isn't ignored: it goes on getting versions.
**Text you overwrite or delete there is gone**, and can't be brought back.
The page says so beside **Changed …**, and so does its **History**: "Git ignores this page (.gitignore), so Zonewiki keeps no new versions of it".
**Delete…** says it too, before you confirm.
It isn't in an [export of the wiki](your-data.md#moving-to-another-zonewiki) or in a `git push` either; the export names such pages.
To keep versions of it, take its line out of the `.gitignore` file, or move the page to a folder that isn't ignored.

Because it's plain git, you can also read the history with any git tool, or back each space up with `git push` (see [Your data](your-data.md)).

## A page's history

Choose **History** in the page's ⋯ menu.
It lists every saved version of the page, newest first, one row each:

- the date and time;
- what the save did, such as Created, Edited, Renamed from "…", Restored the version of …, Undid the change of … or Deleted
  (**Link updated** means a rename elsewhere changed a link on this page);
- who made it, and for an AI assistant's change which assistant, as in "Anna through Claude"; everyone who wrote a version together is named, as in "Anna and Ben" or "Anna through Claude and Ben";
- how many lines were added and removed.

The page as it is now is marked **Current**.
If it has changes not committed yet, a **Now · Not committed yet** row is the current one.
The history follows a page across renames, so versions from before its old name are there too.
It doesn't follow a page into another space: there its history starts with the move, and the older versions stay behind in the space it left.
People who can't see the other space see only "Moved in from another space", "Moved to another space" or "Moved “…” out of this space"; people who see both read "Moved to “…”" or "Moved from “…”", with a link to the page in the other space or to its old history. Sharing mode changes none of these words.

### Reading an old version

Click a row to open that version.
A bar above it says which one it is, such as "The version of 2026-10-08 14:32 · 2 versions back".
**← Older** and **Newer →** step through the versions; from the newest old version, **Current →** goes to the page itself.

### Seeing what a save changed

Click **Changes** on a row of the history, or **What this save changed** on a version.
You see the lines that save took out in red and the lines it put in in green.
**View this version** opens the whole page as that save left it.

### Restoring a version

On an old version, click **Restore this version** and confirm.
The page becomes that version again, as a new commit.
Nothing is thrown away: the page as it was before the restore stays in its history, so you can go back to it the same way
(but for a page [git ignores](#every-change-is-a-commit): the question you confirm says so).

## Changes across the wiki

**Changes** lists what changed in the whole wiki, newest first, grouped by day.
Open it from [the user menu](navigation.md#the-user-menu), with `g` then `c`, from the search dialog (`Ctrl+P`), or with **Changes across the wiki** on a page's history.

Each row shows:

- the time and what the change was;
- who made it;
- an **assistant** mark if an AI assistant made it, or **through Claude** (the name it gave when it was connected);
- **from …** with an address, if the assistant said where its text came from;
- what it changed: each page as a link to what changed on it, each task by its current name, and other files such as uploads.
  Where Zonewiki can't name the task (it was deleted since, say), the row says **Tasks**.

**Show more** at the bottom loads older changes.
You see only changes to pages, tasks and files you may see.
If a change also touched things you can't see, you see only a plain description of your part, without its message, assistant or source.

### Filtering changes

**Filter**, above the list, opens the filters that narrow it down; click **Show** to apply them.
What is set stands beside the button ("by ben", "in projects/").

| Filter | Shows |
|---|---|
| **By** | the changes of one person, also those they wrote together with others (only once someone else uses the wiki) |
| **Only by an assistant** | the changes AI assistants made |
| **Through** | the changes one assistant made: a name it gave when it was connected, or **MCP token** for one that uses a token |
| **Only text from outside** | the changes whose text an assistant said came from elsewhere, a web page or a mail |
| **In the folder** | changes to pages in one folder, such as `projects` |
| **Since** | changes from that day on |
| **Only what I watch** | changes to the pages and folders you watch (below) |

**All changes** clears the filters.
A filtered list has its own address, so you can bookmark "what my assistant did this week".
**Connect an assistant** links straight to your assistants' changes, and **its changes** beside each connection to what that one changed.

## Watching pages

Watch a page, and Zonewiki tells you when someone else changes it.

- **Watch a page**: in its **⋯** menu, choose **Watch** (**Unwatch** to stop).
  A page inside a watched folder says **Watched with projects/** instead; unwatch the folder to stop.
- A page you watch says **Watching**, after an eye, above its title, next to when it last changed; click it to unwatch the page.
  A page inside a watched folder says **Watched with projects/** there.
- **Watch a folder**: open **Changes**, click **Filter**, type the folder into **In the folder**, click **Show**, then **Watch this folder**.
  This covers every page in it, also pages made later.

When someone else changes a page you watch, the **bell** in the sidebar counts it, and [Updates](navigation.md#updates) lists it under **Pages you watch**.
There, **What changed** shows everything since you last looked, in one view.
For every change to what you watch, choose **Watched pages** in the user menu; changes you haven't looked at are marked **new**.

A change counts as read once you open the page or what changed, or click **Mark read** in Updates.
Your own changes are never news; your assistant's are, so you see what it did.

**You watch N things**, above the list, shows what you watch, each with **Unwatch**.
Nobody else sees what you watch.
To get watched pages by mail each morning, see [Notifications](teams.md#notifications).

## Undoing a change

A row in Changes can have an **Undo** button.
Click it, and everything that change touched goes back to how it was:
edited pages, files and tasks get their old content, what it made is deleted, and what it deleted comes back.
There's no question first: the undo is itself a new change, and undoing it brings the change back.

**Undo** is offered only when it can be done cleanly:

- the change touched only pages, uploaded files and tasks (and the filter tabs and **Tags of a new task** a tag's rename changed);
- you may edit everything it touched;
- it didn't rename or move a page, or move a list or a task to another space (rename or move it back instead; where a move stopped and both copies are there, compare them and delete the one you don't want);
- nothing it touched has changed since.

If a page changed again, restore the version you want from that page's history instead.
When an undo is refused, Changes says why.

One undo covers one space.
A tag renamed in several spaces is a change in each of them, so click **Undo** on each of its rows.
The full rules: [Undo](../spec/rendering.md#undo).

### Bringing back a moved folder

A folder moved to another space (or made a space) shows as one row in Changes of the space it left, without **Undo**.
To bring its pages back, restore each one from **Deleted Pages** there.
The moved pages stay where they went, so you then have two copies that go on separately.

### Undoing an assistant's work

When an AI assistant makes several changes for you in one go, the latest offers **Undo all 3** (with the number of changes).
It asks first, then takes them all back in one commit.
It's offered as long as nobody else changed those pages and tasks in between.
Changes in two spaces have an **Undo all** each.
More in [AI assistants](assistants.md).

## Deleted pages

A deleted page stays in the history.
To bring one back, open **Deleted Pages** from the search dialog (`Ctrl+P`).
It lists every deleted page, latest first, with the day it was deleted.
Pages moved to another space are listed too, in the space they left: if you write there, you can bring back a copy of the version that space last had.

- Click a page's title to read its last version.
- Click **Restore** to bring it back as it was.

If you open the address of a deleted page, Zonewiki says "This page was deleted on …" and offers **Restore page**.

## Uncommitted changes

An **uncommitted change** is a page whose file differs from its last commit.
It comes from:

- auto-saved text you didn't finish with **Done**;
- ticking a checkbox on a page;
- editing the files directly on disk, with another editor or a script.

When there are some, a badge with their number appears at the top right.
Click it for **Uncommitted Changes**, the list of those files, with **Diff** to see the change and **View** to open the page.
If a folder can't be opened on the server, the list says so, as files in it may be missing from it.
**Commit All** commits each file on its own.
A page with an uncommitted change also says "— uncommitted" after **Changed …** above its title, with a **Commit** link.
When the change is auto-saved text, the page says whose instead, naming everyone who wrote some of it:

- **Your edits, not saved yet**, or **Your and bob's edits, not saved yet** when bob wrote some too, with **Continue editing** and **Save as a version**, when you are one of them;
- **bob's edits, not saved yet**, or **alice's and bob's edits, not saved yet**, with **see changes**, when others wrote it (**bob is editing now** while bob has the page's editor open);
- **A visitor's edits, not saved yet**, with **see changes**, when someone who isn't signed in wrote it on a public wiki ("a visitor" in the list when others wrote some too).

The version that saves such text names them all: its history row says **alice and bob**.

Ticked checkboxes alone, and changes made on disk, still say "— uncommitted".

You rarely need to do this yourself.
When someone else saves, renames or deletes a page that holds your uncommitted text, Zonewiki first commits it in your name.
Text edited on disk has no known author, so it's committed in the name of whoever commits it.
