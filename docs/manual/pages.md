# Pages

A page is the basic unit of your wiki: one Markdown file, with a title, text and links to other pages.
This page covers what a page shows, how you make, link, rename, move, share and delete pages,
and the extras a page can carry: tags, a summary, sources and uploaded files.

## What a page is

Every page is a Markdown file in your wiki's folder.
Its **title** is the first `# Heading` in the file.
Its **name**, also called its slug, is the file name without `.md`: lowercase, with hyphens for spaces.
A page titled "Garden shed" is usually the file `garden-shed.md`, and its address is `/page/garden-shed`.

Pages can live in **folders**.
`projects/garden-shed.md` is the page `projects/garden-shed`, and you link to it by that name.
A folder needs no setting up: it exists as soon as a page is in it.
Some folders are special when your wiki has several users:
`spaces/~/<you>/` holds pages only you see, and `spaces/<name>/` holds a space's pages, seen by its members (see [Teams](teams.md)); everything else is the main space's, at first everyone's.
Anything else in `spaces/`, and a page named `spaces` at the top, is seen by no one.
The folders `private/` and `groups/` at the top, where Zonewiki 0.7 kept private and group pages, and pages named `private` or `groups`, are the main space's like any other: everyone in it sees them.

Because pages are plain files, you can also edit them in any text editor on disk.
Zonewiki picks up the change (see [uncommitted changes](history.md#uncommitted-changes)).

## The page view

![A wiki page in Zonewiki: the page in the middle, "On this page" on the left, Backlinks, Linked tasks and Links to on the right](../screenshots/page.png)

### The header and the page menu

At the top of every page are its title, an **Edit** button (or press `e`) and a **⋯** button that opens the page menu:

| Entry | What it does |
|---|---|
| **Present** | shows the page as slides, one per heading (also `p`; only on pages with headings) |
| **History** | every saved version of the page (see [History and undo](history.md)) |
| **Print…** | the browser's print dialog, where you can also save a PDF |
| **Watch** | tells you when someone else changes the page (see [Watching pages](history.md#watching-pages)); **Watched with folder/** when you watch its folder |
| **Discuss…** | raises a point on the page for its other readers, without changing it (with someone else in the wiki; see [Discussing a page](#discussing-a-page)) |
| **Tell…** | lets people who read the page know of it (see [Telling someone about a page](writing.md#telling-someone-about-a-page)) |
| **Share…** or **Make shared…** | moves the page to another place you write in, to more readers or fewer (below) |
| **Rename…** | gives the page a new name or folder (below) |
| **Delete…** | deletes the page after asking (also Ctrl+Delete) |

Under the title, a row shows the page's tags, a **tldr** switch for its summary, and when it last changed (**Changed 3 days ago**; point at it for the day and time).
A private page shows 🔒 beside its title, a space's page 👥 and the space's name.

### Copying a link

Hover over the title or a heading and a small link icon appears after it.
Click it to copy the address of the page, or of that section with its `#anchor`.
"Link copied" confirms it.
The anchor is the heading's text in lower case, with `-` between the words (`#meeting-notes`);
a few anchors Zonewiki uses itself, such as `#new`, get `user-content-` in front (`#user-content-new`), and a link to `#new` still finds the heading.

### Contents and connections

On a wide screen (from about 1320 pixels) the page uses the room on either side:

- **On this page**, on the left, lists the page's `##` and `###` headings once it has at least three.
  The section you're reading is marked, and **↑ Back to top** appears once you scroll down.
- On the right are the page's connections:
  **Backlinks** (pages that link here), **Linked tasks**, **Related**, **Links to** (the pages this one links to) and **Files** (the files it links to or shows).

On narrower screens the connections are at the end of the page instead,
and a `← 3` chip at the right of the top row says how many pages link here.
Hover it (or tap it on a phone) to see them.

### Backlinks and linked tasks

- **Backlinks** lists every page with a link to this one, wikilink or ordinary Markdown link.
  With no pages linking here there is no **Backlinks**.
- **Linked tasks** lists the open tasks whose title or description links to this page.
  A task that links to one section also puts a `☑ 1` chip on that section's heading, listing its tasks.
  A task with comments shows 💬 and how many; click a task to open it right on the page.

### Discussing a page

With someone else in the wiki, you can raise a point on a page without changing it: "is this still right?", "who decided this?".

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

A point is an ordinary task, so everything in [Tasks](tasks.md) holds for it: it has comments and an assignee, it can be followed, and who sees it is who sees its list, not who sees the page.
The full rules are in [Discussing a page](../spec/tasks.md#discussing-a-page).

### Files

**Files** lists the files the page links to or shows, images included, each with its size: click one to open or download it.
A small icon before each name says what kind of file it is: a picture, sound or video, a document, a spreadsheet, an archive, or any other file.
A file you put on the page (pasted, dropped or attached in the editor) is listed as soon as the page links to it, and a file stops being listed when its link is gone.
It lists only files you may open, and none that isn't there; with no files on the page there's no **Files**.
The full rules are in [Files](../spec/routes.md#files).

### Folding sections

Every `##` and `###` heading with text under it has a small chevron.
Click it to fold the section away; the heading then shows a wavy line with **folded** in it, which you click to open it again.

- Alt+click folds or unfolds every section at once.
- Press `z` to fold all sections, and again to unfold them.
- `]` and `[` jump to the next and previous section.

Folding is only for viewing: the file doesn't change, and every page opens unfolded.
Find in page, a link to a section and printing all open folded sections.

## Making a page

Most pages start as a link.

1. On any page, write a link to the page you want, such as `[[Garden shed]]`, and save.
2. The link shows as a red link, because the page doesn't exist yet.
3. Click it. The editor opens for the new page with its title filled in.
4. Write, then click **Done**. The page now exists, and the link turns normal.

This way a page is linked from somewhere and easy to find again.

Other ways in:

- From a folder: **New page here** in the folder's list (click the folder in a page's breadcrumb) makes the page in that folder, and the list shows it even before anything links to it (see [A folder's pages](navigation.md#a-folders-pages)).
- From a note: **Move to wiki…** in the note's ⋯ menu turns it into a page (see [Notes](notes.md)).
- From a zip of notes, an Obsidian vault for one: **Import pages** in the search list (see [Importing notes](importing.md)).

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
Ordinary Markdown links like `[the shed](/page/garden-shed)` work too, and count as backlinks.

### Red links

A link to a page that doesn't exist yet is shown in red.
Clicking it opens the editor so you can write the page right away.
Red links are a to-do list for your wiki: pages someone thought should exist.

A link names a page by its whole path from the top of the wiki, so `[[Garden shed]]` doesn't find `projects/garden-shed`.
When a page of that name is somewhere else, the editor asks **Did you mean `projects/garden-shed`?**:
**Link to projects/garden-shed** points the link there (it keeps its words) and opens that page, and **Write a new page** writes the new one instead.
The full rules: [Missing pages](../spec/rendering.md#missing-pages).

On a page in your private space or a group's space, a link to a page that doesn't exist yet is kept in that space when you save:
`[[Idea]]` on a page of the space dev becomes `[[spaces/dev/idea|Idea]]`, and still reads "Idea".
A link to a page that exists stays as it is; to link a new page of the shared wiki from there, write a `/` first: `[[/Idea]]`.
The full rules: [A save keeps new links in the space](../spec/spaces.md#a-save-keeps-new-links-in-the-space).

### Links between private and shared pages

With several users, a link only works for people who can see its target.
A link from a shared page to your private page is marked 🔒 for you; everyone else sees plain text.
On a private page or a space's, a red link that still leads to the shared wiki (written before, or synced in) makes the new page in that space: its editor says **This new page will be a page of @dev** (or **in your private space**), and the link on your page points at the new page once you save it.
**Make it shared instead** opens the editor of the shared page.
Where you can't make pages in that space, and for a `[[/Idea]]` link, the red link is marked 🌐: it makes a shared page, and its editor says so.
[Teams](teams.md) explains private pages and spaces in full.

## Renaming a page

Choose **Rename…** in the page's ⋯ menu (or **Rename…** in the editor's toolbar), type the new name and click **Rename**.
You can type a title like "Garden Shed 2027"; Zonewiki turns it into a name.

Every link to the page in its space follows: wikilinks keep their label, Markdown links keep their style and anchor.
Links in code are left as written.
The page's history follows it to its new name; moved to another space, its history there starts with the move, and its earlier versions stay in the space it left, under the old name.
Moved to another space whose people all see the one it left, a page still shows the task lists it showed: `[[tasks: list=todo]]` on a page of dev moved into your personal space becomes `[[tasks: list=dev/todo]]`. Moved where some readers don't see the space it left, the name stays as written, so the page names no space to them.

Zonewiki refuses a name another page already has; nothing is overwritten.
The home page can't be renamed.

## Moving a page into a folder

A move is a rename with a folder in the name.
Rename `garden-shed` to `projects/garden-shed` and the page is in the folder `projects`, which is made if needed.
Links to it follow, and the page's own relative links are adjusted so they still lead to the same places.

A whole folder moves from its page list (click a folder in the breadcrumb): **Move folder…** takes the space to move it to and the folder's name there.
Keep the space and change the name to rename the folder; a move to another space asks first, as a page's does ([Moving a page to more or fewer readers](teams.md#moving-a-page-to-more-or-fewer-readers)).

## Sharing a page with more people

Where a page is kept says who sees it.
On one of your private pages, **Make shared…** in the ⋯ menu moves it into the shared wiki, where everyone who uses the wiki sees and changes it.
If you're in a space, the entry is **Share…**: it offers every place you write in (your spaces, your private folder, the main space), each with who would then see the page and who no longer would.
Links to the page on the pages of the place it goes to, and on your own private pages, follow, and copies of the files it shows go with it (those of the place it leaves: that place keeps its own); links elsewhere keep the old name and lead nowhere, so nobody learns where it went.
If a file can't go along (something in the way where its copy would go), nothing moves and you're told what is in the way.

Moving a page to *fewer* people works the same way, and asks the same.
A rename into another place says who will see the page and who no longer will, before it asks **Yes, move it**.
The full rules are in [Teams](teams.md).

## Deleting a page

Choose **Delete…** in the ⋯ menu (or press Ctrl+Delete, or **Delete** in the editor) and confirm.
Links to the page turn into red links.

Deleting isn't final: the page stays in the wiki's history,
and **Deleted Pages** brings it back with one click (see [History and undo](history.md#deleted-pages)).
The home page can't be deleted.

## The home page

Your wiki's home page is the page `index`, the file `index.md`.
The logo and **Wiki** (or your wiki's title) at the top left lead to it, and so does `g` then `h`.
It's an ordinary page: put on it whatever helps you find your way, such as links to your main pages.
While it has nothing on it but its title, it shows a **Getting started** box ([A new wiki](getting-started.md#a-new-wiki)).
It can't be renamed or deleted.

With several users, your private home (`spaces/~/<you>/index`) and each space's home (`spaces/<name>/index`) work the same way.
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

Other keys are kept but ignored.
You edit frontmatter as text in the editor; there's no separate form.
Dates aren't needed: the page's history knows when it changed.

## Uploads and images

To add a file or image to a page, paste it or drag it into the editor, or click **Attach** in the formatting bar.
Zonewiki uploads it and writes the link for you:
an image as `![name](url)`, which shows the image, any other file as `[name](url)`, a link to download it.

- Files are kept in an `_assets/` folder next to the pages: the wiki's own, or your private folder's or a space's for a page there, so they're seen by the same people as the page.
- A pasted screenshot gets a unique name.
  A file whose name is taken opens a dialog for a new name.
  **Overwrite**, with the name kept, writes over the file there when you click it, also one someone else uploaded while you were answering.
- Your admin may set a size limit for uploads.

Click an image on a page to see it large, filling the window.
There **+** and **−**, the mouse wheel or a pinch zoom, dragging moves it, and **Fit** shows all of it again.
`Esc`, **×** or a click beside it closes it.
An image that is a link stays a link.
Set an image's width with `|` and a number of pixels in its description: `![Shed plan|300](…)`.

An image from another website isn't loaded, so a page can't leak what you read to other sites.
It shows as a link marked 🖼 instead, unless the person running your Zonewiki allowed that site.
