# Getting started

Your first ten minutes in Zonewiki: what's where, your first page, a note and a task, planning your day, and how to find things again.
Everything else in this manual builds on these few steps.

![A wiki page in Zonewiki: the page in the middle, its table of contents on the left, backlinks and linked tasks on the right](../screenshots/page.png)

## The modules

Zonewiki has three parts, called modules.
You switch between them with the pills at the top left of every page (on a phone, with the tab bar at the bottom):

| Module | What it is |
|--------|------------|
| **Wiki** (or the title your wiki's main space was given) | Your pages: Markdown, linked to each other. The pill, with the logo, takes you to the home page. |
| **Tasks** | A task manager of its own: what's on today, a board to plan the days ahead, lists, repeating tasks. |
| **Notes** | Quick notes, written down now and filed into the wiki later. |

Two more appear when they apply:

| Module | What it is |
|--------|------------|
| **Private** | Your own pages, which only you see. Every user but a viewer has it. |
| **Spaces** | The pages of a space you're in, which only its members see; with one space it carries that space's title. You see it only when you're in a space. |

Your notes are private too: only you see them until you move one into the wiki.
[Teams](teams.md) explains who sees what.

## A new wiki

A new wiki's home page is empty, and while it is, it shows a **Getting started** box with the ways in:
**Write your home page**, **Import notes** (a folder of Markdown files or an Obsidian vault: [Importing notes](importing.md)), **Add example pages**, **Connect an assistant** ([Assistants](assistants.md)), **Invite people** (for an admin) and **Read the manual**.
**Markdown in a minute** under them shows the few lines of syntax a first page needs.
The box is never part of the page, and it goes as soon as the home page has anything on it.

**Add example pages** makes a short tour in the folder `tour`: a page on writing, one on links, one on tasks on a page, and a link to the tour on the home page.
Try things out on them.
They come in as one change, so the **Undo** on the change "Add the example pages" in **Changes** takes all of them away again ([Undoing a change](history.md#undoing-a-change)).

## Edit your first page

The home page is a page like any other.
Click **Edit** at its top right (or press `e`).
The editor opens with the page's Markdown, and a live preview beside it on a wide screen.

Type something, for example:

```markdown
# Home

Things I'm working on:

- [[Garden shed]]
- [[Q3 plan]]
```

Zonewiki saves as you type.
Click **Done** (or press `Ctrl+S`) to finish: the page is shown again and the change is saved as a version you can go back to.
[Writing](writing.md) has the editor and Zonewiki's Markdown in full.

## Link to a page not written yet

`[[Garden shed]]` is a wikilink: a link to another page by its name.
The page doesn't exist yet, so the link is shown in red with a dashed underline.
Click it, and the editor opens for the new page, ready to write.
Click **Done**, and the page exists, and the link on the home page works.

Starting a page from a link to it is the usual way in Zonewiki: the page is linked from somewhere from the start.
[Pages](pages.md) covers folders, renaming and moving.

## Write a note

Press `c`, then `n` (on a phone, tap **Note** in the tab bar).
Give the note a title and click **Create & Edit**.
The editor opens under the title: write whatever you need to remember, then click **Done**.

The note is now in **Notes**, newest first.
Later you can give it a proper place in the wiki, or add it to a page that already exists.
[Notes](notes.md) shows how.

## Add a task

Press `c`, then `t` (on a phone, tap **Task**).
A task dialog opens, wherever you are.
Type a title, and add dates and tags at its end in plain words, called quick-add:

```text
Call Ben tomorrow #work due:fri
```

That makes the task "Call Ben", starting tomorrow, due on Friday, tagged `#work`.
The fields below the title show what Zonewiki understood as you type.
Click **Save**: the task goes to your **Inbox**, and you stay on the page you were on.

Without a date of your own, the task starts today, so it shows up in **Today** in Tasks.
The number on the **Tasks** pill counts what's due.

## Plan your day

Click **Tasks** (or press `g`, then `t`).
**Today** shows what you planned for today, and what is due or overdue.
On **Open**, switch from **Flat** to **Plan**: a board with a section for each day.
Drag a task from **Unplanned** onto a day, and it's on Today when that day comes.
Tick a task's box when it's done.
Today is a saved filter, and you can save your own beside it: type one, such as `#work`, in the filter field and click **Save as tab** ([Saving tabs](tasks.md#saving-tabs)).

Tasks can be all the task app you need: [Tasks](tasks.md) has the rest, such as lists, repeating tasks, assigning tasks in a team, and showing tasks on a wiki page.

## Find things

Press `Ctrl+P` (`⌘P` on a Mac), or click **Search** at the top right.
With nothing typed, the dialog lists the pages you visited last, then your recently edited pages, so it works as a quick switcher.
Type a few letters to narrow the list by title; matches in pages' text and in tasks appear below.
Use the arrow keys and `Enter` to open one.
[Search](search.md) explains phrases, tags and dates.

## Learn the shortcuts

Press `?` anywhere to see every keyboard shortcut.
`Esc` closes the dialog.
The most useful ones to start with:

| Keys | Does |
|------|------|
| `Ctrl+P` | Search |
| `e` | Edit the page |
| `c` `n` | New note |
| `c` `t` | New task |
| `g` `h` | Go to the home page |
| `g` `t` | Go to Tasks |

## Where to go next

- [Pages](pages.md): links, folders, renaming, moving and deleting
- [Writing](writing.md): the editor and Zonewiki's Markdown
- [Tasks](tasks.md): Today and the Plan board, lists, dates, repeating tasks and assigning
- [Notes](notes.md): filing notes into the wiki
- [Search](search.md): finding pages and tasks
- [Getting around](navigation.md): the modules, shortcuts, phones, sharing and presenting
- [History and undo](history.md): every version, and getting old ones back
- [Teams](teams.md): users, private pages, spaces and groups
- [AI assistants](assistants.md): connecting Claude, ChatGPT and others
