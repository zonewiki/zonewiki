# Your data

Everything in Zonewiki is a plain file in one folder on disk: your pages as Markdown, your uploads as they were, your tasks as JSON.
Every change is a git commit, so you can read, back up and move your wiki with ordinary tools, and leave Zonewiki at any time without losing anything.

## What is in the wiki folder

The wiki folder is the one Zonewiki was set up with (`ZONE_DATA`, see [Running Zonewiki yourself](self-hosting.md)).
In it:

| What | Where | Format |
|------|-------|--------|
| Pages | In the folder of their space, `main/garden/roses.md` is the page `main/garden/roses` | Markdown |
| Folders | Ordinary folders: a page's folder is the part of its name before the last `/` | Folders |
| Notes | `2026-03-24_18-50-08_call-anna.md` at the top of your personal folder, `~/<you>/home/` | Markdown |
| Private pages | `~/<you>/home/` (a private space of yours is `~/<you>/<name>/`) | Markdown |
| A space's pages | `<name>/` (the main space's are in `main/`) | Markdown |
| Uploads | `_assets/` in the space's folder (the main space's in `main/_assets/`, a space's in `<name>/_assets/`, yours in `~/<you>/home/_assets/`) | The files as uploaded |
| Tasks | `_tasks/` in the space's folder (your private ones in `~/<you>/home/_tasks/`, a space's lists in `<name>/_tasks/`) | JSON |
| History | `.git/` in each space's folder | One git repository per space |
| The data format | `.zone/format` (a wiki from before Zonewiki 0.9.0: `.zone-format` at the top) | A number (and `unnamed` until the wiki has a user), kept out of git |
| Zonewiki's own state | `.zone/` | Settings and indexes, kept out of git |

### Pages and uploads

A page is a `.md` file and nothing more.
Its first `# Heading` is its title, and links between pages are `[[wikilinks]]` in the text.
An image or file you upload goes into an `_assets/` folder and the page links to it by name.

Where a page is kept decides who sees it: `~/<you>/home/` is yours, `<name>/` is that space's, and `main/` is the main space's, at first everyone's (see [Teams](teams.md)).
Who is in each space is kept in `.zone/spaces/`, outside the history.
Each space is a git repository of its own, in its folder: the wiki's folder itself is not one, and a folder inside `main/` named `private` is not private.
Zonewiki makes a space's repository when something is first written to the space.
A `.git` that Zonewiki didn't make is not a space's history: Zonewiki doesn't run git in it.

### Tasks

Tasks are the one thing that isn't Markdown, because they have fields (dates, a list, an assignee, comments) that Markdown can't hold safely.
They are JSON files in `_tasks/`: open tasks in `tasks.json`, closed ones in `closed.json` and one file per earlier month (`closed-2026-10.json`).
Each list has its own folder, `_tasks/lists/<name>/`, and `_tasks/lists.json` holds the lists and their settings.
They are plain text, in git like the pages.

### The .zone folder

`.zone/` is Zonewiki's own state, and it is never committed to git:

- `config`, the settings file: the wiki's settings, its users, their roles and groups, and the hashes of passwords and tokens.
- `secret_key`, the key that keeps people signed in.
- `grants` and `links`: assistants connected by signing in, and open invite and reset links.
- `spaces/`: who is in each space and its title, a file a space (`main` for the main space).
- `watch/` and `seen/`: what each user watches, has read and wants mailed.
- `index/`: the search indexes, which Zonewiki can always build again.
- `usage/`: how much the wiki is used, as counts a day for 8 weeks ([Usage](teams.md#usage)).
- `aside/`: the old files while a change is saved, so a failed save can be rolled back; normally empty.
  If it isn't after an error, the log says what to put back ([What is in .zone/](../spec/deployment.md#what-is-in-zone)).

Zonewiki never shows this folder in the browser, in history or to an assistant.
It holds password hashes and keys, so treat it as confidential.
The full list is in [What is in .zone/](../spec/deployment.md#what-is-in-zone).

### The format file

`.zone/format` holds a number: the format the wiki's files are in.
In a wiki without users yet the word `unnamed` follows it (`4 unnamed`); it goes when the first user is added.
Zonewiki reads it when it starts, to know that it can read them, and writes it into a new wiki.
It is in `.zone/`, in no repository.
Beside it `.zone-format` at the top says `4`: an older Zonewiki reads that file alone and refuses the folder rather than misreading it, so never remove it.
Leave both as they are, and restore `.zone/` as a whole, never the format file alone.

A newer Zonewiki that changes how the files are kept doesn't change them when it starts: it refuses a wiki in an older format and says what to run.
A wiki of Zonewiki 0.8 or older (format 1 or 2, or none) has no such way: this release doesn't open it, and it runs on with 0.8.
A wiki in format 3 (hosted wikis, from builds between 0.8 and 0.9.0: one repository for the whole folder) goes through Zonewiki 0.9 first: take a snapshot of the folder and run that version's `zonewiki format` on it, which gives each space a repository of its own.
To take such a change back, restore the snapshot.

If Zonewiki won't start because a newer Zonewiki wrote the files, start the newer one again.
Going back to an older one: [The data format](../spec/deployment.md#the-data-format).

## Every change is a commit

When the wiki folder is new to it, Zonewiki makes `main/` in it, a git repository for the main space.
From then on every change made through Zonewiki is a commit: clicking **Done** in the editor, a new page, a rename or move, a delete, an upload, a change to a task.
Each commit is in the name of whoever made the change.
An assistant's commits are marked: **assistant** or **through Claude** in Zonewiki, and in git a message ending in `(MCP)` with a line `Assistant: Claude` (or `Assistant: MCP token`) below it.

While you type, the editor saves your text every couple of seconds without committing it.
**Done** (or `Ctrl+S`) makes the commit.
That's why the history has one version per editing session, not one per pause.

This history is what [History and undo](history.md) is built on: every version of every page, Changes for the whole wiki, and deleted pages brought back.

## Editing the files with another editor

You can edit the files directly, with any text editor, a script or a sync tool, while Zonewiki runs.
Zonewiki reads the files from disk each time, so:

- a changed page shows its new text the next time you open it;
- a new `.md` file is a new page, and shows in the page list and search;
- a deleted file is gone from the wiki.

Zonewiki doesn't commit changes made outside it: they show as [uncommitted changes](history.md#uncommitted-changes), which you commit from the badge at the top of every page.
You can also commit yourself with `git` in the space's folder; Zonewiki takes your commits as they are.

> [!TIP]
> If the page is open in Zonewiki's editor while you change the file, the editor merges your two edits when they touch different lines.
> When they touch the same lines, it asks which to keep.

Edit the task files by hand only with care: they must stay valid JSON.
A broken task file stops changes to its tasks until it is fixed, so no task is lost.

## Backups

The wiki folder is the whole wiki; nothing of it is kept anywhere else.
Back up the whole folder, including each space's `.git/` and `.zone/`.
What you save is on disk before Zonewiki says it is saved, so a crash or a power cut never takes the text a page had last.
A power cut can take the history entries of about the last half minute, and with them a text you had saved and then changed again or deleted in that time.
An edit made by hand, or by someone else, that a write replaces is kept in the history first, and no power cut takes that.
The next start puts the history right by itself in nearly all cases: what lost its entry gets one by Zonewiki, "Repaired after a power cut", which doesn't say who saved it.
Where it can't, it changes nothing, and the log names the command that helps.
It repairs no space whose repository you set up in a special way (`.git` is a file, a shallow or shared clone, reftable, no branch checked out): there git itself syncs each entry as it is saved.
Only with the setting `ZONE_SYNC=off` can a power cut take the last saves themselves.
A power cut can also damage git's list of a space's files (`.git/index`), and saves there then stay uncommitted.
Restart Zonewiki: it builds the list anew, changes none of your files and says so in the log.
Anything you had only staged with `git add` has to be staged again.

| How | What you get |
|-----|--------------|
| Copy the folder while Zonewiki is stopped (`./run.sh down`) | Everything, consistent |
| A snapshot of the disk (a NAS's snapshots, ZFS, btrfs) | Everything, consistent, without stopping Zonewiki |
| `git push` of each space to a remote | Its pages, uploads and tasks with all their history, but not `.zone/` |

A copy taken file by file while Zonewiki runs can catch a commit or a task change halfway, so stop Zonewiki first or use a snapshot.
A snapshot taken while Zonewiki runs is like a power cut: its newest history entries may be missing or damaged.
Zonewiki puts that right at its first start with the copy in another place, or after the machine was restarted.
If you roll the wiki folder back in its own place and don't restart the machine, Zonewiki doesn't check it by itself: stop Zonewiki before you roll back, delete `.zone/booted` after it, and start again.

### Pushing to a git remote

Each space is a git repository of its own in the wiki folder: `main/`, `garden/`, `~/anna/home/`.
To push one elsewhere, give it a remote with git, as the user Zonewiki runs as:

```bash
cd main
git remote add origin git@github.com:anna/wiki.git
git push origin HEAD
```

Do the same in each space you want to push, each to a remote of its own.
The push copies everything committed; changes not committed yet aren't in it.
Zonewiki doesn't push by itself: push now and then, or from a scheduled job.
A power cut can take history entries here that you had pushed already. Your next push is then refused: fetch and merge, then push again.

The setting `git-remote` of earlier versions does nothing now; if it is still set, the log says at each start that it is ignored.

> [!WARNING]
> A git remote has no `.zone/`: no users, no passwords, no settings.
> A clone won't start without `.zone/config`, and without `.zone/spaces/` no one sees any space, so keep a copy of `.zone/` beside the remote.
> Git and backup tools that follow `.gitignore` skip `.zone/` without saying so: copy it with a tool that doesn't.
> A wiki begun on an early version still has `.zone/` files, password hashes among them, in its old commits (the log says how many): don't push it to a remote others can read.
> Without `secret_key` everyone signs in again, and without `grants` every assistant connects again.

A backup may leave out `.zone/index/`: Zonewiki builds the search indexes again, which takes a while on a big wiki.

### Restoring

Put the folder back where `ZONE_DATA` points and start Zonewiki.
The files must belong to the user Zonewiki runs as, and `.zone/config` and `.zone/secret_key` should be readable by that user alone.
The details are in [Backups](../spec/deployment.md#backups).

Treat every backup as you treat the wiki: it holds every user's private pages, and a copy of the folder holds the password hashes too.

## Deleting for good

Deleted pages stay in the history, so a page deleted is never quite gone.
To erase something with its whole history, erase the space it is in: [close the space, then delete it for good](teams.md#deleting-a-space-for-good).
Backups, exports and clones made before still hold it, so delete those too if it must be gone everywhere.
A wiki that Zonewiki 0.9 changed from an earlier format also keeps a copy from before the change in `.zone/archive/before-format-4`; whoever runs the server can delete that folder once all is well.

## Moving to another Zonewiki

A wiki moves in one file: from your computer to a server or a NAS, to the hosted Zonewiki, or from there to a Zonewiki of your own.
The file holds the pages, uploads and tasks with all their history, who is in each space, and the users with their passwords.
Notes from another app, such as an Obsidian vault, come in as pages instead: see [Importing notes](importing.md).

1. Where the wiki is now, write the file; Zonewiki may keep running:

   ```bash
   ./run.sh export > my-wiki.tar.gz
   ```

   On the hosted Zonewiki: **Download** under **Export** on your account page.

2. Where the wiki goes, with an empty wiki folder and Zonewiki stopped, read it in and start:

   ```bash
   ./run.sh import < my-wiki.tar.gz
   ./run.sh up
   ```

   On the hosted Zonewiki: **Bring a wiki you have** under **Create your wiki** on your account page.
   The user name and password you give there are yours in the moved wiki: a user of that name gets the password, otherwise you are added.

Afterwards:

- Everyone signs in again; what each person watches, has read and wants mailed moves with the wiki.
- An assistant connected by signing in connects again, at the new address; one with a token needs only the new address.
- Set the server's settings again: `hosts`, `storage-max` ([Where settings live](self-hosting.md#where-settings-live)).
- The **Usage** page counts from nothing.
- Open invite and reset links are void: make new ones.

Only saved text moves: the export tells you if pages hold changes not yet in the history; open them, choose **Done**, and export again.
When the export stops because a move between spaces isn't finished, or because the wiki kept changing, it says what to do: restart Zonewiki, or export again at a quieter time.

> [!WARNING]
> The file is as private as the wiki: it holds every user's private pages and the hashes of their passwords.

With the binary the commands are `zonewiki export` and `zonewiki import FILE`.
The full rules: [Moving a wiki](../spec/deployment.md#moving-a-wiki).

## Exporting tasks

To hand a task list to someone or move it to another wiki, open the list in Tasks, then the **⋯** menu in its toolbar, and choose **Export tasks**.
You get a JSON file with the tasks the list shows, open and closed, with their descriptions, dates, comments and history.

**Import tasks…** in the same menu adds such a file's tasks to the list you're in.
A task keeps its id, so importing the same file twice adds nothing.
The full rules: [Export and import](../spec/tasks.md#export-and-import).

## Size limits

| Limit | Default | Set by |
|-------|---------|--------|
| One upload | 100 MB | `upload-max` in `.zone/config`, such as `25MB` |
| The whole wiki | No limit | `storage-max` in `.zone/config`, such as `5GB` |
| A page, a task or an assistant's request | 16 MB | Fixed |

`storage-max` counts every file in the folder except the history and `.zone/`.
When the wiki is full, Zonewiki refuses new pages, notes and uploads with "The wiki is full".
It never refuses an edit, a delete, a rename, a task, an undo or a restore, so nothing you typed is lost.
Delete pages or files to make room.
The full rules: [Storage limit](../spec/users.md#storage-limit).

## How big a wiki can be

A personal or team wiki is far below any limit you'd notice.
Zonewiki stays quick up to several thousand pages and open tasks; past about ten thousand of either, page views get noticeably slower, sooner on a NAS.
Closed tasks cost nothing until you look at them.
Page saves are committed one at a time, so a wiki isn't made for many people saving at the same moment.

The measured numbers: [How big a wiki can be](../spec/deployment.md#how-big-a-wiki-can-be).

## Leaving Zonewiki

There is nothing to export: stop Zonewiki, and the folder is still there: your pages as Markdown, your uploads, your tasks as JSON, and the full history in git.

- Open the folder in any Markdown editor or note app that reads a folder of files.
- Read the history with `git log` or any git tool.
- `[[wikilinks]]` are understood by many Markdown tools; elsewhere they read as plain text.
- The tasks are JSON, which a script turns into whatever the next tool imports.

From the hosted Zonewiki, **Download** under **Export** on your account page gives you that folder as a file to unpack.

To come back, point Zonewiki at the folder again.
