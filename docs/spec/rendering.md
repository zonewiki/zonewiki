# Rendering

Part of Zonewiki's spec (see `AGENTS.md` for the index).

How a page looks and what its markdown can say, first: the page view (its header, menu, copy links, folding, printing), Zonewiki's markdown (raw HTML, autolinks, callouts, images), wikilinks, task references, frontmatter, math and diagrams, sortable tables, and a page's version history.
How it is built comes after: how a page is rendered on the server (goldmark and Zonewiki's rules, heading ids, templates) and the browser's code (Client code).

## The page view

`/page/<slug>` shows a page rendered from its markdown file (the route: `viewPage`, How a page is rendered, below).

### The page shell

The HTML shell includes: the notice line across the top when the settings file has one (The notice in `docs/spec/users.md`), status badges, the sidebar with the modules, breadcrumb, page header (the title; Edit and the ⋯ page menu, from 641px in the top row), content area, backlinks, the action bar, and the search/shortcut/new-note modals.
There is no nav bar (see Modules in `docs/spec/navigation.md`).

The shared shell renders the product brand as `Zonewiki` (page titles, the switcher's accessible name), with a small green inline SVG logo, the open frame (`site-logo` in `templates/partials/icons.html`) on the breadcrumb's Wiki link.

### Page header

Every rendered page displays a `<header class="page-header">` above the article content containing:

- An `<h1>` with the page title (see The title, below)
- **On this page**, where the right column doesn't show (On this page, as a menu, in `docs/spec/routes.md`)
- An Edit button linking to `/edit/<slug>`
- A **⋯ page menu** with the rarer actions (The page menu, below)

**Where the buttons are**: in a window from 641px in the top row, level with the breadcrumb, ending on the sheet's right edge; the title has the sheet's whole width.
On a phone they are at the title's top right, and the title keeps its end free of them (`--head-actions-w`).
They are in the markup once, first in `.page-top`, before the file row and the header, so Tab goes from the uncommitted count and the breadcrumb to them, then into the page; `style.css` (Page header) places them.
The top row (`.top-bar`) keeps their room free, each button's width and the gap before it, by `:has()` for the buttons that are there, so neither the path, the uncommitted count nor the Sharing chip comes under them; one more button adds its own width.
They scroll away with the row. Over a wider sheet (`.sheet-wide`) the row starts where it does on every view and ends on the sheet's edge.
A page opened from Uncommitted Changes has **Commit** and **← Uncommitted** in the header, beside the title, on a phone in a line under it where they don't fit; the Tasks page has its ⋯ there too.
So have the other views with buttons beside their heading (Uncommitted Changes and a page's change in it, a version, a folder), and a word longer than the row breaks.

No rule under it: space sets the title apart, 10px to the row of tags and tldr (both 14px; 6px under a title of two lines or more), 26px from there to the text.

### The page menu

The ⋯ button (`.page-menu-btn`) opens the menu `#page-menu` (`page_menu` in `templates/partials/page.html`, its data from `pageMenu`; opening, keys and actions in `js/pagemenu.js`):

| Entry | Shown | Does |
|---|---|---|
| **On this page** | on a phone, on a page with a list of its headings | the list as a sheet (On this page, as a menu, in `docs/spec/routes.md`) |
| **Present** | only on a page with headings | presentation mode (`#present-btn`, `p`) |
| **History** | git only | the page's history (Version history) |
| **Print…** | always | the browser's print dialog (see Print and PDF) |
| **Discuss…** | in a team (The team's doors in `docs/spec/navigation.md`), on a page others read, for who may make tasks; not in sharing mode | a new task that links to the page (Discussing a page in `docs/spec/tasks.md`) |
| **Tell…** | on a page someone else reads; not in sharing mode | the `#page-tell-dialog`: tell them you want them to see it (Telling someone about a page in `docs/spec/navigation.md`) |
| **Move to wiki…**, **Append to page…** | notes only | see Notes in `docs/spec/navigation.md` |
| **Rename…** | not for `index` | a dialog, `#page-rename-dialog` (see Rename in `docs/spec/editor.md`) |
| **Delete…** | not for `index` | the `#page-delete-dialog` confirmation, also Ctrl+Delete |

One hidden menu element, positioned under the ⋯ button: a popover with ↑/↓, Esc (focus back to the ⋯), a bottom sheet at ≤640px, styled like the task app's ⋯ menu (`.task-menu` rules list `.page-menu` too).
It sits outside `.page-grid`, since the middle column is a size container and would anchor `position: fixed`.
Shortcut hints (`.menu-key`) hide on touch screens.

### The title

The title is the first `# Heading` in the file, or the slug as a fallback:
`mdtext.PageTitle()` returns the first `# ` heading in the file, skipping a leading frontmatter block and fenced code (so a `# comment` in a code example is never the title), else a title derived from the slug.

The `# H1` line is **stripped from the markdown** before rendering so the title is not duplicated in the body.
Use a simple approach: if the first non-empty line of the file matches `^#\s+`, remove it before rendering (`mdtext.StripH1`).
`mdtext.StripH1()` skips over a leading frontmatter block before looking for the first non-empty line, so the H1 immediately after frontmatter is still correctly stripped (not duplicated below the page header).

### Copy link

On a page view a link icon (`.heading-link`, added by `js/page.js`) sits by the title and by every heading with an anchor (`#`, `##`, `###` in the article; not a task list embed's), hidden until the heading is hovered (or the icon focused).
It sits after the heading's text.
A click copies the page's URL (title) or the section's URL with its `#anchor` (heading, which also puts the anchor in the address bar), confirmed by a "Link copied" toast and a ✓ in the icon's place for a moment.
The icon is sized in `em`, so it scales with the heading (at least 14px), and centred on the heading's first line.
On a phone the title's icon takes no room, so it never wraps to an empty line of its own; after a full line it reaches behind Edit, which gets the tap.
Presentation mode hides it.
After it, by a `##` or `###` of a page that has Discuss… in its menu, a speech bubble (`.heading-discuss`, `js/discuss.js`) raises a point on that section (Discussing a page in `docs/spec/tasks.md`); it looks and hides as the link icon does.

### Folding sections

On a page view every `##` and `###` of the article with something under it (not a task list embed's, not one in a quote or list) has a chevron (`.section-fold`, a button inside the heading, `aria-expanded`; `js/fold.js`).

- A click folds the section: everything after its `.section-header` up to the next heading of the same or a higher level (a `##` up to the next `##` or `#`, so a folded `##` hides its `###`s too; a `###` up to the next heading).
- Alt+click folds or unfolds every section (to the clicked one's new state); **z** folds every section, or unfolds them all when all are folded.
- A `###` folded inside a `##` stays folded when the `##` opens again.

A folded section's heading turns its chevron to › and has a wavy line under it, where an open one has none (under the `##`'s header, under the `###` itself, which is then at least 8rem wide),
with **folded** in its middle (`.section-folded-label`, a button; on touch screens a larger one): a click on it unfolds the section.
Search highlights skip that word.
View only: the file is never changed and nothing is remembered, so every page opens unfolded.
The chevron hangs in the margin left of the heading from 800px wide (the copy-link icon stays after the text), shown when the heading is hovered and while folded; on narrower screens it sits after the heading's text, before the copy-link icon, always shown, larger on touch screens.

#### What unfolds a section

- Folded content is `hidden="until-found"` (marked `data-fold-hidden`; CSS drops its margins, padding and borders, which `until-found` would keep), so the browser's find in page still finds it and unfolds it (`beforematch`); browsers without `until-found` hide it outright.
- What points into a folded section unfolds it (`revealElement`: the sections holding the element, and the section a heading starts):
  a click on an anchor link to this page (the side TOC, a link in the text; not a heading's copy-link icon, so copying a folded section's link leaves it folded),
  a `hashchange`,
  a search highlight that **n**/**N** step to.
- **]**/**[** skip headings inside a folded section;
  the side TOC doesn't mark one.
- Printing (`beforeprint`) shows every section and restores the folds after; presentation mode's slides show folded content and no chevrons.

### Print and PDF

A page is printed, or saved as a PDF, by the browser: **Print…** in the page's ⋯ menu opens the browser's print dialog, where a printer prints it and "Save as PDF" (the destination, in Chrome, Edge, Firefox and Safari alike) makes the file; Ctrl+P does the same.
Zonewiki makes no PDF itself: no renderer on the server, and the file looks as the page does.

- **What is on the paper** (`@media print` at the end of `style.css`): the page alone, its title, tags, "Changed …" (with its day and time, which a screen shows on hover), the tldr (shown, not behind its switch) and the text, at the paper's width (`@page` margins 18mm and 16mm).
  Not Zonewiki around it: the breadcrumb, the top row and the phone's bar, the side columns, Edit and ⋯, the section ✎ and task chips, what links to the page, a link's preview card, the build string; a task list embed shows its tasks without its tabs, toolbar and menus.
  The sheet's border and padding go (the paper is the sheet).
  The text is 16px (12pt), as on a phone; headings keep their sizes, and a callout says its kind in a word (Callouts, below).
- **Always light**: the dark variables and dark rules (`dark.css`) are linked for screens only, and code is highlighted with the light theme (its stylesheet's `media` always covers print; Light and dark, below), so a dark screen prints dark ink on white, whether the device or the reader chose dark.
- **Page breaks**: none right after a heading; code blocks, quotes, callouts, images, diagrams and table rows are kept whole where they fit; code wraps instead of being cut off where the screen would scroll.
- **Folded sections** print unfolded (`beforeprint`, see Folding sections).
- **Print…** (`printPage` in `js/pagemenu.js`) does two things Ctrl+P can't:
  the tab's title is the page's title while the dialog is open, so the file is named "Garden plan.pdf", not "Garden plan — Zonewiki.pdf";
  and on a dark screen the Mermaid diagrams are drawn again in the light colours first (`diagramsForPaper` in `js/figures.js`), and in the dark ones after (`afterprint`).
  The browser's own Ctrl+P on a dark screen prints them as they are, since drawing takes longer than `beforeprint` waits.

### Table of Contents

A page's contents are listed by the side column on big screens ("On this page", see Side columns in `docs/spec/routes.md`), built from its headings.
The `[[toc]]` directive, a box of the same links inside the text, was removed in 2026-10 as unused next to it; a `[[toc]]` left in a page is an ordinary wikilink now (to a page named toc).
The TOC ignores `##` lines inside fences.

## Markdown in Zonewiki

Pages are markdown as goldmark reads it (GFM), with Zonewiki's additions: the sections below, and wikilinks, task references, frontmatter, math and diagrams in their own sections.

### Raw HTML

Raw HTML in a page is rendered as written (goldmark's `WithUnsafe`), but no script in it runs: the Content-Security-Policy allows only Zonewiki's own script files (Scripts in pages don't run, `docs/spec/security.md`);
nor does a form, an iframe's `srcdoc` or a link's `ping` (No form in a page posts to Zonewiki either, there), and an `<iframe>` shows an upload but no view of Zonewiki's (Framing, there).
Form controls, `<meta>`, `<base>`, `<link>` and `<script>` in it show as text (`defuseHTML`: a form in a page could post to Zonewiki as the viewer; a `<script type="application/json">` would be data Zonewiki's own scripts read).
Its ids and names get `user-content-` in front (`<a name="note">` is `user-content-note`, as on GitHub), so none stands in for one of Zonewiki's elements;
a link to it works as written (`[see](#note)`: `hashTarget` in `js/util.js` finds it, and `js/page.js` scrolls there),
and what names an element follows it there, so it finds the page's own and not one of Zonewiki's (but by a CSS escape or `-moz-element()`, which only draw; A page's ids and names are its own, there): a label's `for` (`<label for="note">` is for `user-content-note`),
an SVG's `url(#g)` in an attribute or a style (`fill`, `stroke`, `clip-path`, `mask`, `filter`, `marker-*`),
and the `href` or `xlink:href` of an SVG element that uses another (`<use href="#dot">`, `<textPath>`, `<mpath>`, `<feImage>`, a gradient's or pattern's template, an animation's target; `svgRefTagRE`), a `#` written as `&#35;` too;
a page's own `<style>` selects such an element as `#user-content-…`.

### Autolinks and external links

- **Bare URLs become links** (goldmark's linkify, with `urlRE`, which needs no dot in the host, so `http://localhost:5080/…` and `http://nas:5080` are links): `https://…`, `www.…` and email addresses, with trailing punctuation left outside the link.
  Code spans, fenced code and existing links are untouched.
  It covers text the editor's paste prompt never saw: files edited on disk, an unnamed paste, a URL inside pasted text.
- **External links open in a new tab**: a link to another site (http/https, not the host the request came in on) gets `target="_blank" rel="noopener noreferrer"` (`zoneTransformer.external`, on the parsed document, so autolinks too);
  `js/taskutil.js` does the same for links in task titles (`extAttrs`).
  Zonewiki's own links, `mailto:` and a full URL to Zonewiki itself stay in the tab.

### Callouts

**Callouts** (GitHub/Obsidian syntax, `alertTransformer`): a blockquote starting with `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` or `[!CAUTION]` renders as `<div class="markdown-alert markdown-alert-<kind>">` with a title line.
It shows as a box tinted in its kind's colour with the kind's icon before its text.
The title ("Warning") is hidden from the eye and read out by a screen reader; on paper and in forced colours, where grounds don't show, it is in sight and the box has a frame.
Styled in `style.css`: GitHub's kinds in Zonewiki's palette (slate, the accent green, plum, ochre, brick), a `--alert` variable per kind, set from the `--callout-…` colours at the top, which have the dark variants, and an `--alert-icon`, a drawn icon used as a mask.
Custom titles (`> [!TIP] My title`) are not supported; that stays a plain quote.

### Image sizing

- `![alt|300](url)` sets the display width to 300px: `zoneTransformer` takes `|300` off the alt text and gives the image `style="max-width:100%;width:300px"`.
  Works for any integer pixel width.
  In a table cell the `|` is written `\|` (a cell's pipe: `| ![alt\|300](url) |`), and is read the same.
  `max-width:100%` ensures the image never overflows on narrow screens.
- An image on another host isn't loaded: `![alt](https://elsewhere.example/x.png)` is a link to it (`a.external-image`, the image sign before its alt text, or the address without one), unless the `external-content` setting names the host (A page loads nothing from other hosts in `docs/spec/security.md`).

### An HTML file on a page

`![Sales by month|1920](_assets/report.html)`, an image whose target is an uploaded `.html` or `.htm` file, shows the file in a frame, sealed off from Zonewiki and without its scripts, which run in its view (`htmlFile` in `go/internal/render/htmlfile.go`; what it may do: HTML files in `docs/spec/security.md`).

- **Where**: alone in its paragraph, and on the page's own view alone (`RenderOpts.Frames`, `Env.FileView`).
  Anywhere else it is a link to the file, by the label: beside other text, in a table's cell or a list whose entries have no empty line between them, in the editor's preview, the search's, an old version, a task's description or comment.
- **The frame**: `figure.html-file`, with a border, the label under it (the file's name without one), and **Open** and **Download**.
- **Its height** is 30rem, and can be dragged at the frame's lower corner; that isn't kept.
  The file can't be measured from outside, and Zonewiki listens to no message from it.
- **Its width**: the column's, or with `|1920` the file is laid out 1920 pixels wide and scaled down to the column, in a frame of 16 to 9 (`js/htmlfile.js`).
- **Open** leads to the view of the file by itself, its scripts running, `/view/<the file's address>`: a bar with the way to Zonewiki, the file's name and **Download**, and the frame in all the rest of the window.
  It is an address to keep, for a second screen or a wall.
  It doesn't load again by itself when the file is replaced, and asks for a sign-in as every page.
- **In print** the label alone stands there.
- The visual editor keeps it as an image's chip.
- One file, all in it: a script, a style, a picture or data in a file of its own isn't loaded.
  What a script draws is missing on the page; the file's `<noscript>` shows there.
  What the file says isn't searched.

### Mentions

`@name` of a user who is told by it is in a link's colour: `<span class="mention">@name</span>`, and for the reader's own name `class="mention mention-me"`, bold on a ground.
The text stays `@name`: the look is only how it is shown, nothing is written into the page.

| | |
|---|---|
| On a page | marked for a user who reads the page and can be told (Mentions on pages in `docs/spec/navigation.md`); the editor's preview shows the same |
| In a task's description and comments | marked for a user a task can be given to (Mentions in `docs/spec/tasks.md`) |
| Any other `@word` | the text it was: no such user, one who doesn't see the page, a name in code, the `@` of a mail address |
| Who isn't signed in | none is marked |
| In a heading, in a link's text | marked too; the heading's id and its label in the side column are of the text as written |

How: `@name` is an inline of its own (`mentionParser` in `go/internal/render/mentions.go`, triggered by `@` after a space, a bracket or a line's start, as `mentionRE` reads a mention), whose node holds the text as its child, so every reading of a heading's or a link's text reads the name as written.
The renderer puts the `<span>` around it where `Env.Mention` says so (`MentionChips` in `go/internal/news/mentions.go`), and nothing where it doesn't: without it a render is what it was.
Tests: `test_a_name_that_tells_is_a_chip` in `tests/test_page_mentions.py`.

### Syntax highlighting

`highlight.js` (vendored, see Pins and vendored libraries in `docs/spec/security.md`) auto-highlights fenced code blocks client-side after load; math and Mermaid diagrams render client-side too (Math and diagrams).

### Relative links to uploads

- **A relative link to an upload of the page's own space renders to its `/uploads/` address**: `![](_assets/a.png)` on a page at the space's top, `[deck](../_assets/My%20Deck.pdf)` one folder down, an image or a link alike, becomes `/uploads/<space>/<file>` (`main`, `dev`, `~alice`, `~alice/journal`: Uploads in `docs/spec/routes.md`), its query and `#fragment` kept; a page's Files list it in that form.
  The link is resolved from the file of the page whose text it is (`render.Env.Uploads`, made by `uploadLinks` in `go/internal/web/render.go` from `RenderOpts.Rel`; `pagefiles.ResolveUpload`), and the address is built from that page's place (`pagefiles.UploadAddressURL`), never from the link, so a resolved link names no other space's file.
  A `..` above the space's folder, a private space's `_assets/` from its user's personal space (`../../journal/_assets/a.png` from `~/alice/home/notes/x.md`), another space's folder spelled out, `_tasks/…` or `.zone/…` resolve to nothing; the wiki's guide's links name the main space's uploads, where its files are kept.
- **Where it is resolved**: the page view and its editor's Files, the search's preview (`/api/page-preview`), the editor's preview (`/api/preview?page=`, a page the asker sees), a version in the history (the rel the page had at that version: a page renamed or moved since within places of the same readers shows that version's own place's file, and a version read at an old name, a deleted page's too, that name's), and the frontmatter's sources.
  Text that is no page's resolves nothing: a task's description and comments (they go with the task onto every page that shows its list) and the import report.
- **A link that doesn't resolve stays as written**, and the browser reads it against the page's own address (`/page/<slug>`), which may land on an older address of an upload, another space's too: "names no other space" holds only for resolved links. Nothing is shown by it that an absolute link couldn't show, as every address of an upload is judged per reader by the routes (Uploads in `docs/spec/routes.md`).
- **Copied into another space's page, the same relative link names that space's file of the same name**, if there is one; the file isn't copied with the text.
- **Who writes them**: an upload for a page is answered with the link relative from the page's file where the file is kept with the page (`pagefiles.PageUploadURL`, from `UploadHref`): `POST /api/upload`'s `url`, which the editors insert as it is, and `upload_file`'s markdown (Files in `docs/spec/mcp.md`). A page not yet made is one too: the editor of a missing page has its name fixed by its address. A task's file, and one for no page, get the address; a page whose place keeps the file elsewhere (a name `UploadHref` can't write a link from) too.
  A relative link written with spaces in the file's name (`[deck](../_assets/My Deck.pdf)`) is made a link as an address written so is (`EncodeUploadLinks`, `SpacedUploadRE`), and a move writes it whole.
  Links already written as addresses stay as written and keep working.

### Task descriptions and comments

**Task descriptions and comments** render with the same markdown (`renderNotes`, `POST /api/render-notes`): wikilinks, `[[task:…]]` chips, task-date chips, without what only a page has (frontmatter, `[[tasks:]]`, ✎ per section, heading ids, relative links to uploads, which stay as written: Relative links to uploads).
A `<style>` in them shows as text (inline `style=` stays): a task's text goes with it onto every page that shows its list (A task's text has no `<style>` in `docs/spec/security.md`).
See Description in `docs/spec/tasks.md`.

### Since the Go server (2026-10)

Zonewiki rendered with markdown-it until the server moved to Go; goldmark renders differently where no Zonewiki feature depends on it, and nothing a page relies on changed (checkboxes, callouts, heading ids, ✎ and ☑ chips, image widths, external links, task-date chips render as before).
What reads differently:

- Footnote markers read `1`, not `[1]`; ids are `fn:1`, not `fn1`.
  Inline footnotes `^[…]` are plain text.
- `~one~` is struck through, as in GFM (before: only `~~two~~`).
- Tight and loose lists and definition lists follow goldmark's rules.
- Typography as before (curly quotes, `--` and `---` as dashes, `...` an ellipsis), but `(c)`, `(r)` and `(tm)` stay as written (before: ©, ®, ™).
- `[x](file:///…)` is a link (before: text).
  `javascript:`, `vbscript:` and non-image `data:` links are still text, an autolink to one (`<javascript:…>`) too.
- A bare `mailto:…` or `xmpp:…` isn't made a link (an address alone, `me@x.org`, is).

## Wikilinks

Wikilinks use the `[[Page Name]]` syntax:

| Write | Links to |
|---|---|
| `[[Page Name]]` | `<a href="/page/page-name" class="wikilink">Page Name</a>` (slug = lowercase, spaces → hyphens) |
| `[[journal/my-page]]` | a nested page |
| `[[Page Name\|Label]]` | the page, a link labelled `Label` |
| `[[Page#Section]]` | a heading on that page, labelled "Page › Section" |
| `[[Page#Section\|Label]]` | a heading on that page, with a label |
| `[[#Section]]` | a heading on the same page |

### Links to a section

`[[Page#Section]]` links to `/page/page#section`,
the id as the heading renders,
`mdtext.SectionAnchor`: the heading's text without markdown and links,
its code and math kept as written (`mdtext.PlainHeading`),
so ``## Run `snake_case` now`` is `#run-snake_case-now` to both;
a section with code in a link is read before the code is masked.
The section is ignored for backlinks and kept on rename.

### Labels

A label follows a `|`: `[[Page Name|Label]]`, `[[Page#Section|Label]]`.
It renders as a link's text does (`**bold**`, code and math in it render; HTML in it is text); a heading's id has the label's text, as `[[Page#Section]]` makes it.

### Missing pages

If the target page does not exist, the link is rendered with the CSS class `wikilink-missing` so it can be styled differently (e.g. red or dashed underline).
Clicking a missing wikilink redirects to `/edit/<slug>` so the page can be created immediately.
(On a private page a link to a new page that would be shared is marked and warns in the editor: see Private pages in `docs/spec/users.md`.)

#### Did you mean

A link is a path from the top of its page's space (from the wiki's top where it begins with `/`, `[[/dev/idea]]`) and never resolves by a page's name alone, so `[[foo]]` is missing though `journal/foo` is there.
The editor helps to fix it instead:
a missing link on a page carries that page (`?on=<slug>`, `wikilinker` in `go/internal/web/render.go`, kept by the redirect to `/edit/<slug>?on=<slug>`),
and when you may change that page and it links to the missing one, the editor of the new page lists the pages whose last part is the missing one's (`SameNamePages` in `go/internal/pages/pages.go`: only pages you see, and sharing mode shows; at most five, by path):
**Did you mean `journal/foo`?** with a **Link to journal/foo** button for each, and **Write a new page** (just dismisses it, not remembered).
**Link to …** (`POST /relink` with `slug`, `on` and `target`; `RelinkOp` in `go/internal/pages/pageopsedit.go`) points every link to the missing page on that page at the one chosen, in one commit "Link to journal/foo on <page>", and opens it.
A link keeps its words (`[[Foo]]` becomes `[[journal/foo|Foo]]`; a label stays), code is left alone, so is an embed whose words make the missing name (`[[task:abcd1234]]`, `[[tasks: list=foo]]`: `Kinds.IsEmbed`, it names no page; `[[task:foo]]`, not one, is a link and follows), and nothing is made under the missing name.
Where the commit fails the target isn't opened: the answer is 500, saved but not committed, as other page writes say it (`landingSaid`).
It is refused (nothing written) when the target isn't a page of that name you see, the missing page is there after all, or the page has no such link.
The missing page `[[old/foo]]` is offered `new/foo` alike, since only the last part counts.
`check_links` names such a page first among its guesses (`docs/spec/mcp.md`).

### Wikilinks in code

Code is exempt: wikilinks in code (and math, and raw HTML) are the parser's, so they stay as written.
`renderMd()` masks fenced code blocks and inline code spans (`mdtext.MaskCode`, private-use-character tokens) before running the `[[tasks:]]` and `[[task:…]]` pre-processors and restores them (`mdtext.UnmaskCode`) before markdown, so directives inside code render literally.
The pre-processors are the web's views of the kinds of embed in the wiki's registry (`embedView` in `go/internal/web/embedviews.go`, one per kind of `embeds.Kinds`, their patterns the kinds'): each masks its embeds in the kinds' order (`[[tasks:]]`, then `[[task:…]]`) and injects their HTML after markdown, the last kind's first; `renderNotes` runs only the views of kinds read in notes (`Inline`: `[[task:…]]`), and a kind with no view stops the server (`viewsOf`).
A page's own text that looks like such a token (`\ue000N\ue001`, or `\ue002N\ue003` for task references) is masked too and comes back as written, so it can't fail a render or swap in another code span, nor be written into a page by a rename's link rewrite.

### How wikilinks are parsed

- Wikilinks are an inline of goldmark's (`wikilinkParser`, before its links, an inline like a link; one line, no bracket inside), written by the renderer as links through `Env.Wikilink` (`wikilinker` in `go/internal/web/render.go`), so code spans, math and raw HTML (an attribute's `[[…]]`) keep theirs as text.
- A table splits its rows at `|` before inlines are parsed: `render.EscapeWikilinkPipes` writes the `|` of a wikilink on a table's lines as `\|` (GFM's pipe in a cell) before the parse, and the parser reads it back; elsewhere it stays as written.
- An HTML block is raw to goldmark: its wikilinks are linked in its text between the tags (`wikilinksInHTML`), not in its attributes.
- `mdtext.SplitWikilink` parses all forms (server), `wikilinkHref` in `js/mdtext.js` the same for the editor's Enter-on-a-wikilink (task descriptions render on the server, `renderNotes`).
- `/api/preview` renders them the same way, so the live editor preview shows wikilinks as the page does.
- `GET /api/pages` returns a JSON list of all existing slugs — used by the editor to hint which wikilinks are valid.

## A link's preview card

Point at a link to a page or a task in a page's text, or reach it with Tab, and a small card beside it says what it leads to; Escape closes it.

| | A page | A task |
|---|---|---|
| Above the title | where it is: its space and folders | "Task, open" (done, won't do) and its list |
| Title | the page's; "Page › Section" for a link to a section | the task's |
| Text | its tldr, else its first paragraph; a section's first paragraph | the first paragraph of its notes |
| Below | "Changed 3 days ago" | its dates in words ("Overdue since Oct 5", "Starts today", "Done Oct 5") and how many comments |

What isn't known is left out.

### Which links have a card

Links to a page or a task of this wiki in a page view's own text (`article.page-content[data-task-keys]`), a `[[task:…]]` chip's title among them.
Not a link to the page itself or to a heading on it, a missing page's, another site's, nor those of a task list or a heading's linked tasks.
Not in the editor's preview, old versions, the help, slides or folder views, not on paper, and not in sharing mode (`docs/spec/navigation.md`).
Touch has none: a tap opens the link.

### When the card opens and closes

It opens once the pointer has rested on the link for 350 ms, or at once when Tab moves the focus to the link; focus given back by a dialog or the window opens none, and nothing opens while a mouse button is held.
It stands under the link, or above where there is more room, never over the line of the link pointed at: in a low window its text gets fewer lines.
It stays while the pointer is on the link or the card, or the link has the focus the card was opened by; it goes 200 ms after the pointer left both.
It goes at once on Escape (and stays away until the link was left), a click or any button pressed on the link, a key that types (a shortcut; not one with Ctrl or Cmd while words of the card are selected, so they can be copied), a resize, the tab hidden, and when the link is replaced, removed or folded away.
A scroll closes one the pointer opened; one opened by the keyboard goes along with its link, until that leaves the window.
The card has nothing to click, and the link's own `title` is off while it shows.
It is a `role="tooltip"` that the link names in `aria-describedby`, set once the answer is there, so after the link got the focus.

### What the card asks and shows

`js/linkcard.js` asks the server at each opening (`/api/page-preview/<slug>?card=1`, `&section=` for a section; `/api/tasks/<id>/card`) and keeps nothing, so a page made private meanwhile shows none.
Only a good answer makes a card: a 200 with JSON that wasn't redirected (`askJson` in `js/util.js`), still wanted when it comes.
For anything else (a page that isn't there or isn't the reader's, an error, signed out) nothing is shown and nothing is said, nor that something was asked.
The answer is put in as text, never as HTML; only the sign of a page's space is drawn (`placeLabel`, from the answer's `sign`).

## Task references

`[[task:<id>]]` in a page shows one task inline as a live chip.
`<id>` is the first 8 characters of the task's id (`ShortIDLen`, like a short git hash) or the whole id, case ignored (`TaskRefRE`).
Nobody types ids: in the editor, `[[task:` (or the formatting bar's task button) opens a completion over open tasks (title words or id prefix, newest first, with list and deadline; `taskAcMatches` in `js/completion.js`, tasks from `/api/tasks`, refetched after a minute) that inserts the reference.

### What a chip shows

The chip, without a frame around it: a checkbox,
the title (links flattened, escaped) linking to the task in the tasks (`TaskHref`, list and archive year included),
and badges, each a line icon with its name for a screen reader (`iconSign`): "Due", the deadline's clock (in `--due` and bold today, its date then the word "Today", as in a task's row), "Overdue", the clock filled (in `--overdue`, bold),
"Start", a calendar, when today ("Today" too) or later (muted, as every other badge),
"Repeats",
"Comes back when ticked off" for a keep task (with "Last done", a check mark, and its date),
the list's name;
done tasks struck through with a check mark and the date (each date a `<time class="local-date">` in US English, which the browser rewrites in the `locale` setting; with `date-format = iso` `YYYY-MM-DD` from the server, see Dates in `docs/spec/tasks.md`), won't-do with a cross and "won't do" and a disabled checkbox.
Unknown id: a red dashed `task <id>?` (`.task-ref-missing`).
Pointing at the title shows the task's card (A link's preview card).
A reference alone in a list item makes that `<li class="task-ref-item">`, a checklist row, its title in the text's colour rather than a link's.

A completed recurring task stands for its series: the reference follows `spawned_from` to the current occurrence, so ticking it and reloading shows the next one.
That link is Zonewiki's own: an imported task has no `spawned_from`, but in an admin's import (Who made a change in `docs/spec/users.md`), so nobody makes a reference to a closed task stand for a task of theirs.

### Ticking a chip

**Ticking** the chip's checkbox (`js/page.js`, page view and editor preview) PUTs `{ completed }` to `/api/tasks/<id>`,
so repeating and keep tasks behave as in the tasks,
then re-renders the chip from `/api/preview` of `[[task:<full id>]]` (one renderer: a repeating task shows its next occurrence, a keep task its ✓).
Undo toast: `completed: !done` with what the tick changed (`undoOfClosing`; no trace), or for a keep task that alone (An undo takes back its own change only in `docs/spec/tasks.md`).

### Make task

**Make task** (formatting bar, `makeTasks` in `js/editor.js`): turns text in the editor into tasks and replaces it with their references, e.g. action items in meeting notes.
A selection within one line becomes one task and an inline reference.
Otherwise each non-empty line the selection touches (or the cursor's line) becomes a task, keeping its list marker and dropping a checklist's `[ ]` (`- [ ] Call Bob` → `- [[task:…]]`); blank lines, headings and lines that are already a reference stay.
Each task's description says `From [[/<space>/<page>]]`, a link that names the page's space, as the task may be in another (`linkFromAnywhere` in `js/mdtext.js`).
The undo toast (both ways) deletes the tasks (`batch-delete`) and puts the text back.

#### One item

**One item opens the task app's edit modal** to review it first: the editor page carries a hidden task app (`buildTasksEmbed(…, headless)`: `data-headless`, `display:none`; `tasks.js` then ignores the task app's keyboard shortcuts and the "moved to another list" notice),
and `openTasksEdit(null, { title, description, start_date: null, names, onCreated })` (exported by `tasks.js`) opens it with the text as title (its quick-add preview shows the shorthand) and no start date.
Save (Enter) creates the task and `onCreated` puts the reference in; Cancel/Esc changes nothing.
`names` is the header that names whom the editor was opened for, sent with the create (Whom a save is for in `docs/spec/editor.md`).
The same modal serves `c t` in the editor (a task in the Inbox).

#### Several lines

**Several lines** open the same modal in batch mode (`openTasksEdit(null, { titles, … })`, `startTitle` in `js/taskquick.js`): the titles are listed instead of the title field (each with its shorthand preview),
focus starts in Tags,
and the fields (notes, tags, dates, repeat, keep) apply to every task.
A line's own shorthand adds to them: its tags join the shared ones, its dates win over the shared ones.
Save creates them one by one (`createTask`) and `onCreated` gets them all; the dialog closes only when every one was made. If one fails, it stays with the reason and its fields, as for one item, and nothing is replaced yet. Those made before it stay too, with the files added in the dialog: each title keeps its id (`createOf` in `js/taskedit.js`), so the next Save makes none twice, writes what was typed since to those there are, and makes the others.
Given up instead (Cancel, Esc), the ones made, and one whose answer was lost, are deleted (`giveUp`); closed while they are being made, those made before one that fails are too. A tab closed after a failure leaves them.
If the text changed meanwhile, the created ones are deleted again and nothing is replaced.
A delete that fails is said: "Not deleted, so maybe still in your tasks: “one”, “two”".
Should the task app be missing, the editor creates them right away with `TasksCore.parseQuickAdd`.

### References in search, Linked tasks and MCP

- **Linked tasks** leaves out tasks the page shows inline (`PageTaskRefs`).
- **Search** indexes a reference as its task's title (the `task` kind's `Words`, through the registry: `pageWords`, in `SearchText` and `SemanticText`); a page with references is re-indexed when the task files change, its sections with it (the page doc caches keep the task files' stamps, `TasksMtimes`; What is indexed in `docs/spec/search.md`).
  Embeddings are cached by page mtime, so they catch up with a renamed task when the page changes.
- **MCP `read_page`** keeps the raw markdown and appends what each reference stands for (title, status, dates, link; `mcpTaskRefs`).

### How references are rendered and resolved

- **Rendering** (the `task` kind's view, `taskView`: `maskTaskRefs`/`injectTaskRefs`, chip from `taskRefHTML`): masked with private-use tokens (`\ue002N\ue003`) after code masking, so code keeps them literal and markdown never touches the chip, then replaced after markdown.
- **Resolving** (`ResolveTaskRefs`): open tasks win over closed ones with the same prefix; archives count.
  The tasks are looked up among the search's records (`taskRecords`: a task without its description, comments and history, which is what a chip shows; Indexing in `docs/spec/search.md`), so a page with a reference doesn't read and copy every closed task of the wiki's years;
  an assistant's `update_task` finds its task the same way and reads that one whole (`FindTasks`).

## Frontmatter

A page may start with a leading `---`-fenced block declaring these keys:

| Key | Holds |
|---|---|
| `tags:` | the page's tags, a list |
| `tldr:` | a short summary, quotes optional |
| `sources:` | where the page's facts come from, a list |

Any other key is parsed and ignored.
Dates aren't fields: the page's history has them ("Changed …" above the title, and its revisions).

### A tldr over several lines

`tldr:` may run over several lines,
as YAML writes them: `tldr: >` (folded: the lines join with spaces, a blank line is a line break),
`tldr: |` (literal: the lines as written, their common indent removed),
either with a chomping sign or indent (`>-`, `|2`, ignored),
or a plain value going on in indented lines below it (folded).
Everything indented after `tldr:` is the tldr's, `- item` and `key: value` lines too.
`.page-tldr` has `white-space: pre-line`, so the line breaks show.

### Lists of tags and sources

`tags:` and `sources:` are lists: comma-separated (`a, b`), bracketed (`[a, b]`), or a YAML block list, one `- item` line each under the key (quotes optional).
A value's quotes are read as YAML reads them: one pair around it goes, and in `'…'` a doubled `'` is one (a backslash in `"…"` stays a backslash); where they are no such pair, every quote at its ends goes (`frontmatterUnquote`, mirrored by `unquote` in `js/visual/frontform.js`).
A comma inside `[…]` or `(…)` doesn't split a value, so `[Doc, v2](url)` and `[[page|A, B]]` stay whole; a lone `[[page]]` is a wikilink, not a bracketed list.
`mdtext.AddFrontmatterTags` (Append to page) rewrites a block list of tags as one `tags: a, b, c` line, a tag with a quote at an end in `'…'`.

Tags render as clickable pills linking to `/search?q=%23<tag>` (the `#tag` filter: exactly the pages and tasks with that tag, not every page using the word;
a tag containing a space can't be written as `#tag` and keeps a plain word search), styled via the same `.task-tag` class Tasks uses.

### Sources

**Sources** render at the article's end (`renderSourcesHTML`, `<section class="page-sources">`, a "Sources" list under an `<h2 id="sources">`, `sources-1` … when the page has a heading of that name; styled small),
in the page view,
the live preview and revisions alike,
each one inline markdown: a bare URL,
`[label](url)` or `[[page]]` is a link.
Being in the file, a `[[page]]` source is a link like any other: it counts for backlinks, and a rename rewrites it.
Being an `<h2>`, it is in the side TOC (counting towards its minimum of headings) and gets the heading's copy-link icon and `]`/`[` like any section; in presentation mode it stays on the last slide (a slide starts at a heading directly in the article).

### Editing frontmatter

The **editor textarea always holds the raw, unparsed file** — including the frontmatter block verbatim — so editing it is just editing text like any other part of the file; there is no separate metadata-edit form.
The live preview pane shows the parsed tldr/tags block (both, at the top of the article) as you type, via the same `renderMd()` path — it has no separate meta row to place them in.

### The meta row

**`pageViewOf` is the exception**: it parses frontmatter itself and renders the tags pills and a tldr toggle in the `page-meta-wrapper` row below the H1 instead (`meta_row`, `metaRowOf`), left-aligned: what the page's author wrote of it.
It renders with `RenderOpts{HideTags: true, HideTldr: true}` so nothing frontmatter-related is duplicated in the article body.
A page without tags and tldr has no such row, and its text starts under the title.

`.page-meta-wrapper` is a normal-flow block after `.page-top`, the box of the file row and the header (not nested inside it, not absolutely positioned),
so the meta row can grow (e.g. an expanded tldr) and push the article below it down instead of overlapping it.
It uses a small negative top margin (`margin: -1.25rem 0 1.625rem`) to sit close under the header despite being a separate block, taking back the header's own.

### Changed, at the top right

At the right end of the file row (below), above the title and small, the view says "Changed 3 days ago" (`.page-changed`, the `page_changed` template, whose data `fileRow` makes),
followed,
when the file is uncommitted,
by "— uncommitted" and a link-styled **Commit** (the `commit_form` template, inline, `.commit-link`) on the same line rather than a separate button row,
or, for a draft whose writer is noted, whose edits it is (`draft_note`; Edits not saved yet in `docs/spec/routes.md`);
after it, while the reader watches the page, an eye and "Watching" (`.page-watched`, `watchMarkOf`), which unwatches it at a click as the menu's Unwatch does, or for a page watched with its folder "Watched with projects/", leading to the watched list where the folder is unwatched (Watching a page or a folder in `docs/spec/navigation.md`); alone where there is no "Changed …", and not on paper.
It is one group: where the row has no room for it beside who sees the page, it goes under that, still at the right, and wraps there.
The editor says "Changed …" in the same place, without what follows it.

#### Last changed

The line says only how long ago: "Changed 3 days ago", in Zonewiki's own words, in a `<time>` whose `title` holds the day and time (`2026-11-24 14:05`, the server's time zone), shown on hover and, on paper, after the words.
What git says of the page for that line (`lastChanged` in `go/internal/web/views.go`: changes not committed, so the file's time, or the last commit's time) is kept per page while neither the page's file nor the repository changed (`changeStamp`: the page's stamp from the store, `PageStore().Stat`: on Linux its change time, size and inode, so a hand edit that sets the time back counts too; and the history's stamp, `History.Stamp`, from `.git/logs/HEAD` and `.git/index`, which Zonewiki's commits write and so do a commit, pull or checkout in a terminal; a hand edit moves only the file's part),
so a view of a page seen before starts no git process;
a repository without a reflog, or whose index can't be looked at, is asked at every view;
a page the store can't look at (a link in its file's place) shows no line and no **Commit**, and nothing is kept for it.

### The file row

Who sees the page, where it isn't everyone's, is above the title (`.page-file-row`, the `file_row` template, the frame's `FileRowHTML`), small and out of the text's way (`.page-seen`: The mark and the Spaces line in `docs/spec/spaces.md`); at its right end is "Changed …" (above), alone on a page everyone sees; a page everyone sees whose change isn't known has no such row.
Between them, for whoever has an account and is in the page's space, it says which open share links show the page to strangers ("Shared by link until 30 January, by anna", "The folder main/plans/ is shared by link until …", "Shared by 2 links until …" by the latest end), or that it can't be told (`sharesOf` in `go/internal/web/viewpage.go`, `ShareSaidTo` in `go/internal/pages/openshare.go`); the editor's row too, a page's not made yet as well.
On a wide screen the row is at the sheet's very top edge, out in its corner: past the sheet's padding (negative margins from `--sheet-pad-top` and `--sheet-pad-x`, as far as the round corners leave room) and, where the sheet is wider than the text, past the text's width.
A phone has no sheet: the row is the page's first line.
In the editor the row is always there, close under the editor's bar (`docs/spec/editor.md`): who sees the page, who else is editing, and "Changed …".
A section's editor and a new page's have it without "Changed …", and a page from the uncommitted list has who sees it alone (`seenRow`).
`tests/e2e/test_layout.py` holds the row in the corners above the title: who sees the page at the left, Changed at the right.

### The tldr toggle

The view-page tldr toggle is **not** a `<details>` — it's a visually-hidden checkbox (`.tldr-toggle`) emitted *before* `.page-meta-wrapper`, a `<label for="tldr-toggle">` *inside* the row, and the `<p class="page-tldr">` *after* the row.
Keeping those three as siblings is what makes `.tldr-toggle:checked ~ .page-tldr { display: block }` work, so expanding reveals the text on its own full-width line below while the label stays put on the tags line.
A `<details>` can't do this: its content is nested inside it, so making the text full-width drags the summary down with it.
Its caret is the icons' line caret, to the right when closed and down when open.
Collapsed by default, CSS-only (no JS), and the revealed text is 16px rather than the row's 14px.
The open text sets only its top and bottom margins: from 1024px it is centred like the row (`margin-inline: auto`), and a `margin` shorthand, being the more specific rule, would put it at the column's left edge instead.

### How frontmatter is parsed and rendered

- `mdtext.ParseFrontmatter()` extracts it (`Frontmatter`: tags, tldr, sources) and returns the remaining content with the block removed.
- `renderTagsPillsHTML()` renders a tag list as the pills (Lists of tags and sources, above);
  `renderFrontmatterHTML()` wraps that plus an italic tldr paragraph into a `<details class="page-frontmatter"><summary>tldr</summary>...</details>` block — collapsed by default, click to expand — and can leave out either half.
- `renderMd(rq, text, RenderOpts{…})` calls these internally, so most call sites (`/api/preview` live preview, revision view) get both tldr and tags rendered at the top of the article for free — those use the `<details>` form, since they have no meta row to place a toggle in.
  The page view is the exception (The meta row, above).

## Math and diagrams

Both render in the browser from vendored copies (`public/vendor/katex/`, `public/vendor/mermaid/`; see Pins and vendored libraries in `docs/spec/security.md`), nothing from other hosts.
`js/figures.js` (`renderFigures`) loads a library the first time a page has something for it,
so a page without math or diagrams loads neither (Mermaid is 5.5 MB, 1.5 MB as it is sent: `/public/vendor/` scripts and styles go gzipped to a browser that takes it, gzipped once and kept in memory;
`servePublic`; how long the browser keeps them: How the browser keeps its code in `docs/spec/deployment.md`).
It runs on the page view (the article and the side TOC), the editor's preview, presentation slides, the search dialog's preview, and task descriptions and comments (in the live list after each draw, from its caches, so a library that failed to load is tried again then).
Without the library (an error, offline before the first load) the source shows as written.

### Math

**Math** (KaTeX): `$…$` inline, `$$…$$` for display, and a ` ```math ` fence (display).
Bad TeX shows as written in KaTeX's error colour, its message as the title.
Task descriptions and comments are rendered as pages are (`renderNotes`), display math included; only a frontmatter source, one line's inline content, has inline math only.

#### Where math starts and ends

- Pandoc's rules, so prices stay text: the opening `$` has no space after it, the closing `$` none before it and no digit after it (`$5 and $10`, `$5–$10` are text), and inline math stays on one line (`mdtext.InlineMath`).
  A `$` followed by a letter does open math, so `$HOME/$USER` in running text is math: write it in backticks, or `\$`.
  `\$` is a literal dollar, also inside math.
- A line of only `$$` (up to three spaces before it) opens a display block that runs to the next line ending in `$$` (or to the end of the page, as an unclosed fence does); `$$tex$$` alone on its line is one too; a line that only starts with `$$` (`$$100 bills`) is text (`mdtext.MathFence`).
- In a table cell, `\|` is the cell's pipe as it is in code (`$\|x\|$` is |x|; KaTeX's double bar is `\Vert` there).

#### How math is kept and rendered

The server (`go/internal/render/math.go`, a goldmark extension) keeps the TeX as written,
so `_`,
`*`,
`--` and quotes inside it are never emphasis or typography,
and writes it escaped into `<span class="math math-inline">`,
`<span class="math math-display">` (`$$…$$` in running text) or `<div class="math math-display">` (a `$$` block or a ` ```math ` fence);
`renderFigures` renders those (the TeX stays in `data-tex`).
KaTeX's stylesheet loads before the math renders, so it takes its height once.

The source-side text functions agree with the parser:

- `mdtext.FencedLines` counts a `$$` block as a fence (and,
  like the parser,
  no ``` line with another backtick after it: ```` ```x``` y ```` is inline code; `opensCodeFence` in `js/mdtext.js`),
  so a `- [ ]` line in one is no checkbox (`js/mdtext.js` `taskCheckboxOffsets` and the editor's preview highlight do the same, `mdtext.MathFence`).
- `mdtext.MaskCode` masks inline math with a `[[` in it, so wikilinks, task references and `[[tasks:]]` in math stay TeX (math without one isn't masked, so math in a link's text stays in the link).
- `mdtext.PlainHeading` keeps a heading's math as its TeX (and its code as written), so `## Area $x_1$` is `#area-x_1` to the heading and to `[[Page#Area $x_1$]]` alike.

### Diagrams

**Diagrams** (Mermaid): a ` ```mermaid ` fence becomes `<div class="mermaid-diagram">` with the SVG (`securityLevel: 'strict'`: no scripts or click handlers from a diagram's text), in the sheet's own colours, light or dark (`diagramColours` in `js/figures.js` reads them from the stylesheet's variables, so those it reads stay plain `#hex`; for paper from an element with `.on-paper`, which has the light ones on a dark screen too).
Light or dark is the page's (`<html data-theme>`, Light and dark), else the system's: when that turns light or dark while the page is open, what is drawn is drawn again (`redrawDiagrams`, as for paper).
A label's HTML (`<b>`, `<br>`) stays, but not what makes or submits a form, a refresh or a frame, nor ids and names: Mermaid cleans labels with DOMPurify's defaults, which keep form controls, so `js/figures.js` gives it its own list (`dompurifyConfig`, which a diagram's `%%{init}%%` can't change: `secure`) and takes those out of the drawn SVG before it goes into the page (`defuseDiagram`; No form in a page posts to Zonewiki in `docs/spec/security.md`).
A diagram that doesn't parse keeps its source, with a `.mermaid-error` line under it (`Diagram: <Mermaid's message>`).
The SVGs are kept per source and scheme (the last 50), so the editor's preview, redrawn as you type, doesn't flash the source.

### Figures and the rest of the page

- **What you were sent to stays in view**: a figure rendering above a page's `#section` or its current search highlight (or the search preview's target) makes the text there taller; `renderFigures` scrolls by as much, when the target was in view, so it stays where it was (`keepInPlace`).
- highlight.js leaves Mermaid fences alone (`HIGHLIGHT_CODE`), and search highlights skip `.math` and `.mermaid-diagram`.

### Enlarging an image or a diagram

A click on an image or a diagram, or **Enter** (or Space) on it once Tab has reached it, opens it over the whole window, fitted to it: an image no larger than it is, a diagram up to twice.

| To | Do |
|---|---|
| zoom | **+** / **−** (the buttons or the keys), the mouse wheel (at the pointer), a pinch |
| move it | drag it, or the arrow keys |
| fit it again | **Fit**, or **0** |
| close it | **×**, **Esc**, a click beside the figure, a link in a diagram to a section |

It zooms out no further than fitted; resizing the window or turning the phone fits what was fitted again.
Closing gives the focus back to the figure.

- **Where**: a page's text (an old version's and the manual's too), and a task's description and comments, on its card and in its dialog: wherever `renderFigures` runs, and `WHERE` in `js/enlarge.js` says yes.
  Not in the editor's preview, the search dialog's, or the task dialog's preview of its description.
  On a slide an image opens, a diagram doesn't.
- **What stays as it is**: an image in a link, a button or a `<summary>`, a link in a diagram, and an icon (under 100px, shown no smaller than it is).
- **How it shows** (`js/enlarge.js`): one `<dialog id="img-lightbox">`, made when first used.
  An image is loaded into it by its address; a diagram's drawn SVG is copied as nodes (`cloneNode`, never through text or `innerHTML`), so the page stays untouched while it shows.
  The copy has the original's ids, which name the same things in both (arrowheads, Mermaid's styles).
  A figure is sized, not scaled, so an SVG stays sharp.
  A diagram stands on the sheet's colour, for which its theme is drawn, an image on the darkened page.
  Print leaves the dialog out, and keys in it reach neither the page's shortcuts nor the presentation's.

## Sortable tables

Clicking a column header of a table in a page's article sorts its rows: ascending, descending, then back to the file's order (`sortTableBy` in `js/page.js`; Enter/Space on a focused header too).
View only: the file is never changed and nothing is remembered.
A column whose non-empty cells are all numbers (`tableCellNumber`: `-2`, `9.5`, `1,200`, `50 %`, `€3`) sorts numerically, any other column with a numeric-aware, case-insensitive collator (`item 9` before `item 10`, ISO dates in order).
Empty cells go last in both directions.
The state is the header's `aria-sort`, which the CSS turns into ▲/▼ (↕ on hover), before a right-aligned header's text and after any other's, so the text keeps its alignment.
A column's alignment (`:-:`, `--:`) shows in the view, the preview, the visual editor and in print, the header with its cells.
Only `article.page-content` tables with a header, one body, at least two rows and no merged cells (raw-HTML `colspan`/`rowspan`) are made sortable; the editor preview is not.
Clicks are delegated, so presentation slides (cloned from the article) sort too.

## Version history

Every save of a page is a git commit, so each page has a history of versions, any of which can be viewed, compared and restored, and the whole wiki's changes are listed in Changes, where a change can be undone.

**The exception is a file git ignores**: one that a `.gitignore` (or `.git/info/exclude`) of its space's repository names and git doesn't track.
Zonewiki shows, finds and changes such a page as any other, but no commit takes it, so none of its text is in a version: what is overwritten or deleted is gone, and no remote has it.
Tracked wins over ignored, as in git: a file git tracks already is committed as any other, also in a folder a rule names (`commitCandidates` in `go/internal/gitstore/commit.go`, for every write).
Once its deletion or its move elsewhere is committed, git no longer tracks it: a page made or moved to such a place is a new one there, and ignored.
Of an ignored file Zonewiki says so instead of promising a version (`Shared.GitIgnored`, git status' own answer; where git can't say, that, never that versions are kept):

| Where | What is said |
|-------|--------------|
| The page, beside "Changed …", to who could commit it | that git ignores it and Zonewiki keeps no new versions of it; the page view asks git nothing more for it (`Shared.PageChange`), and the answer is kept as long as the page's file and its repository's history stay as they are, so a `.gitignore` edited since shows with the next change of either |
| Its History | the same line, above the versions from before, if any |
| An assistant's write | a note that no version is kept (Every write is a version, in `docs/spec/mcp.md`) |
| An assistant's undo (`undo_changes`) that takes a task file away | that git doesn't track it, so undoing the undo doesn't bring it back; read off the undo's landing, ignored or not: a file taken away that its commit doesn't name (`lostOf` in `go/internal/content/undo.go`), as git tells nothing of one that is gone |
| An undo that would write over it | refused with that, as committing it first is no way out |
| Any other write over a text its writer may not have seen (Keep mine, Reload theirs, a save or an assistant's overwrite with no hash, a restore), and an upload over a file | refused, nothing written, as one of the two texts would be in no version (`restoresOver`, below) |
| `POST /api/commit-file` | 400, that git ignores the file, to who could commit it; to another reader "File is not uncommitted", as of any file |
| `zonewiki export` | that the file isn't in the export and committing won't change that (Text that is not committed, in `docs/spec/deployment.md`) |

The browser's Delete page asks with that in place of "It can be restored from history", and so does Restore this version of what the page holds now; where git can't say, they say that.
Of the wiki's guide, an admin outside the main space, who doesn't see its history, is told by the Delete page and by `delete_page` that only who is in the main space can restore it.
`history` (MCP) of such a page says why it has no versions, or no new ones; to who reads the page but not its history (the wiki's guide, outside the main space) it says that there is none, as of a page that isn't there.
The editor's row says nothing: the page it is opened from does.

**A save git passes over without a word is told as one not committed** (`passedOver` in `go/internal/gitstore/commit.go`): of a tracked file git was told not to look at (`git update-index --assume-unchanged`), unless it is as committed, and of a file in a git repository of its own inside the space's folder that git doesn't track.
`git add` takes nothing of either and ends well, so where it staged nothing of a file that is there, git is asked about that file; an ordinary save asks nothing more.
The text is on disk, the answer is that of any commit that fails (below), and the log names the file and, for a mark, the command that takes it off.
One marked `--skip-worktree` git add refuses itself, with the same answer.
Of a change of several files, one of them marked, none is committed: the others are in the Uncommitted list, and each can be committed there.
**A marked file is never taken away**: a delete, a rename or a move of it, with either mark, is refused before anything is written (`removalsTracked` in `go/internal/gitstore/land.go`; between spaces, or of a folder that holds one, before the first space gets anything: `markedRefused` in `go/internal/store/sequencechecks.go`), as no commit would say that it is gone and what was saved since the mark is in no version, so Deleted Pages couldn't bring it back.
A change between spaces that would write one in the space it goes to (a page whose links it re-points or that a note is appended to, a task file) is refused so too, by the same check: written and not committed, it would stop the change halfway, what moves in both places.
A marked page in the space it leaves, whose links it re-points, is written after the move, and the answer says that the links aren't committed yet.
**A write over a text its writer may not have seen never goes over a file git takes nothing of** (`restoresOver` in `go/internal/gitstore/land.go`, for a landing that `Restores`; `TestAWriteOverAnUnseenTextNeverLosesIt`): one there that is marked, whatever it holds, or that git holds nothing of (ignored and not tracked, or in a git repository of its own).
Refused the same way, nothing written, and so where git can't say, as that text may be in no version; what git does take of a page or an upload is committed first.
A task file an undo writes is refused only where it is marked: its new text is made from the one there, under the task files' lock (`storage.Write`'s `Seen`), so one git holds nothing of is written (`TestAnUndoOfAnUploadOrATaskGitIgnoresSaysSo`).
Such writes are an undo, a restore, Keep mine, Reload theirs (it writes the editor's text over theirs, and puts theirs back only once that is committed), a save that doesn't rest on the text (Another user's draft, in `docs/spec/editor.md`), an assistant's overwrite without `base_hash`, and an upload over a file (How a page write is made).
An ordinary save goes on, as whoever saves has seen the text they replace, and so do an assistant's edit and append, which keep it.
Each refusal says that nothing was changed and names the file to who sees it, else that there is one they can't see (`IgnoredSaid` in `go/internal/access`); a restore's adds that the old version's text can be copied from History into the editor; the browser's doors answer it themselves (409), as a dialog couldn't tell it from the names typed.
`POST /api/commit-file` answers with why the commit fails.
Zonewiki takes no mark off, and git status, so the Uncommitted list too, doesn't show a marked file.

### Setup and commits

- Git is installed in the container image.
  Each space's folder is a git repository, an ordinary one with a working tree, the space's files, made in one way only (`MakeSpaceRepo`: at a new wiki's start, with a new space or user, `--init`), without git's template (no sample hooks): an empty `.gitignore` where there is none, and all files there as the first commit. Where whether there is one can't be told, no repository is made, and the next start or change of the settings tries again.
  On startup, `GitSetup()` sets up the ones it finds and makes none: a space without its repository is closed (A repository per space in `docs/spec/deployment.md`).
  The router (`go/internal/router`) keeps a wiki in several stores (a store per space, `main`, `dev`, `~/alice/home`, each its folder and its own repository, set up by `GitSetup` each, `Store.Repositories`): a page's history, versions, restore and undo are its store's, Changes lists every store's, each Undo naming its store (version form D, below), and a change whose files lie in two stores is refused whole (Landings refused across stores in `docs/spec/testing.md`).
  A store per space read from the wiki's folders (format 4) makes a store the settings list together with its space (`MakeStores`), never on a write: its repository with one commit by Zonewiki, as the format makes it ("Start this space's history", its key in a trailer), in a folder in `.zone/tmp`, then listed in `.zone/repos` and renamed into place, its parent synced, and only then a store;
  a folder already at the place is judged as the start judges it, never renamed over, and a write to a store that isn't there is refused, nothing made, whether the settings list it (not made yet, or closed) or not.
  The pages' router reads the list of stores in each call, so it stays open when a store is made, moved or ended: a call goes on over the stores it began with, and a listing, a sum or a log that runs to its end is an error (`router.ErrGone`) where a store it asked has left the list meanwhile, back again or not. A read of one page or file has no such check (it answers from the store's folder as it is), nor has a walk its caller ends.
- `Config.Caps.History` (the store's `storage.Caps`, set once when the config is read; the git store's: git on the `PATH`) — all git paths are no-ops when git is absent (graceful degradation).
  What a store can do beyond its pages is its `storage.Caps` (`History`; `Transfer`, the repository commands; `Upkeep`, work at a start and in the background);
  its optional pieces, grep (`storage.Grepper`), upkeep (`storage.Upkeep`) and a space deleted for good (`storage.SpaceEraser`), are asked of it by `storage.GrepperOf`, `UpkeepOf` and `SpaceEraserOf`, never by a type assertion above the store (`TestOptionalStorePiecesAreAskedInStorage`);
  the git store's upkeep is its git side's (`Store.Side`; another store's are its own).
- Which store keeps the wiki is the opener package store keeps (`store.UseStore` sets it, unexported, as store exports no variable): nil, the git store (Zonewiki's own build); the build with the tag `sqlitestore` sets it to the SQLite store when `ZONE_STORE=sqlite` (`go/sqlitestore.go`, the only reader of `ZONE_STORE`, through `store.UseStore`; The SQLite store in `docs/spec/deployment.md`), with its `Caps` (`History` alone).
  `OpenPages` opens it on `<data>/wiki.db` (`diskless`, whose `Land` does after each version what the git store's hooks do: `landed`); `LandWrites` hands a landing to whichever store is open (a `storage.Lander`).
  A store other than git's lands no files written on disk (a landing's `Paths`, or an `Also` name that is a file or folder in the wiki's folder or can't be looked for: refused, "not written"; an `Also` name not on disk is its own draft, taken into the version), hands no page a file (`PagePath` answers `storage.ErrNoFile`, so `SafePath` gives none; the routes' gate by a page's name, `PageNamed`, takes that as no refusal of the name), notes the format in `.zone-format` without a commit (`NoteFormat`), and starts no git pack;
  its landings tell the hook `Committed` as the git store's do (who a page names anew is told), with the version it gave them.
  Whose name a commit of a text not yet in a version carries is the store's `Writer(rel)` (`Writers()` for all of them): the git store's drafts in memory (`gitstore.DraftMap`, noted by its `Land`; no `git status`), the SQLite store's entry row, which keeps a draft's writer until a version takes it in (its `Unversioned`; a restart forgets none, so `NoteDraft` is the git store's alone).
  Where the writer can't be read, the write that would commit the text first (another's draft, `KeepPending`, a commit of a file, the commit of the drafts before the exit) is refused or fails, never committed as nobody's or the next writer's.
  At a start, `OtherStoreError` comes right after the store's `Check` (`StartFolderError`, with `UnfinishedImport` and `NewWikiError`): a git build refuses a folder holding `wiki.db`, `wiki.db-wal` or `wiki.db-shm` (it would serve an empty wiki and commit the database), the SQLite build one holding `.git` or anything but `.zone`, an older wiki's `.zone-format`, the database's files and an empty `_assets` (it would serve an empty wiki beside the pages); a folder it can't read is refused too. `NewWikiError` doesn't count the database's files as a new wiki's.
  The server and the commands start on it; pages are read and written there by their names, and a page's file on disk (`PagePath`) is refused.
  Its landings are made under `CommitMu`, as the git store's, so versions and their hooks come in one order; the test's stop at `StepCommit` comes before its transaction (nothing written), at `StepTell` after; a visitor's version is authored `anonymous`, as on git (`people.VisitorAuthor`).
  The checks of a name's past ask its history as they ask git's (`HistoryHas`: the git store's `Log` answers no version where there is no repository and none was set up, `gitstore.Options.NoRepository`); the store's own reads of who made versions and which folders hold pages at a start or a naming (`usersInHistory`, `oldFolder`, `lostUsers`) ask it, never the disk or `.git` (`openedStore`: the store `OpenPages` opened, or one opened for those reads alone), and so does the store's history (`history`).
- The start goes through the store's `Upkeep` where its `Caps.Upkeep` says it has one (a store that says so and has none stops the start): `Check` first of all, before anything is written in the folder (the git store's `WikiFolderError`); `AtStart` at `MakeReady`'s beginning, before the wiki's naming (`GitSetup`, the uploads' attributes; its error stops the start); `Soon` at its end (`PackAtStart`); `Busy` keeps the idle exit from a pack (`PackingNow`). A pack's lost index is mended by `StartKind` (`mendPackIndex`), under the folder's lock, not by `Check`. A store without upkeep has none of them, nor content's sweep of cut-off writes' temp files (`SweepAtStart`).
  What the start asks git of every repository (`WikiFolderError`, `GitSetup`'s tending, what is uncommitted for `CommitSaved` and `CommitLeftTaskFiles`) it asks of eight at once (`store.SideBySide`); it commits in one after another. The error that stops the start is the first repository's in their order, and the log names those found in that order; what the tending did (a lock removed or left, an index built anew, a setting that failed) is logged as each ends, naming its repository. A restart in the same boot runs three gits for each user before it serves: whether git takes the repository, its committer, its task files not committed (`TestARestartRunsThreeGitsPerUser`).
- Every write operation (Done/save, create, rename, delete, restore, upload) calls `Land()` (a rename or move through `MovePage()`, with the pages and task files whose links changed) to stage and commit the change: only those paths (`git commit -- paths`),
  so what else is staged (a `git add` by hand) stays out of Zonewiki's commit.
- **Auto-save (`/api/save`) is the exception** — it writes the file to disk but does not create a git commit.
- Assets are tracked like pages — a `git push` of a space's repository takes them along.
- A commit that meets another git at work in the same space (a person's `git commit` holds `.git/index.lock` for a moment) is tried again every 100 ms, for up to 1 second per lock (`commitWaiting` in `go/internal/gitstore/lockwait.go`).
  The whole commit is made again, so where the person's commit took the file in, there is nothing left to commit and the save is done.
  So it is where that commit came between the save's `git add` and its `git commit`, which then finds nothing to commit: where git refuses the commit (exit 1), what is left to commit is asked once more (`commitRels` in `go/internal/gitstore/commit.go`): where nothing is, the files still as the save left them, the save is done, and where fewer files are, as the person's commit took in some (a move's old name taken away, which git then no longer knows), those are committed.
  So it is too where that commit came before the save's `git add`.
  Each time the person's git may not have synced its commit, so the space's next write syncs it before it writes over the text (`syncNext`, `KeptUnsynced`); a save that changed nothing is taken for one, as nothing tells the two apart, but not one of files git ignores.
  The same holds for a draft committed before a write over it (a landing's `Keep`).
  Zonewiki remembers this only while it runs: after a stop in between, the next write doesn't sync, and a power cut soon after it can lose the text.
  A draft committed with no write to follow (an idle draft's commit, **Done**, Commit) that a person's commit took in before the `git add` isn't synced so: it can't be told from a **Done** that changed nothing, which costs no sync. Its text is then in the person's commit alone, as after any commit made by hand while Zonewiki does nothing, and a power cut soon after a later write over it can lose it.
  No fewer files left (a hook refused) or a look that fails is the error it was.
  At each try, the first too, each file still has to lie as the save left it (`stillLies`): where a person's git put an old text back meanwhile (`git reset --hard`, `git stash`), or someone edited the file by hand, nothing is committed and the save isn't said to be written (`storage.ErrPutBack`): refused as changed meanwhile (`ErrChanged`) where none of its files lies as the save left it, else as saved in part, to be checked and done again.
  A file that can't be looked at then (a disk's error) is no change: where none beside it was changed, nothing is committed either, but the save is written, not committed (`storage.ErrUnsure`, an `ErrNotCommitted`), also where a second look would find it as it was; beside one that was changed it counts as maybe there still, so the save is in part. The log says why it couldn't be looked at.
  The same is looked at after a commit that failed, whatever git said, and where the save failed before it (the folders' sync, the saved note, a step: `failedStill`), and once in a wiki without a history: files put back between that look and `git commit` leave it nothing to commit, and a git that still holds the lock may have put files back already.
  A save whose sync before the commit failed (the saved note, the folders, the files) is a `storage.ErrUnsure` too, also where its files lie as they were put: a power cut may still take them (`unsynced`).
  After a commit made, too: `git commit` reads the files anew, so one of several put back by then isn't in it.
  Where the files no longer lie as the save left them, git is asked whether the commit holds each as it was staged (`holds`: `git ls-tree`): it is a save where it does, else, or where git can't say, `ErrPutBack`, also where the file only couldn't be looked at, saved in part even where none of its files lies as the save left it (an edit by hand may hold its text, and a change made again would be in the page twice), the commit staying in the history. A save nobody disturbed asks nothing more.
  The error, which goes to the log, names the files that no longer lie so and the commit made without them, and says "no version made" only where git named none (`putBackInPart`).
  A text whose stamp alone changed (a chmod, a backup's hard link) is read, and committed where it is the one saved; a folder is taken only where it is a repository of its own (a submodule in Commit all's list), of which git commits the name of its commit alone.
  Only a lock file less than a second old is waited for; one gone when looked at gets one more try at once; an old lock, one with a time in the future and every other git error (a refusing hook) fail at once.
  A save of several commits (a text kept first, then its own) waits no longer for one lock, which is old by then; only several fresh locks in a row can add up, a second a commit.
  Each commit that waited is one line in the log: the space, how long, and whether it was committed.
  Meanwhile the other writes of the wiki wait too: the commit lock is the wiki's one, and a page write holds the pages lock, a task write the task files'.
- A commit that fails (a stale `index.lock`, one held longer than that, a refusing hook) is logged and reported (an upload's too, since 2026-11: `StoreUpload` returned nothing of it): the route answers 500 (Commit file and Commit all with `{"error": …}`), an MCP tool with a tool error in fixed words, "Saved, but not committed to the history (Zonewiki's log says why).", as a task write's (`landingSaid` in `go/internal/web`), and so does the browser's own form of a page's or a folder's rename or move, a delete, a restore, an undo, an import, a new page, and a note filed or appended (`writeFailed`, a 500 in those words, `TestLinksDoorsMoveNotCommittedIsSaidSo`; a new note's as `{"error": …}`, which its script shows; an editor's save stays a bare 500, which the editor says itself: `saveFailed`), never git's or the store's text, which may name a path on the server; a write refused part way that changed nothing says what it left (`WriteError.Said`), the error in the log;
  the file stays in the Uncommitted list, its draft's author still known.
  A commit that has to come first (text not yet in git, `KeepPending`; another user's draft) and fails stops the write, so that text is never lost.
  A task write's commit that failed leaves its task file uncommitted; the next task write that changes that file commits it first, on its own ("Save tasks not committed before", with a `Task:` trailer for each task it changed, by whoever wrote it), then writes and commits its own change (`CatchUpTasks`).
  So do a tag's rename and Zonewiki's own landing in another place after a page's move, a note's append or a list's creation, move, rename or deletion, each place landed on its own once the operation's own landing is done (`CatchUpTaskFiles`, after `PlanFilesLocked`, of the task files the plan writes alone; none asked where it writes none): another writer's leftover is never in the rename's commit or in Zonewiki's.
  A task file or `lists.json` an earlier run left uncommitted (a kill between its write and its commit) has no draft after the restart: the start commits it the same way before its other commits, in Zonewiki's name, since who wrote it was in that run's memory (`CommitLeftTaskFiles`; where git can't say what is uncommitted it commits nothing).
  This holds only for a change Zonewiki saw fail since its start (its draft, kept in memory), and not for the task files an operation writes in its own landing after it has written other files there (a list's move or rename, a page's rename, while it holds the view): those commit the leftover with their own change, as before.
  The catch-up is best effort: one that is refused, or whose file can't be read in HEAD or in the store, is logged and the write goes on as before, a leftover that can't be committed on its own going into the next write's commit (so a hook that rejects the leftover's content never keeps its writer from fixing it).
  Where the store can't say whose a leftover is (its writers can't be read), the write is refused, nothing written, rather than land another writer's text in its own writer's name (`TestASQLiteTaskWriteRefusesWhereTheLeftoversWritersCantBeRead`).
- Pages are written atomically (a temp file renamed into place, the file's permissions kept), and writes to pages run one at a time (the page lock, `WithPagesLocked`, from the reads a write decides on to its commit: two writes at once, say an assistant's `append_to_page` and a ticked checkbox, both keep their change).
- A version handed in (a URL's, the MCP tools' `version`, a deleted page's commit) is asked of the store's form before any history call (`storage.VersionForm`, `Shared.Version`, `Shared.PageVersion`): letters and digits only, at most 64, and as the store names its versions: git's `^[0-9a-f]{7,64}$` (SHA-1 or SHA-256, whole or its start), the SQLite store's decimal id from 1. It is written as the store's id, optionally followed by `@` and the store's key, its space's folder as written (`3f2a9c1@dev`, `3f2a9c1@~/alice/journal`; `storage.ParseVersionAt`): a door that names a page takes the bare id or a token of the page's store, a door that names none (the Undo on Changes, `undo_changes`) a token of one of the wiki's stores, a bare id only where the wiki is kept in one (where it is kept in several, a bare id is refused with "add the space, as history lists it", naming none); a token of another store, of a store that isn't the wiki's or can't be opened, answers exactly as an unknown version. What is printed follows the same split (version form D): a door that names a page prints the bare id, wherever the page is kept (a page's History, its revision and diff pages with ← Older and Newer →, Restore, a deleted page's, Updates' **What changed** and its `?since=`, a page's last commit), cut to 7 where a person reads it (`storage.ShortVersion`, `VersionAt.Short` of a page's `GitEntry.Sha.ID`, `history.ShortID`; a SQLite id never cut), and so do the watch and mention marks (`.zone/watch/<user>`), whose page names the store; a list door prints the token (`VersionAt.String`, `.Short`): the Undo fields on Changes (one change's and a session's), the address Changes comes back to (`undone`, `undo_refused`), a refusal of an undo a person reads ("Change 3f2a9c1@dev is older than …"), and the rows of the tool `history` without a slug. Where the wiki is kept in one store the token is the bare id, so nothing printed changes; a version is never cut by a prefix (`mdtext.RunePrefix`), which would cut the space off a token (`TestVersionsAreNotCutByAPrefix`). A list door shows a change only to one who sees it (`UndoRefusal`, `undoSeen`), so no row names a store to a reader who doesn't see that store's page. An undo of changes of several spaces is refused (What can be undone); each change is judged first (whether it is there and the reader may undo it, `UndoAsk.take`), and only then are the spaces compared (`UndoAsk.oneSpace`), so a store the reader can't see, or that hasn't the change, is never told by that refusal.
  One in the form the store doesn't have is `ErrNoVersion`, so a 404 or "not a version", never the newest; a page's version is found in its log by its whole id, or by the start of a git commit's (`VersionIndex`), never `1` for `12` (`TestNamedOnlyWhereListed`).
  The imported repository's marks (`transferstate.go`) stay git's (`ShaRE`).
- Git's own maintenance runs in the foreground and Zonewiki packs the repository itself, in the background: Packing the repository in `docs/spec/deployment.md`.
- Git calls time out after `GitTimeout` (60s, `RunGit`): a hung git counts as failed (exit code 124).
- A history git can't give (`LogError`: a failed `git log`, not a repository without a commit yet nor a wiki without one) is an error, never an empty history: a page's history, a version, a diff and Changes answer 500, the MCP tools `history` and `restore_page` a tool error, git's words in Zonewiki's log alone; Updates and a merge's name of the other author leave out what they would have read from it.
  Changes (and the MCP tool `history` without a slug) and a page's history (`GitLog`, `pageVersions`) read the history's log (`storage.History`), which answers an error where the wiki's `.git` is missing too: git's log read that as no history.
  A write that keeps text not yet in git first (`KeepPending`, `KeepPendingPages`, another user's draft) is refused, nothing changed, where `git status` can't say which files hold such text: its commit would take that text as the writer's.

### How a page write is made

Every page write is an operation in `go/internal/pages/pageops*.go`: delete, rename, restore, create, a save, Keep mine and Set aside after a conflict, a replace across pages, a link pointed at a new page's folder, a task tag's rename, an undo from Changes, a markdown import;
a note's move and append are in `go/internal/pages/quicknotes.go`, and a list's rename (`RenameListOp` in `go/internal/tasks/listrename.go`) writes pages too, the embeds and links that name the list.
An operation checks access itself and keeps text not yet in git: `KeepPending` before a write that replaces or removes a page's text, `CommitOthersDraft` before one that continues it.
Either commits the text as it is, in its writer's name, through `CommitThere` (a `Landing` of `Also`: files in place committed under the commit lock, nothing placed, no `Expect`; a file with nothing unversioned adds nothing), as do `CommitOthersDrafts`, `CommitDrafts` and `CommitFile`; who is named and what goes into one commit (one per author, per private folder's owner, per group's place the writer doesn't see) is decided above the store.
The routes and MCP tools only parse their input and turn the result or the refusal into their answer, so a new write is a new operation, with a test through each door in `tests/test_page_writes.py`.
That is a convention, not a guard: nothing fails when a write has no such test.

Page writes run one at a time under the page lock, from the reads they decide on to their commit.
It is taken only through `Shared.WithPagesLocked`, which hands its callback the lock's value, a `PagesHeld`; every function on a page write's path takes that value as its first parameter (`ph`), so the compiler refuses a write called without the lock, and the functions at the bottom of each path refuse at run time a value not of their `Shared` (the zero value among them).
The doors take it, not the operations, and a guard test holds that only they call `WithPagesLocked` (package web, the wiki's start, package main): a route that writes pages is registered as `writesPages(handler)` (`writesPagesJSON` where it takes JSON), an MCP tool that does says `ToolWritesPages` in `ToolTable`, and code under it never takes it again.
An upload's store (`saveUpload`, `upload_file`), a list made by an assistant (`create_task_list`) and an import of tasks (`/api/tasks/import`) take it too, as the routes that make a list do: the end of a space holds it, so none of them lands in a space as it ends.
The lock order is the page lock, then the task files' lock (`TaskFiles.Lock`), then `CommitMu`.
Task reads don't take the task files' lock: they wait only while a write replaces its files (`TaskFiles.Hold` … `Release`, Storage in `docs/spec/tasks.md`), so code that writes a task file itself calls `TaskFiles.Hold()` first, and a section under `TaskFiles.Lock` calls only the store's `…Locked` readers.

Pages made or replaced in one commit are one operation, `WritePagesOp`: a list of pages, each new or there already, the commit's message, and what to call them in the commit of text kept first.
A new page must have a path (`SafePath()`), be the asker's to write (`CanWrite`) and not be there yet;
one there already must be the asker's to write (`WritablePage`), and what it held not yet in git is committed first (`KeepPendingPages`, "Save <what>", a commit per set of writers).
One of the pages that git can't tell about (new in a folder it can't list, or in one it can't go into) refuses the write; such a folder that holds none of them stops nothing, and only the files in it are asked of one by one (`unversionedAmong`, which the question which files git ignores uses too).
`CheckRoom` asks for the new pages' text (a replacement adds nothing), and what is written new is counted (`added`).
One page that isn't the asker's or isn't as it was said to be (a new one there already, one there already missing, a page named twice), or a wiki without room, refuses the whole write: nothing is written or committed, not even the text kept first.
The pages are then handed to the git store as one landing (`LandFiles`, the one door every page write goes through; a list's rename or move lands its pages through it too, its own space's with its tasks and registries, each other space's as Zonewiki's: Renaming a list in `docs/spec/tasks.md`; each page a `Write` with its `Expect`), all or none: a new page must still not be there, one there already must still be as it was looked at (`WritablePage`), or as it was read where the caller built its text from a read (`PageWrite.At`: the example pages' line on the home page, the import's on its home, each page of `replace_in_pages`).
A page made or changed between the look (or the read) and the write (by hand, while an import's uploads were copied or the text kept first was committed) is not overwritten: the write is refused, the new one as existing, the other as changed meanwhile, in the words of who asked ("Nothing was written: “p” was changed meanwhile." with "Open it again and write again." in the browser, "Read it again and call again." to an assistant; an import's "Nothing was imported: … Import again."), the first page whose stamp differs, nothing written; `replace_in_pages` so refused writes none of its pages.
A page that can't be placed takes back the ones placed before it; a failure once all are placed says they are written, not committed (`WrittenAnyway`), never "nothing written".
A note (`CreateQuicknote`) is made the same way, with the name of the first free second; one made at that name meanwhile gives the note the next free second's, once; a second time the note is refused as the name taken.
The editor's save, its auto-save, Keep mine and a ticked checkbox (`WriteDraft`, `KeepMineOp`) land the same way, one page resting on the stamp of the read the save was judged against (`EditorRead`: the text the merge and the section's hash were checked on, `EditorSave`), the zero stamp where the page wasn't there.
Done's save is a version ("Update <slug>"; with nothing new, the writer's own draft committed as it is); an auto-save, Keep mine and a tick are a draft landing (`Landing.Draft`): placed, its folders synced where `ZONE_SYNC` is on, the step `sync`, its writer noted, no version and no hook.
A draft placed whose folder sync fails (`ErrNotCommitted`) is written all the same, the writer's: logged, and answered as a write made (200; a tick put back by the page that the file holds would be taken away by the next tick), never where nothing of it was placed (another's draft that couldn't be committed first).
A save of the text the page holds writes nothing and notes its writer where nobody is noted (the drafts forgotten by a crash), never over another's.
A page changed by hand between that read and the write is not overwritten (`ChangedMeanwhile`): Done's save opens the conflict, an auto-save and Keep mine answer 409 `file_changed`, a tick 409 `page_changed`, as for a change made before the read.
A deletion, a restore of a version or of a deleted page, an assistant's edit or append and a link pointed elsewhere (`DeletePageOp`, `RestorePageOp`, `RestoreDeletedOp`, `ChangePageOp`) land the same way, one page each (`landPage`): a deletion resting on the page as `WritablePage` found it, a restore and a change on the read their text was made from (the zero stamp for a page not there: a deleted page brought back, so one made at its name meanwhile is refused as existing).
A page changed by hand between that look or read and the write (while its text not in git was committed first, say) is not overwritten nor taken away: refused as changed meanwhile, nothing written (to an assistant, whose commit carries its trailer, "Read it again and call again."); a change reads the page again and is made once more of what it holds (its function may run twice), and is refused only when the page changed again.
Of a change placed and then edited by hand before its commit (`storage.ErrPutBack`), the hand's text may hold the change, so it is never made a second time: the answer is "Not saved whole: … Check it, then do it again", the page as the hand left it, also where it is gone (an editor may be making it anew) or can't be read (`heldByHand`, `TestAChangeEditedBeforeItsCommitIsNotMadeTwice`); only where the page holds what it held before the change (another git's reset) is it made again, on that same read.
Set aside lands twice, the first resting on the editor's read of theirs (`EditorSave`), the second (theirs put back) on the page as the first left it (`Landed.At`), so a hand edit between the two is refused too, the text set aside committed: "Your text is set aside in the history of “p”, but the page was changed meanwhile and was not reloaded. Open it again."
A home made where it isn't there (`MakeHomeOp`: a private space's on its first visit, `EnsurePrivateHome`; a made space's, `MakeGroupHomeOp`; an import's place's, `importHome`; a new wiki's at its start, `ensureHomePage`, by no one) lands the same way, one page resting on the zero stamp: whether it is there is asked of the store, a look that fails refusing it (never "not there"), and a home made by hand after the look is not written over: a visit (`EnsureHomeOp`: `EnsurePrivateHome`, `MakeGroupHomeOp`) opens it, an import refuses as existing; a home asks for room as a new page does (a full wiki: 507 on `/private` and `/groups/<name>` alike); whose home it is and who may make it is asked above it, as before.
An undo from Changes of pages and uploads (`landUndo`) is one landing too, each page and upload resting on the plan's read of it (`undoStep`): all or none, and a file changed by hand after the plan is refused as changed since ("p was changed again since: …"), nothing written; a deleted page it brings back asks no room (`Landing.AsksNoRoom`, as a restore never does); an undo that puts tasks back lands them in the same landing (the task files planned under their lock, `PlanBothLocked`, each resting on the stamp of its read, its commit naming the tasks in its trailers), so nothing of it is written outside the store; a task file changed after the plan's read refuses it as the tasks changed meanwhile ("Nothing was written: the tasks were changed meanwhile. Try again.", a conflict naming no file: Changes says the change not undone), nothing written.
A tag's rename (`RenameTagOp`) is one landing of the renamer's too, over every place they write in: its pages, each resting on the stamp of the read its new text comes from, and its task files (`PlanFilesLocked`, each at its read's stamp), in one commit where they are kept in one store. A page edited by hand after the read refuses it as changed meanwhile, a task file as the tasks changed meanwhile (a conflict naming no file), nothing written; a task file or page that can't be read refuses it before anything is written. Where they are kept in several (a repository per space) it is one commit per store (`store.LandSequence`, kind `tag`, each marked `Zone-Step`), and one that stops is said to be made in part, never as nothing written (Renaming a tag in `docs/spec/tasks.md`).
An upload lands the same way (`StoreUpload`): its bytes a `Write.Body` the store reads from the request's file, one landing, resting on what the request's own look at the name saw (`SeeUpload`: the stamp of the file there, none where it was free); a file put at the name since, or changed since, refuses it as uploaded meanwhile (`UploadedMeanwhile`; `POST /api/upload` answers the question again, 409), nothing written.
**What the replaced file held stays in the history**: what no version has yet (it was put there or changed by hand, or its own commit failed) is committed first, by who wrote it or else as Zonewiki's, as "Save <name>" (`keepHeld`, as a page's), and the upload is a commit of its own after it.
A file git takes nothing of (ignored and not tracked, marked, in a git repository of its own) is not replaced: 409 in plain text, nothing written, that says why and to upload the file under another name, which keeps both (`replaceRefused`; `TestAWriteOverAnUnseenTextNeverLosesIt`).
Where git can't say what the file holds, or that commit fails, the upload is refused too ("can't be written now", 400), nothing written over (`TestUploadLandingRefusesWhatItCantKeep`).
That covers the time between a request's look and its landing, not the "replace?" dialog: the answer is a second request (`overwrite=1`) that looks again and rests on what it sees then, so a file uploaded by someone else while the user answers is written over, its bytes in the history.
An upload that asks nobody (an assistant's, `upload_file` and an MCP token's `POST /api/upload`) rests on nothing being there at its free name (`StoreFreeUpload`): one taken meanwhile gets the next free name once, then refuses.
A name the store can't look at (its folder unreadable, a link there) refuses an upload, its free name and its "replace?" question alike (`SeeUpload` refuses as `StoreUpload` does: "can't be written now", 400 on the route; a closed space's store 409, in the words of every write there: `docs/spec/deployment.md`), never read as free.
Who wrote each uncommitted file is the git store's (`gitstore.DraftMap`, by the file's path from the wiki's top, never by a page's name): noted by a draft landing and by a landing that failed with its writes in place, forgotten by the commit that takes the file; a landing refused or taken back notes nothing.
`CreatePageOp` (a new page in the browser, `write_page`) is a call of it with one new page, `ReplacePagesOp` (`replace_in_pages`) with pages all there already, so the rules of making a page are written once.

A markdown import (`ImportOp`) writes the converter's plan (`mdimport.Plan`) into a folder that isn't there yet: its files into the place's uploads, then its pages, the folder's index and a line on the place's home page (`main/index`, `~/<user>/home/index`, `<group>/index`) that links the index, in one commit, "Import 214 pages and 87 files from my-vault".
The pages go through `WritePagesOp`, new, with the home there already (its text not yet in git kept first, "Save index"), and the files in the same landing (`PagesWrite.files`, each a `Write.Body` read from the converter's folder, each resting on nothing being there, a file `.gitignore` hides too); a home not there yet is made first in its own commit, as a visit makes it, so the import's undo never deletes a home.
Who may: anyone who may write pages in the folder (`checkImportFolder`: the shared wiki, their private folder, a group's they are in; not a place's own folder; a viewer or visitor nowhere) and upload to its place (`UploadPlace`); another user's folder answers as missing, a folder that is there is refused, so nothing clashes.
Each file's name is checked again before the landing, and the landing itself rests on nothing being at it (under the store's lock): one taken since the plan was made refuses the import, as the pages' links name it (an upload is never overwritten nor an imported file renamed); a name the store can't look at refuses the plan and the import with the cause, never a file left out as having no name.
It is refused whole, with nothing written, for a page outside the folder, a name that is no upload's or is given twice, a source that is no file, or a wiki without room for the files and the pages together (`CheckRoom`); files and pages are one landing, so a page refused, a file that can't be read or a failure partway leaves none of them.
Undo takes the import back whole, as a change of pages and uploads: the pages and files go, the home loses its line.
The converter's callbacks come from `importOptions` (the folder checked as for the import; a file's name free in the place's uploads and not given twice in one import, `freeImportName`; its link `uploadURL`).

`Land` returns an error, which the write returns (`NotCommitted`); links a move couldn't re-point are no failure (`LinksLeft`: logged, and the MCP tools say so).

`Store.Land` (`go/internal/store/land.go`) is the door to the git store (`go/internal/gitstore`), which makes the commit: its candidates (a path that can't be looked at, or a deletion `git ls-files` can't be asked about, is an error, never "nothing to commit"), `git add`, `git diff --cached`, `git commit` as the user's, with `ZONE_SYNC` on the commit's names synced (`SyncCommitted`, which asks `git symbolic-ref HEAD` for the branch; Which writes are synced in `docs/spec/deployment.md`), the drafts forgotten, then the hook (`landed`: the usage counted, a pack when it is time, the step `tell`, `Committed`), all under `CommitMu`, which the git store is handed as its commit lock; the commit is named by its full sha.
A `Landing` with `Paths` (files written above the store, by the writes still on `landOnPathsToday`) is synced, passes the steps `sync` and `commit` and is committed under the same lock.
A `Landing` with `Writes` (`storage.Write`: a text, a file's bytes (`Body`), a removal, a move; handed in by `LandFiles` alone: `WritePagesOp`, `CreateQuicknote`, the editor's saves, `WriteDraft`, the one-page writes above, the homes, an undo, a tag's rename, today) is placed by the git store itself (`gitstore.Land`), in order:
the names checked (the name rules, nothing on the way a link, no path named by two writes of one segment as a `Rel` or a `From`, `storage.NamedTwice`, as every store refuses it (segments: below): `ErrBadName`, before anything is staged; a removal may name any clean rel with no link on the way, also one the rules refuse, such as a hand file in a `_` folder, and a link at its last part, which it takes away without following it, while reading and writing such a rel stay refused, in either store; a removal names a file or a link, and the git store refuses one of a folder, "… is a folder"); each text staged beside its place, its folders made (0777 less the umask, as every write's; synced where `ZONE_SYNC` is on, and up to the last barrier whatever it says), holding no lock;
then each `Body` called with a temp beside its place as its writer, in turn, holding no lock: the bytes it writes must be its `Size` (`storage.WriteBody`), so a source that changed while it was read refuses the landing (`ErrBodySize`, nothing placed);
then under the commit lock (which is also where a move's folders are made and a failed landing's empty folders removed, so one landing never takes away a folder another's move needs) the sync an earlier commit left due made (`KeptUnsynced`, Which writes are synced in `docs/spec/deployment.md`), which of the removals git tracks asked once (`git ls-files`; one that fails refuses the landing, never "none tracked"; an untracked one, a hand file, is removed on disk and left out of `git add`), each `Expect` looked at (`ErrChanged` where it doesn't hold; a stat that fails refuses; after the sync and git's answer, so an edit by hand made while they ran refuses the landing), each file written, removed or moved looked at (`lstat`, never read; one that can't be looked at refuses), a write that would fail for what is there refused (a removal or a move from what isn't there, a move onto what is; a rel an earlier segment wrote as that write left it), `Landing.Placing` called, per segment the moves placed, then the texts and removals in their order, each write's files looked at again just before it (below) and its old file set aside as it is placed, then the segment's barrier, the folders the removals and the moves emptied taken away (from a removal's folder or a move's source's up to the deepest one a write of the landing still has something in, never the wiki's folder), the func `Placing` returned called, the folders synced, the steps `sync` and `commit`, the commit and the hook, then the landing's aside folder taken away.
**The look before each write**: just before a write is placed, its place and a move's source are looked at again (one `lstat` each), so a hand edit made while the files before it were placed, or while a barrier synced, isn't written over:
each `Expect` of theirs must still hold, and a file the landing itself placed or took away before (a rel's second write) must be as it left it, with or without an `Expect`.
One that isn't refuses the whole landing, a `MayFail` write's too, with `ErrChanged`; one that can't be looked at refuses it with its own error, never "changed" or "unchanged"; either way all placed before it is taken back (below).
A change time the landing itself changed is no edit: files that are hard links of each other share it, so one that was set aside or moved under one name is told by its inode, mtime and size under the other.
What an edit can still lose: one made between that look and the rename, a few system calls, however many files the landing writes; one of such hard-linked files, both in the landing, that keeps inode, mtime and size; and a file with no `Expect` is written over, as its writer said nothing about it.
**The set-aside**: the old file of a rel the landing puts over (or a moved file it puts a new text on) is linked into the landing's own folder `.zone/aside/<n>/` (made with a random name), and a removed file is moved there; where the file system takes no link or rename there (another file system, a link refused) it is copied there as a stream, with its mtime (which tells the landing's own text from an edit made between two writes of a rel), so a take-back never holds a file in memory, whatever its size; one that can't be set aside fails its write (a `MayFail` one alone), so the landing is taken back.
`.zone/` is out of git and nothing serves it; where a take-back left rels changed the folder is kept if an old file is still in it, renamed `.zone/aside/kept-<n>/` (an aside may be an old file's only copy; the name is the mark), each file in it named by its write's number and its path (`3-main+sub+page.md`, a `/` as `+`; its last 120 bytes where it is longer) and named in `ErrTakeBack`'s text, whichever step of the take-back failed; it is synced under that name first where the store syncs or the landing has a barrier (the one sync a take-back adds; an ordinary landing makes none for its set-aside); the next start leaves it and says it in the log at every start, to be put back or removed by hand; a stop's other leftovers are cleared by the next start (`SweepAtStart`).
A landing refused before placing links nothing, so its stamps stay as they were; one taken back keeps each file's bytes and inode, not its stamp (the link changed its change time).
**Barriers** (`Write.Durable`): this write and every write before it are on disk, bytes and folder entries, before any write after it is placed, so a task is in its new file before it leaves its old one (a stop leaves it in two files at worst, never in none).
The barriers cut a landing's writes into segments: the git store places a segment whole, its moves then its texts and removals, before the next (a task's carried files never move before its task files), and at its barrier syncs the folders of every write placed so far, whatever `ZONE_SYNC` says; a sync that fails (a removal's folder among them) fails the landing, taken back, never "landed".
A rel may be named once in each segment, so a task file that gains a task and loses another is written before the barrier and again after it: its `Expect` is what was there before the landing, `Landed.At` its last write's stamp, `Written` and `Changed` name it once; its second write sets aside what the first put there.
The SQLite store places every segment in its one transaction (a power loss loses a whole recent transaction, never a part).
A placing that fails (but a `MayFail` one, which is reported and the rest goes on) takes back all placed before it, the last first: a file changed or removed gets its set-aside file back, one the landing made is taken away with the folders made for it, a move goes back, a rel's second write gets its first write's text back; nothing is committed.
Each file is looked at first (`lstat`: the file the landing put there, its mtime and size, or none where it took one away): one that someone edited since, made again where the landing removed it, or that can't be looked at is left as it is, and its old text is kept (`kept-<n>`), a put-back that failed; one deleted by hand gets its old file back.
A move goes back with an edit made at the new name, and stays where something is at the old name again.
So of a move with a new text that was edited since, the edit ends at the old name, where links taken back point to it, and nothing is left at the new one; the page's text from before the landing is in `kept-<n>`, and `Written` names the old name (in a landing with a barrier the take-back stops at the edit, and it stays at the new name).
What an edit can still lose: one made between that look and the rename, or one that kept the file's inode, mtime and size.
A landing with a barrier stops its take-back at the first put-back that fails, and syncs the put-backs made before it crosses a barrier backwards (one that fails stops it too; a put-back copied across file systems is copied synced): files placed before it stay new too, also those nobody edited, all named in `Written`; what is left stays as the writes' order allowed (a gain before the barrier kept while the loss after it isn't put back), `ErrTakeBack`; one without runs every put-back.
A failure once the writes are placed (the folders' sync, the steps `sync` and `commit`, git) is `storage.ErrNotCommitted`, as `NotCommitted` (written, not committed: `WrittenAnyway`), the writes in `Landed.Written` and the user's drafts; any earlier refusal says nothing was written; one whose files another git put back, or a hand changed, before the commit is `storage.ErrPutBack` instead (`stillLies`, Setup and commits), an `ErrTakeBack` too where some lie there still, named in `Landed.Written`; one whose sync failed, or of which a file can't be looked at then, and none was seen changed, an `ErrNotCommitted` that is a `storage.ErrUnsure` too.
A take-back that fails itself is `storage.ErrTakeBack`, which is `ErrNotCommitted` too, what it left changed in `Landed.Written` and the user's drafts (not a file it never came to, which someone else edited), never "nothing written" (so an `ErrChanged` that caused it is in its text only, not for `errors.Is`); one that fails where every rel holds what it held before (a write of its own bytes) left nothing changed, and the landing fails with the write's own error, nothing written, so `Written` of an `ErrTakeBack` is never empty.
In a change across several repositories no commit follows one answered so (How a move between two spaces is made in `docs/spec/spaces.md`).
`Landing.Placing` (the task files' view taken, so no reader sees a task in no file) is called at most once by a landing, under the store's lock, and the func it returns exactly once after it: in the git store `Placing` after the `Expect`s and the looks, before the first write is placed (the `Expect`s are looked at again after it, as it may have waited for readers: an edit by hand made meanwhile refuses the landing), its func once the writes are placed or taken back, before the folders' sync and git; in the SQLite store `Placing` after its inserts, its func once its `COMMIT` returned or failed (a reader let in before would read one file before the `COMMIT` and another after it); a landing refused before (a name, an `Expect`, what is there, `ErrBusy`, a failed insert) calls neither; a commit git made but didn't name still runs the hook (its sha "").
A `Body` is a function the store calls once per try (`func(io.Writer) error`, never with a text, a move or in a draft, and a `Size` never without one: never read as a removal), so a landing handed in again after `ErrBusy` writes all its bytes again, with no copy kept between tries; the SQLite store writes it into the transaction, a file larger than a chunk chunk by chunk.
A `MayFail` write whose `Body` fails (its error, or `ErrBodySize`), or whose text can't be staged, fails alone in either store, in `Landed.Failed`, and the rest lands.
The git store commits nothing at the rel of a `MayFail` write that failed with nothing of it placed (what someone else left there stays theirs), and removes the folders made for a failed `Body` under the commit lock.
A file is never put over a folder that holds something (`fs.ErrExist`, "… is a folder"; the git store looks before anything is placed) nor under a file (`ErrBadName`, "… leads through a file"), nor under a file the same landing writes or removes, in either order (`ErrBadName`, `storage.LeadsThroughAWrite`), in either store (the SQLite store asks its entries as they are in the transaction). A folder its last file left (removed, moved away) is no folder any more: a file may take its name (the contract's "a folder emptied takes a file"). A SQLite database of an earlier Zonewiki may hold a file and a page under its name: both still read; a change of that page is refused as leading through a file, and its removal is the way out (`TestSqlitestoreReadsAFileAndAPageUnderItFromAnEarlierDatabase`).
Its door retries a landing the store answers `ErrBusy` (none from the git store), never one that placed anything (`ErrNotCommitted` wins over an `ErrBusy` it wraps), refuses one whose adds (a text, or a `Body` by its `Size`, written with an `Expect` that it isn't there) the wiki has no room for (`CheckRoom`), and a draft with `Paths`; `Paths` beside `Writes` (an import's uploads) go into the writes' commit once they are placed, never taken back (left to the caller where the writes are refused, the user's drafts with them where they are left uncommitted); the git store opened for reads (`OpenPages`) lands nothing, the door hands it the options of now (`With`).

### A page's history (`/history`)

History is in the page view's ⋯ menu (and the breadcrumb of a revision or diff links back to it).

**`/history/<slug>`** lists the page's saved versions,
newest first,
one row each (`.hist-list`): date and time,
what the save did in words (`VersionLabel`, of the message as `CommitWhat` gives it, an assistant's without its `(MCP)`: Zonewiki's own commit messages read alike, so "Update p" → Edited, or Created where that commit made the page (the editor's first save of it), "Rename a to b" → Renamed from “a”, at the old name Renamed to “b”, or, on a page whose link was updated, Link updated ("Promote <note> to b" likewise: Moved from Notes, at the note Moved to the wiki as “b”), "Restore p to <sha>" → Restored the version of <date>, also Created/Deleted/Imported;
other messages as written), who made it and, for an assistant's, through which ("alice through Claude"; "alice through an assistant" for a token's, or without a name: Which assistant in `docs/spec/mcp.md`), and the lines added/removed (`--numstat`).
Who made it names the version's co-writers after its author and their assistant, "alice and bob", "alice through Claude and bob", "alice, bob and carol" (its `Co-authored-by` trailers, `CommitMark.With`; `history.WrittenBy`, one wording here, on Changes, as who changed a page last and in MCP; the author named once, also where a trailer names them; Changes shows the assistant as its chip between the two, its title "acting for" the author alone); a public wiki's visitor is told none but a visitor's (No user's name in `docs/spec/security.md`).
Here and on Changes a reader who doesn't see all of a commit's files is told none, as its assistant isn't, unless they read it as written (`CommitSaid`; What a commit says to whom, below); who changed a page last and Updates name them (and the assistant) to such a reader too, accepted as every co-writer of a commit wrote each of its pages but where a landing takes drafts of several sets of writers at once (below).
A version is one commit, so each of its rows names all its co-writers, also one who wrote another of its files alone; the commits of drafts before a write make one version per set of writers (`KeepPendingPages`), so that is a landing that took drafts of several sets at once.
The row opens that version; the page as it is now is marked **Current** and opens the page itself (`IsCurrent`: the newest commit equals the file on disk; with edits not committed yet a "Now · Not committed yet" row is the current one instead).
**Changes** opens the diff.

### A revision (`/revision`)

**`/revision/<slug>/<sha>`** shows that version with a bar (`.version-bar`) saying where it stands ("The version of 2026-10-08 14:32 · 2 versions back", "The current version", or a deleted page's last version),
**What this save changed** (the diff),
**Restore this version** (a plain button that asks first: `form[data-confirm]` in `js/git.js`; not offered for the current version) and **← Older / Newer →** (`VersionIndex`; Newer from the version before the current one is **Current →**, the page).
The breadcrumb names the version by its time, not its hash.
Where it couldn't be read whether the newest version is the page as it is now (`IsCurrent`; the log has why), this page and `/history` open and say "Whether the page as it is now is its newest version couldn't be read just now (see Zonewiki's log)." (`newestIsNow`).
They then mark no version current, say nothing of changes not committed, and count no versions back; every version whose text can be read keeps Restore, the newest too (restoring what the page already is changes nothing).
A version whose own text can't be read is refused (500).

### A diff (`/diff`)

**`/diff/<slug>/<sha>`** ("Changes") shows what that save changed, red taken out and green put in, without git's file headers (`diffLines` leaves out everything before a file's first `@@`; a hunk header becomes `⋯`), with **View this version** and the same ← Older / Newer →.
No Restore there: a diff shows a change, not a version.
**With `?since=<sha>`**, an older version of the page, it shows what all the saves after that version changed together, as one diff, and says how many saves that is ("What the 3 saves after the version of … changed together"); no ← Older / Newer → there, each save being in the page's history.
Updates' **What changed** leads there for a watched page that changed several times since you looked (Updates in `docs/spec/navigation.md`); it is `DiffRange` (`go/internal/pages/versions.go`, the history's `Diff`), the page's file then against its file now, which a rename in between makes two names; only a version of the page's own history as its reader has it is a range's start (a version from before it came into its space is none, and the one save is shown).
A `since` that is no older version of the page is left out of account: the one save's diff.
A diff the history can't give (git failing, a damaged object) is a 500, never "no such page", nor the one save's in place of a range's.

### Renames in the history

A page's history goes on across renames, as `git log --follow` would have it, and records each commit's path for the file (`path`), so revision, diff and restore read a version under the name it had then (`VersionPath`);
before, a version from before a rename was a 404.
`GitLog` doesn't ask `--follow`, which reads every commit of the history (2 s for a page at 200,000 commits):
it reads the log of the page's own path, which the commit-graph's filters answer (The commit-graph in `docs/spec/deployment.md`),
read from the history's `Log` of that one name with every file of each version and its moves (`pageVersions` in `go/internal/pages/pagelog.go`: the same log gives each version's files and moves for what it says to whom, no second git), so a commit that made the file by a rename names the file it came from, its lines counted as git counts a rename (`git diff-tree -M` on that one commit and the two names).
A move from another space, and one away from this name, count their lines as the log of this name alone does (all added, all deleted: `relLines`), as before.
A row's day is the author's own (git's `%as`), its time the wiki's zone's, its words git's subject (`history.Subject`); a merge made nothing and counted no lines in the file, as git's log without `-m` showed it.
The newest such commit ends what is the page's under this name, and its history goes on under the old name from the commit before;
a commit that made the file anew (a page deleted and made again) is no end, as for `--follow`.

**A page's history doesn't cross spaces**, for anyone, also for who is in both: a rename from another place (`OnePast`: the places the two paths' history belongs to, `HistoryPlaceOf`, the wiki's guide counted as the main space's) is not followed but read as a page made anew, so in the space the page entered its history starts with the move (a rename, Move to space…, a folder's move, a note moved to the wiki).
The versions before it are the old space's, read at the old name there (`/history/<old name>`, up to the move, also after a new page is made at that name), by that space's people; a page moved away and back reads its own space's stretches under its one name, never the other space's.
To who doesn't see where the page came from, the move's entry says "Moved in from another space", Zonewiki's words that name no place, not even its kind (What a commit says to whom, below); who sees both reads the move as committed (Renamed from “…”).
**Every door that takes a version takes only one of the page's log**: the revision, the diff (with `?since=` too), Restore (`RestorePageOp`, `VersionText`), the tools `history` and `restore_page`, and a watched page's news (`changesSince`, reading `GitLog`); a version from before the move, or any commit not in the log, answers exactly as a version the page never had (404; the same refusal).
A deletion's revision shows the text it deleted, and its Restore takes the version before it.
Only the history's "not in that version" makes a version a deletion (`VersionText` in `go/internal/pages/versions.go`, on `storage.History`'s `TextAt`): a version whose text can't be read (git failing, a damaged object, the `.git` gone) is an error, the revision a 500 and Restore refused, never the version before shown as what it deleted.
The diff of a rename passes both names (`VersionDiff`: the history's `Diff` of the version against its name before, `-M`), so a pure rename shows no change instead of the whole page as new.

Which versions a reader sees is asked of each version's path (`PageLog`, `CanSeeInHistory`): one from when the page was another user's private page is left out, and one from before `spaces/`, in `private/<user>/` or `groups/<group>/`, is read as any main-space path, so a page moved from there into `spaces/` starts its history with the move (History from before spaces/ in `docs/spec/users.md`).
A page deleted there is a deleted page of the main space (`/history/private/alice/old`), read and restored by its members as any other.

### Changes (`/changes`)

**`/changes`** (Changes, `go/internal/web/changesweb.go`) lists the wiki's commits, newest first, under a heading per day (Today, Yesterday, then the date; 50, **Show more** doubles them up to 500, `?n=`).
Each row shows:

- the time, what the commit says, who made it (on a phone the name and the assistant's mark stand under the text, what it changed under that with Undo at the right, all beside the time's column);
- an **assistant** mark where an assistant wrote it (its `Assistant` trailer, `commitMarkOf`, never its message, which a page's name can end in `(MCP)` too; the mark replaces the `(MCP)` an assistant's message ends in, and says **through Claude** where the commit names its connection: Which assistant in `docs/spec/mcp.md`);
- where its text is from when the assistant said ("from https://…": Where the text is from, there);
- then what it changed: each page by its slug, a link to what the commit changed on it (`/diff/<slug>/<sha>`), any other file (an upload) by its path, and each task it changed by its title as it is now, a link to the task (`/tasks?task=<id>…`, `TaskLinkNamed`; The tasks a commit changed, below).

Found in the search modal's list (pinned above the pages, before Deleted Pages), from a page's History ("Changes across the wiki") and from Connect an assistant ("See what it changed": the list by you, only by an assistant).
Not for a public wiki's visitor.

The history is asked only of the spaces whose past the reader may see (`PastFolders`), so a space whose history can't be read stops nobody else.
Who sees it is answered 500 with the sentence `MsgPartUnread`, which names no space, unless the folder filter or the watched pages leave that space out; before the sentence stands `MsgUndoMade` after an undo of their own (`OwnUndo`; what it did is not read), or why a refused one was not made.

It is the list the MCP tool `history` gives without a slug, from the same function (`WikiChanges`), so both doors show a commit alike:
only the files its reader may see (`CanSeePath`), not a commit that changed none of them (it doesn't count toward the 50 either), and its message without the names of what they don't see (`HideCommitNames`).
A row's time is when its author wrote it, in the wiki's zone (the setting `timezone`, else the server's, as git read it with the wiki's `TZ`), and how long ago ("3 days ago", "1 year ago": `Store.RelativeTime`), its text the commit's subject as git's `%s` has it (its first paragraph on one line: `history.Subject`); a merge a remote brought is listed with no files, so it shows to no one, as git's log without `-m` gave it.
What the list of all changes hides in a message, a list of the watched pages or of a folder hides too: the names are taken from all the commit's files, not only from those the list shows (A commit message names a file its reader may not see, in `docs/spec/security.md`; `test_a_filtered_history_hides_the_same_names`, `test_a_filtered_history_hides_a_name_whatever_it_holds` and `test_a_folders_move_names_no_folder_its_reader_doesnt_see` in `tests/test_group_pages.py`).
The list of the watched pages hides one name more (but in a commit made by hand its reader reads as written): a file in a watched folder of the reader's own, or of their group, that is no page (an upload), which that list doesn't show, reads "a private page" or "a group's page" in a message there, to its reader too.
What a commit says to a reader who doesn't see all of it is Zonewiki's words, never its committer's (What a commit says to whom, below).
In sharing mode a commit shows only when nothing it changed is hidden, a page or another file (Files not for sharing in `docs/spec/navigation.md`), nor, of a move's part in one repository, what is on its other side: its message names what it changed.
What such a commit says there, and every version in the history of a page shown, is what it says out of sharing mode, its message and its source, whatever page they name (`TestSharingChangesNoMessageOrSource`, `TestAPagesHistoryReadsTheSameWhileSharingOnEveryStore`).
Whether anything it changed is hidden is asked of all the commit's files in a filtered list too: a commit that changed a page not for sharing and a page in `notes/` is in no list, not in the one of `notes/` or of the watched pages either (the list of the watched pages leaves out more: a commit with a file it doesn't list, an upload in a watched folder) (`test_sharing_mode_leaves_it_out_of_a_folders_changes_and_the_watched_ones_too` in `tests/test_changes.py`).

#### What a commit says to whom

**A commit made by hand reads as written, its message and its source, to who reads its whole repository**, in a wiki with a repository per space: who is in the space (its pages and its tasks: a user of the wiki, not a visitor, and nobody of a closed space) reads a commit made with git exactly as whoever made it wrote it, as a clone gives it, whatever it names, the pages and the lists of spaces its reader isn't in too, and whatever files no one is shown it holds (a `.gitignore`; that file is still not listed) (`AsWritten` in `pagelog.go`, `PastSeer.ReadsStore`).
By hand is a commit whose author is neither Zonewiki nor a user as Zonewiki writes one (`alice <alice@zone>`).
Zonewiki's own is told by its author, which it names on each commit it makes for itself, or by the address `zonewiki@localhost` alone, whatever name is beside it (its older commits took git's `user.name`).
Zonewiki's name and address are in the config of each repository it makes, so a plain `git commit` there is Zonewiki's too and reads by the rules below; one with an author of its own (`git commit --author "Rosa <rosa@example.com>"`, or made in a clone and pulled) is by hand.
Every other commit and every other reader go by the rules below.

**A commit that holds a file its reader doesn't see is told to that reader in Zonewiki's words, never its committer's**: no subject, body, source (an assistant's "from …") or assistant ("through …"), which may hold a summary, a folder's name or where a page went (`CommitSaid` in `pagelog.go`); tasks' files count as any other.
A commit whose files git doesn't give (a failed call; a merge is asked against each of its parents) is seen whole by no one, so it is told in Zonewiki's words too.
Who sees every file of it reads it as written, the names of what they don't see taken out all the same (`HideCommitNames`), of its source too where the wiki keeps a repository per space (`HideSourceNames`, Where the text is from in `docs/spec/mcp.md`).
Zonewiki's words are worked out from the files the reader sees alone, so they don't depend on what the commit holds where the reader doesn't see, nor on how it was made (a rename, a folder's move, Move to space…, Move to wiki, Make this a space…, a commit made in git) (`partSaid`), a phrase for each kind of change, "; " between them:

| What the commit did, of what the reader sees | What it says |
|------|------|
| took a page from where they see to where they don't (renamed there, as git finds renames in the commit, which Zonewiki's own moves are) | "Moved “ops/run” out of this space" (of several pages, their folder with its "/") |
| added a page where they see renamed from where they don't | "Moved in from another space" |
| renamed a page where they see from and to | "Rename a to b" (more: "Move 3 pages and 2 files", pages and other files counted apart, a zero part left out, "1 page" for one; older Zonewikis said "Move 5 pages" of both together) |
| deleted, added or changed a page or another file (a delete or an add git pairs with nothing too) | "Delete a", "Create b", "Update c" (more: "Update 3 pages", "… 3 files") |
| changed tasks' files | "Change tasks" |
| nothing they see (a commit whose files aren't known) | "Change files you don't see" |

These are Zonewiki's own commit messages' words, so a page's History names them by kind as it names those (Update → Edited, Create → Created, Rename → Renamed from “…”), and each name is on one line.

**A change across several repositories writes each repository's commit plainly**: a move, a task moved between spaces or a tag's rename whose files lie in several is a commit in each repository (`store.LandSequence`), or more than one: what it takes away there is a commit after what it puts there where another repository gains in the same step (tasks swapped between two spaces), else both are one (a list moved or deleted into another space takes its entry, its task files and their uploads out of the old one in one commit); each in Zonewiki's own words about that repository's files alone ("Move the page a to another space", "Change tasks", "Rename tag #a to #b"; a list move's part in a repository other than the two the list leaves and enters "Re-point links and pins to a moved list", naming neither the place nor its group), with no summary and no source, since a reader of one repository (or a clone of it) reads its commits whole.
Only who wrote it stays: an assistant's part keeps "(MCP)" and its `Assistant` trailer (`history.PartMark`), and the trailer (`Zone-Move`, `Zone-Step`) that an undo and the pairing read.
So the mover reads no summary on such a change either; a change within one repository keeps its message as written (`TestSequencePartsSayNoSummaryNorSource` in `go/internal/store`, `TestMoveAcrossStoresPartsSayNoSummary` in `go/internal/pages`).

**A move between spaces kept in different repositories is two commits, one in each** (How a move between two spaces is made in `docs/spec/spaces.md`), each naming its own space's names alone, the two paired by their `Zone-Move` trailer and the move's pairing (`.zone/moves/<id>.json`: which version of which repository took the old names away and which made the new, and the names).
What each reader is told of them is worked out when read (`CommitSaid`, `movePartOf`), from the pairing, never from words in the commit:

| Reader | The commit at the old names | The commit at the new names |
|------|------|------|
| sees the old space only | as written, "Move the page a to another space" (History: Moved to another space); told in Zonewiki's words, "Moved “a” out of this space" | no row |
| sees the new space only | no row | as written, "Move the page b in from another space" (History: Moved in from another space); in Zonewiki's words, "Moved in from another space" |
| sees both (the other side's names in its repository at its version, `CanSeeInHistory`) | "Moved to “b”" (History the same); linked to the page b | "Moved from “a”" (History the same); linked to the old name's history |

So Changes shows such a move as two rows, each with its own `<hash>@<space>`, and who sees both reads in each where the page went or came from; the link (beside the row's pages in Changes, beside Changes in a page's History; the MCP tool `history` gives no link: across the wiki it names the other side among the row's pages, of a page the words alone) is there only for who sees the other side, as the words are. Several pages moved at once (a folder) read "Move N pages", with no link. A page's History stays within its space all the same.
The name and the link follow one rule, the one every name in a row follows (a rename within one space too): the reader may read the other side's name in its repository at its version, as they may reach that space now (`CanSeeInHistory`; who has left the space since reads the one-sided words), with sharing mode on or off. In that mode Changes leaves out both parts of a move whose other side is a page not for sharing, as it is now (`PartUnshown`; Pages not for sharing in `docs/spec/navigation.md`), and a link to such a page answers "Hidden page". The link goes to the other side's address (the page, the old name's history), not to a version of it: a page that moved on or was deleted since answers there as any old link to it does.
A visitor and an assistant's connection given only some spaces read by what they reach.
A pairing that is missing or doesn't name the commit's repository and version (a hand commit with a made-up or copied id) is no pair: the row reads as for one side (and Changes in sharing mode leaves out a page made in the words of a move from another space, as where it came from isn't known to be shared); so does a row whose other side has no version (its part was in place before its commit was known), while that side's own row, whose commit carries the id, still finds the pairing; of that side only a commit that took the old names away (or made the new) is the move's, so a later commit there carrying the same id that edits the page reads as it would without it.
What decides an undo of such a commit (its trailer, read from its message) is kept whatever its reader is told.
The same words at every door that shows a commit's message: Changes and its filtered lists, the MCP tool `history`, a page's History, a version's revision and diff; Changes' filters by assistant, by connection (`via`), of what an assistant said is from outside (`outside`) and by a co-writer (`user`), and the connections it offers to filter by, ask what the reader is told, so a commit they don't see all of is in none of them (by `user`, of such a commit only its author takes it), and one they read as written is in each it fits (`test_a_move_says_where_it_went_only_to_who_sees_both_spaces` and the tests after it in `tests/test_space_moves.py`).

#### The tasks a commit changed

A commit of tasks names the tasks it changed in its trailers, `Task: <id>` a task (`TaskTrailers` in `go/internal/history/changes.go`), written when the task store commits (`commitTasks`): the store knows which tasks its write changed, as it compares what each file held with what it writes (`Store.Touched` in `go/internal/taskfiles`: a task made, deleted or changed, wherever it went; not one whose file was written for another's sake, nor one that only went into its month's archive).
At most 20 are named (`taskTrailersMost`), the rest counted, `More-Tasks: 3`; an id that is no plain word (a file edited by hand) is counted, never written into a line.
So listing Changes reads no task file: the trailers come with the log (`taskMarkOf`), and the tasks they name are looked up once for the whole list among the search's records (`TasksOfChanges`, `TasksOfIDs`), which are kept current file by file.

What a row shows of them, for its reader:

- each task they see now by its title now (plain, at most 80 characters), linked to it in its list, open or on Closed;
- **Tasks** where the commit changed task files and names none they see: one from before 2026-11-20, a write of every user's task files that doesn't name them (a tag or a list renamed, a page's rename followed in the tasks), a task's file uploaded, a task deleted for good since;
- **other tasks** beside the named ones where it changed more than it names, or one of them was deleted for good;
- nothing of a task they don't see (another user's private one, a group's they aren't in, one moved there since): not its title, its id, nor that it was there (`CanSeeTask`).

In sharing mode a task in no list (a user's Inbox) isn't named either, as the list switcher leaves the Inbox out.
The tool `history` names them alike, `"Water the beds" (task 1a2b3c4d)`, with the short id its task tools take.

#### Filtering Changes

**Filter**, a button above the list, opens the filters (a `<details>`, shut when the page loads, so the list starts at the top of a phone's screen); what is set stands beside the button (`.changes-on`: "by bob", "in garden/").
They are a GET form, so a filtered list has an address:

| Filter | Parameter | |
|---|---|---|
| **By** a user | `?user=` | with someone else in the wiki (The team's doors in `docs/spec/navigation.md`); the commit's author or a co-writer of it (`CommitMark.With`), as its row names them, so of a commit the reader doesn't see all of only its author (`changesKept`); with **Only by an assistant** or **Through**, the author alone, whom the assistant acted for (`ChangesOf.Takes`); a name no user has is ignored |
| **Only by an assistant** | `?assistant=1` | its `Assistant` trailer, Which assistant in `docs/spec/mcp.md` |
| **Through** a connection | `?via=` | the `Assistant` trailer's value: a client's name, `MCP token`, `An MCP client`; offered: the reader's own connections, `MCP token` when they have one, the names on the commits listed (`changesVias`); shown when there is one |
| **Only text from outside** | `?outside=1` | an assistant said where its text is from (its `Source` trailer, Where the text is from in `docs/spec/mcp.md`) |
| **In the folder** | `?under=` | as the tools' `under` |
| **Since** a day | `?since=YYYY-MM-DD` | anything else is ignored |
| **Only what I watch** | `?watched=1` | the pages and folders the reader watches, and of a commit only those pages (Watching pages in `docs/spec/navigation.md`) |

**All changes** drops them.
A filter is asked of each commit as it is read (`ChangesOf.takes`, `keep` in `GitLogAll`), so a filtered list is as long as an unfiltered one.
The tool `history` takes the same filters (`since`, `under`, `assistant`, `outside`, `watched`) into the same `changesOf`, so both doors list the same commits; Connect an assistant links each connection to its changes (`?user=<you>&via=<its name>`).
An undo comes back to the list as it was filtered.

### Undo

**Undo** (on a row of Changes; `POST /changes/undo`, `UndoChangesOp` in `go/internal/content/undo.go`; an assistant's `undo_changes`) takes a change back whole: every page it changed is as it was before it, a page it made is deleted again, a page it deleted is back;
every task it changed is as it was before it (an edit reverted, a completion reopened and the series' next occurrence it made gone again, a move between lists or places moved back), a task it made is deleted again, a task it deleted is back with its id;
in one commit, "Undo 1a2b3c4: Update garden", and a change of pages and tasks together (a commit made by hand, say) in one commit too.
The commit names what it undid by its hash alone, cut to 7 as a person is shown it (`storage.ShortVersion`), never the store: an undo lands in the store of what it undoes, and a commit names no other repository (`UndoPlan.Message`).
One click and no question: the undo is a change like any other, at the top of the list, and undoing it brings the change back.
The list then says what it did ("Undone: garden as before; the task “Water the beds” as before."), naming three of each kind and counting the rest ("p00, p01, p02 and 22 more deleted again": an import undone takes back thousands, and the sentence goes in the redirect's URL, which a proxy refuses past a few KB).
It says so only while the newest change shown is the reader's own undo (`undoneOnTop`: Zonewiki wrote it in their name, and no one else co-wrote it), as its "undo the undo" is that row's Undo.
A page's History calls it "Undid the change of <time>".

#### Undoing a change of tasks

The tasks a change changed and what they were before it are read from the history only when it is undone (`TasksOfCommit` in `go/internal/tasks/taskundo.go`: its task files, `taskfiles.Store.FileOwner`, at the commit and its first parent, the history's `TextAt`), never to list Changes; a text the history can't give refuses the undo, never read as a file of no tasks; several changes of one task together go back to before the first of them, in the order of the history (`TaskUndoPlan`, `undoOrder`: the latest versions newest first).
Under the task files' lock (after the page lock, before `CommitMu`), each task has to be as the changes left it, alike in its file and kept in the same place (`TaskUndoLocked`), and goes back whole, its history too: the task's History reads as it did before the change, as after the task app's own undo (Undo leaves no trace in `docs/spec/tasks.md`), and the undo is in Changes and in git, with the tasks it put back named (The tasks a commit changed), where it can be undone in its turn.
A task that already is as it was is left; the commit is made by the task store, the pages written before in it (`WriteBothLocked` with them).
No mail goes out for a task given back to someone by an undo.

**A tag's rename changes lists' registries too** (Renaming a tag in `docs/spec/tasks.md`), and its undo puts back the texts it changed there, never the registry: `lists.json` also holds the lists' owners, places and pins, and what others changed since.
What the change did is read from the registry at the commit and at its first parent (`TagSettingsOfCommit`), as the filters and "Tags of a new task" that differ; a registry whose change was anything more than those texts refuses the undo, whatever the commit's subject says ("Change 1a2b3c4 changed more of the lists than a tag's name …"), and so does one the history can't give.
Several changes of one setting go back together to before the first (`TagSettingsUndoPlan`).
Under the task files' lock each text goes into the registry as it is now (`TagSettingsUndoLocked`), where it still is what the change wrote and the user may change that setting today; one they see that already is as it was is left.
A setting changed since, one whose tab or list is gone or has another name, one of two tabs of one name in one set, or one the user may not change refuses the whole undo, in one sentence for all of these, which names no setting.
Pins, order, owners and other tabs changed since are no obstacle, and Changes still offers the undo after them.
The registries are written last, in the undo's one commit, and the undo says how many settings went back ("3 filter tabs or settings for new tasks as before").
Where all spaces share one store, the rename's commit holds the user's own registry too, so another member can't undo it, as they don't see all of it.

#### What can be undone

**What can be undone**, and what the operation refuses otherwise, saying why:

- a change of pages, uploads, tasks, and a tag's name in filter tabs and "Tags of a new task" (one that changed anything else in a list's registry, a task's files or any other file too is not: Undo doesn't put those back; a list is renamed or deleted back by hand); a registry is asked only of a commit whose subject is a tag's rename or merge, or an undo;
- each page, upload and task one its reader sees, each page one they may write (a guide: who writes that guide, Guides in `docs/spec/users.md`; a viewer: none; a change they don't see all of is answered as no change at all, 404, whoever's task, private upload or group's list it touched; so is a commit with no file of its own, an empty one or a merge, which nobody sees anything of), each upload in a place they may upload to (Uploads undone, below);
- each task one they may write back where it was, as any write of tasks asks (`MayUndoTask`): its list still there and theirs to write (`CanWriteList`; while its space's lists can't be read, the undo is refused as any write to them is, 503, never told that the list is gone), or their own Inbox; a task the change made goes only as deleting it goes (who made it, or its space's owners: `MayDeleteTask`, Deleting a task for good in `docs/spec/tasks.md`), which also makes it the one way an assistant takes a task away, and that undoable; a shared task never back into a private place ("a shared task stays shared"); never back into another space, which a move asks first and an undo can't ("The task … was in another space: move it back instead, which asks first."; Moving a task or a list to another space in `docs/spec/tasks.md`);
- several changes only of one space: those of more are refused before anything is planned or written ("These changes are in more than one space: undo the changes of each space by themselves.", `TestAnUndoOfChangesInTwoSpacesIsRefused`), asked only once each is one the reader sees and may undo.
  An undo is so always one commit in one repository, whole or not made.
  Only a server killed while it writes the files of an undo leaves, on git, some of them undone and others not, pages before task files (`TestMoveKilledUndoingALineMadeATaskKeepsTheLine`): the next start leaves the pages so, uncommitted, and says nothing of it (task files it commits, as any left uncommitted).
  A text can then be in no file, a paragraph moved between two pages, say, but it is in the history of both; the undo asked again is refused while such a page isn't committed.
  A tag's rename in several spaces is a change in each, and each is undone by itself.
  A wiki kept whole in the SQLite store refuses the same, by the spaces of the files changed; there one change alone may be of several spaces (a tag's rename), and is undone whole (`TestOnSQLiteAnUndoOfChangesInTwoSpacesIsRefused`);
- no page moved (a rename is undone by renaming back, which asks who may);
  nor either commit of a move between spaces kept in different repositories, told by its `Zone-Move` trailer alone, whatever its files: undone alone, it would leave what moved in both spaces or in neither (The refusal of a move's commit, below); a commit whose `Zone-Move` or `Zone-Step` trailer names no one id is refused too ("… is one part of a change made in several places, and which one can't be read: …"), never undone as one with no mark; a commit marked `Zone-Step` (a part of a tag rename across repositories, or of an undo that 0.10 and before made in several) is undone as any change, in its repository;
- no file the reader sees only in its past (`CanSeeInHistory` but not `CanSeePath`: only a task's files, those of a task not theirs to find there now, deleted for good, moved to another space or not theirs to see; a page's name never, as a page's place in the history is no wider than its place now, `HistoryPlaceOf`): to a reader who sees all of such a commit in Changes it is refused in words ("Change 1a2b3c4 changed the files of a task you don't find there now (deleted, moved to another space, or not yours to see), which Undo doesn't put back."), to one who doesn't it is no change at all, 404, as above;
- among the latest 1,000 commits of the store it was made in (the wiki's when kept whole, its space's when kept per space: `undoWindow`, the commits Changes looks through, read only for the stores of the rows shown or the versions asked, and for a version asked only once the asker sees it), asked directly too ("Change 1a2b3c4 is older than the wiki's latest 1000 changes, too far back for Undo: …"; per space "… than its space's latest 1000 changes …"): what changed since an older one isn't known cheaply, and a page's History restores any version;
- and no page or upload changed again since, by a commit or by what isn't committed yet, and no task changed again since (it isn't as the change left it, by anyone), nor between changes undone together by one not among them: the undo would take that along.
  A file on disk where the newest of the changes deleted the page or upload counts as not committed, also one `.gitignore` hides, which git doesn't name (`UndoPlan.file`); one that can't be looked at (a link, a folder) refuses the undo too.
  The page's History restores any version instead; a task's text is in git;
- and no change to tasks without an id, which only a hand writes into a task file: where those before and after the change differ (one added, edited or removed, their order and file aside), nothing tells which is which, and the whole change stays ("Change 1a2b3c4 changed tasks that have no id, so Zonewiki can't tell which is which: …"); those it left as they were stay as they are;
- nor to a task an owner had twice, before or after it, each copy another (a file edited by hand, a move between two lists that was cut off): refused as well ("Change 1a2b3c4 changed a task that was there twice, each copy another, so Zonewiki can't tell which is which: …", `TestAnUndoIsRefusedWhereADoubledTaskChanged`).

**The refusal of a move's commit** goes by the commit's subject and its files (`movedPartRefusal` in `go/internal/pages/pageopsundo.go`; `TestUndoRefusesEitherPartOfAMove`, `TestUndoMovedPartSaysWhatMoved`):

| The commit | "Change 1a2b3c4@dev …" |
|---|---|
| A page's move | "moved a page: rename it back instead." |
| A folder's, also a part holding only its uploads | "moved the pages of a folder: move them back instead.", as it may have moved into a folder that was there |
| A list's | "moved a list: move it back instead." |
| One that holds task files alone | "moved or changed tasks: move or change them back instead.", as nothing in the commit tells a move of tasks from a change of several |
| A list's delete that moved its tasks | "deleted a list and moved its tasks: make it again and move them back instead." |
| A note appended to a page of another space, either commit | "appended a note to a page: move its text from the page back into a note instead.", true too where the page holds the only copy |
| Pages of a third space that name a moved list | "re-pointed links to a moved list: edit the pages instead." |

The first three say more of a commit that does anything but remove files (the one that put the new copy; a list's old space's too, as it changes the registry), as the move may have stopped with both copies there: "If you still find all that was moved at its old place too, compare the two copies of each page or task and delete only the one you don't want instead."
That is left out only where the move's pairing (`.zone/moves/<id>.json`) is there, which a stopped move has none of, and the asker sees every old name (`moveMayHaveStopped`).
So who doesn't see the old place is told no more than that it may be so, never the place's name, and as they don't find the original there, they aren't led to delete the only copy.

**Changes offers Undo where an undo asked directly goes through**: both ask one function whether the reader may undo the commit, and if not why (`UndoRefusal` in `go/internal/pages/pageopsundo.go`: every rule of the list above but whether the undo would lose anything, for the button `UndoOffers`, for the route and `undo_changes` `UndoChangesOp`), so no row hides an undo the reader could ask for, and no ask goes through that a button wouldn't show for those rules.
What only the attempt knows exactly, a page or a task changed again since, or a task without an id or a doubled one changed, the list says from what it knows (the latest 1,000 commits of the change's store for "changed again"; for tasks the commits' Task trailers, no task file read: a change of tasks is offered when the reader sees each task it names and no later commit among those names one of them or changed one of its task files without naming all it changed; a change that doesn't name every task it changed, a task file edited by hand and committed or a write of more than 20, while no later commit changed its task files, as for a page);
the operation checks again, exactly, so an offer that no longer holds is refused and said ("Not undone. garden was changed again since …", "Not undone. The task “Mow” was changed again since …"), and a change by hand of one task in a file another commit changed since may still be undone asked directly, which the list can't tell without reading the files.
An undo takes a commit back whole, so the buttons go by all the commit's files, whichever of them the list shows (`LogEntry.whole`): a list of a folder or of the watched pages offers a change's Undo where the list of all changes does (an assistant's run is made of the rows the list shows: under a folder, that folder's changes), not for a commit that also changed a page elsewhere its reader doesn't see or may not write, a file Undo doesn't put back, or a page changed again since; and an Undo there takes back what the commit changed elsewhere too (`test_a_filtered_list_offers_undo_where_the_whole_list_does` in `tests/test_changes.py`).
A page's text before the change is the history's `TextAt` of the change's first parent; a change's files are the history's `Change` (a move a removal and an addition, `store.FilesOf`), what changed a page since a log of that file alone (`undoLastOf`, not across moves).
For more than 20 files (`UndoBatch`; an import is thousands) it asks the history once, not a file at a time: one log of the history's versions from the newest to the oldest change undone, with their files, for what changed each file since (`undoFilesSince`), one look at what isn't committed (the history's `Unversioned`); a merge in that range makes it ask file by file, as a log limited to a path reads merges otherwise.
Where the history can't say what changed since, what isn't committed (`Unversioned`, `IsUncommitted` failing: a broken index) or the text before (a damaged object), the undo is refused with nothing written, never read as "nothing changed", "nothing uncommitted" or an empty text, which would write over that text (`PendingUnknown`: git's words in the log alone).
An import of 5,000 notes is undone in about a second so (`tests/bench_import.py`), against 13 s a file at a time.

#### Uploads undone

**An upload is undone like a page**: a file straight in a place's `_assets/` (`main/_assets/`, `~/<user>/home/_assets/`, `<group>/_assets/`: `UploadOf`) that the change added is deleted again, one it replaced or deleted is written back as it was before the change, byte for byte (the history's `CopyAt`: `git cat-file blob`, not the text a page's undo reads, which would make a picture's CR LF a LF).
So a file uploaded by mistake is taken away from Changes, and a change that adds pages and files together (a markdown import, How a page write is made) goes back whole.

- **Who**: whoever sees the file and may upload there (`MayUndoUpload`: the place's rule, as `UploadPlace` asks of an upload; a viewer or a read-only connection none).
  Another user's private file is no change to anyone else, answered as one that isn't there.
- **Changed again since**: as a page, by a commit not among those undone or by what is on disk and not committed; checked again as the undo is applied, and its write rests on the plan's stamp of the file (under the store's lock), so a file uploaded meanwhile isn't overwritten.
- **Memory**: the plan holds no copy of a file: "already as it was" is git's comparison (`SameAt`: the blob ids), the sizes git's (`SizeAt`), and the bytes are streamed from the history as the store writes them (`CopyAt`).
- **Storage**: a file written back asks for room, as an upload does (`CheckRoom`: what it adds over the file there now; refused when the wiki is full, Storage limit in `docs/spec/users.md`); one taken away is counted at once (`ForgetUsage`).
- **Links**: a page that links the file since is left with a link to nothing, as a page linking an undone page is: the undo doesn't look at who links it, which would also say that a page is there.
- **Not undone**: a task's files (`_tasks/files/<id>/_assets/` of its space's folder, which go with their task: an upload to a task is no change Undo takes back, and in the commit of a task's move to another space they go back with the task, `CarriedWith`), a list's registry but for a tag's name in it (Undoing a change of tasks, above), any other file.

This is the history's undo; the editor's Ctrl+Z after pasting a file takes back only the link it put in the text (Undoing an upload in `docs/spec/editor.md`).

#### An assistant's run

**An assistant's run of work together**: the commits an assistant made for one user through one connection (in their name as Zonewiki writes it, Commits in `docs/spec/users.md`: one by hand with their name and another address is no part of it), none more than 30 minutes after the one before (`sessionGap`; other people's commits between them don't end it), are a run.
A run is one space's: what it changed in two spaces at once is two runs, each with its own **Undo all**, as one undo takes back one space's changes (`runOf` in `go/internal/content/changes.go`).
The latest of them offers **Undo all N** when the run can be undone as one: nothing but the run's own commits changed its pages since the first of them, nor its tasks (as for one change, above).
It asks first, saying how many, by which assistant and from when to when; the result is one commit, "Undo 3 changes: …".

## How a page is rendered

### The render pipeline

`viewPage` (`go/internal/web/viewpage.go`) reads `<slug>.md`, `renderMd()` (`go/internal/web/render.go`) converts it to HTML with goldmark (`go/internal/render/markdown.go`), and `page(…, "view.html", …)` renders it into the page (see Templates).
A path with a slug in it is built with `mdtext.PathURL()`, which percent-encodes it, so a file named with a quote, `#` or space still gets a working link that is safe in an attribute.

One goldmark set up with Zonewiki's rules is built per kind (block, inline) and reused from a pool (`mdRenderer` in `go/internal/render/markdown.go`), bound to one render's `Env` at a time;
how headings carry their ids is the renderer's (`Env.HeadingIDs`: `id` on a page, `data-pid` in the search preview, none in task descriptions and comments), not a rewrite of its output.

### Heading ids

**A heading's id is `mdtext.HeadingID`** of its text, the same function a `[[page#Section]]` link's anchor comes from (`SectionAnchor`) and the browser's `headingId` is held to (`tests/test_text_parity.py`):
what is no letter, digit, `_`, `-` or space goes, then the ends are trimmed, so "& more" is `more`.

**Unless it is one of Zonewiki's own ids** (`zonewikiID` in `go/internal/render/elementids.go`): then it gets `user-content-` in front, as an id in a page's raw HTML does (Raw HTML, above), so `## Modal` is `user-content-modal`.
A heading must not stand in for one of Zonewiki's elements: its scripts find them by id (`## Task edit id` ahead of a task list was the field the task dialog saves from), its styles select them (`## Img lightbox` was hidden), and an id is a global (`## Mermaid` was `window.mermaid`).
Zonewiki's ids are those its templates, scripts and styles name, and the globals its scripts read, listed in `zonewikiIDList`; one ending in `-<number>` counts as its first part (a list embedded twice has `tasks-app-2`).
`TestZonewikisIDsAreNoHeadingsIDs` finds them in the source and fails for one missing from the list.
Where a heading's id is needed elsewhere it is asked the same way (`render.HeadingID`, `render.SectionAnchor`): a `[[Page#Modal]]` link, the side column's contents, a search result's or a linked task's section, the chip of a section's tasks.
A `#modal` written by hand still finds the heading (`hashTarget` in `js/util.js`: a heading of the rendered text first, then an element with `user-content-` in front, then Zonewiki's own).

### Section headings and HTML post-processing

Zonewiki's additions to goldmark's output work on the parsed document,
not by regexes over the HTML (`go/internal/render`):

- the `heading` render function wraps each `##`/`###` directly in the page (not one in a quote, a list or a footnote: `sectionHeading`) in `.section-header` with its ✎ link when `renderMd` gets `EditSlug` (the page view;
  numbered as `PageSections` in `go/internal/render/sections.go` cuts sections, from the same parser),
  and adds the chip of the section's tasks from `SectionTasks` to any `##`/`###`;
- `taskDates` turns the task-date comments (`<!--t:… d:…-->`, written by `mdtext.ToggleCheckbox`) into chips;
- `zoneTransformer` handles image widths and `img-block` paragraphs;
- `taskTransformer` gives a list item starting `[ ]`/`[x]` a checkbox; the server ticks the boxes it made, found in the same parse (`taskItems` in `go/internal/render/checkboxes.go`, Checkbox index mapping in `docs/spec/editor.md`).

### Templates

Every view is a Go `html/template` in `go/internal/web/templates` (embedded in the binary) that defines the parts of `layout.html` (head, the dialogs the client code opens, the top bar with the status badges and top actions, and action bar): `body`, and `crumbs`, its breadcrumb in the top bar (empty in a view without one), rendered by `page(w, rq, status, template, title, …)` (`go/internal/web/views.go`).
All templates are one set (`templates`), so a server holds each partial once, not once per view, which took 26 MB; every template's name is therefore its own, a view's parts begin with its file (`{{define "view.html/body"}}`), and `.Shell.Part "body" .` draws the part of the view shown.
The set is escaped as a whole at the start (`parseTemplates`): an error in any template stops it there, and a partial called in several contexts is escaped for each.
What every page's layout shows is a typed `pageShell` (`.Shell`), a view's data a struct embedding `view` (`pageView`, `editView`, `historyListView` …); `page()` takes nothing else.
Templates escape by context; their functions (`funcs`) include `url` (`mdtext.PathURL`) and `dict` (a template's arguments).
HTML that Zonewiki built itself is passed as `template.HTML` (rendered markdown, an excerpt with `<mark>`s), anything else is escaped.
Reusable parts are named templates in `templates/partials/` (`page.html`: the page's frame (`page_frame`, whose parts `frame_title`, `frame_actions`, `frame_main` and `frame_after` the file calling it defines; its data a `pageFrame`, `frameOf`), the ⋯ menu and dialogs, link sections, side columns, meta row; `history.html`; `modules.html`; `icons.html`), which Go code renders with `macro(name, data)` (the breadcrumb, the task list embed).
Markdown-level fragments (task chips, ☑ chips) stay in `go/internal/web/render.go`.

## Client code

No build step and no bundler: the browser loads ES modules as they are.
Every page loads `public/zonewiki.js` (`<script type="module" blocking="render">` in `layout.html`: the first paint waits for it, so what it measures doesn't move on the screen), which imports the modules in `public/js/` and `tasks.js`; each module wires up what it finds on the page.
They share code by `import`, not through `window`:

| Module | Does |
|---|---|
| `js/forms.js` | Imported first: a submit only from a form where Zonewiki puts one (`submitAllowed`: not from a closed `<dialog>`, nor from a form in rendered text, `[data-rendered]`, but Zonewiki's own task lists'; A click submits only a form Zonewiki put there in `docs/spec/security.md`); puts the page's user first into every form posted (Whom a page was opened for there) |
| `js/util.js` | Small shared helpers: `he`, `localDate`, `pasteUrlAsLink`, `continueList`, `openMenu` (every ⋯ menu, the user menu and the spaces': placed, its keys, the focus back) and `buttonMenu` on it for a menu the page brings along, `toast` (every toast is built by it) and `showToast`, `sendJson` (every write that sends JSON), `putTask`, `composing` (a key that is an input method's; its Enter, Escape, Tab and arrows in a field are kept from every handler of the page), `hashTarget`, `pageOfHref`, `askJson`, … |
| `js/icons.js` | The interface's icons and signs (`ICONS`), as `html` markup, hidden from a screen reader; `named(name, label)` is one read by that name, `placeLabel(sign, label)` a place's label after its sign, which the server or the client knows of the place and which is never read out of the label. The server's are the `icon_…` and `sign_…` templates of `partials/icons.html` (`{{template "sign_due" "Due"}}` named) and `place_label`, the stylesheet's `--sign-…` ("Icons" in `style.css`); `tests/test_js_icons.py` keeps the drawings alike and signs written as characters out, but where only text can stand (an `<option>`, a title, a completion) |
| `js/mdtext.js` | The text functions the browser shares with the server (Shared text functions, below) |
| `js/textescape.js` | Text written as markdown text: the visual editor's text writer's escapes, an upload's or a pasted image's link text (no Tiptap) |
| `js/completion.js` | `linkAutocomplete`: `[[`, `[[task:` and `[text](` completion (editor and the task app's task fields); `completionListbox`: the list of every completion, at the caret or under a field |
| `js/chrome.js` | Around the page: the navigation trail's record, a narrow breadcrumb's folders, backlinks chip, a page's right column, the Tasks links' counts (`refreshDueBadge`), the user menu |
| `js/editcopy.js` | The copy of an editor's unsaved text kept in the browser (`copyStore`, A copy kept in the browser in `editor.md`): another user's removed at every page, all at Sign out, none written after it |
| `js/editorcalls.js` | The page editor's calls that post no form (Make task's tasks, Live changes' question), through `sendWrite` |
| `js/pagewrite.js` | `sendWrite`: every write of a page, naming the user it was opened for (Whom a page was opened for in `security.md`); `whyNot`: why one was refused, in the server's words |
| `js/git.js` | Uncommitted badge, Commit buttons, forms that confirm first (`data-confirm`) |
| `js/search.js` | Search modal and its preview, Notes filter, highlights on a page opened from search |
| `js/actions.js` | New note / page / task (`openDefaultTask`, loading a hidden tasks when the page has none; `openNewTask` and `openTaskHere`, a task's dialog on a page), action bar, sharing mode |
| `js/sharing.js` | `sharingOn`: whether the page is in sharing mode, and its cookie's name; it imports nothing, so any module may ask it |
| `js/followsharing.js` | Sharing mode turned on in another tab: this one shows the bar and reloads, once a reload can lose nothing (The other tabs in `navigation.md`) |
| `js/unsaved.js` | What a page would lose: `asksToLeave` (the browser would ask before leaving), `mayLose` (a reload could lose anything typed or on its way), `askBefore` (a module says what only it knows) |
| `js/tasklist.js` | The editor's Task list button (`taskListDialog`): the list settings dialog (`js/tasksettings.js`) writing or changing a `[[tasks: …]]` in the text |
| `js/pagemenu.js` | The page's ⋯ menu and its dialogs (rename, move to wiki, append, share link, delete), and Revoke under a space's Manage… |
| `js/discuss.js` | Discuss…: a task that links to the page or a section, with the selection as a quote; a page's linked tasks in their dialog on the page, and its Linked tasks kept current |
| `js/navedit.js` | The sidebar's edit mode, of spaces and of lists: ticks, dragging and the arrows, Done and Esc; the queue its changes go through, and drawing their answers |
| `js/listsrow.js` | The task lists around the page: the Tasks page's row (More: closing, its filter), the sidebar's lists and their edit mode's writes; lists new to this browser, and dragging the pills into another order; draws them again when a list is pinned or made on the page (`zone:list-made`) |
| `js/sidebar.js` | The sidebar's button: collapsing it, opening it over the page (Collapsing the sidebar in `navigation.md`); folding its sections (Sections and folding, there) |
| `js/shortcuts.js` | Keyboard shortcuts |
| `js/mdedit.js` | `markdownEditor`: the markdown helpers of the editor and the task app's task description (formatting bar, completion, snippets, lists, uploads) |
| `js/surface-markdown.js` | `markdownSurface`: a markdown field behind the editor surface's interface (The editor surface in `editor.md`), over `markdownEditor` |
| `js/placepills.js` | `layPills`: the pills with the other editors' names beside their lines, both surfaces' (Where the others are in `editor.md`) |
| `js/editor.js` | The editor: auto-save, preview, Enter on a wikilink, Make task, the text saved before Rename… or Delete…; which surface is live, the switch, the visual editor's `actions` |
| `js/place.js` | The reader's place between a page's view and its editor (The reader's place in `editor.md`) |
| `js/edittoc.js` | The editor's live contents in the right column (The contents while editing in `editor.md`) |
| `js/visual/surface.js` | `visualSurface`: the visual editor, Tiptap behind the editor surface's interface (The visual surface in `editor.md`); imported by `js/editor.js` only when a page opens in visual or the switch is pressed |
| `js/visual/blocks.js` | The page cut into its top-level blocks, each keeping its source; what is a box kept as written (`rawKind`); `CantRead` (pure, no Tiptap) |
| `js/visual/nodes.js` | The schema: StarterKit's nodes written as they were written, the wikilink chip, chips and boxes kept as written, the text writer's escapes, the paste marks |
| `js/visual/toolbar.js` | `visualToolbar`: the toolbar and the phone bar; `escapeThenTab` (The visual editor's toolbar in `editor.md`) |
| `js/visual/linkdialog.js`, `js/visual/complete.js` | The link dialog (`Ctrl+K`) and completion (`[[`, `[[task:`, `@`, `:emoji`) on `js/completion.js`'s data and list |
| `js/visual/uploads.js` | Files pasted, dropped or attached: a placeholder chip, then the link, through `uploadFile` (`js/uploads.js`) |
| `js/visual/ticks.js` | A task item's tick stamped (`<!--d:…-->`) in the same transaction, as `toggleCheckboxText` does |
| `js/visual/frontform.js` | The frontmatter's form (tags, TL;DR), writing only the key's lines |
| `js/visual/places.js` | `visualPlaces`: the visual surface's `caretLine` and `showPlaces`, a markdown line to the block it is shown in (Where the others are in `editor.md`) |
| `js/visual/paste.js` | The paste gate: clipboard HTML cleaned, office HTML made plain, images (The visual editor's paste in `editor.md`) |
| `js/visual/htmltext.js` | `htmlHasText`: whether a clipboard's HTML has text, asked by the paste gate and the uploads |
| `js/page.js` | Page view: checkboxes, `[[task:…]]` chips, sortable tables, syntax highlighting |
| `js/figures.js` | `renderFigures`: math (KaTeX) and Mermaid diagrams, loading each library on first use (Math and diagrams) |
| `js/enlarge.js` | An image or a diagram opened over the window, zoomed and dragged (`enlargeable`, `openEnlarged`; Enlarging an image or a diagram) |
| `js/htmlfile.js` | An uploaded HTML file's frame: scaled to the column (An HTML file on a page) |
| `js/linkcard.js` | A link's preview card in a page's text |
| `js/fold.js` | Folding a page view's sections (`foldAll`, `revealElement`) |
| `js/present.js` | Presentation mode |
| `js/admin.js` | The admin page's Remove dialog, and the question before a Save that takes someone out of a group (Managing users in `users.md`) |
| `js/namepick.js` | Fields that take users or groups (`data-pick`): those there are, as pills (A group of your own in `users.md`) |
| `js/helptip.js` | The ? beside a label or heading: opened by hover, placed beside its button (The settings pages in `navigation.md`) |
| `js/copyline.js` | Lines to copy (`.copy-line`: Connect an assistant's address, token and commands): shows each one's Copy button and copies its text (`copyText`) |
| `js/notifications.js` | Settings, Notifications: a box saved as it is ticked, and the question before a typed address goes (Notifications in `users.md`) |
| `js/assistant.js` | Connect an assistant: a connection's Change… in a dialog (the row's `<details>` without JavaScript), its password field shown only while a choice gives the connection more (Change what a connection may do and see in `mcp.md`) |
| `js/importform.js` | Import pages: the upload sent with its progress, a refusal said in the form; a zip over upload-max said so under the field as it is chosen, and not sent; Import and Cancel busy while they run (Importing pages in `editor.md`) |
| `js/taskutil.js` | What `tasks.js`'s task apps use that holds no state of an app's own (The task app's helpers, below) |
| `js/tasknames.js` | A task's name (`<id>@<space>`) after a move to another space made on this page, which what the page holds of the task takes; no DOM, so Node runs it (`tests/test_task_names.py`) |
| `js/tasklistrules.js` | The task lists' rules (`listRules`): who sees and writes a list's tasks, and what the list is called; no DOM, so Node runs it (`tests/test_task_list_rules.py`) |
| `js/tasktexts.js` | Task descriptions and comments rendered as pages are, for every task app on the page (`renderTexts`, `renderedHtml`, `textsOf`; `highlightIn`: their code highlighted in place, the server's HTML kept as it came) |
| `tasks.js`, `tasks-core.js` | The task app (exports `initTaskApps`, `openTasksEdit`) and its pure logic (`TasksCore`; The task app's modules, below) |
| `js/taskdata.js`, `js/taskview.js`, `js/taskorder.js`, `js/tasktabs.js`, `js/taskchips.js`, `js/taskrender.js`, `js/tasknotes.js`, `js/taskcomments.js`, `js/taskdates.js`, `js/taskquick.js`, `js/taskfields.js`, `js/tasklistfield.js`, `js/taskedit.js`, `js/taskmerge.js`, `js/taskdialog.js`, `js/taskpanel.js`, `js/taskselect.js`, `js/taskmenu.js`, `js/taskkeys.js`, `js/taskdnd.js`, `js/tasktouch.js`, `js/tasksettings.js`, `js/taskeditabs.js`, `js/taskfit.js`, `js/taskrows.js` | The task app's parts, each `initTask…(app)` (The task app's modules, below) |
| `js/datepicker.js` | The task app's calendar popup (`openDatePicker`) and `swallowNextClick` |

### Shared text functions

`js/mdtext.js` holds the text functions the browser shares with the server, most the copy of a Go one: `toSlug`, `headingId`, `splitWikilink`/`wikilinkHref`, `queryWords`, `mathFence`, `opensCodeFence`, `toggleCheckboxText` (`mdtext.ToggleCheckbox`), and `taskCheckboxOffsets`, the browser's own count by lines for a card's subtasks.
No DOM and no imports, so Node runs them: `tests/test_text_parity.py` holds them to the answers in `go/testdata/golden.json.gz`, which the Go functions are held to too (the checkboxes' and the ticks' answers are the browser's alone).

### The task app's helpers

- `js/taskutil.js`: date formatting and classes (`formatDate`, `shortDate`, `dueDateClass`, `todayStr`), `DATES`/`LOCALE`, notices and the toast's place, making a new list (`newListForm`, `makeList`), the tag autocomplete (`attachTagAc`) and `#` words at the caret, links in a title (`linkifyTitle`, `plainTitle`), comment stamps.
- `js/tasktexts.js`: the HTML the server made of each text (`POST /api/render-notes`), kept per text and fetched once (`renderTexts`, `renderedHtml`, `textsOf`).

### The task app's modules

`tasks.js`: `initTasksInstance` puts one task app together (its elements, the state its parts share, what the embed and the address say it shows, the list's own listeners) and starts its parts.
`tasks-core.js`: its pure logic (`TasksCore`, also run by the Node tests: dates, orders, the filter, what a tab shows, the Plan board's sections, the quick-add shorthand, what becomes of the edit form when its task changes: `formOf`, `mergeOpened`, which nothing calls yet).

The parts, each `initTask…(app)`, called by `initTasksInstance` for each task app:

| Part | Does |
|---|---|
| `taskdata` | the tasks read and written through `/api/tasks` with the Undo toast |
| `taskview` | how the list is shown (folds, sort, grouping), the address that holds it, and a line's expansion |
| `taskorder` | the manual order and its sections |
| `tasktabs` | the tabs and the filter field |
| `taskchips` | tags typed as chips |
| `taskrender` | drawing the list (`render`: one function per kind of view, the cards' handlers wired after) |
| `tasknotes` | the edit modal's Description field: its preview, and the task its files are for |
| `taskcomments` | the edit modal's history, followers and comments |
| `taskdates` | the edit modal's dates, its repeat and the fields shown when asked for |
| `taskquick` | the edit modal's quick-add shorthand, and several new tasks at once |
| `taskfields` | the edit modal's fields filled and read, with Title, Tags, Assignee and Importance its own |
| `tasklistfield` | the edit modal's List field, New list… and the lines that say who sees the task |
| `taskedit` | editing a task: opening the form, saving, what a refused save had typed; what a host of the form gives is at its head |
| `taskmerge` | a task changed from outside while the panel shows it: merged into the form, or asked about at its foot |
| `taskdialog` | the dialog the form stands in, its host: shown, closed, Cancel and Esc |
| `taskpanel` | the panel beside the list on the Tasks page, the form's other host: the selected task's details, edited there, and the question before another task takes it |
| `taskselect` | selection and the selection bar with bulk tags |
| `taskmenu` | the ⋯ menus and confirmations |
| `taskkeys` | the keys |
| `taskdnd` | drag and drop with the mouse |
| `tasktouch` | touch gestures |
| `tasksettings` | the settings dialog |
| `taskeditabs` | saving and editing tabs, and a tab's menu |
| `taskfit` | the header as it fits its width: what gives way so it stays one line, the tabs under More ▾ |
| `taskrows` | a wide list's rows, measured: one column for the names, the tags beside the title or all of them under it |

`app` holds what a part uses of the app (its elements and functions, as getters what is set later or changes), `app.st` the state the parts share (`st.tasks`, `st.activeView`, `st.selectedIds` …); what one part alone uses stays its own variable.
What the parts know of the task being edited is on its opening, a new object each time the form opens on a task:
`app.opening()` while its host shows it, else null; `app.lastOpening()` the same object once closed too.
Openings are told apart by identity, not by the task's id.
A part's functions go back into `app` for the others.
`tests/test_task_app_wiring.py` reads the sources: every `app.name` a part uses is put on `app` by `tasks.js` or returned by a part, and by one of them only.

## Styling guidelines

Read this before changing `public/style.css`, `public/tasks.css`, `public/dark.css` or a page's look (Styling in `AGENTS.md` is the short form).

- Widths: a page's text at most 42rem (`--text-w`) on a sheet of 48rem (`--sheet-w`), centred; code, tables and images may go wider (Middle: the text in `docs/spec/routes.md`).
- `--nav-w` on `:root` is the width of the sidebar at the window's left (The sidebar in `docs/spec/navigation.md`), `0px` where there is none; `body` is padded by it.
  What is fixed at the window's centre (the selection bar, the undo toast, the search's bar from 641px) goes by it: `left: calc(50% + var(--nav-w) / 2)`, in a page's column too, as a fixed element is placed by the window there (measured in Chromium 153 and Firefox 155).
- A page's own text (`article.page-content[data-rendered]`, the visual editor, the preview) is 16px / 1.6 on every screen and on paper, set in one rule; its lists, quotes and callouts set no size of their own.
  `.page-content` without `data-rendered` is around other views' content too, and a task list in a page has the tasks' 14px.
- Font: system font stack (`-apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`), 16px on every screen (phones too), line height 1.6.
- Headings in pages: `#` 30px, `##` 22px and `###` 18px in the serif, `####` 16px and `#####` 14px in the sans, all 600; size, space and a thin line (`--border`) under each `##` set sections apart; other headings have none, nor a slide's, and a folded section has its wavy line in its place.
- Tables: 14px, the header row a step smaller and muted; lines only under rows.
- Monospace: `"JetBrains Mono", "Fira Code", monospace`.
- **Light and dark**: as the device (`prefers-color-scheme`), or as chosen for this browser under Settings, Appearance (`/appearance`, `go/internal/web/appearance.go`: **Automatic**, **Light**, **Dark**).
  - The dark values and rules are in one file, `dark.css`, with no media query in it; `layout.html` links it last, and the highlight.js themes, with the `media` the server writes (`themeMedia`): Automatic `screen and (prefers-color-scheme: dark)`, Dark `screen`, Light doesn't link the dark ones at all.
    So no script changes a page, and none flashes in the other colours as it loads; the browser's own parts (scrollbars, unticked boxes, lists of options) follow by `color-scheme`.
  - The choice is the cookie `zone-theme` (The preference cookies in `docs/spec/security.md`), `light` or `dark`, any other value being Automatic, which clears it; the login page and a public wiki's pages follow it too.
    A page already open in another tab follows when it is next loaded.
  - A script that needs to know asks `<html data-theme>` first (absent on Automatic), then the device, as `js/figures.js` does.
  - Tests: `go/internal/web/appearance_test.go`, in a browser `tests/e2e/test_appearance.py`.
- What has the `hidden` attribute isn't shown, whatever `display` its class sets: one rule under Reset in `style.css`, so a component needs none of its own.
  Folded sections (`until-found`) stay for find in page, and the sidebar's button and the way back to the top keep their room (`visibility`).
- Colours, text sizes and corners are variables at the top of `style.css` (Variables), which `tasks.css` uses too (`dark.css` has their dark values): a rule takes one instead of a value of its own.
  - A colour is named for what it says (`--overdue`, `--error-bg`, `--diff-add-text`), its dark value in `dark.css`, so a rule needs a dark twin only where more than the colour differs.
    The sheet sets `--bg` anew for what is inside it; a variable in `:root` made of another (`--error-text`) keeps the page's value there.
  - The look, light and dark: warm paper with a white sheet, and a petrol ground with a lighter petrol sheet; the accent is a deep green on the first, a light mint on the second.
    So what stands on the accent (`--btn-primary` is the same colour, a filled button's ground) takes `--btn-primary-fg` or `--bg`, white or paper in light and dark ink in dark, never `white`.
  - `--bg` is the page's ground, `--nav-bg` a sidebar's and the phone's bar, `--surface` the sheet, dialogs and menus, `--field` a field's and a quiet button's, `--code-bg` code's.
    In dark `--field`, `--picked`, `--row-picked`, `--border` and the notices' grounds are see-through: what floats over text needs `--surface` under it.
  - A button and what one types into or picks from have the frame `--control-border`, 2:1 against the sheet and the field; cards and the lines between things have the fainter `--border`, the rows of a task list the faintest, `--divider`. A field inside a framed box (`.chip-input`, `.pick`, `.task-prop`) has neither frame nor ground.
    All of them have one look, one rule under Fields in `style.css` that any class goes before: a new form says only how wide its fields are.
  - Three shadows: `--sheet-shadow`, `--btn-primary-shadow` under a filled button, and `--float-shadow` for what floats (menus, dialogs, toasts), with a light edge in dark, where a shadow alone doesn't show; `--shadow` lifts a card under the pointer.
    Print has none.
  - Highlighted code has Zonewiki's colours (`--code-keyword` and its neighbours), laid over the vendored themes', whose light one is too faint on `--code-bg`.
  - A callout's ground is `--callout-tint` of its colour.
  - A filled button (`.btn-primary`) is a view's one main action, and a dialog is a view of its own.
    A form inside a view that has its main action, forms of equal weight (the admin page's Wiki tab), a row's button and a filter's are plain `.btn`.
  - A button is 34px high (`--control-h`; 36px on a phone), a link as a button (`.btn`) and a field beside one too, with its words in the middle; the small ones (`.btn-sm`, `.btn-small`) are as high as their text.
  - What is chosen (a tab, a chip, a switch, a day) stands on `--picked` in `--fg` at 600, what is under the pointer on `--btn-bg`, and keyboard focus is a 2px outline in the accent, never a ground alone.
    On a filled button, where that can't be seen, it is inside, in `--btn-primary-fg` (under Reset in `style.css`).
  - In high contrast (`forced-colors`) grounds don't show: what is chosen has a frame (another one with the focus on it), and an icon drawn as a mask the text's colour (High contrast in `style.css`: a new one of either is added there).
  - Text has a contrast of 4.5:1 on every ground it stands on, signs and focus 3:1, light and dark, so muted text is `--muted`, not an opacity.
    An opacity is for a disabled control, what is dragged or fading out, and signs; the task rows and the read rows of Updates still have thinner ones, named in the test's list.
  - Six text sizes, `--text-xs` 13px, `-s` 14px, `-m` 16px, `-l` 18px, `-xl` 24px and `-xxl` 30px; four corners, `--radius-s` 4px for marks and chips, `-m` 8px for controls, `-l` 12px for dialogs, `-xl` 18px for the sheet, and `-round`.
    Sizes in `em` and `50%` stay in their rules; a phone's bottom bar has two smaller sizes (`--text-tab`, `--text-tab-count`).
  - `--text-input` is what one types into: 14px, in a dialog and a form of its own (Sign in, New page) 16px, and 16px everywhere on a phone and under a finger, or iOS zooms the page on focus.
  - `tests/test_look.py` checks the steps, the ink and the focus ring on what the accent fills, the fields' frames, that every `var()` in the stylesheets names a defined variable, that every `opacity` is on its list, and the contrast of the pairs it lists; each exception is there with its reason.
    `tests/e2e/test_controls.py` checks the green buttons view by view, what is chosen, in high contrast too, and the controls' heights.
    It doesn't find a pair by itself: a new text colour or ground is added to its pairs, and a colour written out in a rule is checked by eye.
- The modules, Search, the bell and the user button are in the sidebar on desktop, a strip of icons below 1024px, the Sharing chip at the top right (new notes and tasks from the keyboard, `c n` / `c t`), a bottom tab bar on phones (see Modules in `docs/spec/navigation.md`).
- Big screens (≥1260px): page views get a right column, the TOC above the links (see Side columns in `docs/spec/routes.md`); the text keeps its width.
  The Tasks page has a task's details there instead, from 60rem of room (The details beside the list in `docs/spec/tasks.md`); its lists stand in the sidebar (The lists in the sidebar in `docs/spec/tasks.md`).
- No external CSS frameworks — keep `style.css`, `tasks.css` (the task app's) and `dark.css` self-contained.
- The settings and admin pages share one look (`.sheet.settings`; One look in `docs/spec/navigation.md`): a new one takes the class, three sizes of text, and help of a sentence or two with the rest in the manual.
- Mobile breakpoint at `640px`: page content readable, tables/pre scroll horizontally, larger touch targets.
  The editor is fully usable on phones (Mobile editor in `docs/spec/editor.md`).
