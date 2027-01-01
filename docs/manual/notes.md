# Notes

A note is for writing something down now, before you know where it belongs: an idea, a call, a meeting.
Later you file it: you make it a page of its own, or add it to a page that already exists.
So you capture things without stopping to organise, and the wiki stays tidy.

## Write a note

Start a note in any of these ways:

- press `c`, then `n`, on any page;
- on a phone, tap **Note** in the tab bar at the bottom;
- on the **Notes** page, click **New note**.

Type a title (or none, for "Untitled") and click **Create & Edit**.
Write, then click **Done**, or press `Ctrl+S`.

A note is a page like any other: Markdown, wikilinks, tasks, history.
What makes it a note is only that it hasn't been filed yet.

### Who sees your notes

Notes are private: only you see a note until you move it into the wiki.
The **Notes** module and its pill carry a small lock to remind you.
Viewers, who may read but not change the wiki, have no notes.

## Find a note

Click **Notes** in the sidebar, or press `g`, then `n`.
The Notes page lists your notes, newest first, each with the date and time it was made.

Type in the **Filter notes…** box above the list to search your notes only.
The matches are listed best first, with a short excerpt.
The search syntax works here too: `"a phrase"`, `-word`, `#tag`, `edited:2026-09` (see [Search](search.md#search-syntax)).

| Key | In the filter box |
|-----|-------------------|
| `Enter` | Open the first match |
| `Esc` | Clear the box; a second `Esc` leaves it |

The filter is kept in the address, so the browser's Back button returns to the filtered list.

## File a note

Open the note and click **⋯** at its top right, then **Move to wiki…** or **Append to page…**.
Either one takes the note out of Notes.

### Move to wiki

Use **Move to wiki…** when the note should become a page of its own.
The dialog asks:

| Field | What to put |
|-------|-------------|
| **Folder** | Where the page goes. It suggests the folders there are; empty means the main space, or your private folder while nobody is in the main space. Your private folder and your spaces' folders are offered first. |
| **Name** | The page's name, filled in with the note's title. |
| **Keep the date** | Tick it to keep the note's date in front of the name, such as `2026-11-03_kickoff`. Handy for meeting notes. |
| **Link from** | The page that should link to the new one. Zonewiki fills in the folder's index page, or the home page; empty means no link. |

Click **Move**.
If the folder is outside your private folder, more people will see the page: everyone in the main space for a shared folder, the space's members for a space's folder.
Zonewiki asks first, saying who will see it; click **Yes, move it**.

If you named a page in **Link from**, that page opens in the editor with a link to the new page copied.
Put the cursor where the link belongs and paste: Zonewiki doesn't change that page by itself.

Links to the note now lead to the new page.
The new page's history shows the move as "Moved from Notes".

### Append to page

Use **Append to page…** when the note belongs on a page you already have,
such as notes from a meeting with Anna that go on Anna's page.
The dialog asks:

| Field | What to put |
|-------|-------------|
| **Page** | The page to add the note to. It suggests pages as you type. |
| **Section heading** | The heading the note gets there, filled in with its title and date, such as `Weekly sync (2026-11-03)`. |

Click **Append**.
The note becomes a new section at the end of that page:

- the section heading replaces its title;
- its own headings move one level down, under the new section;
- its tags are added to the page's tags.

The section heading must be new on that page.
If the page is in another space, Zonewiki asks first, as for **Move to wiki**: who will see the note, the files it copies, and the note's links that become plain text or lead to no page there because not everyone in that space sees the pages they lead to. Click **Yes, append it**.
The note itself is deleted.
Links to it on your own pages, and on the pages and tasks of that page's space, now lead to the new section.
The page's history shows the change as "Note appended".
If you change your mind, restore the note from [deleted pages](history.md), like any deleted page.

## Notes and your assistant

An AI assistant connected to Zonewiki can make, find and file notes too ([AI assistants](assistants.md)).
