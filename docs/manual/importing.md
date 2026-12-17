# Importing notes

You can bring a folder of Markdown notes into Zonewiki, such as an Obsidian vault, or a DokuWiki: its notes become pages in a new folder, with the images and files they link to, and their links keep working.
You see what will come over before anything is written, and one click undoes the whole import.

## Importing a zip

1. Zip the folder: on a Mac, right-click it and choose **Compress**; on Windows, **Send to** › **Compressed (zipped) folder**; on Linux, `zip -r my-vault.zip "My Vault"`.
2. Open **Import pages**: press `Ctrl+P` (`⌘P` on a Mac), type "import" and choose **Import pages**.
3. Choose the zip under **Zip file**.
   **Folder** is where the pages go: leave it empty for a new folder named after the zip (`My Vault.zip` becomes `my-vault`).
   **For** says who sees them: everyone, a space you write in, or only you.
   Without spaces, tick **Private** for pages only you see.
4. Click **Upload**.

The folder must be a new one, so an import never clashes with pages you have.

### A DokuWiki

Zip DokuWiki's `data/` folder (or the whole DokuWiki folder, which holds it) and upload it the same way: Zonewiki sees by its `pages/` folder that it is a DokuWiki, so there is nothing to choose.
Its pages and namespaces become pages and folders, a namespace's `start` page the folder's index, and the wiki's own start page the top of the import's index page.
Links, images, headings, lists, tables, code, quotes, footnotes and bold, italic and monospace text are converted to Zonewiki's, and a `<note>` box becomes a callout.
A plugin's syntax (`<wrap>`, `{{tag>…}}`, `~~NOTOC~~` …) stays as text, and the report says so.
A zip of the `data/` folder is named after the zip, not "data".
The pages' history (`attic/`) isn't imported, nor DokuWiki's settings, users or plugins.

The zip may be as large as an upload (100 MB unless whoever runs the wiki set another limit) and hold up to 20,000 files and folders.
A vault of 5,000 notes takes seconds; a very big one can take a minute, so wait for the page to answer.
A zip of a whole DokuWiki counts all its files toward these limits, its cache and `lib/` too: for a large wiki, zip only its `data/pages` and `data/media` folders.

## The report

After the upload Zonewiki shows what it would import; nothing is in the wiki yet.
It shows how many pages and files go into which folder, whether it is an Obsidian vault or a DokuWiki, and what changed on the way (a DokuWiki's pages count as notes here):

| Heading | What it lists |
|---|---|
| **Renamed** | Notes whose page got another name: two notes of the same name, or a name a page can't have |
| **Links with several targets** | A link that could mean several notes, and the one chosen |
| **Links to nothing** | A link to a note or file that isn't in the zip, left as written |
| **Lost on the way** | What has no equivalent in Zonewiki: block references, embedded notes, Dataview; from a DokuWiki a plugin's syntax, merged table cells, header cells below a table's first row, raw HTML |
| **Left out** | Files no note links to, canvases, drawings; a DokuWiki's page history |

Click **Import** to write the pages, or **Cancel** to drop the upload.

A note called `AGENTS.md` or `CLAUDE.md` would become a guide for AI assistants, which only an admin may write: it is imported as `agents-` or `claude-` instead, and the report says so.

## After the import

The import opens the folder's index page, which lists every imported page and keeps the report.
The home page of where the pages went (the wiki's, the space's or your private one) gets a line linking it.

The import is one change in **Changes**: **Undo** there takes all of it back, the pages, the files and the line on the home page.

Zonewiki keeps the upload until you click **Import** or **Cancel**, an hour at most; after that, upload the zip again.

How notes, links, tags and callouts are converted: [Importing pages](../spec/editor.md#importing-pages).
