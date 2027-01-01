# Spaces

Who sees a page, an upload, a task list and its tasks: every one of them is kept in a space, and the people in a space see what is in it.
This file says what a space is, how one is made and managed, how a page moves between spaces, what follows a space (uploads, search, history, links, lists, guides, assistants), and how spaces are kept and decided in the code.
Accounts, roles, groups' people and signing in are in `docs/spec/users.md`; tasks and lists in `docs/spec/tasks.md`.

## The three rules of spaces

The rest of this file is how they are kept.

1. **Everything is in one space, and whoever is in a space sees everything in it.**
   A page under `<name>/` is in the space of that name; a page under `main/` is in the wiki's **main space**.
   `~/<you>/home/` is your **personal space**, named `~<you>`: you alone are in it, for good.
   A folder beside it, `~/<you>/<name>/`, that you make a space is a **private space** of yours, as closed (Private spaces, below); the personal space is the first of them.
   To anyone who is not in a space its pages, uploads, task lists and history are not there.
   One thing is kept apart from every space: the wiki's guide, a place of its own that every user reads (Guides in a space, below).
2. **Where something is kept is who sees it.**
   Not its tags, not its links, not its name, and nothing written on the page.
   Folders inside a space only organise: a space is never inside a space, each is a folder and a repository of its own (How spaces are kept, below), and no folder inside a space has readers of its own.
   No page has a list of its own, nothing is inherited, and nothing is denied to one person in a space that the others have.
   One thing goes past the list, where whoever runs the wiki turned it on: a share link, which shows one page or folder to strangers for some days (Share links in `docs/spec/security.md`); it makes no one a member.
3. **A space has a member list: people, groups, `everyone` and `admins`, each with a role.**
   Reads, writes or owns.
   A group is a named set of people and nothing else: it has no folder (Groups in `docs/spec/users.md`).
   Who is taken in by several entries (by name, through a group, as `everyone`) has the highest of their roles.

(Hidden inside Zonewiki, not encrypted: whoever has the wiki's folder or git repository has it all.)

## The kinds of space

| Space | Folder | Member list | Made by |
|-------|--------|-------------|---------|
| Main | `main/` | `everyone:writes, admins:owns` at first; its owners change it | there from the start; can't be removed |
| Personal | `~/<user>/home/` | its user, who owns; fixed | with the user |
| Private | `~/<user>/<name>/` | its user, who owns; fixed | its user (Making a private space) |
| Made | `<name>/` | as its owners say | anyone who may write |

A wiki not named yet has no one in any space: its folders at the top are as their paths say, and no one's until a user or a space's file takes them in (a folder with a repository that no space lists is left as it is, and no one's).
Each row's folder is a repository of its own, and every folder is a space's by its name alone: `main`, a made space's name, `~/<user>/home`, `~/<user>/<name>`.

## Members and roles

A member list is made of **entries**; a space's **members** are the people its entries take in.

| Entry | Takes in |
|-------|----------|
| `anna` | that user |
| `@family` | whoever is in the group, a group made of groups counted through |
| `everyone` | every user of the wiki, those who join later too |
| `admins` | whoever has the admin role |

| Role | May |
|------|-----|
| reads | see everything in the space: pages, uploads, lists and tasks, history, Changes, Deleted Pages, its member list, search, an assistant's reads |
| writes | also change it: pages, uploads, tasks, comments, assignments, the manual order, lists; commit, undo and restore; move a page or a task in or out (Moving a page to another space); show a page or folder of it by a share link, where those are on |
| owns | also say who is in it and as what, change its title, archive it, end it, write its guide, manage its lists |

Any entry can have any role, but `everyone`, which never owns.
`everyone` and `admins` can be in the main space and in any made space, never in a personal one.
So a handbook is a space with `everyone:reads, @hr:owns`,
and a space owned by `@leads` is managed by whoever is in that group as people come and go.
The highest role wins, so nobody in a group that writes can be made to only read: who should read less is taken out of that group, or the group's entry is lowered.
A user who is disabled, or waits for approval, is in no space, whatever names them.

**Who reads a space changes nothing in it through any door**: no page, upload, task, comment, assignment, order, list, follower of a task (kept in the space's task file), move in or out, commit, undo or restore, and not its member list.
What is theirs alone they still do, as it writes only their own files: follow and pin a list, watch a page, be mentioned and told of one, and leave the space (Managing a space).
A task is not given to them (Tasks and the people of a space).
An entry of `:reads` written by hand before Zonewiki kept the role takes its people in now; an older Zonewiki reads it as taking in no one.

A space's members see its member list: as it is written, and as the people it comes to.

### The account's role is a cap

The account's role (admin, editor, viewer: Roles in `docs/spec/users.md`) limits what its user does anywhere.
A viewer reads in the spaces they are in and changes nothing, whatever a space says: an owner's changes to a space are changes too.
A connection that only reads is capped the same way (A connection given less, below).
A role in a space never gives more than the account may.

### A space keeps an owner

A space's list has at least one entry that owns.
An owner can't take the last such entry out, or lower it, before another is named.
A space is **without an owner** when no entry that owns takes in anyone who may change things: its owning users removed, disabled or made viewers, its owning group ended or empty.
It is then an admin's to hand on (What an admin does, below), and stays as it is for its other members until then.

### Visitors of a public wiki

A public wiki's visitors (`ZONE_PUBLIC`, Public wikis in `docs/spec/security.md`) read the main space's pages and the main space's uploads they show while `everyone` is in it.
Where the wiki is public to edit they change them while `everyone` writes there: a visitor never has more than `everyone`'s role.
Under `everyone:reads` they read the main space, also on a wiki public to edit, where each save is refused (403) and asks them to sign in.
So a main space whose file says `everyone:reads` takes visitors in to read from the build that keeps the role on.
They reach nothing else: no made space, also one `everyone` is in, no upload of another space, no task, no list.
A main space without `everyone` shows a visitor nothing but the sign-in page.

## Using a space

### Making a space

On **Spaces** (`/spaces`: a tab of the user menu's **Settings** beside **Groups**; **Manage spaces…** in the menu of the ⋯ beside the sidebar's heading Spaces) whoever may write makes a space.
**New space**, at the right of the heading, opens the form (New … under The settings pages in `docs/spec/navigation.md`), which asks first who it is for: **Only me** makes a private space (Making a private space, below) and hides the members field; **With others**, chosen to begin with, makes a space with a member list: a name, a title if it should read otherwise, and who else is in it, each with its role chosen as under Manage….
Each choice says what it is for good, the one chosen alone shown.
Only me: "Private for good: nobody can be added, and admins don't see it."
With others: "Admins see that it exists and can add people."
Where only one of the two is offered, its own words stand there alone.
Without JavaScript the form is the same, the members typed as text: the stylesheet hides what the choice doesn't take (`.spaces-new` in `public/style.css`), and the server reads the members only with **With others**.
They own it.
**Make the space** goes to its home, `<name>/index`, which asks what the space is for.
The name is the space's address for good (A space's name, below); what people call it is its title, which its owners change.
Not for a viewer or a visitor.

### A new page from a link

A bare wikilink names a page of the space its page is in, so `[[idea]]` on `dev/standup` is `dev/idea`; `[[/main/idea]]` names the shared page `main/idea`, and is kept so on purpose (`mdtext.TopLink`, below).
A bare link to a page there isn't, on a page of a private space or a made space, leads to a new page **in that space** (`dev/idea`), where you may make pages there and may change the page the link is on:
- the link leads (`/page/dev/idea?on=<page>`, unmarked) to that page's editor, which says people and **This new page will be a page of @dev** (for a private one a lock and **This new page will be in your private space**; `LinksInSpace` in `go/internal/pages/pageopsedit.go`); its save writes that page alone, the linking page's link names it already;
- nothing is written by following the link, or by opening or leaving the editor;
- **Did you mean** (pages of the name elsewhere) is asked above it, as for any missing page.

For a shared page instead, link to it (`[[/main/idea]]`, **New shared page** in the `[[` completion), or move the page afterwards.
A link that names the main space (`[[/main/idea|idea]]`, what **New shared page** inserts: `mdtext.TopLink`) is the shared page on purpose: it carries no `on` (`/page/main/idea?from=group:dev`, marked 🌐, `.wikilink-shared-new`, "Creates a shared page"), so it leads to the shared page's editor, and Did you mean points it nowhere else; a rename points it at the new name (`[[/main/ideas/new|idea]]`).
In the editor `[[` offers the space's new page first and **New shared page: …** after it (Private and group pages in the completion in `docs/spec/editor.md`).

### Moving a folder to another space

**Move folder…** in the folder view moves a folder's pages to another space, or to another path in its own, which renames it.
A folder becomes a space this way: make the space on **Spaces**, then move the folder into it; from your personal space it is how a folder gets a second reader.
It is offered for a folder in a space where you write, when you write in some space; a dialog chooses the space (those you write in, as Move to space… offers them) and the folder's path there.
It is a move to another space and asked as one (Moving a page to another space, below): the question says who will and who no longer will see the pages, and **Yes, move it** is the yes to that question alone, so one changed since asks again.
Each page is asked where it is and where it lands, as the assistant's folder move asks it, and links follow as for a page.
**A space's own folder is not moved by it, nor by an assistant's `rename_page`**, but for a private space of your own (next section; one check, `CheckFolderMove`, "is a space's own folder"): the wiki's top, `<name>`, `~/<user>`, `~/<user>/home` and a private space's `~/<user>/<name>` are known by the path's shape alone, as spelled (`SpaceTopByName`), so to anyone else the answer is the same whether such a space or user exists or not.
Not offered, and refused, in sharing mode; a folder you find nothing in is refused as one that doesn't exist.
A folder holding something the files can't list (a folder below that can't be read, a page's name on what is no file) moves nothing: "Nothing was moved: … holds a page that couldn't be read", the entries named only in the log; a space's end, which looks at its folder whole, is refused the same way.
Its dialog and route are in The folder view in `docs/spec/navigation.md`.

### Moving all of a private space's pages

**Move folder…** on the top of a private space of your own (`~/<you>/journal`), or an assistant's `rename_page` of that folder, moves all of its pages at once: into a folder of another space, or into its top with no folder given (in the browser the main space wants a folder's name).
It is the same move, asked once for all the pages with who will see them; it is offered for an open private space alone, to its user, and to a connection given your Private (`SpaceTop`, `OwnPrivateTop`).
**The space stays**, open and empty, with its name and title: the move takes its pages, not the space.

| What is in it | |
|---|---|
| Its pages, those in subfolders too | go |
| Its home, still as Zonewiki wrote it | stays, as it says that you alone see the space (`untouchedPrivateHome`: its text, whatever title it was written with); a space that holds nothing else moves nothing: "Nothing was moved: Journal holds no page but its home" |
| Its home, changed by you | goes, to `<folder>/index`; the next visit of the space makes a new one. Where the target has a home, as a space's top mostly has, the move is refused naming it: choose a folder |
| A guide | goes where you may write a guide, else the whole move is refused |
| Uploads its pages show | copied along (What a move takes along, below) |
| Files no page shows, its task lists, its history and Deleted Pages | stay, yours alone as before; the history is there as long as the space is |

One function lists the pages that go, for the check and for the move (`movingPages`), so the question is about what moves.
Once moved, both doors say that the space is still there, what stayed in it, its untouched home among it, and that **Close…** under **Settings › Spaces** closes the space (`EmptiedSpaceSaid`): `rename_page` in its answer, the browser a line above the folder the pages went to.
It is said to the mover alone, never in sharing mode: the pages' new readers aren't told where they came from, nor by the address (`moveSaidCode`, The folder view in `docs/spec/navigation.md`).

### Managing a space

**Spaces** lists each space you are in with your role in it: you own it, write in it or read in it (a viewer reads, whatever the list says).
An owner sees **Manage…** beside the space: its members, a row per entry with its role chosen from reads, writes and owns (`everyone` is never offered owns), × to take it out and a box to add one with its role; its title, its guide to edit or write (Finding a guide in `docs/spec/users.md`), **Archive**, **Close…**.
Without JavaScript the list is text, each role typed after a colon (`bob:reads, @family`), `:writes` where none is typed; either way the server reads what is sent.
The box to add one completes as a task's tags do: a user's name as you type (one a task can be assigned to; an admin every user), `everyone` and `admins`, and after `@` a group you are in (an admin every group); Tab, Enter or a click takes the suggestion as an entry, a comma or a space ends a name typed out, and on an admin's page one that names no user or group is marked before the form is sent (Making and managing a space in `docs/spec/users.md` says which names the page carries, and to whom).
**A change that shows the space to anyone new, or takes it from anyone, is asked first**: adding an entry says who will see the space, its pages, lists and history; taking one out whom it takes what from (for a group, `everyone` or `admins`, the people, more than eight by their number).
**A role lowered to reads, or raised from it, is asked too**, after who gains and loses the space, of the people it comes to: "bob will read Recipes but no longer change it", "carol will change Recipes, not only read it".
Who only reads counts among who gains and loses the space; a viewer, who changes nothing anyway, is never said to be lowered or raised; a role changed between writes and owns asks nothing.
**Yes, do it** makes the change; the yes is to that space and that list alone, and once the list was changed since the form was opened, by another owner or as a group in it was renamed, nothing is asked or written: the page shows the list as it is now, to change again (Making and managing a space in `docs/spec/users.md`).
**The names are checked against the settings file too**, as it is while the list is written, for a new space's list and the host's commands as well: a group renamed or a user removed there a moment ago is refused as any name of no one is, and nothing is written.
Where the file doesn't say who is there (it is missing, can't be read, has an error or names no user) no list is written either; the host and an admin are told why, an owner that an admin has to mend it.
Two changes bring no name to check: leaving a space, which goes on whatever the file says, and a command of the host's that only takes names out or adds `everyone` or `admins`, which works where the file is missing or names no user, but not where it can't be read or has an error, as no command does.
**A role lowered or a member taken off holds as soon as the change is made, for what they write and what they read.**
That holds for a member taken off the list entirely and for an owner lowered, who manages nothing there from the change on: a request already running reads by the settings in effect, and writes only what those it was let in under allow too, so a role raised writes from the next request on (A change takes effect at once in `docs/spec/security.md`, How reloading works in `docs/spec/users.md`).
Someone named in the list leaves by **Leave…**, a reader too, unless theirs is the last entry that owns; a viewer doesn't leave; who is in a space only through a group, `everyone` or `admins` leaves by leaving that.

| Action | Who may | Where |
|--------|---------|-------|
| Make a space | whoever may write | Spaces |
| Make a private space; change its title, close and reopen it | whoever may write, for themselves (an admin too reopens it) | Spaces: Only me; Manage… |
| Move a folder to another space | who writes where it is and where it lands | Move folder… in the folder view |
| See a space, its pages, lists and member list | its members | everywhere |
| Change its pages, uploads, tasks, lists | members who write or own, not who reads | everywhere |
| Change its member list or title; archive or end it | its owners; an admin | Manage… on Spaces |
| Write its guide; manage its lists | its owners | the guide's page; a list's ⋯ menu |
| Make a share link to a page or folder of it, where share links are on | members who write or own | **Share link…** in the page's ⋯ menu and in the folder view |
| See its share links and revoke them | its owners; an admin, outside it without what each shows; who made one revokes it from its page or folder | Manage… on Spaces |
| Leave it | who is named in its list, a reader too, but its last owner and a viewer | Leave… on Spaces |
| See that it exists | its members; admins; every user, where it is listed | Spaces |

### A listed space

A space is hidden from whoever isn't in it, its name too, unless its owners mark it **Listed** under Manage….
Every signed-in user who isn't in it then finds it on **Spaces** under **Listed spaces**: its title, its name where the two differ, and its owners; what is in it stays closed, and it stays hidden everywhere else.
So a space for a topic can be found before a second one is made.
Its owners are named as written: the users its owning entries name who can sign in, each once, then "admins" and "a group" once each where such an entry owns; never whom a group or `admins` takes in.
An admin sees no Listed spaces: every space is under Other spaces for them, a listed one with "· listed".
Not listed to anyone: the main space, a closed space, one whose file can't be read, and an archived one while it is archived.
Listing it and stopping are lines under Changes ("listed it", "stopped listing it").
An admin turns listing off for the whole wiki (`listed-spaces = no`, on the Admin page's Wiki tab; on by default): then no space is listed and Manage… offers no Listed.
The rules, the refusals and the routes are in A listed space in `docs/spec/users.md`.

**Ask to join**, in each row of Listed spaces, tells the space's owners who asks; the row then says **Asked**.
It is a message, not a request that waits: an owner who wants the person adds them under Manage….
Whoever the space is listed to may ask, a viewer too; an admin, who sees no Listed spaces, can't; every refusal answers 404, in the words of a space that isn't there.
Who is told: every user its owning entries take in, the people of an owning group and the admins where `admins` owns too, as a row on their **Updates** ("**carol** asks to join") and, for who turned on mail for mentions, by mail.
A person asks a space once until a day has passed or its member list changes, and at most 10 spaces a day; a second ask meanwhile tells no one and is answered as the first.
An owner whose watch file can't be read or written is told by neither: the ask isn't kept there, so each further one would mail them again.
The asker learns no more than that: the answer is the same whether one owner was told, several or none, or a mail failed.
On a later visit the row says **Asked** while an owner's file holds their ask of the day under the member list the space has now, so a row that offers Ask to join again within the day says that no owner holds it.
An owner whose watch file can't be read is told nothing, and the file is never written over.
The details are under A listed space in `docs/spec/users.md`.

### A space archived

**Archive** under Manage…, by its owners or an admin, is for a space that has done its work and should be kept:
everyone its list takes in reads it alone, its owners too, so nobody changes its pages, uploads, lists, tasks or guide, and nothing moves in or out;
its pages stay readable, searchable and linked to for its members, and a page of it says under its title that it is archived.
Its owners still change its member list and title, close it (**Close…**, as any space), and bring it back with **Unarchive**, which gives every role back as it was.
Its share links end as it is archived, as nobody writes there, and unarchiving it brings none back.
It leaves the **Spaces** line for **Archived** on **Spaces**.
When a page elsewhere moves, links to it on the archived space's pages still follow.
Its tasks stay whose they were: whom they can be given to goes by the roles its list gives, archived or not.
A listed space isn't shown under Listed spaces while it is archived; its owners still switch Listed, which holds once it is unarchived.
An archived space that ends comes back archived when restored, and the restore's question says so.
The details are under A space archived in `docs/spec/users.md`.

### A space closed

A space done with for now is closed, and reopened when it is wanted again: **Close…** under **Manage…** and **Reopen…** under **Closed** on **Spaces** (A space closed in `docs/spec/users.md`, with the questions).
Close keeps everything in the space as it is, its pages, uploads, lists, tasks and history, and opens it to nobody, its members, its owners and an admin neither.
To keep a space readable for its members, archive it instead (A space archived, above); Close's question says so.
Its share links end, and reopening it brings none back.
Its owners and an admin see its title and name under Closed and reopen it, and are told that it is closed where they ask a change of it (its title, its members, listing it); to anyone else, its members too, it is a space that isn't there, as a name no space has (`spaceToManage`, `TestAnEndedSpaceIsNotFoundForWhoWasntInIt`, `TestCloseKeepsEverythingAndReopenGivesItBack`).
Its files are served to no one: a file in its uploads is answered, in the browser and to an assistant's `read_file`, as a file that isn't there, a page's list of files leaves it out, and a page's move takes no copy of it (`UploadPath` asks `TasksClosed`, as for a space whose file can't be read).
Its name leaves every connection's limit and stays taken (A space's name, below).
Reopened, it is there as it was, to its members as its list stands then.
One nobody wants again is erased with **Delete for good…** beside **Reopen…** (A space deleted for good, below).
A space whose `ended` is a word Zonewiki doesn't know, or has no word, is as any whose file can't be read: no one's, its owner told of no such space, its name taken, the file left as it is (`TestAnEndedZonewikiDoesntKnowShutsTheSpace`).
An admin has it under Other spaces, headed by its name, with its list of changes as any space's, how many pages it holds and that its file can't be read, naming the line; neither they nor its owner read, change, reopen or delete it.
The log names the file and says what `ended` may be.
A line `repo` beside it (a build between 0.8.0 and 0.9.0 wrote one with `ended = private`) has to go too: one key Zonewiki doesn't know is enough to make the file unreadable.
Until the file is corrected an export of the whole wiki is refused, naming it (`TestExportRefusesWhereClosedCantBeTold`), and so is an import of an archive that holds such a file.
All else goes on while the space's folder is there, the ids of its tasks taken; with the folder gone and the space on `.zone/repos` no task gets an id anywhere in the wiki, until the folder is back or the file says `ended = erased` (`TestASpaceWhoseEndedIsUnknownAndTaskIDs`).
Files left in its folder stay on disk.

### What an admin does

An admin manages every space and reads only those they are in.
Through a connection (an assistant's) they manage only the spaces it reaches, and no closed one, whose name is in no limit; any other is to them as to anyone outside it, a space that isn't there (`AdminAt` in `go/internal/access/membership.go`, `TestANarrowedAdminConnectionManagesNoSpaceItDoesntReach`, `TestANarrowedAdminConnectionIsToldNoEndedSpace`).
On **Spaces** an admin sees every space there is, with its member list, when it was last changed and how many pages it holds (no count, never 0, while its pages can't be listed), and may change its members and title, archive it and close it.
The list is searched by name and title and filtered: no owner, nothing changed for a time, empty.
No link leads to the pages of a space an admin isn't in, and its pages, lists, search results and history are as closed to them as to anyone outside it.
An admin who adds themselves, or `admins`, or a group they are in, is seen to: the space's member list shows the entry,
and **Manage…** lists for the space's members, with the changes to its member list, who came into it and left it by a change elsewhere: to a group it names, or to who is an admin where it names `admins`.
On **Spaces** an admin also sees the spaces without an owner, the folders at the wiki's top that are no space, the entries that name no one, and how much each space stores.
On **Users** an admin sees for each user the spaces they are in, through which entry and as what.

### The personal space

The personal space is your first private space, the one every user has, and the one that is fixed: `/private` opens `~/<you>/home/index`.
Notes, the task Inbox and your private lists are kept there, and so are a new private page, a private task and a note made anywhere, whatever other private spaces you have: that place is not chosen.
Its member list can't be changed, by its user neither: what leaves it leaves by a move.
A viewer changes nothing, so a viewer's personal space is offered nowhere; what is in it from before they were a viewer stays theirs to read.
A removed user's personal space is no one's, with their private spaces in it, and stays on disk with their private spaces' files: **Users** lists its folder for an admin as seen by no one; under **Closed** on **Spaces** an admin deletes it, and each private space, for good (A space deleted for good, below), and until then a user added again under the name has it all again.
That is so of a removed viewer, and of who never wrote, too: each user's home has its repository from the day they are added.

### The main space

It is a space like the others, with a member list and a title, but that its folder is `main/` and it can't be closed.
Its list is `everyone:writes, admins:owns` when the wiki is made, unless its first user made it for themselves alone (A wiki for one person, below), and is its owners' to change from then on.
Changing `everyone` to fewer people asks first and says how many pages and how many people it takes them from; lowering it to `everyone:reads` asks too, as any role lowered (Managing a space).
**With no entry but its owners' it is theirs alone; with none that reads or writes it is off for everyone else:** whoever isn't in it has no **Wiki** line, only the logo, still the way home (`sidebarOf` in `go/internal/web/sidebar.go`), but `/`, where it leads, sends them to their personal space's home, `/private`; a viewer, who has none, finds no page there, but while nobody is in the main space at all (`NobodyInMain`) `/` sends them to `/spaces`, which lists the spaces they are in.
Nothing else changes for them: search and the folder view leave the main space out.
The wiki's guide is not part of it (Guides in a space, below).

### A wiki for one person

Whoever sets up a new wiki says who it is for: "Just me" leaves nobody in the main space, "Me and others" puts everyone in it (Who a new wiki is for, in `docs/spec/users.md`).
An admin adds the main space later, on Spaces with **Add the main space…** or with `zonewiki space members main +everyone:writes +admins:owns`; once added, it can't be taken away again, only narrowed, as a list with an owner keeps one.
Zonewiki never adds it by itself, and an existing wiki stays as it is.

Nobody in it is a list, `members =`, not a missing one: `main/` and its repository are there, with the home page and the wiki's guide.
The state has one question, `NobodyInMain`, and is never told as a choice, as other ways lead there too: an import that found the list lost, the last user it names removed, or the host's command on a list without an owner.
What comes of it:

| Where | While nobody is in the main space |
|---|---|
| `/`, the logo | The private home; a viewer, who has none, finds the page missing |
| Sidebar, search, lists, Changes, Deleted Pages, **New page** | Without the main space, as for anyone outside it (above) |
| A task in no list | The user's own Inbox, as ever |
| A new task list, an import, an upload for no page | The main space isn't offered, an import asks for a space, and such an upload is refused |
| A new user | Sees only their own pages and the spaces that take them in (another space's list may have `everyone`); a viewer only those spaces |
| An assistant | Is told that the wiki has no shared main space yet, and who adds it, unless its connection wasn't given the main space (`GroupsNote`, `docs/spec/mcp.md`); a page or list it names in `main/` is refused, but for the wiki's guide |
| Export and import | The list goes along as it is, and the import says so (`docs/spec/deployment.md`) |
| Other spaces | Made, shared and used as ever: a wiki can share without its main space |

### The mark and the Spaces line

A page says in the row above its title who sees it (`.page-seen`, the file row's first thing, in the view and the editor alike): a lock and **Private: only you see this page.** in your personal space, whatever its title, a lock and **title: only you see this page.** in another private space, people and **title: …** in a made space, and in the main space people and **Wiki: …** (its title) while `everyone` isn't in it, nothing while it is.
**The lock means a private space, and only that**, and is drawn from what the place is (`PlaceSign`), never read out of its title.
So a shared space, the main one too, is given no title with a lock sign (🔒, 🔓, 🔏 or 🔐): New space, **Manage…**, `zonewiki space title` and `zonewiki space adopt` refuse it (`mdtext.HasLockSign`), while a private space, never shared, may have one.
A shared space titled "🔒 Team" before, in a file edited by hand or in a wiki that `zonewiki import` brings, keeps the title until it is given another, whatever else of it is saved; those characters are text beside its own sign, or beside none where shared spaces have none (Move to space…, a section of By list).
A made space whose list so far takes in only you keeps the people, and says so ("Recipes: only you so far"), as its row on **Spaces** does.
A made space and a private one are named by their title, their name where they have none.
Where another space you are in has that title too, the main space's counting only if you are in it (the name would tell you its title), the row gives the title with the name ("The garden (garden): …"), as a title is anyone's to give.
So do the breadcrumb, the menus, a result's folder and what a move offers; your personal space's name there is `home`, its folder's ("Private (home)" beside another private space titled Private, "Private (work)").
Another private space titled Private has its name there whatever your personal space is called, as **Private** alone stands for all your private spaces in search's **Where** and for the personal one in the row above its pages.
The words lead to the space's home.
After the title they say who sees the page: the people its list takes in ("Recipes: anna, bo and carol see this page"; more than three by their number, "Recipes: 14 people see this page", short enough for a phone's line, their names in the link's tooltip, of more than twenty-one the first twenty "and 3 others", `markTip`), or, where an entry of the list only reads, the entries as written, by role ("Handbook: everyone reads, @hr writes").
A member list that can't be read takes in no one, and the mark says so ("nobody sees this page").
The breadcrumb starts with people and the **title** in a space you are in, a lock and the **title** in a private space (your personal space's is **Private** unless its file gives it another), each leading to its top's folder view (The folder view of a space, below); in the main space it starts with the folders, as without spaces.
The search modal's page list carries a made space's title with each of its pages (`space` in `/api/pages-list`), which the tooltip of the people sign there names.
How it works: `PageMark`, `PlaceMark` and `PlaceCrumb` in `go/internal/access/placewords.go`.
The main space and your private spaces are lines of their own in the sidebar, **Wiki** and **Private**; the personal space's is called by its title (The Private line in `docs/spec/navigation.md`); the Wiki line is called by the main space's title (Wiki where its file sets none; a long one cut as a space's is), the phone's tab keeping the word Wiki, and is there only for who is in the main space; the made spaces you are in have theirs under the wiki's, in the section **Spaces**; Private is the section's first (The order in `docs/spec/navigation.md`).
**Private** goes to `/private`, and your other private spaces have lines under it (Where private spaces appear, below).
A made space's line is called by its title and goes to its home; which of the private and made ones have one, up to ten or the ones you pinned, and the list that pins them, opened at the heading Spaces from two on: The Spaces line in `docs/spec/navigation.md`; archived spaces are on **Spaces** only.
In sharing mode the lines are the same; only the ⋯ menu has no **Move to space…** (Sharing mode in `navigation.md`).
**Of the made ones, those this browser opened last come first** in the strip's and the phone's menu of them, the latest at the top, then the others by name.
Opening a page, the home or a folder of a made space remembers it in the cookie `zone-recent-spaces` (`__Host-zone-recent-spaces` over HTTPS), the last eight spaces' names, kept a year; it only orders spaces you are in and chooses which of them have a line, and a name of any other changes nothing and is never said back.
It and `zone-tasks-place` name spaces, which the next person on the browser may not be in, so both are cleared at sign-out, at sign-in, on a request whose session has ended elsewhere, and on a wiki without visitors on any request with no session.
A page you read alone has no Edit, Rename…, Delete… or Commit, and once, below its title, a line says why: "You can read Recipes but not change it: you read it alone. Ask one of its owners."; not to a viewer or a visitor, whose account changes nothing anywhere.
The screens offer a reader only what they may do, and the server refuses the rest anyway: a task they read alone opens with nothing to change, follow or comment on, and **New list…**, Import, Move to space… and Make shared… offer only the spaces you write in, while the **Spaces** line and search's Where list the spaces you only read too.

## Private spaces

A private space is a space of one person: what is in it is seen by its user alone, nobody can be added to it, and an admin has no door into it, as into the personal space.
A user has as many as they like: a journal, a job search, papers nobody else is to read.
**The personal space is the first private space**, the one every user has; the others lie beside it, each a space of its own.

### What a private space is

| | Personal space | Another private space | Made space |
|-|----------------|-----------------------|------------|
| Folder | `~/<you>/home/` | `~/<you>/<name>/` | `<name>/` |
| Member list | you, who own; fixed | you, who own; fixed | as its owners say |
| Mark | a lock, Private | a lock, its title | people, its title |
| Named where a space is named | `private` | `private/<name>` | `<name>` |
| Notes, the Inbox, private lists and tasks | kept here | in the personal space | its own lists |
| Its file | `.zone/spaces/~<you>/home`, only for a title (The personal space's file, below) | `.zone/spaces/~<you>/<name>`: its title, and whether it is closed | `.zone/spaces/<name>` |

**The guarantee is the personal space's, not a rule of its own**: a private space's folder lies beside your personal space's under `~/<you>/`, and no one but you ever sees what is under `~/<you>/` (`Member` answers every place of your folder with you as its one owner, in `go/internal/access/membership.go`).
So a private space's file says only that the folder is a space and what it is called: it can let no one in, and without a file that is read the folder is no one's, not yours either (A private space's file, below).
A connection given Private reaches every private space of its user, one not given it none (A connection given less, below); no limit names one alone.
**Its name is in nobody else's set of names**: two users each have a `journal`, a made space `journal` can be there too, and nothing said to one user about a name tells of another's private spaces.

### Making a private space

**Only me** under **New space** (Making a space, above) asks for a name and a title if it should read otherwise; **Make the space** goes to its home, `~/<you>/<name>/index`, which says that only you see its pages.
The name is a space's name (A space's name, below), checked against your own private spaces alone: one of them refuses it ("You have a private space journal"), and so do `private`, `main`, `everyone`, `admins`, `shared`, `home` (the personal space's folder) and `index` (its home's name); a made space's name, or another user's private space's, is no matter.
In format 4 it is taken too where what lies at its place on the disk can't be told (a folder that can't be listed): the answer says only that, and the server's log which folder and why (`FolderLies`, `privateKeyClaimed`; `TestOnlyMeLogsAPlaceItCantList`). The SQLite store asks no disk (`TestOnlyMeAsksNoDiskOnSQLite`).
**A folder of your personal space with that name stays what it is**: its pages stay in `~/<you>/home/<name>/`, in Private, and the new space, `~/<you>/<name>/`, starts empty; to bring them in, move the folder there (Move folder…).
**What lies at that place takes the name**, as no space keeps it: a folder put there by hand or left from before, an empty one, a file, a link, in any case of the name ("something lies at ~/alice/journal that belongs to no space"), and on SQLite pages it holds there; nothing is written, and nothing in it is read (`privateKeyClaimed`, `TestOnlyMeRefusesWhatLiesAtItsPlace`).
**So does anything at the name of its file**, `.zone/spaces/~<you>/<name>`, laid there as the space is being made too: an emptied file, a broken one, a link, a folder, one that can't be read. It is refused as taken or as a file that can't be read, and nothing is written; a shared space's file and an adopted one's are held to the same (`spaceFileUnread`, `TestANewSpacesFileIsNeverWrittenOverAnything`).
**So does a private space of yours that you closed**: "You closed a private space journal. Reopen it under Closed, or choose another name."
An **Only me** that stopped before its file was written is done by asking again.
Then the file is written and the repository made, as for a made space: the home is made at the first visit (`MakePrivateSpaceOp`, in `go/internal/spaces/spaceprivate.go`, beside `MakeSpaceOp` in `spacemake.go`).
Not for a viewer, who has no personal space offered, or a visitor.

### Using a private space

What holds in your personal space holds in each private one: it is in the **Private** module, a page there has no Discuss… and no Tell…, its pages are found by your searches alone, `in:private` finds them with the personal space's pages and `in:private/<name>` the one space's.
New page, New page here and a link to a missing page on one of its pages make the page in it.
Its uploads are kept in its folder (`~/<you>/<name>/_assets/`, served at `/spaces/~<you>/<name>/_assets/<file>` to you alone).
**Its task lists are its own**, kept in its folder (`~/<you>/<name>/_tasks/`) and named `private/<name>/<list>`, to you alone: `[[tasks: list=todo]]` on its pages names its own `todo`, and your personal space's is `private/todo` there; **Create the list** under an embed of a list not there makes it in the space, and an assistant's `create_task_list` with `space` `private/<name>`; its tasks are yours as your private tasks are (no assignee, no followers, in My tasks, `me` to you); New list… offers it as **For** (`private:<name>`); the Inbox and notes stay in the personal space.
Its guide is `~/<you>/<name>/AGENTS.md`, yours, for your assistant. Its pages are given the wiki's guide and the space's own, not the personal space's, whose folder lies beside it (`guideFolders` in `go/internal/mcp/mcpguides.go`), and yours is given to no one else and to no connection that doesn't see the guide's page.
A guide belongs to its space as a made space's does (Guides in a space).
Its title is changed under **Manage…** on **Spaces**, beside **Close…**, which the personal space hasn't; there is no member list to manage, no Archive and no Listed.
**It is private for good, as a made space has a member list for good: neither turns into the other.**
What is in it is shared by moving it: Manage… says so and leads to its folder, where **Move folder…** takes its pages into a space with others (Moving all of a private space's pages, above), and a task list goes with **Make shared…** in its **List settings…**.
Its history is your personal space's: Changes and a page's history show it to you as they show the rest of your folder.

### A private space closed

**Close…** under Manage… closes a private space as it does a made one (A space closed, above): its file gets `ended = yes`, and nothing else is touched.
From then on nobody opens it, you neither: its pages, history, uploads, lists and tasks are in no page, menu, search, My tasks, embed, task API or assistant's tool, and nothing is written into it.
**Reopen…** under **Closed** on **Spaces** brings it back as it lay: pages, history, lists and tasks with their ids, watches, guide and title.
Its name stays taken meanwhile.

| | Its user | An admin | Anyone else |
|-|----------|----------|-------------|
| Sees under Closed | its title and name | its name and whose it is: a lock, "journal, private space of alice" | nothing |
| Closes it | yes | no: an open one isn't there for them | no |
| Reopens it | yes | yes, for its user alone | no |
| Deletes it for good (A space deleted for good, below) | yes | yes | no |
| Is asked | with its lists named and their open tasks counted | "Reopen the private space journal of alice? Only alice will see it." | – |

**An admin is told the name and the user, nothing else**: no title, date, count, list or page, in a row, a question, a refusal or the server's log, where an admin's Reopen is a line; what of its tasks can't be read isn't looked at for them, so it doesn't refuse them (`PrivateClosed`, which has these two fields; `restoreAsk`).
Neither step has a line in `.zone/spaces.log`: the file is its user's.
A viewer, a connection that only reads or wasn't given Private, and an admin's connection given less than they have do neither, and are told of none; nor does anyone in sharing mode.
The private space of a user no longer in the settings, open or closed, is not reopened; an admin sees it under Closed by its name and whose it was, with **Delete for good…** alone. Added again, the user has it back, and the row is gone.
One whose file can't be read, or says another word than `yes` or `no`, stays shut and is not listed.

Close asks first ("Close your private space Journal? Everything in it is kept, but nobody can open it, you included, until it is reopened. You can reopen it under Closed, or delete it for good there. …"), with its lists and tasks ("Nobody sees its task lists #errands, #reading (3 open tasks) until it is reopened."); Reopen asks too.
Links in its tasks follow a page renamed or moved meanwhile, as a closed made space's do (`landTheirs`, over `EveryTaskFile`); a task file that can't be read is left as it lies, and refuses its user's Reopen, naming it.
A task written in the instant of the Close, before the settings change, still goes in, and closes and comes back with the others.

How it is done: both kinds go through `EndSpaceOp` and `RestoreSpaceOp` (`go/internal/spaces/spaceend.go`), which name a space by its file (`garden`, `~alice/journal`); what differs by the kind is in `spaceclosing.go`.
Close's door holds the page lock, as every door that makes a list does, so no list is made while it runs; what the task folder holds is read strictly (`OwnerHolds`), and what can't be read refuses Close naming it, never "no lists".
The yes is a digest of the question and the space's file, so a yes given for another state, or for another space of the same title, asks again.
A request already running when the space closes writes its tasks no more either (`MayWriteTasksAt` asks the settings in effect too: `UnderBoth`).

### Where private spaces appear

**Private spaces besides the personal one have lines in the sidebar under Private**, at the top of the section **Spaces**, by title, all or some of them (The Spaces line in `docs/spec/navigation.md`); Private itself, called by the personal space's title, goes to `/private`.
The sidebar's edit mode and the menu of its heading's ⋯ have them, but the personal one, before the made ones; the strip's and the phone's Private opens a menu of them alone (The Private line in `docs/spec/navigation.md`).
**Spaces** lists them under **Only you**, the personal space first ("Your default private space: it can't be closed."), each with its title, its name where another space there has the same title, and Manage…; **Listed spaces** never shows one.
**An admin sees as little of a private space as of a personal space**: none that is open on an admin's Spaces, Users or anywhere else, and no setting forbids them; a closed one by its name and user alone, to reopen it (A private space closed, above).
Search's **Where** offers **🔒 Private** (every private space of yours) and **🔒 title** for each one besides the personal space.
Move folder…, Move to space… on a page, Import and the For of a new page offer each private space where they offer the personal one, by its title with 🔒.
An assistant's instructions name the personal space's folder and each other private space's beside it ("~/alice/home/, ~/alice/journal/ only this user"), as does its refusal of a page under `~/` that isn't yours: to you alone, and only over a connection given your Private (Who sees a page in `docs/spec/mcp.md`); its answers say of a page in any of them what they say of one in the personal space; no tool makes, closes or reopens a private space.

## Moving a page to another space

A page changes readers only by moving to another space: a rename, Move to space…, Move to wiki, Move folder…, an assistant's `rename_page`.
One rule holds for all of them.

| Rule | |
|------|--|
| Who may | whoever writes in the space the page leaves and in the one it enters |
| Asked first | always, with who will see the page and who no longer will |
| Seen afterwards | by the space it left, as a delete is |
| Stopped half way | in both spaces, the original untouched, and said so (A move that stopped or was cut off, below) |
| Brought back | by anyone who writes in the space it left (who only reads there sees the move in Changes and Deleted Pages and restores nothing), who restores the page from Deleted Pages as it was there; a folder's move is one line in Changes that offers nothing to bring it back: its pages come back one by one from Deleted Pages |

There is no further rule for a move "to fewer people": whoever writes a page can delete it, and whoever reads it can copy it, so a rule could only keep a page from going quietly, and that is kept by showing the move.

### What the question says

The question names the two spaces by their member lists and, of the people, who gains the page and who loses it:
"“recipes/pasta” will be seen by everyone (the main space). Now @family and bob see it."
"bob will no longer see “plans”, moved out of Dev: in Ops, @ops sees it. Links to it on pages they see lead to no page. Its earlier versions stay with Dev."
Where the same people are in both, it says so.
Who only reads the space it enters counts among who will see it there.
A folder's move asks once for all its pages ("2 pages (notes/a …)"), and counts pages only: one sentence for each space its pages leave and the one they enter, each with its own pages and people.
It moves pages alone, so afterwards Changes counts pages ("Move 3 pages", "1 page" for one) and never "and 2 files" for it (What a commit says to whom in `docs/spec/rendering.md`).
An assistant is told the same in the refusal of its first try and passes its `confirm` with the second: the new name, `#` and a digest of the question (`dev/plans#3fa1c2d4e5f6`), so a yes to one name is none to another, nor to a question that changed meanwhile (a member list, a page put into the folder).

### What the space it left keeps

The move is in its Changes ("Moved “plans” out of this space", in Zonewiki's words, to whoever doesn't see where it went) and the page in its **Deleted Pages**, from where anyone who writes there restores the version the space last had.
A restore puts that version back at its old name, as a page of its own: the page that moved stays where it went, and the two go on apart.
Where it went is named only to those who see that space: the line in Changes is Zonewiki's words, not the mover's, for anyone who doesn't see both spaces.
It says "Moved … out of this space" (and "Moved in from another space" on the other side) only where git pairs the two names as a rename in the commit, which Zonewiki's own moves are; otherwise it reads as a delete and a create (What a commit says to whom in `docs/spec/rendering.md`).

**A page's history doesn't cross spaces**, when a page or folder moves.
Its versions up to the move stay in the history of the space it left, under its old name, for that space's members;
in the space it entered its history starts with the move, so nobody there reads what was written or removed before.
The question says so ("its earlier versions stay with Dev").

Changes offers no **Undo** of a move, and one asked for is refused: it is moved back, which asks again (What can be undone in `docs/spec/rendering.md`).

### A move that stopped or was cut off

A move takes the original away only once the new copy is committed.
Where that can't be done, or Zonewiki is killed or loses power meanwhile, the original stays, so what moves can be in both spaces, and is always in one of them, whole.
The same holds for a page, a folder, a note, a task, a list, and the tasks of a deleted list that go to another space.

| What happened | What you see | What is there |
|---|---|---|
| Refused before anything was written | the reason; "Nothing was moved" | the original |
| Stopped after the new copy was written | the answer "Moved only in part: …", with why and what to do (below) | both; where the commit was refused, the new copy without a version |
| Cut off (a kill, a power cut) before the new copy's commit | no answer: the connection fails | the original; of the new copy, some files, all or none, without a version |
| Cut off after it | the same | the new copy, and the original or some of its files |

**Both copies are then ordinary pages and tasks**, read and changed each by its own space's people.
So the people of the old space still read the original, also those the move was to leave out, and the people of the new one the copy.
Watches, followers of a list, pins and links elsewhere stay with the original.

**What to do**: look in both spaces, and delete the copy you don't want.

- **Moved to show it to fewer people?** They can read the original until it is deleted.
- **Keep the copy that has a version.** One listed in Uncommitted Changes is committed first (**Commit All**, or for a page saving it again); only then is the other deleted, or the text may be lost.
- **A page or folder** is deleted as any other. Moving it again is refused, as a page is there already.
- **A task** shows twice to who sees both spaces, each with its space (Two tasks of one id in `docs/spec/tasks.md`). Close the one you don't want, then **Delete for good…** (Deleting a task for good, there).
- **A list** is in both spaces with its tasks. Delete the old one with its tasks going to a list of its own space, as the new list has a task of each id already; then delete those tasks for good, each by who may.
- **On the host** a list's copy can be taken away whole: its folder in `_tasks/lists/`, and its entry alone out of `lists.json`, which holds the space's other lists.

**A start takes neither copy away.**
Of a move cut off it says so in the log, and the Admin page and the mover's Tasks page do as long as both are there (A move cut off by a crash, below).
It commits the task files and lists found uncommitted, as any left so (`CommitLeftTaskFiles`); a page or an upload waits in Uncommitted Changes until someone saves or commits it, but for what a start after a reboot commits (A history a power cut broke in `docs/spec/deployment.md`).
Nothing holds the two spaces: they can be closed, reopened and exported (`TestMoveKilledThenItsNewSpaceClosedCanBeSettled`).

#### What the answer to a stopped move says

It says what is in both places, why, and what to do, the same at every door (`InBoth` in `go/internal/taskfiles/inboth.go`).
It is a refusal (409; an assistant's tool error), never "saved":

| Why it stopped | What follows what is in both places |
| --- | --- |
| the new copy couldn't be committed | of a page, a folder or a note: "First save it again or commit it; only then delete the old one, or the text may be lost."; of tasks: "First commit it (Commit All in Uncommitted Changes) or change each task moved once more; only then …"; of a list moved: "First commit it (Commit All in Uncommitted Changes) or rename the new list; only then …" |
| the new copy was changed meanwhile, or can't be read | "Compare the two, then delete the one you don't want." |
| the old copy was changed meanwhile | the same |
| a write failed | "Compare the two, and delete the old one only once the new one is whole and committed." |

A page saved again as it is is committed, a task isn't: a save that changes nothing writes nothing.
A changed task commits its file (`tasks.json`, or `closed.json` for a closed one), a list renamed its entry in `lists.json` and all its tasks, and Commit All, which whoever writes in the new space has, each of them.

- **Names**: a page's, a folder's and a note's answer names both places, each only to who sees it when it is said, else "its old place" or "its new place" (`nameSeen`, `TestLinksDoorsStoppedMoveKeepsAHiddenName`), in sharing mode too; a task's and a list's names none.
- **The browser's doors answer it themselves** (`saidItself` in `go/internal/web/inbothweb.go`), never by an address, which would say it again later, to anyone (`TestLinksDoorsStoppedMoveSaysBothPlaces`, `TestAListLeftInBothPlacesIsAnsweredItself`, `TestMoveToolsStoppedSayBothPlaces`).
- **A list's delete** that stopped says whether the list is still there (Deleting a list in `docs/spec/tasks.md`).
- **A batch** that changed tasks of several spaces and moved none has nothing in two places either: "Saved only in part: the tasks of one space are changed, those of another may not be, as a write failed. Make the change again.", whatever stopped it (`stoppedAnswer` in `go/internal/taskfiles`, `TestMadeInPartWithNoTaskMovedSaysMakeItAgain`); one that also moved a task answers as a move.
- **A tag's rename** in several spaces puts nothing in two places: stopped, some spaces keep the old tag, and it is made again (Renaming a tag in `docs/spec/tasks.md`).

### How a move between two spaces is made

Each space is a repository of its own, so a move is two commits (`LandSequence` in `go/internal/store/sequence.go`):

| Commit | Says | Holds |
|---|---|---|
| 1, in the space it enters | "Move the page `<new>` in from another space", a folder's "Move the folder `<new>`/ in from another space" | the new copy, its uploads copied along, the links beside it re-pointed |
| 2, in the space it left | "Move the page `<old>` to another space" | the original taken away |

Both are marked with one `Zone-Move` trailer that pairs the names; each names only its own repository's names, so neither tells where the page went, and neither carries the mover's summary or source (A change across several repositories in `docs/spec/rendering.md`).
A tag's rename, which rewrites files in several spaces, lands the same way, a commit in each. In the SQLite store all spaces are in one, and such a change is one transaction, whole or not made.

**Refused before anything is written** is such a change where a file it rests on was changed since it was read, where the wiki has no room, where a space keeps no history, where git ignores a file it would put, or can't say, as a commit would leave that file out (`ignoredRefused`), or was told not to look at one it would write in the space it goes to (also a page there whose links to the moved one it re-points, or a task file) or take away (`markedRefused`; Version history in `docs/spec/rendering.md`), and where Zonewiki can't write in a folder it would put a file in or take one from (`foldersRefused`, `TestSequenceFolderNotWritableRefusedNothingWritten`): found out only as it lands, what moves would stay in the space it left too, for all who read there.
That last one says "This change reaches two spaces kept apart, and Zonewiki can't write in a folder of one of them: nothing was written."; the log names the file, the answer no folder, and the browser's doors answer it themselves (409).
A page of a third place whose links would be re-pointed stops nothing, so its folder isn't asked; one in the space entered is asked, as the original goes only once all of that space's part is in place; a folder locked after the check stops the move between its commits (What the answer to a stopped move says).
The refusal for a file git ignores or was told not to look at names one such file where who asks sees it, else says that there is one they can't see (`IgnoredSaid` in `go/internal/access`, `TestIgnoredSaidNamesOnlyAFileSeen`); the browser's doors answer it themselves, a tag's rename's too (409), as the dialog couldn't tell it from the names typed.
One refused because a file it writes changed meanwhile goes back to its dialog (rename, Move folder…, Move to wiki), which says so ("Nothing was moved: a page or a file the move writes was changed meanwhile. Move it again."): the door sends a code from a fixed list (`refused=changed`), never words, and the dialog ignores any other.

**The next commit is made only where every one before it is made and every file they put is still as they put it** (`landParts`); else the change stops there for good (`TestSequenceStopKeepsTheOldCopies`, `TestAMoveWhoseCopyIsNotCommittedKeepsTheOriginal`).
What is no such commit:

- a commit git refused, and one that left out a file git ignores since;
- files that may not be on the disk for good, as their sync failed or one can't be looked at (`storage.ErrUnsure`);
- files put back by another git, or changed by hand, before their commit (`storage.ErrPutBack`);
- a write that failed and could be taken back only in part (`storage.ErrTakeBack`, How a page write is made in `docs/spec/rendering.md`). Where that is the first commit's, a page's, a folder's and a note's answer is that of a new copy that couldn't be committed, and a task's or a list's "Saved in part" (`landingSaid`).

The last commit alone may fail with its files in place: nothing rests on it, and the answer is "saved, but not committed".
Killed at any step, all the move takes is whole at the old place, at the new one or at both, also after a `git reset` of the new space to before the move while the original is still there, and no start changes that (`TestMoveKilledAtAnyStepLosesNothing`).
A person's own git that removes the new copy in the moment between the last look and the removal of the original isn't seen; both histories then have the text.

**A space's own repository**:

- Its `.gitignore` is the repository's, not the space's: it doesn't count when asking whether the space holds anything, and its end leaves it (`place.StoreKeeps`).
- What the `.gitignore` names and git doesn't track is in no version: a page there is shown and changed as any other, but its overwritten or deleted text is gone, which the page and its History say (Version history in `docs/spec/rendering.md`).
- A space's name in its own repository's commits is spelled as that repository's (a private space's `~/alice/journal`), so it never reads as another's.

#### A note filed into another space

**Move to wiki** moves the note as a page: the space it enters says "Move the page … in from another space", the note's own repository "Move the page … to another space", the note's name in its own repository's commit alone, and Changes says no "Promote" for it; filed within its own repository it is one commit, "Promote … to …".

**Append to page** (`file_note` with a page), to a page of another space, is the note's move there: asked first in the move's words (who will see it, who no longer will, the files it copies), refused as a move is where the uploads it shows can't be copied or either repository keeps no history, the uploads it shows copied into the space's as Move to wiki copies them; within one place it asks only of a share link that shows the page (Who may move a page to another space in `docs/spec/users.md`).
The page's repository says "Append a note to …" (the page, never the note), then the note's "Append the note … to a page of another space" (the note, never the page); within one repository it is one commit, "Append … to …".
Stopped or cut off between the two, the section is on the page and the note still there. Appending it again isn't refused and would add the section twice: delete the note instead.

### A move cut off by a crash

Whoever moves something is told when the move stops, but nobody is when the server is killed or loses its power halfway: who could read the page at its old place still can, and the mover believes it moved.
So the **Admin** page says it above both its tabs, a row a move: when it was, by whom, how many pages and tasks are in both places, in which spaces, and what to do.
A private space the admin isn't the user of, open or closed, and a personal one, is "a private space" there ("in both ops and a private space", "in two private spaces"), as an admin is told of none (Where private spaces appear, above); a made space they aren't in has its name, as on **Spaces** (`AdminAt`, `TestHalfMovesSeenNamesNoPrivateSpace`). The mover is named all the same, as only they can say what is to stay.
The copies the admin sees are named, a task's by its id and space with a link, never its title, 20 pages and tasks at most and how many more there are; in sharing mode pages not for sharing are only counted.
**What to do depends on what they see**: of what they see both copies of, compare the two, commit or save the one to keep, only then delete the other; of how many they don't, and that they ask the mover before they delete anything of it (someone who sees both, where the mover is the reader or no user any more), as the copy they see may be the only whole one or the one to keep (`TestHalfMovesSeenNamesOnlyWhatTheAdminSees`, `TestAdminNoticeOfAMoveCutOff`).
The server's log names each such move in one line at every start: its id, time, mover, kind, spaces and counts, no page or task by name, and every private space as "a private space", as the log is written for no one in particular.

**Whoever made the move is told on their Tasks page** (`HalfMovesOf`, `own_half_moves` in `tasks_page.html`), above the list in every view, a row a move of their own: when they began it, both copies of each page and task as links, 20 at most and how many more, and to compare the two, save the one they keep again (a task changed, as one saved as it is isn't committed) and only then delete the other, or ask an owner of its space to, as a task someone else made isn't theirs to delete.
Only what they see both copies of now is told, by the question the page or the task itself asks; of the rest not even a number, and a row left with nothing isn't shown (`TestHalfMovesOfTellsTheMoverAlone`).
Of what can't be told it has the number, with the advice to delete nothing of it yet, where they see both its places, and of a task only where a task file they see can't be read: one of another space says nothing here.
In sharing mode pages not for sharing are only counted. Nobody else has the row, an admin neither, and no assistant; a note that can't be read names no mover, so the Admin page alone tells of it, as of notes that can't be listed, which leave the Tasks page without the row and a line in the log (`TestTasksPageOfAMoveCutOff`).
Where no note is there the page looks at their folder and nothing else; task files are read for it only where a note of the reader's names a task.

It ends by itself once one of the two copies is gone, by whoever and however; there is no button.
Where both are to stay, or a new page was made at the old name since, the row stays until `.zone/moves/open/<id>.json`, which it names, is removed on the host.
It doesn't notice a new copy that was moved on or renamed before the old one was deleted.

How it works: `LandSequence` writes a note of the move, `.zone/moves/open/<id>.json`, once nothing refuses it any more and before its first part, synced, and removes it when it returns, whether the move was made, refused or stopped and told (`go/internal/store/openmoves.go`, `TestAMovesNoteIsThereWhileItRuns`).
Where the note can't be written the move is refused, nothing written (`TestAMoveWithoutItsNoteIsRefused`).
The note holds the move's id, time, mover and kind, the old and new names of the pages that go to another space, and the ids of the tasks that do with their spaces.
A change that takes nothing to another space has none (a tag's rename, tasks of several spaces edited together), nor has an empty list's move, as only its name is in both, nor a note appended to a page of another space.

Whether a move is half done is never written down but looked up each time (`HalfMoves` in `go/internal/content/halfmoves.go`, `TestHalfMovesNamesThePagesInBothPlaces`, `TestHalfMovesNamesTheTasksInBothPlaces`):

| What is found | What is said |
| --- | --- |
| The page at both names; a record of the task in both spaces, open, closed or archived; committed or not | in both places |
| One of the two gone | nothing |
| One of the spaces closed, a made or a private one | nothing, until it is reopened |
| A page or a task file that can't be read, or of a task a space whose file can't be, the other copy not known to be gone | that it can't be told |
| A page at both names, the file of one of the spaces not readable | in both places, as both files are there |
| A note that can't be read, names a page in no space or something as moved within one space, or `.zone/moves/open` that can't be listed | that it can't be told |

It only looks: nothing is finished, taken back, hidden or deleted by a note. Only the deletion of a space for good reads it too, and one that can't be read keeps that deletion open until it is removed, as it may name the space's pages. The note of a move that is over stays, a few hundred bytes, until a space it names is deleted for good (What other places keep of a deleted space, below).
The temp file of a note or a pairing whose write a kill cut off, which holds pages' names too, is taken away by the next start (`DropMoveTemps`, `TestDropMoveTempsTakesOnlyTemps`).
An exported wiki has both copies but not the note, as an export leaves it out. A move that Zonewiki 0.10 left half done has none.

### A space's operation left open

A deletion for good (below) is noted before it begins as an intent in `.zone/sequences/<id>/intent.json` (kind `space`), and removed at its end.
The next start finishes one an earlier run left open, before any task file is committed (`FinishSpaceMove` in `go/internal/spaces/spacemove.go`, `TestAStartFinishesAnOpenDeletion`): whoever asked for it, also when they are no user any more, and also when the removed user whose space it is was added again meanwhile (`TestARemovedUsersSpacesAreDeletedOnEveryStore`).
It opens the pages' store first, as SQLite deletes a space's rows through it; while that can't be opened every deletion is kept (`TestAStartOpensThePagesStoreForADeletionOnEveryStore`).
One it can't finish is kept, its places held, and the log says at every start which space waits, at which stage, why, and what that holds back; the start goes on (`TestAStartThatCantFinishADeletionKeepsItOnEveryStore`).
While an intent is open, its places are taken for everyone (`keyHeld`, `TestAnOpenIntentHoldsItsSpace`): no space is made there by **New space**, **Only me**, `zonewiki space add` or `zonewiki space adopt`, and **Close…** and **Reopen…** of a space it names are refused (`unfinishedRefused`). A name on `.zone/repos` that has no space's file, one an adopt was cut off with, is taken in the same way (`TestAdoptCutOffKeyIsHeld`), and so is every name while the list can't be read.
A write in such a space, its repository made or not, is refused, nothing written: "A space this change writes in is being deleted for good: nothing was written." (`pagefiles.SpaceErasing`, `TestSpaceIntentHoldsItsKey`).
While an intent can't be read, no user and no group is made (`moveIntentsRead`, `TestAnUnreadIntentLetsNoUserCome`), and **Only me**, **Close…** and **Reopen…** are refused, the server's log naming the intent (`TestAnUnreadIntentIsSaidWithoutItsPath`); a user can still be removed.
Every write in the wiki is refused then too, nothing written, as which spaces the intent holds back can't be told (`openSpaceIntents`): "Nothing was written: the record of an unfinished change can't be read, so Zonewiki can't tell what it holds back. An admin must look at it (the Admin page and the log say more); trying again won't help until then.", a conflict at every door, a tool's answer to an assistant (`pagefiles.SequenceUnread`, `TestSequenceUnreadIsSaidInPlainWords`, `TestDoorsSayAWriteHeldBack`).
A dialog that goes back with its refusal (Rename…, Move folder…, a list's or a tag's, Undo on Changes) carries the refusal as its code (`refused=erasing`, `refused=unread`, and `refused=away` for a space whose store isn't made yet or is closed; Append to page's also `refused=pageunread`, where the page couldn't be read: `landingRefusals` in `go/internal/web/pagemenuweb.go`, `TestDialogsSayAWriteHeldBack`), in the same words, which name no space.
A list's dialog carries one of its own the same way: `listschanged` (Delete…, in `docs/spec/tasks.md`; `TestDeleteListDialogSaysWhatItsLandingAnswered`).
The start goes on and keeps the intent, logged and on the admin page, until an admin mends or removes it; beside one that can't be read it finishes no other (`TestAnOpenIntentUnreadIsSaidAtTheStartAndKept`).
One of a direction this version doesn't know is a move of a space an older version began, and one of an older format, a deletion's too, is an older version's: this version can't finish either, which its log line says (`intentKnown`, `TestAnOlderVersionsOpenIntentIsKeptAndHolds`).
Removing its folder by hand lets writes through again, and can leave a move that stopped halfway half done (the space's folder at its new name, its line, lists or members still at the old): look at both places first.
For a deletion it ends the deletion where it stopped, and on git deletes the space's files kept in the intent's folder `space` with it.
An intent counts as one that can't be read when its `intent.json` is damaged, is of another kind than `space` (one of 0.10's that couldn't be set aside too), or is a space's of a direction other than `erase`, of a format other than 2 or with an archive named in it (`TestSpaceIntentUnreadRefuses`, `TestAnOlderVersionsOpenIntentIsKeptAndHolds`).

### A space's folder deleted for good

The store's part of deleting a space for good (`go/internal/store/spaceerase.go`), which the operation (A space deleted for good, below) calls; in the SQLite store there is no folder, and its rows go instead (below).
Its intent is a space's (`.zone/sequences/<id>/intent.json`, kind `space`) of the direction `erase`: the space's key and its owner. The fields `lists` and `archives`, which 0.10.0 writes, are read and never written, as an intent with a field that isn't known isn't read; `lists` says nothing, and an intent that names an archive there isn't read, as nothing deletes archives (`TestSpaceIntentUnreadRefuses`, `TestSpaceEraseNotWholeRefused`).
It is written only where the space's folder is there, on the list `.zone/repos`, or, for a space never written in, where there is neither folder nor line, and the list has the main space's (one lost says nothing: `TestALostListOfRepositoriesDeletesNoSpaceWithoutAFolder`; nor does it once the deletion is open, which then waits: `TestALostListOfRepositoriesFinishesNoDeletion`).
A space on the list whose folder isn't there is taken to borrow nothing from the one deleted; an empty `objects/info/alternates` borrows nothing.
Refused, nothing written, is also a link at the space's place or above it, a `.git` that is a link or a file (the history it leads to would stay; the refusal names where it is), a `.git` that borrows from another repository, as a clone of it is refused, a space in whose folder another one on the list has its history or borrows objects (its `.git` a link or a file leading there, a link in its objects, or its alternates or theirs; that one would lose its history; one whose `.git` leads nowhere just then, as on a disk not mounted, could, and refuses it too), a repository with `extensions.preciousObjects` (its owner forbids git to remove objects, as a repository outside the wiki may borrow them, which Zonewiki can't know; the log says to take the setting out first; set once the intent is written, it makes the deletion wait, open, until the setting is out and Zonewiki started again), another disk or folder mounted at the space's folder or anywhere below it (its files would be deleted too: unmount it first; asked again before the rename and before the bytes go), and anything that can't be told, such as a folder that can't be read.
Refused by its name is also a mount above the space's folder (`~/`, or a user's folder, on a disk of its own) or above `.zone/sequences`, as the folder can't be renamed from one to the other (`mountAbove`, `TestSpaceEraseNamesAMountAbove`): such a space can't be deleted for good until the wiki lies on one mount.
Off Linux a mount is told by its device; where the system can't tell even that (neither Linux nor macOS), a space with a folder in it isn't deleted.
Once it is written the space is certain to go; every step may run again, from whatever stage a stop left:

| Stage | What is done then |
|---|---|
| (start) | the space's folder is renamed with its `.git` into the intent's own (`.zone/sequences/<id>/space`), its line taken off `.zone/repos`, its table in `.zone/last-change/` removed (`EraseSpaceStore`), and its repository forgotten, so a new space of the name starts fresh (`DropSpaceRepo`) |
| `gone` | nothing of it is at its place; what other places keep of it goes (What other places keep of a deleted space, below) |
| `clean` | the folder `space` is deleted, a link in it and never what it leads to (`EraseSpaceBytes`; in the SQLite store what its rows held, below), then the intent |

- **Until the intent is removed** a write in the space, a store made there, and a move or another deletion naming it is refused, nothing written: "A space this change writes in is being deleted for good: nothing was written."
  An older Zonewiki can't read the intent and refuses every write.
- **A rename that fails** (another file system, a folder not writable) with nothing else done takes the intent back: the space is as it was.
- **A folder at the space's place again** (put back from a backup) is never touched: every step refuses, the intent is kept, and the admin page says so until that folder is moved out of the wiki's.
- **A folder put by hand at the place of a space never written in**, isn't taken either: `.zone/repos` doesn't name it.
  That holds without a history too (git not installed or turned off), where it has a cost: a folder that Zonewiki shows as the space but never listed, as it was put there by hand, can't be deleted for good until the list names it.
- **Something that can't be deleted** keeps the intent, for the next run. A folder `space` whose `intent.json` is lost is kept too, said in the log at each start and shown on the admin page, by its id, with what to remove (`LostErasures`, `TestLostErasures`): no start finishes it.

**In a wiki kept whole in the SQLite store** (The SQLite store in `docs/spec/deployment.md`) a space's past is told by its name: a space keeps its place for life, so every version's changes there are its own.
What an earlier space of the name held went with that one's deletion, so a name used again starts with nothing of it (`TestEraseSpaceANameUsedAgainStartsEmpty`).
The first step deletes the space's rows, all or none (`eraseSpaceEntries` in `go/internal/store/spaceeraserows.go`, `EraseSpace` in `go/internal/sqlitestore/erase.go`):

- **The newest version as the deletion begins** is kept in the intent (`head`), so a stop that runs the step again takes nothing a later version put there.
- **Pages, uploads and tasks** of the space go, with every version's changes in them and the texts nothing else holds.
- **Another space's history stays as it was**, but for its pages that crossed: one moved into the deleted space reads as deleted where it was, with its last text, and one moved out of it as new where it went.
  A version that changed both spaces keeps who made it and when, but says "Change files" in place of its message, source and co-writers: those may tell of the deleted space, and who wasn't in it read Zonewiki's words for them until then.
- **A version that held nothing else** is kept without author, email and message, as the database counts its versions, and no list of versions shows it.
- **Refused, nothing written**, is a deletion whose intent doesn't say its newest version, says none where there are some or one not made yet, and one where a later version changed something at the space's place.
  With `ZONE_SYNC=off` a power cut can lose versions the intent already counts; the deletion is then refused until as many are made again. The log names the way out: remove the intent's folder and delete the space again, which past the first stage may leave the bytes of its rows in `wiki.db`.
- **The page lock is held** while the database is written anew, so no page is saved meanwhile: about 25 ms for 6 MB, growing with the file, and up to about 15 s more while a reader holds the log.
- **What the rows held** is cleared out of the database's files at the stage `clean` (`EraseSpaceBytes` in `go/internal/store/spaceerase.go`, `ClearErased` in `go/internal/sqlitestore/erasebytes.go`): the rows are deleted once more first, as a power cut may have lost that since the stage was noted; then the database is written anew from its rows (SQLite's `VACUUM`), and the log (`wiki.db-wal`) written into it and cut to nothing, both synced whatever `ZONE_SYNC` says.
  SQLite's `secure_delete` wouldn't do: it leaves copies of rows on pages they were moved away from.
  A reader or another process that holds the log is waited for; where that doesn't end, or the disk is full, it is an error, the database is as it was and the intent stays, never said to be done.
  It takes room for the whole database twice more: in the log beside it, and in a file without a name, readable to Zonewiki's user alone, in SQLite's folder for temporary files (`SQLITE_TMPDIR`, `TMPDIR`, else `/var/tmp`), gone when it ends or is killed.
  What the disks themselves keep of blocks freed or written over, and copies or backups of the files, aren't reached.

#### What other places keep of a deleted space

At the stage `gone` what the rest of `.zone/` keeps of the space is taken out, in every user's files, not its owner's alone (`DropSpacePlaces` in `go/internal/spaces/spacedrop.go`, under the page lock), by the deletion (below) and by the start that finishes one.
It goes by the space's address alone, as spelled: `dev` takes nothing of `dev2`, `dev-x`, `Dev` or `~/alice/dev` (`TestDropSpacePlacesLeavesNothingOfTheSpace`).

| In `.zone/` | What is done |
|---|---|
| `watch/<user>.json` | the space's pages and folders watched, what was seen of them, the mentions there (those marked read too), the lists of it followed, the asks to join it and its pin in the sidebar go; every other line stays |
| `drafts/<user>/` | texts left in a conflict on its pages are deleted, those of `_` (an asker of no name) too |
| `guide-proposals/<user>/` | changes proposed to its guides are deleted, as each holds a guide's whole text |
| `index/spaces/<name>/`, `index/tasks/` | its search index and its task archives' search docs are deleted |
| `index/embeddings.json` | its pages, and the tasks that are no more, go with the vectors only they used; nothing is embedded for it, with semantic search off too |
| `queries.jsonl`, `queries.1.jsonl` | the lines whose folder or results are in it, or whose query has its address as a word of its own or in a path (`/dev/plan`), and those that don't parse, as half a line a kill left; a line that found only its tasks stays, as it names them by id |
| `moves/<id>.json` | the pairings of moves out of it or into it are deleted: such a move is shown without its other name |
| `moves/open/<id>.json` | the notes of moves cut off that name a page or a task of it are deleted, whole: where tasks of three spaces or more were moved at once, the Admin page no longer says which are in both of the others |
| `sequences-dropped/<id>/` | stays, with the texts of the space it may hold: the record of a change that 0.10 left unfinished. The question before the deletion doesn't say so; whoever runs the server deletes the folder by hand (What is in .zone/ in `docs/spec/deployment.md`) |
| `tasks-checked` | only Zonewiki 0.10.0 made it, with a line for each space, and nothing reads it: the file goes |
| `archive/adopted/` | only Zonewiki 0.9.0's adopt made it: it stays, and an admin removes it by hand |
| `grants` | a limit that names a made space loses the name, as at its Close |

- **With a removed user's home go their own files**, what Zonewiki keeps by their name alone: `drafts/<user>/` whole (drafts of shared pages and of their other private spaces too), `guide-proposals/<user>/`, `watch/<user>.json` (watches, mentions, the kinds of mail) and `seen/<user>.json`, with what is kept of them in memory; the next user of the name starts with none of it (`TestARemovedUsersHomeTakesTheirOwnFilesOnEveryStore`).
  Their other private spaces stay, and deleting one of those takes only what is of that space out of these files, as for any space. A link in the place of one of them goes, never what it leads to.
  **A user of the name again**, added while the deletion waited, keeps them: that is asked under the settings file's lock, held until the files are gone, of the settings in effect and of the file (`TestAUserAddedWhileTheirHomeGoesKeepsTheirFiles`). Where it can't be told (a settings file that isn't there, can't be read or names no user) they stay, and the deletion is kept open (`TestALivingUsersFilesStayWhenTheHomeGoes`).
- **It may run again**, and finds nothing the second time. A place that fails stops no other, and the deletion is kept open for the next run (`TestDropSpacePlacesGoesOnPastAFailureOnEveryStore`).
- **A file that can't be read** is such a failure, and so is a damaged one: it is never taken for one that holds nothing, and never written over. Only what is made anew is deleted where it is damaged: `index/embeddings.json`, a file of `index/tasks/`. The error says which file, and names no page of the space.
- **A semantic sync that runs is ended**, its model's download too, as the drop holds the page lock; what it has embedded stays, and it runs again by itself afterwards (`TestDropEndsASyncBetweenBatches`).
- **What is kept in memory** of its pages, of Deleted Pages and of the pages' last changes is forgotten, the last two for the whole wiki.
- **What stays**: the ids of its tasks in `seen/<user>.json` and among the tasks a user unfollowed, which say nothing by themselves; mail already written to `outbox/`; what someone uploaded to import into it (`imports/<id>/`), gone after an hour or at the next start; a file set aside in `aside/kept-<n>/`, which may be the only copy of another space's; the names of its lists among the lists a user pinned, in that user's own home (`_tasks/lists.json` and its history), shown to nobody; a removed user's line in `digest.json`, two times and no more; their name in `unsaved-files.json` with the ids of tasks they never saved, for 30 days (the files went with their home); `spaces.log`, the admins' record of who had access; its line in `redirects`, which nothing reads any more; and `archive/before-format-4/`.

### A space deleted for good

A closed space is erased, with its whole history, with **Delete for good…** on its row under **Closed** on **Spaces**:
the question says what goes and what stays, and asks for the space's name to be typed; **Delete for good** then does it, and the page says so.
No command and no assistant's tool deletes a space: it needs the running server's locks, and a person's yes.

"Delete The garden for good? Its pages, files, tasks and their whole history are erased. This can't be undone, not even by an admin. What stays: backups of the server, exports and clones made before; mentions of it in other spaces; pages and tasks moved out of it. Pages and tasks elsewhere that show a file kept in it lose that file. Pages and tasks moved into it from another space keep their older versions in that space's history, and the files those pages show stay there too."
The last sentence holds on both stores, as a move between spaces takes the text and not its past, and leaves the files a page shows where they were (What a move takes along, below; `TestWhatWasMovedInKeepsItsPastWhereItCameFromOnEveryStore`); it names no space.
The question adds, where it is so (`deleteAsk`, `TestTheQuestionBeforeADeletionOnEveryStore`):

| Case | The question also says |
|---|---|
| a made space | "Its name stays taken. The name and the log of who was in it stay on the server, where only admins can look." |
| the wiki is kept in the SQLite store | "A change made at once in it and in another space stays in the other's history, but says only "Change files" from then on." |
| `.zone/archive/before-format-4` is there | "The copy of the wiki from before its change of format may still hold its older history; whoever runs the server can delete that copy." |
| its user is removed | "Until you delete it, a user added again under the name alice gets it back." |
| always, last | "Type garden to delete it.", for a home its user's name |

Where whether that copy is there can't be told, nothing is asked or deleted: "The shed isn't deleted, and nothing changed. The server log says why: ask whoever runs this wiki to look at it.", as for a newest version that can't be told (`TestADeletionThatCantLookForTheOldCopyIsRefused`).

The operation is `DeleteSpaceOp` in `go/internal/spaces/spaceerase.go`; its door is `spaceDeleteRoute` in `go/internal/web/spacesweb.go`.
It is of a closed space, or of a removed user's:

| Space | Who deletes it |
|---|---|
| a closed made space | its owner as its list stands, an admin |
| a closed private space | its user, an admin |
| a private space of a user the settings no longer have, closed or not, and their home (`~/<user>/home`) | an admin |

To anyone else, and of an open space, the main space or a user's home, it answers as for a space that isn't there (`TestWhoDeletesASpace`); who may is asked again once the locks are had, as for **Reopen…** (`TestARightLostWhileWaitingEndsNothing`).
An admin is told another's private space, in the question, the answer, a refusal and the log, by its name and its user alone.
A removed user's are rows under Closed to an admin alone, "home of alice (removed)" and "journal, private space of alice (removed)", from a type with these two fields (`RemovedPrivate`, `PrivateClosed`, `TestARemovedUsersRowsAreAnAdminsOnEveryStore`, `TestAnAdminsRowHoldsNameAndOwnerAlone`); a space whose file can't be read is not among them.
A home is listed by its folder in `~` and by `.zone/repos`, or by its title's file (The personal space's file, below), one that can't be read too, where that is all that is left of it; where those folders can't be listed, the log says so and only a home with a title's file shows; where `.zone/repos` can't be read, the log says so and no home shows; asked to delete one that doesn't show, it answers as for none and the log says why (`TestARemovedUsersHomeThatCantBeToldIsLoggedOnEveryStore`). In the SQLite store a home that holds no page or file any more and has no title's file has no row, though its history is still there.

- **It asks first**, what goes and what stays, and for the space's name to be typed (a home's user's name); another word deletes nothing, and the question stays beside the refusal.
- **Refused, nothing changed**: a change across spaces that touches it still running, its file or the folder of the spaces' files that can't be read, a made space whose lists can't be read, a removed user who is in the settings file again or where that can't be told (a settings file that isn't there, can't be read or names no user, `TestAHomeStaysWhereTheSettingsNameNobody`), and whatever the store refuses (above). The answer says that nothing changed, the log why (`TestADeletionRefusedChangesNothing`).
  A home's title's file holds its deletion up only where it can't be removed: a folder at its name, a link or a file in place of the folder `~<user>`, or what can't be told. One that isn't there, can't be read or is a link doesn't (`TestAHomesTitleFileHoldsItsDeletionUpOnlyWhereItCantGo`).
- **While its history is packed** (git's packing in the background, which can take minutes) it waits 5 seconds at most, as every page write waits meanwhile, then refuses: "The shed isn't deleted, and nothing changed: its history is being packed. Try again later." (`TestADeletionWaitsShortlyForAPackOnEveryStore`). A start that finishes a deletion waits as long as a pack may run.
- **Where it can't be taken back for certain** (the disk fails while the intent is written or removed) nothing changed, but the next start may still delete the space: the answer says so, and the log which folder of `.zone/sequences` to remove before that start to keep it (`TestADeletionWhoseIntentMayStayIsToldSo`, `TestADeletionTakenBackIsToldSo`).
- **A yes holds for the space as it was asked about**: its member list, the people it takes in and its newest version are the question's facts, so once it was reopened to others or written in it asks again (`TestAYesIsNoneOnceTheSpaceChangedOnEveryStore`): the page says that something has changed and shows the question as it is now. Where the newest version can't be told it is refused, nothing changed.
- **Who deletes it is asked of its file too**, as for reopening: an owner whom a change of its list, written and not in effect yet, takes off or lowers gets the 404 of a space that isn't there (`TestWhoDeletesASpaceIsAskedOfItsFile`).
- **From the intent on nobody sees the space**, a removed user added again under the name neither, whatever its file says and however long the deletion waits (`TestASpaceCertainToGoIsReadByNobodyOnEveryStore`): a private space and a home read as no one's, a made space as a closed one, at every door, as the settings' member lists say so (`MembersIn` in `go/internal/people/membership.go`, `TestAPlaceGoingIsSeenByNobody`). The settings carry which places are going, read from the open intents at the start, at each look at the spaces' files, and at once when an intent is written or removed (`goingSpaces`, `TestTheSettingsCarryThePlacesGoing`). A user whose home is going keeps their other private spaces (`TestAHomeGoingIsOpenToNoOneItsSpacesStay`); until it is finished they have no notes and no private tasks, and what they write there is refused, nothing written, saying that their personal space is being deleted for good and their other private spaces aren't part of it, to them alone (`PrivateRefused`, `TestDoorsSayAHomeIsBeingDeleted`; an assistant's path in the home alone, `TestARefusedPathInAHomeGoingSaysSo`).
- **Beside an intent that can't be read** no space is hidden for it, as which one it is of isn't known: a user written into `.zone/config` by hand then sees a space of theirs whose deletion it may be, and the log names the intent (saving the settings refuses a new user then, above). At a start where `.zone/sequences` can't be listed at all it is so for every open deletion: no place is known as being deleted until the folder can be listed, the log says so, and every write is refused.
- **From the intent on it can't be undone.** The steps, each of which may run again:

| Step | Locks |
|---|---|
| the intent written; from then on nobody sees the space (`SwapGoingNow`) | the page lock, the task files', the settings file's, the commits' and the repository's pack |
| the folder with its repository taken, or its rows deleted (`EraseSpaceStore`, `DropSpaceRepo`) | the same |
| a made space's file made its tombstone (`WriteTombstone`), and one line in `.zone/spaces.log` (`deleted`); a private one's removed, a home's too, with its lock file; where the folder of the spaces' files is away the deletion waits (`TestAHomesDeletionWaitsWhileItsTitleCantBeTold`) | the same |
| the spaces' files put in effect at once, and the stores read again (`SwapSpacesNow`); the stage `gone` | the same |
| what other places keep of the space dropped (`DropSpacePlaces`, above): it takes locks of its own, and as the space's file is in effect as it is left, no editor or search leaves anything new of it there | the page lock; for a removed user's own files the settings file's too |
| the stage `clean`, the bytes, the intent removed | the page lock |

- **A stop anywhere** leaves the space whole and closed, or gone, never half, and **Reopen…** and **Delete for good…** refused from the intent on with what the first answer said, "The shed is being deleted for good, which can't be undone, but a step failed: the server log says which. Zonewiki goes on with it at its next start.", to who is told of the space (`TestADeletionThatWaitsIsToldAgainOnEveryStore`); the next start runs every step again from the first, whatever the stage, as SQLite may lose its transaction in a power cut and keep the stage (`TestADeletionStoppedAnywhereIsFinishedAtTheStartOnEveryStore`; Zonewiki killed at every step, on each store: `TestADeletionKilledIsFinishedAtTheStartGit`, `…SQLite`).
- **Its share links** ended as it was closed. A deletion reads every space's file again, so share links elsewhere whose makers lost their right by it end too, once its locks are let go (`TestADeletionEndsTheShareLinksOnEveryStore`).
- **At no step is a made space's name free**: until the stage `gone` the intent keeps it taken, from then on the tombstone. A tombstone that can't be written stops before that stage.
- **A failure after the space is gone** is told as that: the space is deleted, and the next start goes on with the rest. A place that still keeps something of it leaves the deletion at the stage `gone`, and stops no other deletion (`TestADeletionWhoseOtherPlacesFailGoesOnOnEveryStore`).
- **Afterwards nothing of its texts is left** below the wiki's folder but what is named as staying (`TestADeletedSpaceLeavesNothingGit`, `…SQLite`), and a new private space of its name shows its reader nothing of it in Deleted Pages, the pages' last changes, Changes and search, on the running server and after a start (`TestTheNextSpaceOfAKeyShowsNothingOfTheOldGit`, `…SQLite`).
- **Close…, Reopen… and a deletion at once** run one after the other, each under the page lock, and one of them wins (`TestReopenAgainstDelete`): Close and Reopen take the task files' lock under the settings file's, a deletion the other way round.
- **What stays**, besides what the question says: in the SQLite store, texts of other spaces' versions, and the message "Change files" on versions that changed both; a copy of the wiki from before its change of format (`.zone/archive/before-format-4`), which nothing here touches. With no history (git not installed or turned off) a folder that isn't on `.zone/repos` can't be deleted for good until it is.
- **The name:** a made space's stays taken; a private one is free again for its user (`TestDeleteSpaceForGoodOnEveryStore`).

### What a move does to links

A share link to the page or folder follows a rename within its space and ends with a move out of it (When a share link ends in `docs/spec/security.md`).

A move or rename re-points the links to the page on every page and in every task whose readers all see where the page is now, and on no others.
A rename inside the main space is followed in every personal space and in each space whose members all see the main space; a move into a space, in that space and in its members' personal spaces.
On pages of the space it left, and wherever a reader doesn't see its new place, a link to it keeps the old name and reads as a link to a page that isn't there, for everyone alike; restored, the page answers them again.
So no page's text names a space its readers may not see.
**A moved page's own wikilinks into the space it left** (`[[plan]]`, `[[plan|the plan]]`, `![[x]]`) become `[[/dev/plan|plan]]` where every reader of its new place sees the target's space (`seenFrom` in `go/internal/pages/repointlinks.go`: the same space, or one whose members they all are, `WithinIn`; the main space judged as any); elsewhere each becomes its words as plain text (`plan`, `the plan`; an embed its words too, without the `!`), escaped so it shows as the link's words did and makes no link with the text around it (`plainLabel`).
A target space that can't be told (its file unreadable, ended, a removed user's) counts as not seen: plain text, never its name.
The move asks first wherever it writes a link as plain text, its question listing them (What the question says in `docs/spec/users.md`), also where the page stays with the same people; its yes is bound to those links, so one typed between the question and the yes asks again, nothing written.
A note appended to a page of another space writes its links the same way, asked first the same way (Append to page, `file_note`).
**A moved page's own relative links into the space it left** (inline, in angle brackets, a reference definition's or a raw-HTML link's) become `/page/<old>` where every reader of its new place sees that space; elsewhere they lead to no page, and one that as written would open a page of its new space (`../plan.md` moved from `dev/notes/p` to `ops/notes/p`, where `ops/plan` is) gets a `../` more until it climbs above that space's top (`../../plan.md`; `refusedAt`, `TestRebasedHrefSameDepthIntoPartlyUnseenSpaceKeptRefused`).
**A moved page's plain list names** (`[[tasks: list=todo]]`, the list of the space it leaves) **become that list's address** (`dev/todo`) only where every reader of its new place sees the space it left; elsewhere they stay plain (A group's uploads in `docs/spec/users.md`).
An assistant's connection given less to see re-points only where it sees, a guide's links only for who may write the guide, and nothing is written where no one reads.

**The mover's commits hold only the move and the links beside the page**: the page where it was and where it went, and the re-pointed links in the place it is in now that the mover writes.
The links anywhere else, the mover's own personal space included, are committed right after as Zonewiki's (`Re-point links to <new>`; `Re-point the links to a moved page` in a space kept in another repository than `<new>`'s, which names nothing there), one commit per space, shown only to who sees that space.
So no commit holds files of a space only some of its readers see because of a link: what an undo or Changes tells anyone never depends on whether a page they don't see linked to the page (Who commits the links in `editor.md`).
What others left unsaved on a page whose links follow is committed first, in their own names; an unsaved text the move doesn't write stays as it lay.
Only the spaces the links follow into are read (`PartPages`): one of them that can't be read, its pages, its tasks or what is uncommitted there, keeps its links to the old name, and who sees it is told that links were left, or refused where its unsaved text can't be told; everyone else's move is done with nothing said (the log has it), and the rename of a space keeps its last step open until those links are mended.

**A watch follows the page only for who sees where it went**: a watcher who doesn't see its new place loses the watch, what they had seen of the page and their unread mentions on it, as under the old name it would lead nowhere and under the new it would name a space they aren't in (A watch follows its page in `navigation.md`).

### What a move takes along

**A page that moves to another space takes copies of the uploads it shows along**: each upload of the space it leaves that it links is copied to the uploads of the space it enters, and the page points at the copy.
The files themselves stay in the space it left, for the other pages that show them.
A file goes only where the page goes: into a group's `_assets/` with a page moved to the group, into a private space's with one taken there, never into the main space's for either.
A page of a private space takes along the uploads it shows of any private space of yours, the personal space among them: one of your `journal` that shows a file of the personal space takes that file too (`uploadLinks` in `go/internal/pages/moveuploads.go`).
An upload of the space the page enters stays as the page links it.
A link to an upload of any other space stays as it is, and nothing of that space is copied, nor of a space of yours that is closed or being deleted.
A name taken by a different file there gets `-2`, `-3` …; a file there already with the same bytes is the copy.
The copy is a new file of the space it entered: its history starts with the move, and the file it was copied from keeps its past in the space it left.

**A move between two private spaces of yours copies them too** (`takesUploads`), though it asks nothing: once the space a page left is deleted for good, the page still shows its files.

A folder's move moves its pages alone: the uploads they show are copied so, each once for the whole move, and any other file in the folder stays where it was.
A folder that holds a guide or a page the mover may not move doesn't move in part: the move is refused, naming what stops it.
An assistant takes a space's guide along only within that space, to a folder where nothing is yet (No assistant writes a shared guide, in `docs/spec/users.md`).

#### Which links to uploads count

A link counts in every form the wiki serves as a link to an upload (`uploadRefs`), outside code:

| | Forms |
|-|-------|
| The address | `/spaces/~<you>/_assets/<file>`, a private space's `/spaces/~<you>/<name>/_assets/<file>`, `/spaces/<group>/_assets/<file>`, the main space's `/_assets/<file>`, `/uploads/<space>/<file>`, or relative from the page, `_assets/<file>` (next section) |
| Where it stands | a markdown link's or image's target, bare or in angle brackets, with a title, with spaces in the name, percent-encoded or escaped; a reference's definition; an HTML attribute's value, quoted or not, each address of a `srcset`; an address written out |
| Kept as written around it | a `?query` or `#fragment` after the name; the wiki's own address before it (`base-url`) |

It counts where the text has it, in an HTML comment too, as a link written out does: the file is taken along, as the text names it to the new readers anyway.
A link to another site's `/_assets/` (another host, or a path that only ends in one: after `=`, `#`) is no upload.

An address is read whole, spaces and all, or not at all: a quoted attribute's value to its closing quote, one in angle brackets to its `>`.
A bare `[Deck](/uploads/dev/My Deck.pdf)`, which the page shows no link for, a `<` with a space after it and one never closed name nothing,
so nothing is copied and the text stays as written, never the file `My` its first word names.
A reference definition whose title isn't closed on its line (`[d]: /uploads/dev/Report (1).pdf`) is none either, as on the page.
An address written out in a sentence names the longest file there is (`see /uploads/dev/My Deck.pdf` the file `My Deck.pdf`, `Bob's.pdf` past its quote);
where no longer name is a file's, its first word is the name, up to a space, a quote or a bracket, without the punctuation after it where only that is a file's (`a.png` in `/uploads/dev/a.png, and`).
With the wiki's own address before it (`base-url`) it ends where the page's link does, without the sentence's full stop after it, unless a longer file is there.
A markdown link's or image's address written with escapes or character references (`a\_b.png`, `A&amp;B.png`) names the file the page shows, `a_b.png` or `A&B.png` (`parseLinkedUpload` reads it with the render's own function);
in a relative link they are none, as the page shows no file for one (next section).

#### A moved page's relative links to uploads

**They name the same file after the move** (`_assets/a.png` at a space's top, `../_assets/a.png` one folder down; Relative links to uploads in `docs/spec/rendering.md`).
Each is read with the page's old path and written for its new one, in every form the page view resolves: a link, an image, a reference's definition, and raw HTML's `src`, `href`, `poster` and `srcset` (`TakenText` in `go/internal/pages/moveuploads.go`, `movedUploadHref` in `go/internal/pages/movedhrefs.go`).

| The move | A relative link to a file of the space it leaves becomes |
|----------|--------------------------------------------------------|
| within the space | the link from the new folder (`../../_assets/a.png`); at the same depth it stays as written |
| to another space | the link to the copy from the new folder (`_assets/a-2.png` where a different `a.png` is there) |
| to a file that isn't there, where every reader of the new place sees the space it leaves | the file's address where it stays (`/uploads/~alice/a.png`), never a file of the same name in the new space |
| to a file that isn't there, elsewhere (into no one's place too) | the link as written: the address would name the space it leaves to readers who may not know it |

A link that resolves to no upload of the page's space stays as written: one that climbs above the space, one into another folder's `_assets/`, one written with a backslash escape or a character reference (the page view doesn't resolve those either).
A page's rewritten text lands in the same landing as its rename, a folder's pages each with its own, so a move cut off leaves no page with links written for where it isn't.
A move's re-pointing of links to pages (`RebaseLinks`) leaves links into an `_assets/` folder as they are.

#### A move whose files can't go along

**It is refused before anything is written**, for every door: a rename, Move to space…, Move to wiki, a folder's move (`uploadsRefused`, asked by the move's checks before their question and again by the move's write).
Only a page that has a file to take along is refused so: for something in the way where a copy goes (something that is no folder where the uploads' folder is, something that is no file under the file's name, a link on the way), or for a file that can't be read.
The refusal names it: "“plans” can't take the files it shows along: dev/_assets is in the way there. Nothing was moved".
A file that is there but can't be opened, with none of its name and size where it goes, is found only as the move copies it: nothing is moved then either, but the answer names the page alone, and Zonewiki's log the file.
Whoever moves the page writes in both spaces, so it names nothing of a space they aren't in.

The copies are written with the move, in the landing and the commit that put its pages in the space they enter, the first of its two (`MoveWithLinks`; How a move between two spaces is made, above), each once and streamed from its file, none held whole (a `Write` with a `Body`, read again from its start at each try).
They ask for room as any file added does (`CheckRoom`: a full wiki refuses the move); one there already with the same bytes asks none.
A copy's name must still be free when the landing is placed, and a file there already with the same bytes must still be as the move found it:
a file uploaded under that name since the move worked it out refuses the move, nothing written, as the page would show that file in place of its own.

A copy that can't be read or written (its file unreadable, a full disk), or a move that fails before its pages are where they go (what is done first failing, a moved page that can't be written there), leaves nothing:
the landing is taken back whole, the page where it was, as it was, no copy and no folder made for one left, and what was there before stays.
The mover is told the move couldn't be written, naming where its first page would go, or no page where the move named none (the cause in the log).

### Move to space… between spaces

**Move to space…** on a page offers the spaces you write in, your private spaces among them, each with who sees the page then; it is the same move.
A page moved between two of your private spaces asks nothing: nobody gains or loses it (`Place.SamePeople` in `go/internal/place/place.go`); Move to space… offers such a space with no question under it.

## What follows a space

| Part | Rule |
|------|------|
| Uploads | kept in the space (`<name>/_assets/`, the main space's in `main/_assets/`) and served to who reads it; a browser asks for one again before it shows it from its cache (`private, no-cache`), so whoever signs in next on it is asked of too (`docs/spec/security.md`) |
| Search | each space has its own index, its pages apart from its tasks, read only by its members' searches; `in:<space>`, `in:private` (every private space of yours), `in:private/<name>` and `in:main` filter; search by meaning and Related go by the same spaces |
| History, Changes, Deleted Pages | only the files of your spaces; a commit is told as its author wrote it only to who sees every file of it (one made by hand, to who is in the space), and to anyone else in Zonewiki's words for the part they see (a commit whose files git doesn't give too), never with its author's message (What a commit says to whom in `docs/spec/rendering.md`) |
| Watching | a page or folder of a space you are in; a watch of one you are no longer in is kept and says nothing until you are back |
| News of its guides | who is in the space is told when one changed, in one row, without a watch; who joins is told of them once, who left no more (When a guide changes in `docs/spec/navigation.md`) |
| Links | a wikilink is a path from the top of its page's space, and one from the wiki's top (`[[/dev/idea]]`, `[[/main/idea]]`) names a page of any space; a save leaves the page's links as written; a link to a page of another space is marked with that space for who sees it, and for the others is what a link to a page that isn't there is, in the page, in `check_links` and in every list of broken links |
| Backlinks, "not linked from anywhere" | count only links on pages the asker sees |
| New pages | **New page** makes it in the space you are in; a link to a page that isn't there offers the space the link's path names, if you write there, and one on a page of a private or a group's space makes it in that space (A new page from a link) |
| Notes | private until moved; Move to wiki offers the spaces you write in, and a note's text added to a page is a write to that page's space |
| Import | a folder of notes is imported into one space you write in |
| Mentions and Tell… | reach only people who see the page; mail is decided when it is sent, by who sees the page then |
| The navigation trail | its user's: kept with who visited, so who signs in next in the same tab never sees the pages, nor their titles, of the one before (`docs/spec/navigation.md`) |

## Task lists in a space

A list belongs to a space and is kept in it (`<name>/_tasks/`, the main space's in `main/_tasks/`); its members see its tasks, and those who write may change them.
**New list…** asks which space it is **For**, of the spaces you write in.

### A list's address

A list's name is unique in its space, not across the wiki: no name runs out, and a refused name never says that a list is somewhere you don't see.
**A list is named with its space by a slash, never by `#`**, which is a tag's.

| Written | Means |
|---------|-------|
| `todo` | the list `todo` of the space the page is in; where there is no page (the Tasks page, the API, a tool, a filter), of the main space |
| `recipes/todo` | the list `todo` of the space `recipes` |
| `private/todo` | the list `todo` of your personal space |
| `private/journal/todo` | the list `todo` of your private space `journal` |
| `main/todo` | the list `todo` of the main space |

So it reads `[[tasks: list=recipes/todo]]` on a page, `list:recipes/todo` in the filter, `/tasks?list=recipes/todo` in an address, and `recipes/todo` in the API's and the tools' `list`.
A plain name never falls back to a list of another space: what a name means doesn't depend on which other lists there are.
The Tasks page shows every list but the main space's with its space.
A new task's title takes no list: `#` in a title is a tag, always, and the list is chosen in the List field.
A list of a space you aren't in is no list: its address says what it says of a name no list has.

### Managing a list in a space

A list is managed (renamed, deleted, its settings changed, moved to another space) by the list's own owners, who made it, and by its space's owners; everyone else who writes in the space changes its tasks and leaves the list as it is.
A list moves to another space as a page does: by who manages it and writes in both, asked first with who gains and who loses it.
**A list's rename and its move re-point what names it only where every reader sees it there**, as a moved page's links follow: the embeds and links on pages and in tasks, and the pins (Renaming a list in `docs/spec/tasks.md`).
What a list's write changes in users' own registries (a new list's pin, pins re-pointed or dropped) and in other spaces is committed apart, right after, as Zonewiki's, one commit per space, so no commit holds files of a space only some of its readers see (`listFilesApart`, in `docs/spec/tasks.md`).

### Tasks and the people of a space

| Part | Rule |
|------|------|
| Assigning | a task is given to whoever writes in its list's space, not to who reads it alone ("bob only reads the space hiring: …"); the task of someone who no longer writes there (taken out, or only reading now) keeps the name and counts as no one's: it is in nobody's My tasks, due count or morning mail, and its assignee is told nothing of it |
| Moving a task | to a list of another space as a page moves: by whoever writes in both, asked first with who loses it; who only reads the space it goes to counts among who sees it there, and where what moves is given to such a reader the question says so ("In yard, carol can only read: tasks given to them will count as no one's."); it is then gone from the space it left, a list moved whole too: nothing of it stays there but its history, the move shown in its Changes; an Undo of the move is refused and not offered, and a move back is a move, asked again (What the space a task left keeps in `docs/spec/tasks.md`) |
| A task's files | kept in its space (`_tasks/files/<id>/` there), and copied with a task that moves |
| The list `general` | each space's own, made when it is first needed: for a task whose list is deleted, or a new task that names it; otherwise a list as any other, its space's owners' to manage |
| Discuss… | the List field offers the page's space's lists first |
| The manual order | each space's own, for the tasks of its lists: a drag writes that space's files and no other's. My tasks keeps your own order; a view over several spaces shows them space by space, each in its order |
| Pins | name a list by its address |
| Followed lists | kept by their key, the list's owner and name (Tasks' files and owners in a space, below), in the follower's own watch file: a reader follows a list as a writer does |
| Following a task | kept in the space's task file, so only who writes in its space follows or lets go of one; a follower who now only reads there (or whose account became a viewer) stays in the file and is told nothing of it, nor named among its followers, until they write there again |
| Deleting a task for good | who made it, and its space's owners |
| Removing anyone's comment | its space's owners |

## Guides in a space

| Guide | Written by | Read by |
|-------|-----------|---------|
| The wiki's (`wiki-guide`, the `AGENTS.md`/`CLAUDE.md` at the top of `main/`) | admins | every signed-in user and their assistant |
| A space's (`<name>/AGENTS.md`, a folder's in it) | its owners | its members |
| A folder's in the main space | the main space's owners | the main space's members |
| Your personal space's | you | your assistant |

**The wiki's guide is a place of its own, with a fixed list, as a personal space is**: everyone reads, admins write.
It is kept at the wiki's top, but who is in the main space says nothing about it: it is read when the main space is narrowed or off, and by a connection given only some spaces.
It is in no search result or list of someone outside the main space, and only an admin there sees its history (The wiki's guide's past outside the main space, in `docs/spec/users.md`).
A guide is written, renamed, moved, deleted, or made by a rename or a move, only by who may write that guide, and in the browser: an owner's assistant proposes a change of a space's guide, which an owner confirms (A proposed change of a guide, in `docs/spec/users.md`).
**A space's guide is its owners'**: an assistant is given it for a page or folder of that space, and never for work elsewhere, and is told whose it is (`the guide of the space "Recipes", written by its owners`).
It still steers an assistant that reaches everything its user does, so a space's guide is read as its owners' word, not the wiki's: what the wiki's guide says holds over it.

## Assistants and spaces

An assistant sees and changes what its user does, by the same rules and the same operations.
Every answer about a page that isn't everyone's says who sees it ("seen by: the space Recipes (@family, bob)"), by the space's member list.
Where any space it reaches is only read, its instructions say what its user does in each, as the connection may: "Here the user writes in ~/alice/home/, recipes/ (which they own), and only reads handbook/, the main space: file pages and make task lists only where they write"; who writes in every space they reach is told only which they own.
So a space only read is never offered as a place to file a page or make a list.

### A connection given less

A connection can be given less than its user has: only reading, not Private (the personal space and every private space), only some spaces (also none).

| Given | Reaches |
|-------|---------|
| everything | every space its user is in, those joined later too |
| only some spaces | those, while its user is in them, and no space joined later |
| not Private | all but `~/<user>/`, the private spaces in it with it |
| only reading | what it reaches, changing nothing |

The main space is a space here too: a connection can be given only `recipes`, without the main space.
A limit names spaces by name; a space's end takes its name out of every limit, where "only this space" becomes "no space", never "all".
The instructions name the spaces the connection reaches, and no other.
A page or list of a space the connection doesn't reach is "No page …", as for one that doesn't exist, and so is one of a space that doesn't exist; `in:` with such a space's name finds nothing, either way.
A write aimed at one is refused with the spaces that are its own, which says nothing of what is there.
A connection given no space at all still reads the wiki's guide.
**A limit holds for what the connection already holds**: an upload ticket (`upload_file`) is spent as the connection or token that asked for it is then, so it uploads nothing once that connection only reads or is given fewer places, and ends with it, when it is disconnected or the token is taken back or replaced; another connection of the same user counts for nothing.
**A user gone from the settings loses their connections**, however they went (the admin page, `zonewiki user remove`, the file edited by hand, a rename, which is the old name gone), as the change takes effect, or at the next start where it was made while Zonewiki was down, so none reaches a space for a user later made under that name; a disabled user keeps theirs, refused while they are (How reloading works in `docs/spec/users.md`).

### Tools that name a space

| Tool | Argument |
|------|----------|
| `create_task_list` | `space`: a space's name, `private` or `main` |
| the tools' `list` | a list's address (A list's address) |
| `search_wiki`, `search_tasks` | `in:<space>`, `in:private` (every private space), `in:private/<name>` (one), `in:main` in the query |
| `write_page`, `rename_page` | the path says the space |

## A space's name

A name is lowercase letters, digits and hyphens, starts with a letter or digit, and is at most 40 long.
**It is set when the space is made and never changes**: it is the space's folder, its address in links, lists and limits, and the path its history is read under.
What changes is the title, which is all the screen shows but in addresses.
A space that should have another address is a new space its pages are moved to.
Names are flat: a space's name holds no slash, and a title says where a space belongs ("Engineering: Platform").

| Name | Is |
|------|----|
| one a space has or ever had, or a folder at the wiki's top has | taken, for good: its history is read under that path |
| one whose history git can't read | taken: a log git can't give counts as one that holds the name, but in a repository with no commit yet; a sign-up's name the same (A space's name and History from before spaces/ in `docs/spec/users.md`) |
| `spaces`, `groups`, `home` | no new space's: Zonewiki keeps them for folders of its own; a space that has one from before keeps it, and a private space may be called `spaces` or `groups` (A space's name in `docs/spec/users.md`) |
| `shared` | no space's and no private space's: it once named the main space's lists |
| `private`, `main`, `everyone`, `admins` | no space's, no private space's and no group's name: they stand for your private spaces (your personal space where one space is meant: `private/todo`), the main space, every user and the admins wherever a space or an entry is named (`in:private`, `main/todo`, `everyone:reads`) |
| a user's name | free: the personal spaces' folders are in `~/`, and no space's name starts with `~` |
| a private space's | free for a made space and for every other user's private space: a private space's name is its user's alone, and is never taken for good (its history is its user's) |
| a group's name | free: `@family` is the people, `family/` the place |

**Names of spaces you aren't in are not shown**, and nothing lists them but **Spaces** for an admin, unless a space is listed (A listed space, above).
Asking for a name that is taken says "taken", which tells that a space of the name is or was: that much is known to whoever may make a space, and the tries are throttled.
A space `everyone` is in is every user's, so its name is no secret.

## How spaces are kept

### Each space its own repository

In format 4 every space is a folder at the wiki's top named by its key (`main`, `dev`, `~/alice/home`, `~/alice/journal`; `place.StoreOf` reads the key from a path), and a git repository of its own: its history is its own, so a space's history, its Deleted Pages, its size and its packing are that repository's, and a space's end removes only its folder.
The root of the wiki is no repository.
`main/` is made with a new wiki; any other space's repository is made together with the space, by the server (A repository per space in `docs/spec/deployment.md`); one added while Zonewiki doesn't run gets it at the next start.
The settings decide which folders are spaces, never the folders: a folder with a `.git` is a space only where the space book lists it (a space's file, a user, a private space's file) and `.zone/repos` lists that repository; any other is no one's, and nothing runs git in it (A repository per space in `docs/spec/deployment.md`).
A space whose folder has lost its `.git` fails alone, saying why.
A space's repository is made by Zonewiki, and a person cannot give a `.git` of their own to a space by putting it there (`zonewiki space adopt SOURCE SPACE` is the way, from a folder outside the wiki's).

### A space's file

Each space's member list is a file of its own, `.zone/spaces/<name>`, outside git with Zonewiki's other settings; the main space's is `.zone/spaces/main`.

```ini
title = Recipes
members = @family:writes, bob:reads, anna:owns
```

| Key | Does | Values | Default |
|-----|------|--------|---------|
| `members` | Who is in it and as what | users, `@groups`, `everyone` and `admins`, each with `:reads`, `:writes` or `:owns` (`:writes` when left out; `everyone` never `:owns`) | none: no one's |
| `title` | What it is called on the screen | a line, with no control or direction character | its name; the main space's: Wiki |
| `archived` | Its members read it alone, its owners still manage it; it is out of the **Spaces** line (A space archived); never the main space's | `yes`/`no` | no |
| `listed` | Its name, title and owners are shown on Spaces to every user who isn't in it, while `listed-spaces` isn't `no` (A listed space); never the main space's | `yes`/`no` | no |
| `ended` | `yes`: it is closed, opened by nobody until it is reopened (A space closed); `erased`: it was deleted for good and the file is all that is left, keeping its name taken: nothing else in it is read, and it is told to nobody, an admin neither (`Space.Erased`) | `yes`/`no`/`erased` | no |
| `lists` | A line 0.10.0 writes beside `ended = erased`; nothing reads it, whatever it says, and Zonewiki writes none | anything | none |

A personal space needs no file: it is there with its user, and a file gives it a title at most (The personal space's file, below).
A private space's file is `.zone/spaces/~<user>/<name>`, beside the made spaces' (A private space's file, below).
The main space's file is written when the wiki is made, and when it is named; **a main space whose file is missing or can't be read is no one's**, like any other, and never falls back to everyone.
Where the folder `.zone/spaces` can't be listed, every made space and the main one is no one's until it can; where a user's `.zone/spaces/~<user>` can't be, that user's private spaces but the personal one are.
**Spaces** then says "The spaces couldn't all be read just now, so some may be missing here.", in the first case to everyone, in the second to that user alone; no other page says it (`SpacesUntold` in `go/internal/access/seenpages.go`, `TestSpacesSaysThatSomeMayBeMissing`).
It says so too where one file can't be read (garbled, a link, one that can't be looked at): the main space's to everyone, as everyone knows there is one, and a private space's to its user alone, as its path says whose it is.
A made space's is told only to an admin, by its row under Other spaces, "its file can't be read" and why, which the main space's has there as well: who is in it isn't known, so to anyone else, its members too, the space isn't there, without a word.
Where the file is a link or can't be looked at, a made space's row says no count of pages, as they aren't listed.
The start's log says of such a file, a made space's or the main one's, that it can't be read and why (`SpacesStartLines`): never that it isn't there or lets no one in, nor to write the main space's anew, which would open a closed one to everyone.
While `.zone/spaces` can't be listed, no folder is called one of no space ("No space:" on **Spaces**, "Seen by no one" on **Groups**).
A change to one space writes that file alone, so two owners' changes to two spaces never meet, and Zonewiki takes it up without reading the other settings again.
A space is made file first, then its folder; a folder's move into it comes last, so a stop in between leaves a space without pages, never pages without their space.
Every change is a line of `.zone/spaces.log`: when, who, which space, the entries added, taken out and changed; where the log can't be written, a line of the server's log (a command's: of its error output), the change made and answered as made (A space's member list in `docs/spec/users.md`).
The entries of a user or group that a change of the settings ends or renames change with it, under the same lock (How a rename is ordered in `docs/spec/users.md`).
No page write, undo or push to the wiki's repository reaches these files.
They are part of a backup of `.zone/` and of `zonewiki export`; `zonewiki import` reads them as it reads any file from outside, and a wiki imported without them has its made spaces and its main space as no one's until an admin says who is in them, but the main space of a wiki not named yet, which gets its first list when it is named, everyone's (Backups and Moving a wiki in `docs/spec/deployment.md`).

| Command on the host | Does |
|---------------------|------|
| `zonewiki space list` | every space with its member list, a closed one as "closed"; with `--member bob`, the spaces a user is in |
| `zonewiki space add NAME +anna:owns +@family` | makes a space with those entries, at least one, one of them owning; a folder of the name that is there takes it (The commands in `docs/spec/users.md`) |
| `zonewiki space members NAME +bob:reads -anna` | changes its member list |
| `zonewiki space title NAME TEXT` | changes its title |

### A private space's file

`.zone/spaces/~<user>/<name>`, outside git, read and written as a made space's file is (the same reader, lock and format):

```ini
title = Journal
```

It holds `title`, a line with no control or direction character, the name where it has none, and `ended`, `yes` where the space is closed; any other key a space's file has is read as nothing: no member list, no `archived` or `listed`.
**A closed private space is read by nobody**, its user neither: its pages, their history, its uploads, tasks and lists are no one's through every door (`PrivateSpace` says no, so `PlaceOf` does, and so does `HistoryPlaceOf`), as if it weren't there, while its repository and everything in it stay as they are.
Its name stays used (`PrivateKept`): Only me of the name is refused, a message naming its pages stays hidden; `ended` taken out of the file gives all of it back.
Close writes `ended` into it and Reopen takes it out (A private space closed, above); an export and an import keep it (Who is in each space in `docs/spec/deployment.md`).
The ids of its tasks stay taken, so no import, undo or new task gives one of them to another task, which it would share it with once opened again, and no file for a new task claims one (`IDsLocked` and `TakenLocked`, by `closedTaskSpaces`; A task keeps its id in `docs/spec/tasks.md`).
While its store can't be told (A repository per space in `docs/spec/deployment.md`), whether an id is free can't be told either, but where a repository Zonewiki didn't make lies at its place (`TestAnEndedSpaceThatCantBeToldHoldsTaskIds`).
One that can't be read as a space's file (a key no space's file has, a section, an empty file, an `ended` that is neither yes nor no, `private`, `erased` and one without a value among them) is no open space and its past is no one's either, as whether it is closed isn't known; it is said in the log and makes no space.
The same holds for one that is there but can't be looked at, and for a link (never followed), a folder or a device at its name.
Where the user's folder of these files, `~<you>`, can't be listed, or is a link or a file, that holds for all your private spaces, and your personal space stays as it is; a start that needs to know which of them are stores refuses, naming the folder (`storeListed`), and `zonewiki export` refuses over any of these (`TestNobodyReadsAClosedPrivateSpace`, `TestExportRefusesSpacesFilesItCantList`).
Only a file that isn't there is none, and its past is no one's too; a name no private space may have (a temporary file of a write, `index`, a capital) is no space's file, without a word.
Without a file that is read, its folder is no one's: the file names the space's repository, so its user sees none of its pages in a list, a search, Changes or by their address, nothing on disk is touched, and the file written again gives them back; the same goes for all of a user's when `.zone/spaces/` or their `~<user>/` can't be read (said in the log).
A private space is made by writing it and closed by `ended = yes` in it; no operation takes it away.
It is never a line of `.zone/spaces.log`, which is an admin's file on the host, and `zonewiki space list` doesn't show it.
It goes with `.zone/` into a backup and `zonewiki export`; `zonewiki import` writes it anew with its title alone, for a user of the imported settings only (Who is in each space in `docs/spec/deployment.md`).
It stays when its user is removed, as their folder does (The personal space, above).
**Private spaces change no stored format**: a wiki from before them has no `.zone/spaces/~<user>/`, nothing of its pages, tasks, indexes or watch files moves, and `.zone-format` stays as it is; an older Zonewiki skips the folder (no space's name starts with `~`) and knows no private space.

### The personal space's file

`.zone/spaces/~<user>/home` holds the title of a user's personal space, in the format of a private space's file:

```ini
title = Diary
```

**Manage…** of the space's row on **Spaces**, the first under **Only you**, changes the title, for its user alone; saved empty, it is **Private** again.
There is no Close… there and no deletion, not by a hand-made request either: a personal space is there as long as its user (`closingOf`).
A viewer has no row, and a connection has no tool for it.
The first change of title writes the file (`PrivateSpaceTitleOp`), and nothing else but an import does; until then there is none, and the space is called **Private**.
Who may is asked again under the file's lock (`homeTitleRefused`): a title that waited while its user was removed, made a viewer, or the space's deletion became certain writes nothing, which the next user of the name would read (`TestAHomesTitleThatWaitedIsAskedAgain`).
A file that can't be read is left as it lies and the change refused, naming it, to be mended by hand first; an empty one is written over. While `~<user>/` or `.zone/spaces/` can't be listed the change is refused too, as it wouldn't be in effect.
No other user is told the title by it: there is no line in `.zone/spaces.log`, no commit, and no log line with the title.

| The file | The personal space is called |
|----------|------------------------------|
| isn't there, is empty, or sets no title | Private |
| `title = Diary` | Diary |
| a title too long, or with a control or direction character | Private |
| can't be read, is a link or a folder, or has a key no space's file has, a section or a line that is no setting | Private; the log names the file, and the line by its number alone, as its words may be the title |
| holds `ended`, `members`, `listed` or `archived` | its title; they are read as nothing, whatever they say |
| can't be told, as `~<user>/` or `.zone/spaces/` can't be listed | Private |

**The file never decides who is in the space**, nor whether it is there, is listed or has its repository: that is its user's entry in the settings, so no file shuts its user out or lets anyone in (`TestAHomesFileSaysItsTitleAlone`).
**The title is what the space is called** wherever another private space is by its title: in its crumb, the menus, a search result's folder, Move folder…, Move to space… and the question of a move, and as the heading of its home when Zonewiki makes that.
Where the word says that only you see something, it stays Private: the row above a page, `/private`, `in:private`, `private/<list>` and search's **Where**.
So the space book keeps these files apart from the other private spaces' (`homes`, read by `HomeTitle`), and what asks for a user's private spaces' files (`PrivateKept`, `PrivateNames`, `LeavesOut`, `Unreadable`) never meets one.
The title is told as another private space's is: to its user, over a connection given Private, and to nobody else.

It goes with `.zone/` into a backup and `zonewiki export`; `zonewiki import` writes it anew with its title alone (Who is in each space in `docs/spec/deployment.md`).
A removed user's stays, so a user added again under the name has the title back; it goes when an admin deletes their home for good (A space deleted for good, above), and the next user of the name starts with **Private**.

### Entries that name no one

Removing a user, or ending a group, takes its entries out of every space's list in the same operation, the last entry that owns too, which leaves that space without an owner.
Making a user or a group takes out first any entry that already names it, left by a change made by hand or a file from a backup: a new user or group is in no space by its name alone.
A user a welcome link or a sign-up makes is judged again as it is written, against the settings then (the link still there and its maker still an admin; sign-up still on, with the role and approval the file has now), so a change meanwhile takes in no one it wouldn't.
A group's rename carries its name in every list.
An entry that names no user and no group counts for no one, and one that can't be read (an unknown role, `everyone:owns`) is left out alone; both are listed on **Spaces** for an admin, and neither stops a start or opens anything.
A file that can't be read leaves its space as no one's and says so in the log and to an admin.
An `ended` without a value makes it one, as a write cut off there may have closed the space (not in the main space's file, as that space never ends).
A folder at the wiki's top without a file is no one's too.

### A place is a space

A place (`Place` in `go/internal/place/place.go`) is what a path is kept in: a space (the main one, a personal one, a made one), the wiki's guide, or no one's.
`PlaceOf` reads it from the path alone, and nothing in that file takes an asker: what a place is doesn't depend on who asks.
**What can't say its place is no one's**: the zero value of a place is closed.
A space's folder is its place whoever is in it, so emptying a member list publishes nothing, and what one reader sees never depends on another's memberships.
**A private space is found by the same one place**: `~/<user>/<name>/…` is the private space's place (`Place{OfUser, user, name}`: `Place.Space` is the private space's name, "" for the personal space) when the user has a private space of that name in the settings' space book, read with the spaces' files, so `PlaceOf` still takes no asker and reads no disk per path; anywhere else in the user's folder it is the personal space's place, and the two are seen by the same one person.
The layout's `Folder`, `Home` and `Uploads` follow from it; `PlaceAt`, `SpaceTop` (once the folder is found), the uploads' address (`AddressedFolder`: `~alice/journal`) and the folder completion of a new page (`public/js/completion.js`) know a private space's folder by it.
A page's name holds `~` only as the folder of the users' spaces, `~/<user>/`; a personal space's name, `~<user>`, is an address (an upload's URL, a tool's `space`), never a path,.
The users' folders are in `~/`, each with its personal space (`home`) and its private spaces.
`~` and `spaces` are no space's name at the wiki's top; a root entry that is no space's place is no one's.

### Every place answers from its member list

Who is in a place is one question, `Member` in `go/internal/access/membership.go`, and it answers from the place's member list.
The main space's and a made space's lists are their files'; a personal space's is its user, who owns; the wiki's guide's is `everyone:reads, admins:writes`; no one's place has the empty list.
The answer says as what (reads, writes, owns: the highest of the entries that take the asker in), and every door asks through it: `Sees`, `Writes`, `CanSee`, `CanWrite`, `CanSeeList`, `CanWriteList`.
What a connection was given less is applied there and nowhere else, to the place, before its list is read.
The account's cap (`ChangesNothing`) is applied where a write is asked, beside the role, and a change to a space's member list is a write.
Every write asks with the place or the list it changes, never of the user alone;
the reason a write is refused is said by one function, `WriteRefused`: the place's (a closed space, to who may reopen it, the wiki's guide, "you read it alone"), the account's (a visitor, a viewer, one disabled or removed) or the connection's (it only reads).
One refusal is said beside it: a task write at a private space whose file is gone, which its own user alone can reach, gets list making's words for a space that isn't there (`Place.goneSaid`, asked by `MayWriteTasksAt`).
Who writes at a place is who its member list takes in to write, as a member or an owner, not to read alone (`Writes`, `MayWriteTasksAt`), capped by the account and the connection.
A refusal reads the same for a space that isn't there, one the asker isn't in, and a page that isn't there.

### Member lists at the size of a company

The lists are read into lookups when they change, not per request: each user's groups with the groups those are part of, each group's people, each space's people with their roles, and each user's spaces.
A request asks them; nothing walks the users, the groups or the spaces to answer who sees a page.
`everyone` and `admins` stay words in them: no list is spread out to its people.
The spaces an asker is in are worked out once per request and shared by the **Spaces** line, search's view and the task store.

| Part | What it costs follows |
|------|------------------------|
| Who sees a page | one lookup |
| A search | the spaces the asker is in: a view is put together per search from their indexes, nothing is kept per viewer, and search by meaning scores the vectors of those spaces only |
| Changes and history | the whole wiki's log, merged from its spaces' stores newest first, each commit's files judged for the asker |
| Open tasks on a page view | the asker's spaces, each space's read once and kept until its files change |
| A space's member change | that space's file and lookups |

### Tasks' files and owners in a space

What the code calls a task's or a list's owner (`taskmodel.Owner`, the place it is kept in, not who owns a space) names its space: the main one, a user's personal one, or a made one by its name; `OwnerPlace` gives its place and `OwnerFolder` its folder.
The task store reads for an asker the files of the spaces they are in (`Store.Owners`), and refuses a write to any other; once a write has planned its files, and before it writes any, it asks of each space whose files it changes whether the asker writes there (`MayWriteTaskFiles`), so a write that would change a space read alone is refused whole, whatever door wrote; the manual order's numbers are a space's own.
A followed list is kept in the user's watch file by the key `ListFollowKey` makes: the owner's text (`@<space>` for a made space, the user's name for a personal space, none for the main space), `#` and the list's name (`@sales#leads`, `alice#gifts`, `#team`).
The main space's file of the tasks in no list is made, where it is missing, only by a write that holds main-space tasks: a write of another space's tasks alone holds no file of the main space, so its commit tells the main space's readers nothing (`writeOpenLocked` in `go/internal/taskfiles`).
**A task write that fails leaves a task twice, never nowhere**: a write writes the files that gain a task before those that lose it, so a stop in between leaves it in two files (one task to every reader of one space), never in none (The task files in `docs/spec/tasks.md`).

### The upgrade to spaces

Zonewiki 0.8 moved a wiki with users from the earlier layout at its first start: `private/<user>/` to `spaces/~/<user>/`, `groups/<group>/` to `spaces/<group>/` (a space with `@<group>:writes` and the group's owners as its owners), the shared wiki becoming the main space (`everyone:writes, admins:owns`), the links and the lists' names re-pointed.
This release opens no wiki of 0.8 or older, in that layout or moved, nor one whose move 0.8 began and didn't finish: a start refuses it (What an older Zonewiki left cut off in `docs/spec/deployment.md`).
`private/` and `groups/` at the wiki's top, where Zonewiki 0.7 kept a user's and a group's pages, are main-space folders, on disk and in the history alike.
Addresses of the earlier layout answer as a page that isn't there.
A change of the settings that brings a wiki not named yet its first users while its history has a user's commit is refused, nothing written, saying the way out (Naming a wiki in `docs/spec/deployment.md`).

## The folder view of a space

Each folder of a space is a page of its own, `/folder/<path>`, reached from the breadcrumb: a space's crumb opens its top, each folder's crumb that folder.
It lists the subfolders first, each with how many pages the asker finds in it, then the pages with their title and summary line, sorted by name or by last edit, the folder's `index` first either way.
**New page here** makes a page in that folder, for whoever writes in its space.
The main space's top is `/folder/main`, your personal space's `/folder/~/<you>/home`, and any other space's `/folder/` and its folder; none lists another space's folder, and `/folder/` alone is no space's, so it answers as a folder that doesn't exist.
Filtering by tag or by "not linked from anywhere" stays in the search modal.
A folder the asker finds nothing in answers as one that doesn't exist.
Its layout and routes are in The folder view in `docs/spec/navigation.md`.

## Tests of spaces

`tests/test_places.py` probes a space: a page (committed, deleted, uncommitted), an upload, a guide, a list and tasks holding a word no answer to someone outside may contain, asked by every route and MCP tool as an editor and as an admin who are not in it, and by a connection given less; every registered route and tool is covered or listed as exempt.

| Beside it | Tried |
|-----------|-------|
| Roles | a member who reads tries every write, through every route and tool (`test_every_write_route_is_probed`), also one who reads the main space through `everyone:reads`, and one who reads by one entry and writes through a group is not refused; a viewer who owns tries every change to the space |
| Entries | `everyone` in a made space, as reads and as writes; `admins`; a group that owns; a disabled user named in a list |
| The main space | narrowed and off, with its uploads; its file missing; the wiki's guide read through all of it; a visitor against each, and against `everyone:reads` on a wiki public to edit |
| Moves | the question's people; a moved page in the Deleted Pages of the space it left and restored there; a folder's move, with no Restore of it whole; the history on each side of a move; links on pages of each space after it; an upload of a third space named on a moved page; a move to and away from a guide's name; a task moved to another space, gone from the one it left, and the undo of its move refused |
| Names | a listed space as someone outside it; the same name as user, group and space; the names that can't be used; a closed space's name; a removed user's and an ended group's entries |
| Connections | a space closed against their limits; the instructions of one given only some; an admin's given other spaces, told no ended space and managing none it doesn't reach (Go tests: no door hands a connection a space's management yet) |
| History | the earlier folders' history after the upgrade, as a member and as someone outside |
| The closed default | a path that names no place; a space's file that can't be read; a folder at the wiki's top without a file |
| Private spaces | another user's private space through every route and tool, by its path, its upload address and `in:private/<name>`, answered as one that isn't there, the same for a name they do or don't have; its file holding `members`; its file unreadable; a connection without Private; a list's address `private/<name>/<list>` aimed at another's, answered as one of a space there is none of; Move folder… on its top; an admin's Spaces and Users naming none |
