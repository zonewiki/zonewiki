# Pages

A page is the basic unit of your wiki: one Markdown file, with a title, text and links to other pages.
This page covers how you make, link, rename and delete pages, and what a page can carry.

## What a page is

Every page is a Markdown file in your wiki's folder.
Its **title** is the first `# Heading` in the file.
Its **name**, also called its slug, is the file name without `.md`: lowercase, with hyphens for spaces.
A page titled "Garden shed" is usually the file `garden-shed.md`, and its address is `/page/main/garden-shed`.

Pages can live in **folders**.
`projects/garden-shed.md` is the page `projects/garden-shed`, and you link to it by that name.
A folder needs no setting up: it exists as soon as a page is in it.
With several users, your private pages live in `~/<you>/home/` and a space's pages in `<name>/` ([Teams](teams.md#where-a-page-lives-decides-who-sees-it)).
The main space's pages, at first everyone's, live in `main/`: a folder named `private` there is not private.

Because pages are plain files, you can also edit them in any text editor on disk.
Zonewiki picks up the change (see [uncommitted changes](history.md#uncommitted-changes)).

## The page view

![A wiki page in Zonewiki: the page in the middle, "On this page", Backlinks, Linked tasks and Links to on the right](../screenshots/page.png)

### The header and the page menu

At the top right of every page, in line with its path (on a phone beside its title), are an **Edit** button (or press `e`) and a **⋯** button that opens the page menu:

| Entry | What it does |
|---|---|
| **Present** | shows the page as slides, one per heading (also `p`; only on pages with headings) |
| **History** | every saved version of the page (see [History and undo](history.md)) |
| **Print…** | the browser's print dialog, where you can also save a PDF |
| **Watch** | tells you when someone else changes the page (see [Watching pages](history.md#watching-pages)); **Watched with folder/** when you watch its folder |
| **Discuss…** | raises a point on the page for its other readers, without changing it (see [Discussing a page](#discussing-a-page)) |
| **Tell…** | lets people who read the page know of it (see [Telling someone about a page](writing.md#telling-someone-about-a-page)) |
| **Move to space…** or **Make shared…** | moves the page to another place you write in, to more readers or fewer (below) |
| **Rename…** | gives the page a new name or folder (below) |
| **Delete…** | deletes the page after asking (also `Ctrl+Delete`) |

Under the title, a row shows the page's tags, a **tldr** switch for its summary and when the page last changed (**Changed 3 days ago**; point at it for the day and time).
Above the title, at the page's top edge, a small line says who sees the page where that isn't everyone: a lock and **Only you see this page.** on a private page, and on a space's page two people, the space's name and its people.

### Looking at a link before you open it

Rest the pointer on a link to a page or a task in the text, and a small card shows what it leads to: its title, its summary or first words, when it last changed.
Reaching the link with `Tab` shows the card too, and `Escape` closes it; there are no cards on a phone or in sharing mode.

### Copying a link

Hover over the title or a heading and a small link icon appears after it.
Click it to copy the address of the page, or of that section with its `#anchor`.
"Link copied" confirms it.
The anchor is the heading's text in lower case, with `-` between words (`#meeting-notes`).

### Contents and connections

On a wide screen a column on the right has both:

- **On this page** lists the page's `##` and `###` headings once it has at least three.
  The section you're reading is marked, and **↑ Back to top** appears once you scroll down.
- Below it are the page's connections:
  **Backlinks** (pages that link here), **Linked tasks**, **Related**, **Links to** (the pages this one links to) and **Files** (the files it links to or shows).

On narrower screens there is no column.
Click **On this page** at the top to see the headings; on a phone it is the first entry of the page's ⋯ menu.
The connections are at the end of the page,
and a `← 3` chip in the top row says how many pages link here; hover or tap it to see them.

### Backlinks and linked tasks

- **Backlinks** lists every page with a link to this one, wikilink or ordinary Markdown link.
  Where a part of the wiki you see can't be read, the page still opens and says in their place that the pages linked with it couldn't all be read just now.
- **Linked tasks** lists the open tasks whose title or description links to this page.
  A task that links to one section also puts a chip, a ticked box and their number, on that section's heading, listing its tasks.
  A task with comments shows a speech bubble and how many; click a task to open it right on the page.

### Discussing a page

You can raise a point on a page without changing it: "is this still right?", "who decided this?".
This is only offered once someone else uses the wiki.

1. Open the page menu and choose **Discuss…**, or hover a section's heading and click the speech bubble beside it.
   Select a passage first, and it is quoted.
2. A dialog for a new task opens, with the link to the page or section already in its description.
   Type your point as the title.
3. Choose a **List** that the people you mean can see: the lists of the page's space come first.
   Your Inbox won't do: only you see it.
4. To tell someone, put their name in **Assignee**, or write `@name` in the description.
5. **Save**.

The point now shows under the page's **Linked tasks**, and at its section's heading.
Click it to read it and to answer with a comment, without leaving the page.
When it is settled, complete the task, and it leaves the page.

A point is an ordinary task ([Tasks](tasks.md)).
Who sees it is who sees its list, not who sees the page.
The full rules: [Discussing a page](../spec/tasks.md#discussing-a-page).

### Files

**Files** lists the files the page links to or shows, images included, each with its size and an icon for its kind.
Click one to open or download it.
A file is listed while the page links to it.
The full rules: [Files](../spec/routes.md#files).

### Folding sections

Every `##` and `###` heading with text under it has a small chevron.
Click it to fold the section away; the heading then shows a wavy line with **folded** in it, which you click to open it again.

- `Alt`+click folds or unfolds every section at once.
- Press `z` to fold all sections, and again to unfold them.
- `]` and `[` jump to the next and previous section.

Folding is only for viewing: the file doesn't change, and every page opens unfolded.
Find in page, following a link to a section, and printing all open folded sections.

## Making a page

Most pages start as a link.

1. On any page, write a link to the page you want, such as `[[Garden shed]]`, and save.
2. The link shows as a red link, because the page doesn't exist yet.
3. Click it. The editor opens for the new page with its title filled in.
4. Write, then click **Done**. The page now exists, and the link turns normal.

This way a page is linked from somewhere and easy to find again.

Other ways in:

- From a folder: click the folder in a page's breadcrumb, then **New page here** ([A folder's pages](navigation.md#a-folders-pages)).
- From a note: **Move to wiki…** in the note's ⋯ menu turns it into a page (see [Notes](notes.md)).
- From a zip of notes, such as an Obsidian vault: **Import pages** in the search list (see [Importing notes](importing.md)).

## Linking pages

### Wikilinks

A **wikilink** is a link to another page by its name, in double brackets:

| Write | Links to |
|---|---|
| `[[Garden shed]]` | the page `garden-shed` |
| `[[projects/garden-shed]]` | a page in a folder |
| `[[Garden shed\|the shed]]` | the same page, shown as "the shed" |
| `[[Garden shed#Roof]]` | the section "Roof" on that page |
| `[[#Roof]]` | the section "Roof" on this page |

You rarely type a name in full: in the editor, `[[` opens a list of pages to pick from (see [Writing](writing.md#completing-links)).
Ordinary Markdown links like `[the shed](/page/main/garden-shed)` work too, and count as backlinks.

### Red links

A link to a page that doesn't exist yet is shown in red.
Clicking it opens the editor so you can write the page right away.
Red links are a to-do list for your wiki: pages someone thought should exist.
A link names a page by its whole path from the top of its space, so `[[Garden shed]]` doesn't find `projects/garden-shed`.
When a page of that name is somewhere else, the editor asks **Did you mean `projects/garden-shed`?**:
**Link to projects/garden-shed** points the link there, and **Write a new page** writes the new one.
The full rules: [Missing pages](../spec/rendering.md#missing-pages).

### Links between private and shared pages

With several users, a link only works for people who can see the page it leads to.
A link from a shared page to your private page shows a lock for you; everyone else sees plain text.

A link names a page of the space its page is in, so a red link on a private page or a space's page makes the new page in that same place.
On a page of the space dev, `[[Idea]]` leads to the space's own page `idea`; the link stays as you wrote it.
Its editor says **This new page will be a page of @dev** (or **in your private space**); **Make it shared instead** makes a shared page and points the link there.
To link a shared page from there, name the main space: `[[/main/Idea]]`, marked with a globe while the page is new.
The full rules: [A new page from a link](../spec/spaces.md#a-new-page-from-a-link).

## Renaming a page

Choose **Rename…** in the page's ⋯ menu (or **Rename…** in the editor's toolbar), type the new name and click **Rename**.
You can type a title like "Garden Shed 2027"; Zonewiki turns it into a name, and the page stays in its folder.

Every link to the page in its space follows, keeping its label and anchor.
A link without a label shows the new name: `[[Garden shed]]` becomes `[[garden-shed-2027]]`.
Give a link a label (`[[Garden shed|the shed]]`) to keep its words.
The page's history follows it to its new name.
Moved to another space, its history there starts with the move; the earlier versions stay in the old space.
Rarely, the old copy can't be taken away at once: a line above the moved page then says where it still is, and whether to remove it there yourself or Zonewiki takes it away at its next start.
Task lists on the page keep showing the same lists, as long as its new readers can see them ([Who may move a page to another space](../spec/users.md#who-may-move-a-page-to-another-space)).

Zonewiki refuses a name another page already has; nothing is overwritten.
The home page can't be renamed.

## Moving a page into a folder

A move is a rename with the whole address, from the space on.
Rename `main/garden-shed` to `main/projects/garden-shed` and the page is in the folder `projects`, which is made if needed.
Links to it follow, and the page's own relative links are adjusted so they still lead to the same places.

A whole folder moves from its page list (click a folder in the breadcrumb): **Move folder…** takes the space to move it to and the folder's name there.
Keep the space and change the name to rename the folder; a move to another space asks first, as a page's does ([Moving a page to more or fewer readers](teams.md#moving-a-page-to-more-or-fewer-readers)).

All pages of a private space move the same way: click the space in the breadcrumb of one of its pages, then **Move folder…**.
Leave the folder empty to put them at the top of the space you choose (the main space needs a folder).
The private space itself stays, with its task lists, its history and any file no page shows, still seen by you alone.
Its home page stays too if you never changed it.
If you watch the whole private space, that watch stays with it: watch the new folder to be told of changes there.
A line above the moved pages says so, to you alone; when you no longer need the space, close it with **Close…** under **Manage…** on **Settings › Spaces**.

## Sharing a page with more people

Where a page is kept says who sees it, so sharing a page means moving it.
Choose **Move to space…** (or **Make shared…**) in the ⋯ menu, pick a place you write in, and Zonewiki says who will see the page and who no longer will.
How it works, and what happens to links and files: [Moving a page to more or fewer readers](teams.md#moving-a-page-to-more-or-fewer-readers).

## Deleting a page

Choose **Delete…** in the ⋯ menu (or press `Ctrl+Delete`, or **Delete** in the editor) and confirm.
Links to the page turn into red links.

Deleting isn't final: **Deleted Pages** brings it back with one click (see [History and undo](history.md#deleted-pages)).
The home page can't be deleted.

## The home page

Your wiki's home page is the page `main/index`, the file `main/index.md`.
The logo and **Wiki** (or your wiki's title) at the top left lead to it, and so does `g` then `h`.
It's an ordinary page: put on it whatever helps you find your way, such as links to your main pages.
While it has nothing on it but its title, it shows a **Getting started** box ([A new wiki](getting-started.md#a-new-wiki)).
It can't be renamed or deleted.

With several users, your private home (`~/<you>/home/index`) and each space's home (`<name>/index`) work the same way.
Zonewiki makes each the first time you open it.

## Frontmatter

A page may start with a block between two `---` lines, called **frontmatter**, that holds facts about the page:

```markdown
---
tags: garden, project
tldr: A 2×3 m shed at the back of the garden, built over five weeks.
sources: [[Garden budget]], https://example.com/shed-guide
---
# Garden shed
```

| Key | What it's for | How it shows |
|---|---|---|
| `tags:` | the page's tags, comma-separated or one `- tag` per line | pills under the title; click one to search for the tag |
| `tldr:` | a short summary | a **tldr** switch under the title that shows it |
| `sources:` | where the page's facts come from: URLs, `[label](url)` or `[[page]]` | a **Sources** list at the end of the page |

You edit frontmatter as text in the editor.
Other keys are kept but ignored; dates aren't needed, since the history knows when the page changed.

## Uploads and images

To add a file or image to a page, paste it or drag it into the editor (several at once if you like), or click **Attach** in the formatting bar.
Zonewiki uploads it and writes the link for you:
an image as `![name](url)`, which shows the image (an [HTML file](#html-files) too), any other file as `[name](url)`, a link to download it.

- Files are kept in an `_assets/` folder next to the pages: the wiki's own, or your private folder's or a space's for a page there, so they're seen by the same people as the page.
- A link written from the page's own file (`_assets/a.png`, or `../_assets/a.png` one folder down) shows the file of the page's own space.
  Copied into a page of another space, it shows that space's file of the same name, if there is one, not the file it showed before.
- A pasted screenshot gets a unique name.
  A file whose name is taken opens a dialog for a new name, or **Overwrite** to replace the file already there.
- Your admin may set a size limit for uploads.

Click an image on a page to see it large, filling the window.
Zoom with **+** and **−**, the mouse wheel or a pinch, and drag to move it; **Fit** shows all of it again.
`Esc`, **×** or a click beside it closes it.
An image that is a link stays a link.
Set an image's width with `|` and a number of pixels in its description: `![Shed plan|300](…)` (never wider than the screen).

An image from another website isn't loaded, so a page can't leak what you read to other sites.
It shows as a link with a small picture sign before it instead, unless the person running your Zonewiki allowed that site.

### HTML files

An HTML file, such as a chart, a report or a prototype an assistant made for you, can be shown on a page.
Upload it as any file; its line `![Sales by month](_assets/report.html)` must stand alone, with an empty line above and below.

- For a report made for a big screen, add its width: `![Sales by month|1920](_assets/report.html)` lays it out 1920 pixels wide and shrinks it to fit the page.
- Drag the frame's lower right corner to make it taller while you look at it.
- **Open** shows it by itself in the window, with its scripts running, at an address you can bookmark, for a second screen or a wall.
  **Download** gives you the file.
- On the page its scripts don't run, so a chart that a script draws is missing there until you press **Open**.
- Everything must be in the one file: it can't load scripts, styles, pictures or data from anywhere.
- What the file says isn't searched, so say in the page's text what it shows.
- If you open Zonewiki over plain `http://` on a network, its scripts don't run with **Open** either.

> [!WARNING]
> Open only HTML files whose maker you trust.
> The file can't see your wiki or your sign-in.
> But once you press **Open**, its scripts can send what is in the file, what you type into it and your IP address to someone else.
> So don't type a password into it.

The full rules: [HTML files](../spec/security.md#html-files).
