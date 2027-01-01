# Your data

Everything in Zonewiki is a plain file in one folder on disk: your pages as Markdown, your uploads as they were, your tasks as JSON.
Every change is a git commit, so you can read, back up and move your wiki with ordinary tools, and leave Zonewiki at any time without losing anything.

## What is in the wiki folder

The wiki folder is the one Zonewiki was set up with (`ZONE_DATA`, see [Running Zonewiki yourself](self-hosting.md)).
In it:

| What | Where | Format |
|------|-------|--------|
| A space's pages | `<name>/`, the main space's in `main/`: `main/garden/roses.md` is the page `main/garden/roses` | Markdown |
| Your private pages | `~/<you>/home/`, and `~/<you>/<name>/` for a private space you made | Markdown |
| Your notes | At the top of `~/<you>/home/`, such as `2026-03-24_18-50-08_call-anna.md` | Markdown |
| Uploads | `_assets/` in the space's folder; a file added to a task is in `_tasks/files/` | The files as uploaded |
| Tasks | `_tasks/` in the space's folder, each list in `_tasks/lists/<name>/` | JSON |
| History | `.git/` in each space's folder | One git repository per space |
| Zonewiki's own state | `.zone/`, and the file `.zone-format` | Settings, users and indexes, not in git |

A page's title is its first `# Heading`, and links between pages are `[[wikilinks]]` in the text.
Open tasks are in `tasks.json`, closed ones in `closed.json` and a file for each earlier month.

The space a page is in decides who sees it ([Teams](teams.md)).
A folder inside `main/` named `private` is not private.

### The .zone folder

`.zone/` holds what isn't a page, a file or a task:

- `config`: the settings, the users with their roles and groups, and the hashes of passwords and tokens;
- `spaces/`: who is in each space;
- `secret_key`: the key that keeps people signed in;
- `grants` and `links`: the assistants connected by signing in, and open invite and reset links;
- `share-links`: the open [share links](teams.md#share-links), without their addresses;
- `watch/` and `seen/`: what each user watches, has read and wants mailed;
- `index/`: the search indexes, which Zonewiki can always build again.

Treat this folder as confidential.
Zonewiki never shows it in the browser, in the history or to an assistant.

Never remove `.zone/format` or `.zone-format`: they tell Zonewiki whether it can read the wiki's files.
If Zonewiki won't start because a newer Zonewiki wrote the files, start the newer one again.
If it won't start because the wiki is an older one, see [Wikis of an earlier Zonewiki](self-hosting.md#wikis-of-an-earlier-zonewiki).
The full list: [What is in .zone/](../spec/deployment.md#what-is-in-zone).

## Every change is a commit

Every change you make in Zonewiki becomes a git commit in its space's folder, in your name.
Text you type and checkboxes you tick are saved at once and [committed a little later](history.md#uncommitted-changes).
The commits hold every page's versions and the deleted pages: see [History and undo](history.md).
Zonewiki packs the history to save space, but not in a repository of your own, whose `.git`, or the `objects` folder in it, is a link or a file or which has `extensions.preciousObjects` set: it grows with each save until you [pack it yourself](../spec/deployment.md#when-zonewiki-packs).

Zonewiki keeps no versions of a page or file that git ignores (a `.gitignore` file in the space's folder names it).
[What you overwrite or delete there is gone](history.md#every-change-is-a-commit).
The same holds for a file you told git not to look at (`git update-index --assume-unchanged` or `--skip-worktree`) while the mark is on: each save says that it isn't committed, and Zonewiki doesn't delete, rename or move the file, nor move anything into its space from another where that would change it, nor undo a change of it or restore an old version over it, and refuses **Keep mine** and **Reload theirs** when [changes clash](writing.md#when-changes-clash) there.

## Editing the files with another editor

You can change the files with any text editor, a script or a sync tool while Zonewiki runs.
It reads them from disk each time, so:

- a changed page shows its new text the next time you open it;
- a new `.md` file is a new page, and shows in the page list and search;
- a deleted file is gone from the wiki.

Changes made outside Zonewiki show as [uncommitted changes](history.md#uncommitted-changes), which you commit from the badge at the top of every page.
You can also commit them yourself with `git` in the space's folder.

> [!TIP]
> If the page is open in Zonewiki's editor while you change the file, the editor merges your two edits when they touch different lines.
> When they touch the same lines, it asks which to keep.

Edit the task files by hand only with care: they must stay valid JSON.
A broken task file stops changes to its tasks until it is fixed, so no task is lost.

## Backups

Back up the whole wiki folder, including each space's `.git/` and `.zone/`: nothing of the wiki is kept anywhere else.

| How | What you get |
|-----|--------------|
| Copy the folder while Zonewiki is stopped (`./run.sh down`) | Everything |
| A snapshot of the disk (a NAS's snapshots, ZFS, btrfs), also while Zonewiki runs | Everything; the newest history entries may need the repair [after a power cut](#after-a-power-cut) |
| `git push` of each space to a remote | Its pages, uploads and tasks with their history, but not `.zone/` |

A wiki in a Docker volume has no folder to copy: [export it](self-hosting.md#on-a-nas) instead.
Don't copy the folder file by file while Zonewiki runs: the copy can catch a change halfway.
Don't use a backup tool that follows `.gitignore`: it skips all of `.zone/` without saying so.
You may leave out `.zone/index/`; building the search indexes again takes a while on a big wiki.

Treat every backup as you treat the wiki: it holds every user's private pages, and a copy of the folder holds the password hashes too.

### Pushing to a git remote

Each space is pushed by itself, to a remote of its own.
In the space's folder (`main/`, `garden/`, `~/anna/home/`), as the user Zonewiki runs as:

```bash
cd main
git remote add origin git@github.com:anna/wiki.git
git push origin HEAD
```

A push copies only what is committed, and never a page or file that git ignores.
Zonewiki doesn't push by itself: push now and then, or from a scheduled job.
If a push is refused after a power cut, fetch and merge, then push again.

> [!WARNING]
> A git remote has no `.zone/`: no users, no passwords, no settings.
> A clone won't start without `.zone/config`, and without `.zone/spaces/` no one sees the main space or any space people share.
> So keep a copy of `.zone/` beside the remote.

### Restoring

Put the whole folder back where `ZONE_DATA` points and start Zonewiki.
The files must belong to the user Zonewiki runs as, and only that user should be able to read `.zone/config` and `.zone/secret_key`.
Without `secret_key` everyone signs in again; without `grants` the assistants connected by signing in connect again.

If your wiki has [share links](teams.md#share-links), delete `.zone/share-links` from the restored folder before you start Zonewiki.
Otherwise links revoked since the backup open again until their day.
Deleting the file ends every link, so people make the ones they still need again.
Delete it too before you start an older Zonewiki on the folder ([Share links for strangers](self-hosting.md#share-links-for-strangers)).

If you roll the folder back to a snapshot in place, without restarting the machine, have Zonewiki check the history:

1. Stop Zonewiki.
2. Roll the folder back.
3. Delete `.zone/booted` in it.
4. Start Zonewiki.

The full rules: [Backups](../spec/deployment.md#backups).

### After a power cut

What you save is on disk before Zonewiki says it is saved, so a crash or a power cut never takes the text a page had last.
Only with the setting `ZONE_SYNC=off` can it take the last saves themselves.

A power cut can take the history entries of the last minute or so, and with them a text you saved and then changed again or deleted in that time.
The next start repairs the history by itself in nearly all cases: what lost its entry gets a new one, "Repaired after a power cut", which doesn't say who saved it.

- If the start can't repair the history, it changes nothing, and the log says what helps.
- If saves in a space stay uncommitted afterwards, restart Zonewiki.
- If you had just committed with `git` yourself, that commit may be lost, but its changes are still in the files.
  The space then waits for the admin: pages open and can be saved, but no save gets a version, the space's history can't be shown, and renaming, deleting or restoring a page there is refused.
  Zonewiki's log names the commit and the `git` command that puts the history right; then commit your changes again.
- What was saved while a space waited stays an [uncommitted change](history.md#uncommitted-changes) until you save the page again or commit it.
- A commit that is still there but missing from the history stays out of it: Zonewiki's log names it, if one of git's own logs still does, with the command that brings it in.

The full rules: [A history a power cut broke](../spec/deployment.md#a-history-a-power-cut-broke).

## Deleting for good

A deleted page stays in the history, so it can be brought back.
To erase something with its whole history, erase the space it is in: [close the space, then delete it for good](teams.md#deleting-a-space-for-good).
If it was moved there from another space, that space's history still holds its older versions.
If your wiki has the folders `.zone/sequences-dropped/` or `.zone/archive/adopted/`, they can hold texts of an erased space too.
Zonewiki never deletes them: look through them and delete them by hand.
Backups, exports and clones made before still hold it too: delete those as well if it must be gone everywhere.

## Moving to another Zonewiki

A wiki moves in one file: from your computer to a server or a NAS, to the hosted Zonewiki, or from there to a Zonewiki of your own.
The file holds the pages, uploads and tasks with all their history, who is in each space, and the users with their passwords.
Notes from another app, such as an Obsidian vault, come in as pages instead: see [Importing notes](importing.md).

1. Where the wiki is now, write the file; Zonewiki may keep running:

   ```bash
   ./run.sh export > my-wiki.tar.gz
   ```

   If the command stops with an error, `my-wiki.tar.gz` is not a whole export: do what the error says and export again.
   If it says that the file is written without something, it ends with exit code 3, not 0: the file is good, but look at what is missing before you delete the old wiki.
   Exit code 4 says that the file is written, but Zonewiki couldn't read something: it isn't in the file, or what is missing may not all be named. Make it readable and export again.
   So a script may delete the old wiki after exit code 0 only.
   Other files that git ignores, such as an editor's backup or a picture you put beside a page by hand, are left out without a word, also with exit code 0.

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
- Set the server's own settings again, such as `hosts`, `base-url` and `storage-max` ([Where settings live](self-hosting.md#where-settings-live)); the import names those it left out.
- Open invite and reset links no longer work: make new ones.
- The **Usage** page counts from nothing.

> [!WARNING]
> Of the pages, uploads and tasks, only what is in the history moves.
> [Commit what isn't committed yet](history.md#uncommitted-changes) before you export; if the export command still names files with such changes, commit them and export again.
> Changes that git was told not to look at (`git update-index --assume-unchanged` or `--skip-worktree`) are not in the export.
> Pages, other markdown files and uploads that git ignores are not in it either, nor is a git repository inside a space's folder.
> Nor is a text someone left in the editor when [changes clashed](writing.md#when-changes-clash): they open the page's editor, choose what becomes of it, and you export again.
> The export names them: read what it says before you delete the old wiki, and copy them by hand.
> It also names what somebody changed while it was being made: export again to take that along.
> The file says it too: when something was left out, `NOT-IN-THIS-EXPORT.txt` in its `wiki` folder names every such file, text and repository, so after a **Download** unpack the file and look for that list before you cancel the wiki.

The file is as private as the wiki: it holds every user's private pages and the hashes of their passwords.
With the binary the commands are `zonewiki export` and `zonewiki import FILE`.
To move only a task list, [export its tasks](tasks.md#export-and-import).
The full rules: [Moving a wiki](../spec/deployment.md#moving-a-wiki).

## Size limits

| Limit | Default | Set by |
|-------|---------|--------|
| One upload, or a zip of notes to import | 100 MB | `upload-max` in `.zone/config`, such as `25MB` |
| The whole wiki | No limit | `storage-max` in `.zone/config`, such as `5GB` |
| A page, a task or an assistant's request | 16 MB | Fixed |

`storage-max` counts every file in the folder except the history and `.zone/`.
When the wiki is full, Zonewiki refuses new pages, notes and uploads with "The wiki is full", and an undo that would bring an upload back.
It never refuses an edit, a delete, a rename or a task, so nothing you typed is lost.
Delete pages or files to make room.
The full rules: [Storage limit](../spec/users.md#storage-limit).

## How big a wiki can be

Zonewiki stays quick up to several thousand pages and open tasks.
Past about ten thousand of either, pages open noticeably slower, sooner on a NAS; closed tasks cost nothing until you look at them.
A wiki isn't made for many people saving at the same moment.

## Leaving Zonewiki

There is nothing to export: stop Zonewiki, and the folder is still there.

- Open it in any Markdown editor or note app that reads a folder of files; many understand `[[wikilinks]]`, others show them as plain text.
- Read the history with `git log` or any git tool.
- The tasks are JSON, which a script turns into whatever the next tool imports.

From the hosted Zonewiki, **Download** under **Export** on your account page gives you the folder as a file to unpack, without [what an export leaves out](#moving-to-another-zonewiki).

To come back, point Zonewiki at the folder again.
A folder unpacked from an export doesn't start: keep the file, and [import it](#moving-to-another-zonewiki).
