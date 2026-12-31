# Importing notes

You can bring notes into Zonewiki from an Obsidian vault, a DokuWiki or any folder of Markdown files: they become pages in a new folder, with the images and files they link to, and their links keep working.
You see what will come over before anything is written, and one click undoes the whole import.

## Getting the zip

Zonewiki takes one zip and sees from it what it holds: there is no format to choose.

| Source | What to zip | What comes over |
|---|---|---|
| An Obsidian vault | the vault's folder | its notes, and the images and files they link to |
| A DokuWiki | its `data/` folder, or `data/pages` and `data/media` | its pages and media, not the pages' history |
| A folder of Markdown | the folder | its notes, and the images and files they link to |

### From Obsidian

A vault is a normal folder on your computer.
To find it, open the vault's folder from Obsidian's vault switcher (where your vaults are listed and managed), or find it in your file manager.
Zip that folder:

- on a Mac, right-click it and choose **Compress**;
- on Windows, right-click it and choose **Send to** › **Compressed (zipped) folder**;
- on Linux, in the folder that holds the vault, `zip -r my-vault.zip "My Vault"`.

The vault's settings (`.obsidian/`) and its trash are left out on their own.

### From DokuWiki

A DokuWiki keeps its pages and media as files in its `data/` folder on the server, typically `<dokuwiki>/data/`, such as `/var/www/dokuwiki/data`, `/var/lib/dokuwiki/data` for the Debian and Ubuntu package, or the data volume of a container (`savedir` in `conf/local.php` can move it elsewhere).
Zip the pages and the media, keeping those folder names, into a zip outside the web server's folder, here your home folder:

```sh
cd /var/www/dokuwiki
zip -r ~/dokuwiki.zip data/pages data/media
```

Never write the zip into DokuWiki's own folder: the web server would hand it, every page in it, those your wiki's rules keep private too, to anyone who asks for `/dokuwiki.zip`.
Delete it from the server once you have downloaded it.

Zipping only `data/pages` and `data/media` keeps the zip small: the rest of `data/` (old versions in `attic/`, the `cache/`) can be large and isn't imported.
A zip of the whole `data/` folder works too.

Without a shell on the server, download the `data/` folder by FTP or SFTP, or with your hoster's file manager, and zip it on your computer; or use the archive a backup plugin made.
Either way, leave no archive in a folder the web server serves: if the file manager or the plugin made one there, delete it once downloaded.
An archive that is a `.tar.gz` must be unpacked and zipped again: Zonewiki takes only zips.

### From a folder of Markdown

Zip the folder as for an Obsidian vault above.
Images and files written as in Obsidian, `![[picture.png]]`, come over too; for the rest of Obsidian's own syntax, zip the whole vault, with its `.obsidian/` folder.
An app that exports notes as Markdown files (an "Export as Markdown" or similar) gives such a folder; how much of its own syntax comes over depends on the app, and the report says what was lost.

## Importing a zip

1. Open **Import pages**: press `Ctrl+P` (`⌘P` on a Mac), type "import" and choose **Import pages**.
   On a new wiki, **Import from Obsidian, DokuWiki or Markdown** on the home page leads there too, and so does **Import pages** on the home page of a space that has no pages yet, with that space already chosen.
2. Choose the zip under **Zip file**.
   **Space** is where the pages go, and so who sees them: the main space, a group's space you write in, only you, or one of your private spaces.
   Without spaces, tick **Private** for pages only you see.
   **Folder** is the new folder in that space: leave it empty for one named after the zip (`My Vault.zip` becomes `my-vault`).
3. Click **Upload**.
   A bar shows how much of the zip is sent; **Cancel** beside it stops the upload.
   Once it is all sent, Zonewiki unpacks and checks it, says how far it is ("Unpacking: 8,200 of 14,000 files"), and then shows the report.
   You can reload the page meanwhile; **Cancel** still stops it.
   If it is refused, the reason shows above the form, with what you chose still there.

The folder must be a new one, so an import never clashes with pages you have.

### A DokuWiki

Zip it as [From DokuWiki](#from-dokuwiki) says and upload it the same way: Zonewiki sees by its `pages/` folder that it is a DokuWiki.
Its pages and namespaces become pages and folders, a namespace's `start` page the folder's index, and the wiki's own start page the top of the import's index page.
Links, images, headings, lists, tables, code, quotes, footnotes and bold, italic and monospace text are converted to Zonewiki's, and a `<note>` box becomes a callout.
A plugin's syntax (`<wrap>`, `{{tag>…}}`, `~~NOTOC~~` …) stays as text, and the report says so.
A zip of the `data/` folder is named after the zip, not "data".
The pages' history (`attic/`) isn't imported, nor DokuWiki's settings, users or plugins.

The zip may be as large as an upload (100 MB unless whoever runs the wiki set another limit) and hold up to 20,000 files and folders to import, none more than 100 folders deep.
A vault of 5,000 notes takes seconds; a very big one can take a minute after the upload.
Of a DokuWiki only the pages and media count toward the 20,000, not its cache, old versions or `lib/`; they still make the zip larger, so for a large wiki zip only its `data/pages` and `data/media` folders.

## The report

After the upload Zonewiki shows what it would import; nothing is in the wiki yet.
It shows how many pages and files go into which folder, whether it is an Obsidian vault or a DokuWiki, and what changed on the way (a DokuWiki's pages count as notes here):

| Heading | What it lists |
|---|---|
| **Renamed** | Notes whose page got another name: two notes of the same name, or a name a page can't have |
| **Links with several targets** | A link that could mean several notes or files, and the one chosen; in a vault also an embedded file that isn't at its path, and the one of that name taken instead |
| **Links to nothing** | A link to a note or file that isn't in the zip, left as written; from a DokuWiki, a link to a missing page leads to where the page would be, and a missing file is its caption and its path: Bob Martin (missing file: `ns/interview.mp4`) |
| **Lost on the way** | What has no equivalent in Zonewiki: block references, embedded notes, Dataview; from a DokuWiki a plugin's syntax, merged table cells, header cells below a table's first row, raw HTML, a file as a link's text |
| **Left out** | Files no note links to, canvases, drawings; a DokuWiki's page history |

Click **Import** to write the pages (it says **Importing …** until they are written), or **Cancel** to drop the upload.

A note called `AGENTS.md` or `CLAUDE.md` would become a guide for AI assistants, which only an admin may write: it is imported as `agents-` or `claude-` instead, and the report says so.

## After the import

The import opens the folder's index page, which lists every imported page and keeps the report.
The home page of where the pages went (the wiki's, the space's or your private one) gets a line linking it.

The import is one change in **Changes**: **Undo** there takes all of it back, the pages, the files and the line on the home page.

Zonewiki keeps the upload until you click **Import** or **Cancel**, an hour at most; after that, upload the zip again.

How notes, links, tags and callouts are converted: [Importing pages](../spec/editor.md#importing-pages).
