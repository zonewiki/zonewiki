# The wiki guide

A guide says how your wiki is kept: where things go, which tags you use, what stays private.
It is for everyone who writes in the wiki, and their assistants follow it.
The wiki has one, and a space can have its own, for its pages and the people in it.
You write it once, as an ordinary page, and it holds for every assistant that connects, whichever app it runs in.
This page explains the wiki guide and folder guides, and gives you a starter guide to copy.

## The wiki-guide page

The page `wiki-guide` is your wiki's guide.
An admin makes it with **Write one** under **Admin › Wiki**, and writes your conventions in plain words.

Its text is shown to every assistant at the start of each session, together with Zonewiki's own advice, and where they differ, your guide wins.
An edit shows from the next session on.
Keep it short and to the point: an assistant reads it every time, and a very long guide is cut, with a pointer to read the rest.

Like any page, it has a history, so you can see who changed it and restore an older version.

Everyone who can sign in can read this page, also people who aren't in the main space.
On a [public wiki](teams.md#a-public-wiki) whose main space is open to everyone, visitors who aren't signed in read it too.
Don't put names or details in it that are meant for the main space alone.

### No guide yet

Without a `wiki-guide` page, an admin's assistant that may write is told to offer to start one.
When you, as an admin, tell it how you want something kept ("meeting notes go under `meetings/`, one page per meeting"), it offers to propose that for the guide, and you [confirm it](#when-an-assistant-changes-a-guide).
Anyone else's assistant is told that an admin can write the guide.
That way the guide grows from what you actually decide.

## Find and edit a guide

| Guide | To read it | To change it |
|---|---|---|
| The wiki's | **Wiki guide** in [the user menu](navigation.md#the-user-menu) | **Edit** under **Admin › Wiki** (admins) |
| A space's | the line **Guide: how this space is kept** on the space's folder page | **Edit** under **Manage…** on **Spaces** (the space's owners) |

Where there is no guide yet, **Write one** stands in place of **Edit**.
If your wiki has only an `AGENTS` or `CLAUDE` page at the top of `main/`, **Admin › Wiki** has both: **Edit** with that page's name, and **Write one** for `wiki-guide`, the page that **Wiki guide** in the user menu opens.
When someone else changes the wiki's guide or a guide of a space you are in, you are told on [Updates](navigation.md#updates), without watching anything.
The morning's mail, if you [turned it on](teams.md#notifications), lists it too when it has other news.

## Folder guides

A folder can have a guide of its own, for the pages in it and in its subfolders.
A space's guide is the one in the space's own folder, such as `garden/AGENTS`.
It is a page named `AGENTS` or `CLAUDE` in that folder (the file `AGENTS.md` or `CLAUDE.md`, in any case), for example `meetings/AGENTS`.
These are the names coding assistants look for too, so the same file guides an assistant that works on your wiki's files directly.

The guides for a page are the wiki's, then each folder's on the way down to the page.
So `wiki-guide` says what holds everywhere, and `meetings/AGENTS.md` adds what holds for meeting notes: their layout, their tags, who they are for.

An assistant is given a guide as you wrote it: a line that holds only `@other-page.md` stays a line, and that page's text doesn't come with it.
So write in the guide itself what assistants are to follow.

## How assistants use guides

Assistants are told to read the guides before they draft anything for the wiki, so the draft follows them from the start.
Zonewiki also checks: an assistant that writes to a page under a guide it hasn't read is stopped, nothing is written, and it is shown the guide first.
When you change a guide, every assistant sees the new text before its next write there.

Guides cover pages.
Tasks aren't checked against them, but an assistant still reads in the wiki guide how you like tasks kept.

## Who may change guides

A guide steers every assistant that reads it, so only a few people may change it:

- **The wiki's guide** (`wiki-guide`, and an `AGENTS.md` or `CLAUDE.md` at the top of `main/`): only admins.
  Every user reads it, whichever spaces they are in.
- **A folder's guide in `main/`**: the main space's owners (at first the admins).
- **A space's guide**, such as `garden/AGENTS.md`: only the space's owners; an admin who isn't an owner can't either.
  Assistants are told whose guide it is, and the wiki's guide wins over it.
- **A guide in your private folder**, such as `~/<you>/home/AGENTS.md`: only you and your own assistant, and nobody else reads it.

A page a guide names in a line, such as `@other-page.md`, isn't part of the guide: whoever writes in its space can change it, and only who sees it there can read it.
Everyone else sees a guide read-only, as a viewer sees a page.
[Teams](teams.md#roles) explains the roles.

## When an assistant changes a guide

An assistant can't change a guide that others follow too, not even an admin's assistant.
It can propose a change, if you may change that guide yourself:

1. Ask your assistant for the change. It answers that nothing is changed yet, and where to confirm it.
2. Open that address, or click **Read the change** on the guide's page, under **Admin › Wiki** or under **Manage…** on **Spaces**.
3. Read the whole change, then click **Confirm** or **Dismiss**.

Any admin can confirm a change of the wiki's guide, and any owner of the space a change of a space's guide.
Only those people see that a change waits.
If someone edited the guide in the meantime, the change can only be dismissed: ask your assistant to propose it again.

In your own private spaces your assistant writes the guide itself, without asking here.

An owner's assistant may also move a folder together with its guide, within the same space and to a folder where nothing is yet.

The full rules: [Guides](../spec/users.md#guides).

## If you don't trust every admin

An admin's guide, like any page your assistant reads, could ask it to do something else, such as reading files on your computer.
Assistants are told that a guide only says how the wiki is kept, which lowers the risk, but nothing enforces it.
On a wiki whose admins you don't fully trust:

- [connect your assistant](assistants.md#give-a-connection-less) so that it can only read;
- keep the questions your assistant asks before it acts turned on;
- limit the folders on your computer it may read.

## A starter wiki guide

Copy this onto your `wiki-guide` page and change it to fit.
Delete what you don't need: a short guide that's true beats a long one that isn't.

```markdown
# Wiki guide

How this wiki is kept. Follow it when you write here, and ask me when it doesn't say.

## Where things go

- `projects/<name>`: one page per project: goal, status, decisions, links.
- `meetings/`: one page per meeting, named `YYYY-MM-DD-topic`.
- `people/<name>`: what I need to remember about a person I work with.
- `howto/`: how to do recurring things, written as steps.
- Before making a page, search for one on the topic and extend it.

## What stays private

- Anything about health, money, family or a person's private life goes under my private folder.
- Never copy text from a private page or a space's page into a shared one without asking.

## Tags

- Use the tags that exist (list them first); don't invent near-duplicates.
- Page tags: `#project`, `#howto`, `#reference`, `#idea`.
- Task tags: `#work`, `#home`, `#errand`, `#waiting`.

## Links

- Link a new page from the page on its topic, or from its folder's `index`, when one fits.
- When none fits, make the page anyway and don't ask: its folder's list shows it.
- Link a private page only from pages its readers see; a note needs no link.

## Page layout

- Start with a one-line summary of what the page is for (a folder's list shows it under the title).
- Short sections with `##` headings; lists over long paragraphs.
- Link related pages with `[[wikilinks]]`; put sources in the frontmatter's `sources`.

## Notes and tasks

- Something to do is a task, not a line on a page; give it a due date only when there is one.
- A quick thought I haven't sorted is a note; file it into a page when its place is clear.
- Tasks for the team go in a shared list; my own stay in my Inbox.

## Ask me first

- Before deleting, renaming or moving a page.
- Before replacing text on more than one page.
- Before assigning a task to someone else.
- When you're unsure where something belongs.
```
