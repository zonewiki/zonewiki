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
| writes | also change it: pages, uploads, tasks, comments, assignments, the manual order, lists; commit, undo and restore; move a page or a task in or out (Moving a page to another space) |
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

On **Spaces** (`/spaces`: a tab of the user menu's **Settings** beside **Groups**; **All your spaces** in the **Spaces** pill's menu) whoever may write makes a space.
**Make a space** asks first who it is for: **Only me** makes a private space (Making a private space, below) and hides the members field; **With others**, chosen to begin with, makes a space with a member list: a name, a title if it should read otherwise, and who else is in it, each with its role chosen as under Manage….
Without JavaScript both are on the form, and the server reads the members only with **With others**.
They own it.
**Make the space** goes to its home, `<name>/index`, which asks what the space is for.
The name is the space's address for good (A space's name, below); what people call it is its title, which its owners change.
Not for a viewer or a visitor.

### A new page from a link

A bare wikilink names a page of the space its page is in, so `[[idea]]` on `dev/standup` is `dev/idea`; `[[/main/idea]]` names the shared page `main/idea`, and is kept so on purpose (`mdtext.TopLink`, below).
A bare link to a page there isn't, on a page of a private space or a made space, leads to a new page **in that space** (`dev/idea`), where you may make pages there and may change the page the link is on:
- the link leads (`/page/dev/idea?on=<page>`, unmarked) to that page's editor, which says **👥 This new page will be a page of @dev** (for a private one **🔒 This new page will be in your private space**; `LinksInSpace` in `go/internal/pages/pageopsedit.go`); its save leaves the linking page as it is, whose link names it already;
- **Make it shared instead** opens the editor of the shared page `main/idea` (`/edit/main/idea?from=group:dev&on=<page>`, with its note), where you may make that one and neither page is there (`LinkSharedTarget`);
- nothing is written by following the link, or by opening or leaving either editor: the link is pointed at the shared page (`[[/main/idea|idea]]`, every link to it on that page, `[[/dev/idea]]` too, in one commit: `LinkNewOp`) by the save that makes that page (Done or the first auto-save, which carry `link_on` and `link_slug`: `pointMadeLink`), just before the page is written; that commit changes the one link alone, the linking page's other links stay as they are; a save of another page, or of one already there, points nothing, and a refusal (you may no longer change the linking page, the link is gone meanwhile, or an auto-save racing it pointed it already) leaves the link as it is and the save goes on;
- that commit is in the linking page's space alone; neither the shared page nor its space's history says where the link was, which its readers may not see;
- a stop between the two leaves the link pointing at the shared page not made yet, a red link to its editor;
- **Make it a page of @dev** (**Make it private**) in the shared page's note opens the editor of `dev/idea` again, where the bare link leads already, and leaves the link as it is; a link that names the shared page (`[[/main/idea|idea]]`) is left too, on purpose as below: where the page has no other to `dev/idea`, the button isn't offered (`LinkNewPoints`; the note says which page to link to instead) and a `POST /link-new` is refused (400), saying that the link stays;
- **Did you mean** (pages of the name elsewhere) is asked above it, as for any missing page.
A link that names the main space (`[[/main/idea|idea]]`, what **New shared page** inserts: `mdtext.TopLink`) is the shared page on purpose: it carries no `on` (`/page/main/idea?from=group:dev`, marked 🌐, `.wikilink-shared-new`, "Creates a shared page"), so it leads to the shared page's editor, and no save, Did you mean or `POST /link-new` points it into the space; a rename points it at the new name (`[[/main/ideas/new|idea]]`).
In the editor `[[` offers the space's new page first and **New shared page: …** after it (Private and group pages in the completion in `docs/spec/editor.md`).

### Moving a folder to another space

**Move folder…** in the folder view moves a folder's pages to another space, or to another path in its own, which renames it.
A folder becomes a space this way: make the space on **Spaces**, then move the folder into it; from your personal space it is how a folder gets a second reader.
It is offered for a folder in a space where you write, when you write in some space; a dialog chooses the space (those you write in, as Move to space… offers them) and the folder's path there.
It is a move to another space and asked as one (Moving a page to another space, below): the question says who will and who no longer will see the pages, and **Yes, move it** is the yes to that question alone, so one changed since asks again.
Each page is asked where it is and where it lands, as the assistant's folder move asks it, and links follow as for a page.
**A space's own folder is not moved by it, nor by an assistant's `rename_page`**, but for a private space of your own (next section; one check, `CheckFolderMove`, "is a space's own folder"): the wiki's top, `<name>`, `~/<user>`, `~/<user>/home` and a private space's `~/<user>/<name>` are known by the path's shape alone, as spelled (`SpaceTopByName`), so to anyone else the answer is the same whether such a space or user exists or not.
Not offered, and refused, in sharing mode; a folder you find nothing in is refused as one that doesn't exist.
A folder holding something the files can't list (a folder below that can't be read, a page's name on what is no file) moves nothing: "Nothing was moved: … holds a page that couldn't be read", the entries named only in the log; Share…, Make private and a space's end, which move a space's folder whole, are refused the same way.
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
| Uploads its pages show | copied along, as in every move between spaces |
| Files no page shows, its task lists, its history and Deleted Pages | stay, yours alone as before; the history is there as long as the space is |

One function lists the pages that go, for the check and for the move (`movingPages`), so the question is about what moves.
Once moved, both doors say that the space is still there, what stayed in it, its untouched home among it, and that **Remove…** under **Settings › Spaces** closes the space (`EmptiedSpaceSaid`): `rename_page` in its answer, the browser a line above the folder the pages went to.
It is said to the mover alone, never in sharing mode: the pages' new readers aren't told where they came from, nor by the address (`moveSaidCode`, The folder view in `docs/spec/navigation.md`).

### Managing a space

**Spaces** lists each space you are in with your role in it: you own it, write in it or read in it (a viewer reads, whatever the list says).
An owner sees **Manage…** beside the space: its members, a row per entry with its role chosen from reads, writes and owns (`everyone` is never offered owns), × to take it out and a box to add one with its role; its title, **Archive**, **Remove**.
Without JavaScript the list is text, each role typed after a colon (`bob:reads, @family`), `:writes` where none is typed; either way the server reads what is sent.
The box to add one completes as a task's tags do: a user's name as you type (one a task can be assigned to; an admin every user), `everyone` and `admins`, and after `@` a group you are in (an admin every group); Tab, Enter or a click takes the suggestion as an entry, a comma or a space ends a name typed out, and on an admin's page one that names no user or group is marked before the form is sent (Making and managing a space in `docs/spec/users.md` says which names the page carries, and to whom).
**A change that shows the space to anyone new, or takes it from anyone, is asked first**: adding an entry says who will see the space, its pages, lists and history; taking one out whom it takes what from (for a group, `everyone` or `admins`, the people, more than eight by their number).
**A role lowered to reads, or raised from it, is asked too**, after who gains and loses the space, of the people it comes to: "bob will read Recipes but no longer change it", "carol will change Recipes, not only read it".
Who only reads counts among who gains and loses the space; a viewer, who changes nothing anyway, is never said to be lowered or raised; a role changed between writes and owns asks nothing.
**Yes, do it** makes the change; the yes is to that space and that list alone, so another owner's change meanwhile asks again (Making and managing a space in `docs/spec/users.md`).
**A write is refused as soon as the role is lowered; what is read follows within 10 seconds.**
That holds for a member taken off the list entirely and for an owner lowered, who manages nothing there from the change on: every question a write asks is asked under the settings in effect and, while a change waits, under that change too, and must hold under both; what they read, and a role raised, follow once no request holds the change back, within 10 seconds, and a request that needs no login (a login, a welcome link, sign-up) holds none back (A write follows a change at once in `docs/spec/security.md`, How reloading works in `docs/spec/users.md`).
Someone named in the list leaves by **Leave…**, a reader too, unless theirs is the last entry that owns; a viewer doesn't leave; who is in a space only through a group, `everyone` or `admins` leaves by leaving that.

| Action | Who may | Where |
|--------|---------|-------|
| Make a space | whoever may write | Spaces |
| Make a private space; change its title, share or remove it | whoever may write, for themselves | Spaces: Only me; Manage… |
| Make a made space private | its one member, owning | Manage… on Spaces |
| Move a folder to another space | who writes where it is and where it lands | Move folder… in the folder view |
| See a space, its pages, lists and member list | its members | everywhere |
| Change its pages, uploads, tasks, lists | members who write or own, not who reads | everywhere |
| Change its member list or title; archive or end it | its owners; an admin | Manage… on Spaces |
| Write its guide; manage its lists | its owners | the guide's page; a list's ⋯ menu |
| Leave it | who is named in its list, a reader too, but its last owner and a viewer | Leave… on Spaces |
| See that it exists | its members; admins; every user, where it is listed | Spaces |

### A listed space

A space is hidden from whoever isn't in it, its name too, unless its owners mark it **Listed** under Manage….
Every signed-in user who isn't in it then finds it on **Spaces** under **Listed spaces**: its title, its name where the two differ, and its owners; what is in it stays closed, and it stays hidden everywhere else.
So a space for a topic can be found before a second one is made.
Its owners are named as written: the users its owning entries name who can sign in, each once, then "admins" and "a group" once each where such an entry owns; never whom a group or `admins` takes in.
An admin sees no Listed spaces: every space is under Other spaces for them, a listed one with "· listed".
Not listed to anyone: the main space, a closed space, one whose file can't be read, an archived one while it is archived, and any space in sharing mode.
Listing it and stopping are lines under Changes ("listed it", "stopped listing it").
An admin turns listing off for the whole wiki (`listed-spaces = no`, on the Admin page's Wiki tab; on by default): then no space is listed and Manage… offers no Listed.
The rules, the refusals and the routes are in A listed space in `docs/spec/users.md`.

**Ask to join**, in each row of Listed spaces, tells the space's owners who asks; the row then says **Asked**.
It is a message, not a request that waits: an owner who wants the person adds them under Manage….
Whoever the space is listed to may ask, a viewer too; an admin, who sees no Listed spaces, can't; every refusal answers 404, in the words of a space that isn't there.
Who is told: every user its owning entries take in, the people of an owning group and the admins where `admins` owns too, as a row on their **Updates** ("**carol** asks to join") and, for who turned on mail for mentions, by mail.
A person asks a space once until a day has passed or its member list changes, and at most 10 spaces a day; a second ask meanwhile tells no one and is answered as the first.
The asker learns no more than that: the answer is the same whether one owner was told, several or none, or a mail failed.
On a later visit the row says **Asked** while an owner's file holds their ask of the day under the member list the space has now, so a row that offers Ask to join again within the day says that no owner holds it.
An owner whose watch file can't be read is told nothing, and the file is never written over.
The details are under A listed space in `docs/spec/users.md`.

### A space archived

**Archive** under Manage…, by its owners or an admin, is for a space that has done its work and should be kept:
everyone its list takes in reads it alone, its owners too, so nobody changes its pages, uploads, lists, tasks or guide, and nothing moves in or out;
its pages stay readable, searchable and linked to for its members, and a page of it says under its title that it is archived.
Its owners still change its member list and title, end it (**Remove** asks what becomes of its pages, as for any space), and bring it back with **Unarchive**, which gives every role back as it was.
It leaves the **Spaces** pill for **Archived** on **Spaces**.
When a page elsewhere moves, links to it on the archived space's pages still follow.
Its tasks stay whose they were: whom they can be given to goes by the roles its list gives, archived or not.
A listed space isn't shown under Listed spaces while it is archived; its owners still switch Listed, which holds once it is unarchived.
An archived space that ends comes back archived when restored, and the restore's question says so.
The details are under A space archived in `docs/spec/users.md`.

### A space closed

A space done with for now is closed, and reopened when it is wanted again: **Close…** under **Manage…** and **Reopen…** under **Closed** on **Spaces** (A space closed in `docs/spec/users.md`, with the questions).
Close keeps everything in the space as it is, its pages, uploads, lists, tasks and history, and opens it to nobody, its members, its owners and an admin neither.
To keep a space readable for its members, archive it instead (A space archived, above); Close's question says so.
Its owners and an admin see its title and name under Closed and reopen it, and are told that it is closed where they ask a change of it (its title, its members, listing it, Make private); to anyone else, its members too, it is a space that isn't there, as a name no space has (`spaceToManage`, `TestAnEndedSpaceIsNotFoundForWhoWasntInIt`, `TestCloseKeepsEverythingAndReopenGivesItBack`).
Its files are served to no one: a file in its uploads is answered, in the browser and to an assistant's `read_file`, as a file that isn't there, a page's list of files leaves it out, and a page's move takes no copy of it (`UploadPath` asks `TasksClosed`, as for a space whose file can't be read).
Its name leaves every connection's limit and stays taken (A space's name, below).
Reopened, it is there as it was, to its members as its list stands then.
A space closed by Make private is never reopened (Making a space private).

### What an admin does

An admin manages every space and reads only those they are in.
Through a connection (an assistant's) they manage only the spaces it reaches, and no closed one, whose name is in no limit; any other is to them as to anyone outside it, a space that isn't there (`AdminAt` in `go/internal/people/membership.go`, `TestANarrowedAdminConnectionManagesNoSpaceItDoesntReach`, `TestANarrowedAdminConnectionIsToldNoEndedSpace`).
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
A removed user's personal space is no one's, with their private spaces in it, and stays on disk with their private spaces' files: **Users** lists its folder for an admin as seen by no one, to be moved or deleted on the host, and a user added again under the name has it all again.

### The main space

It is a space like the others, with a member list and a title, but that its folder is the wiki's top and it can't be closed.
Its list is `everyone:writes, admins:owns` when the wiki is made, and is its owners' to change from then on.
Changing `everyone` to fewer people asks first and says how many pages and how many people it takes them from; lowering it to `everyone:reads` asks too, as any role lowered (Managing a space).
**With no entry but its owners' it is theirs alone; with none that reads or writes it is off for everyone else:** whoever isn't in it has no **Wiki** pill, only the logo, still the breadcrumb's root and the way home on a phone and in the editor (`wikiLink` in `go/internal/web/views.go`), but `/`, where it leads, sends them to their personal space's home, `/private`; a viewer, who has none, finds the wiki's home page missing.
Nothing else changes for them: search and the folder view leave the main space out.
The wiki's guide is not part of it (Guides in a space, below).

### The mark and the Spaces pill

A page says in the row above its title who sees it (`.page-seen`, the file row's first thing, in the view and the editor alike): **🔒 Only you see this page.** in your personal space, **🔒 title: only you see this page.** in another private space, leading to its home, **👥 title: …** in a made space, and in the main space **👥 Wiki: …** (its title) while `everyone` isn't in it, nothing while it is.
**🔒 means a private space, and only that**: a made space whose list so far takes in only you keeps 👥, and says so ("Recipes: only you so far").
A made space and a private one are named by their title, their name where they have none.
Where its title is also the main space's, or that of another space you are in, the row gives the title with the name ("The garden (garden): …"), as a title is anyone's to give.
The words lead to the space's home.
After the title they say who sees the page: the people its list takes in ("Recipes: anna, bo and carol see this page"; more than three by their number, "Recipes: 14 people see this page", short enough for a phone's line, their names in the link's tooltip, of more than twenty-one the first twenty "and 3 others", `markTip`), or, where an entry of the list only reads, the entries as written, by role ("Handbook: everyone reads, @hr writes").
A member list that can't be read takes in no one, and the mark says so ("nobody sees this page").
The breadcrumb starts with **👥 title** in a space you are in, **🔒 Private** in your personal space and **🔒 title** in another private space, each leading to its top's folder view (The folder view of a space, below); in the main space it starts with the folders, as without spaces.
The search modal's page list carries a made space's title with each of its pages (`space` in `/api/pages-list`), which the 👥's tooltip there names.
How it works: `PageMark`, `PlaceMark` and `PlaceCrumb` in `go/internal/access/placewords.go`.
The main space and your private spaces are pills of their own in the module switcher, **Wiki** and **Private**; the Wiki pill is called by the main space's title (Wiki where its file sets none; a long one cut as a space's is), the phone's tab keeping the word Wiki, and is there only for who is in the main space; the made spaces you are in are the **Spaces** pill between them.
**Private** goes to `/private`, and opens a menu once you have a private space besides the personal one (Where private spaces appear, below).
With one space the pill is named by its title and goes to its home; with several it opens a menu of them by title, with a find field once there are more than ten; archived spaces are on **Spaces** only (The Spaces pill in `docs/spec/navigation.md`).
In sharing mode no space is named around the page: the pill says Spaces and goes to `/spaces` without a menu, **Private** goes to `/private` without one, search's Where offers no space and the ⋯ menu has no **Move to space…**; the page still names its own space, and what you open on purpose (`/spaces`, Tasks, the For field of a new page, an import or a task list) still names yours (Sharing mode in `navigation.md`).
**The spaces this browser opened last come first** in that menu, the latest at the top, then the others by name.
Opening a page, the home or a folder of a made space remembers it in the cookie `zone-recent-spaces` (`__Host-zone-recent-spaces` over HTTPS), the last eight spaces' names, kept a year; it only orders spaces you are in, and a name of any other changes nothing and is never said back.
It and `zone-tasks-place` name spaces, which the next person on the browser may not be in, so both are cleared at sign-out, at sign-in, on a request whose session has ended elsewhere, and on a wiki without visitors on any request with no session.
A page you read alone has no Edit, Rename…, Delete… or Commit, and once, below its title, a line says why: "You can read Recipes but not change it: you read it alone. Ask one of its owners."; not to a viewer or a visitor, whose account changes nothing anywhere.
The screens offer a reader only what they may do, and the server refuses the rest anyway: a task they read alone opens with nothing to change, follow or comment on, and **New list…**, Import, Move to space… and Make shared… offer only the spaces you write in, while the **Spaces** pill and search's Where list the spaces you only read too.

## Private spaces

A private space is a space of one person: what is in it is seen by its user alone, nobody can be added to it, and an admin has no door into it, as into the personal space.
A user has as many as they like: a journal, a job search, papers kept apart before they are shared.
**The personal space is the first private space**, the one every user has; the others lie beside it, each a space of its own.

### What a private space is

| | Personal space | Another private space | Made space |
|-|----------------|-----------------------|------------|
| Folder | `~/<you>/home/` | `~/<you>/<name>/` | `<name>/` |
| Member list | you, who own; fixed | you, who own; fixed | as its owners say |
| Mark | 🔒 Private | 🔒 its title | 👥 its title |
| Named where a space is named | `private` | `private/<name>` | `<name>` |
| Notes, the Inbox, private lists and tasks | kept here | in the personal space | its own lists |
| Its file | none | `.zone/spaces/~<you>/<name>`: its title, and whether it is closed | `.zone/spaces/<name>` |

**The guarantee is the personal space's, not a rule of its own**: a private space's folder lies beside your personal space's under `~/<you>/`, and no one but you ever sees what is under `~/<you>/` (`Member` answers every place of your folder with you as its one owner, in `go/internal/access/membership.go`).
So a private space's file says only that the folder is a space and what it is called: it can let no one in, and without a file that is read the folder is no one's, not yours either (A private space's file, below).
A connection given Private reaches every private space of its user, one not given it none (A connection given less, below); no limit names one alone.
**Its name is in nobody else's set of names**: two users each have a `journal`, a made space `journal` can be there too, and nothing said to one user about a name tells of another's private spaces.

### Making a private space

**Only me** on **Make a space** (Making a space, above) asks for a name and a title if it should read otherwise; **Make the space** goes to its home, `~/<you>/<name>/index`, which says that only you see its pages.
The name is a space's name (A space's name, below), checked against your own private spaces alone: one of them refuses it ("You have a private space journal"), and so do `private`, `main`, `everyone`, `admins`, `shared`, `home` (the personal space's folder) and `index` (its home's name); a made space's name, or another user's private space's, is no matter.
In format 4 it is taken too where what lies at its place on the disk can't be told (a folder that can't be listed): the answer says only that, and the server's log which folder and why (`FolderLies`, `privateKeyClaimed`; `TestOnlyMeLogsAPlaceItCantList`). The SQLite store asks no disk (`TestOnlyMeAsksNoDiskOnSQLite`).
**A folder of your personal space with that name stays what it is**: its pages stay in `~/<you>/home/<name>/`, in Private, and the new space, `~/<you>/<name>/`, starts empty; to bring them in, move the folder there (Move folder…).
**What a private space of that name left becomes the space**: where you removed one, its folder `~/<you>/<name>/` is still there with its pages, lists and history, and nothing moves.
A folder at that place that Zonewiki didn't make (put there by hand) takes the name (`privateKeyClaimed`); the SQLite store, which asks no disk, makes the space on what it holds there.
**Its pages keep showing the lists they showed**: since a plain name there will mean the space's own list, an embed's plain name (`[[tasks: list=todo]]`, in any case) that names one of your personal lists becomes `private/todo` first, which names the same list before and after, in one commit of yours ("Re-point embeds to your own lists before making the space journal"; none where nothing changes), all or none, each page read through the store and written only as that read found it: a page changed meanwhile refuses Only me, nothing written, the space not made.
A name of a list the folder's own `_tasks/` holds (the space's, kept from before a Remove: it meant that list already) stays plain, and so do a name of no list, an address (`private/…`, `main/todo`, `dev/todo`), a link to `/tasks?list=` and code (`keepPlainLists`, through the rewriter of list renames and page moves).
A page or a registry that can't be read refuses it, naming the file, with nothing written;
so does a folder whose pages can't all be listed (a folder in it that can't be read, a page's name on something that is no file), naming the folder ("Nothing was done to ~/alice/journal: not all of its pages can be read…"), as a page left out would keep a plain name the space then reads as its own.
A folder of another name in the Private that can't be listed, or one below it, doesn't stop it, as none of its pages moves; a page's name on what is no file anywhere in the Private does, as the listing doesn't say whose folder it is in (`privateFolderPages`).
A stop after the pages and before the file leaves them meaning what they meant, and **Only me** again rewrites nothing more.
Then the file is written, as for a made space: the home is made at the first visit (`MakePrivateSpaceOp`, in `go/internal/spaces/spaceprivate.go`, beside `MakeSpaceOp` in `spaceops.go`).
Not for a viewer, who has no personal space offered, or a visitor.

### Using a private space

What holds in your personal space holds in each private one: it is in the **Private** module, a page there has no Discuss… and no Tell…, its pages are found by your searches alone, `in:private` finds them with the personal space's pages and `in:private/<name>` the one space's.
New page, New page here and a link to a missing page on one of its pages make the page in it.
Its uploads are kept in its folder (`~/<you>/<name>/_assets/`, served at `/spaces/~<you>/<name>/_assets/<file>` to you alone).
**Its task lists are its own**, kept in its folder (`~/<you>/<name>/_tasks/`) and named `private/<name>/<list>`, to you alone: `[[tasks: list=todo]]` on its pages names its own `todo`, and your personal space's is `private/todo` there; **Create the list** under an embed of a list not there makes it in the space, and an assistant's `create_task_list` with `space` `private/<name>`; its tasks are yours as your private tasks are (no assignee, no followers, in My tasks, `me` to you); New list… offers it as **For** (`private:<name>`); the Inbox and notes stay in the personal space.
Sharing it carries its lists along with its pages (Sharing a private space).
Its guide is `~/<you>/<name>/AGENTS.md`, yours, for your assistant. Its pages are given the wiki's guide and the space's own, not the personal space's, whose folder lies beside it (`guideFolders` in `go/internal/mcp/mcpguides.go`), and yours is given to no one else and to no connection that doesn't see the guide's page.
A guide belongs to its space as a made space's does: it pulls in only pages of its own private space (Guides in a space), so a guide of the personal space pulls in none of a private space's pages, nor a private space's guide any of another's or the personal space's (`SamePlace` in `go/internal/access/access.go`).
Its title is changed under **Manage…** on **Spaces**, beside **Share…** and **Remove**; there is no member list to manage, no Archive and no Listed.
Its history is your personal space's: Changes and a page's history show it to you as they show the rest of your folder.

### Sharing a private space

In format 4 (each space its own repository) the space's folder is renamed with its repository instead of its pages and lists being moved, its history going along (A space's repository renamed whole), no link on its pages becoming plain text and none listed; what follows here is a wiki kept whole.

**Share…** under Manage… moves a private space out into a made space: it asks for the new space's name (the private space's name to begin with), a title (its title) and who else is in it, each with a role, as **With others** on Make a space does, the box completing names alike, then asks the move's question with who will see its pages (Moving a page to another space, below), worked out from the list as typed, before anything is written; a name in it that is no user or group refuses rather than shares.
The question also names the private space's own task lists, with their tasks counted ("The task lists #reading, #todo of Journal go along: 3 tasks, each with its comments and history."), and a yes stands for those lists and tasks: a task or list come or gone since asks again.
**Its links that the made space's members couldn't all follow become plain text, asked first**: the question names them as written, judged as the move judges them (What a move does to links), under the settings with the made space in as though made, before its file is written ("Links on them to pages not everyone in Journal sees become plain text: [[missing]]."; up to eight, each cut after 60 characters, then "and 3 more"), and a yes stands for every one of them (its facts list them all).
The move writes as their words just the links the question listed: a link put or taken since, or one the made space's settings judge otherwise, refuses it, nothing moved ("Nothing was moved: links on the pages would become plain text that the question didn't list. Ask again."; `sharePlain`, `movePlainYes`, `TestPlainLinksShareAsksThem`, `TestPlainLinksShareMoveBound`).
**Yes, do it** makes the space, its file first, you owning it, moves the folder (`~/<you>/journal` → `journal`) as Move folder… moves one, links following where every reader sees the new place and the uploads its pages show copied (the uploads stay in the private space's folder too, which stays as a folder of your Private), then moves each of its task lists into the made space as Make shared… moves a list (`MoveListTo`: each task with its comments, history and files, its history saying `shared` by you, you owning the list), and takes the private space's file away last, once its task folder holds nothing (`SharePrivateOp` in `go/internal/spaces/spaceops.go`).
**It is one request, and the order is the safe one by access**: a space's file is taken up only once the request that wrote it ends, so no one sees the made space before its pages are in (but a change waits for the requests running at most `DrainWait`, 10 s: a move running longer shows its members the space part moved, pages you said yes to), and the private file goes only once the pages are out; Share… holds the pages' lock throughout, so no one writes a page meanwhile.
Until the request ends (at most `DrainWait`, 10 s), other requests still see no space of that name, so its pages are found by nobody, not even an admin, and a link moved to them leads nowhere for that while.
What can't move is refused before the question, so before the file is written: a task file of the private space that can't be read (named), or, where it has lists, one of yours a list's move reads (its task folder named), its task folder or `lists/` a link, a task's files that something in the made space's folder is in the way of, tasks in no list of it or a list folder its registry doesn't name (made by hand), a connection not given the new space, a guide in the folder (`AGENTS.md`, `CLAUDE.md`), which would steer every member's assistant, refused naming it with "move or delete it first", an upload that can't be copied.
A stop after the move leaves a private space without pages, its lists and its file still yours alone (the error says the pages moved, names the lists left, or its task file that can't be read, and why it stopped where that names only your own things; every stop's cause is in the log); a list a task came into or left after the yes stays so too, its new task unseen; then: Make shared… of each list with the made space, then Remove, which closes nothing then; never a page in two spaces, and each list wholly on one side.
A stop between the file and the move leaves the made space you own empty, its name taken; nothing guesses it back: you end it, or Remove the private space and Move folder… its folder into it, asked as any move.
The name is asked against the made spaces' names: a taken one says "taken", as on Make a space, and counts as a wrong try as there.
A move that writes nothing after the file (git can't say what is uncommitted) leaves nothing: the made space's file this Share… wrote is taken away again, with its line in `.zone/spaces.log` as its making had.
Any other file of the folder that is no page, nor an upload a page shows, stays in your personal folder.
Its home, where it still holds what Zonewiki wrote for the private space, becomes a made space's home (who sees its pages); one you changed is left as you wrote it.
Links follow exactly as Move folder… of the folder into the made space makes them follow: the move asks who is in the new space under the settings with its file in (`LatestSettings`, the mover put under them), though the request's own settings don't hold it yet (`TestSharePrivateRepointsTheLinksOfThoseWhoSeeTheSpace`).
Links on its pages to the rest of your Private stay as written and lead to no page for the others, as the dialog says; no personal page is copied, and your personal task lists stay in Private.
A plain list name on its pages meant the private space's list and means the made space's after, the same list (the move of the pages writes `private/<space>/<list>` in it for a moment, the list's move writes the plain name back); `private/<space>/<list>` on your other pages follows to `<name>/<list>`, as Make shared… re-points one.
The made space's members read in its history the lists' moves as they read a personal list's Make shared… with a space ("Change tasks"), and the tasks as they are, their history and comments within; nothing of the commits made while the lists were yours alone (`TestSharePrivateShowsTheListsPastAsMakeSharedDoes`).
Offered to its user alone, under Only you, only to who may make a made space; refused without it, and another user's is a space that isn't there (404), as in sharing mode.

### Making a space private

In format 4 (each space its own repository) the space's folder is renamed with its repository instead of its pages and lists being moved, its history going along (A space's repository renamed whole).
What follows on how the pages, the lists and the private space's file move one after the other, and what a stop in between leaves, is a wiki kept whole's under `spaces/`, and ends with this section and its part Make private again; who is offered it, what refuses it and what the ended space's file says hold in format 4 too.

**Make private** under Manage… of a made space is done while its member list is one entry, you, owning: not with a group, `everyone` or `admins` in it, even one that takes in only you.
It is offered to every owner of the space who may make a private space, while it would be refused too, so the refusal says what is in the way and what to do ("The shed can be made private only while you alone are in it, named in its member list as its owner, not through a group, everyone or admins: first change its Members to alice:owns alone."; "You have a private space shed already, and The shed would become one of that name: remove that one under Only you, and rename or move its folder in your Private, first."); never for the main space or one named `index`, nor to who doesn't own it (`OffersMakePrivate`).
It keeps the space's name and title: asked as a move, it moves the folder into yours (`journal` → `~/<you>/journal`) by the folder move, links following.
Where the move would write a link as its words, the question names it as Share…'s does, and the move writes just those it listed (`makePrivateMoveChecked`, `movePlainYes`); a link written with its space (`[[/ops/y]]`) stays as written, as any move leaves it (`TestPlainLinksMakePrivateAsksThem`).
The list is asked again as stored, under its file's lock, held until the space is ended: an owner who added someone since the question refuses it, and nothing moves; nobody is added while the pages move.
**Its task lists go along** into the private space, each as a list's move goes (`MoveListTo`: what names it follows, each task with its comments and history and its files), under the task lock taken for each list (lock order the page lock → the space's file → `TaskFiles.Lock` → the private space's file; each list's move its own commit, "Move list #todo to the private space shed"): a task that comes from the made space is no one's to do or follow there, its assignee and followers taken off, and no `shared` line is added (`moveListTasks`); a list's owners go too, and the space's `general` becomes a list of the private space called `general`, which Share… of the private space carries into the space it makes as any list, its space's owners' there (The list general in `docs/spec/tasks.md`).
The question names the lists and counts their tasks ("Its task lists #later, #todo go along: 4 tasks, each with its comments and history. No one is assigned to them or follows them there."), and its yes stands for that space, those lists and their tasks' ids: a task added to or gone from a list since refuses that list's move ("#todo has changed since you said yes").
A file in the space's folder that is no page and git doesn't keep as it is, one of its uploads (`_assets/`) too, refuses it before the question, nothing moved, (`makePrivateUnkept`, `TestMakePrivateRefusesAnUploadGitDoesntKeep`): its end would delete it, uploads and all, as nothing restores them; with git off, any upload refuses it.
The same holds for any file the history doesn't keep as it is (`storage.Unkept`: not in its newest version, untracked or ignored, or changed since; any, where the wiki keeps no history or it can't say): in a folder the page listing never enters (`_notes/`, `.x/`), a file that is no page, a part that can't be read: "Nothing was changed: garden/ holds files that aren't pages and aren't kept in the history, which this would delete. Ask an admin to move or remove them on the server (its log names them), then try again.", the files named only in the log; an admin is told "… which this would delete. The server's log names them: move or remove them on the server, then try again." (`endUnkeptRefused`).
What is left of the folder after its pages goes in one commit, all or none (`RemovePlaceFolder`: one landing of removals, each resting on the entry as the store listed it): where the store couldn't list all of it (a folder it can't look at or list, a link on the way, an inner repository's `.git`), or where something lies at exactly that folder that no store keeps (format 4: `PlaceLeftRefused`; one in another case, `Barn/` beside `barn`, is none of the space's; Make private is refused so before its question), nothing is deleted, "Nothing was deleted: what is in garden couldn't all be read, so it can't be deleted whole. Try again, or ask whoever runs this wiki to look at its folder.", and where something in it changed meanwhile nothing is deleted either ("Nothing was deleted: something in garden changed while it was being deleted. Try again.", a conflict); a removal stopped part way leaves the folder as it was (`TestAPlaceFolderRemovalStoppedPartWayLeavesItWhole`).
The end checks again under the space's file's lock, which refuses only for such a file written in meanwhile, and then says the pages moved, as a conflict: "Its pages are in ~/alice/garden, but garden/ holds files that aren't pages and aren't kept in the history, so the space isn't removed. Ask an admin to move or remove them on the server (its log names them); then Make private again finishes it." (to an admin: "… The server's log names them: move or remove them on the server, and Make private again finishes it."; `TestMakePrivatesEndRechecksItsUploads`), with why the lists' moves stopped, as the other answers after the move say it (`unkeptStopped`).
Any other refusal of the end after the pages moved, a Not Found too, is a conflict that says they moved and why it stopped (`endMadePrivate`).
What the space's task folder holds is read strictly before the question (`makePrivateTasks`, `OwnerHolds`), and these refuse it with nothing moved: a task file or `lists.json` of the space that can't be read, or one of yours that a list's move reads, naming it; tasks in no list ("The shed has 2 tasks in no list"); a list folder its `lists.json` doesn't name; a task whose files can't go with it.
The task folder of the private space it would make must hold nothing either (read strictly too): a private space of that name you removed keeps its lists and tasks there, closed, and any list, task, list folder or archive left refuses it ("your Private still has the task lists of a private space shed you removed, kept in its folder. Make the space shed again under Make a space with Only me to bring them back, move the pages of the space you are making private into it, then choose Make private again, which takes its task lists along.": removed again it would leave its folder, which refuses Make private too; beside a space with no pages left, Make private again carries the lists into the private space there), and anything there that can't be read or isn't what Zonewiki writes (a file where a list's folder goes) refuses it naming it, before a list's move would stop on it after the pages moved.
The made space is then ended, once its task folder holds nothing (read strictly again), closed for good (A space closed in `docs/spec/users.md`): its name stays taken, its history is kept and read by you; what no page took along (its uploads too) is deleted with it, kept in git, its `_tasks/` kept; only once the end's checks pass (`planSpaceEnd`), so a refusal deletes nothing.
Former members see none of the lists or their tasks from the request on: they are in your private space, which no one else's owners include; their follows of a list end with its move (`listFollowsMoved`), and their pins name a list of the ended space, which shows nothing.
Its file says `ended = private` (any other word there but yes, no or `erased` makes the file one that can't be read), and, in format 4, `repo = ` the first commit of the space's repository as `.zone/repos` names it (none where its store had no folder yet, or a folder with no repository; read only beside `ended = private`), and such a space is never reopened nor changed, by anyone, an admin or an import too, its list staying you alone, so its pages' past stays yours. Its name stays taken, for everyone and for good, but for one exception: **Share…** of your private space of that name takes it back where the ended file names you alone, owning, and its `repo` is the first commit `.zone/repos` names for your private space, so that it is the same repository, and that repository is there, in the private space's own folder (no link) with its `.git`, which may itself be a link or another repository put there by hand: only who writes in the wiki's folder on the host can do that, and it isn't looked into (A space's repository renamed whole, `shareTakesBack`); the file is then written anew as Share… writes a made file, no line of the ended one kept, its line in `.zone/spaces.log` saying it restored with whom it added and a new title, which **Manage…**'s changes show. Every other Share… of the name asks for another name, as does one where the ended file, `.zone/repos` or your private space's line on it can't be read, or the ended file has no `repo` (one written before it was kept). After an export and import no retired name can be taken back: the import keeps neither `repo` nor the repositories' first commits.
The names of its lists stay hidden in commit messages from who doesn't see the private space, those of lists made in it since too, and from everyone once it is removed (`spaceListNames`, How a group's list is kept in `docs/spec/tasks.md`).
The private space's file is written after the pages move and before the lists do, with the space's title (`MakePrivateOp`, `moveIntoPrivate` in `go/internal/spaces/spacemakeprivate.go`).
**A stop never ends a space that still holds a list or a task**, one written in after Make private found the space empty neither, as long as it is there when the end counts once more (that count refuses it, `endEmptyMadePrivate`; a task written after it, before the end is in force, closes with the space for good, as one written in the instant of End closes with it): the space stays, yours alone, and the words name the lists left ("Its pages are in spaces/~/alice/shed, but The shed still holds #later, #todo, yours alone as before, so it isn't removed: Make private again finishes it."), with why the move stopped where that is a refusal; a stop at the file moves no list.
A space with no lists whose file can't be written is ended as before, leaving the pages a folder of Private, which **Only me** makes the space of; a stop before the end leaves the space too, empty, and says Make private again finishes it.
A stop partway through the move leaves some pages in each folder, all still yours alone: Move folder… the one in your Private back into the space, then Make private again.
Where the space holds pages, a private space of that name refuses it with what is in the way; a folder of that name in your Private that holds pages refuses it (as does a link, a file, or a folder that can't be looked at there); one that holds only files (the uploads Share… left there; in format 4 refused as any folder there) becomes the private space's folder again, its files kept, a page or upload of a name already there refused or numbered by the move, never written over.
Not for the main space or an archived one, not in sharing mode; to anyone not in the space, an admin too, it answers as a space that isn't there.

#### Make private again

**Make private again finishes one that stopped**, after the pages moved, after the private space's file was written, partway through the lists, or before the end: it takes the steps not yet taken, as what is on disk tells (`makePrivateAgain`), and keeps no mark of its own.
It does so where the space holds no pages, you are its one owning entry, and your Private holds the private space of its name (its file there and read), or a folder of its name holding pages and no private space's file at all.
The second is a wiki kept whole's under `spaces/` alone: elsewhere the folder is renamed whole and a start finishes it, so no stop leaves one, and a folder of your Private with no file is no space's, made by hand or left by a private space you removed.
Make private refuses it before the question, nothing written, whatever lists its pages name (`TestMakePrivateAgainRefusesAFolderNoSpaceKeeps`).
In format 4 no store says what is in it, so an empty one, a file, a link or a place that can't be looked at refuses it too, and you can't move it yourself: "What lies at ~/alice/shed on the server belongs to no space or can't be read, so you can't move it here: whoever runs the server has to move it first." (`PlaceOnDisk`, `TestMakePrivateOverARemovedPrivateSpaceIsRefused`).
In the SQLite store, which holds its pages, **Only me** makes it a private space again: "There is a folder ~/alice/shed that belongs to no space, so no one sees its pages: make it your private space with Only me under Make a space first, then you can move them."
It is said only to you, of your own Private.
The file is written where it isn't there (with the space's title, as the first time), then the lists still in the space move as above, then the space ends once its task folder holds nothing.
It asks anew, saying what is there already and naming the lists still to go ("Make The shed private? It holds no pages, and your private space The shed is in your Private already, where you alone see it. Its task lists #later, #todo go into it: 3 tasks, each with its comments and history. No one is assigned to them or follows them there. The space is removed for good, never to be restored: its history stays with you alone, and no one can take its name again, not even you."; with no file: "spaces/~/alice/shed is in your Private already, where you alone see it: it becomes your private space The shed."); its yes stands for that space, those lists and their tasks' ids, so the yes to another space of the same title doesn't answer it, nor does the first question's.
Nothing tells a stop from a made space with no pages beside a private space of yours of its name: Make private of that space too moves its lists into that private space, as its question says, its pages and title unchanged.
Where the file is there, the private space's lists are its own, those moved already too; a list of a name both have refuses it before anything moves ("Nothing more was made private: your private space The shed has a list #todo, and so has the space. Rename one of them, and Make private again finishes it."): two lists are never merged; so does a list folder there that no list of it names, named as a folder.
(A list's move writes both registries before the tasks, so one cut off in between leaves the list named in the private space or in neither, never in both, its tasks in the made space in a list it doesn't name, which refuses it as tasks in no list.)
Where the file isn't there, no list has moved yet, and the private space's task folder must hold nothing, as the first time.
Nor does anything tell a stop after the pages (under `spaces/`) from a folder of your own of the name (or a removed private space's pages): a plain list name on its pages meant the made space's list in the first, your personal list in the second, which **Only me** would write as `private/<list>`.
So where a plain name on those pages names a personal list of yours and no list going into the space, it refuses before the question, naming those lists, nothing written (`makePrivateResumeHers`, by the same scan as Only me's: `keepPlainListsFind`; a page that can't be read refuses, naming it): "Nothing was made private: pages in spaces/~/alice/shed name your own task lists #errands by their plain names, which in a private space name its own lists. Write each as private/ and its name on those pages (private/errands), or first make spaces/~/alice/shed a private space with Only me under Make a space, which keeps them pointing at your lists; then Make private again carries the space's lists into it."
**Only me** of the name isn't refused by the made space of that name (it checks your own private spaces alone), and Make private again then finds the private space's file there.
Where no such name is, it goes on as above: a plain name of a list going into the space stays and then shows that list.
A folder that is a link, a file or one that can't be looked at, or a private space's file that can't be read, refuses it as before.

### A private space removed

**Remove** under Manage… takes the private space's file away and nothing else: its folder and pages stay, a folder of your personal space, still yours alone.
It asks first ("Journal will be a folder of Private again; its pages stay").
Its task lists close with it, and the question names them and counts their open tasks, and the tasks in no list beside them or alone ("Its 1 task in no list (1 open task) closes with it: …"; "Its task lists #errands, #reading (3 open tasks) close with it: no one sees them while it is removed, and they stay in its folder. Make the space journal again under Make a space with Only me to bring them back as they were.").
While it is removed they are no one's: not in My tasks, the task app, search, an embed, the task API or your assistant's tools, and nothing is written into them (no list made there, no undo of a change to them); their files stay as they were, with their history.
Only the links in their tasks follow a page renamed or moved meanwhile, as a closed space's do (`landTheirs`, over `EveryTaskFile`, which finds the space's task folder though its file is gone: `closedPrivateOwners`), so the tasks Only me brings back still lead to the page; a task file that can't be read is left as it lies.
A task written in the instant Remove takes its file away, before the settings change, still goes in, and closes and comes back with the others, as at End.
Its pages are deleted as pages are; making the space again with the same name adopts the folder again, and its lists come back with the same tasks, ids and history.

How it is done: the door holds the page lock (`WithPagesLocked`), as every door that makes a list does (New list…, the task API, the embed's button, `create_task_list`), so no list is made while it runs.
`RemovePrivateSpaceOp` reads what the space's task folder holds strictly (`OwnerHolds`) under the task files' lock, and the question's yes is a digest of the question with the lists and the count in it and of the space's name, so a yes given for another state, or for another private space of the same title, asks again; what can't be read (a registry, `lists/`, a task file, `_tasks` or the space's folder a link) refuses Remove naming it, never "no lists".
Still under that lock it takes the file away; the change is put in effect after (`TakeSpacesNow`), and until the swap a request already running refuses to write the space's tasks too (`MayWriteTasksAt` asks the change waiting: `UnderBoth`).
The space's task files' history stays in your Private, seen by you (and an assistant given Private) alone, as it was.

### Where private spaces appear

**The Private pill opens a menu once you have a private space besides the personal one**, as the Spaces pill does: **Private** (the personal space's home) first, then the private spaces by title, with a find field once there are more than ten; without one it goes to `/private`.
**Spaces** lists them under **Only you**, each with its title, its name where the two differ, and Manage…; **Listed spaces** never shows one.
**An admin sees as little of a private space as of a personal space**: none on an admin's Spaces, Users or anywhere else, and no setting forbids them.
Search's **Where** offers **🔒 Private** (every private space of yours) and **🔒 title** for each one besides the personal space.
Move folder…, Move to space… on a page, Import and the For of a new page offer each private space where they offer the personal one, by its title with 🔒.
In sharing mode the Private pill opens no menu and no private space's title is named around the page; the page still shows its own space's mark.
An assistant's instructions name the personal space's folder and each other private space's beside it ("~/alice/home/, ~/alice/journal/ only this user"), as does its refusal of a page under `~/` that isn't yours: to you alone, and only over a connection given your Private (Who sees a page in `docs/spec/mcp.md`); its answers say of a page in any of them what they say of one in the personal space; no tool makes, shares or removes a private space.

## Moving a page to another space

A page changes readers only by moving to another space: a rename, Move to space…, Move to wiki, Move folder…, an assistant's `rename_page`.
One rule holds for all of them.

| Rule | |
|------|--|
| Who may | whoever writes in the space the page leaves and in the one it enters |
| Asked first | always, with who will see the page and who no longer will |
| Seen afterwards | by the space it left, as a delete is |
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
The two spaces are kept in different repositories (in format 4 every two are: `place.SpaceStores`), so a move is two commits, one in each, both marked with one `Zone-Move` trailer that pairs the names: first the space it enters gains the page ("Move the page <new> in from another space", a folder's "Move the folder <new>/ in from another space"; its uploads copied along, the links beside it re-pointed), then the space it left loses it ("Move the page <old> to another space"); each names only its own repository's names, so neither tells where the page went, and neither carries the mover's summary or source (A change across several repositories in `docs/spec/rendering.md`).
A move stopped between the two (a kill, a failed commit) is finished at Zonewiki's next start, which takes the old copy away (`FinishSequences`).
Neither commit is undone alone, which would leave the page in both spaces or in neither: Changes offers no **Undo** on either, and an undo asked of one is refused by its trailer ("rename it back instead"; What can be undone in `docs/spec/rendering.md`).
Where the old copy changed meanwhile, or a write beside it failed, it stays at its old name and the move answers so ("its old copy is still at the old name"); where taking it away failed otherwise, or noting that the gain landed failed with the old copy noted as waiting, the answer says the next start takes it away; where that note can't be read back, it says whether the old copy is taken away can't be told, to check after the next start.
The browser's Rename…, Move folder… and Move to wiki say it too, a line above the moved page or folder in fixed words (`?old_copy=left|pending&old_at=`, `oldCopyNote`), the old name only to one who sees that place, not in sharing mode.
While such an old copy waits for the next start, a move of a page, a folder or a space's pages out of that repository is refused before anything is written, as it would move the old copy too and the page land twice: "Nothing was moved: an earlier move out of there finishes at Zonewiki's next start. Do it again after that start." (`sequenceWaits` in `go/internal/store/intent.go`); only a part that takes files away holds a repository back, never one that only gains. An old copy kept as changed or beside a failed write (left) holds back only a move that would take it away or move it, as the page would be in two places; other pages of that repository move, and so does a move that only edits it (a link in it re-pointed). The refusal names the copy (one of the move's own files, so its mover sees it) and says why it was kept: as changed, "Nothing was moved: it would move the old copy at “dev/a” an earlier move left behind as it changed meanwhile, so the page would be in two places. Remove that old copy (Zonewiki's next start then clears the earlier move), or ask an admin to clear the earlier move."; beside a failed write, where the old copy may be the only one of a file, "… left behind as its new copy didn't land whole, so the old one may be the only copy of a file. Check that the new copy has everything, its uploads too, before you remove the old one (…), or ask an admin to clear the earlier move." The browser's dialogs say these without the name (`refused=left|notwhole`).
Each start judges such a left loss again and clears it, logged, once none of its old copies is there any more (also behind a part left before it, which nothing after it lands past: clearing lands nothing; not where its repository is no longer the wiki's or its files no longer in it, nor where one can't be read); an admin who has looked may also remove its entry in `.zone/sequences/` (What is in .zone/ in `docs/spec/deployment.md`). Where the moves still to finish can't be read, "Nothing was moved: whether an earlier move out of there is finished can't be told. Do it again after Zonewiki's next start.", never read as none. Inside that repository a rename or move of such an old copy is refused in the same words (`landWaits`), so the page can't end up at two names; deleting it alone goes: the next start counts each deleted copy in place and takes the rest of that loss's copies away where they read as recorded; an old copy edited meanwhile leaves that loss (its copies kept, holding back only moves of them, as above).
In a space's own repository, its `.gitignore` is the repository's, not the space's: it doesn't count when asking whether the space holds anything, and its end leaves it (`place.StoreKeeps`).
A space's name in its own repository's commits is spelled as that repository's (a private space's `~/alice/journal`), so it never reads as another's.
A move refused at its landing because a file it writes changed meanwhile goes back to its dialog (rename, Move folder…, Move to wiki), which says so ("Nothing was moved: a page or a file the move writes was changed meanwhile. Move it again."): the door sends a code from a fixed list (`refused=changed`), never words, and the dialog ignores any other.
A note filed into a space kept in another repository (Move to wiki) moves as a page does: the space it enters says "Move the page … in from another space", the note's own repository "Move the page … to another space", the note's name in its own repository's commit alone, and Changes says no "Promote" for it; filed within its own repository it is one commit, "Promote … to …", as before.
A note appended to a page of another space (Append to page, `file_note` with a page) is the note's move there, under one repository or several: asked first in the move's words (who will see it, who no longer will, the files it copies), refused as a move is where the uploads it shows can't be copied or either repository keeps no history, the uploads it shows copied into the space's as Move to wiki copies them; within one place it asks nothing.
Into a space kept in another repository it lands as a move does: the page's repository says "Append a note to …" (the page, never the note), the note's "Append the note … to a page of another space" (the note, never the page); a stop between the two has the section on the page and the note still there, and the next start takes the note away; a note changed meanwhile is left, the append made and its answer naming the old copy. Within one repository it is one commit, "Append … to …", as before.
**A page's history doesn't cross spaces**, when a page or folder moves.
Its versions up to the move stay in the history of the space it left, under its old name, for that space's members;
in the space it entered its history starts with the move, so nobody there reads what was written or removed before.
The question says so ("its earlier versions stay with Dev").
Sharing a private space and making a space private are no such move: the space's repository is renamed whole (A space's repository renamed whole), and its history goes with it.

### A space's repository renamed whole

In format 4, **Share…** of a private space and **Make private** of a made space rename the space's folder with its repository (`~/alice/garden` ↔ `garden`), so its history, its Deleted Pages, its uploads and its task files go along as they are, and nothing is copied (`renameSpace` in `go/internal/spaces/spacemove.go`).
The space keeps its name: Share… asks none (its form has no name field), and its title and member list are asked as before.
Share…'s question adds that its files, earlier versions and Deleted Pages go along, so the new members will see those too, an upload no page shows among them ("Its files, earlier versions and Deleted Pages go along: they will see those too."), and names your connections kept from your private pages that will see the space ("Your connections Claude, kept from your private pages, will see it too.").
A private space of a name Make private ended is refused as taken but where Share… takes the name back (Making a space private), judged before the question and again under the settings lock before the intent; tasks in no list refuse Share… as before.
What the yes was to is asked again under the same locks, before anything is written: a task or list added or gone since, or another connection that will see the space, asks the question anew with what is there now, so nobody is shown a task it didn't count, and a task file that can't be read then refuses it (`shareAskedStill`, `TestShareAsksAnewWhereItsYesNoLongerHolds`).
What would stop the move once the folder is renamed is refused before anything is written (`SpaceRepoMoves`): `.zone/repos` can't be read, or still names the new place though nothing is there (a folder moved away by hand: put it back, or take the line off), a last-change table of an earlier space is left at the new place (move it away; the refusal names both where both are left), the space's folder holds no `.git` while git keeps a history, or it holds one that `.zone/repos` doesn't name.
While a move is open, stopped or running, its two places are taken for everyone (`keyHeld`): no space is made there by **Make a space**, **Only me**, another **Share…**, `zonewiki space add` (with `--existing-folder` too) or `zonewiki space adopt`; its own user's **Share…**, **Make private** or **Remove** says that the space is being shared or made private, and the next start finishes it.
The finish judges the spaces' files before it moves anything (`spaceFilesJudged`): where a file written by hand meanwhile makes the new place someone else's space, or the made space no longer its user's alone, or where the private space to share is gone, nothing is moved, the move stays open, and the log says at each start what an admin can do.
A move whose files are written already isn't judged again, as the space's members may have changed them since.
The list an open Share… is to write follows its people as a space's own does (`rewriteMoveEntries`): a user removed or a group ended is taken out, a group renamed is carried, and while an intent can't be read no user and no group is made, and **Share…**, **Make private** and **Remove** are refused, the server's log naming the intent; a user can still be removed, as the next one of the name isn't made before the list lets go of it.
Where the one who asked is no user any more, or was removed since, nothing is moved.
The operation writes its intent first, in `.zone/sequences/<id>/intent.json` (kind `space`), under the page lock, the task files' lock, the settings file's lock and `CommitMu` (in that order, the one order every writer takes them in); then renames the folder, writes the spaces' files (the made file with its one line in `.zone/spaces.log`, the private file taken away; for Make private the private file written and the made file ended), carries the task files' mark and the repository's line in `.zone/repos`, and swaps the settings in effect, all before any lock is let go.
Then, in the space's own repository, one commit by you ("Share this space", "Make this space private") points its pages' and tasks' own addresses of the space at its new place and sets its lists' owners (Share…: you, for each list the private space had, its tasks shared by you; Make private: none, its tasks no one's to do or follow).
Then the links elsewhere follow as a move's do (What a move does to links): only in places whose readers all see the new place (your own private spaces; the made space's members' where every reader is one), in a commit of Zonewiki's per place; an upload's absolute address (`/uploads/garden/x.png`, or the older `/spaces/garden/_assets/x.png`) and a list's address (`[[tasks: list=garden/todo]]`, `/tasks?list=garden/todo`, `private/garden/todo`) follow with them, each written as that place writes it; everywhere else they keep the old address.
Watches of its pages and follows of its lists go with it for who still sees it there; anyone else's are let go.
While the rename runs, a reader of the old place finds no page, never another's; a write in the space, or one that would make a store under either name, is refused, nothing written: "A space this change writes in is being shared or made private right now: nothing was written. Try again in a moment." (`pagefiles.SpaceMoving`).
A stop after the intent is finished by the next start, before it serves anyone, from the step it reached (`FinishSpaceMove`): the rename and the spaces' files, then the space's own commit, then the links elsewhere; the intent is removed only once nothing was left, so a link it couldn't write (a file that can't be read, a landing refused) keeps it, and the next start tries again.
While an entry's `intent.json` in `.zone/sequences/` is damaged so that it may be such a rename (it can't be read, or names none of the kinds of a change landed in parts), every write in the wiki is refused, nothing written, as which spaces it holds back can't be told (`openSpaceIntents`); the start goes on and keeps it, logged and on the admin page, until an admin mends or removes it.
Old commit messages that name the old place are shown as Zonewiki's words to whoever doesn't see it, the space's new members too, as any commit's are (one made by hand reads as written to its members), and a move's earlier pairing in `.zone/moves` that names it reads as no pair.

**In a wiki kept whole in the SQLite store** (The SQLite store in `docs/spec/deployment.md`) there is no folder to rename, and the same operation, with the same intent, locks and stages, moves the space's entries instead: every page, upload (shown on a page or not), list, task file and comment under the old place goes to its name under the new one in one version by you ("Move ~/alice/garden/ to garden/"), all or none (`moveSpaceEntries` in `go/internal/store/spacerename.go`).
With the version the store records that it moved the space, and between which two names (a boundary, the table `space_moves`): `SpacePast` in `go/internal/store/spacepast.go` reads from the boundaries which versions at a name are the space's now there, and which an earlier one's.
A run of the move after a stop asks the entries first: while the old name still holds some they are moved; where it holds none, the move is done if the newest boundary naming the old name is this move, and refused, the intent kept, if the new name holds something no boundary explains.
With `ZONE_SYNC=off` a power cut can leave that: this move and the one before it lost, the intent kept.
The log then names the way out, for an admin who knows that the pages are this space's: stop Zonewiki, remove `.zone/sequences/<id>`, start it again, and where the pages then lie in no space make the private space of that name again (it takes what lies there), or put the files in `.zone/spaces/` right.

- **The past stays at the old place**: a version says where a page was, and isn't rewritten.
  Share…'s question says so ("Their earlier versions stay with …") and that the files go ("Its files go along, also those no page shows: they will see those too.").
  The new members read each page from the move on; you alone still read the earlier versions and Deleted Pages of the private space, at their old addresses and without Restore (`SeesOwnPast` in `go/internal/access/access.go`).
  After Make private the past is the ended space's, which you alone read.
- **A name made private isn't taken back**: no repository proves that the private space is the one that was ended, so Share… of it is refused as taken, and the question says so: "no one can take its name again, not even you".
- **A space with nothing in it**, never written to or emptied since, moves the same way, under an intent (`SpaceMoveNeedsIntent`), so a stop at any stage is finished by the next start, the links to it, the watches and the follows carried.
  Its version has a boundary and no files: Changes doesn't list it, and no page has it in its history.
  The boundary alone takes the made space's name for good, should its file be deleted by hand (`SpaceMovedAt`, asked where a name is given out; boundaries that can't be read take every name).
  On git a space never written to has no folder to rename: its spaces' files are written alone, with no intent.
- **A stop** leaves everything at one place or the other, and the next start finishes it, moving the entries at the stage "files" again should a power cut have lost their version (`ZONE_SYNC=off`).
  A database that is busy is asked three times; refused still, or by anything else after the intent, the space keeps its pages where they were and takes no write until the next start finishes the move.

### A space's folder deleted for good

The store's part of deleting a space for good (`go/internal/store/spaceerase.go`); no page, command or tool does it yet; in the SQLite store there is no folder, and its rows go instead (below).
Its intent is a space's (`.zone/sequences/<id>/intent.json`, kind `space`) of the direction `erase`: the space's key, its owner, the made space Make private ended it from (its half), its lists' names and the folders an adopt of its key replaced.
It is written only where the space's folder is there, on the list `.zone/repos`, or, for a space never written in, where there is neither folder nor line.
Refused, nothing written, is also a link at the space's place or above it, a `.git` that is a link or a file (the history it leads to would stay; the refusal names where it is), a `.git` that borrows from another repository, as a clone of it is refused, a space in whose folder another one on the list has its history or borrows objects (its `.git` a link or a file leading there, or its alternates or theirs; that one would lose its history), another disk or folder mounted at the space's folder or anywhere below it (its files would be deleted too: unmount it first; asked again before the rename and before the bytes go), and anything that can't be told, such as a folder that can't be read.
Off Linux a mount is told by its device; where the system can't tell even that (neither Linux nor macOS), a space with a folder in it isn't deleted.
Once it is written the space is certain to go; every step may run again, from whatever stage a stop left:

| Stage | What is done then |
|---|---|
| (start) | the space's folder is renamed with its `.git` into the intent's own (`.zone/sequences/<id>/space`), its line taken off `.zone/repos`, its table in `.zone/last-change/` removed (`EraseSpaceStore`), and its repository forgotten, so a new space of the name starts fresh (`DropSpaceRepo`) |
| `gone` | nothing of it is at its place; what other places keep of it goes |
| `clean` | the folder `space` is deleted, a link in it and never what it leads to (`EraseSpaceBytes`; in the SQLite store what its rows held, below), then the intent |

- **Until the intent is removed** a write in the space or its half (in the SQLite store also at the private name a half's space went to), a store made there, and a move or another deletion naming either is refused, nothing written: "A space this change writes in is being deleted for good: nothing was written."
  An older Zonewiki can't read the intent and refuses every write.
- **A rename that fails** (another file system, a folder not writable) with nothing else done takes the intent back: the space is as it was.
- **A folder at the space's place again** (put back from a backup) is never touched: every step refuses, the intent is kept, and the admin page says so until that folder is moved out of the wiki's.
- **A folder put by hand at the place of a space never written in**, isn't taken either: `.zone/repos` doesn't name it.
  That holds without a history too (git not installed or turned off), where it has a cost: a folder that Zonewiki shows as the space but never listed, as it was put there by hand, can't be deleted for good until the list names it.
- **Something that can't be deleted** keeps the intent, for the next run. A folder `space` whose `intent.json` is lost is kept too, said in the log at each start.

**In a wiki kept whole in the SQLite store** the first step deletes the space's rows, all or none (`eraseSpaceEntries` in `go/internal/store/spaceeraserows.go`, `EraseSpace` in `go/internal/sqlitestore/erase.go`):

- **Whose a version is** is read from the recorded moves (`SpacePast`), never from a name alone: a space shared and made private again has its past at both names, and an earlier space's past may lie at a private name used again.
  A half whose private space is nowhere any more is deleted with the past of the space it went to.
  Which versions they are is worked out once, before the intent, and kept in it (`past`); every run deletes those alone, so none made later goes, nor an earlier space's when a stop runs the step again.
- **What an earlier space left at a private name stays** where another space lay there between: versions of a private space removed and made again under its name, from before a shared space was made private there and left, aren't deleted with it, and its user alone still reads them.
- **Pages, uploads and tasks** of the space go, with every version's changes in them and the texts nothing else holds.
- **Another space's history stays as it was**, but for its pages that crossed: one moved into the deleted space reads as deleted where it was, with its last text, and one moved out of it as new where it went.
  A version that changed both spaces keeps who made it and when, but says "Change files" in place of its message, source and co-writers: those may tell of the deleted space, and who wasn't in it read Zonewiki's words for them until then.
- **A version that held nothing else** is kept without author, email and message, as the database counts its versions, and no list of versions shows it; so are the space's own moves, whose record goes.
- **Refused, nothing written**, is what can't be told exactly: recorded moves that can't be read, two moves away from a name with none back between them (one was lost in a power cut, or the name was given again), a half whose private space is a space still or went on to another name, a half something was written in since, a deletion whose intent doesn't say its versions, and one whose recorded moves aren't as the intent says.
- **Something changed at its place since**, and a deletion whose intent says no newest version where there are some, or one not made yet, are refused in the same transaction.
- **What the rows held** is cleared out of the database's files at the stage `clean` (`EraseSpaceBytes`, `ClearErased` in `go/internal/sqlitestore/erasebytes.go`): the rows are deleted once more first, as a power cut may have lost that since the stage was noted; then the database is written anew from its rows (SQLite's `VACUUM`), and the log (`wiki.db-wal`) written into it and cut to nothing, both synced whatever `ZONE_SYNC` says.
  SQLite's `secure_delete` wouldn't do: it leaves copies of rows on pages they were moved away from.
  A reader or another process that holds the log is waited for; where that doesn't end, or the disk is full, it is an error, the database is as it was and the intent stays, never said to be done.
  It takes room for the whole database twice more: in the log beside it, and in a file without a name, readable to Zonewiki's user alone, in SQLite's folder for temporary files (`SQLITE_TMPDIR`, `TMPDIR`, else `/var/tmp`), gone when it ends or is killed.
  What the disks themselves keep of blocks freed or written over, and copies or backups of the files, aren't reached.

### What a move does to links

A move or rename re-points the links to the page on every page and in every task whose readers all see where the page is now, and on no others.
A rename inside the main space is followed in every personal space and in each space whose members all see the main space; a move into a space, in that space and in its members' personal spaces.
On pages of the space it left, and wherever a reader doesn't see its new place, a link to it keeps the old name and reads as a link to a page that isn't there, for everyone alike; restored, the page answers them again.
So no page's text names a space its readers may not see.
**A moved page's own wikilinks into the space it left** (`[[plan]]`, `[[plan|the plan]]`, `![[x]]`) become `[[/dev/plan|plan]]` where every reader of its new place sees the target's space (`seenFrom` in `go/internal/pages/repointlinks.go`: the same space, or one whose members they all are, `WithinIn`; the main space judged as any); elsewhere each becomes its words as plain text (`plan`, `the plan`; an embed its words too, without the `!`), escaped so it shows as the link's words did and makes no link with the text around it (`plainLabel`).
A target space that can't be told (its file unreadable, ended, a removed user's) counts as not seen: plain text, never its name.
The move asks first wherever it writes a link as plain text, its question listing them (What the question says in `docs/spec/users.md`), also where the page stays with the same people; its yes is bound to those links, so one typed between the question and the yes asks again, nothing written; Share… and Make private list them in their own question, whose yes stands for them, where they move pages one by one (in format 4 they rename the space whole and write no link plain).
A note appended to a page of another space writes its links the same way, asked first the same way (Append to page, `file_note`).
**A moved page's own relative links into the space it left** (inline, in angle brackets, a reference definition's or a raw-HTML link's) become `/page/<old>` where every reader of its new place sees that space; elsewhere they lead to no page, and one that as written would open a page of its new space (`../plan.md` moved from `dev/notes/p` to `ops/notes/p`, where `ops/plan` is) gets a `../` more until it climbs above that space's top (`../../plan.md`; `refusedAt`, `TestRebasedHrefSameDepthIntoPartlyUnseenSpaceKeptRefused`).
**A moved page's plain list names** (`[[tasks: list=todo]]`, the list of the space it leaves) **become that list's address** (`dev/todo`) only where every reader of its new place sees the space it left; elsewhere they stay plain (A group's uploads in `docs/spec/users.md`).
An assistant's connection given less to see re-points only where it sees, a guide's links only for who may write the guide, and nothing is written where no one reads.

**The mover's commit holds only the move and the links beside the page**: the page where it was and where it went, and the re-pointed links in the place it is in now that the mover writes.
The links anywhere else, the mover's own personal space included, are committed right after as Zonewiki's (`Re-point links to <new>`; `Re-point the links to a moved page` in a space kept in another repository than `<new>`'s, which names nothing there), one commit per space, shown only to who sees that space.
So no commit holds files of a space only some of its readers see because of a link: what an undo or Changes tells anyone never depends on whether a page they don't see linked to the page (Who commits the links in `editor.md`).
What others left unsaved on a page whose links follow is committed first, in their own names; an unsaved text the move doesn't write stays as it lay.
Only the spaces the links follow into are read (`PartPages`): one of them that can't be read, its pages, its tasks or what is uncommitted there, keeps its links to the old name, and who sees it is told that links were left, or refused where its unsaved text can't be told; everyone else's move is done with nothing said (the log has it), and the rename of a space keeps its last step open until those links are mended.

**A watch follows the page only for who sees where it went**: a watcher who doesn't see its new place loses the watch, what they had seen of the page and their unread mentions on it, as under the old name it would lead nowhere and under the new it would name a space they aren't in (A watch follows its page in `navigation.md`).

### What a move takes along

A page that moves takes copies of the uploads it shows along, of those kept in the space it leaves only: the files stay there for the other pages that show them, and a file of any other space is not copied.
A folder's move moves its pages alone: the uploads they show are copied so, and any other file in the folder stays where it was.
Your private spaces count as one for it: a page moved between two of them copies nothing, as nobody else sees the files either way, and its links show what they showed; a page that leaves them takes along the uploads it shows of any of them, so a page of an adopted folder showing a file of the personal space takes it into the made space it moves to (`takesUploads`, `uploadLinks` in `go/internal/pages/moveuploads.go`).
A folder that holds a guide, or a page the mover may not move, doesn't move in part: the move is refused, naming what stops it.

**A moved page's relative links to uploads name the same file after the move** (`_assets/a.png` at a space's top, `../_assets/a.png` one folder down; Relative links to uploads in `docs/spec/rendering.md`).
Each is read with the page's old path and written for its new one, in every form the page view resolves: a link, an image, a reference's definition, and raw HTML's `src`, `href`, `poster` and `srcset` (`TakenText`, `movedUploadHref` in `go/internal/pages/movedhrefs.go`).

| The move | A relative link to a file of the space it leaves becomes |
|----------|--------------------------------------------------------|
| within the space | the link from the new folder (`../../_assets/a.png`); at the same depth it stays as written |
| to a space of other people | the link to the copy from the new folder (`_assets/a-2.png` where a different `a.png` is there) |
| between your private spaces, or to a file that isn't there where every reader of the new place sees the space it leaves | the file's address where it stays (`/uploads/~alice/a.png`), never a file of the same name in the new space |
| to a file that isn't there, elsewhere (into no one's place too) | the link as written: the address would name the space it leaves to readers who may not know it |

A link counts where the text has it, in an HTML comment too, as a link written out does (`UploadRefs`): the file is taken along, as the text names it to the new readers anyway.
A link that resolves to no upload of the page's space stays as written: one that climbs above the space, one into another folder's `_assets/`, one written with a backslash escape or a character reference (the page view doesn't resolve those either).
A page's rewritten text lands in the same landing as its rename, a folder's pages each with its own, so a move stopped part way leaves no page with links written for where it isn't.
A move's re-pointing of links to pages (`RebaseLinks`) leaves links into an `_assets/` folder as they are.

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
| Links | a wikilink is a path from the top of its page's space, and one from the wiki's top (`[[/dev/idea]]`, `[[/main/idea]]`) names a page of any space; a save leaves the page's links as written (Make it shared instead points the one link: A new page from a link); a link to a page of another space is marked with that space for who sees it, and for the others is what a link to a page that isn't there is, in the page, in `check_links` and in every list of broken links |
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
| The list `general` | each space's own, made when it is first needed: for a task whose list is deleted, a restored or an imported task; otherwise a list as any other, its space's owners' to manage |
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
| The wiki's (`wiki-guide`, the `AGENTS.md`/`CLAUDE.md` at the top of `main/`, and what they pull in) | admins | every signed-in user and their assistant |
| A space's (`<name>/AGENTS.md`, a folder's in it, and what they pull in) | its owners | its members |
| A folder's in the main space | the main space's owners | the main space's members |
| Your personal space's | you | your assistant |

**The wiki's guide is a place of its own, with a fixed list, as a personal space is**: everyone reads, admins write.
It is kept at the wiki's top, but who is in the main space says nothing about it: it is read when the main space is narrowed or off, and by a connection given only some spaces.
It is in no search result, list or history of someone outside the main space.
A guide pulls in only pages of its own place, and a page it pulls in is written by who writes the guide: else whoever writes the page would write the guide.
A guide, and a page it pulls in, is written, renamed, moved, deleted, or made by a rename or a move, only by who may write that guide.
**A space's guide is its owners'**: an assistant is given it for a page or folder of that space, and never for work elsewhere, and is told whose it is ("the guide of the space Recipes, written by its owners").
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
| one a space has or ever had, or a folder at the wiki's top has | taken, for good: its history is read under that path; but Share… takes back one Make private ended, for the same owner and repository (Making a space private) |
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
`main/` is made with a new wiki; any other space's repository is made when the space is first written to, not when it is made (a space nobody wrote to has no folder: its reads say there is nothing, never an error).
The settings decide which folders are spaces, never the folders: a folder with a `.git` is a space only where the space book lists it (a space's file, a user, a private space's file) and `.zone/repos` lists that repository; any other is no one's, and nothing runs git in it (A repository per space in `docs/spec/deployment.md`).
A space whose folder has lost its `.git` fails alone, saying why.
A space's repository is made by Zonewiki, and a person cannot give a `.git` of their own to a space by putting it there (`zonewiki space adopt` is the way: step 8, which checks the folder and reports what it would do, and so far runs as a dry run alone).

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
| `archived` | Its members read it alone, its owners still manage it; it is out of the **Spaces** pill (A space archived); never the main space's | `yes`/`no` | no |
| `listed` | Its name, title and owners are shown on Spaces to every user who isn't in it, while `listed-spaces` isn't `no` (A listed space); never the main space's | `yes`/`no` | no |
| `ended` | `yes`: it is closed, opened by nobody until it is reopened (A space closed); `private`: Make private ended it (Making a space private); `erased`: it was deleted for good and the file is all that is left, keeping its name taken: nothing else in it is read, and it is told to nobody, an admin neither (`Space.Erased`) | `yes`/`no`/`private`/`erased` | no |

A personal space has no file: it is there with its user.
A private space's file is `.zone/spaces/~<user>/<name>`, beside the made spaces' (A private space's file, below).
The main space's file is written when the wiki is made, and when it is named; **a main space whose file is missing or can't be read is no one's**, like any other, and never falls back to everyone.
A change to one space writes that file alone, so two owners' changes to two spaces never meet, and Zonewiki takes it up between requests without reading the other settings again.
A space is made file first, then its folder; a folder's move into it comes last, so a stop in between leaves a space without pages, never pages without their space.
Every change is a line of `.zone/spaces.log`: when, who, which space, the entries added, taken out and changed.
No page write, undo or push to the wiki's repository reaches these files.
They are part of a backup of `.zone/` and of `zonewiki export`; `zonewiki import` reads them as it reads any file from outside, and a wiki imported without them has its made spaces and its main space as no one's until an admin says who is in them (Backups and Moving a wiki in `docs/spec/deployment.md`).

| Command on the host | Does |
|---------------------|------|
| `zonewiki space list` | every space with its member list; with `--member bob`, the spaces a user is in |
| `zonewiki space add NAME +anna:owns +@family` | makes a space with those entries, at least one, one of them owning; with `--existing-folder`, on the folder of the name that has no space's file, where the wiki's store holds something in it (an empty folder is none to take, and on git none is: The commands in `docs/spec/users.md`) |
| `zonewiki space members NAME +bob:reads -anna` | changes its member list |
| `zonewiki space title NAME TEXT` | changes its title |

### A private space's file

`.zone/spaces/~<user>/<name>`, outside git, read and written as a made space's file is (the same reader, lock and format):

```ini
title = Journal
```

It holds `title`, a line with no control or direction character, the name where it has none, and `ended`, `yes` where the space is closed; any other key a space's file has is read as nothing: no member list, no `archived` or `listed`.
**A closed private space is read by nobody**, its user neither: its pages, their history, its uploads, tasks and lists are no one's through every door (`PrivateSpace` says no, so `PlaceOf` does, and `HistoryPlaceOf` by `PrivateShut`), as if it weren't there, while its repository and everything in it stay as they are.
Its name stays used (`PrivateKept`): Only me and Make private of the name are refused, a move left open that would go into it or share it stops, a message naming its pages stays hidden, and so do its lists' names where a made space has its name; `ended` taken out of the file gives all of it back.
Nothing in Zonewiki writes `ended` into a private space's file yet; an export and an import keep it (Who is in each space in `docs/spec/deployment.md`).
The ids of its tasks stay taken, so no import, restore, undo or new task gives one of them to another task, which it would share it with once opened again, and no file for a new task claims one (`IDsLocked` and `TakenLocked`, by `closedTaskSpaces`; A task keeps its id in `docs/spec/tasks.md`).
One that can't be read as a space's file (a key no space's file has, a section, an empty file, an `ended` that is neither yes nor no, `private` and `erased` among them) is no open space and its past is no one's either, as whether it is closed isn't known; it is said in the log and makes no space.
The same holds for one that is there but can't be looked at, and for a link (never followed), a folder or a device at its name.
Where the user's folder of these files, `~<you>`, can't be listed, or is a link or a file, that holds for all your private spaces, and your personal space stays as it is; a start that needs to know which of them are stores refuses, naming the folder (`storeListed`), and `zonewiki export` refuses over any of these (`TestNobodyReadsAClosedPrivateSpace`, `TestExportRefusesSpacesFilesItCantList`).
Only a file that isn't there is none, its past then its user's; a name no private space may have (a temporary file of a write, `index`, a capital) is no space's file, without a word.
Without a file that is read, its folder is no one's: the file names the space's repository, so its user sees none of its pages in a list, a search, Changes or by their address, nothing on disk is touched, and the file written again gives them back; the same goes for all of a user's when `.zone/spaces/` or their `~<user>/` can't be read (said in the log).
A private space is made by writing it and removed by taking it away; Share… takes it away after its folder has moved.
It is never a line of `.zone/spaces.log`, which is an admin's file on the host, and `zonewiki space list` doesn't show it.
It goes with `.zone/` into a backup and `zonewiki export`; `zonewiki import` writes it anew with its title alone, for a user of the imported settings only (Who is in each space in `docs/spec/deployment.md`).
It stays when its user is removed, as their folder does (The personal space, above).
**Private spaces change no stored format**: a wiki from before them has no `.zone/spaces/~<user>/`, nothing of its pages, tasks, indexes or watch files moves, and `.zone-format` stays as it is; an older Zonewiki skips the folder (no space's name starts with `~`) and reads the private spaces as folders of Private.

### Entries that name no one

Removing a user, or ending a group, takes its entries out of every space's list in the same operation, the last entry that owns too, which leaves that space without an owner.
Making a user or a group takes out first any entry that already names it, left by a change made by hand or a file from a backup: a new user or group is in no space by its name alone.
A user a welcome link or a sign-up makes is judged again as it is written, against the settings then (the link still there and its maker still an admin; sign-up still on, with the role and approval the file has now), so a change meanwhile takes in no one it wouldn't.
A group's rename carries its name in every list.
An entry that names no user and no group counts for no one, and one that can't be read (an unknown role, `everyone:owns`) is left out alone; both are listed on **Spaces** for an admin, and neither stops a start or opens anything.
A file that can't be read leaves its space as no one's and says so in the log and to an admin.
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
the reason a write is refused is said by one function, `WriteRefused`: the place's (a closed space, to who may reopen it, the wiki's guide, "you read it alone"), the account's (a visitor, a viewer) or the connection's (it only reads).
One refusal is said beside it: a task write at a private space whose file is gone, which its own user alone can reach, gets list making's words for a space that isn't there (`Place.goneSaid`, asked by `MayWriteTasksAt`).
Who writes at a place is who its member list takes in to write, as a member or an owner, not to read alone (`Writes`, `MayWriteTasksAt`), capped by the account and the connection.
A refusal reads the same for a space that isn't there, one the asker isn't in, and a page that isn't there.

### Member lists at the size of a company

The lists are read into lookups when they change, not per request: each user's groups with the groups those are part of, each group's people, each space's people with their roles, and each user's spaces.
A request asks them; nothing walks the users, the groups or the spaces to answer who sees a page.
`everyone` and `admins` stay words in them: no list is spread out to its people.
The spaces an asker is in are worked out once per request and shared by the **Spaces** pill, search's view and the task store.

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
This release doesn't move a wiki: a start refuses one in that layout that had users, and one whose move 0.8 began and didn't finish, saying to start it once with Zonewiki 0.8 (The move into spaces/ in `docs/spec/deployment.md`).
`private/` and `groups/` at the wiki's top, where Zonewiki 0.7 kept a user's and a group's pages, are main-space folders, on disk and in the history alike.
Addresses of the earlier layout answer as a page that isn't there.
A change of the settings that brings a wiki not named yet its first users while `private/` or `groups/` hold folders, or whose history has a user's commit, is refused, nothing written, saying both ways out (Naming a wiki in `docs/spec/deployment.md`).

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
| Private spaces | another user's private space through every route and tool, by its path, its upload address and `in:private/<name>`, answered as one that isn't there, the same for a name they do or don't have; its file holding `members`; its file unreadable; a connection without Private; a list's address `private/<name>/<list>` aimed at another's, answered as one of a space there is none of; Move folder… on its top; Share… and Make private asked as moves; an admin's Spaces and Users naming none |
