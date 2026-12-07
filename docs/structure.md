# Project structure

What each file and folder of the repository is for.
`AGENTS.md` points here; keep it up to date when the structure changes.

```
/
├── AGENTS.md               # How to work on Zonewiki; the index of the spec
├── README.md               # For people who find the repo: what Zonewiki is, features, quick start
├── CONTRIBUTING.md         # Bug reports, feature requests, how a change gets in (points to AGENTS.md)
├── SECURITY.md             # How to report a vulnerability (privately, GitHub's advisories), what counts
├── LICENSE                 # AGPL-3.0-or-later
├── THIRD_PARTY_LICENSES    # Licenses of Go, the Go modules and the embedding model (the vendored libraries' are next to them)
├── zonefiles.go            # Package zonefiles: Zonewiki's own files built into the binary (go:embed): public/, README.md, the manual, the spec, the screenshots, the licenses
├── go.mod                  # Module zonefiles, the root's: go:embed reaches only below its package's folder, so go/go.mod takes it from ../ (replace)
├── docs/manual/            # The manual, for users (see Manual in AGENTS.md); /help shows it
├── docs/spec/              # The feature spec, one file per area (see Spec in AGENTS.md)
├── docs/structure.md       # This file
├── docs/licenses/mermaid_notices.py  # Writes public/vendor/mermaid/THIRD_PARTY_LICENSES from the bundle's source map
├── docs/screenshots/       # The README's and the manual's screenshots + make_screenshots.py (./run.sh screenshots)
├── docs/logo/              # Zonewiki's logo: the mark (public/favicon.svg's) with "Zonewiki" outlined in Source Serif 4, light and dark, the mark alone, GitHub's social preview (1280x640); make_logo.py writes the SVGs, with --png the PNGs (mark.png, social-preview.png, the home-screen icons)
├── Containerfile           # The image: a Go build stage (Zonewiki's own files built in, the big vendored bundles packed by scripts/pack-vendor.sh), the model (opt-in), an Ubuntu 26.04 LTS runtime with the binary and the licenses
├── compose.yaml            # Runs the prebuilt ghcr.io image, no checkout or build; run.sh drives it beside it alone (see docs/spec/deployment.md)
├── compose.build.yaml      # Builds the image from the checkout and runs it (run.sh drives it in a checkout)
├── compose.podman.yaml     # Rootless podman only: userns keep-id (run.sh adds it to either)
├── Containerfile.tools     # Tools image: Go (and gcc, for its race detector), Playwright + Chromium, the tests' Python packages, Node for tasks-core tests, ESLint for the browser's code (from tests/eslint/package-lock.json), gitleaks, git, pngquant, gopls and ast-grep (./run.sh ask)
├── run.sh                  # Helper script: up/down/logs/update, user/config (via compose; beside compose.yaml alone the prebuilt image, in a checkout a build), build, test/e2e/bench/retrieval/binaries/leaks (CI runs these too), ask (gopls, ast-grep in one reused tools container); bash 3.2-compatible (macOS)
├── scripts/pack-vendor.sh  # Gzips the vendored bundles over 100 KB in a copy of public/ for the release builds (the Containerfile, run.sh binaries); the checkout keeps them raw
├── .githooks/pre-commit    # Refuses a commit with a secret in it (gitleaks); on with git config core.hooksPath .githooks
├── .githooks/pre-push      # Runs the clone's own .git/hooks/<same name>, if any (core.hooksPath would skip it); post-commit and post-rewrite are copies
├── .gitleaks.toml          # gitleaks: the default rules; the generic key rule skips public/vendor/ (minified names)
├── .gitattributes          # LF line endings for *.sh and .githooks/* (Windows checkouts)
├── .env.example            # Template for .env: every setting, commented
├── .env                    # Your settings (gitignored; copy of .env.example)
├── dist/                   # The release binaries ./run.sh binaries builds, with SHA256SUMS (gitignored)
├── .forgejo/workflows/ci.yml  # Forgejo Actions: checks (run.sh test, e2e, leaks), the bench (run.sh bench), search's floor (run.sh retrieval), build + push the image
├── .github/workflows/ci.yml   # GitHub Actions: the same checks, the image for amd64 + arm64 to ghcr.io, a v* tag's release binaries
├── .github/workflows/codeql.yml  # GitHub's code scanning (CodeQL): Go, the browser code, scripts and workflows
├── .github/codeql/            # What CodeQL scans (codeql-config.yml: not tests/) and Zonewiki's own checks told to it (extensions/zone-go/models.yml)
├── .forgejo/issue_template/   # Issue templates: bug.md, feature.md
├── .github/ISSUE_TEMPLATE/    # The same two for GitHub, and config.yml (a security problem goes to a private report)
├── go/                     # The server: package main, the flags, the order of the start and the commands, and the packages under it in go/internal/, from the bottom: pure code without Zonewiki's state (the leaf packages), the markdown renderer and the semantic index (internal/render, internal/semantic), the wiki (internal/wiki: the operations: pages, tasks, lists, notes, places and access, history, settings, users, mail, and the wiki's own search: the indexes, the ranking; the wiki's start, startup.go), the assistants' tools (internal/mcp) and the web (internal/web: routes, handlers, views, login, sessions, OAuth, the browser's files, the HTTP door of /mcp); each imports of Zonewiki only what its list says, and only the web serves HTTP (go/layers_guard_test.go)
│   ├── go.mod, go.sum      # Go modules, exact versions (goldmark, x/text), and zonefiles from ../
│   ├── main.go             # main: the flags (the address to listen on: listenAddress), the usage, the table of commands (zonewiki eval, manual, user, group, space, config, export, import, each in its file); zonewiki version, zonewiki health, zonewiki licenses, zonewiki upgrade --dry-run (what the next start moves into spaces/)
│   ├── commands.go         # zonewiki user (add, passwd, token, role, email, group, disable, enable, invite, reset, remove, list), zonewiki group (includes, owners, list) and zonewiki config (check, set, unset, passwd, token), which edit the settings file as settingsedit.go does
│   ├── transferstate.go    # What each user keeps beside the wiki, in an export and an import: their watches, looks and mail choices, read as anyone's making and written anew
│   ├── transfer.go         # zonewiki export (the whole wiki in one file: a clone, the settings file and the users' own files) and zonewiki import (a wiki from such a file, in an empty folder: the history fetched into a repository of its own, the host's settings left out)
│   ├── internal/mcp/     # Package mcp, the assistants' tools: the MCP protocol, the tools and their table, under the web, which names them as mcp.X and makes them for a call (For); it imports of Zonewiki only the wiki and the packages below it, and nothing of net/http (TestMCPImportsOnlyThoseBelow)
│   │   ├── doc.go          # The package's comment: what the tools are
│   │   ├── mcp.go          # MCP protocol (JSON-RPC) for /mcp, and the type Tools, whose methods are the tools; mcp_tools.json the tool definitions
│   │   ├── mcpwatch.go     # The MCP tool watch_page: a page or folder watched, or a task list followed (followListTool)
│   │   ├── mcptell.go      # The MCP tool tell
│   │   ├── mcpfiles.go     # Uploads for assistants: read_file, upload_file
│   │   ├── mcptools.go     # The MCP tools that read, and the table of all tools (ToolTable); mcpwrite.go and mcpreplace.go those that write pages, mcptasks.go the task tools, mcpguides.go the guides, mcpargs.go what they share
│   │   ├── mcp_tools.json  # The tool definitions as clients see them (tools/list), embedded by mcp.go
│   │   └── *_test.go       # The tools' tests (go test ./internal/mcp/): those that name nothing of the web or main, package mcp, as each names the tools' inside or reaches it through their helpers (toolsFor)
│   ├── internal/web/     # Package web, the web: the routes and their handlers, the views and templates, login, sessions, OAuth, the browser's files, the HTTP door of /mcp, all through its Server (server.go), which main makes (New) and serves; it imports of Zonewiki only the tools, the wiki and the packages below them (TestWebImportsOnlyThoseBelow), and is the one package that serves HTTP (TestOnlyTheWebServesHTTP)
│   │   ├── doc.go          # The package's comment: what the web is
│   │   ├── server.go       # The web server: the type Server, the web of one wiki, whose methods every function of the package that reaches the wiki is; listening, the start's warnings and first lines, the idle exit, the routes' mux, the request checks around them
│   │   ├── login.go        # The login gate's routes: /login, /logout
│   │   ├── static.go       # public/ served as it is (gzipped, kept by the browser), from the folder or the binary's copy; a file sent with its type
│   │   ├── uploadsweb.go   # Uploads in the browser: _assets/ served to who sees them, inline only as passive media, and saved (POST /api/upload)
│   │   ├── security.go     # Host and Origin checks, the page policy, login, signed session (and its user), the wait a throttled client is told (waitMessage)
│   │   ├── groupsweb.go    # The Groups page (/groups): the groups a user is in or owns, each with the spaces naming it that the user is in, an admin's every group there and the folders no one sees, and the routes that make, change, leave and end a group
│   │   ├── spacesweb.go    # The Spaces page (/spaces): the spaces a user is in, the main one first, making one, Manage… (members, title, the changes to its list, Remove) and Leave…, an admin's other spaces and the folders in spaces/ that are no space
│   │   ├── admin.go        # The admin page (/admin, admins), its Wiki tab (the wiki's timezone) and its Users tab: roles, each user's groups (of those there are; groups themselves are on /groups), disable, remove, writing the settings file as the commands do (settingsedit.go)
│   │   ├── linksweb.go     # The links in the browser: the Users tab's open links, its invite, reset and revoke routes, the welcome page /welcome/<token>
│   │   ├── signupweb.go    # The sign-up page /signup: the form, and what it says back
│   │   ├── email.go        # Settings, Notifications (/notifications): which mail you want, a box a kind; and your mail address: set in the browser with your password, an admin's on the Users tab, confirmed by a mailed link before any mail goes to it; .zone/confirms
│   │   ├── assistant.go    # Connect an assistant (/assistant): your MCP token made and revoked in the browser, with your password again; your assistants' connections as the page lists them (grantsOf), changed (less without the password, more with it) or ended
│   │   ├── oauth.go        # OAuth for /mcp: the metadata, client registration (nothing kept), the consent page /oauth/authorize, /oauth/token, /oauth/revoke
│   │   ├── oauthlog.go     # The OAuth log (oauth-log = yes): a line on stderr for each request of a connect, its secrets as their length
│   │   ├── password.go     # Change password (/password): your password changed in the browser, with the one you have
│   │   ├── usageweb.go     # Usage in the browser: the routes counted as they are answered (usageGate), who may see the counts (seesUsage), the page /usage
│   │   ├── signout.go      # Sessions signed out: .zone/signed-out
│   │   ├── stalls.go       # A request body or response that stands still for a minute fails (noStalls)
│   │   ├── setup.go        # The first-run page: /setup, a first login for a wiki other devices reach
│   │   ├── privateweb.go   # The ways in: /private and /groups/<group> open the private home and a group's, making it on the first visit
│   │   ├── routes.go       # The wiki's routes: pages, the editor, notes, search, previews
│   │   ├── pageopsweb.go   # The page writes' door in the browser: a route that writes pages under PagesMu (writesPages), a refusal answered with its status (pageFailed, refusalStatus)
│   │   ├── importsweb.go   # Import pages in the browser (/import): the form, the zip uploaded, its report, Import and Cancel
│   │   ├── gettingstartedweb.go # Getting started in the browser: the panel on an empty home page (shown, never written), POST /example-pages
│   │   ├── views.go        # The page shell, breadcrumb, modules, menus, the settings pages' tabs (settingsTabs), side columns; templates/ (embedded)
│   │   ├── foldersweb.go   # The folder view /folder/<path>, the breadcrumb's folder crumbs, New page here's folder
│   │   ├── pagesweb.go     # A page refused in the browser: 404, 403 for a viewer's change to a shared page, sharing mode's Hidden page (refusePage, refuseWrite)
│   │   ├── render.go       # A page's render: wikilinks, [[tasks:]], [[task:…]], frontmatter, sources; Server.markdown, the one way into the renderer (internal/render): upload links encoded, the image policy and the log handed in
│   │   ├── history.go      # History, revisions, diffs, restore, deleted pages, uncommitted changes
│   │   ├── changesweb.go   # Changes (/changes): the commits by day, the filters, Show more, and the route that undoes (POST /changes/undo)
│   │   ├── watchweb.go     # Watching pages in the browser: POST /watch and /watch/read, and where they go back to
│   │   ├── tellweb.go      # Telling someone about a page in the browser: POST /tell/{slug...}, the names its form's fields hold
│   │   ├── updates.go      # Updates (/updates): what is new for the user, a page of its own with a section a kind (the pages that mention them, the watched pages that changed; the task app in its Updates mode), a row marked read and unread again; the top bar's bell and its count
│   │   ├── tasksapi.go     # The /api/tasks routes
│   │   ├── tasksembed.go   # The [[tasks:]] embed: its HTML, its settings dialog, the counts the Tasks links show
│   │   ├── retrievalweb.go # Search as the browser shows it: the results of the search modal and the /search page (doSearch), a page's Related section (relatedSection)
│   │   ├── mcpweb.go       # The HTTP door of /mcp: the route (mcpEndpoint), who a bearer token is (mcpAuthorized, connectionUser), a later version's probe (laterVersion), a tool run for a request (callMCPTool)
│   │   ├── mcpfilesweb.go  # The file routes taking the MCP token or an upload ticket (tokenRequest), the ticket spent (takeUploadTicket)
│   │   ├── help.go         # Help: the manual and the spec in the browser (/help), and zonewiki manual DIR (them as HTML for a website)
│   │   ├── templates/      # The pages' HTML templates, embedded by views.go
│   │   └── *_test.go       # The web's tests (go test ./internal/web/): those that name nothing of main; package web_test (server_ext_test.go) where they name only what the web exports, package web where they need its inside or the tests' helper web
│   ├── internal/wiki/    # Package wiki, the wiki layer: the operations (pages, tasks, lists, notes, places and access, history, undo, refusals and their catalog, settings, users, mail, the wiki's own search, the wiki's start), under the tools, the web and package main, which name it as wiki.X; it imports of Zonewiki only the packages below it (TestWikiImportsOnlyThoseBelow)
│   │   ├── doc.go          # The package's comment: what the wiki is
│   │   ├── startup.go      # A wiki's start before it is served: its folder opened and checked, the settings file taken and the format checked, the wiki made ready (git, the home page, what an earlier run left, the task files), the semantic index started; fatal
│   │   ├── log.go          # Zonewiki's log: logf, a line on stderr with "Zonewiki: " in front
│   │   ├── files.go        # Zonewiki's own files: public/ and the docs from a folder on disk (--public, --docs, found from the binary when it is the user's own: ownfolder_*.go) or the binary's copies (zonefiles); zonewiki licenses
│   │   ├── uploads.go      # Uploads: _assets/ (a private page's and a group's in their folders, a task's in _tasks/files/<id>/ of its space's folder, carried with it to another space), a file's name and path, a file stored and committed
│   │   ├── files.go        # Zonewiki's own files: public/ and the docs from a folder on disk (--public, --docs, found from the binary when it is the user's own: ownfolder_*.go) or the binary's copies (zonefiles)
│   │   ├── uploads.go      # Uploads: _assets/ served (a private page's and a group's from their folders, a task's from _tasks/files/<id>/ of its space's folder), POST /api/upload
│   │   ├── config.go       # What is fixed for the process, from the environment (read once into the wiki's Cfg), and the yes of a setting and the help of a command as they are written (Truthy, IsHelp); what a start checks of the wiki's folder before it writes there (unfinishedImport, newWikiError)
│   │   ├── wiki.go         # One wiki as a running Zonewiki has it: the type Wiki, which holds what the process keeps of a wiki beside its files (the config from the environment, the settings in effect and their reloading, the page writes' locks, the page and search caches, the semantic index, the task store and what is kept beside the task files, sessions, throttles, connections, the morning's mail's state, the usage counts, the watches), and NewWiki. A function that reaches any of it is a method of *Wiki, in the file of its area, or in a web file of *Server (server.go), which asks it as sv.wk, or in an mcp file of *Tools (mcp.go), as tl.wk, and in a main file a function that takes wk first; main makes the wiki the process serves, a test makes its own (testWiki), and no variable holds one
│   │   ├── configfile.go   # The settings file .zone/config: its keys, Settings (Settings(), reloaded when the file changes), the line edits
│   │   ├── storage.go      # upload-max and storage-max: sizes (25MB), what the wiki holds (not .git/, .zone/), CheckRoom
│   │   ├── settingsedit.go # The settings file's edits, the same for the commands and the browser: a user's role, groups and whether disabled, a group's section; a file saved only when its settings are good and onto the file as read (SaveConfig; filelock_*.go: one at a time), a change the running Zonewiki takes at once (ChangeSettings); a group in a line, who a change took out of one
│   │   ├── spacefile.go    # A space's file, .zone/spaces/<name> for a made space and .zone/spaces/main for the main space (its member list, title and the keys kept for later), and .zone/spaces.log: reading (ParseSpaceEntry; what can't be read is no one's, in the log), the lookups the settings carry (spaceBook), taken up between requests when a file changes (takeSpaces); the API for what manages spaces: Space, SpaceNames, SetSpaceMembers, SetSpaceTitle, WriteGroupSpaces (a group's space, @<group>:writes), MainSpace and WriteMainSpace (the main space's first list, everyone:writes, admins:owns)
│   │   ├── throttle.go     # The throttles on wrong passwords, tokens and links (Throttle): a client's wrong tries per account and in all, and how long its next try waits
│   │   ├── clock.go        # The wiki's clock and timezone: now, zone (the timezone setting; unset, the process's: ServerZone), the one place time.Local is asked (TestTheZoneIsAskedInOnePlace)
│   │   ├── secret.go       # Secrets: a new random token (newToken: a connection's, a link's, a session's id), one given compared with the one kept in constant time (SameSecret); the key the session cookies are signed with (SecretKey)
│   │   ├── users.go        # Users: roles, groups (who is in which, also by way of a group made of groups), password hashes, sign-in, the password prompt, who a task can be assigned to (assignable, the reserved names me and none)
│   │   ├── spaceentries.go # Entries that name no one: what a change of the settings file does to a user's or group's name, carried into every space's list under the file's lock (saveConfig): a name made has its entries taken out first, one ended after, a group renamed has them carried (rewriteEntries); the names no new group or user has (GroupNameKept, UserNameKept, in users.go); the spaces naming a group that an asker is in (GroupSpacesSeen)
│   │   ├── spaceops.go     # Making, managing, leaving and ending a space: who may, the question asked first where a change takes a space from anyone or shows it to anyone new, a space's name taken for good (SpaceNameTaken), a space's end with its pages deleted or moved to another space
│   │   ├── spaceview.go    # What the Spaces page shows of the spaces: each one's title, list, people and the asker's role, an admin's every space
│   │   ├── spacetransfer.go # The spaces' files moving with a wiki: what an export takes of .zone/spaces/ and an import writes back
│   │   ├── groups.go       # Groups, a named set of people with no folder: a group made by whoever may write, who owns it; its owners say who is in it (written on the users, as an admin's change), a member leaves by themselves; a group renamed or ended (the spaces' lists follow: spaceentries.go); what each includes (groups made of groups); a name a group has is taken (GroupNameTaken); who may do which, and the group's edits of the settings file
│   │   ├── placefolders.go # What is done to a place's folder, given the folder and the caller's words: moved to another place's folder with its pages' links, its files, task lists and home (movePlaceFolder), its pages moved to the shared wiki or deleted when the place ends, whether it has a history (folderHasHistory); it names nothing groups.go declares (placefolders_test.go)
│   │   ├── links.go        # Invite and reset links: .zone/links, a link made, found, used and revoked
│   │   ├── signup.go       # Sign-up: whether it is on, the mail with its link, the account a sign-up link makes, the names it may not take (.zone/removed-users)
│   │   ├── mail.go         # Mail through the deployment's SMTP server (ZONE_SMTP_*) or into the mail folder, for sign-up, confirming an address, the tasks' news and the morning's mail
│   │   ├── spool.go        # The mail folder (ZONE_MAIL_SPOOL): each mail a file in .zone/outbox/, which the host sends
│   │   ├── notify.go       # A task given to a user is told to them: the mail (TellAssigned, called by the task writes), who gets one; the kinds of mail a user turns on
│   │   ├── digest.go       # The morning's mail (a viewer's too, of their watched pages): once a day, what is new for a user since the last one (their tasks' updates, the pages they watch) and what is due; .zone/digest.json; when Zonewiki asks to be started for it (.zone/wake)
│   │   ├── grants.go       # Connections: the assistants users let in through OAuth, their token hashes in .zone/grants, what each was given less (Less: the spaces by name, a limit kept before spaces read as it reached; ReachSaid in words; regroupGrants at a space's end); a client's name as Zonewiki shows it (ClientName); an open authorization code (AuthCode)
│   │   ├── usage.go        # Usage: how much the wiki is used, as counts a day (sign-ins, people active, page views, searches, changes, assistants' calls), kept 8 weeks in .zone/usage/ (counts.json without a name, users.json each user's last active day)
│   │   ├── place.go        # The access code, with membership.go, access.go and placewords.go (the guards in access_guard_test.go say what each alone may say). What a place is and where it is kept, whoever asks (nothing here takes an asker): a page's place (PlaceOf, PlaceAt: everyone's, spaces/~/<user>/, spaces/<group>/; GroupPlace, a group's by its name and never a user's folder), a task's files' (PlaceOfTask) and an owner's (OwnerPlace), what a place is (Place.Shared, personal, forMembers), who acts there (author, listsOwner); where a place keeps what is its (Place.Folder, home, uploads, indexName; UserFolder, OwnerFolder and FolderOwner for the task store), SpaceFolder for a folder in spaces/ by its name there, whether a path is in a user's or a group's folder (InUserFolder, InSpaceFolder), the name of the folder of them all for a message or a listing (SpacesFolder), where a "~" may stand in a page's name (UserMarkPlaced) and what has one elsewhere, for the start's log and the dry run (StrayMarks, StrayMarksLine), the patterns that spell such a path, and what lies in spaces/ as a user's folder that is no one's (StrayPrivate) and the folders private/ and groups/ that are no one's (ClosedFolders)
│   │   ├── membership.go   # The access code: who is in a place (Place.member, with a connection's limits, the one function that reads them, then the place's member list, Place.members: a made space's its file's, with lookups by a user's name and a group; the answer says as what, a member or an owner; on it sees, own, theirs, seesTaskFiles, the asker's own private place, hasPrivate, LacksPrivate and PrivateFolder, the made spaces an asker is in, from the lists' lookups, SpacePlaces, SpacesFor and taskSpaces, and a place's people, PlaceSeers, losers, ListMembers, worked out once per settings and kept on them, settingsPeople), whether every reader of one place sees another (Place.Within, of the two member lists), which tasks a page names every reader sees (tasksEveryReaderSees), the folders in spaces/ no one sees (StraySpaces); the asker (AsUser). The one file of the access code that asks the settings who is in a group
│   │   ├── access.go       # The access code: who may see and change what, asked of the place as any other code asks it (no kind read, no kept folder built here): CanSee, CanWrite, CanSeePath, seesFile, CanSeeTask, CanSeeList, CanWriteList, CanManageList, who writes at a place (Place.Writes, MayWriteTasksAt), who writes at all (ChangesNothing, MayWriteTasks, capRefused) and why a write is refused (WriteRefused), who writes a guide (guideRefused, guidePage), what an asker finds in a list (CanFind), a public wiki's visitor, what an asker sees listed (VisiblePages, seenFolders, seesIn), and a commit message without the names they don't see (HideNames)
│   │   ├── guides.go       # What a guide is: the wiki's (GuideSlug), a folder's (GuideFiles), the files they pull in (ImportRE, ImportDepth), the pages the wiki's guide pulls in, its place (wikiGuidePulls); access.go decides by it who changes one, mcpguides.go reads them for the assistants
│   │   ├── placewords.go   # The access code (the kind guard leaves it out, with place.go and membership.go; the other guards hold it as any file): how a place is said and shown, which tells its kinds apart as place.go and membership.go do: who sees it in words (PlaceWho, PageSeenBy, WhoOpens), its name in search (PlaceName), its sign and mark (placeIcon, placeMark, GroupTitle, LinkMark), how the templates and the browser are told it (MarkedAs; NewFrom, a link to a new page's ?from=), its folder's label and crumb (folderLabel, PlaceCrumb), its home's first text (homeText)
│   │   ├── moveuploads.go  # What a page moving to another space takes along of the uploads it shows: every form of an upload's link, the copies planned, staged and put in place, refused where they can't go
│   │   ├── folders.go      # A folder's listing as its asker finds it (ListFolder): subfolders with counts, pages with summary lines
│   │   ├── private.go      # The private home spaces/~/<user>/index and a group's home spaces/<group>/index: their templates, their protection; Share… (where a page can go)
│   │   ├── pageops.go      # Page writes the routes and the MCP tools share (delete, rename, restore, create, save, undo, a markdown import: ImportOp, importOptions): checks, text not yet in git kept
│   │   ├── imports.go      # Import pages: a zip of notes unpacked to wait in .zone/imports/<id>/ for its uploader's Import (ImportOp) or Cancel, converted to a plan; the waiting folders swept after an hour and cleared at a start
│   │   ├── gettingstarted.go # Getting started: Add example pages (examples/tour/ and the home page's line, one commit)
│   │   ├── examples/tour/  # The example pages Add example pages writes into tour/ (embedded)
│   │   ├── refusal.go      # What an operation refuses with (refusalError: a kind, a message's key and its values; text() the message), for pages and tasks alike; each door answers it its way. refuse and RefuseAs refuse with a key of the catalog and its values, RefuseSaid with what a helper said (a said)
│   │   ├── messages.go     # The catalog of the texts an operation refuses with or asks first with, and of the words a helper hands to one as a value (PlaceWho, namesOr …): the type message (a text, a format its values go into), the type said (a text with its values, made by with, put together by String()), the texts several areas use; go/messages_guard_test.go holds the calls to it
│   │   ├── messages_people.go # The texts of the refusals about people: groups (groups.go), signing up (signup.go), the admin's users page (admin.go), message constants alone
│   │   ├── messages_spaces.go # The texts of the refusals of a space's file's writes (spacefile.go), message constants alone
│   │   ├── messages_pages.go # The texts of the pages' refusals (pageops.go, imports, places' folders, the search, uploads, room, the example pages), message constants alone
│   │   ├── messages_notes.go # The texts of the notes' refusals (quicknotes.go), message constants alone
│   │   ├── messages_tasks.go # The texts of the tasks' refusals (tasks.go, tasksapi.go, taskby.go, tasksyntax.go, tasksembed.go), message constants alone
│   │   ├── messages_lists.go # The texts of the task lists' refusals (tasklists.go, listfollow.go), message constants alone
│   │   ├── words.go        # Small helpers for text that every layer uses: a text cut short (CutRunes), a word for a count (plural), a count with its word (counted), trailing newlines off (TrimNewlines), a number as text (itoa)
│   │   ├── pages.go        # The wiki's files: slugs, listing, sharing mode, link graph, renames, the pages that embed a list; what a request (Req) looks up once
│   │   ├── repointlinks.go # The links that follow a page that moves: markdown links found and replaced, the links to a renamed page re-pointed where its readers see where it went, a moved page's own re-based, the files committed apart by place, what kept a link from following
│   │   ├── spacemoves.go   # A move to another space, of a page, a task or a list: whether it crosses spaces, the question it asks first (who will see it, who no longer will, both member lists) and whether a yes is to that question
│   │   ├── taskaddress.go  # The addresses of tasks and lists on the Tasks page (TaskHref, TaskLink, ListHref), which renders, views, the changes and the MCP tools give
│   │   ├── gitstore.go     # Git: setup, .zone/ kept out of git (ExcludeState, untrackState), commits, moves, grep over pages, a page's log, diffs
│   │   ├── versions.go     # A page's versions as its history shows them: what a commit did in words (VersionLabel, by commitwords.go), a version's text, path and diff
│   │   ├── commitwords.go  # The words of Zonewiki's own commit subjects, one table both sides use: every writer says a subject with its entry (a guard test reads the code for one that doesn't), a page's history names it by kind (VersionLabel), Changes tells a reader who doesn't see all of a commit the part they see (partSaid), an undo is known by its subject (UndoneSaid)
│   │   ├── deletedpages.go # Deleted Pages: the pages the history holds that aren't on disk, each's last deletion, title and last version, who may read one
│   │   ├── changes.go      # The wiki's commits as their reader may see them (WikiChanges, which Changes and the MCP tool history list), filtered by user, assistant, folder and day, and a page's versions (PageLog); whether an assistant wrote a commit and which (its trailer alone: commitMarkOf); what a row offers to undo (UndoOffers; UndoChangesOp in pageops.go does it)
│   │   ├── lastchange.go   # Who changed each page last (its last commit's author, whether an assistant and which, when, the commit), kept in memory from one scan of the history and the commits since, for search results and for what is news on a watched page; what git says of a page for its view, dirty or its last commit's time (ChangeFacts)
│   │   ├── listfollow.go   # Following a task list: who follows which (in the watch files), since when, the index, Follow list, a task unfollowed alone
│   │   ├── watch.go        # Watching pages: what each user watches and has seen of it (.zone/watch/<user>.json), what is news, the count, what a watch names (WatchKey)
│   │   ├── quicknotes.go   # Notes: create, Move to wiki, Append to page (the routes and MCP share it)
│   │   ├── merge.go        # Several editors on one page: drafts' authors, the bases, the three-way merge, texts left in conflict
│   │   ├── tasks.go        # Task writes (create, change, comment, tag, move in the manual order, delete; the tasks an undo from Changes puts back), as functions the routes and the MCP tools share
│   │   ├── tasklists.go    # Task lists: the lists a user sees (TaskLists, refs), their pins, My tasks (the home view's rule, MineFilter, and its settings), and the list operations (make, rename, delete, share, pin, settings)
│   │   ├── listrename.go   # A list's rename, and the plan its move to another space shares: worked out under the task files' lock before anything is written (the registries, task files and pages that name it), then written and committed, the pins following
│   │   ├── tasksetup.go    # What a start does over the task files (filed by month and list, Zonewiki's format, a shared task in no list into #general), and the mark that lets later starts skip it
│   │   ├── wikiformat.go   # The format of the wiki's files, .zone-format at its root (in git): read at start, a newer one refused, written into a new wiki
│   │   ├── upgrade_spaces.go # The upgrade_*.go files run once per wiki, at its upgrade to spaces, and are frozen but for fixes. The step to format 2: which wiki with users has its users' and groups' folders moved from private/ and groups/ into spaces/ (by the format on disk, the mark of a move due, a journal), what stops it, the first users brought by a change of the settings (usersCame, which writes format 2 at once), the dry run (SpacesMoveDryRun)
│   │   ├── upgrade_steps.go # The move's steps, each done again by a start that stopped: the pages' new texts, the format on disk, the folders (whole, or merged file by file), the tasks' files, the move's commit (every file as it was), the pages, the tasks, .zone/ (watches, drafts, the old index, noshare by name), the commit of the links, the journal removed once both commits are there
│   │   ├── upgrade_listnames.go # The task lists named by their addresses at the upgrade: each name on a page and in a pin rewritten to the address that names to each reader the list it named before (in the move's commit of the links, and nowhere else)
│   │   ├── upgrade_spacefiles.go # The spaces' files the move into spaces/ writes: a space for each group's folder, and the main space's first list
│   │   ├── mentions.go     # Mentions on pages: @name in a page's text, found where a commit is made, noted in the named user's own file, mailed and shown on Updates; what tells nobody
│   │   ├── tell.go         # Telling someone about a page: who it can be told to (tellables), the mention noted in each one's watch file and mailed (TellPage)
│   │   ├── tasklogic.go    # What Zonewiki does with tasks beyond keeping them: a series' next occurrence, completing, history, comments, backlinks, [[task:…]] references; which tasks a view of scopes shows (scopedTasks), a task for today or overdue (TaskFocus, TaskOverdue) and what the Tasks links count (TaskCounts, kept per user in userCounts), the links to My tasks, a list and Updates (MineHref, ListHref, UpdatesHref); newTaskStore, the task store (TaskFiles), wired to the wiki here
│   │   ├── taskby.go       # Comments and history a client sends whole: nobody writes under another's name
│   │   ├── taskseen.go     # What each user has seen of the tasks' news: .zone/seen/<user>.json, read into a task's history for the news' rule and the API
│   │   ├── tasksyntax.go   # The page syntax of tasks: [[tasks: …]] params, [[task:…]], tag rules, date words
│   │   ├── retrieval.go    # Search and LLM retrieval (BM25 + optional semantic index), what a search calls (retrieve): the query's filters, what an asker may see of the results, a result's line, the query log
│   │   ├── searchdocs.go   # What search indexes: a page, a section or a task as a doc, its texts read again from its file, the docs kept per page and per task file (an archive's saved), or made at a start from the index files
│   │   ├── searchindex.go  # The search indexes: BM25 over each place's docs (the shared place's among them; a place's tasks, with the pages that say their titles, beside its pages), a base and its changes, in files or in memory, and the view of the places an asker sees
│   │   ├── searchrank.go   # How search ranks: BM25 fused with the meaning hits (a question) or a lookup's words first, phrases first, a page's sections capped, the section a result opens
│   │   ├── semantic.go     # What the wiki hands the semantic index (internal/semantic): its pages on disk and their texts, its tasks, the settings' floor (SemanticSource); the index ZONE_SEMANTIC_SEARCH or --semantic-test asks for, and the search dialog's status (SemanticStatus)
│   │   ├── uploadtickets.go # Upload tickets: what one allows (UploadTicket), made for upload_file and kept in memory (NewUploadTicket)
│   │   ├── manual.go       # Zonewiki's own docs (the manual, README, docs/spec) searched by section, for the MCP tool zone_help; the manual's pages in reading order (ManualPages), which /help shows too
│   │   ├── wikitest/       # Package wikitest: a wiki of its own for each test of package main, the tools and the web and each external test of the wiki (New, made by NewWikiIn and ended by Settle), and the helpers they share
│   │   ├── helpers_test.go # The helpers the wiki's internal tests call, copies of their twins in wikitest (which they can't import), held to them by TestTheWikisHelpersAreWikitests (go/twins_guard_test.go)
│   │   └── *_test.go       # The wiki's tests (go test ./internal/wiki/): those that name nothing above it; package wiki_test (x_test.go, or x_ext_test.go beside an internal x_test.go) where they name only what the wiki exports, package wiki where they need its inside; the shared case files are go/testdata/
│   ├── internal/taskfiles/ # Package taskfiles, without Zonewiki's state (what it keeps itself is by a file's or folder's path: the parsed files, the counts of writes): the tasks on disk: _tasks/ files (users' private ones in spaces/~/<user>/_tasks/, a group's in spaces/<group>/_tasks/) read and written under one lock, filed by owner (taskmodel.Owner) and month (parsed once, and a file a write didn't touch skipped), each user reading and writing the owners they see (`Owners`), and the lists' registries beside them (lists.json: lists.go); a Store is handed the wiki's folder, where each owner's files are kept (Folder, FolderOwner), its users, the clock, who may write and how a write is committed
│   ├── internal/asker/     # Package asker: who is asking (Asker): a user, or an assistant's connection given less; what every permission question is asked for (`Asker` in the wiki too)
│   ├── internal/atomicfile/ # Package atomicfile: a file written so that no reader sees half of it (pages, task files), synced to disk only where asked (WriteDurable; SyncAll in syncall_*.go)
│   ├── internal/taskmodel/ # Package taskmodel, no globals: a task (Task): its fields, read leniently from a file, written in a fixed key order; tags as the filter matches them; a series' dates (recurrence.go); whose tasks and lists are (Owner, owner.go: the shared owner, a user's, a group's, the one place that knows how an owner is written; go/owner_guard_test.go counts an owner treated as text anywhere else). The API's form of a task (with "private") is the server's (APITask)
│   ├── internal/jsonobj/   # Package jsonobj: JSON objects read a member at a time (jsonobj.Obj; JSONObj in the wiki): task requests, MCP messages and arguments, task files
│   ├── internal/gitrepo/   # Package gitrepo: git run in a repository, a process a call, under a time limit and a context, pathspecs literal, no detached maintenance and none inside a commit (Zonewiki packs in the background: `go/internal/wiki/gitstore.go`)
│   ├── internal/textsearch/  # Package textsearch, without Zonewiki's state (it keeps the words of the texts it analyzed, by the text): BM25 ranking (stemming, fuzzy, excerpts), the query syntax, rank fusion, difflib's ratio (search.go, difflib.go); the index in a file, mapped (indexfile.go, mmap_unix.go, mmap_other.go)
│   ├── internal/mdimport/  # Package mdimport, no globals: a folder of markdown notes (an Obsidian vault for one) planned as a wiki's pages and files, with a report; writes nothing (plan.go: Options, Plan; convert.go: Convert, the rules of Importing pages in docs/spec/editor.md; testdata/: a sample vault and a plain folder, and what they become)
│   ├── internal/mdtext/    # Package mdtext, no globals: markdown source text (frontmatter, fences, code and math masking, headings and anchors, wikilink syntax, the splice of a section's text, checkboxes, slugs)
│   ├── internal/render/    # Package render, which knows no wiki (what a render needs of one, the image policy and the log, comes in Env) and imports only mdtext of Zonewiki: markdown → HTML on goldmark with Zonewiki's rules (markdown.go: checkboxes, callouts, heading ids …; math.go: $…$ and $$…$$ kept as TeX for KaTeX), Zonewiki's own element ids, which no heading of a page takes (elementids.go: HeadingID puts "user-content-" in front), headings and sections as the parser finds them, for the ✎s, the editor, the MCP tools and search (sections.go: PageHeadings, PageSections, FindSection), checkboxes as the parser finds them, so a tick goes to the box the page shows (checkboxes.go: TaskLineKeys, ToggleNthCheckbox); the package's comment, where to start reading (doc.go)
│   ├── internal/semantic/  # Package semantic, which knows no wiki (its pages on disk and their texts as embedded, its tasks, the settings' floor come in a Source) and imports of Zonewiki only leaf packages and the renderer: optional semantic search, section embeddings searched by meaning, the index and its cache kept fresh in the background, Related pages (embed.go: Index, ChunkSections); the model's embedder, its tokenizer and internal/encoder, the vectors pooled, and its files' download, the package's one use of net/http (embed_model.go); the tests' fake embedder (embedtest.go: --semantic-test, ForTest); the package's comment, where to start reading (doc.go)
│   ├── internal/settingsfile/  # Package settingsfile: the settings file's format ([user …] and [group …] sections; the strict parser, line edits keeping comments, the owner-only write); what its keys mean stays in configfile.go
│   ├── internal/tokenizer/ # Package tokenizer: the embedding model's tokenizer (byte-level BPE from its tokenizer.json)
│   ├── internal/encoder/   # Package encoder: the embedding model run in Go, a JinaBERT encoder on the weights in its safetensors file, kept in float16 (encoder.go, attention.go; safetensors.go reads the file, half.go is float16; arena_mmap.go, arena_heap.go hold the weights, workspace.go a pass's working memory; matmul.go the products, kernels_simd.go in vectors with GOEXPERIMENT=simd, kernels_plain.go without)
│   ├── internal/wikiarchive/  # Package wikiarchive: the file a whole wiki moves in (a gzipped tar of a clone and the settings file), written, and read as untrusted: only the history's objects and refs and the settings file, as plain files (wikiarchive.go); a source of entries, a gzipped tar or a zip (source.go), and one unpacking with every check, told by its caller what to keep (unpack.go)
│   ├── eval.go             # zonewiki eval: measures search_wiki's retrieval on your wiki against your questions (./run.sh eval)
│   └── *_test.go, testdata/  # Go tests (go test ./...)
├── tests/                  # pytest over HTTP against the server (conftest.py, goserver.py, settings.py); e2e/ in a browser; bench_tasks.py measures the tasks at a team's size (not in the suites: ./run.sh bench, a job of CI's); retrieval/ a sample wiki, questions and the least search must find for them (its README.md)
└── public/                 # The browser code, served as it is (and built into the binary)
    ├── style.css           # The styling: the look's tokens (:root), pages, the editor, search, dialogs, phones
    ├── tasks.css           # The task app's styling, loaded after style.css
    ├── zonewiki.js             # The entry ES module every page loads; imports the modules below
    ├── js/                 # ES modules: forms (a submit only from a form where Zonewiki puts one), chrome, git, util, completion, search, actions, pagemenu, listsrow,
    │                       #   shortcuts, mdedit, mdtext (the text functions shared with the server), editor, tasklist (its Task list button), page, discuss (Discuss… and a page's linked tasks), figures, fold, present, copyline (Copy buttons), assistant (a connection's Change… dialog), namepick (users and groups as pills); the task app's parts
    │                       #   taskdata, taskview, taskorder, tasktabs, taskchips, taskrender, taskmodal, taskselect, taskmenu, taskkeys, taskdnd, tasktouch, tasksettings; tasktexts, taskutil, datepicker (see Client code in `docs/spec/rendering.md`)
    ├── tasks-core.js       # Pure task logic (no DOM), an ES module — shared by tasks.js, the editor and Node-run tests
    ├── tasks.js            # The task app, an ES module zonewiki.js imports; initTaskApps() starts each .tasks-app: it puts one together and starts its parts in js/task*.js (app, app.st; tests/test_task_app_wiring.py checks what they use of each other)
    ├── favicon.svg         # Browser tab icon
    ├── icon.svg            # Home-screen icon source; icon-192/512.png and apple-touch-icon.png rendered from it
    ├── manifest.json       # Web app manifest (Add to home screen)
    ├── vendor/highlight/   # highlight.js 11.9.0 + github/github-dark themes (vendored, no CDN)
    ├── vendor/gemoji/      # GitHub's emoji names (gemoji 4.1.0, MIT) for `:name` completion
    ├── vendor/katex/       # KaTeX 0.19.0 (MIT): katex.min.js, katex.min.css, fonts/*.woff2
    └── vendor/mermaid/     # Mermaid 12.3.0 (MIT): mermaid.min.js, THIRD_PARTY_LICENSES (what it bundles), COPYING.GPL-3.0 (elkjs's license as Zonewiki takes it)
```

## Tech stack

What each concern is built with (Tech Stack in `AGENTS.md` is the short form).

| Concern             | Choice                                       |
|---------------------|----------------------------------------------|
| Server              | Go (`net/http`), one process, one binary (`go/`) |
| Markdown render     | `goldmark` (server renders to HTML), with Zonewiki's rules (`go/internal/render/markdown.go`) |
| HTML views          | Go `html/template` in `go/internal/web/templates` (embedded in the binary), auto-escaped; what every page's layout shows is a typed `pageShell` (`.Shell`), a view's data a struct embedding `view` (`pageView`, `editView`, `historyListView` …; `page()` takes nothing else) |
| Syntax highlight    | `highlight.js` (vendored in `public/vendor/`, no CDN) |
| Math, diagrams      | KaTeX and Mermaid, vendored in `public/vendor/`, loaded by a page that has math or a diagram |
| Fonts               | The system's sans for text; Source Serif 4 for headings, vendored in `public/vendor/source-serif/` (variable weight, Latin and Latin Extended) |
| Styling             | Custom CSS (classless, semantic HTML); the look (warm paper and ink, a deep green accent, serif headings) is shared with zonewiki.com and Zonewiki CP's pages: its tokens are the `:root` variables at the top of `public/style.css` |
| In-browser editor   | Plain `<textarea>` with live preview         |
| Search              | BM25 in `go/internal/textsearch`, optionally fused with semantic search (`go/internal/semantic`; its model run in Go, `go/internal/encoder`); search modal (Ctrl+P) and `/search` |
| Storage             | Plain `.md` files in `$ZONE_DATA` (tasks in `_tasks/*.json`) |
| Container           | Compose with Podman or Docker (Ubuntu 26.04 LTS base image) |
| Tests               | `go test` for the server's internals; pytest over HTTP against the server, Playwright in a browser |

No build step for the browser code (no bundler: the server serves `public/` as it is).
The binary carries `public/` and the docs too (`go:embed` in `zonefiles.go` at the root, a module `go/go.mod` takes from `../`), but a checkout's folders win, so an edit there needs no rebuild (What the binary holds in `docs/spec/deployment.md`).
No database.
Auth is optional (a password, or users; see Key Constraints).
