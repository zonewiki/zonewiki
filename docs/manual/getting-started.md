# Getting started

Your first ten minutes in Zonewiki: what's where, your first page, a note and a task, planning your day, and how to find things again.
Everything else in this manual builds on these few steps.

![A wiki page in Zonewiki: the sidebar on the left, the page in the middle, its table of contents, backlinks and linked tasks on the right](../screenshots/page.png)

## The modules

Zonewiki has three parts, called modules.
You switch between them in the sidebar at the left of every page (on a phone, with the tab bar at the bottom):

| Module | What it is |
|--------|------------|
| **Wiki** (or your wiki's title) | Your pages: Markdown, linked to each other. |
| **Tasks** | A task manager of its own: what's on today, a board to plan the days ahead, lists, repeating tasks. |
| **Notes** | Quick notes, written down now and filed into the wiki later. Only you see them. |

Signed in, everyone except viewers also has **Private**, for pages only you see, and a line for the spaces you're in ([The sidebar](navigation.md#the-sidebar)).
[Teams](teams.md) explains who sees what.

## A new wiki

With its first user's name and password, a new wiki asks **Who is this wiki for?**

- **Just me.** Your pages are private, and the wiki opens on your private home page.
  The sidebar has no **Wiki** line until you [add the main space](teams.md#adding-the-main-space), whenever you want to share.
- **Me and others.** You get your private pages and a shared space, **Wiki**, that everyone you invite can read and change, unless you make them a viewer.

A new wiki's home page is empty, and while it is, it shows a **Getting started** box with the ways in:
**Write your home page**, **Import from Obsidian, DokuWiki or Markdown** (a zip of a vault, of a DokuWiki's `data/` folder or of a folder of Markdown files: [Importing notes](importing.md)), **Add example pages**, **Connect an assistant** ([Assistants](assistants.md)), **Invite people** (for an admin) and **Read the manual**.
**Markdown in a minute** under them shows the few lines of syntax a first page needs.
The box is never part of the page, and it goes as soon as the home page has anything on it.

In a wiki just for you the box is on your private home page.
It offers the import, the example pages and the manual, and below them **Add the main space…** and **invite people**.
What you import there, and the example pages, go into your private pages.

**Add example pages** makes a short tour in the folder `tour` beside the home page, linked from it, to try things out on.
To remove it, **Undo** the change "Add the example pages" in **Changes** ([Undoing a change](history.md#undoing-a-change)).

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

Without a date of your own, the task starts today, so it shows up under **Today** in Tasks.
The number under **Lists** in the sidebar (on a phone, on the **Tasks** tab) counts what's due.

## Plan your day

Click **Tasks** (or press `g`, then `t`).
A new wiki opens **All tasks** as a **Plan**: a board with a section for each day (**Flat** beside it shows one plain list).
**Today** there is what you planned for today, and what is due or overdue.
Drag a task from **Unplanned** onto a day, and it's under Today when that day comes.
Tick a task's box when it's done.

Once there is a task list, **Tasks** opens **My tasks** instead, where **Today** is a tab of its own.

[Tasks](tasks.md) has the rest, such as lists, repeating tasks, your own saved views, assigning tasks and showing tasks on a page.

## Find things

Press `Ctrl+P` (`⌘P` on a Mac), or click **Search** in the sidebar.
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
