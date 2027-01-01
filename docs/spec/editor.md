# Editor

Part of Zonewiki's spec (see `AGENTS.md` for the index).

The in-browser editor, as a user meets it: opening it, saving (auto-save and Done), the formatting bar, the smart helpers (completion, emoji, lists, snippets, the task list dialog, checkboxes), section editing, renaming a page, pasting and dropping files, importing a folder of notes (an Obsidian vault), the editor on a phone, and several editors on one page (merge on save, conflicts).
How it works comes last: saves in order, the code the task app shares, the editor surface, the visual editor (its surface, toolbar, paste and uploads), section saves, the checkbox index.

## Opening the editor

`/edit/<slug>` shows the page in its view's frame (`page_frame` in `partials/page.html`, the view's `pageFrame` from `frameLinked`): the top bar, the breadcrumb (ending in **Edit**, or the section's **§ n**), the card with the page's title row, and the right column.
Only the card's page is the editor: the editor's bar first (the formatting bar or the visual editor's toolbar, with Done and ⋯; The editor's bar, below), then the file row, the title and the `<textarea>` (or the visual editor).
Clicking Edit moves nothing on the page but by the bar's row; it makes the text editable.
Colour says it is the editor, and moves nothing either: the card has a ring in the accent (its border and a 1px shadow inside it, no box changed, not in print), the editor's bar is a band tinted with the accent on the card's colour (`--edit-tint`; on a phone on the page's), so the sign stays in sight while the text scrolls.
A phone has no card: a 3px line in the accent is fixed at the window's top (below a wiki notice; sharing mode's amber bar takes its place while it is on).
`tests/e2e/test_visual_page_styles.py` holds the look, and that the view has none of it.

- The textarea receives focus automatically on page load.
- It preserves tabs and disables spell-check.
- **It is as tall as its text** (`field-sizing: content`; where a browser lacks it, `js/editor.js` fits it with the surface's `fit`), at least 60% of the window, and the window scrolls, as on the view.
  The site's top bar and the editor's bar under it stay where they are while the editor is open and the text scrolls by under them: nothing at the editor's top moves, on a phone as on a wide screen.
- **Room under the page**, in either editor: the window's height less 22rem (the card's bottom margin, which stands for the page's own room at its foot; a preview stacked under the card takes it instead; none in print). Scrolled to its end, the text's last line or two stay in sight under the bars; on a phone held sideways the room is small or none. As a code editor scrolls past the end, it lets the window scroll by what a change landing above the line being read moved, on a page shorter than the window too, so the line is held for most changes (What holds when a change lands, rule 3); a change taller than the room, on a page that ends within the editor's 60% minimum, still moves it by the rest. It is outside the card: a click in it reaches no editor. A sticky column beside the card (the right column, the preview beside the text) stays in the window scrolled into it.
- **The title in place**: a whole page whose text starts with its `# ` title (after frontmatter and blank lines; `mdtext.TitleFirst`, the frame's `TitleInText`) has no `h1` in the frame; a chat page (frontmatter `chat: true`, always in markdown) keeps it.
  The visual editor's first H1 is the title, set as the view's (`.page-header h1`'s font and size) in the view's title's box, its end kept as free as the view's: on a phone the buttons' room (`--head-actions-w`), wider the room the view's copy-link icon takes at its end, so a title breaks at the same word.
  The editor's bar comes first, and the file row, the title and the text are lower than the view has them by what the bar takes (the file row close under the bar, where the view has it at the card's top edge).
  With frontmatter the visual editor's frontmatter box comes next, under the bar, and the title one box lower: closed, as it opens, it is one line; opened, a box.
  The frame has no header then (the buttons are in the bar).
  The editor has no meta row: the frontmatter's tags and tldr are the text's, shown and changed there, and "Changed …" is in the file row.
  In markdown the title is the textarea's first line; with frontmatter, its first line after the frontmatter, which comes first.
  A section (`?section=`), a new page and a text that doesn't start with its title keep the frame's `h1`.
  `tests/e2e/test_visual_page_styles.py` holds the file row, the title's box and the first paragraph where the view has them (lower by the bar), at 1440px and on a phone.
- **The file row** (who sees the page and when it changed; The file row in `docs/spec/rendering.md`) is the saved page's, read-only: who sees it as the view shows it, and at its end "Changed …", as in the view but without Commit: the frame's, between the editor's bar and the title in markdown and in visual alike, out in the card's corners on a wide screen.
  It is outside the editable element, so it is never part of the text, never saved and no stop for the caret.
  A section's and a new page's editor show who sees the page alone. A new page's banners, a note and the hints come under it.
- **The right column** has the saved page's backlinks, linked tasks, related pages, links and files as the view has them, a new page none; above them it lists the text's own `##` and `###` headings (The contents while editing, below), not the saved page's, which would lead nowhere in the editor.
- **The reader's place**: Edit (clicked, or `e`) keeps the first block of the article that starts below the bars (the site's top bar and, in the editor, the editor's bar), its text and how far below them it is, and the editor, once its surface is there, scrolls the block of the same text to the same place, the caret at its start; leaving a whole page's editor (Done, `Ctrl+S`, or any other way) keeps its place the same way for the view opened from it.
  A block is matched by its letters and digits (`blockPrint`: the view's ✎ and marks, the visual editor's chips and markdown's markup differ), the one nearest its number among the page's blocks where several match exactly, else one whose first letters match within three blocks of it; the view's blocks are its article's, the editor's those after the frontmatter and the title (the view shows them elsewhere; markdown's by `markdownBlocks` in `js/mdtext.js`, measured in a mirror of the field, `textCoords`).
  With no match (the block deleted or changed at its start) the page opens at its top, as it does from the top of a page, which drops a place kept before. A scroll, key or click in the editor before its surface is there (a slow visual editor) drops it too, so nothing moves under the user.
  Kept for the browser's tab (`sessionStorage`, `js/place.js`), for one page and one way, taken once and for a minute, and one not as kept there is none; the view takes it only when it was opened from its editor and not at a `#anchor` or a search's highlight. A section's editor has its own (Back where the reader was).
- **The contents while editing** (`js/edittoc.js`): from 1260px wide, the right column lists the text's top-level `##` and `###` headings and setext (`---`) ones as the view's does (the same markup and labels, from three headings on), made again 300ms after the text last changed and when the surface or the field's width does (F2; the same headings keep their links, which only learn the new places), and not while the column isn't shown; a click scrolls the editor to the heading under the bars, puts the caret there (the focus stays on the list, as on the view) and puts nothing in the URL, and `js/chrome.js` marks the one being read.
  The view's list comes from the server with the page (`railToc`); the editor's follows the text typed, which only the browser has. With markdown's preview shown the column's place is the preview's.
  There, and below 1260px, the icon **On this page** in the editor's bar opens the list as a menu, on a phone the first entry of the ⋯ (On this page, as a menu, in `docs/spec/routes.md`). It is made as it opens; a choice puts the focus in the text at the heading, but not on touch, where the keyboard would come up.
- **The live preview** updates as the user types (debounced, ~300ms) by calling `POST /api/preview`, which returns rendered HTML.
  It is a grid child after the card (`.preview-pane`, `frame_after` in `edit.html`), shown at first from a 1000px window in markdown, F2 toggling it.
  A page opening in the visual editor shows it only once in markdown (a switch, a fallback), never while the visual editor loads.
  From 1000px wide, shown, it takes the column's place: the card keeps its width and the preview fills the rest, sticking to the window's top (below a wiki notice, as the editor's bar does) and scrolling on its own; its text and task lists keep the reading width (42rem), wide tables, code blocks and images alone in a paragraph use the rest.
  The card and the preview's text stand as one group in the middle of what the sidebar leaves, the top bar as wide as the group (`--pair-w`, `--pair-side` in `style.css`); in a window without room to spare they fill it.
  It follows the window's scroll over the text (the markdown surface's `scrollRatio` and `onScroll`) and the caret's block.
  Narrower, it stacks under the card.
- **The editor's bar** (`.edit-bar`, the card's first thing in `page_frame`): **Done** and **⋯**, as wide and as tall as the view's Edit and ⋯, the unsaved dot between them, and the formatting bar or the visual editor's toolbar.
  On a wide screen (wider than 640px) it is a band that is the card's top edge: from side to side inside the ring, the card's top corners its own, a rule under it, the formatting bar or the toolbar from its start, Done and ⋯ at its end.
  It sticks where it is, under the site's top bar and the gap after it, so Done is in reach however far the text has scrolled, and the card's top edge stays in sight: the bar draws the ring's top and corners itself and covers the gap above it in the page's colour, the card's own top having scrolled away under them; the title, the row under it, a notice and the text come below it, and a line typed on stops below it (the root's `scroll-padding-top`, `--edit-bar-h`).
  On a phone it is the same band, without a card: it reaches the screen's sides and sticks right under the site's top bar, the formatting bar or the toolbar alone in it, scrolling sideways. Preview (markdown), Done and ⋯ are in the top bar's row above it, at its end, where the bell and the menu's button are otherwise (hidden while the editor is open, their room the buttons'): they are the bar's own in the page, fixed in that row (the top bar is stuck there), so Done stays in reach in the preview under the text too, where the editor's bar has scrolled away; the note of a merge shows under the editor's bar. Done is a check mark there and Preview an eye, each as wide as ⋯ (2.75rem), named for a screen reader (`aria-label`); a wide screen's Done keeps its word.
  Where a phone's keyboard moves what is seen of the page without scrolling it (iOS Safari, which doesn't resize the page for the keyboard), both rows stick that far down the window instead (`--edit-bar-shift` on the root, from `visualViewport.offsetTop`, `js/editor.js`; `--bars-top` takes it), so they stay at the top of what is seen; it is their `top`, not a transform, so the style menu in the bar stays placed in the window.
  The formatting bar is in the bar in the page as served; `js/editor.js` puts the visual editor's toolbar there when that editor is made.
  The title (the view's `h1`, the frame's or the editor's first H1) has the sheet's whole width, and on a phone keeps the view's buttons' room free at its end (`--head-actions-w`), the same in both, so a title wraps the same. There is no Cancel button.
  Who sees the page is said in the row above the title, in the editor as in the view.
- **The ⋯ menu** is the page's own (`page_menu`, with `Editing`), holding only what the editor does: the switch, one item naming the other editor ("Edit visually" or "Edit as markdown", `#editor-switch-item`; Choosing the editor, below), and for a whole page that is there and may be moved (not a section, a new page, the home page, or a visitor's) **Rename…** and **Delete…**.
  They open the view's own dialogs (`#page-rename-dialog`, `#page-delete-dialog`); the rename's form says `from=edit`, so a question or a refusal comes back to the editor with the dialog open, and a cancel leaves the editor as it was.
  **The text goes first**: either dialog's form, sent, waits for the uploads and saves the text (`/api/save`) before it is posted, so a rename takes the text along and a delete can be undone with it from history (Deleted Pages); a text not saved (the conflict banner, markers left, a save that failed) keeps the editor, the dialog closed, the note above the text saying why.
  Ctrl+Delete deletes a word in the text, never the page: the view's shortcut is off in the editor.
- The task list dialog and the hidden task app for Make task come after the frame, not in the card (fixed popups must not sit in `.page-col`, a size container on a wide screen).

## Choosing the editor

A page opens in the markdown editor or the visual one.
Which: the one the user last switched to with the editor's switch, else the wiki's default, which an admin sets on the Admin page's Wiki tab (`editor` in the settings file, The wiki's keys in `docs/spec/users.md`), else markdown.

- **A choice is the user's own**: the switch keeps it (`POST /api/editor-choice`) in their watch file (How watching works in `docs/spec/navigation.md`), no commit, nothing of the wiki; a name is taken from the session alone.
  The editor's page says what it opens in and whether the switch may keep it (`data-editor`, `data-editor-remember` on `#editor-textarea`), and the embeds' kinds the visual editor keeps as they are (`data-embed-kinds`).
- **A public wiki's visitor** edits in the wiki's default and may switch for the page, but keeps nothing: the page has no `data-editor-remember`, and the route sends a visitor to `/login`; no watch file is made for them, whatever a file of `_visitor` says.
- **A viewer** edits nothing shared, and keeps no choice (403, `viewerGate`).
- **What fails goes to the default**: a watch file that can't be read opens the default and refuses the choice (500, the file left as it is); a value in it that is no editor is none, and is kept as it is until the next choice; a settings value that is no editor is the file's error, so the settings before stay in effect.
- The switch takes only a 204 as kept: a redirect followed to `/login` is no answer.

**In the browser** (`js/editor.js`, under Choosing the editor):

- The markdown editor is always made, as before; when the page opens in visual, `js/visual/surface.js` is imported (the textarea and the formatting bar keep their room but are not shown until it has loaded, so no markdown flashes by; the textarea is see-through and still holds the focus, so what is typed meanwhile reaches the visual editor; they show once the page is settled in markdown after all, or after 5s where a slow load hasn't settled it by then), given the markdown editor's text, and shown in its place.
  `#editor-form` says which editor is live (`data-surface="visual"` or `"markdown"`).
- **The switch**: one item of the ⋯ menu in the editor's bar, the same in both editors and on every screen (`#editor-switch-item`), naming the other editor: "Edit visually" or "Edit as markdown".
  It names the other of the editor asked for until that one is shown: the last press, or the visual editor a page opens in while it loads. So while a page that opens in visual still loads it, the item is "Edit as markdown": pressing it keeps the page in markdown, as the user's choice (kept as below).
  The visual editor is loaded once, however often it is asked for while it loads; after it failed to load, the next press tries again (the browser may keep the failed import until the page is loaded again: the note then shows again).
  The last press wins: a swap still waiting (for the visual editor to load, or for uploads to be in) is dropped when another press came after it.
  Without the script the item isn't shown (the ⋯ opens nothing then, as on the view).
  The switch to markdown waits for any upload to be in.
  It hands the text over as it is, byte for byte, so the unsaved dot stays as it was.
  Where the page has `data-editor-remember`, the switch keeps the choice (`POST /api/editor-choice`, `redirect: 'manual'`); anything but a 204 (a 500, a 403, a redirect to `/login`) keeps the swap for this page only, and a note says the choice wasn't remembered. Without it (a visitor) nothing is posted.
- **Markdown instead**, a note above the editor (`#editor-note`, `role=status`) saying why: the visual editor can't show the page's text safely (its `setText` threw), a chat page (frontmatter `chat: true`), or the visual editor didn't load.
  Merge by hand (the conflict banner, or changes left here) is done in markdown: it swaps first, with a note; pressed while the visual editor is still loading, the page stays in markdown with the same note.
  A swap the editor makes itself is never kept as the user's choice.
- **In visual**, the formatting bar, the preview and the phone's Preview button are hidden, and F2 does nothing; a section's edit shows the section, as in markdown.
  The editor's own buttons reach the visual toolbar as its `actions` (`js/editor.js`): Attach, Make task (the selected text, or a line per block the selection touches; a list item keeps its kind of item, so a checklist item keeps its box beside the task's chip), and Task list (the list settings dialog over the caret's block: a `[[tasks: …]]` box selected is changed, else a new box goes after the block).
  Enter on a selected wikilink chip follows it after saving, as Enter inside a `[[wikilink]]` does in markdown; with the caret after the chip Enter splits the line. A text the visual editor can’t write, or a save refused or failed, is not followed (in either editor): the Not saved banner shows, or a conflict’s.
- **The frontmatter** opens closed: a muted line saying what it holds (**▸ Properties: 2 tags, TL;DR, other keys**, each part when it has it; `frontSummary`), a button with `aria-expanded`.
  The text put into the editor (opening, the switch from markdown) has its selection at the start of the text block after the box (the title; `setText` in `js/visual/surface.js`), the box selected only where no text follows it (a page of only frontmatter, or one followed by boxes).
  While the box is the selected node (that, the arrow up into it, a click on its edge), text typed, composed by an input method or pasted goes into a paragraph after it (a new one where the next block is none), not before it as on any other selected box (below); Enter or Space opens it, its first field focused (`frontFirst` in `js/visual/surface.js`); Backspace or Delete takes it out, one undoable edit, as any selected box.
  It opens (**▾ Properties**) and closes the box (a value typed in a field and not yet written is written first); open or closed is the editor's for the page's visit (not written to the text), kept when the box is made again (each change of the frontmatter makes it again, the field typed in focused again).
  Opened, it is a small form (`js/visual/frontform.js`): its tags as chips (× takes one out; typed in **Add a tag**, Enter or a comma adds it, Backspace in the empty field takes the last) and its **TL;DR**, a field that wraps and is as tall as its text, its value one line (a line break put in becomes a space; written on Enter or leaving the field).
  The text in its fields selects as in any field (mouse, double click, Shift with the arrows, Ctrl+A): while the box is the editor's selected node (the arrow up into it, a click on its edge), ProseMirror hides the text's selection and caret in all of the editor (`.ProseMirror-hideselection`), so the field being typed in shows its own.
  A change rewrites only that key's lines, read as `mdtext.ParseFrontmatter` reads them (Frontmatter in `docs/spec/rendering.md`), in the form they are: a block list keeps its `- item` lines, a flow list its brackets, separator and quotes, a `tldr: >` or `|` its header and indent (a tldr of `---` there is written `"---"`);
  a new `tags:` goes after the opening `---` as `tags: a, b` (as `mdtext.AddFrontmatterTags` writes it), a new `tldr:` after it; a key emptied goes, and a frontmatter left with no line goes too.
  Other keys show under the form as written; a form the line can't hold (two `tags:` keys, a tag list with a line that is no item, such as a comment, a tldr of paragraphs), or one where a new key would take in the line after it (an indented one), is shown but fixed.
  Where the form isn't fixed, every value can be written and reads back as typed, in Zonewiki and in other YAML readers: one that is no plain YAML (a quote at an end, `: `, ` #`, a bracket or `-` at its start) is quoted, in `"…"`, or in `'…'` with a `'` in it doubled when it has a `"` or a backslash; a comma-separated list gets brackets with a quoted tag in it, and becomes a block list when a bracket not closed would split it. An emptied key stays, empty, where the lines after it would become another key's (`test_the_form_writes_every_value_to_read_back_or_is_fixed`, `test_a_tag_and_a_tldr_that_end_in_a_quote_are_saved_as_typed`).
  The frontmatter ends where `mdtext.ParseFrontmatter` ends it, at the first line that is `---` with any space around it.
- **A callout** (`> [!NOTE]` …) shows as the page shows it (`.markdown-alert`, its text read by the editor), not editable in place; its button stands on the box's upper edge, over none of its text.
- **Edit as markdown**, on the frontmatter's box (opened) and a callout's: the block's text in a textarea, put back as one undoable edit by **Apply** (Ctrl+Enter), left as it was by **Cancel** (Escape); emptied, the block goes.
- **What is typed in a box is in the text at once**, without Apply (its open markdown, or a field of the frontmatter's form): `getText` gives what Apply would write, so Done, Ctrl+S, a link, the auto-save, leaving, its question and the copy in the browser have it, and typing in it is a change like any other (`test_done_takes_what_is_typed_in_open_boxes`, `test_what_is_typed_in_an_open_box_is_text_not_saved_yet`).
  Each input puts the block's source into the doc, out of the undo history (`type` in `js/visual/nodes.js`); the box keeps the source it had before. Apply is one undo step from that one; Cancel puts it back, a change too, so after an auto-save the next one writes the old text again.
  Meanwhile no text of another's is put into the field (`composing()`; Taken while you type), as it could take the box away under the typing: saves are merged on the server, and the merged text comes in after Apply or Cancel (`test_another_change_waits_for_a_box_typed_in`). While Done's save is out nothing is typed, so a text can come in: the box then shows it, and Cancel leaves it.
  Read-only (a save out, a banner up), the box stays open with its text and takes no key, Apply, Cancel or Escape (`test_a_box_stays_open_with_its_text_under_the_banner`).

## Saving

### Auto-save while typing

Debounced 2 s after the user stops typing (`SAVE_AFTER` in `js/editsync.js`; not sooner: two typing in one paragraph would meet more clashes), the editor silently POSTs to `POST /api/save/<slug>`, which writes the file to disk (no git commit, no redirect).
An unsaved-changes indicator (`●` dot beside Done) appears while there are unsaved changes and disappears when auto-save completes.
Until a version takes the text, the page's view says whose edits it is, naming every writer of the draft: "Your edits, not saved yet" or "Your and bob's edits, not saved yet" with Continue editing and Save as a version to a writer, "bob's edits" or "alice's and bob's edits, not saved yet" with the changes to others who see the page, "bob is editing now" while bob has its editor open (Edits not saved yet in `docs/spec/routes.md`).

### The Done button

**"Done"** saves the text as an auto-save does, with `done=1` (`POST /api/save/<slug>`): the same checks and the same merge, and then a git commit. Its answer says `done: true`, and only then does the editor go to `/page/<slug>`; any other answer leaves it open.
Text that hasn't changed is sent too, as a draft of it is committed (in its writer's name). While Done's save is out the text is read-only, and a second Done, or a link after it, does nothing.
Without the script nobody can save: the editor's form never posts itself, and there is no other way in (a `POST` to `/edit/<slug>` is refused, 405). Done is disabled in the page the server sends, and `js/editor.js` enables it once the editor is set up; so where the script didn't load it stays disabled, and what is typed stays in the field. With JavaScript off a line above the text says that editing needs it (`<noscript>`; `test_done_without_the_script_keeps_the_text`).
Of the saves it is the one that commits the page (auto-save doesn't; a conflict's Reload theirs and Keep mine commit too, see A clash below);
renaming, an uploaded file and tasks made from lines are commits of their own.
Ctrl+S does the same as Done.
When the save is refused or its commit fails (a git that fails keeps the text as its writer's draft), the editor stays open with the text as it is, and a banner above it says "⚠ Not saved:" with the refusal's words, or "Zonewiki couldn't write the page (its log says why).", then "Your text is still here."; Done tries again. A section's Done says the same.
Done with no answer (the network gone, or none within 30 seconds) is the same: the editor stays with the text in it, the banner says "Zonewiki couldn’t be reached."; so does Enter on a wikilink.
A new note whose write fails says "Not saved: Zonewiki couldn't write the note (its log says why)." in an alert, as a full wiki says "The wiki is full"; one written whose commit fails says "Saved, but not committed to the history (Zonewiki's log says why)." there, and is among the notes.

### Auto-save on navigate away

On the `pagehide` event, if the textarea content differs from the last auto-saved content, a `fetch(…, { keepalive: true })` POSTs to `POST /api/save/<slug>`.
This silently preserves edits when the user follows a link or presses the back button (no git commit).
Not `sendBeacon`: a page restored from the back/forward cache still gets the answer and its new file hash.
While Done's save (or a link's) is out, not answered yet, leaving still sends it when the text isn't confirmed saved; once Done is answered, nothing more is sent.
An editor shown again from the back/forward cache after its Done was saved can be typed in again (`shown` in `js/editsync.js`): it holds the text and hash Done's save answered, asks for the page as it is now, and its next save is checked against that hash as any save.
Once Rename… or Delete… of the ⋯ menu is sent, the text saved before it, the editor is read-only and saves nothing: a save would make the page again under its old name.
Shown again from that cache it loads the page again, so it shows what is there: the editor with the text saved where the rename or delete failed.
Its dialog closed before the answer, a note says to reload the page if nothing happens.
A save on leaving that fails is tried again as any failed save (When a save fails), which a page back from the back/forward cache does, its timers running on (rarely: the editor's pages are served `no-store`, which most browsers keep out of that cache); from a closed tab nothing can try again, but the text the server never got is kept in the browser and posted again by the next editor of the page (A copy kept in the browser).
So while the text isn't confirmed saved (typed since the last save that succeeded: a save waiting for its 2 seconds, in flight or failed, a clash's or Merge by hand's text), closing the tab or leaving the page asks the browser's own "Leave site?" first (`beforeunload` in `js/editor.js`, `unconfirmed` in `js/editsync.js`); if the user leaves anyway, the save on leaving still goes out. Sign out asks in its own words, before it removes any copy (What the browser keeps of a user's text in `security.md`).
Once the text is confirmed saved, or Done (a followed wikilink, a page dialog, Reload theirs) has settled it and leaves, nothing asks; while Done's save is out, not answered, it does. Merely opening the editor asks nothing, nor does a left draft offered on opening with nothing typed (the server holds it).
The warning adds to the copy kept in the browser: it prevents most losses, though phones mostly don't show it and a user can leave anyway; the copy covers a tab closed anyway.

### When a save fails

An auto-save that fails, with no answer (the network gone, a time limit), a server error (5xx) or an answer that isn't the save API's (a proxy's page, the login page of a session that ended), keeps the dot on and shows the "⚠ Not saved:" banner once for each reason in a row (put up again when the reason changes, as from no answer to a session that ended), "Zonewiki couldn’t be reached." or "Zonewiki couldn’t write the page (its log says why).", for an ended session "you’re no longer signed in. Log in again in another tab, then come back here.", then "Your text is still here." (`failed` in `js/editsync.js`).
It is tried again after 2 seconds, then 4, 8, 16, at most every 30, while the editor holds text not saved, until a save succeeds; a key typed meanwhile sends it 2 seconds after the last key, as always (the first try's 2 seconds are its own, `RETRY_FIRST`, not the key's `SAVE_AFTER`: it gives a server or network in trouble time to come back, which typing doesn't change).
An ended session is tried again too, so the save goes through once the user has logged in again in another tab; nothing is tried while Done's save (or a link's) is under way, which carries the text.
Done's save (or a link's) that fails the same way keeps the user in the editor with the same banner, and its text goes out by the same tries.
While that save is out, the text is read-only, on either surface (the surface's `setReadOnly`, as under the conflict banner), so nothing is typed that the save doesn't carry; it takes keys again when the save fails or meets a conflict, the visual editor with the focus and selection it had (`test_a_refused_done_leaves_the_caret_where_it_was`), and stays read-only as a saved Done leaves for the page.
A refusal no try can change (400, 403, 404, 413) is told the same way and not tried again; the next key tries.
Every failed save with a text also writes the copy kept in the browser (A copy kept in the browser), so a tab closed while saves fail loses nothing.
The next save that succeeds, from any path (an auto-save, Keep mine, the question below), takes the banner away, whichever path showed it.

#### Whom a save is for

Every save the editor sends names the user the page was opened for as every write of a page does (Whom a page was opened for in `docs/spec/security.md`): the auto-save and its retries, the save on leaving (`leaving=1`, `keep_left=1`), Reload theirs, Keep mine, Merge by hand's save, a copy posted again (Replay, step 3) and Done's save go through `sendWrite` (the transport in `js/editor.js`, `post` in `js/editcopy.js`), in the header `Zone-Page-User`.
So a save for another user than the signed-in one is refused with 403 before anything is read, written, merged or noted, the session renewed or its user counted as active: alice's session ended without Sign out and bob signed in in the same browser, her editor still open never saves her text as his. The banner says "⚠ Not saved: you’re no longer signed in as alice in this browser. Sign in as alice in another tab, then try again here. Your text is still here." (true too where visitors edit and her ended session is a visitor's; a visitor's editor under a session: "nothing can be saved from this page as it was opened. Copy anything you typed, then reload the page."); a refusal, it is not tried again by itself: once alice has signed in again in another tab, Done or the next key saves it, without a reload, which under bob would lose it. The copy kept in the browser stays for alice (until a page loads with bob signed in: those copies go, What the browser keeps of a user's text in `docs/spec/security.md`).
With no one signed in the save gets a 401, the server's or `sendWrite`'s own for the login page, which the banner says as an ended session; it is tried again (When a save fails), and goes through once alice has signed in in another tab.
A visitor's editor had no session: its banner says the answer's own words, to copy the text first and then reload (`test_a_visitors_editor_says_to_copy_the_text_before_a_reload`).
Reload theirs refused either way says so in the conflict's banner, and works once she is back (`test_reload_theirs_refused_says_why_and_works_once_its_user_is_back`).
A new page's Done pressed before any save gave it a hash is one save, with `new=1`, also with only the title: refused, it is a failed save like any (the banner, the copy kept, the editor staying).
A save that names no one is let through, as any write is, except a replay, which always names its copy's user: the save door refuses it (403, `refuseUnnamedReplay`; `TestAReplayNamingNoUserIsRefused`).
Tests: `TestTheEditorsSavesNameTheirPagesUser` and `TestTheEditorNamesWhomItWasOpenedFor` in `go/internal/web/savedoor_test.go`; `test_a_save_refused_as_another_users_keeps_its_copy_and_is_not_tried_again` and `test_a_new_pages_done_is_one_save_and_a_refusal_keeps_the_copy` in `tests/test_editsync.py`; `test_every_save_of_the_editor_names_the_pages_user` and `test_done_for_another_user_says_why_once_and_keeps_the_text` in `tests/e2e/test_page_user.py`; `test_an_editor_left_open_never_saves_as_the_next_user_signed_in` and `test_a_new_pages_done_under_another_users_session_stays_in_the_editor` in `tests/e2e/test_merge.py`.

The editor's calls that post no form (Make task's tasks and their delete, a file put into the editor, the switch between the editors, and `POST /api/page-hash/<slug>`, `leaving=1` too: `js/editorcalls.js`) name the page's user in the header `Zone-Page-User`, as every write of a page does, and are refused under another user's session before anything is read, written or noted (Whom a page was opened for in `docs/spec/security.md`).
Did you mean's banner on a new page (`POST /relink`) is a form, refused as every form the browser posts itself is, on a plain page that says how to send it again (Whom a page was opened for in `docs/spec/security.md`).
A refused Make task or Undo says so in the toast and leaves the text as it is, the dialog back with what was typed (several lines: where the first was refused); a refused file is said in an alert and leaves no link; a refused question takes nothing and says nothing (Live changes): what is typed next is told by its save's refusal, once, also after a save that got no answer (`askLost` lets the save go on a 403).
Tests: `TestAnotherUsersEditorMakesAndDeletesNoTask`, `TestAnotherUsersEditorAsksNothingOfThePage`, `TestAnotherUsersEditorUploadsNothing` and `TestAVisitorsEditorAsksAsBefore` in `go/internal/web/othereditor_test.go`; `TestEditorChoiceOfAnotherUsersEditorIsRefused`; `test_the_calls_that_post_no_form_name_the_user_too`, `test_a_save_after_a_lost_one_is_refused_as_another_users_not_retried` and `test_a_refused_question_takes_nothing_and_leaves_the_text` in `tests/test_editsync.py`; `test_make_task_in_an_editor_left_open_makes_no_task_of_the_next_users`, `test_make_tasks_of_several_lines_refused_brings_the_dialog_back`, `test_an_undo_of_make_task_refused_keeps_the_reference` and `test_a_file_put_into_an_editor_left_open_is_refused_with_why` in `tests/e2e/test_merge.py`.

Every request has a time limit, set through the editor's timers: a save, Done's and a link's too, 30 seconds, Live changes' question 10 seconds; past it the request is aborted and failed, and an answer that comes later is dropped; the limit covers reading the answer's body too (a 409's clash, a refusal's words), so a body that never comes is a failed save, told and tried again.
The question waits in the save queue (Saves run one at a time) behind a save, but a save never waits for a question: one out when a save is queued is aborted, and its answer dropped whenever it comes, so no answer is taken after a save it didn't see; one that an auto-save aborted is asked again once that save is over (`autoSave`; not after one that failed and is tried again), as the page may not be used again and no other would come; while one waits in the queue another isn't added, so questions don't pile up.

A save whose answer is lost (the server wrote it, the editor saw a failure) would make the next save a clash with the editor's own text, or, where it added lines, a clean merge that adds them again.
So the texts of failed saves that may have been written (all but a refusal and the login page's) are kept in the editor, the last ten, with the text each was sent from, until a save succeeds; while any is kept, nothing is sent again (an auto-save and its retries, Done, Done's conflict question) before the editor has asked Live changes' question, and where the page's text is one of them, it takes its hash as saved and sends from it; where none is in the page, it sends from the hash it had.
The question unanswered sends nothing (the next try, by the backoff, asks again); leaving meanwhile can't ask, so its text is kept for the next visit as a refused save on leaving is (offered with the banner), never merged from the old hash. Live changes' answer is taken the same way.
The server may have merged the lost save with someone else's change: where the page holds every change of a failed save's text (from the text it was sent from) as sent, and the other's changes touch none of them, so that the other's change alone, put on that text, makes the page, the page is taken as that save's merged answer: put into the field if it still holds what was sent, else its other lines over the typing (Taken while you type), with the merged note, and the field's text sent again from its hash.
Under an open composition, or with something typed in an open box (What is typed in a box), nothing is put in and nothing sent: the next try takes it, and the Not saved notice says meanwhile that someone else changed the page and what the save waits for (`waiting`). It may wait for as long as the box is typed in; the lost save isn't sent again to learn its text's hash, as merging it a second time can double lines. Anything else (the page without one of those changes, another's change on or next to them, the typing next to theirs) is not decided by the editor: the save goes from the hash it had, its clash the banner, so another's text is never taken for one's own and written over.
No new request or stored state: the question's answer carries the page's text.

### A copy kept in the browser

A text whose save isn't confirmed yet is kept in the browser too (`localStorage`, `js/editcopy.js`), with the fields its save on leaving would post, so a tab closed while saves fail, or before its save on leaving arrived, doesn't take the text with it.
The editor writes it at every save that fails with a text (When a save fails), at one that brings up the banner for a clash, and on leaving the page, just before the save on leaving goes out (`keep` in `js/editsync.js`); each failed try writes it again, so it is at most one save behind the typing, but never a text older than the copy's (a save out at leaving that fails after the page is shown again from the back/forward cache); offline, a retry whose question for a lost save gets no answer writes the field's text too, as does one whose answer waits for a composition or a box typed in.
It holds the text (`text`), when it was written (`at`), the save's fields (`fields`: the hash or `new`, the section's range, number and heading, a missing link's fields, the left draft's base) and, for a whole page's editor, the text its hash is of (`base`).
The fields say how it would be taken: `keep_left=1` under the conflict banner or with markers left; after a failed save that may have been written, `leaving=1` without `merge`, so nothing is merged from the old hash; else `leaving=1` and `merge=1`.

It goes once the page has its text: a save confirmed that was sent at or after the copy was written, or sent its very text (an auto-save, the text the same as saved, Keep mine, Done or a link's save, Reload theirs' setting aside), or the editor taking the page's text as its own, the field holding that text and nothing else (Live changes, a merged answer, a lost answer found in the page; `settle`). An answer to a save sent before it, another tab's save, a question that takes nothing, or another's lines taken in over typing not saved yet leaves it (the next failed save or leaving writes it again).

- **One per editor:** each open editor writes its own key (`zone-copy|<user>|<slug>|<id>`, the id random), so two tabs never write over each other's copy.
- **Bounded:** a copy older than 30 days, or dated more than a day ahead (the clock set back), goes at any editor's opening, and one that can't be parsed if it is that user's (a copy of another format, a newer tab's during a deploy, stays); all copies together are at most 2,000,000 characters. Over that, or the browser refusing, a copy is written without its base, else not at all, and the editor's earlier copy stays (and goes as it would have); none is evicted.
- **Never in the way of a save:** every storage call is caught; a storage turned off or full changes no request, answer or retry.
- **Whose it is:** the user in its key; a visitor's page keeps none and reads none, another user's copies go at any page someone is signed in on, and Sign out removes them all (What the browser keeps of a user's text in `docs/spec/security.md`).

- **Within the origin's quota:** the 2,000,000 characters sit inside the browser's storage quota for the wiki's origin (about 5 MB, counted in UTF-16 by Chrome), shared with the trail (`js/chrome.js`) and the rest; copies at the cap can make those writes fail, which each catches (the trail then just isn't recorded), never a save's.

The text never goes from the storage into a field or the page: it comes back only through the server's answer.
An editor opening posts this user's copies of its page left by editors before it, oldest first, first in the save queue, before any save of its own (`replay` in `js/editsync.js`; the page's name as the copy's key has it, the one the editor wrote it under):

1. A new page's editor takes only copies of a new page (`new`); the others stay.
2. A copy of the editor's kind (a whole page, or a section of the same heading) whose text is the text the editor opened with goes, with no request: its save on leaving had arrived (the common case, no flicker).
3. Each other, read again from storage first (gone, or its user signed out from here: not posted), is posted as its save on leaving: its text, `base`, its fields and `replay=1`, in the name of the page's user, whose copies alone are read (Whom a save is for), not `keepalive`, under the save's 30 seconds. The server refuses with 403 a replay whose user is not the signed-in one (another user signed in since in this browser), or that names no one, writing nothing; the copy stays for its user (step 4).
4. It goes only on 200 with the save API's JSON (written, merged, or `taken`: The note of a save on leaving taken), on 204 to its `keep_left`, or on 409 with `"left": true` (kept as the left draft). A 409 without it (a conflict found at the write, which kept nothing), a 5xx, a 401, no answer: it stays, told as a failed save, and is posted again by the backoff's auto-save, which posts the copies first while any waits; this editor's own save goes after. 400, 403, 404, 413: it stays, unseen, not posted again by this editor, and goes by age.
5. After the last answer: if a copy went on anything but 200 naming the hash the editor opened with, and the editor still holds the text it opened with, it reloads (`/edit` shows the page with the text, or the left draft's banner; a section's editor is sent to the whole page there). Typed meanwhile, nothing reloads: the next save merges, Live changes bring the page, and a left draft is offered at the next opening. The save on leaving stays on through the reload, so a key typed before the page goes is saved; a copy whose removal didn't take (the storage refusing) reloads nothing, so it can't loop. A copy whose fields aren't pairs of strings is no copy this code reads: never posted, it stops no save.

A copy of an editor still open in another tab (its save failed) is posted too: nothing is lost (that tab's next save merges the same lines once, or its next failed save writes the copy again), but where the copy is a `keep_left` one, a left draft is offered while its editor is still open; accepted.
A stop between an answer and the removal posts the copy once more: taken by the note, or a second `keep_left` of the same text, which makes no second draft.
At Sign out, this user's copies waiting are posted first in the same way (Sign out in What the browser keeps of a user's text in `docs/spec/security.md`).
Tests: `test_a_copy_left_is_posted_again_before_the_first_auto_save`, `test_a_copy_refused_as_another_users_stays_for_its_own_user`, `test_a_copy_posted_again_goes_only_on_an_answer_that_says_the_server_has_it`, `test_a_copy_of_the_text_loaded_goes_unsent_and_a_new_page_takes_only_new_pages_copies`, `test_a_copy_taken_in_reloads_the_editor_unless_typed_meanwhile`, `test_typing_while_the_replay_reloads_is_saved_on_leaving_and_a_copy_not_removed_reloads_nothing`, `test_a_copy_with_fields_this_code_cant_read_stops_no_auto_save` in `tests/test_editsync.py`; `test_a_text_whose_save_failed_on_leaving_comes_back`, `test_a_copy_of_a_page_changed_since_is_offered_with_the_banner`, `test_a_copy_of_a_page_changed_since_in_other_lines_is_merged`, `test_a_sections_copy_goes_into_its_section` and `test_leaving_and_coming_back_reloads_nothing` in `tests/e2e/test_merge.py`.

### Saved after 10 minutes

A draft nobody finishes becomes a version of its own: 10 minutes after its last write (an auto-save, a tick), or 2 minutes where it differs from the page's newest version by ticks alone, Zonewiki commits it as its writers' `Save <slug>` (its last writer the author, the others co-writers: Another user's draft below), as the idle exit does (`CommitIdleDraft` in `go/internal/content/idledrafts.go`).
Two people typing in turns make one version when both stop for 10 minutes, or when one presses Done.
The times are fixed, no setting.
An editor left open goes on as before: the file is as it wrote it, so its next save is accepted and starts a new draft, and its Done later makes another version.
A wiki's loop looks every 30 seconds (`StartIdleSaves` in `go/internal/wiki/idlesaves.go`, started beside the morning's mail and stopped by `Settle`): it reads the drafts without the page lock, then takes the lock for each one due and decides again under it, so a save that came meanwhile, its time moved, keeps the draft.
The same loop first looks again at a git lock the start left (`idleLook`; `docs/spec/deployment.md`, `ClearLeftLocks`).
Only a page's draft with a writer is saved: text edited on disk never is (on git a draft's writer counts only while its file holds what their write left, Another user's draft below), a task file waits for its task write's catch-up and an upload for the exit; a draft typed back to its version's text (git) is forgotten, no version made.
A commit that fails is logged once, and the text and its writer stay: the loop tries that draft again after a minute, then after twice the wait each time, up to an hour, as long as its time is unchanged, and logs once more when it goes through (`idleSaveTried`).
On git the writers are in memory, so after a restart the drafts left are not saved (they stay among the uncommitted changes); SQLite keeps writer and time, and its first look saves the drafts idle long enough.
The loop is no request: it doesn't count as use for `ZONE_IDLE_EXIT` and doesn't wake a Zonewiki asleep on its socket.

## Formatting bar

One line of buttons, in the editor's bar (The editor's bar, above), which sticks:
not WYSIWYG,
just markdown help.
The task app's task description has it too, without Task list and Make task (see Description in `docs/spec/tasks.md`).

| Button | What it does | Shortcut |
|--------|--------------|----------|
| Bold | wraps in `**` | **Ctrl+B** |
| Italic | wraps in `_` | **Ctrl+I** |
| Strikethrough | strikes the selection through | |
| Heading | cycles `##` → `###` → none on the cursor's line (the H1 is the title) | |
| Bulleted / numbered / checklist | on all selected lines, replacing another list marker; all of that kind already → removed; blank lines kept | |
| Quote | quotes the lines | |
| Inline code | wraps in backticks | |
| Code block | fences the selected lines | |
| Table | a 2-column template after the current line | |
| Math | inline `$…$` or a `$$` block (see below) | |
| Diagram | a ` ```mermaid ` fence (see below) | |
| Link | selected text → `[text]()` with the page autocomplete open; a selected URL → `[](url)` | **Ctrl+K** |
| Wikilink (`[[]]`) | `[[selection]]`, or a bare `[[` that opens the autocomplete | |
| Task | `[[task:` after the cursor, opening the task completion | |
| Task list | a dialog that writes or changes a `[[tasks: …]]` embed (Task list dialog, below) | |
| Make task | see Task references in `docs/spec/rendering.md` | |
| Attach | file picker → the same upload as paste/drop (`uploadFileAtCursor`) | |

### Buttons in detail

- **Math**: a selection on one line, or the cursor in text, becomes inline `$…$` (toggling);
  selected lines, or the cursor on a blank line, become a `$$` block.
- **Diagram**: the selected lines fenced, or without a selection a small `flowchart LR` after the current line, its edge selected (see Math and diagrams in `docs/spec/rendering.md`).
- **Task list**: the embed goes on its own line after the current one, or the dialog changes the one the cursor is on.
  Inside `[[tasks:` no page completion opens.
  Editor only, as a task's notes show no embed.
- **Wraps toggle** (markers inside or just outside the selection are removed) and keep surrounding spaces outside.
- **A block from the bar** (table, code block, math, diagram, task list) goes on its own lines after the current one,
  with a blank line to the text above it also when the cursor is on an empty line right under text (`insertBlockAfterLine`):
  in the text's paragraph a table or an embed would be its words.

### How the bar fits

The whole bar fits in the card from a 1280px window up (compact buttons, the wikilink button `[[]]`);
on narrower screens it scrolls sideways, and shows where it does (`js/scrollhint.js`):
an edge with buttons beyond it fades out under an arrow, ‹ or ›, a tap on which scrolls the bar three quarters of its width that way, without taking the textarea's focus;
nothing shows at an edge the bar has reached, or on a bar that fits.
The arrows are hints, not buttons: hidden from a screen reader and out of the Tab order (the bar's `scroll-padding-inline` keeps a focused button clear of them); they are the bar's siblings, placed over its ends, so they stay put while it scrolls.
A swipe or a sideways wheel that starts on an arrow scrolls the bar, as it would on the buttons under it.
The visual editor's toolbar shows it too (The phone bar, below), and so does the task dialog's description bar (`docs/spec/tasks.md`).
under `(pointer: coarse)` the buttons are finger-sized.
Buttons `preventDefault` on pointer/mouse down so the textarea keeps focus and selection (on a phone, the keyboard stays up).
Every change goes through `execCommand('insertText')` (`replaceRange`), so one Ctrl+Z undoes it and preview/auto-save follow as for typing.
The bar is `templates/partials/format_bar.html`, its actions `applyFormat` in `js/mdedit.js`.

## Smart helpers

What the editor does as you type, paste or click, beyond the bar.

### Wikilink autocomplete

The completion (`linkAutocomplete` in `js/completion.js`) is also used by the task app's task title and description.

| You type | It lists |
|----------|----------|
| `[[` | existing page slugs, filtered as you type |
| `[text](` | the same, as `/page/` links |
| `[[task:` (editor) | open tasks instead (see Task references in `docs/spec/rendering.md`) |
| `:` and two letters | emoji (see Emoji, below) |
| `@` (signed in by name) | who can be named there (see Mentions in the editor, below) |

Arrow keys navigate, Enter or Tab inserts `[[slug]]` (it prevents the key's default, so the editor's own Enter/Tab handling skips it), Escape closes the list and nothing else (not the task dialog around it); Shift+Tab is never the list's: it does what it does without one (in the page's markdown it types spaces, in a field it goes back).
A key an input method composes with is its own, never the list's.
Each change of what is typed selects the first match again; what the arrows chose stays only while the text is the same (the list drawn again as an answer comes).
Every list of suggestions is this one (`completionListbox` in `js/completion.js`), the visual editor's, its link dialog's, the tags' and people's of the task app and the name fields' too: a listbox, the field naming the option selected (`aria-activedescendant`), so a screen reader says it.
It goes below the caret's line, or above it where there is no room over a phone's keyboard or the window's edge, and follows the line as things scroll.
Slugs are fetched once from `/api/pages`, shared by every field.

#### Private and group pages in the completion

Which pages a completion offers goes by the space of the page you write on (`offered` in `public/js/completion.js`): the first folder of its path, or the first three in `~/`.
A page of the same space is inserted by its name there (`[[idea]]`), one of another space with its space before it (`[[/main/idea]]`; `linkValues`).

- **On a page in your private folder** (`~/<you>/home/…`, also in the title and notes of a private task) the list ends with **New private page: <what you typed>**, which inserts `[[<slug>|<what you typed>]]`,
  and the link shows your words.
  The offer is the **first** suggestion, so Enter makes the private page, unless what you typed is exactly an existing page's name: that page stays first and the offer follows.
  The offer is left out for a name that exists in your folder, one with `|` or `#`, or one starting `/`.
  It only inserts text; the page exists once you open the link.
- **After the space's offer** (a private page or a group's) comes **New shared page: <what you typed>**, which inserts `[[/main/<slug>|<what you typed>]]`: the leading `/` is the wiki's top, so the link names the shared page outright; left out where that shared page exists (it is listed then).
- **The current space's pages come first** among the pages that match, then the rest, at most eight (`pageMatches` in `public/js/completion.js`).
- **On a shared page** (and in a shared task's title or notes) your private pages are not listed at all, and no new-private offer is made:
  other users couldn't follow a link to one (see Private pages in `docs/spec/users.md`).
  To start a private page from a shared page, write `[[/~/<you>/home/name]]` yourself.
- **On a group's page** (`<group>/…`) the first offer is **New page for @<group>: <what you typed>**, in the group's folder,
  and the list has what every reader of the page sees: the shared pages and that group's, not your private ones nor another group's;
  on a shared page a group's pages are not listed (Group pages in `docs/spec/users.md`).

### Emoji

The same `linkAutocomplete`, so in the editor, the task title and the task Description.

- Typing `:` and two letters (`:smi`) lists matching emoji: the exact name first, then names starting with it, names containing it, tags and descriptions (`:happy` finds 😀).
- Enter, Tab or a click inserts the **emoji character itself**, so the file holds 😄, not `:smile:`, and reads the same in any editor, in grep and on GitHub.
- A typed-out shortcode (`:tada:`) turns into its emoji as the closing colon is typed (an unknown name stays as typed).
- The list only opens after a space, the start of a line or an opening bracket, quote or `*_~>`, so `Note:`, `10:30` and `http:` don't open it,
  and not inside code (an open fence above the caret, or an odd number of backticks on the line).
- Sharing mode doesn't hide this list (no page or task names in it).

The names are GitHub's (gemoji v4.1.0, MIT, `public/vendor/gemoji/emoji.json`, as downloaded; to update it, replace the file with a newer release's), fetched the first time `:xx` is typed, then cached by the browser.

### Mentions in the editor

The same `linkAutocomplete`: in the editor, and in a task's title, description and comments.

- Typing `@` lists who can be named there, so that they are told: **on a page, the users who read it**, a viewer too (Mentions on pages in `docs/spec/navigation.md`); **in a task's text, who a task can be given to** (Mentions in `docs/spec/tasks.md`).
  Never yourself: naming oneself tells nobody.
- More letters narrow the list: names that start with them first, then names that hold them.
- Enter, Tab or a click writes `@name` and a space, so the file holds the name as plain text.
- The list opens after a space, the start of a line or an opening bracket, so the `@` of a mail address doesn't open it, and not inside code.
- On a private page nobody is listed: nobody else reads it, so nobody would be told.
- Sharing mode has the list too, from the `@` on: a name is no content.
- The live preview shows the name as the page will: a chip, for a name that tells someone.

The names come from `GET /api/mentionable?page=<slug>` (no `page`: a task's text), asked for each page when first needed and again after a minute (`mentionMatches` in `js/completion.js`).
Tests: `test_the_completion_offers_who_reads_the_page` in `tests/test_page_mentions.py`, `test_the_editor_completes_a_name_and_the_page_shows_it_as_a_chip` in `tests/e2e/test_task_assignee.py`.

### List continuation

- Pressing Enter at the end of a list item (`- `, `* `, `1. `) inserts the next marker automatically (incrementing the number for ordered lists; `continueList(textarea, e)`).
  Pressing Enter on an empty list item exits the list.
- **Checkbox list continuation**: pressing Enter at the end of a `- [ ] task` or `- [x] task` line inserts `- [ ] ` on the next line (always unchecked).
  Pressing Enter on an empty checkbox item (`- [ ] ` with no text) exits the list.

### URL paste

Pasting a bare URL over selected text makes `[selection](url)`;
otherwise a prompt asks for a label (none, or cancel, inserts the plain URL, which autolinks on render).
The insert goes through `execCommand('insertText')`, so Ctrl+Z undoes it; it once assigned `textarea.value` and wiped the undo history.
It is `pasteUrlAsLink` in `js/util.js`, also used by the task app's task description.

### Snippets

Typing a trigger word then pressing Tab expands it inline.

| Trigger | Expands to |
|---------|------------|
| `/date` | `2026-03-22` |
| `/time` | `HH:MM` |
| `/datetime` | `2026-03-22 HH:MM` |

All in local time (`localDate` in `js/util.js`; `toISOString()` would give UTC's day).
Add more by extending the `snippets` object in `js/mdedit.js` (the task app's description gets them too).

### Task list dialog

The formatting bar's Task list shows **List settings**, the dialog a list's ⋯ menu shows, instead of leaving the params to be typed
(Settings in `docs/spec/tasks.md`: one template, `task_settings_dialog`, and one set of fields, `settingsForm` and `changedParams` in `js/tasksettings.js`; the editor's part is `taskListDialog` in `js/tasklist.js`).

- In the editor it has one field more, **List** first: which list the embed shows (the lists there are to choose from, `editView.TaskLists`, each by the address the page reads it by, `ListRefsOn`: a list of the page's space by its name alone, the main space's from another space's page `main/<name>`, another space's `<space>/<name>`, one's own `private/<name>`, a private space's of one's own `private/<space>/<name>`; cleaned as `CleanList` does; none: all tasks).
  A name no list has is written as typed: the embed then says so on the page, with a button that makes the list.
- It has no pin (a list is pinned on the Tasks page, by whoever pins it).
- Only what a page says is offered: which tasks, the tab, the grouping and the filter (Task list embed in `docs/spec/tasks.md`).
  What the tasks shown are (the tags of a new task, keep tasks: `LIST_OWN`) is set in the dialog of the list, of My tasks or of All tasks, their tabs with WIP limits and names on the tabs themselves, and never written into the line;
  what a line says of them from before stays as written.
- Where the list's own dialog says which page it writes to, it shows the line it will write;
  **Insert** (or Enter) writes it, in one undo step, a blank line between it and text above;
  Cancel or Esc writes nothing; either way the cursor is back in the text.
- With the cursor on a line that is a `[[tasks: …]]` already, the dialog is **Change the task list**: the fields show that embed's params,
  and **Change** rewrites the line as the list's own dialog's Save rewrites the page (only what was changed; a param keeps its place, a new one goes last, an emptied one goes),
  so a param without a field stays as written (a `pin=` from before pins were the user's, too).

### Task list checkboxes

`- [ ] task` and `- [x] task` render as interactive checkboxes in page view (Zonewiki's `checkbox` node in `go/internal/render/blocks.go`, rendered without `disabled`).

- Clicking a checkbox in page view sets the `[ ]`/`[x]` in the `.md` file and shows an **undo toast** ("Checked “…” · Undo") once it is saved.
  The box changes at once; a tick refused or not answered puts it back, as it was last saved, and says why.
  An undo that is refused or gets no answer is offered again: each tick says the state wanted, so making it twice does no harm (`tickOnPage` in `js/page.js`).
- Ticking also records when and by whom: it appends `<!--d:YYYY-MM-DDTHH:MM:SS by:<name>-->` (or adds ` d:… by:…` to an existing `<!--t:<created>-->`), unticking takes it out again;
  the name is the signed-in user's, and a tick no one is named for writes no `by:`.
  The page shows these comments as small date chips (`taskDates` in `go/internal/render/blocks.go`);
  a chip names who ticked the box (`2026-12-18 · anna`, `.task-date-by`) unless that is the reader, so on a page only you tick nothing changes, and on a shared one you see who ticked what.
  The name is the page's text like the date, as anyone who edits the page can write it; who really changed the page is its history's.
- In the editor, clicking a checkbox in the live preview edits the textarea via `execCommand('insertText')` (undoable, triggers preview/auto-save), and records when as the page view does (the same stamp, taken out when unticked); so does `Ctrl+Shift+X` in the markdown, for the item on the caret's line.
- In the visual editor, ticking an item puts the stamp's chip into its first line in the same step (`js/visual/ticks.js`, `toggleCheckboxText`'s rule), and unticking takes it out; the stamp is the tick's time and name however often the text is written after, and an undo takes the tick and its stamp back together.
  Its chip reads `✓ 2026-12-18`, with `· anna` after it when someone else ticked (`js/visual/nodes.js`).

#### How a tick is saved

A click POSTs to `POST /api/toggle-checkbox/<path:slug>` with `key` (the box's, below) and `on` (`true` or `false`: ticked or not, as the box is to be), which sets the mark and answers the file's hash (`{file_hash}`) (400, nothing written, without a `key` or with no `on` or another).
A box that is so already is answered as saved and nothing is written, its stamp stays: a tick whose answer was lost is made again without taking it back.
The tick is written to the file as an auto-save is, and not committed (`WriteDraft`): it stays among the page's uncommitted changes until the next commit of the page (Done in the editor, or any other write that commits it), so a burst of ticks is no burst of commits.
It is a draft as an auto-save is, its writer's and since the tick; a draft whose text differs from the page's newest version by ticks alone is told from typing (Another user's draft, under Several editors).
The requests are chained (`saveCheckbox`), so an undo can never overtake the tick it reverts.

**A page changed since the view loaded** (someone added an item above, an edit elsewhere):
the article carries a key per checkbox (`data-task-keys`: `render.TaskLineKeys`), and a tick sends its box's;
the server ticks the item that has this key (`render.TaskOfView`), wherever it is by now,
and if none does, writes nothing and answers 409, and the toast says "The page changed: reload to tick this" with a Reload button (the checkbox goes back).

| The item's line, without the mark and the tick's stamps, is | Its key is made of | So a tick from an older view |
|---|---|---|
| in the text once | that line | finds it wherever it moved, until the line changes or is there twice |
| there more than once | that line, its number among them, and the whole text without what a tick changes | is refused after any other change of the text: which of them it was can't be told |

What a tick changes (`withoutTicks` in `go/internal/mdtext/mdtext.go`) is an item's mark, its done stamps and the blanks at its line's end;
so no tick or undo, of any item and by anyone, changes a key, and a view goes on ticking by the keys it has.
A task's notes are ticked by the same keys and the same function (Checklists and subtasks in `docs/spec/tasks.md`).
An empty or unknown key is refused as one no item has.
A tick refused for another reason (another 409 too) says why, in the server's words (`whyNot`), else "Could not save the checkbox"; signed out meanwhile, that the page's user is no longer signed in (Whom a page was opened for in `docs/spec/security.md`). The checkbox goes back each time.
Which item an index means is the renderer's count (Checkbox index mapping, under How it works).

### Undo

All programmatic text insertions (list continuation, formatting bar, snippets, wikilink autocomplete, URL paste, uploads (Undoing an upload), etc.) use `document.execCommand('insertText')`, so they fire `input` as typing does and each is one undo step.

The page editor's markdown field has an undo history of its own (`fieldUndo` in `js/surface-markdown.js` over `js/undohistory.js`; a task's notes and comment keep the browser's): undo and redo take back and put back only the user's own input.
Another user's change that landed in the field (a merged save's, a live change's: `applyText` marked) is no step, and no undo or redo ever takes it back, so the next save writes it, never its removal.
My steps under it move by its lines alone, never by a search for their text: the change is its runs of lines (`changedLineRuns`), and a step whose lines the change kept, all of them and in a row, moves by the exact offset of those lines (`under` in `js/undohistory.js`).
A step's lines: from the one it starts in to the one it ends in (a line break taken out joins the next), and where it puts text back at a line's end, the next line too; a step that put in nothing, the line its point stands in.
A step in a line the change rewrote or deleted, split by lines put in between, or in a kept line whose place is open is dropped: undo does nothing for it and goes on with the next step down (the landings in a row, with no step of mine between, are one entry, its map of their lines composed of each landing's as it came, so a step goes through each change as before and an undo diffs no text for them: `test_an_undo_under_a_thousand_landings_diffs_no_text`, `test_an_undo_dropping_every_step_under_landings_stays_bounded` in `tests/test_undohistory.py`, where 1,000 diffs an undo were; lines taken out and put in again in such a row keep no step in them; a step of mine that stays is moved over by its exact op), and redo the same.
A kept line's place is open where an equal line next to a run could pair with it instead, where a run next to it starts or ends as it does (for the characters they share: a line break could have moved inside it; a point at the line's very start or end stays), or where lines put in after a last line without a line break start as it does.
Never taking or misplacing the other's text wins over taking back my step; the model of who typed each character (`tests/undohistory_model.mjs`) holds it: where their changes keep clear of a step's lines, undo and redo give exactly its text, about 0.2 % of those dropped all the same.

- A step: typing until a pause of 1 s, a line break or a caret move (keys, a click, a selection); Backspace or Delete in a row; an IME's composition; a paste, a drop, Tab, a bar command, a completion or any other text the code puts in, each on its own (an input without a `beforeinput` before it is the code's `execCommand`); a text put in unmarked by the code.
  At most 300 steps, and 602 entries in each of undo and redo (a step that stays and a row of landings are one each), the oldest dropped.
- Ctrl/Cmd+Z, Ctrl/Cmd+Shift+Z and Ctrl+Y, and a `beforeinput` `historyUndo` or `historyRedo` (the context menu's, the Edit menu's), run the field's own; where a browser runs its own all the same (`execCommand('undo')`, in Chromium and Firefox), the `input` `historyUndo` after it is turned back and the field's own runs. The browser's stack is never used: once nothing of mine is left, undo changes nothing.
- An undo goes in as typing does (over only what differs, `execCommand`; an `input`, so preview, unsaved dot and auto-save follow), the caret where the step was, the field's scroll kept.
- `setText` (a load, the switch from the visual editor) leaves nothing to undo, nor do Merge by hand (its markers hold their side) and Keep mine of a left draft (`resetUndo`), so one undo never takes the other's side out; Reload theirs loads the page anew; a change set without an `input` (an upload's or a tick's fallback) is a step of its own.
- Not tested: Safari and Android, which rest on the `input` `historyUndo` way.

## Section editing

Each `##`/`###` directly in the page has a ✎ button linking to `/edit/<slug>?section=N&h=<key>`.
The editor loads only that section's text, from its heading up to the next `##` or `###`.
The ✎ (drawn by the stylesheet, `--sign-edit`; the link's name is "Edit section") shows with a mouse while the pointer is on the heading's line, and with the keyboard's focus, as the heading's other icons do.
On a touch screen it is always there, lighter than muted text, so a phone has it without a tap first.

- **Back where the reader was:** the page opened again from the section's editor (Done or Cancel) scrolls back to where the ✎ was clicked: the section's heading at the same place in the window, or, its heading renamed or gone, the same scroll position (`page.js`, remembered for the browser's tab in `sessionStorage`). Taken once, and not when the page opens at a `#anchor`, a search's highlight, or from anywhere but its editor.

- **A ✎ from a page view older than the page** still opens its own section: `h` is a short hash of the heading's line (`render.SectionKeys`), and `render.FindSection` takes section N if its heading is still that one, else the one section with that heading.
  Gone, or several and none at N: the whole page opens.
  A link without `h` goes by the number.
- **What is a section** is the markdown parser's answer,
  for the ✎s and the editor alike (`render.PageSections`, `sectionHeading` in `go/internal/render/sections.go`),
  so the Nth ✎ opens the Nth section: a setext heading (a text line, then `---`) is one,
  a `##` in an HTML comment or a code block isn't,
  and the frontmatter is none of it (it stays in the text before the first section).
- A heading in a quote, a list or a footnote has no ✎, as a section starting there would cut that block in two: edit it with the section around it.

How a section's save finds its place is under Section saves, in How it works.

## Rename

The page view's ⋯ menu has **Rename…**, which opens a dialog (`#page-rename-dialog`) with the form below plus `from=page`;
the editor's ⋯ menu opens the same dialog with `from=edit`, after saving the text (The ⋯ menu, above).

- The form has a single text input pre-filled with the current slug, and a "Rename" submit button.
- On submit, it POSTs to `POST /rename/<slug>` with field `new_name` (human-readable name accepted, converted to slug server-side).
- A name without a slash is one in the page's own folder (`typedNewSlug`): "Garden Shed 2027" on `main/projects/shed` is `main/projects/garden-shed-2027`.
  A note's stamp stays before a name typed alone, so it stays a note ("Garden shed" on `2026-12-24_10-15-00_shed` is `2026-12-24_10-15-00_garden-shed`), unless that name begins with a stamp itself.
  A name with a slash is a full address, from the space on (`main/projects/garden-shed`), or refused.
  The full name is made first, and all that is checked, asked and refused is of it.
  The MCP tool `rename_page` takes full names alone.
- The server renames the file (`<old>.md` → `<new>.md`), re-points the links to it wherever every reader sees where it is now (see Links, below), then redirects to `/page/<new-slug>`, or with `from=edit` to `/edit/<new-slug>`.
- Renaming `index` is forbidden: the server returns 400 if the old slug is `index`.
- An unchanged or empty name goes back without an error.

### A name in another place

**A name in another place changes who sees the page** (a private folder, a group's, the wiki), and asks first:
the form comes back with the question in place of an error (`?rename_name=…`, the name alone: the server puts the question again of that name, who will see it and who no longer will),
and **Yes, move it** sends it again with `confirmed=<that name>#<digest>`, the yes to that question: a digest of its text (`shared.ConfirmValue`), so a question that changed by then (a member list, a page put into a folder) is asked again, and a yes to one name is none to another.
It is made by whoever writes in both places, whichever way it goes; anyone else is refused as for a place that isn't there (Who may move a page to another space in `docs/spec/users.md`).

### Refused renames

If the new slug already exists, nothing is overwritten: the server redirects back with `?rename_name=…`, the name alone
(to the page view, or with `from=edit` to the editor, whose rename dialog reopens with them): the server says the refusal again from that name (`renameAsk`), so no words of a request are shown;
so does a name in a folder Zonewiki skips (`_…`, `.…`) or another user's private folder.
The new slug is validated with `SafePath()` before renaming.
The browser and the MCP tool `rename_page` refuse alike (`RenamePageOp` in `go/internal/pages/pageopsrename.go`),
and text the page held that wasn't committed yet is committed first (`Save <slug>`), so the rename's commit only moves the page.

### Links

When a page is renamed, the links to it are re-pointed on every page and in every task whose readers all see where the page is now, and nowhere else (`MoveWithLinks` in `go/internal/pages/movelanding.go`, `linksInto` in `go/internal/pages/repointlinks.go`, which asks `Within`; Who may move a page to another space in `docs/spec/users.md`):
for a rename inside the main space, those of the main space, of every user's personal space and of each space whose members all see the main space;
for a rename inside another space, or a move into one, those of that space, of its members' personal spaces and of each other space whose members all see it;
and always those of the mover's own personal space, which only they read, so that their own notes, pages and tasks keep working links.
A link on a page or in a task of any other space keeps the old name and leads to no page, for everyone alike:
the space the page left, for a move to fewer people, and any space one of whose readers doesn't see where it went;
rewritten, it would tell that space's readers where the page went (the name of a space they may not know).
A space no one reads (a removed user's personal space) is written by no move.
A narrowed connection (one given less than its user: Connections given less to see in `docs/spec/mcp.md`) re-points links only in the places it sees, so it writes nowhere its user didn't give it.
A guide (the wiki's, a space's: `GuidePage`) is re-pointed only by who may write it (`GuideRefused`); for anyone else its link stays, and an assistant, which never writes a shared guide, is told so of one its user sees (`guideLeft`), and of one they don't, nothing: that it links there would tell of a space they aren't in.
A folder's move, a note's Move to wiki and Append to page (links to the note, at the section) follow the same rule. Of the links re-pointed:

- `[[Old Name]]` / `[[Old Name|Label]]` — matched by comparing the raw or slugified page name to the old slug; only the page-name part is replaced, the `|Label` is kept.
- **A link keeps its words where not all its readers see the page** (`keepWords`): a move never needs it, as the readers of every link that follows see where the page went.
  **Link to …** on a missing page does, for a link to a section: `[[Plan#Goals]]` pointed at a page that not all readers of its page see becomes `[[/dev/real#Goals|Plan › Goals]]`,
  since those who don't see the target read the link as plain text (Wikilinks in `docs/spec/rendering.md`), which would otherwise be the path of a page in a place they don't see.
  A link without a section gets its words from **Link to …** itself (`pointedText`).
  A task's links count as its list's space's.
- Markdown links in the forms backlinks recognise: relative (`old`, `../dir/old`, `old.md`) and absolute (`/page/main/old`).
  Each keeps its style, `#anchor` and title; relative hrefs are recomputed from the linking page's directory.
  Images are never touched.
- Links inside fenced code and inline code are left alone (`mdtext.MaskCode`), and so is an embed (`[[tasks: …]]`, `[[task:<id>]]`, what the renderer embeds: `Kinds.IsEmbed`; in a task's text only `[[task:<id>]]`), which names no page, though its words make the old name; what only looks like one (`[[task:abc]]`, `[[ tasks: x]]`) renders as a link and follows (`TestRenameLinksLeaveTaskEmbeds`).
- A page or a task file that can't be read or written keeps its links, and doesn't stop the others: the rename is done and committed all the same
  (`LinksLeft`, `linkErrors`; the browser goes on to the new page, Zonewiki's log names the file and why).
  The mover is told only of such a file in a place they see (the MCP tools add a note that names no file; `check_links` finds what is left), never of one in a place they don't, where being told would say that a page or a task there linked.
- **Moved pages keep their own links.** A page that moves into another folder (a rename into a folder, a folder move, a note promoted into a folder) has its relative links re-based,
  through `rewriteMovedLinks()` (`RebaseLinks()` per page): each still reaches the same page or file from where the page is now,
  including links to other pages that moved too.
  But a page moved to another space keeps the words of a link to a page or file not everyone in its new space sees (`[sib](sib)` of a page that left ops for dev stays `[sib](sib)`, not `../ops/sib`): it reads as a link to a page that isn't there, for everyone alike, and its text names no space its readers may not see. A link to a page of the main space (or the wiki's guide) names no space and is re-based all the same, leading there for who sees it, as a wikilink does.
  Wikilinks name pages, so they only change when their target moves.

#### Who commits the links

The move's own commit (`Rename <old> to <new>`, `Move <folder>/ to <new>/`, `Append <note> to <page>`) holds what the move itself is:
the page taken away where it was and put where it goes (with the files it shows; for an append, the page appended to and the note taken away),
and of the pages and tasks files whose links it re-points only those in the place the page is in now that the mover writes (`CanWrite`, `MayWriteTasksAt`).
For a rename, a folder's move and an append that is one landing, all or none, within a space, and a commit in each to another (How a move between two spaces is made in `docs/spec/spaces.md`; `MoveWithLinks` in `go/internal/pages/movelanding.go`, `AppendQuicknote` in `appendlanding.go`): a page that keeps its text is moved as it is, one whose text changes (its links re-based, its lists kept, its links at its copies) is moved with that text in one write (written at its new name and taken away at its old one only where it leaves its store); the task files of the places where the pages went are read and planned with the mover's own read (`TaskFiles.PlanLocked`, those places' files alone, so the landing writes no other place's file) and placed with the pages; each copy is streamed from its file. Each new name, and each copy not there yet, must still be free when the landing is placed, and each file moved, written over or taken away as it was read: a page made by hand where the page goes, or a file where a copy goes, after the move's checks refuses the move, nothing moved ("Nothing was moved: a page or a file the move writes was changed meanwhile."). An append expects the page and the note at the stamps it read them at: a hand edit of either after its read refuses it, nothing written ("Nothing was written: “<page>” was changed meanwhile. Open it again and write again."). A move where one of its pages goes where another of its pages is (a chain or a swap of names) is refused as a page there already. The other places' files are landed once the move's landing holds, as below.
Every other file whose links it re-points, in another space the mover writes as in one they don't see, their own personal space too, is landed right after it as Zonewiki's, `Re-point links to <new>` (where `<new>` lies in another repository than that space's, or which one can't be told: `Re-point the links to a moved page`, so a commit names only paths of its own repository; `repointedSaid`), one landing per space, all or none (`RepointedApart` in `go/internal/shared/placelanding.go`, `landTheirs` in `movelanding.go`): each page there expects the stamp the move read it at, and each task file the stamp its plan read it at (`TaskFiles.PlanFilesLocked`), so a hand edit there after the read refuses that space's landing and is never written over; a page or a task file there that can't be read keeps its links and is told as a link left, never read as nothing to re-point, the rest of that space landed all the same.
So no one's commit holds a file they don't see, and every commit's files are seen alike by each reader:
what an undo of a commit, or Changes in sharing mode, tell any reader, the mover or another, never depends on which pages of another place linked to the page
(a reader of the place it left or of the place it went sees its own space's half of the move, whatever linked);
Zonewiki's commit names only where the page went, a place every reader of its files sees, and shows only to them.
Every name a move or an append writes is the page's clean name: content cleans every name a rename, a folder's move, a note's move or an append is given where it enters, whatever door it came through (`entryName` in `go/internal/pages/quicknotes.go`: `CheckRename`, `RenamePageOp`, `CheckFolderMove`, `checkFolderPages`, `MoveFolderOp`, `MoveQuicknote`, `AppendQuicknote`, `CheckAppend`), and the doors clean them too (the assistant's tools `mcpPageSlug`, the browser's addresses); so `./<note>` is the note itself (refused as such), and a name through `..` writes neither `..` nor the words on the way into another place's links or into a commit message.
What the files of Zonewiki's commits held that wasn't committed yet (text of no known author: written on disk, or before a restart) goes into Zonewiki's commit, never the mover's.
When the move's own commit fails (its files placed, not committed), or a move to another space stops with the page in both, Zonewiki's landings aren't made, and the move says so: the other places' links stay as they were.
When one of Zonewiki's landings is refused or fails, that space's links stay as they were; when only its commit fails, they are on disk but uncommitted (in the Uncommitted list). Either way the move is made and says it was made in part (links left, or not committed), to the mover only of a space they see, never of one they don't, where being told would say that a page there linked (the reason is in Zonewiki's log).

## File paste and drag & drop

In the editor, pasting a file from the clipboard or dropping a file onto the textarea automatically uploads it via `POST /api/upload`;
the bar's Attach button does the same from a file picker.
All file types are accepted.
Images are inserted as `![name](url)`; other files as `[name](url)`; the name (the file's, or the one typed on a clash) as text, without `[ ] \` or a line break and escaped (`js/textescape.js`), so it makes no link, tag or image of its own.
Multiple files dropped at once are uploaded sequentially.
The request and the dialog on a name that exists already are `uploadFile` in `js/uploads.js`, shared by both editors.
In the visual editor (`js/visual/uploads.js`) a chip ("Uploading name…") stands where the file goes until it is up, writing nothing (a save meanwhile has no half link); then the image or the link takes its place, one undoable step, and on a failure or a cancelled clash the chip goes.
A file still uploading is never left out: the switch to markdown, Done and Enter on a link wait for it (the note above the editor says so), a save merged meanwhile keeps its chip where its place maps to, and a chip an undo brings back after its upload ended goes again.

### Undoing an upload

This is the editor's undo of the text; the file stays uploaded, a commit of its own, and Undo on Changes takes that away (Uploads undone in `docs/spec/rendering.md`).
While the file uploads a placeholder stands where it goes (`![uploading…]()`, or `[name]()`), and the link takes its place when the upload answers.
Both go in as typing does (`putText` in `js/mdedit.js`: `execCommand('insertText')`), so Ctrl+Z takes the link back to the placeholder, a second one takes that out, and what was typed before stays undoable; it once set `textarea.value`, which wiped the undo history.
The placeholder is looked for where it was put, then anywhere, since text typed before it meanwhile moves it.
Only where the browser can't insert (the textarea no longer shown, the focus elsewhere) is the text set directly, without an undo step.
In a task's dialog that shows another task by the time the upload answers, nothing is put in (A task's files in `docs/spec/tasks.md`).

### Names and clashes

The upload route uses the original filename when available (falling back to MIME-type guessing).
A pasted image (a screenshot) gets a random name (`unique=1`), so it never clashes.
If a file with that name already exists in the place's `_assets/`, the route answers 409 `{ conflict, filename }` and the editor asks (`askConflict` in `js/uploads.js`):
keep the name to overwrite the file (`overwrite=1`), type another (`filename`), or cancel.
What the overwritten file held stays in the history; one git takes nothing of (a `.gitignore` names it, say) is refused instead, and an alert says so and to take another name (How a page write is made in `rendering.md`).
Only an assistant's upload with its token, which nobody can ask, gets a numeric suffix instead (`freeUploadName`: `file-2.pdf`, `file-3.pdf`, …); it never replaces a file.

### Where the file goes

The editor sends the page's slug along (`page`): a file for a page in your private folder is kept in `~/<you>/home/_assets/` and only you can open it (see `docs/spec/users.md`).
A file over `upload-max` (413), or one the wiki has no room for under `storage-max` (507), is refused: the placeholder goes, and an alert shows the server's message (Storage limit in `docs/spec/users.md`).
An upload that fails otherwise, or gets no answer, is said in a notice with the file's name.

### The link's URL

The file keeps its name; the URL the route answers with has it percent-encoded (`uploadURL`: all but letters, digits and `_.-~`),
`/_assets/My%20Deck%20%28v2%29.pdf` for "My Deck (v2).pdf", because a space in a markdown link's target ends the link and a bracket may.
Links written before that, with the name as it is (`[Deck](/_assets/My Deck (v2).pdf)`, which markdown reads as text), are links all the same:
the renderer encodes the target of a link to `/_assets/…` or `/spaces/~<user>/_assets/…` that has a space in it, up to the file's extension before the closing bracket
(`EncodeUploadLinks` in `go/internal/pagefiles/uploads.go`, for pages, previews, task notes and comments; code aside; the file on disk stays as written).

## Importing pages

A folder of markdown notes, an Obsidian vault for one, or a DokuWiki becomes a folder of pages in the wiki, with the images and files its notes link to.
Every page is new, in a folder that isn't there yet (`my-vault`, `~/<you>/home/my-vault`, `<group>/my-vault`), and that folder's index page lists them and says what changed on the way.

The rule: rewrite only what Zonewiki would misread, keep the rest as written.
A note whose text needs no change comes over byte for byte.

The conversion is `mdimport.Convert` in `go/internal/mdimport/`: it reads the folder and writes nothing, and makes a plan (the pages' slugs and texts, the files and their names, the index page, the report).
It has two sources that make the same plan, markdown notes (`convert.go`) and a DokuWiki (`dokuwiki.go`, `dokusyntax.go`, `dokumask.go`, `dokuread.go`, `dokuinline.go`, `dokutable.go`), over what they share (`planner.go`: slugs and clashes, files' names, the report, the index page).
The server's own rules come to it as callbacks (`Options`): which part a page's path may have (`pagePart`), which name a note may not have (a folder's guide's), the name a file gets in the place's uploads, and the URL a link to it takes.

### Importing a zip in the browser

1. **Import pages** in the search list (`Ctrl+P`, type "import") opens `/import`; no button or menu leads there, only links: a new wiki's Getting started panel (Getting started in `docs/spec/routes.md`), a new space's home (A new space's import, there) and the example pages' `tour/index`.
   The form, on a sheet as the settings pages are, has two steps.
   **1. Zip your notes**: a card per source saying what to zip, each linking its section of the manual (`/help/importing#from-obsidian`, `#from-dokuwiki`, `#from-a-folder-of-markdown`):
   an Obsidian vault's folder, a DokuWiki's `data/` folder (its pages and media, not their history), a folder of Markdown files.
   **2. Upload it**: the zip; the **Space** the pages go into (the main space, a group of yours, only you, each private space of yours: the spaces the user writes in; `for=` and `private=1` set where it starts, `for=private:<space>` a private space, as New list… names it); to a user in no group and with no private space who writes in the main space it is a **Private** box instead, and to one who writes in neither a select of only "Only you" and their private spaces; then the folder in it.
   It asks for no format: what the zip holds is seen from it (What an import converts, below): markdown notes, an Obsidian vault or a DokuWiki.
2. **Upload** sends the zip.
   The browser sends it with its progress (`js/importform.js`, by `XMLHttpRequest`: fetch has none): a bar (`<progress>`) under the form and "Uploading: 35% (230 MB of 640 MB)", Upload disabled and a **Cancel** beside it that stops the upload; once all is sent, what the server does with it and how far it is.
   The server answers as soon as it has the zip (`{"progress": "/import/progress?id=<id>"}`) and works on in the background (`importjobs.go`), so no proxy's timeout cuts a long import off; the script asks that address until the report is there: "Waiting for another import …" (one zip is worked on at a time in the wiki, as an import holds all its pages' texts in memory), "Unpacking: 8,200 of 14,000 files", "Checking the pages: 3,100 of 9,000 pages", with **Cancel**, which stops the work.
   The page's address is the upload's meanwhile (`/import?id=<id>`), so a reload goes on showing how far it is, and the upload goes on with the page closed; a restart of Zonewiki ends it, and it is uploaded again.
   With a dialog open by the time the zip is taken in (a new note's), the page stays, and the form links to the report.
   Without JavaScript the form posts as it is, is answered when the work is done, and the browser shows what it shows.
   The folder is the one typed, or one named after the zip (`My Vault.zip` → `my-vault`), in the place chosen (`~/<you>/home/my-vault`, `~/<you>/<space>/my-vault`, `<group>/my-vault`).
   A Space the uploader can't choose (a private space removed in another tab since the form, a group left, another's) is refused, 400 "choose another Space": never read as the main space (`importUpload`; `ImportFolder` too gives such a private space no folder).
   A folder that is there already, or not one you may write into, is refused before the zip is unpacked, so nothing clashes; a folder holding only empty folders (what an undone import leaves) counts as not there.
3. The answer is a 303 to the report, `/import?id=<id>`, with **Import** and **Cancel**: nothing is in the wiki yet.
   Reloading it sends no zip again and converts nothing again: what the report shows is what the upload's conversion found, kept in the waiting import's `import.json` (`keepReport`); only its uploader sees it, anyone else, or an id gone (imported, cancelled, past its hour, or dropped by a newer upload in another tab), gets 404 with "This import isn't waiting any more: …", the same words for all.
   The script asks for JSON instead (`Accept: application/json`, `uploadAsks`), and gets from the progress' address `{"report": "/import?id=<id>"}`, the address it then goes to, and from either a refusal's `{"error": "…"}` with the refusal's status; a check's refusal before the route (a viewer's 403, a body too big to read) stays plain text.
   It says how many pages and files will go into which folder, whether it is an Obsidian vault or a DokuWiki (`Report.Source`), and the report's lines under the headings of the index page (The import's index page, below): names changed and clashes, links with several targets and the one chosen, links to nothing, what was lost, files left out.
   Where the folder lies in one that is open by a share link, it says that strangers with the link read what lands there, or that it can't be told, to whom a page's line says it (The file row in `docs/spec/rendering.md`).
   It says the same of the place's home page, which gets the import's line, where a share link shows that.
4. **Import** writes the pages, in one commit (`ImportOp`: "Import 214 pages and 87 files from My Vault"), and opens the folder's index page; the home page of the place gets a line linking it.
   **Undo** on Changes takes the whole import back.
   **Cancel** drops what was uploaded and goes back to the form.
   While either runs, both buttons are disabled and the one clicked says "Importing …" or "Cancelling …": the server's work, with no percentage.

Who may import: anyone who may write, into where they may write (the shared wiki, their private folder, a group's they are in); not a viewer, not a visitor of a public wiki.

A zip holding one folder (a vault zipped as its folder, `My Vault/…`) is that folder's notes, and the index page is named after it; any other zip is named after the zip.
A DokuWiki's `data/` folder zipped as its folder (`mdimport.LookAt`) is named after the zip, `DokuWiki` when the zip is called `data` too: "data" says nothing of the wiki (`importName`).
A vault's `.obsidian/`, `.trash/` and `.git/` are never unpacked, nor a Mac's `__MACOSX/` or a link; of a DokuWiki only `pages/` and `media/` are.
What is left out is told from the zip's list of names, before anything is written (`lookIntoImport`).
That `.obsidian/` was there makes the folder an Obsidian vault all the same (`Options.Obsidian`).

A note that would become a folder's guide (`AGENTS.md`, `CLAUDE.md`: a guide is an admin's, written on purpose; Guides in `docs/spec/mcp.md`) is imported as `agents-`, `claude-`, and the report's Renamed says why: a page of that name would be a guide for assistants.

### What an upload may be

| Limit | Refused with |
|---|---|
| The zip at most upload-max (100 MB unless set; Request bodies in `docs/spec/security.md`) | "The zip is too large: an upload may be at most 100 MB" (413) |
| What it unpacks to at most four times upload-max, and at most what the wiki has room for under storage-max | "The zip holds too much" (413), "The wiki has no room for what the zip holds" (507); where the room is found none and then some (room made meanwhile), "The wiki's room changed as the import began: try again." (409) |
| Its list of all it holds, unpacked or not, at most 32 MB, some 200,000 files (`importMaxList`): it is read into memory, its names gone through without keeping more of them (`TestLookingThroughAZipKeepsNoNames`) | "The zip holds too many files to look through" (413) |
| At most 20,000 files and folders that are unpacked (`importMaxEntries`), counted before anything is written: what is left out (above; a DokuWiki's `cache/`, `attic/`) doesn't count; and at most as many folders made for them, those too that only a file's name has | "The zip holds more than 20000 files and folders to import, more than one import takes. Import its folders in parts, each into a folder of its own; links between the parts then lead nowhere until you point them again." (413) |
| None of those more than 100 folders deep, one in another (`importMaxDepth`), told before anything is written too | "The zip holds “a/b/c…”, which lies more than 100 folders deep, one in another, deeper than an import takes. Move it up, or leave it out of the zip." (413), its path cut to 60 characters; here as in the refusals below, a character that turns the direction of the text is written as its escape (`\u202e`) |
| Every name inside the folder unpacked into (no `..`, no `/` first, no backslash or control character, UTF-8), only files and folders, no file twice | "not a zip of notes: the name … in it" (400) |
| Every name one the server can write (a file's name at most 255 bytes on most systems) | "Nothing was imported: "n/xxx…" in it can't be written here: file name too long." (400): the zip's own name for it, never the path on the server (`notWritten`); a fault of the server's disk (no space, no permission, an I/O error) is no refusal: "something went wrong on the server" (500), the error with its path in the log (`zipBroken`) |
| Not a zip at all, or cut off | "not a zip of notes (a zip): …" (400) |
| No `.md` file in it, and no DokuWiki's page | "The zip holds no markdown notes" (400) |
| What the plan writes has room under storage-max | "The wiki is full" (507) |

The limits are measured (`tests/bench_import.py`, The bench in `docs/spec/testing.md`): a vault of 5,000 notes and 500 pictures (a 35 MB zip) uploads in some 3 s and imports in 5 s on a desktop, and one of 20,000 entries in 11 s and 19 s, with 350 MB of the server's memory at most (a zip made to have the largest list, 32 MB of names, each some 100 folders deep, takes some 200 MB for a moment before it is refused); a NAS takes several times as long, which a proxy's timeout may cut short while the import goes on.
Fewer entries would split a big vault, and an import keeps the links of its own notes only: a slow import is the lesser cost.
A zip of pictures unpacks to some 1.2 times its size, a vault of text alone to 3 or 4: four times upload-max holds that, and stops a zip bomb.

Every refusal answers with the form again, its reason above it; the zip too large too, whether its length says so before it is read or it is found so as it is read.
Sent by the script, a refusal stays on the page: the answer's reason (its `error`, else a plain text answer's text, else its status) goes in the form's error line above it, the Space and folder chosen kept, and a lost connection is said there too ("The upload failed: the connection to the wiki was lost. Try again.").
A zip over upload-max is refused in the browser already, as it is chosen (`js/importform.js`): under the field, "“dump.zip” is 230 MB." and the refusal, and Upload sends nothing until a smaller one is chosen, so no one waits for an upload only to be refused.

### The waiting import

Between Upload and Import the upload waits in `.zone/imports/<id>/` (a random id): what was unpacked (`notes/`) and `import.json` (the uploader's name, the folder, the name, whether it was a vault, when, and the report the upload's conversion made, for `/import?id=`).
The zip itself is written there only because a zip is read by seeking in a file, and it is deleted as soon as it is unpacked, before the report is shown.
Nothing of it is in git (`.zone/` is not), in an export (`zonewiki export` takes a clone and the settings file), or shown by any route; only its uploader sees the report, imports or cancels it.
Import converts it again, so a file's name in the uploads is the one free then.

| When | The waiting folder |
|---|---|
| Import, the commit made | Removed |
| Import, refused or its commit failed | Kept, so Import can be tried again (the report shows why) |
| Cancel | Removed at once; while the zip is still worked on, as that stops |
| The same user uploads again | Removed: one waits per user, the new one in its place |
| An upload refused or cut off half way | Removed before the answer |
| Neither clicked for an hour | Removed: looked for at every request to an import route |
| Its `import.json` there but can't be read | Kept until its folder is an hour old (the folder's own time, as for an upload under way), said in the log, then removed; Import and Cancel find no import meanwhile |
| Zonewiki stopped or crashed meanwhile | Removed at the next start, with all of `.zone/imports/` |

There is no timer of its own: the next import request, or the next start, does it (`SweepImports`, `clearImports` in `go/internal/wiki/imports.go`).

### What an import converts

| In | What is converted |
|---|---|
| Any folder | Paths and titles; links between the notes (wikilinks and markdown links, relative ones too); images and files the notes link to or embed (`![[pic.png]]`); frontmatter |
| An Obsidian vault | Also inline `#tags`, `%%comments%%`, `==highlights==`, embedded notes (`![[Note]]`), block references, the callout kinds |
| A DokuWiki | Its pages and media, its links, headings and inline formatting to markdown (A DokuWiki, below) |

A folder is an Obsidian vault when it has an `.obsidian/` folder, or when the caller says so (`Options.Obsidian`: an unpacking that left `.obsidian/` out saw it).
A folder is a DokuWiki when it holds `pages/` with a `.txt` page in it (DokuWiki's `data/` folder zipped) or `data/pages/` with one (a whole install zipped), and no markdown note (`.md`) anywhere, but in a whole install's own code (`lib/`, `inc/`, `vendor/`, `bin/`, `conf/`, whose `README.md` files are no notes) and in its `media/`, `media_attic/` and `attic/` beside `pages/` (a `.md` file uploaded as media is no note).
A folder with notes is markdown notes, whatever else it holds: its `.txt` files are files like any other, left out unless a note links to them.
A folder that can't be read while this is looked at fails the import, never taken for one kind or the other.
In any other folder Obsidian's syntax is left as written, but for an embedded file (What imported links become).
Notion, Logseq and Dendron exports are folders like any other.

### Paths and titles of imported pages

| A note's path | Becomes |
|---|---|
| `My Note (2024).md` | `my-vault/my-note-2024`: each part slugified (`mdtext.ToSlug`) |
| `Bücher/Lesen.md` | `my-vault/b-cher/lesen`: a slug keeps a–z, 0–9 and `_` |
| `日記.md` | `my-vault/note`: a part with nothing left is `note`, reported |
| `Note.md` and `note.md` | `my-vault/note` and `my-vault/note-2`: a clash gets `-2`, `-3` … in the order of the paths, reported |
| `con.md` | `my-vault/con-`: a part the wiki refuses for a page (`pagePart`: a device's name, a `:`) gets a `-`, reported |
| `AGENTS.md`, `sub/CLAUDE.md` | `my-vault/agents-`, `my-vault/sub/claude-`: a page of that name would be a folder's guide (the server's `NoteRefused`), reported; a folder so named keeps its name |
| `index.md` at the folder's root | `my-vault/index-2`: the index page has the name, reported |
| `_templates/Daily.md`, `.drafts/A.md` | `my-vault/templates/daily`, `my-vault/drafts/a`: the wiki skips `_` and `.` folders, so the first character goes |
| `.obsidian/`, `.trash/`, `.git/` | left out, with all in them |
| `.DS_Store` and other hidden files | left out |
| `*.canvas`, `*.base`, `*.excalidraw.md`, `*.excalidraw` | left out, reported |

Notes and folders each have their own names in a folder, so a page `note` and a folder `note/` can stand side by side.

Obsidian's title is the file name, Zonewiki's the first `# ` heading (The title in `docs/spec/rendering.md`):
a note without a `# ` heading (outside its frontmatter and code) gets `# My Note (2024)` on top, after its frontmatter, and a blank line under it.

### Which note or file a link finds

A link's target is looked for in this order, case ignored, `.md` optional and letters composed (a Mac writes `ü` in a file's name as `u` and a mark, a note as one letter), and the first rule that finds a file wins:

1. the path from the folder's root;
2. the path from the linking note's folder (a markdown link, or a wikilink starting `./` or `../`);
3. a path's end (`[[folder/Note]]` finds `a/folder/Note.md`);
4. the base name.

When one rule finds several, the one in the linking note's folder wins, else the shortest path, else the first by name; the link is reported with what it could be and what was chosen.
A markdown link that finds one file from the root and another from its note's folder takes the root's and is reported too.
A markdown link's target may be percent-encoded (`Other%20Note.md`) or in angle brackets (`<Other Note.md>`).

### What imported links become

Links in the wiki are paths from its root (Did you mean in `docs/spec/rendering.md`), so every link to a note is rewritten to its page's full path.
Code is left alone (`mdtext.MaskCode`).

| Written | Becomes |
|---|---|
| `[[My Note]]` | `[[my-vault/my-note\|My Note]]`: the written text is the label |
| `[[My Note#Heading]]` | `[[my-vault/my-note#Heading\|My Note › Heading]]` |
| `[[My Note\|alias]]` | `[[my-vault/my-note\|alias]]` |
| `[[My Note#A#B]]` | `[[my-vault/my-note#B\|My Note › B]]`: the last heading |
| `[[Note#^blockid]]` | a link to the page, reported as lost |
| `[x](Other%20Note.md)` | `[[my-vault/other-note\|x]]`; with no text, the note's name is the label |
| `![[pic.png]]`, `![[pic.png\|300]]`, `![[pic.png\|alt\|300]]` | `![](URL)`, `![\|300](URL)`, `![alt\|300](URL)` (Image sizing in `docs/spec/rendering.md`); a height (`300x200`) goes |
| `![[file.pdf]]`, `[[file.pdf]]`, `[[file.pdf#page=3]]` | `[file.pdf](URL)`, `[file.pdf](URL#page=3)` |
| `![](img/pic.png)`, `[x](files/a.pdf)` | the same link to the file's URL, its title kept |
| `![[Other Note]]`, `![x](Other Note.md)` | a link to the page, reported as lost |
| a link that finds no note or file | left as written (a missing page), reported |
| `[[#Heading]]`, links elsewhere (`https:`, `mailto:` …), `[x](#anchor)` | as written; `[[#^blockid]]` reported as lost |

The URL is the file's in the uploads of the place the pages go to.
A wikilink in a table's row, written with `\|`, keeps `\|` in what it becomes.
In a folder that is no Obsidian vault, `![[…]]` is an embed only where it finds a file of the folder (a part of a vault zipped, without its `.obsidian/`); of a note, or of nothing, it stays as written and isn't reported.
An embedded file's path that finds only a file of that base name elsewhere (`![[2023/pic.png]]` with `img/pic.png`) finds nothing there; in a vault it takes that file, and the report says so (Links with several targets).

### Imported files

Only a file a note links to is copied, into the uploads of the place the pages go to (`main/_assets/`, `~/<you>/home/_assets/`, `<group>/_assets/`).
It gets its name there once, in the order of the paths: the same file linked twice is one file, and two files of the same name in different folders get `pic.png` and `pic-2.png` (the server's `freeUploadName`).
A file with no name an upload can have is left out and reported, and links to it stay as written.
A file no note links to is left out and reported.

### Obsidian's own syntax

In an Obsidian vault, outside code:

| Written | Becomes |
|---|---|
| `#tag`, `#a/b` | added to the frontmatter's `tags:` (`mdtext.AddFrontmatterTags`, which writes `tags:` as one line), and left in the text as written; a nested tag keeps its `/` (`a/b`), which the `#a/b` filter finds |
| `%%comment%%` | removed, with a space before it; one on lines of its own goes with its lines |
| `==text==` | `<mark>text</mark>` |
| ` ^blockid` at a line's end, `^blockid` on a line of its own | removed (the line stays, empty) |
| `> [!tip] Title`, `> [!note]-`, `> [!example]` | `> [!TIP]` and `> **Title**` on a line of its own, then an empty `>` line; the fold sign (`-`, `+`) goes; a kind that isn't one of Zonewiki's five gives its name as the title (`**Example**`) |
| ```` ```dataview ```` blocks, `key:: value` fields, Tasks-plugin dates and signs (`📅`, `🔁` …) | as written, counted in the report as lost |
| Math, Mermaid, checkboxes | as written (a checkbox stays a checkbox, not a task) |

A tag is Obsidian's: `#` after a space or at a line's start, then letters, digits, `_`, `-` and `/`, not digits alone (`#123`, `#2024/11`).
So a heading's `# `, a `#` in a URL or in a word, and one in code are no tags.

Obsidian's kinds on Zonewiki's five (Callouts in `docs/spec/rendering.md`):

| Obsidian | Zonewiki |
|---|---|
| note, abstract, summary, tldr, info, todo, question, help, faq, example, quote, cite, any other | NOTE |
| tip, hint, success, check, done | TIP |
| important | IMPORTANT |
| warning, attention | WARNING |
| caution, failure, fail, missing, danger, error, bug | CAUTION |

Frontmatter carries over in every folder: other keys stay, `aliases` too, as a key.

### A DokuWiki

A DokuWiki's `data/` folder zipped (or a whole install, which has it) is imported from its `pages/` and `media/` alone.
Everything else in it is left out unread (`meta/`, `cache/`, `index/`, `locks/`, `conf/`, `lib/` …); the report's Left out says once that `attic/`, the pages' older versions, isn't imported.
A file in `pages/` that isn't a `.txt` page is left out, reported.

| In the DokuWiki | Becomes |
|---|---|
| `pages/wiki/syntax.txt` (the page `wiki:syntax`) | `my-wiki/wiki/syntax`: each part of the id slugified through the import's naming (`mdtext.ToSlug`, the server's `pagePart`), so `_` stays and a clash is renamed and reported as for notes |
| `pages/b%C3%BCcher.txt` | `my-wiki/b-cher`: a name DokuWiki wrote percent-encoded is its id's letters first |
| `pages/a%2Fb.txt`, `pages/a%2Fb/` | `my-wiki/a-b-`: a name whose letters hold a `/` is refused as a part (`-`, reported), so it never lands on `pages/a/b.txt`'s page |
| `pages/wiki/start.txt` (a namespace's start page) | `my-wiki/wiki/index`, the folder's index page; it takes the name before a page called `index`, which becomes `index-2` |
| `pages/start.txt` (the wiki's start page) | the top of the import's index page: its text (and title), then what the import adds below it (The import's index page) |

A page's title, a link's label, is its first heading as written, else the last part of its id (the import's name for the wiki's start page).
A page without a level 1 heading gets its title as one, so the wiki's title and the links' labels agree: its first line, when that is the heading the title comes from, becomes `# ` (`===== Intro =====` on top is `# Intro`), else `# <title>` goes on top, as a note gets its name.
The index page lists a page by its id (`wiki:syntax`).

**Links.**
An id is resolved as DokuWiki does with its default settings (its `conf/` isn't read): lowercase, deaccented (`[[Über]]` is the page `ueber`, `ß` `ss`, `é` `e`: a Latin letter loses its marks, `ä`, `ö`, `ü`, `æ`, `œ` and a few others are spelled out as DokuWiki's table has them), a space or another sign an id doesn't keep becomes `_` (a `/` too: `[[a/b]]` is the page `a_b`, DokuWiki's `useslash` being off), and `;` parts it as `:` does.

| Written in `wiki:syntax` | Becomes |
|---|---|
| `[[ns:page]]`, `[[:ns:page]]` | `[[my-wiki/ns/page\|Title]]`: from the root; the page's title is the label |
| `[[page]]`, `[[.:page]]` | `[[my-wiki/wiki/page\|Title]]`: no `:`, or `.` first, is in the page's own namespace |
| `[[..:page]]` | `[[my-wiki/page\|Title]]`: the namespace above |
| `[[~sub]]` | `[[my-wiki/wiki/syntax/sub\|Title]]`: below the page itself |
| `[[ns:page\|text]]` | `[[my-wiki/ns/page\|text]]` |
| `[[ns:]]` | the namespace's start page (`ns:start`, else `ns:ns`, else the page `ns`) |
| `[[ns:page#a_section]]`, `[[#a_section]]` | `[[my-wiki/ns/page#A Section\|Title › A Section]]`: the heading whose DokuWiki anchor it is, made as DokuWiki's `sectionID` makes it (the heading as an id without `:` and `.`, digits, `_` and `-` off its start: `1. Install v2.0` is `#install_v20`, `42` is `#section42`; a Zonewiki wikilink names the heading); one the page hasn't is the anchor with spaces for `_` |
| a page the DokuWiki hasn't | a wikilink to where it would be (`[[my-wiki/ns/nowhere\|ns:nowhere]]`), reported in Links to nothing |
| `[[https://example.com\|text]]`, `[[www.example.com]]` | `[text](https://example.com)`, `<http://www.example.com>`; a URL whose scheme makes no autolink (`x://a`) shows itself as the link's text |
| `[[someone@example.com]]`, `[[mailto:someone@example.com\|text]]` | `<mailto:someone@example.com>`, `[text](mailto:someone@example.com)` |
| `[[wp>Main Page]]`, `[[doku>syntax]]` … | a link by DokuWiki's stock shortcuts (`wp`, `wpde` and the other Wikipedias, `doku`, `rfc`, `man`, `google`, `go`, `amazon`, `phpfn`, `paypal`, `skype`, `callto`, `tel`), the name as its text |
| a shortcut of the DokuWiki's own (`[[foo>bar]]`), a Windows share (`[[\\server\share]]`) | its text, reported as lost |
| a link to a heading with `[`, `]` or `\|` in it | the heading without them in the wikilink |
| an image as a link's text (`[[page\|{{pic.png}}]]`) | a link with the page's title, reported as lost: a wikilink's text can't hold an image |
| an image as the text of a link elsewhere (`[[https://example.com\|{{pic.png}}]]`) | the image in the link: `[![](URL)](https://example.com)` |
| a file as the text of a link elsewhere (`[[https://example.com\|{{doc.pdf\|D}}]]`, `{{pic.png?linkonly}}`) | its caption or name as the link's text, reported as lost: markdown has no link in a link; the file isn't counted as linked |

**Media.**
A media id is resolved as a page's is, in `media/`; only a file a page links to is copied (Imported files), and an unlinked one is reported as left out.

| Written | Becomes |
|---|---|
| `{{wiki:pic.png}}`, `{{pic.png}}` | `![](URL)` |
| `{{wiki:pic.png?200\|caption}}`, `?200x100` | `![caption\|200](URL)`: the width stays, a height goes (Image sizing in `docs/spec/rendering.md`) |
| `{{ :pic.png }}`, `{{pic.png }}` | `![](URL)`: the spaces, DokuWiki's alignment, go |
| `?nolink`, `?direct`, `?nocache` | dropped |
| `{{wiki:pic.png?linkonly}}`, `{{doc.pdf\|caption}}` | `[pic.png](URL)`, `[caption](URL)`: a link to the file, its caption or name the label |
| `{{https://example.com/x.png?50}}` | `![\|50](https://example.com/x.png)`; another external file a link |
| `{{page>ns:p}}`, `{{tag>a b}}`, `{{indexmenu>…}}` (a plugin's) | as written, reported as lost |
| a file the DokuWiki hasn't, `{{ns:pic.png?200\|caption}}` | ``caption (missing file: `ns/pic.png`)``, without a caption ``(missing file: `ns/pic.png`)``: the path its id means; its parameters go; reported in Links to nothing |
| a reference that names no file (`{{ }}`, `{{ns:}}`) | its text (escaped, as DokuWiki's text is), reported in Links to nothing |

**Headings and inline formatting.**

| Written | Becomes |
|---|---|
| `====== H ======` … `== H ==` | `# H` … `##### H` (six `=` a level 1 heading, two a level 5; more than six a level 1); its text is text, nothing in it converted |
| `**bold**`, `//italic//`, `__underline__` | `**bold**`, `*italic*`, `<u>underline</u>`; spaces inside the marks move outside them; one that ends where the same one starts goes on (`**a****b**` is `**ab**`) |
| `''mono''` | a code span, its text as written; `%%…%%` and `<nowiki>` in it lose their delimiters (`''%%a*b%%''` is `` `a*b` ``), and monospace beside monospace is one span |
| `<del>`, `<sup>`, `<sub>` and their closing tags, bare | the same tags, written by the converter (Raw HTML in `docs/spec/rendering.md`); one with attributes is text |
| `\\ ` in a line, `\\` at its end | `<br>` |
| a bare URL | an autolink (`<https://example.com/a>`) for `http`, `https` and `ftp`, which Zonewiki links, else its text; a `.`, `,`, `)` … ending a sentence after it is text; a `//` in it is never italic, one at its end is |
| an address without a scheme (`www.example.com/a_b`) | a link that shows it as typed: `[www.example.com/a\_b](http://www.example.com/a_b)` |
| where such an address ends | its host is letters (`bücher.de` too), digits, `-`, `.` and a `_` in a name; after it only a port (`:80`) and what starts with `/`, `?` or `#` go on in it, anything else is text (`www.example.com's`, `„https://example.com“`); a `\\` that is a line break ends it, in its path too |
| `((text))` in a link's text or a file's caption | the footnote just after the link or the file |
| a link in a file's caption, a bare URL or emphasis in a link's text or a caption | text |

`<code>`, `<file>`, `<nowiki>`, `%%…%%`, `<html>` and `<php>` are taken as written: nothing inside them is converted (Blocks, below).
Lines of such text in a table's cell, a footnote, a link's text, a caption or a heading become one line.
A link's or a file's target and a bare URL come first, as in DokuWiki: `%%`, `<nowiki>`, `''` or `((` in a target is part of it, and so is `%%` in a bare URL's path, which the others end; what would end a markdown URL is percent-encoded (`escapeURL`).
`%%` right after a `://` or a URL's host, or after a parenthesis, a `'`, a `*` or a cell's border that follows a URL, is no part of one: `//Note://%%*x*%%` is an italic "Note:" and `*x*` as written.

**It is read once, left to right.**
`mask` (`dokumask.go`) goes over the page and holds aside what is taken as written, a mark in its place; the page's text, its title and the headings its links name all come from it.
The block pass (`dokusyntax.go`) goes over the lines, and each line's text is cut into tokens (`lex`, `dokuread.go`), which are turned into markdown by where they stand: running text, a link's text, a wikilink's label, a caption.
`mask` steps over links' and files' targets and URLs with the lexer's own functions, a mark is read where it stands, and nothing converted is read again, so text as written can't end up as syntax, nor a piece of the output be taken for DokuWiki's.
Each step takes time linear in the page's length, whatever is left unclosed in it (`TestLongDokuWikiInputsConvertInLinearTime`): an uploaded zip can't hold the server up with a long line.

**DokuWiki's text is text.**
What the converter writes for DokuWiki's syntax (headings, links, images, lists, tables, emphasis, `<u>`, `<del>`, `<sup>`, `<sub>`, `<br>`, code, footnotes, callouts) is its own markup; every piece of the DokuWiki's text in between (a line's, a heading's, a list item's, a table cell's, a link's text, an image's caption, a page's title on top) goes through one escaper (`escapeText`), so no HTML, markdown or Zonewiki syntax DokuWiki didn't mean comes of it: no tag, entity, link, wikilink, embed, code span, fence, emphasis, math, mention or image width.
It escapes every sign markdown or Zonewiki reads, wherever it stands and whatever stands beside it (no look at the text around it, which may be the converter's markup): so escaped pieces and the converter's markup can stand in any order without making anything.

| Written | Becomes |
|---|---|
| `\`, `` ` ``, `*`, `_`, `[`, `]`, `<`, `>`, `$`, `@`, `~`, `&`, `!`, `#` | escaped with a backslash: `a\_b`, `\$5`, `\@alice` (no tag, entity, link, wikilink, embed, footnote, code span, emphasis, strikethrough, math, mention or heading) |
| `\|` | `&#124;`: a table splits a row at `\|` even escaped, and an image's caption would read `\|300` as a width |
| a line starting `- `, `+ `, `1. `, `1) `, `: `, or only `=` or `-` (no rule, `-- --` neither), with `:` around it or not | the sign escaped: `\- not a list`, `1\. not a list` |
| a footnote at a line's start with a `:` after it (`((n)): text`) | `[^1]\: text`, or it would be the footnote's own text |
| a line that converts to one tag alone (`<del>`, `\\` as `<br>`) | the tag with `&#32;` after it: an inline tag, not an HTML block's start (whose lines after it would be raw) |
| an address in text as written, a page link's text (`%%http://example.com%%`) | `http\://example.com`, `www\.example.com`, wherever the renderer would link it: text stays text, and the link would take the markup after it for the address's end |
| monospace with an `@` in it right after a word (`x''@b.c''`) | ``x<wbr>`@b.c` ``: the renderer would link a mail address from the word into the code, and what follows it would be no code |
| an address in a heading (`== www.example.com ==`) | as written, which the renderer links: the heading's line is the page's title, and no markup stands after it |
| a smiley (`:-)`) | as written |

A line's start is escaped on the finished text, each line of text as written that spans several too, and so is a footnote's start and a missing file's caption at one (`((- b))` is `\- b`): a footnote holds blocks as a page does.
The blanks such a line starts with go, but for one: more would make it code, or part of the list item above.

A wikilink's label is escaped for what its label reads (markdown, its HTML escaped by the renderer: no `<` or `&` escaped), its `[`, `]` and `\|` taken out.

A page is read without its byte order mark and with `\n` line ends; the private-use signs U+E000 to U+E003 become `�`: the converter marks what it holds aside with the first two, and the renderer its task references with the others (How references are rendered and resolved in `docs/spec/rendering.md`), so a page never holds a mark of its own.

#### Blocks

| Written | Becomes |
|---|---|
| `  * item`, `  - item` (two spaces or a tab a level) | `- item`, `1. item` (each numbered one `1.`, markdown counts), a level nested under its parent's text, a level DokuWiki skips not skipped; an item without text goes |
| lines indented two spaces or a tab, not a list | a fenced code block, the indent gone, nothing inside converted |
| `<code>`, `<code php>`, `<code php a.php>`, `<file …>`, on their own line or in one | a fenced code block on its own lines, `php a.php` its info (the language first; `-` none, options in `[…]` go, a backtick goes), its fence longer than any run of backticks inside |
| `<html>`, `<HTML>`, `<php>`, `<PHP>` | a fenced code block `html` or `php` (never raw HTML), reported as lost |
| `<code>`, `<file>`, `<nowiki>`, `<html>`, `<php>` never closed | text, as DokuWiki shows it: the rest of the page converted as if it weren't there, reported as lost ("never closed") |
| `> text`, `>> text` | `> text`, `> > text`; a line at another level than the one before starts its own paragraph |
| `----` (four or more) | `---`, a blank line before and after (on a page's first line after a blank one, so it is no frontmatter) |
| `<note>`, `<note tip>`, `<note important>`, `<note warning>` … `</note>` (the note plugin), at a line's start and end | a callout (`> [!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]`; another kind a note), its text converted as the page's, a code block in it too; a note with another in it, at its own text's start or a later line's, is no box but text (reported as lost), the one in it on a line of its own a box |
| `((text))` | a markdown footnote `[^1]`, numbered in the page's order, its text (converted) at the page's end |
| `%%text%%`, `<nowiki>text</nowiki>` | the text, every sign markdown reads escaped |
| `<wrap>`, `<WRAP>`, another tag DokuWiki hasn't, `~~NOTOC~~`, `~~NOCACHE~~`, any `~~WORD~~` | kept as text (escaped), reported as lost once a page |

A list, a table, a code block, a quote, a callout and a rule stand apart from the text around them by a blank line, so markdown never runs a following line into them.

#### Tables

| Written | Becomes |
|---|---|
| rows starting `^` or `\|` | a markdown table; a body row of fewer cells keeps its own (markdown fills it) |
| a first row of `^` cells only | the header row, padded with empty cells to the widest row |
| a first row with a `\|` cell | a row of the body under an empty header row (markdown has no table without one) |
| `^` cells in a later row, or beside `\|` ones | bold cells, reported as lost |
| `\| ::: \|` (a row span), `\|\|` (a column span) | empty cells, reported as lost |
| `\|  right\|`, `\|  center  \|`, `\|left  \|` | the column's alignment (`--:`, `:-:`) when all its cells with text under the header agree, else none |
| a `\|` in a cell's text, a link's or an image's | `\|` |

### The import's index page

The index page `<folder>/index` has the folder's name as its title, says what was imported (a folder of markdown notes, an Obsidian vault or a DokuWiki, how many pages), lists every page by a wikilink to its full path, labelled with the note's path, and keeps the report, a section for each kind that has lines:

| Section | Lists |
|---|---|
| Renamed | a note or folder whose slug isn't its name slugified: a part with nothing left, a clash, a part refused, the index's name |
| Links with several targets | a link that found several, and the one chosen |
| Links to nothing | a link that found no note or file |
| Lost on the way | what has no equivalent: block references, embedded notes, Dataview and Tasks-plugin syntax |
| Left out | files no note links to, files with no name an upload can have, canvases, bases, Excalidraw drawings |

A DokuWiki's start page heads it: its text and title come first (the folder's name the title when it has no level 1 heading), then the line saying what was imported, the list and the report.

A line names the note's or file's path first, in code (`` `a.md`: `[[Nowhere]]` finds no note or file ``), and the lines are in the order of the paths.
The pages and files of the plan are in that order too.

## Mobile editor

On screens ≤640px the editor is the page's phone view: no card, the top bar with Preview, Done and ⋯ at its end and the editor's bar under it, both stuck at the window's top, the title and the text below, the preview under it when shown.

- The top bar's row has **Preview** (`#mobile-preview-btn`, class `mobile-only`, markdown only), which calls the same `togglePreview()` as F2, **Done** and **⋯**.
- The bottom action bar is hidden while editing (`body.editing`): the keyboard uses that room.
- The textarea font is 16px on mobile so iOS Safari doesn't zoom in on focus.
- The switch, Rename… and Delete… are in the ⋯ menu as on every screen; it opens as a bottom sheet, as the view's.
- The formatting bar scrolls sideways, its buttons finger-sized, and keeps the keyboard up (How the bar fits, above).
- The visual editor's toolbar is in the editor's bar too, at the window's top (The phone bar under The visual editor's toolbar, below); what to try by hand on phones: Phones, by hand in `docs/spec/testing.md`.

## Several editors

What happens when a page changes under an open editor: another editor's save, an assistant's write, an edit on disk.

### Merge on save

A save onto a page that changed since the editor loaded it is merged line by line from the text the editor started from, when the two changed different lines.
Lines both only added at one place are no clash either (two people adding items at the end of one list): both are kept, the lines already on the page first, then the save's (the one that arrives second), each side's lines whole and in their order, never interleaved; only the lines the save's addition begins with that the page's begins with too are written once (both adding the same lines gives them once, one adding a line more after them gives that line after), while lines the two share further on are written in each (two tasks both ending in a "due: Monday" line keep one each) (`TestMerge3Cases`, `TestMerge3KeepsAdditionsInTheOrderOfArrival`, `TestMerge3KeepsTwoAdditionsWhole`, `test_both_adding_an_item_at_a_lists_end_is_no_clash`).
That holds where the merge, as git's, finds a conflict with no line of the started-from text in it; an addition next to a line the other side changed or deleted (above or below it, as the line diff aligns them), or a change made with it, still clashes,
and two such places at most three lines apart, or apart only by lines with no letter or digit, are one clash, as git joins them.

- Auto-save merges only when the editor sends `merge=1` (it then takes the merged text into its textarea; an editor that doesn't would undo the other's change with its next save),
  and answers `{file_hash, merged: true, by, content, sent_hash}`
  (`content` the section's, with `start_char`/`end_char` and `sent_start`/`sent_end`, for a section edit;
  `by` whose change it met: the draft's last writer other than the saver, else the file's last commit's author, none where the draft's writers can't be read (the last commit's may not have written it);
  `sent_hash` the save's own text as a whole page, kept as a base).
- Done merges too and commits the result; the merged text isn't put into the field first, as the editor goes to the page.
- A clean merge rests on the page's text, so it joins the draft there (Another user's draft, below).
- A section edit is spliced into the text it came from, merged as a whole page, and gets its new range: the one section whose heading line is the one the editor's text starts with (`render.FindSection`).

**No merge** (409, Done's too; it says `by`, gives the file's hash, kept as a base, and for a whole page `conflict`, the merged text with git's markers) when:
the same lines changed on both sides (a line one side changed or deleted that the other changed, deleted or added next to),
the hash's text is no longer kept (an old tab, a restart),
a text is binary (a NUL byte in its first 8000),
or a section's heading isn't there exactly once afterwards.
A new page's editor's save before its first one gave it a hash (it sends `new=1`, the form's `editor-new`) onto a page someone else made since the editor opened is such a conflict too (`madeMeanwhile`), never a write over their page (`TestANewPagesAutoSaveOntoAPageMadeSinceIsAConflict`); Done's is the same 409, the text staying in the field under the banner; a save with no hash and no `new=1` (a script, Keep mine) writes as before, committing first what the page holds not in a version unless it is the user's alone (Another user's draft, below). A page made by the user's own save is no such conflict (`OwnNewPage`): it holds the save's text, or its text not yet in a version was last written by this signed-in user (never a visitor's, as all visitors are one; where another wrote after them, their stale save is the conflict, not written over the other's lines; where they wrote after another, the shared draft is committed first, as theirs naming the other, before their stale save writes, `TestJoinsOwnNewPageIsTheLastWriters`), as when the editor's `pagehide` save was sent while its first auto-save, which made the page, was on its way (`TestANewPagesSaveAfterItsOwnFirstAutoSaveIsNoConflict`); the same user's other tab on that new page is taken as theirs too.
Then the banner shows (A clash, below).

#### The texts merged from

Zonewiki keeps the texts behind recent hashes (`go/internal/pages/merge.go`) in two lists,
so a busy page's auto-saves don't push out the text an idle editor started from:
the texts handed out (`KeepGivenBase`: every text `/edit` gives, read_page's, a conflict's) and the texts saves write (`KeepBase`),
each the 200 most recent,
at most 20 MB,
and merges with Zonewiki's own `textmerge.Merge3` (`MergeText`, `MergeSave`; `go/internal/textmerge`), with git or without:
it merges as `git merge-file` does at the level git uses, the same merged text, conflicts and markers, but for lines both only added at one place, which it keeps both (above); held to git as its oracle by its tests (Merge3 in `docs/spec/testing.md`).
It is Zonewiki's own, not git's, as it takes less time (no process, no files: about 15 ms for a page of 5,000 lines with 50 changes a side) and works the same on every store.
A whole page's save on leaving (`leaving=1` or `keep_left=1`) may carry the text it was made from (`base`; the browser's copy of an unsaved text sends it, Limits of a copy kept in the browser):
where its hash is the save's `file_hash` and neither list has that text (a restart forgot it), it is kept as a handed-out text before the save is checked (`keepPostedBase` in `go/internal/web/editweb.go`), so the save merges, or its conflict offers Merge by hand, as it would have before the restart;
a `base` of another hash is ignored (`TestASaveCarryingItsBaseMergesAfterTheBaseIsForgotten`, `TestABaseOfAnotherHashIsIgnored`).
The hash check guards against a base that isn't the save's (a copy gone wrong), not against a user, who posts both `base` and `file_hash`:
so a base is taken only where the browser's copy sends it, a signed-in user's whole page's save on leaving, never an auto-save's, a section's or a visitor's (`TestABaseIsKeptOnlyForAWholePagesSaveOnLeaving`).
The server trusts the client's `leaving` and `keep_left` flags as it trusts `file_hash`, so a signed-in user with write on the page can attach a `base` to any save; that risk is accepted: such a base still has to hash to the save's `file_hash` (a 64-bit hash search to plant another text), and the list holds 200 texts, which that user could fill by `/edit` loads already.
Its texts' lines end in `"\n"`, as every page's do (the stores and the doors normalize them, `pagefiles.Newlines`); a `"\r"` is text in a line, and its markers end in `"\n"`
(git decides per conflict from the lines around it and ends its markers with `"\r\n"` where those do; no caller hands such line ends).

### A merged save in the editor

A merged answer goes into the textarea if it still holds what was sent, as one insert over only the lines that differ, their common start and end kept (`takeMerged` in `js/editsync.js`, `replaceChangedLines` in `js/surface-markdown.js`), which undo never takes back (Undo).
The caret and each end of the selection go by the line diff (`changedLineRuns`, Where a change landed): in a line the change kept, to the same column of that line;
in lines it changed, by their text against the text of the lines that replaced them: in the common start of the two the same offset, in their common end the same distance from the end (so the caret stays before the character it stood before), between them at the end of the new middle (`offsetMap`, `inRun`);
a backward selection stays backward;
the visual editor's selection goes by the same rule over the doc (`replaceChanged` in `js/visual/surface.js`, Each block keeps its source), and its insert is no undo step: Ctrl+Z takes back the user's own typing, mapped through the change, and leaves the change in (rule 4, What holds when a change lands);
a note under Done says "Merged bob's changes" (or "Merged changes made meanwhile") for 5 seconds (`#merge-note`).
The visual editor tints the blocks that came in (`applyText`'s blocks with no run kept: the other's, never the user's own) for 4 seconds (`zv-fresh`, `markFresh` in `js/visual/surface.js`): a ProseMirror node decoration, mapped through the typing after, that changes no text, selection or undo step, put on after the text is in (a mark that fails is only not shown); it fades out, or just goes with reduced motion. Keep mine of changes left puts the user's own text back: no mark.
Typed on meanwhile: the other's lines go in over the typing where they are other lines (Taken while you type, below);
where they aren't, the textarea is left alone, the editor takes `sent_hash` (and range) as its hash, and its next save, 2 s later, merges again from the text it sent (or brings up the banner).

#### Taken while you type

An answer that brings the other's changes while the user has typed since (a merged save's, the text sent; a live change's, Live changes below, the text last saved) still takes them, so someone typing with short pauses sees them at once, not only after a pause longer than a save's round trip (`takeWhileTyping`, `theirsOnMine` in `js/editsync.js`).
Its text (the page, or section, now) was made from a text the editor knows, the base: the text the save sent, or for a live change the text the editor last knew as the page's.
The line diff (`changedLineRuns`) gives the runs of lines the other changed (base to the answer's text) and the runs the user typed since (base to the field's text).
Where no run of theirs touches a line of a run of the user's or is next to one, counted in the base's lines (a line between them, at least), the field becomes its own text with theirs' runs put in: through the surface's `applyText`, as a merged text goes in (caret, selection and scroll kept, the lines marked as the other's), the note "Merged bob's changes" as for a merged save (a save's answer) or a live take.
The editor then notes the answer's text and hash as the page's: the dot stays on while the field differs from that text, and the auto-save the typing set, neither restarted nor delayed by the change landing, sends the field's text from that hash, an ordinary save (`test_typing_on_takes_the_other_persons_lines_before_a_pause`).
Where they touch or are next to each other, the field is left alone, as above: the next save lets the server merge, or brings up the banner. Nothing is decided inside a line.
Nothing is taken while an input method's composition is open (an IME, a dead key: the surface's `composing()`), as a text put in under it would commit, cancel or double what is composed, nor while something is typed in a box of the visual editor and not applied (`composing()` too), nor under the banner (A clash; a live change's answer that comes after it went up): the next save, or the question after, takes it.
The same holds for a section's editor (its text and the answer's are the section's) and on the visual surface (its text as markdown, the take its `applyText`).

### Where a change landed

When the markdown editor takes another user's change (a merged save, `takeMerged`, or a live take, `takeLive`: `applyText(t, {marked: true})`), a band in the accent colour lies over each run of lines that differs from the text it held for 4 seconds, then fades (`changeBands` in `js/surface-markdown.js`; at once under `prefers-reduced-motion`).
The runs come from a line diff (`changedLineRuns`, Myers' on whole lines, in `js/linediff.js`, for the visual editor to reuse), so two far-apart changes give two bands; lines only taken out give a thin band where they were.
The text held is the user's own, so their typing is never banded, only what came in (`test_a_merged_save_bands_only_the_other_users_lines`).
The bands are `.changed-band` divs beside the field, absolutely placed by `textCoords` (`js/completion.js`), `pointer-events: none` and `aria-hidden`: they never touch the text, caret, selection or undo.
Any input, a change of the field's width (a resize, the switch to the visual editor hiding it: a `ResizeObserver`), or a new take removes them, as the lines under them may move; Keep mine of changes left puts in the user's own text and lays none.
Bands that can't be laid are logged and left out: the take goes on as it would without them, never into `applyMerged`'s fallback to markdown (`test_bands_that_cant_be_laid_leave_the_take_alone`).
The browser tests shorten the time by `data-changed-ms` on the field.
The visual editor tints the blocks that came in instead (A merged save in the editor).

### Live changes

An open editor takes others' changes while its user pauses or types, not only at its own save.
Every 2 seconds (`POLL_EVERY` in `js/editsync.js`), while its tab is in front and someone used it since the last time (a key, the pointer, a scroll: `whileUsed` in `js/util.js`, so a tab left alone asks nothing, but for one an auto-save aborted), and when the tab comes to the front, it asks `POST /api/page-hash/<slug>?hash=<the hash it holds>` (`h=<its heading line>` for a section) whether the page changed (`takeLive` in `js/editsync.js`, in the save queue, so never across a save).

| The editor | What it does |
|---|---|
| Everything typed is saved, the page unchanged | nothing |
| Everything typed is saved, the page changed | takes the page as it is now as a merged save's text is taken (`applyMerged`, A merged save in the editor): no undo step (Undo; in the visual editor: Each block keeps its source), the note "Merged bob's changes", the new hash and section range |
| A section editor, only other sections changed (its text the same) | takes the new hash and range alone: no note |
| The text can't be put in (the visual editor can't show it, nor go to markdown) | nothing, no note, and not tried again for that hash |
| Typed since its last save, the page changed in other lines | takes the changes over the typing (Taken while you type): the note, the new hash and range, the dot still on; the auto-save, 2 s after the last key, saves from that hash |
| Typed since its last save, the page changed in the lines typed or next to them | takes nothing: the auto-save merges (Merge on save) or brings up the banner (A clash) |
| The banner up, Merge by hand's markers | asks without `hash`, takes nothing |
| Done sent, a new page not saved yet | asks nothing |

The answer is the page's hash alone (`{file_hash}`, `mdtext.ContentHash` of the file as the store reads it, no git) while it is the one sent;
changed, it adds the text (`content`, a section's with `start_char`/`end_char`, none where its heading isn't there once) and `by`, as a merged save's, and keeps the text as a given base, which the editor's next save merges from (The texts merged from), only where neither list has it (a hand edit, an assistant's write): a save's text is kept by the save, and an idle editor asking after each of a busy page's saves would otherwise push out the bases of editors typing on (`TestAnEditorsQuestionKeepsNoBaseTwice`).
Nothing is written: a save of the editor's unchanged text with `merge=1` would merge to the page's text, but a save of the text a page holds notes its writer where nobody is (`sameTextDraft`), and one with no hash commits another user's draft there first, so asking would make a version or a draft of someone who typed nothing.
Who may ask is who may open the page's editor (`refusePage`, `refuseWrite`), from an editor opened for them (Whom a save is for), a visitor of a wiki public to edit too (`visitorEdits`); it isn't use for the idle exit (`countRequests`, Started by systemd in `docs/spec/deployment.md`).

### Who else is editing

An open editor says in its file row, after who sees the page and in a tinted pill, who else has the page's editor open: "bob is also editing", or "bob is editing ‘Setup’" when bob's editor is a section's, several joined by commas (`#editing-note` in `file_row`, `editingNote` in `js/editor.js`).
The page's view says "bob is editing now" after the draft's words while another writer of it has its editor open, in their place while every writer has and the reader is none of them ("bob is editing now" for bob's draft; Edits not saved yet in `docs/spec/routes.md`).
On the wiki's guide neither is said to who is outside the main space, who doesn't read its past (Who is shown who else is editing in `docs/spec/security.md`).

It rides on Live changes' question: the editor asks once on opening and then as Live changes says, with `h` for a section's editor, also while it has typed (with `hash`, Taken while you type) or the banner is up (then without `hash`, so nothing comes to take).
Each question notes its asker as editing the page, on the section `h` heads in the page as it stands (`Pages.SeenEditing`): the heading's text without its marks (a setext heading's too), found as a save finds its section (`render.FindSection`), cut to 120 characters; an `h` that heads no section of the page once (made up, or gone) notes the whole page.
With `hash`, the question can say the line the editor's caret is in (`at`, 1 to 6 ASCII digits, no sign: a 0-based line of the editor's frame, the page's text as the editor reads it, or with `h` the section's text without its trailing line ends, as the section's editor holds it, a CRLF page's too; an `h` sent empty, by a section's editor whose heading line was blanked, is a section not there: no line noted, none told to it, never the page's).
It is noted as a line of the page only where `hash` is the page's hash now, `at` is below the frame's count of lines, and with `h` the section is found once; otherwise the note is kept and no line with it, and a question without `at` clears the line.
The server keeps the page's line and the page's hash it was noted at, never the editor's text; `at` with `leaving=1` is ignored.
Its answer lists the others seen within the last 30 seconds (`editing`, `Pages.EditingAt`), by name, each with `line` where theirs was noted at the page's hash now (none for a line noted before a save, until their next question), told in the asker's frame: the page's line to a whole-page editor, the line inside its section to a section's editor (found once), none outside its section or where its `h` heads no section once, never the page's line instead (`TestAnEditorsPlaceIsALineOfThePage`).
Lines are told whatever hash the asker sent: the answer's `file_hash` says which text they are of (`TestAnEditorsPlaceComesToTheOthers`).
The editor sends its caret's line as `at` with every question that has `hash` (`caretAt` in `js/editsync.js`), also after the field loses focus, never under the banner, during Merge by hand or after it until a save, or with `leaving=1`.
It is the line of the text of the hash sent, the last one saved, that the caret's line of the field is at (`lineThrough` in `js/linediff.js`, by the line diff): a line not typed in, exactly; a line in lines typed over, the one at its place among the lines they replaced (the last one if they are fewer); a line added, where it was added, kept inside the saved text's lines; so a person's place stays while they type.
The question is a POST because it notes: behind the Origin check, so a link or form of another site notes and drops no one (`TestAnEditorsPollFromAnotherSiteNotesNoOne`).
A save on leaving (`leaving=1`), Done, and the question with `leaving=1` that an editor left with nothing to save sends as its page goes (`pagehide`, `keepalive`) drop the asker's note (`Pages.LeftEditing`), and the editor asks nothing more (back from the back/forward cache, it asks again); an editor whose last word didn't arrive, or no longer used, drops out after 30 seconds.
A known limit: a question already on its way when its editor left can arrive after the drop and note the user again for up to 30 seconds, and so can another tab of the same user's on the page, which keeps no note of its own (one note per user and page): the same user in two tabs has one section and one line, the last told.

| Rule | Where |
|---|---|
| Noted only for a signed-in user who may write the page (`CanWrite`), never a visitor | `SeenEditing` |
| Told only to a signed-in user who sees the page (`CanSee`), never a visitor, the asker never among them | `editingNow`, `IsEditingNow`, `EditingAt` |
| Lines told only to who may be noted (`CanWrite`), through the poll alone, never by the page view (`TestAnEditorsPlaceIsToldToEditorsAtItsHash` in `go/internal/pages/editing_test.go`) | `EditingAt` |
| A request without a user, or none, notes and is told nothing | all |

The notes live in memory only, a field of `Pages` with its own lock (never the pages lock), by page and user with the section, the line and the page's hash it was noted at, and when last seen (`go/internal/pages/editing.go`);
a page's old notes go at each question about it, and past 1000 pages noted all old notes are swept.
Nothing is kept across a restart: the next questions fill it again.

### Where the others are

While two people edit one page, each sees beside the line the other's caret is in a small pill with the other's name (each editor's below).
It follows the other's caret once their question has told the server and yours has asked after it: each asks every 2 seconds while its tab is used, so within about 4 seconds.
It stays on its line while you type above it or a change is taken; after a save it goes until the other's next question notes their line at the new hash.

The answer's lines are shown only where the editor holds the answer's `file_hash` once it has taken the answer (Live changes): else they are lines of another text.
Each is moved into the field's text through what was typed since the last save (`placesDown` in `js/linediff.js`, by the line diff): a line not typed in, exactly; a line typed over or taken out, or past the text's end, is no place, never one beside it (the caret's line going up maps by position instead, `lineThrough`).
At a `file_hash` the editor doesn't hold (its text not taken: typed next to it, or it can't be shown), a person the answer gives a line keeps the place last shown, followed through the typing and the changes taken since; one named without a line, or no longer named, loses it at once.
A question without an answer (it failed, the server answered with a 5xx, or a save aborted it) changes nothing, who is editing included; a refused answer (4xx), the banner and Merge by hand as they come up, leaving, and an answer that arrives after leaving show none; after Merge by hand the editor neither sends `at` nor shows a place until a save or a take gives its text a hash again.
Nothing is ever guessed from the line's text.
`editsync.js` stays without the DOM: it asks the surface for the caret's line (`caretLine`) and hands it the places to show (`showPlaces([{name, line}])`, sorted by line and name, `[]` for none), both optional, so a surface without them shows nothing, and a `caretLine` or `showPlaces` that fails stops no question (no `at` is sent); after a switch of editor the places go to the surface shown, mapped into its text.

In the markdown editor (`placePills` in `js/surface-markdown.js`) each line with someone on it has one pill, the names joined by commas (so several people on one line never overlap), in the accent, outside the field on its right beside the line's first row, where the line's top is measured in a mirror of the field as the bands of Where a change landed are (`textCoords`), so it follows wrapped lines and the window's scroll; cut with an ellipsis to the room up to the next column right of the card, or the window's edge where none shows (10rem at most), so it never lies over the preview or a side column (`layPills` in `js/placepills.js`, which the visual editor's pills share).
Where that room is under 40px, or the window is a phone's (640px and narrower), it is a 3px bar in the accent in the field's left padding instead, the names its title.
The line itself is tinted with its pill, across the field's inner width and over all its wrapped rows (measured in the same mirror), in the accent at 9% (`.place-tint`, lighter than a change's band and without its edge, so it reads as neither a selection nor a search hit); the tint lies over the text under no pointer, comes and goes and moves with its pill, and moves no text (`test_a_tint_lies_on_the_line_of_each_pill`).
The pills and their tints lie under no pointer and are hidden from assistive technology (the file row's note says who is editing); they never take the focus or touch the field's value, caret, scroll or undo, and the names are text.
They stay through typing, followed through it, and are measured again in the next frame only when the places, the lines above the last of them, the field's place or size, its scroll or the window's width changed (typing below them measures nothing); none while the field is hidden (`test_a_pill_shows_the_line_the_other_editor_is_in` in `tests/e2e/test_editing_now.py`).

In the visual editor (`visualPlaces` in `js/visual/places.js`) a line is shown on the block the editor shows it in, found through the surface's block map (the page's pieces, each a run of top-level nodes and the markdown it writes, as `getText` writes them): a paragraph or a heading, a box (the frontmatter, an embed) as a whole; within a list the item whose line it is (an item's text after the list in it, indented no deeper than the inner item's marker, the outer item's), within a table the row (the delimiter line the header's), within a fenced code block the code's line, each only where the piece's lines match its nodes (as many item lines as items, one line more than rows), else the piece's first node.
A blank line between blocks, the head before the first, a line past the end and an empty page show none; nothing is guessed.
The caret's line going up (`caretLine`) is the line of the block the selection starts in (as the markdown editor's `selectionStart`), the same way (a paragraph's first line, an item's past the list in it); in the empty last paragraph, which writes nothing, or where the page can't be written, there is none.
The pills are the markdown editor's (`.place-pill`, laid after the editor's host, outside its DOM, the bar left of its text), and so are their tints, across the editor over the block (a list item's own text, not the lists in it; a code block's line): nothing is dispatched for them, so they are never in the doc, the markdown written, the undo history or the selection, close no completion and make no change to save.
Each follows the edits after through the doc's mapping, the ones appended to them too (a task's tick stamp), a block's by the start of its content, so a new opening token (an auto-save's `markSaved`) keeps it; it goes when its node or character is taken out or a new text is set; they are laid again in the next frame after an edit or a change of the editor's or the window's size (`test_the_visual_editor_shows_the_pill_on_the_block_of_the_line`, `test_the_visual_pill_shows_a_line_on_its_block_or_not_at_all`, `test_the_visual_caret_line_is_where_the_selection_starts_in_its_item`, `test_the_visual_pill_stays_through_a_tick_a_save_and_a_switch`).

### A clash

The banner for a clash says "bob changed the same lines while you were editing." (or "This page was changed …" when Zonewiki doesn't know who, and for a visitor);
Done's (and a followed link's) comes from its own save's 409, as an auto-save's does.
While the banner shows (and the one for changes left here, below), the text is read-only, on either surface (the surface's `setReadOnly`, the one shown after a switch too), and the banner says "The text can’t be changed until you choose." (the formatting bar changes nothing either): a choice replaces the text, so keys typed under it would be lost; the field takes keys again once the banner goes (Keep mine saved, Merge by hand with the merged text in).
The browser's scroll anchoring doesn't hold a read-only field's line, so the editor scrolls by the banner's height itself, the line read kept in place (not at the window's top, where the text moves down, as the browser does).
It offers three buttons;
while one's request runs all three wait (disabled), and come back if it ends with the banner still up; a second press is the same request (`oneChoice`).
Done, Ctrl+S or a wikilink followed while the banner shows sends nothing and scrolls the banner into view, as a save would drop the changes left that it offers (`test_done_under_the_banner_of_changes_left_keeps_them`).
So does one that waited behind an auto-save the banner came from; Keep mine or Merge by hand then goes on to where it was going, as from its own banner.
Done pressed while a choice's request is out waits for it, and goes on only if the choice didn't (Keep mine or Merge by hand from Done's banner, or a followed link's, go on with it once they saved, to the page or the link; Reload theirs reloads).
What each sends and does with the answer is `js/editsync.js`'s (`reloadTheirs`, `keepMine`, `mergeByHand`, Node tests in `tests/test_editsync.py`); `js/editor.js` builds the banner and its words.

#### Reload theirs

First commits your text as yours (`set_aside=1` on `/api/save`: your text, whole or spliced in where its section is now (`render.SpliceIntoPage`;
at the page's end if that can't be told, so nothing is replaced), committed as `Set aside an edit of <slug>`, then the page back as it was, `Reload <slug>`;
without git nothing to commit),
then reloads,
so what you typed, up to the click, is in the page's history,
not lost.
On a page git takes nothing of (ignored, marked, or in a git repository of its own: Version history in `docs/spec/rendering.md`), whose history can't keep it, or where git can't say, it is refused, nothing written: the banner says so and what can be done, copy the text or, for a whole page, merge by hand (`TestASetAsideOnAnIgnoredPageKeepsTheText`).
Refused, or answered by anything but the save API's `{set_aside}` (a lost session's login page), it doesn't reload: the banner stays and says the refusal's words, or "Zonewiki couldn’t set your text aside (its log says why). Your text is still here."

#### Keep mine

Overwrites (`force_section` for a section, or no hash; `overwrite=1`).
A section goes where its heading is now, the line the editor keeps in `section_heading`, found by `render.FindSection`: never by its number alone, as a section added above moves the numbers;
if that can't be told, the heading gone or several like it, nothing is written, a 409 `section_gone` the banner explains.
Whatever the page held that was never in git is committed first (only for `overwrite=1` or `force_section`, so a new page's saves, which have no hash yet, commit nothing),
by its author or Zonewiki (`KeepPending`, as before a delete, restore or rename: Commits in `docs/spec/users.md`).
Over the text of a page git takes nothing of, which nothing commits, it is refused in the same way, nothing written (a 409 in words): the text stays in the editor.
A page changed by hand as Keep mine writes (409 `file_changed`) is told at the banner, to choose again.
Refused otherwise, or answered by anything but the save API's JSON, the banner stays and the "Not saved" banner says so.

#### Merge by hand

Whole pages only: the textarea gets the merged text with git's markers (`<<<<<<< yours` / `=======` / `>>>>>>> bob`) as one undoable insert, the cursor at the first;
the merge is of the text the editor holds at the click, not of the refused save's (typed on before the banner came, or put in with changes left here):
the click asks again in the save queue (`conflictInfo` with `merge=1`, the button disabled meanwhile), and again if the text changed before the answer;
an answer with no clash left saves that text (merged as an auto-save's) and the banner goes, and a banner from Done or a link goes on with it, as Keep mine does;
one with no merge to show (a failed request, a refusal without markers) leaves the banner, which says "Zonewiki couldn’t merge your text with theirs just now. Your text is still here." (after a 403 the Not saved banner beside it says why).
Merge by hand of changes left here (below) merges the left text, given with the banner.
auto-save waits until no marker line is left, then saves from the hash of the file the merge was made with;
Done, or a wikilink followed, with markers left asks first.

### Leaving the page in conflict

The save on `pagehide` sends `leaving=1` (and a section's `section_idx`);
with the banner up or markers left it sends `keep_left=1` instead, which keeps the text the same way without writing the page
(not under the banner for changes left here: nothing was typed since, and they stay as they were left);
refused, its text can't wait for a banner, and writing it would lose the other's change.
So it is kept for its user (`keepLeftDraft` in `go/internal/web/editweb.go`, `LeaveDraft` in `go/internal/pages/merge.go`): `.zone/drafts/<user>/<slug>.json`, by the page's name on any store (also SQLite, where pages have no file; on git the same file as by the page's path; not a page, not in git, shown to no one else, none for a visitor),
the whole page as left (a section spliced into the text it came from, else into the page where its section is now, or at the end: `render.SpliceIntoPage`) with that text as its base.
It is kept before the save is answered: one that can't be kept (the folder not writable, a section that can't be placed) answers 500, never the conflict or 204 as if it waited (`TestARefusedSaveWhoseDraftCantBeKeptIsAnError`); a public wiki's visitor has none kept (all visitors are one), and their refused save answers as before.
A refused save on leaving whose text was kept says so: its 409 adds `"left": true` (not a visitor's, not a conflict found only at the write, `changedMeanwhile`, which keeps nothing; `TestARefusedLeavingSaveSaysItsDraftIsKept`), so the browser's copy of the text can go.
An earlier draft of the user's for the page isn't lost to a new one (two of their tabs refused in turn): unless it is the new one's base or text, the two are merged, both texts kept, git's markers where their lines clash (`TestALeftDraftKeepsTheEarlierOne`): from the new one's base where both were made from it, else both whole, the lines they share once and every run they differ in marked (`textmerge.Mark2`, git's merge from nothing), so a change made between their bases is marked, never undone unseen (`TestALeftDraftOfAnotherBaseRevertsNothing`). Opening the editor on a page that holds the draft drops it, read again and dropped under the page lock (`WithPagesLocked`, where drafts are left), so a draft left meanwhile stays (`TestTheEditorDropsAHeldDraftUnderTheSaveDoor`, `TestDropDraftOfATextLeavesANewerOne`).

The user's next `/edit` of the page (a section editor redirects to the whole page) shows the banner: "You left changes here (date) that clash with a change made since.",
with Reload theirs (the left text set aside into git),
Keep mine (the left text over the page) and Merge by hand (the left text merged with the page from its base, with markers; also after a restart, as the base is in the file).
A user has one draft a page at most (a second one left is merged into it, above).
A save of the page by the user (Done, an auto-save, Keep mine, Reload theirs) drops it only when it is held or offered (`DropDraft`), and Reload theirs also when it is set aside:
  held, the page now holds its text;
  offered, it is the draft this editor was offered, which the editor's saves name by its base's hash (`left_base`, from the form's `left-draft-base`, sent until a save succeeds), and it still has that base.
  set aside, its text, as stored when Reload theirs has committed it, is the one Reload theirs set aside into the page's history, so its words are kept there (a draft of no base, which no `left_base` names, so leaves the banner; one a second tab changed meanwhile stays: `TestASetAsideDropsTheDraftOfNoBaseItSetAside`).
A draft of no base (its editor's base was unknown: a restart, an old base gone) is offered with no `left_base`, as the empty base's hash would name any such draft, and goes only when it is held or set aside (`TestADraftOfNoBaseGoesOnlyWhenThePageHoldsIt`).
Otherwise it stays and is offered on the next visit, such as when a second tab left words in it after this editor opened (`TestAnAutoSaveKeepsASecondTabsDraft`, `TestDoneKeepsASecondTabsDraft`, `TestASetAsideKeepsASecondTabsDraft`, `TestDropDraftOfTheOfferedBaseAlone`);
an editor opened on a page that holds the draft drops it too (above);
after 30 days it is no longer offered (`DraftLeft`, a read, which leaves its file), and goes at the user's next save of the page or draft left for it, both under the page lock (`DropDraft`, `LeaveDraft`, which merges nothing of it in), or at start (`CleanLeftDrafts`) (`TestAnExpiredDraftGoesOnlyUnderTheLock`).
It is written whole into place (`atomicfile`), one draft at a time, so two tabs closed at once leave both texts merged, never a mix;
a file that doesn't parse all the same (a crash, a full disk) is not offered but kept and logged, for its text to be saved by hand, until a new draft left for the page replaces it or it goes by its file's age (a save of the page leaves it).

#### The note of a save on leaving taken

Beside the left drafts, the server notes, per user and page, the last save on leaving it took (`leaving=1` or `keep_left=1`; written, merged, or kept as the left draft): `.zone/drafts/<user>/<slug>.taken`: the save as a whole, the hash of its `content` as posted, the `file_hash` it was sent from and a section's range in that text (`start_char`, `end_char`), and when, by the page's name on any store as the draft is (`NoteTaken` in `go/internal/pages/takennote.go`), written whole into place under the page lock, over the one before; none for a visitor, none for a refused save that kept nothing.
It answers the browser's copy of an unsaved text, posted again by the next editor of the page with `replay=1`: a replay that is the noted save, all of it (the same text sent from the same hash, the same section), is answered 200 `{"taken": true, "file_hash": <the page's hash now>}` (no `file_hash` where no page is) and writes nothing, no draft and no commit (`replayTaken`, `TestAReplayOfATakenTextWritesNothing`);
any other replay (another text, another user's note, no note) is saved as any save on leaving;
so is the same text sent from another hash, a save that went back to the noted text since (left at x, "foo" typed and saved, taken out again offline): taken by the text alone, its copy would go and "foo" stay unseen (`TestATakenNoteMatchesTheWholeSave`, `TestAReplayOfATextSavedOverSinceIsNotTaken`).
A replay that is the noted save, but onto a page that holds the text it was sent from again (`HoldsFrom`: reverted to it since, a keep_left save, whose page never left it, or a page deleted and made again with that text), may be the same edit made again: it is kept as the user's left draft, the page left as it is, and answered as a refused save on leaving whose draft was kept (409 `"left": true`, with the page's hash), for the banner to offer; written, it would undo the revert unseen, and taken, it would be dropped unseen (`TestAReplayOfAnEditMadeAgainAfterARevertIsKeptAsADraft`, `TestAReplayOfAKeptLeftSaveIsKeptAgain`).
A new page's replay (sent from no page) where no page is now is saved as any save on leaving and makes the page: no banner is offered on a page not there (`TestAReplayOfANewPageMadeAgainAfterItsDeleteMakesIt`).
A replay is no editor leaving: it drops no one from Who else is editing (`TestAReplayLeavesWhoIsEditing`).
The note is a file, so it holds over a restart; it is no note after 30 days (`Taken`), and goes at start with the left drafts (`CleanLeftDrafts`, by its file's age);
one that can't be read or doesn't parse is no note (the copy is then saved again, never dropped unseen; `TestAnOldOrBrokenNoteIsNoNote`).
A note that can't be written is logged and changes nothing: the save's own outcome stands (written 200, kept 204 or 409), never a refusal turned into a write nor a save into a failure (`TestASaveWhoseNoteCantBeWrittenStands`); the cost is that copy offered again later as a clash, never a loss.

#### Limits of a copy kept in the browser

- A page renamed meanwhile: the copy waits under the old name, as a left draft does (drafts don't follow a page rename), and goes after 30 days (a new page's editor under that name takes only a new page's copies). A page deleted meanwhile is made again by the replay, with the copy's text, as its save on leaving would have made it (but where it was taken already: below).
- A base the server forgot (restart): `base` restores it for a whole page (The texts merged from); a section's copy is spliced into the page as it is (`keepLeftDraft`) and offered with no Merge by hand.
- A tab killed without `pagehide` (mobile) keeps only what a failed save wrote.
- A page changed or deleted since its save was taken, and not back at the text the save was sent from, still answers `taken` (without `file_hash` where no page is), and the copy goes without a word: the text did arrive, and what was done to the page after is in its history (Version history in `docs/spec/rendering.md`), from where it is brought back as any change undone; saving the copy again would undo that later change unseen.

### Another user's draft

One draft per page, shared: an editor's save onto a page someone else auto-saved and didn't commit joins their draft when it rests on the page's text (`keepUnlessJoined` in `go/internal/pages/pageopsedit.go`), no version made between.
It rests on the text where pages' own checks mark it so (`EditorSave`'s mark, never read from `file_hash` alone): its hash is the page's (`ChangedSince`, a section's `SpliceSent`), it was merged cleanly onto the page (`MergeSave`; a save replayed from the browser's copy is checked against its `base` so), it is a tick (the text toggled is the one read under the lock, `TickRead`), it is the user's own new page holding the save's very text (`OwnNewPage`), or there is no page yet.
The version that later takes the draft (Done, Commit, the idle save, the exit's, or a write that commits it first) has its last writer as author, or the one who pressed Done where they are one of its writers (Done that changes nothing, by one who wrote none of the draft, names its last writer with `Save <slug>`, never the presser: `doneAuthor`, `TestJoinsDoneThatChangesNothingNamesADraftsWriter`), and every other writer as a `Co-authored-by: name <name@zone>` trailer (`store.Store.LandWrites`; Commits in `docs/spec/users.md`): alice and bob saving in turns, then alice's Done, make one version, alice's, naming bob.
A save that doesn't rest on the text (a script's save or Done with no `file_hash`) commits whatever the page holds not in a version first (`KeepPending`: `Save <slug>`, in its writers' names, or Zonewiki's where none is known: a hand edit, a draft whose writer a restart forgot), unless the draft is the user's alone; where the writers can't be read, nothing is written.
Keep mine and `force_section` commit it first always.
Where git takes nothing of the page, so that nothing can commit it, each of these is refused, nothing written (409 in words, with the way on): a script sends the `file_hash` of the text it read, as the refusal tells it, and its save goes on.
Every write that isn't an editor's save (delete, restore, rename, move, MCP writes, appends) commits a draft another wrote in first, as the draft's (`KeepPending`, `CommitOthersDrafts`), so their text is never in another's commit as theirs alone, and Keep mine can't lose it for good; a write to many pages commits one version per author and co-writers (`KeepPendingPages`; the same writers in another order, the same one last, make one), so no version names a co-writer of a page they didn't write.
What is uncommitted is asked only of the spaces of the files the write writes, so a space that can't be read stops no write elsewhere (`KeepPendingPages`); where the files' own space can't say, the write is refused with nothing changed.
A draft records its writers, the last writer last, and since when: the time of the last write that left its text out of a version (an auto-save, a tick, a write whose commit failed; a commit of the draft that failed keeps its time), in memory on git, so a restart forgets both, and in the entry's row on SQLite, the names a line each in its writer column (`storage.Unversioned`'s `Writers` and `Since`, `store.Drafts`).
A draft landing onto a draft its file still bears (or that it can't read: a read error never drops a writer), or a write whose commit failed, joins its writers, the writer moved to the end (`storage.JoinWriters`); Zonewiki's own write joins none, and a failed write leaves Zonewiki's own draft its own. The name a commit of the draft carries is its last writer's (`Unversioned.Writer`).
On git the note also holds the hash of the file as that write left it (`gitstore.DraftMap` takes it itself): where the file holds anything else now (edited on disk after, perhaps after a commit made by hand with git, removed by hand, or a folder or a file that can't be read in its place), the note is no one's draft, so no commit puts a hand edit in the old writer's name. A reader leaves such a note out (`Store.Draft`, `Writer`, `Drafts`: the page view's name, the editor's poll, the history's list of what isn't committed); it is forgotten only where a commit decides its author, under the page lock (`Shared.DraftHeld`, which takes its `PagesHeld`), so it never races a failed write's keeping its writers. A file that can't be read forgets no note: it tells no writer until it reads again.
On git a draft typed back to its version's text stays listed until a commit takes the page, so what acts on a draft asks first whether the page still differs from its version (`Unversioned`).
Whether a draft is ticks alone is read, not recorded: its text against the page's newest version, each line as it is but a task item's line, which may be what ticks make of it (its box and the stamp a tick writes or takes away, nothing else) (`render.OnlyTicksApart`, `DraftOnlyTicks`).
A draft left idle is committed in its writers' names too, a visitor's as the visitor (Saved after 10 minutes, under Saving); an editor saving meanwhile waits for the page lock, and its save moved the draft's time, so it stays a draft.

### An AI assistant writing the open page

Over MCP, its write tools first commit the draft the editor auto-saved, as its writers' `Save <slug>` (the last the author, the others co-writers) (see Pages open in the editor in `docs/spec/mcp.md`), so the draft is neither part of the assistant's commit nor lost to its overwrite.
The editor's next save then carries a stale hash and is merged with the assistant's change (Merge on save, above), or, where they clash, shows the banner.

### What holds when a change lands

These rules are what every test of several editors checks; each says which tests hold it now.

| Rule | Held by |
|---|---|
| 1. Every character someone typed ends in the page, in a conflict they were shown, or in a set-aside version or a left draft. | `test_people_editing_one_page_keep_what_must_hold` (`tests/e2e/test_together_fuzz.py`: seeded runs of two or three people, each token they typed traced); `test_the_rules_hold_over_random_orders` (`tests/test_editsim.py`: the page, a shown conflict, a set-aside version or a left draft) |
| 2. All editors show the same text once everyone pauses. | `test_people_editing_one_page_keep_what_must_hold`; `test_the_rules_hold_over_random_orders` (`tests/test_editsim.py`: the editor's save logic under Node, two or three editors against the real server, seeded orders of typing, saves, polls, answers, faults of the network and other writers, Done, leaving, the banner's buttons and section editors, 200 of them a run) |
| 3. A change that lands never moves the caret off its character, drops the selection, shifts the line being read, takes the focus or closes the completion. | the patch alone: `test_the_markdown_patch_keeps_text_caret_undo_focus_and_scroll` (caret, selection and its direction, focus, the line being read: the caret's where it is in view, else the first line in view, at the same place on the screen, where the change kept it) and `test_the_visual_patch_keeps_text_selection_and_undo` (the selection in a block some shortest block script keeps, and only the blocks a shortest script puts in tinted as the other's; the visual surface keeps an old block for a new one by a shortest diff of the blocks' texts, `changedRuns`, the line diff's over blocks, so a block put in above that equals one further down leaves the blocks between as they are: `test_the_visual_patch_keeps_a_block_put_in_above_that_equals_a_later_one`; of equally short ones, the one that keeps the selection's block: `test_the_visual_patch_keeps_the_selected_block_of_equally_short_scripts`, and the block of each end of a selection across blocks: `test_a_change_landing_keeps_a_selection_across_from_a_twin_block`; a selection across two blocks keeps its text, each end in its place and its direction, where the change is above, in another part of one of the blocks or a block put in between, text put in right at an end stays outside it, and where the change took out an end's block, the end goes to the text block right outside it, else back into the selection, never over a rule or a table or into one, so it becomes a caret only where nothing of it is left: `test_a_change_landing_keeps_a_selection_across_two_blocks`, `test_a_change_landing_moves_no_selection_end_over_a_block_beside_it` (`tests/e2e/test_together_matrix.py`); past the diff's limit the blocks the change kept: `test_the_visual_patch_past_the_diff_limit_keeps_the_blocks_it_kept`; in a block the change replaced, the selection on its characters: `test_apply_text_keeps_the_selection_in_a_block_they_changed`) and the matrix's caret, selection and scrolled cells (`tests/e2e/test_together_matrix.py`, Chromium and Firefox) and the cases the fuzz found (`test_a_change_landing_holds_the_markdown_screen`, `tests/e2e/test_together_fuzz.py`); the window not scrolled, not even while the change goes in, and the focus not taken: `test_a_change_landing_never_scrolls_the_window` (Chromium and Firefox), `test_a_change_landing_takes_no_focus`; the markdown completion open, its entries, the one chosen and its place under its line kept where the change leaves its link (`test_the_completion_stays_open_with_its_query_and_choice`, Chromium and Firefox), closed where the change takes its link out (`test_the_completion_closes_when_its_link_is_taken_out`); in the visual editor, the line read (the caret's where the window shows it, else the window's top line) at the same place on screen, the window scrolled by what it moved, also at the window's top and where the change replaced the element the browser's scroll anchoring holds on to: `test_their_item_above_leaves_the_read_line_where_it_was` (`tests/e2e/test_merge.py`); in both editors on a page shorter than the window, the room under the page letting the window scroll (Opening the editor): `test_their_item_above_leaves_the_read_line_where_it_was_on_a_short_page` (`tests/e2e/test_merge.py`) |
| 4. Undo takes back only the user's own typing: the change that landed is no undo step, and no undo takes it back; in the markdown editor the field's own history skips it (Undo), in the visual editor it is kept out of the history, which maps the user's steps through it, and drops a step of theirs it touched, whose undo then does nothing (Each block keeps its source); so undo, redo and undoing until nothing is left never take it out, and the next save keeps it. | the patch alone: `test_the_markdown_patch_keeps_text_caret_undo_focus_and_scroll` and `test_the_markdown_patch_of_theirs_leaves_only_my_typing_to_undo` (markdown), `test_the_visual_patch_keeps_text_selection_and_undo` (visual); the markdown field, and a save after undo: `test_undo_mine.py`, and a case the fuzz found: `test_undo_after_a_landing_takes_back_only_my_typing` (`tests/e2e/test_together_fuzz.py`); two editors: `test_undo_takes_back_only_her_typing_after_a_change_landed` (`tests/e2e/test_together_undo.py`: the change above, below, in her paragraph, at the page's end), the matrix's cells (`tests/e2e/test_together_matrix.py`, every surface) and `test_changes_in_other_lines_merge_into_the_textarea` (both surfaces); the text an editor holds already, put in again (a merge that met nothing new), is no undo step and, in the visual surface, changes no node (`test_the_visual_patch_of_its_own_text_is_no_undo_step`) |
| 5. The banner shows only when the same lines really changed: a line of the text both started from changed or deleted on one side, and changed, deleted or added next to on the other; lines both only added at one place are kept both. | the merge alone: `TestMerge3Cases`, `TestMerge3KeepsAdditionsInTheOrderOfArrival`; `test_both_adding_an_item_at_a_lists_end_is_no_clash`; `test_people_editing_one_page_keep_what_must_hold`, from its steps' own record of who typed in which line (lines next to each other pass and are counted apart); `test_the_rules_hold_over_random_orders`, each refusal judged as its save reaches the server, from the order's own record of who changed which line since the editor and the page last agreed |

The simulation of several editors (`tests/test_editsim.py`) runs `js/editsync.js` itself, without a browser: each editor's surface, clock, requests and screen are fakes (`tests/sim/fakes.mjs`), and the driver (`tests/sim/driver.mjs`) holds every request and every answer, so the real server sees one request at a time, in the order a seed chose, while it moves the one clock itself.
Every line of its page is an id and the tokens typed into it, so a later check reads who changed which line from the ids alone.
Besides the editors, the network fails now and then (a request or an answer lost, a 500, the login page for an answer) and others write: the assistant over MCP, a hand in the file.
A tab ends with Done (its save answered by the real server; one answered `done` must have the page's text in a version, rule done) or by leaving (pagehide: the save on leaving and the requests with keepalive still go, every other is dropped), and comes back, where a left draft is offered with the banner; on a banner one of its three buttons is pressed, and Merge by hand is finished keeping both sides of every clash.
One kind of order has section editors beside a whole page's or another section's; rule 2 holds a section's editor to its section of the file.
After each order everyone pauses (every save's timer run, every answer in, one poll each, as many rounds as it takes, at most two per editor and two more), then nothing may be left pending, and every editor without the banner must hold exactly the page's file, its dot off (rule 2).
Every token typed must be once in the page, or in its typist's field while that says it isn't saved: the banner up, or the dot on; or in a version of the page's history a choice put there and git's log holds: the text Reload theirs set aside (answered so), or the page as Keep mine met and overwrote it; or in its typist's left draft, as the editor offers it (rule 1).
The page's file never holds git's conflict markers: Merge by hand puts them into the field, its auto-save waits until none is left, and Done with one left asks first (answered Cancel in the simulation).
An order past its bounds (20 s of the wall clock, 3000 requests, or the run's own time) fails with its seed and steps, so a fault that makes orders run away fails as any other.
Every refusal the editor shows as the banner must stand on a real clash (rule 5; a refusal it settles itself, its own lost save sent again, shows none): the base is the text the editor and the page last agreed on, by the answers it was handed, so a save that names an older text clashes with nothing of the editor's own; a line of it both sides changed differently, the page's change someone else's, is a clash; lines apart, or only added at one place, are not; lines next to each other pass either way and are counted.
An editor with the banner up is left to rules 1 and 5, as its order ends there.
An input method's composition is held open now and then, typing going on in it; nothing may be put into a field while one is open or while its banner is up.
A failure prints its seed, its steps and the command that runs it again; a fault planted in a copy of `editsync.js` or in the server's answer fails each rule, as tests of their own.
A run is 200 random orders; `SIM_ORDERS` sets another count.
The editor's faults not yet fixed (the merged note over a field without the merge, a save on leaving that fails (a closed tab can't try again; only a copy kept in the browser could keep its text); a save on leaving refused against the tab's own auto-save whose answer was still on its way; a section's save refused once someone else changed its heading) are named cases that fail as expected, each on its own rule alone, and the random orders let exactly that symptom pass, or, for a save on leaving that fails, don't draw the fault that reaches it (`KNOWN` in the test file).

The patch's tests (`tests/e2e/test_patch_properties.py`) put seeded random cases through each surface's `applyText`: an old text, a new one made from it by one to four edits of whole lines (blocks: paragraphs, headings, lists, tasks open and done, a fence, a table) or within one, a selection, and typing just before;
3,000 markdown (1,800 of them the user's own text put in, 1,200 another user's) and 240 visual cases a run, a failing one shown with its seed and cut down to the fewest edits and lines that still fail.
Known to fail, each a test marked to fail until it is fixed:

- Found by the fuzz of several editors (`FUZZ_CASES` in `tests/e2e/test_together_fuzz.py`): a block put in above the caret moves its line down the screen in the visual editor (3: the window's scroll).

## How it works

### Saves run one at a time

`queueSave` in `js/editsync.js` queues every save (auto-save, Done/Ctrl+S, Enter on a wikilink, the banner's buttons) and Live changes' question (aborted by a save queued after it, and asked again after an auto-save): each sends the file hash the previous save returned.
Each has a time limit (`timed`, When a save fails), so none that hangs holds the others back for good.
That module holds the editor's saves, live changes and merges, their state and decisions, without the DOM: `js/editor.js` hands it the live surface, the timers, the requests (as `[name, value]` pairs of fields) and the effects on the page (the dot, the notes, the banner), so Node runs it with fakes (`tests/test_editsync.py`).
The conflict banner's three choices (what each sends and does with the answer), Done and a followed wikilink are the module's too (`reloadTheirs`, `mergeByHand`, `keepMine`, `finish`); `js/editor.js` builds the banner, its words and its buttons, and does what the module asks of the page (reload, go to a page).
Only the save API's JSON answers a save, in its shape (a `file_hash`, which every save it makes answers; `set_aside` for Reload theirs) and not sent on from elsewhere: any other answer, such as an ended session's 401, a proxy's page or a JSON `null`, is a failed save (`postSave`), so the dot stays, Merge by hand's question answers as for a failed request and the save on leaving sends the text again (`test_an_auto_save_and_done_without_a_session_are_not_saved`).
The banner's Reload theirs and Keep mine hold to the same rule: such an answer leaves the banner up, Reload theirs saying why it was refused or that it couldn't set the text aside, Keep mine with the "Not saved" banner.
Done and Enter on a wikilink count as saved only when that JSON says `done: true`: a 200 without it (a server that doesn't know `done=1`), an ended session's 401 or a proxy's page leaves the editor open with the "Not saved" banner, and the link isn't followed (`test_an_auto_save_and_done_without_a_session_are_not_saved`).
Two in flight at once (a slow connection, or Done right after an auto-save started) both sent the older hash, and the second was refused with the "modified on disk" banner.
Ctrl+S uses `requestSubmit()` so it goes through the same submit handler; `form.submit()` skipped it.

### Shared with the task app's task description

The editor's markdown helpers live in `js/mdedit.js` (`markdownEditor(textarea, opts)`): completion,
the formatting bar and its shortcuts,
snippets,
list continuation,
Enter on a selection,
file paste/drop/attach,
and URL paste.
It answers, among its helpers, `uploadsDone()`: a promise that settles once no file uploads into the field (the task dialog's Save waits for it).
Its `opening` option (the task dialog's) names the dialog's opening: an upload's link goes only into the opening it began in; the page editor gives none.
`js/editor.js` adds what only a page has: auto-save (its decisions in `js/editsync.js`, Saves run one at a time), the copy kept in the browser and its replay (`js/editcopy.js`; the task dialog's description keeps none), the preview pane, Enter following a wikilink, Make task.

### The editor surface

A markdown field is to be reached through its surface, `markdownSurface(textarea, opts)` in `js/surface-markdown.js`, not through the textarea: a visual editor can then stand in its place.
Its opts are `markdownEditor`'s, plus `taskListDialog: true`, which wires the bar's Task list to the list settings dialog (`js/tasklist.js`).
The page editor's is `editorSurface` in `js/editor.js` (null away from the editor), the live one of its two (the markdown surface, or `visualSurface` in `js/visual/surface.js`, Choosing the editor), which `js/page.js`, `js/shortcuts.js` and `js/pagemenu.js` follow; its form posts the surface's text as `content` (a `formdata` listener).
Every handler of the editor is put on a surface by one `wire(surface)`, once per surface.
The task dialog moves onto it next; until then it still uses the textarea.

Every surface has these, each doing exactly what the textarea code did:

- `element`: the root node (here the textarea), to hide, measure, or listen for keys on.
- `getText()` gives the whole markdown; `setText(t)` loads text, which is not undoable and fires no input event.
- `applyText(t)` puts in the merged text after a save: one undoable insert over the lines that differ (the visual surface's is no undo step: Each block keeps its source; the page editor's markdown field, whose undo is its own, sets it without the browser's insert, which would take the focus and scroll the window to what it put in, but under an open composition, which only the browser's insert keeps whole), caret kept, and the line being read (the markdown caret's where it is in view, else the first line in view) where it was on the screen: the field's own scroll, or the window's where the field is as tall as its text, moved by the height that came in or went above it, but not while a mouse button is down in the field (a selection being dragged: the window isn't moved under the pointer); a field typed into (one without its own undo) is set plainly where it can't take the focus (under a dialog); with `{marked: true}` (another user's change) it shows where it landed (Where a change landed), and in the page editor's markdown field it is no undo step either (Undo).
- `onInput(cb)` is the field's `input` event: typing, every `execCommand` edit, and the plain input event (no `inputType`) after `applyText` set its text in, focused or not, so the preview, the outline, the unsaved dot and the completion follow every landing; never `setText`. A `:name:` before the caret becomes its emoji only on an input with an `inputType` (typed), never on a landing's. The `onChange` option still covers a snippet and an upload's `setRangeText`.
- `focus({atEnd, preventScroll})` focuses, then puts the caret at the end with `atEnd`; `hasFocus()`, `setReadOnly(b)` and `disabled` are the field's.
- `selectedBlock()` is Make task's selection: `{inline, lines, replace(md)}`, one line's trimmed text or the full lines; `replace` answers where it put md (`text()`, and `replace` for the undo).
- `wikilinkAtCaret()` is the inside of the `[[…]]` around the caret, or null.
- `updateCompletion()` offers completion for the text at the caret, as an input event would (`refresh` in `js/completion.js`).
- `uploadsDone()`, `skipUploads()` and `linksFor(t)` are `markdownEditor`'s.
- `composing()` says whether an input method's composition is open (an IME, a dead key): the markdown surface's between `compositionstart` and `compositionend`, the visual one's ProseMirror's `view.composing`, or something typed in one of its boxes and not applied, while it isn't read-only; nothing is put into the field meanwhile, typed since the last save or not (Taken while you type).
- `revision()` is a count that only grows: the markdown surface's at every input, every change an upload sets without one (`onChange`) and every `setText`; the visual one's at every change of its document and every `setText`.

**What was saved is a revision.** A save keeps what it sent as `{content, rev, surface}`; whether the editor still holds it (the unsaved dot after a save, `saved()` and `takeMerged()` in `js/editsync.js`, Make task's "The text changed meanwhile", auto-save and the save on leaving) compares the surface and its revision, and only after a swap the text, so a large page isn't written out at every check.
After a save the visual surface's `markSaved(rev)` makes the saved edits blocks of their own (called with `?.`: the markdown surface has none).

**Fail-closed.** The visual surface's `getText()` answers null when it can't write the page.
Then nothing is sent, never the textarea's stale text: Done and Ctrl+S show the "Not saved" banner (the text is read both when Done is pressed and when its save goes, after any save in flight), auto-save and the save on leaving skip and the dot stays, and the conflict banner's buttons send nothing.
A merged save the visual editor can't show, when it can't hand its text to markdown either, puts nothing in: the save counts as not taken, and the next one merges again.

The markdown surface's own, which a caller tests for before using: `caretOffset()` and `onCaretMove(cb)` (the preview's highlight), `scrollRatio()` and `onScroll(cb)` (how far the window has scrolled through the field, which is as tall as its text), `toggleCheckboxAt(offset)` (a preview's tick, undoable, its `<!--d:…-->` stamp added or taken out by `toggleCheckboxText`, caret and scroll kept; it answers how much longer the text got, so the later marks move), `placeCaret(offset)` (the first conflict marker) and `fit(scroller)` (the field as tall as its text, the scroller's position kept).
`tests/e2e/test_surface_markdown.py` calls each member on a textarea of its own.

### The visual surface

`visualSurface(host, opts)` in `js/visual/surface.js` is the editor surface's interface (above) over Tiptap, vendored as one bundle (`public/vendor/tiptap/tiptap.js`, Pins and vendored libraries in `docs/spec/security.md`).
`js/editor.js` imports it only when a page opens in visual or the switch is pressed, and puts its host, a `div.zv-host.page-content`, in a `div.zv-wrap` at the end of `#editor-form`, its toolbar in the editor's bar.
Its opts: `embedKinds` (from `data-embed-kinds`), `label` (the textbox's `aria-label`), `lang` (the wiki's locale: the text is spell-checked, autocorrected and capitalized in it), `page` and `folder` (which pages completion and the link dialog offer; where uploads go), and `actions` (The visual editor's toolbar, below).
The editable element is `role=textbox` with `aria-multiline`.
Its text looks as on the page: the host's `.page-content` gives it the page's content rules, as wide as the view's column (42rem at most), and the few rules after `.zv-host > .ProseMirror` in `style.css` fit what Tiptap holds differently (the title set as the page's header shows it, a task item's checkbox at the start of its text, a task list beside a bullet list as one list).
`tests/e2e/test_visual_page_styles.py` opens a page in the view and in the visual editor and compares, at 1400 and 1000px, each block's left edge, width, height, font size, line height and the step to the next block, and a task item's bullet and checkbox colour.

Its members beyond the shared ones:

- `markSaved(rev)`: after a save of revision `rev`, if nothing changed since, each edited run becomes a block whose source is its saved text (no undo step, no `onInput`), so saved edits stay as saved and `getText` stays cheap.
- `attach()`, `uploading()`, `uploadsDone()`: the toolbar's Attach, and whether files still upload (The visual editor's uploads, below).
- `taskListTarget()`: where the Task list dialog writes: a selected `[[tasks: …]]` box is changed (its first line only, as markdown changes the caret's line), else a new box goes after the caret's block.
- `editor`: the Tiptap editor, for the tests (`tests/e2e/test_visual_roundtrip.py`) and the link action.

It has none of the markdown surface's own members (`caretOffset`, `scrollRatio`, `placeCaret`, `fit` …): in visual the preview is hidden, and conflict markers are sorted out in markdown.

**Each block keeps its source** (`js/visual/blocks.js`, pure, no Tiptap):

- `setText` cuts the page into its top-level blocks as marked's lexer reads them; each keeps its source (`raw`) and the blank lines after it, and its nodes carry its number (attribute `blk`).
- `getText` writes a run of top-level nodes of one block as the block's source, byte for byte, when they are the very nodes it was opened as (ProseMirror keeps an untouched node the same object).
  Only a run that changed is serialized, and its lines are kept where they say the same (`keepLines`: an edited line keeps its item marker), so one word typed changes one line of the file.
- `applyText` keeps the runs a shortest diff of the blocks' texts keeps (`changedRuns` in `js/linediff.js`, the markdown editor's line diff over blocks) and replaces the rest in one transaction that is no undo step (`addToHistory` false: prosemirror-history maps the user's steps through it, so an undo takes back their own typing only, and redo puts it back), the typing after it a step of its own (`closeHistory`).
  The editor's empty last paragraph (Tiptap's `trailingNode`, which writes nothing) is left where it is, unless the caret is in it: the user's step that put it in, an undo would take out what replaced it.
  A step of the user's, in their undo or redo history, whose range the change touched (mapped to now, it meets what changed: an Enter where their paragraph went in, a typed run they put text inside) is dropped, its undo doing nothing (`dropTouchedSteps`): never losing the other's text wins over taking back that step; prosemirror-history would have mapped it over their text, the Enter's undo joining or deleting their paragraph or item, the run's deleting what they put in it or at its end (`test_apply_text_after_the_users_steps_is_never_undone`). A step is all the keys typed together, so a word typed with the Enter before it goes with it. A block that only gets a new number (its text and the blank lines after it as they were) touches no step; where the blank lines after it changed, or its source did, a step of the user's over its start (a heading made of it) is dropped too, as its undo would put back the old number and with it the old spacing (`test_apply_text_drops_a_block_type_step_only_where_they_changed_the_block`). Where the steps can't be dropped (the history's internals not as expected), the whole undo history is started afresh instead, so an undo does nothing rather than take their text (`test_apply_text_resets_the_undo_history_when_its_steps_cant_be_dropped`).
  Likewise when their change replaced the user's text with the same characters (it changed both sides of it in one block), that step can no longer be undone.
  Of equally short diffs it takes one that keeps the block holding the caret, and the block of the selection's other end, where one does (a diff of the blocks before and after it, for up to four new blocks of its text).
  The diff gives up past 400 block edits (`MAX_EDITS`: its time and memory grow with their square) and counts the middle between the common first and last blocks as rewritten; there each new block keeps the first equal old one after the last kept, so a page with many changes still keeps the blocks they left alone, and the caret in them.
  The blocks it doesn't keep are replaced only where they differ (`replaceChanged`): their common start and end, to the character and down into a list's items, stay as they are, so the selection maps through as through typing.
  Where the caret's block, or the block of the selection's other end, is among them, it is matched with the new block most like it (the most text in common at their start and end) and each side of it is a change of its own (`replaceBetween`), so a change to the block next to it leaves that end alone.
  A caret in an empty paragraph of the user's own (an Enter, which writes nothing) stays in it: the new blocks most like the one before it go before it, the rest after it, never into it, so the next key starts the user's own paragraph (`test_his_paragraph_where_her_enter_made_room_stays_his` in `tests/e2e/test_together_undo.py`). So with an empty item, or an empty paragraph in a quote or an item, the caret's, that the other's text has none of: it stays the user's, what came in there going after it (`replaceKeeping`; a list, a task list, a nested list and a quote in `test_apply_text_after_the_users_steps_is_never_undone`).
  An end of the selection before what changed stays, one after it keeps its characters, one inside text they replaced goes to the end of what replaced it, as in the markdown field (A merged save in the editor);
  each end of a selection goes by itself and never comes to cover what it didn't: text put in right at an end stays outside it, also with text put in at both ends, or at one with a change past the other, in one landing: in one text block each run of their change, by a character diff, is a replace of its own, so the selection's text left between them stays selected (a single character kept between two runs counts as changed, a word rewritten, unless an end of the selection is at it: a caret there goes to the end of what came in; kept text of two characters or more is the user's, so an end there stays on it, also inside a rewrite) (`replaceChanged`; `test_a_change_around_a_selection_leaves_it_on_her_text` in `tests/e2e/test_together_matrix.py`); an end whose block they took out or replaced whole (it lands between blocks) goes back inside, to the nearest text of the selection, never outward: not over a block beside it (a rule, a table) or into one, and the join to a block beside it isn't selected; where nothing of the selection is left (an end finds no text of it, or the ends meet), it is a caret where ProseMirror's own mapping puts its head, or at the nearest text from there (that mapping alone would select a rule or an HTML box beside it whole, or, with an end inside a change that starts at the other end, all of that change), so a key typed or a Backspace joins no blocks and takes out none (`keepEnds`; `test_a_change_landing_keeps_a_selection_across_two_blocks`, `test_a_change_landing_moves_no_selection_end_over_a_block_beside_it`, `test_a_change_taking_out_all_of_a_selection_leaves_the_blocks_beside_it`, `test_a_change_from_a_selection_end_to_past_the_other_selects_nothing` in `tests/e2e/test_together_matrix.py`);
  unlike the markdown field, a caret exactly where they only put text in goes after it, still before the same characters (ProseMirror maps it so) (`test_apply_text_keeps_the_selection_in_a_block_they_changed`, `test_apply_text_puts_a_caret_in_replaced_text_at_its_end` in `tests/e2e/test_visual_roundtrip.py`).
  The text it shows already changes nothing, no undo step and no node; after a save's merge (`takeMerged`) it is marked saved as any save is (`test_a_merge_that_met_nothing_new_marks_the_visual_text_saved`).
- A block the editor has no node for, or that Zonewiki reads otherwise than marked (`rawKind`: HTML, a comment, a link definition, `$$` math, a footnote, a callout, an embed alone on its line, a definition list, a table with an unescaped `|` in a wikilink), is a box (`blockRaw`) that writes its source.
  Inline the same (`inlineRaw` chips): an embed, a footnote mark, an image, a comment, an inline tag, `$…$` math, an entity.
  Emphasis, hard breaks, reference links and code fences keep how they were written in attributes.
- While a box is the selected node (a click on it, the arrow into it, a page opened with it first), text typed, composed by an input method (from its first key, `Process`) or pasted goes on a line of its own before it (an empty paragraph there, else a new one), never over it; the frontmatter's goes after it (The frontmatter, above). Backspace or Delete takes the box out (`boxKeepsText` in `js/visual/surface.js`).
- `setText` and `applyText` throw `CantRead` when the blocks don't add up to the text or a block makes no valid node; the page then stays in markdown with a note (Choosing the editor, above).
- The text writer escapes only what would read as markdown at its place (`escapesOf` in `js/textescape.js`); every `<` that could start a tag, a comment or an autolink is written `&lt;`, so text typed or pasted never becomes raw HTML on the page.
- The frontmatter box stays the page's first block: an edit that would put anything before it, or put it inside another block, is refused; text put in while it is selected goes after it (The frontmatter, above).

**`getText` fails closed.** It never throws: when the document can't be written it answers null (and logs why), and `js/editor.js` posts nothing, never the textarea's stale text (Fail-closed, above).

### The visual editor's toolbar

`visualToolbar(editor, {actions})` in `js/visual/toolbar.js` makes one bar for the visual surface, its drawings the formatting bar's (on the page too, hidden; Undo and Redo, which that bar hasn't, are in `js/icons.js`):

- **Style** (a menu: Text, Heading 1–3, Quote, Code), **Bold** (`Ctrl+B`), **Italic** (`Ctrl+I`), **Strikethrough**, **Link** (`Ctrl+K`);
- **Bulleted list**, **Numbered list**, **Checklist**;
- **Table** (3×3 with a header row); while the caret is in a table, its controls take its place: **+ Row**, **+ Column**, **− Row**, **− Column**, **− Table** (no merge: markdown can't hold merged cells);
- **Undo** (`Ctrl+Z`), **Redo** (`Ctrl+Shift+Z`);
- the editor's own: **Attach**, **Make a task**, **Task list**.

The switch back to markdown is not in it: it is the page toolbar's (Choosing the editor, above).

**In the editor's bar.** Wider than 640px the toolbar is in the editor's bar (The editor's bar, above), where the markdown editor has its formatting bar, before Done and ⋯, and stays with it where it is while the text scrolls by (`style.css`).
It takes the room the buttons leave; what doesn't fit folds behind More (below).
In markdown the toolbar is hidden (`hidden`, with its wrap).
Where the bar has no room for all its buttons (a narrow window, a table's controls shown), the lists, the table, undo and redo and the editor's own fold behind **More formatting** (`⋯`, `aria-haspopup`; not the page's ⋯, More actions), a panel under it (fixed, placed by the script, and again as the page scrolls, as the style menu is); its buttons act on the selection as the bar's do, and a click, `Esc` or the focus leaving closes it.
Unfolded first, then measured: on a resize of the bar, and when the table's controls come or go; the focus in the panel then goes to More formatting.
With no room even folded, the bar scrolls sideways, More sticking at its end (no › over it: More is at that end; ‹ shows once it has scrolled).

**`actions`** are the editor's own buttons, functions `js/editor.js` hands in: `link` (the link dialog), `attach`, `maketask`, `tasklist` and `follow(inner)` (Enter on a selected wikilink chip).
An action not given has no button, so the toolbar imports none of the pieces behind them.

**What is refused.** A style or list that can't keep a block's source is disabled: in a table cell (one line of markdown) no block style and no list; in a task item no block style (it would lose its box); no Code over chips (a code block holds text only); no Quote over a box kept as written.
The code block's own shortcut (`Ctrl+Alt+C`) does nothing.

**Accessibility.** `role=toolbar`, `aria-label="Formatting"`, with a roving tabindex: Tab enters at the control last used; the arrow keys, Home and End move within it.
Each toggle's `aria-pressed`, and the style button's name, follow the selection; the style menu is a `role=menu` of `menuitemradio`s.
In the text, Tab indents a list item or moves to the next cell, so `Esc` then `Tab` leaves the editor (`escapeThenTab`).

**The phone bar.** At 640px and narrower the toolbar is in the editor's bar as on a wide screen, alone in it from side to side (Done and ⋯ are in the row above), and scrolls sideways, its buttons finger-sized, an arrow over each edge with buttons beyond it as on the formatting bar (How the bar fits, above); it never folds. The editor's bar sticks under the top bar at the window's top and stays in sight with a keyboard up (The editor's bar, above).
A button's `mousedown` is prevented, so the text keeps its selection and the keyboard stays up.

### The visual editor's paste

Pages render raw HTML, so a paste or a drop never puts in raw HTML the user didn't see (`js/visual/paste.js`, `zvPaste`, ahead of the kit's handlers):

- **No raw atom from clipboard HTML.** The nodes that write their source as it is (a wikilink, `inlineRaw`, `blockRaw`, an autolink) have no HTML parse rule.
  The one door is a paste mark, `span[data-zv-paste=key]`, whose random key `paste.js` made for this paste's images alone; any other key makes nothing.
- **No hidden attribute from clipboard HTML.** Every attribute the editor doesn't show (`blk`, a list's looseness, an emphasis's or a hard break's delimiter, a link's reference tail and title, a code fence) takes its default from HTML; a code block's language must be a name.
  The writer checks them too, on every path: a link's destination is percent-encoded where it would end, its title is one escaped line, a reference tail must be `[ref]`, a fence's info has no newline or backtick, a list's start is a number.
- **Foreign HTML is cleaned** in an inert document first: no script, style, comment, `svg`, `iframe` …; no `data-pm-slice` and no Zonewiki attribute; an allow-list of attributes; a link's `href` made as the link dialog makes one, any other link left as its text.
  Office HTML (Word, Google Docs, LibreOffice) is made plain first: Word's `mso-list` paragraphs become nested lists; bold, italic and strikethrough kept in styles become their elements; Docs' sibling lists are nested; a table is filled out to a grid (a merged cell keeps its text, the cells it spanned are empty; with no header row the first row is one; a cell's lists and headings become paragraphs); an `h1` becomes an `h2`.
- **Images in clipboard HTML**: one on this wiki becomes its markdown (a path that doesn't lead to this wiki's origin goes); one given as data (PNG, JPEG, GIF, WebP) a placeholder chip whose file is uploaded; one from another site a link to it; any other goes.
  The alt text is written as any text is (`escapeText`), so a tag in it stays text. A toast says how many became links or couldn't be pasted. No request is made for an image.
- **Text is read as markdown**, as a page is read on opening (a leading `---` is text, not frontmatter); `Ctrl+Shift+V` pastes paragraphs of plain text; in a code block the text goes in as it is; VS Code's copy is a code block in its language, or markdown.
- **The editor's own copies** carry the selection as markdown in `text/plain` and mark their HTML (`data-zv-copy`); a paste of HTML that is ours is read from that text, so chips, boxes and how the text was written survive across pages and tabs.
  Forging the mark gains only the text route.
- **Handed on**: only cells pasted into a table (the table's handler fills them), a web address over a selection (Link makes it a link) and files whose HTML has no text (uploads).
- **Fallbacks**: HTML whose cleanup fails is read from its text; any other failure pastes the text as plain paragraphs. Nothing falls through to the browser's own paste.

`tests/e2e/test_visual_paste.py` drives real paste, copy and drop events, office fixtures among them.

### The visual editor's uploads

A file pasted, dropped or picked by Attach goes up through `uploadFile` (`js/uploads.js`: the markdown editor's request and clash dialog; File paste and drag & drop, above), from `js/visual/uploads.js`:

- Until it is up, a placeholder chip (`zvUpload`) stands where it goes; it writes nothing, so a save meanwhile saves no half link.
- Then the image or link, read as the surface reads markdown, takes its place in one undoable step; on a failure, or a clash cancelled, the chip goes.
- A chip undone or deleted meanwhile leaves the file on the server, linked nowhere; a chip an undo brings back after its upload ended goes again at once.
- Clipboard images (screenshots) get a name of their own, with no clash dialog. Files whose clipboard HTML has text (Excel's cells with a picture of them) paste as the text.
- A read-only surface takes no drop.
- Done, Enter on a wikilink and the switch to markdown wait for running uploads, with a note; a merged save keeps their chips (`applyText`).
  Leaving otherwise (a link, Back) doesn't wait: the save on `pagehide` writes the text without the chip (it writes nothing), so the file is uploaded but linked nowhere.

### Section saves

- On GET, the server computes a `file_hash` (SHA-256 prefix) and the section's `(start_char, end_char)` character range within the full file, embedding them as hidden form fields.
- On save (auto-save or Done), the server verifies the hash matches the current file, then does a direct string-slice replacement at `[start_char:end_char]`.
  If the file changed on disk (hash mismatch), the save is merged when it can be (Merge on save, above), else **rejected**:
  auto-save gets a 409 JSON error; so does Done's save.
- After each auto-save, the server returns updated `{ file_hash, start_char, end_char }` so the next auto-save uses fresh offsets.
  (A whole page's save answers `{ file_hash }`, also one sent without a hash: a new page's first save, Keep mine.)
- The section's trailing blank lines are preserved on every splice (the editor loads the section with them stripped), including the conflict banner's Keep mine (`force_section`), so the next heading never gets glued onto the section's last line.
- This design avoids re-splitting the file on every save and eliminates the old index-based merge logic that could silently lose sections.

### Checkbox index mapping

**The server ticks the boxes the page shows, by construction.**
Only task-list items get a box: a list item whose first paragraph starts with `[ ]`/`[x]`, whitespace and text (`taskTransformer`); brackets in prose or later on the same line are not checkboxes.
The server finds them in the parse the page renders from, as `go/internal/render/sections.go` finds headings (`taskItems` in `go/internal/render/checkboxes.go`: the parser's `checkbox` nodes, each with the place of its mark in the file, in the order shown: a footnote's come last), and numbers, keys (`render.TaskLineKeys`) and ticks (`render.ToggleNthCheckbox`) by that, for a page view and a task's notes alike.
So a `- [ ]` line the page shows no box for (in an HTML comment, raw HTML, indented code, a fence inside a quote or a list item, as well as fenced code, display math and the frontmatter) shifts no number: the first ones once did, when the server counted lines, and a tick went to the hidden line before the box ticked.

**The editor's preview, and a task's description preview, tick the box the server rendered too.**
With what it renders the server says where each box's mark is in the text it was sent (`render.TaskMarkOffsets`, from the same parse, counted in the browser's characters, UTF-16 code units): `/api/preview` in the header `Zone-Task-Marks` (`12,57`), `/api/render-notes` as `marks`, one list a note.
The keys of a task's notes' boxes come beside them, as `keys`.
A click on the Nth box of the preview ticks the textarea at the Nth mark (`tickPreviewBox` in `js/editor.js`, then `toggleCheckboxInTextarea` in `js/mdedit.js`, the surface's `toggleCheckboxAt`; for the description `toggleCheckboxText` in `js/mdtext.js`, whose preview is of the trimmed text).
When the text has changed since the preview was made (typed in the moment before), the click changes nothing and the box goes back: the preview that follows the text has its own marks.
In a field that can't be changed (read-only: under the conflict banner, while Done is sent) neither the click nor `Ctrl+Shift+X` changes anything.
The browser finds boxes itself (`taskCheckboxOffsets` in `js/mdtext.js`, by lines: fenced code, display math and a leading frontmatter block skipped, but not a comment, raw HTML, indented code or a fence in a quote) for a card's count of subtasks, which ticks nothing, and for `Ctrl+Shift+X`, as the server's marks are there only while the preview is open.
So the key also ticks a `- [ ]` the page shows no box for (on those lines, or a `2)` straight under a paragraph), and does nothing for a box in a list that starts on another item's line (`- - [ ] a`).
