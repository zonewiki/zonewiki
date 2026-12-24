# Writing

Zonewiki's editor is a plain Markdown editor with a live preview: you write text, Zonewiki saves it as you go and shows how it will look.
If you'd rather not see the Markdown, switch to the [visual editor](#the-visual-editor).
This page covers the editor first, then the Markdown Zonewiki understands.

## Opening the editor

- On a page, click **Edit** or press `e`.
- To change just one part of a long page, click the ✎ beside a section's heading (see [Editing one section](#editing-one-section)).
- Click a red link to start a new page.

The editor opens where you were reading: the paragraph at the top of your window stays there.
**Done** takes you back the same way, to the part you were editing.
While you edit, the page has a green frame and its toolbar a green tint; on a phone, a green line runs along the top of the screen.
On a big screen the column on the right lists the text's headings as you write them; click one to go there.
Where there is no column, or the preview is in its place, the list icon before **Done** opens it (on a phone: ⋯ → **On this page**).

The markdown editor shows your text on the left and a live **Preview** on the right, updated as you type.
`F2` hides or shows the preview.
The [visual editor](#the-visual-editor) shows the page as it reads instead, with no preview.

![The editor: the Markdown text with frontmatter, a table and a tip on the left, its preview on the right](../screenshots/editor.png)

## Saving

You don't need to save by hand.

- **Auto-save**: two seconds after you stop typing, Zonewiki writes your text to the page's file.
  A dot ● beside **Done** shows while there are changes not yet written.
- **Done** (or `Ctrl+S`) saves, records the page as a new version in its history and takes you back to the page.
  If it can't, a banner says **Not saved** and why; your text stays in the editor, and **Done** tries again.
- Leaving the editor any other way, by a link or the browser's Back button, saves what you typed too.
  If what you typed isn't saved yet, closing the tab or leaving asks first whether you want to leave.
- If an auto-save fails, because the network is gone or Zonewiki doesn't answer, the dot stays and a banner says **Not saved** and why.
  Zonewiki tries again every few seconds until it can, and the banner goes once your text is saved.
  If you were signed out meanwhile, the banner says so: log in again in another tab, and your text here is saved.
- If you close the tab before your text could be saved, your browser keeps a copy of it, and the next time you open that page's editor in the same browser it is saved then (or, where someone changed the same lines meanwhile, offered with the banner below). **Sign out** saves such copies first, then removes them from the browser.

Auto-save keeps your text safe; **Done** makes a version in the page's history.
An edit left open is saved as a version in your name after 10 minutes without typing (2 minutes when you only ticked checkboxes); you can go on typing, and a **Done** later makes another version.
Text that's auto-saved but not yet Done counts as an [uncommitted change](history.md#uncommitted-changes).
Until then the page says **Your edits, not saved yet** under its title, with **Continue editing** to go back to it and **Save as a version** to make the version without opening the editor; others who see the page read your name there, as in **alice's edits, not saved yet**. When someone else typed into the same page meanwhile, it names you both (**Your and bob's edits, not saved yet**), and the version names you both too.

There's no Cancel button.
To take back what you typed, undo with `Ctrl+Z`, or restore an earlier version from the page's [history](history.md).

The editor's **⋯** menu, beside **Done**, has **Rename…** and **Delete…**, which work as in the page's ⋯ menu (see [Pages](pages.md#renaming-a-page)).
Your text is saved first, so a renamed page keeps it and you go on editing it under its new name.

## The formatting bar

The row of buttons above the text, beside **Done** on a wide screen, helps you write Markdown; it doesn't hide it.
Each button works on the selected text or the line the cursor is on, and one `Ctrl+Z` undoes it.

| Button | What it does | Key |
|---|---|---|
| Bold, Italic | wraps the selection in `**` or `_` | `Ctrl+B`, `Ctrl+I` |
| Strikethrough | wraps the selection in `~~` | |
| Heading | turns the line into `##`, then `###`, then back to text | |
| Bulleted list, Numbered list, Checklist | makes the selected lines a list, or removes the list | |
| Quote | quotes the selected lines | |
| Inline code, Code block | marks text as code | |
| Table | inserts a small two-column table | |
| Math | inline `$…$`, or a `$$` block on a blank line | |
| Diagram | inserts a Mermaid diagram to start from | |
| Link | makes the selection a link, opening the page list | `Ctrl+K` |
| Link to a wiki page `[[]]` | a wikilink, opening the page list | |
| Link to a task | a reference to one task, opening the task list | |
| Task list | embeds a list of tasks (see [Task lists](#adding-a-task-list)) | |
| Make a task | turns the line or selection into tasks | |
| Attach | uploads a file or image from your device | |

On a narrow window the bar scrolls sideways: an arrow at its edge, ‹ or ›, shows there are more buttons that way, and tapping it scrolls the bar.

## Helpers as you type

### Completing links

| Type | You get |
|---|---|
| `[[` | a list of pages, narrowed as you type |
| `[text](` | the same list, inserting a `/page/…` link |
| `[[task:` | a list of open tasks, by title |

Use the arrow keys and `Enter` or `Tab` to pick one, `Esc` to close the list.

With several users, the list shows only pages that the page's readers can see, the space's own pages first.
On a private page or a space's page it also offers to start a new page:

- **New private page: …** or **New page for @dev: …** comes first, for a new page in the same place;
- **New shared page: …** comes next, for a new page in the shared wiki.

### Following links

Press `Enter` with the cursor in a `[[link]]` to follow it, after your text is saved.
Select some text and press `Enter` to make it a `[[link]]`.

### Emoji

Type `:` and two letters, such as `:smi`, to get a list of emoji; pick one and the emoji itself goes into the text.
A full name like `:tada:` turns into 🎉 when you type the closing colon.

### Lists and checkboxes

- Press `Enter` at the end of a list item and the next one starts with the same marker (the next number in a numbered list).
  `Enter` on an empty item ends the list.
- A checklist item is `- [ ] text`, ticked `- [x] text`.
  `Ctrl+Shift+X` ticks or unticks the item on the cursor's line.
- You can tick a checkbox in the preview, and on the page itself without opening the editor.
  Zonewiki notes when it was ticked as a small date chip, and offers **Undo**.
  When someone else ticked it, the chip says who too (**2026-12-18 · anna**); your own ticks show the date alone.

### Snippets

Type one of these words and press `Tab`:

| Type | Becomes |
|---|---|
| `/date` | today's date, like `2026-03-22` |
| `/time` | the time, like `14:05` |
| `/datetime` | both, like `2026-03-22 14:05` |

### Pasting a link

Paste a web address over selected text and the text becomes a link to it.
Paste one with nothing selected and Zonewiki asks for the link's text; leave it empty to keep the plain address.

### Adding a task list

**Task list** in the formatting bar opens **List settings**, where you choose which list to show and how (tab, grouping, filter).
**Insert** writes the matching `[[tasks: …]]` line.
With the cursor on such a line, the same button opens **Change the task list** to change it.
See [Tasks](tasks.md) for what a task list on a page can do.

### Making tasks from text

**Make a task** turns text into tasks and leaves references to them in its place, handy for action items in meeting notes.
One line opens the task dialog to check it first; several lines become one task each, sharing the tags and dates you set.
Each task's description links back to the page.
A task for someone else (`@bob`, or a name in **Assignee**) can't go in your Inbox, which only you see: choose a **List** they can see before **Save**.

## Editing one section

On a page, each `##` and `###` heading has a ✎.
Click it to open the editor with only that section, from its heading to the next one.
Saving puts it back in its place, even if someone changed other parts of the page meanwhile.

## Pasting and dropping files

Paste or drag a file or screenshot into the editor, or click **Attach**: Zonewiki uploads it and inserts a link ([Uploads and images](pages.md#uploads-and-images)).

## The editor on a phone

On a phone the editor fills the screen.
In markdown an eye at the top, before the check mark that is **Done**, switches between the text and its preview.
The formatting bar scrolls sideways, with buttons sized for fingers, and keeps the keyboard open; the arrow at its edge shows where more buttons are.

## Two people editing at once

Two people can have the same page open, and an AI assistant may write to it while you're editing.
When a save meets a change made since you opened the page, Zonewiki merges the two line by line.
If you changed different lines, both changes are kept, your text updates in place, and a note says "Merged Ben's changes".
In the visual editor, the paragraphs that came in are tinted for a few seconds, so you see where they landed; your cursor stays where you were typing, and `Ctrl+Z` takes back only what you typed, never their change (where their change went into something you just typed, that step can no longer be undone).
When everything you typed is saved, others' changes come into your editor by themselves, with the same note, within a few seconds of your moving the pointer, typing or scrolling, or of your coming back to the tab; so you go on writing in the page as it is now.
In the markdown editor the lines they changed light up for a few seconds, so you see where their change landed.
In the markdown editor, Undo (Ctrl+Z) takes back only what you typed: their change stays, however often you undo.
What you typed in a line they changed too stays as well: Undo skips it.
After **Merge by hand** or **Keep mine**, there is nothing to undo.

Above the text, beside who sees the page, a tinted note says who else has the page open in their editor: **Ben is also editing**, or **Ben is editing ‘Setup’** when Ben edits only that section.
It goes away within half a minute of Ben leaving his editor or no longer using it.
A small pill with Ben's name sits to the right of the line Ben's cursor is in (in the visual editor, of the paragraph, heading, list item, table row or code line it is in), and follows it within a few seconds of his moving it; on a phone it is a thin coloured bar at the line's left edge.
That line or block is also lightly tinted, so you see at a glance where Ben is.
On the page itself, while Ben's edits aren't saved as a version yet and he is still in the editor, the line under the title says **Ben is editing now**.

### When changes clash

If you both changed the same lines, a banner says "Ben changed the same lines while you were editing." and offers three choices:

| Button | What happens |
|---|---|
| **Reload theirs** | loads the page as it is now; your text is first saved into the page's history, so it isn't lost |
| **Keep mine** | saves your text over theirs; their version stays in the page's history |
| **Merge by hand** | puts both into the text, between `<<<<<<<`, `=======` and `>>>>>>>` lines, for you to sort out (whole pages only) |

The same banner comes up when someone else makes a page of the name you are writing before your first save.
While the banner shows, the text can't be changed: pick one of the buttons first.

After **Merge by hand**, Zonewiki saves only once the marker lines are gone, and asks before **Done** if any are left.

If you leave the editor while a clash is open, Zonewiki keeps your text for 30 days.
The next time you edit the page, the banner comes back with the same choices.

## The visual editor

The visual editor shows the page as it reads, with bold text, headings, lists and tables as you'll see them, instead of the Markdown behind them.
It writes Markdown all the same: what you don't touch stays exactly as it was written.

It has no preview, and no buttons for inline code, math, diagrams, wikilinks or task references (type `[[` or `[[task:`); **Style** offers headings 1 to 3 only.
For those, switch to **Markdown**.

### Switching editors

Open the **⋯** menu beside **Done** and pick **Edit visually** or **Edit as markdown**.

Your text comes along as it is, saved or not.
Once you're signed in, the editor remembers your choice: pages open in the editor you last switched to.

Until you switch, pages open in the wiki's default editor.
An admin sets it under **Admin › Wiki**, in **Editor**: **Pages open in** the markdown editor or the visual editor.
Your own choice wins over the default.

### The visual toolbar

| Button | What it does | Key |
|---|---|---|
| **Style** | makes the line text, a heading (1 to 3), a quote or code | |
| Bold, Italic, Strikethrough | formats the selection | `Ctrl+B`, `Ctrl+I` |
| Link | links the selection to a page or a web address | `Ctrl+K` |
| Bulleted list, Numbered list, Checklist | makes the line a list, or removes the list | |
| Table | inserts a table; inside one, **+ Row**, **+ Column**, **− Row**, **− Column** and **− Table** take its place | |
| Undo, Redo | | `Ctrl+Z`, `Ctrl+Shift+Z` |
| Attach, Make a task, Task list | as in the markdown editor's [formatting bar](#the-formatting-bar) | |

A button is greyed out where it would change more than you asked, such as a heading inside a table cell.
`Tab` in a list indents the item; press `Esc` and then `Tab` to leave the text for the next control.

The toolbar is the bar at the top of the page, with **Done** and **⋯** at its end, and stays at the top of the window while you scroll; the title is just below it, and you edit it right there.
Where the page is too narrow for all the buttons, or the caret is in a table, the lists, the table, undo and redo, Attach, Make a task and Task list are behind **⋯** (More formatting) at the toolbar's end.
On a phone the toolbar is at the top of the screen too and scrolls sideways, with an arrow at the edge where more buttons are; above it, at the end of the first line, a check mark is **Done**, with **⋯** beside it (and in markdown an eye for the preview).
Tapping a button keeps the keyboard open.

### Links and completion in the visual editor

- `Ctrl+K` or **Link** opens **Link**: type a page's name and pick it, or paste a web address, and give an optional **Label**.
- Click a link to a page, or press `Ctrl+K` in any link, to change it or take it away with **Remove link** (its words stay).
- To follow a link to a page, click it, press `Esc` to close **Link**, then press `Enter` with the link still selected; your text is saved first.
- As you type, `[[` offers pages, `[[task:` open tasks, `@` people to mention and `:` with two letters emoji.
  Unlike the markdown editor, `[text](` offers no pages, a full name like `:tada:` stays text, and `Enter` on selected text doesn't make it a link.

### Files and pasting in the visual editor

Paste, drop or **Attach** a file as in the markdown editor.
A placeholder stands in its place until the file is uploaded, then becomes the image or link.
**Done** and switching to Markdown wait until every file is in.

Pasted text keeps its formatting where Markdown can hold it:

- From Word, Google Docs or LibreOffice: headings, bold, italic, lists, links and tables come along; colours and fonts don't, and merged table cells are split again.
- Images in what you paste: a PNG, JPEG, GIF or WebP carried in the copied content itself is uploaded to the page, an image from this wiki stays an image, and an image from another website becomes a link to it.
  Any other image (an SVG, a file on the sender's disk) is left out.
  A message says how many became links or were left out.
- Plain text is read as Markdown, so `**bold**` comes out bold.
  `Ctrl+Shift+V` pastes it as plain text.
- Copying from one page's editor to another's (visual or markdown) keeps everything as it was written.
  A copy from a page as you read it loses what only the editor shows: wikilinks become plain links, and raw HTML, comments and math's source are lost.

### Checklists and tasks in the visual editor

Tick a checklist item's box and Zonewiki notes when and who, as a small date chip beside it, as it does everywhere.
**Make a task** works on the selected text, or on each line the selection touches; the task references become chips.

### The frontmatter form

A page's [frontmatter](pages.md#frontmatter) shows as a thin line above the title, saying what it holds, such as **▸ Properties: 2 tags, TL;DR**.
Click it (or press `Enter` on it) to open a small form; click **▾ Properties** to close it again.
With the line selected (the arrow up from the title), `Enter` or `Space` opens it too, and text you type goes below it, never over it.
It stays open or closed while you edit the page, and opens closed the next time.
A page without frontmatter has no form: add tags in Markdown.

- **Tags** as chips: type in **Add a tag** and press `Enter` or a comma to add one, click its **×** to remove it.
- **TL;DR**, a line that wraps as long as it is: your change is written when you press `Enter` or leave the field.
  It stays one line in the frontmatter: a line break you paste becomes a space.

When the frontmatter has more than tags and a TL;DR, its full text shows below the form; change the rest with **Edit as markdown**.

### What the visual editor keeps as written

Some things the visual editor can't edit in place.
It shows them as they are written and leaves them exactly so:

- **A box** for a block: raw HTML, an HTML comment, `$$` math, a footnote, a task list (`[[tasks: …]]`), a definition list.
- **A chip** in a line: inline HTML, `$…$` math, an image, a task reference, a footnote mark.
- **A callout** shows as on the page.
  It and the frontmatter have **Edit as markdown**, which opens their text: **Apply** (`Ctrl+Enter`) puts it back, **Cancel** (`Esc`) leaves it.

To change a task list, select its box and click **Task list**.
To change any other box or chip, switch to Markdown.
You can still delete one, and copy it to another page.
Text you type with a box selected goes on a new line above it, never over it.

### When a page opens in Markdown

Some pages open in the markdown editor even when you chose the visual one, with a note above the text saying why:

- the page has text the visual editor can't show safely;
- it is a chat page;
- the visual editor didn't load.

**Merge by hand**, when two people's changes clash, also switches to Markdown.
None of these changes your choice: the next page opens in the visual editor again.

The full rules: [Choosing the editor](../spec/editor.md#choosing-the-editor).

## Zonewiki's Markdown

Zonewiki reads Markdown as GitHub does (GitHub Flavored Markdown), plus a few additions of its own.

### The usual syntax

| Write | You get |
|---|---|
| `# Title` | the page's title (the first one only) |
| `## Section`, `### Subsection` | headings; these get ✎, folding and a place in the contents |
| `**bold**`, `_italic_`, `~~struck~~` | **bold**, _italic_, ~~struck~~ |
| `` `code` `` | inline code |
| ` ``` ` lines around text | a code block, highlighted by language (` ```python `) |
| `- item`, `1. item` | lists |
| `- [ ] to do`, `- [x] done` | checkboxes you can tick on the page |
| `> quoted` | a quote |
| `[text](https://example.com)` | a link |
| `![description](image.png)` | an image |
| `\| a \| b \|` lines with `\|---\|---\|` | a table (`:-:` centres a column, `--:` sets it to the right) |
| `---` on its own line | a horizontal rule |
| `text[^1]` and `[^1]: note` | a footnote |

### Wikilinks and tasks

| Write | You get |
|---|---|
| `[[Page name]]`, `[[Page name\|label]]`, `[[Page#Section]]` | a link to a page or section (see [Pages](pages.md#wikilinks)) |
| `[[/main/Page name]]` | on a private page or a space's page, a link to a page of the shared wiki (see [Pages](pages.md#links-between-private-and-shared-pages)) |
| `[[task:1a2b3c4d]]` | one task, shown as a live chip you can tick |
| `[[tasks: list=groceries]]` on its own line | a whole task list in the page |

You don't type task ids: the editor's task completion and **Make a task** write them.
[Tasks](tasks.md) has all the options of a task list.

### Mentioning someone

Write `@` and a user's name, such as `@anna`, to tell that person about the page.
Type `@` and the editor lists who can be named on this page; pick one with `Enter` or a click.
On the page the name shows as a small chip; your own name is highlighted, so you spot where you are named.

When you choose **Done**, Anna sees your line under **Updates** (the bell in the sidebar), with a mail if Anna asked for one ([Notifications](teams.md#notifications)).
The link leads to the place where the name is.

- A person is told once: editing the page again doesn't tell them again.
- Only people who can read the page are told: a name on your private page tells nobody.
- You can mention a viewer too.
- Importing notes tells nobody.

### Telling someone about a page

To let people know of a page without writing their names into it, open the page's **⋯** menu and choose **Tell…**.
Type names under **People**, or a group of yours under **Groups**, add a line if you like, and click **Tell**.
They see it on their **Updates** page, with your line, and get a mail if they asked for mentions ([Notifications](teams.md#notifications)).

- Only people who can read the page are offered; a group tells each of its members who can.
  **Tell…** doesn't share the page (that is **Move to space…**: [Moving a page to more or fewer readers](teams.md#moving-a-page-to-more-or-fewer-readers)).
- Nothing is written into the page.
- On a task, **Tell…** in its **⋯** menu starts a comment with `@`, so you pick who to tell.

### Callouts

A quote that starts with a marker becomes a coloured box:

```markdown
> [!TIP]
> The dough is ready when it has grown by half.
```

The markers are `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` and `[!CAUTION]`.
A title of your own after the marker isn't supported; the quote then stays a plain quote.

### Image sizes

`![Shed plan|300](plan.png)` shows the image 300 pixels wide ([Uploads and images](pages.md#uploads-and-images)).

An uploaded HTML file is shown the same way, `![Sales|1920](_assets/report.html)`, on a line of its own ([HTML files](pages.md#html-files)).

### Math

| Write | You get |
|---|---|
| `$E = mc^2$` | inline math |
| `$$` on a line, the formula, `$$` on a line | a formula on its own line |
| a ` ```math ` code block | the same |

Math is written in TeX and drawn by KaTeX.
Prices stay text: `$5 and $10` isn't math, because math can't end with `$` followed by a digit.
For a literal dollar sign before a letter, write `\$`.

### Diagrams

A ` ```mermaid ` code block becomes a diagram:

````markdown
```mermaid
flowchart LR
  Idea --> Note --> Page
```
````

Mermaid draws flowcharts, sequence diagrams, timelines and more.
Click a diagram on a page to see it large and zoom in, as with [an image](pages.md#uploads-and-images).
If a diagram has a mistake, Zonewiki shows its text with Mermaid's error under it.

### Sortable tables

On a page, click a table's column header to sort its rows: ascending, then descending, then back to the order in the file.
Columns of numbers sort as numbers.
Sorting is only for viewing and doesn't change the file.

### Links that make themselves

A web address (`https://…` or `www.…`) or an email address in the text becomes a link on its own.
Links to other websites open in a new tab; links within Zonewiki stay in the same tab.

### Raw HTML

You can write HTML in a page, with limits for safety: scripts and forms show as text, and nothing is loaded from other websites unless the person running your Zonewiki allowed that site.
The full rules: [Raw HTML](../spec/rendering.md#raw-html).
