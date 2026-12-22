# Teams

Zonewiki works for one person, and just as well for a team sharing one wiki.
This page explains how several people use one wiki: signing in, private pages, spaces, groups and roles.
The second half is for admins: adding people, invite links, sign-up and a public wiki.

## Users

Each person who uses a wiki is a **user**, with their own user name and password.

- Their changes are saved in their name, so a page's history says who wrote what.
- An AI assistant they connect acts as them, and sees only what they see ([AI assistants](assistants.md)).
- They get private pages, notes and tasks that no one else sees (a viewer has none: [Roles](#roles)).

An admin adds the users ([For admins](#for-admins)).
A new wiki first asks for its first user's name and password: that user becomes the admin.

## Signing in

Open the wiki, type your user name or confirmed mail address and your **Password**, and click **Sign in**.

Once signed in, the round button with your initial at the top right opens your user menu ([Top actions](navigation.md#top-actions)).
Its **Settings** has the tabs **Assistant**, **Password**, **Notifications**, **Groups** and **Spaces** (and **Usage** for admins).

### Notifications

Zonewiki mails you only what you ask for, and only at an address you confirmed.
Open **Settings**, then the **Notifications** tab, tick what you want under **Mail me when**, and click **Save**:

- **Mentions**: someone mentions you (@name) on a page or in a task ([Mentioning someone](writing.md#mentioning-someone)), or wants you to see a page ([Telling someone about a page](writing.md#telling-someone-about-a-page)).
- **Tasks**: a task is given to you, or someone comments on a task you have, gave or follow ([News about your tasks](tasks.md#news-about-your-tasks)).
- **Each morning**: one mail with what is new on your tasks, the pages that mention you, the [pages you watch](history.md#watching-pages) that changed, and what is due today.
  A morning with nothing new sends nothing.

All are off until you tick them.
Every mail's last line leads back to this tab, where you turn it off.

### Your mail address

Your address is at the top of the **Notifications** tab.

1. Type your address and your password, and click **Save and send the link** (to change an address, click **Change…** first).
2. Open the link in the mail Zonewiki sent you, signed in as yourself, and click **Confirm**.
   The link works for a day; **Send the link again** sends a new one.

A new address replaces the old one at once, and waits for its own confirmation.
**Remove my address**, under **Change…**, stops all mail.

Some wikis, hosted ones mostly, require a confirmed address: until you have one, they open this tab with "Confirm your mail address to go on".
The full rules: [Mail addresses](../spec/users.md#mail-addresses).

### Changing your password

Open **Settings**, then the **Password** tab.
Type **Your password now**, then the new one twice (at least 8 characters), and click **Change password**.
You are signed out everywhere else, so this also ends a session someone else got hold of.
Assistants you connected stay connected; end those on the **Assistant** tab of **Settings**.

Forgot your password?
Where the wiki sends mail, click **Forgot your password?** under the sign-in form and type your user name or mail address.
Zonewiki mails a link to your confirmed address; it sets a new password once, within 24 hours.
Otherwise, ask an admin for a [reset link](#reset-links).

An account several people share has no **Password** tab ([A shared account](#a-shared-account)).

## Where a page lives decides who sees it

In Zonewiki the folder a page is in is the only thing that decides who sees it.
Not its tags, not its links, not its name.

| Where | Who sees and changes it | Mark |
|-------|-------------------------|------|
| `~/<you>/home/` | only you | 🔒 |
| `~/<you>/<name>/`, a private space of yours | only you | 🔒 and its title |
| `<name>/` | the people on the space's member list | 👥 and its title |
| anywhere else | whoever is in the main space: at first everyone ([The main space](#the-main-space)) | none while everyone is in it, else 👥 and its title |

To anyone who may not see a page, it isn't there: it's left out of search, lists, backlinks and history, and opening its address says there is no such page.
A link to it shows as plain words.
The line above a page's title says who reads and who writes it, after 🔒 or 👥; click a space's to open its home.
🔒 always means only you: a space of yours that others could join shows 👥 even while you are its only member.

> [!WARNING]
> Private means hidden inside Zonewiki, from other users and their assistants.
> It is not encrypted: whoever has the wiki's folder or its git repository on the server can read everything.

### Your private pages

**Private** in the module switcher (or `g p`) opens your private home, a page only you see.
**🔒 Private** at the start of a private page's breadcrumb lists all your private pages ([A folder's pages](navigation.md#a-folders-pages)).

To make a private page:

- Write a link on your private home or another private page, and click it: the new page is made in your private folder.
- Link to it by its path from any page, for example `[[/~/anna/home/diary]]`.
- File a note into your private folder ([Notes](notes.md)).

How links between private and shared pages work: [Links between private and shared pages](pages.md#links-between-private-and-shared-pages).
You may link to a private page from a shared page: you see a 🔒 after the link, everyone else sees plain text.

**Notes are always private** until you move them to the wiki.
Files you upload to a private page are private too.

### A space's pages

A folder `<name>/` is a space: only the people on its member list see and change it ([Spaces](#spaces)).
Each space you are in has a pill in the module switcher (`g g`) that opens its home page; with several, the pill says **Spaces** and opens a menu.

- To make a page in a space, link to it from one of the space's pages and click the link ([Links between private and shared pages](pages.md#links-between-private-and-shared-pages)).
- A space's pages say 👥, the space's title and who sees them above their title, such as **👥 Dev team: anna and bo see this page.** With more than three people it says how many (**👥 Dev team: 8 people see this page.**); hold the pointer over it for their names.
  Files you upload to them stay in the space.
- The space's title at the start of the breadcrumb lists its pages, with **New page here** and, on a folder, **Move folder…** ([Moving a page to more or fewer readers](#moving-a-page-to-more-or-fewer-readers)).

### Private tasks and lists

Tasks follow the same idea, by list rather than folder:

- A new task starts in your **Inbox**, which only you see.
  A task made in a task list on a shared page or a space's page goes to that space's list **general** instead ([Making tasks](tasks.md#making-tasks)).
- A list is private, a space's, or the main space's, as a page is: you choose with **For** when you make it.
- Moving a task into a shared list shares it, and Zonewiki asks first.
  A shared task can't be made private again.
- Assigning a task never changes who sees it ([Assigning tasks](tasks.md#assigning-tasks)).

[Lists](tasks.md#lists) has the details.

## Roles

Each user has a role:

| Role | Can |
|------|-----|
| admin | everything an editor can, plus manage users, every group and every space, and write the wiki's guide |
| editor | read the spaces they are in, write where a space lets them (a space may let them only read), and have private pages, notes and tasks (the default) |
| viewer | read the spaces they are in and change nothing, not even private pages or notes |

A viewer sees no Edit button, no Private or Notes, and no New task.
A viewer can still watch pages and get mail about them and about mentions (**Settings › Notifications**).
Someone who needs notes or tasks of their own should be an editor.

An admin is not a superuser:

- No one, not even an admin, sees another user's private pages, notes or tasks, or the pages of a space they aren't in.
- An admin manages every space without being in it; to read one, they must add themselves to its member list, which its members see.
- An admin owns a space only where its member list names them or `admins`.

## Spaces

A **space** is a folder `<name>/` with a member list: whoever is on it sees everything in it (pages, files, lists and history), and no one else does.
**Settings › Spaces** lists the spaces you are in, the main space first, each with its members and your role.

### Making a space

1. Under **Make a space**, choose who it is for: **With others** (the default) or **Only me** (a private space, below).
2. Give it a name (lowercase letters, digits and hyphens) and, if you like, a title.
   A few names, such as `main` or `home`, are Zonewiki's own; it says so when you try one.
3. Add who else is in it: type a user, a group (`@family`), `everyone` or `admins`, choose whether they read, write or own, and click **Add**.
   Matching names are offered as you type.
4. Click **Make the space**.

You own the new space, and Zonewiki opens its home page.
While the space has no other pages, its home offers **Import pages**, to bring notes from Obsidian, a DokuWiki or Markdown files into it ([Importing notes](importing.md)).
The name is the space's address for good, and can't be reused, even after the space is removed.
The one exception is a space you made private: sharing that same private space again gives it its old name back, as long as you were its only owner.
If Zonewiki can't tell that it is the same space, for example after an export and import, it says that the name is taken.
The title can change.

### Private spaces

A private space is a space of your own beside your private home, such as a journal or a job search.
Only you see it, nobody can be added to it, and an admin has no way into it.

- To make one, choose **Only me** under **Make a space**, give it a name and a title, and click **Make the space**.
  Its home page is `~/<you>/<name>/index`.
- A folder of that name in your Private stays there, with its pages; to bring them into the space, move the folder (**Move folder…**).
- It has task lists of its own, seen by you alone; on its pages `[[tasks: list=todo]]` means the space's own list `todo`.
- Once you have one, **Private** in the module switcher opens a menu of your private spaces.
- Viewers have no private spaces.

**Settings › Spaces** lists your private spaces under **Only you**, each with **Manage…** to change its title or **Remove** it.
Remove asks first, then turns the space back into a folder of your Private: its pages stay.
Its task lists close with it; making the space again with the same name brings them back as they were.
The full rules: [Private spaces](../spec/spaces.md#what-a-private-space-is).

#### Sharing a private space

When a private space is ready for others, turn it into a space with others:

1. Under its **Manage…**, click **Share…**.
2. Give its title and who else is in it, as under **Make a space**, and click **Share…**. It keeps its name.
3. Zonewiki says who will see its pages and which task lists go along; click **Yes, do it**.

The space, with its pages, uploads and task lists, becomes the space `<name>`, and you own it.
Its history goes along: the new members also see its earlier versions and deleted pages.
Links to it on your own pages follow, so do the addresses of its files and lists.
While it is being shared, a change in it is refused for a moment ("Try again in a moment").
Links on them to the rest of your Private lead nowhere for the others.
A guide in the folder (`AGENTS.md`, `CLAUDE.md`) would steer every member's assistant, so move or delete it first.

### Managing a space

If you own a space, **Manage…** beside it changes its **Members** and its **Title**.

- Each member is a user, a group (`@dev`), `everyone` or `admins`, with a role: reads, writes or owns (`everyone` never owns).
- **×** takes a member out; the box below adds one.
- Someone named twice gets the larger role: read by name and write through a group means they write.
- Changing who is in, or who only reads, asks first, naming whom it affects; click **Yes, do it**.
- A space always keeps an owner: name another before you take out the last one.
- Everyone in the space sees its latest member changes under **Manage…**: when, by whom, and what changed.
  So an admin who adds themselves is seen.

Admins manage every space, even ones they aren't in, without seeing its pages.

People who only read a space see all of it and change nothing:
no Edit, Rename…, Delete… or Restore on its pages, no **New** in its lists and no box to tick on its tasks.
They can still watch its pages, follow and pin its lists, be mentioned, and leave the space.

### Listing a space

A space is hidden from everyone outside it, even its name.
So that people can find a space on a topic instead of making a second one, its owners can list it:

To list it, tick **Listed** under **Manage…** and click **Save**.
Every user then sees its title, name and owners under **Listed spaces** on **Settings › Spaces**, and nothing else of it.

To join a listed space, click **Ask to join** in its row.
Its owners get a note on **Updates** (and a mail, if they turned on mail for mentions), and an owner who agrees adds you under **Manage…**.

You can ask once a day, and again once its members change.
An admin can turn listing off for the whole wiki (on the **Wiki** tab of the Admin page).

### Leaving a space

If the member list names you, **Leave…** takes you out, unless you are its last owner.
If you are in a space only through a group, `everyone` or `admins`, leave that instead, or ask its owners.

### Archiving a space

**Archive** under **Manage…** keeps a finished space for reading: nobody changes anything in it, not even its owners.

- Its members still read and search its pages, which say they are archived.
- It moves from the **Spaces** menu to **Archived** on **Settings › Spaces**, and isn't listed.
- Its owners can still change its members and title, and **Unarchive** it, which gives everyone their role back.

### Removing a space

**Remove…** under **Manage…** ends a space.

1. Choose what becomes of its pages: **Delete them**, or move them to a folder in another space you write in.
2. Zonewiki asks once more, saying who loses the pages, or who sees them where they go, and naming the task lists and open tasks that close with the space.
   If you move the pages, it also lists their links that become plain text or lead to no page there, because not everyone in that space sees the pages they lead to.

After that:

- Links to the moved pages in the space they go to follow them; links elsewhere keep the old address.
- The space's task lists and uploaded files stay closed with it: nobody sees them, not even its members.
- Its members find it under **Ended** on **Settings › Spaces**, with its **Changes** and **Deleted Pages**; nothing in it changes any more.
- Its name stays taken.
- An owner or an admin can bring it back ([Restoring a space](#restoring-a-space)).

If you are the only one in the space, keep in mind that an admin can restore it later and add members, who then read its pages' past.
To take its pages along for good instead, [make the space private](#making-a-space-private).
The full rules: [A space ended](../spec/spaces.md#a-space-ended).

### Making a space private

**Make private…** under **Manage…** turns a space you own into a private space of yours, with the same name and title.
It works only while the member list names you alone, as owner (not a group, `everyone` or `admins`); otherwise it says what to change first.

Zonewiki asks first, naming the task lists that move.
Then the space, with its pages, uploads, history and task lists, becomes your private space `<name>`, and the space ends.
Links to it on your own private pages follow; on pages others read they keep the old address, which leads them nowhere.
In the private space nobody else is assigned to or follows those tasks.

> [!WARNING]
> A space made private can't be restored, not even by an admin.
> Under **Ended** it says **closed for good by its owner: it can't be restored**.

The full rules: [Making a space private](../spec/spaces.md#making-a-space-private).

### Restoring a space

An owner of a removed space, or an admin, finds **Restore the space…** on its row under **Ended**.
Zonewiki asks first, naming who will see it again; then it is back as it was, with its members, lists and files.
Its pages don't come back by themselves: restore the ones you want from its **Deleted Pages**.
An assistant connection that had the space before doesn't get it back: change the connection.

### The main space

Everything in `main/` is the **main space**, called Wiki unless its owners give it another title.
At first everyone is in it (`everyone`) and the admins own it (`admins:owns`), so every user reads the shared pages.
Its owners change its member list with **Manage…** on **Settings › Spaces**, like any space's.

Taking `everyone` out narrows it, and Zonewiki asks first, naming who loses it.
People outside the main space don't see its pages, lists, history or uploads.
They still read the wiki's guide, and the wiki opens on their private home.
The main space can't be removed, and its last owner can't leave it.

## Groups

A **group** is a set of users with a name, such as `dev` or `q3-plan`, and nothing else: it has no folder, pages or lists of its own.
A space's member list can name a group (`@dev`), and then whoever is in the group is in that space, as people come and go.
A group can also be made of other groups.

### Seeing your groups

**Settings** in the user menu, then the **Groups** tab, opens the Groups page.
It lists the groups you are in or own: who is in each, its owners, and the spaces you are in that name it.

### Making a group

Every user except viewers can make a group, without waiting for an admin.

1. Under **Make a group**, type a name: lowercase letters, digits and hyphens, at most 40.
   `private`, `main`, `everyone`, `admins` and `shared` are taken.
2. Pick the other people: matching users are offered as you type.
3. Click **Make the group**.

You are in the group and own it, so you say who else is in it.
The group is in no space until a space's member list names it.
Two groups can't have the same name.

### Owning a group

An owner sees **Manage…** beside the group, with **People** and **Owners**.
Change them and click **Save**.

- Taking someone out asks first ("Yes, take out bob"): they leave the spaces they were in only through the group, at once.
- A group always keeps an owner: to step down, name another owner first.
- An owner doesn't have to be in the group.

### Leaving a group

Click **Leave…** beside a group, then **Leave dev**.
You leave the spaces you were in only through it, at once; its owners can put you back.

**Leave…** isn't offered:

- for a group you own: take yourself out under **Manage…**;
- for a group without owners (an admin's);
- for a group you are in only through another group.

### Renaming a group

Under **Manage…**, change **Name** and click **Rename**.
Every space that names the group names the new name instead, so its people stay where they were.
Nothing moves.
The old name is free afterwards, and a group made with it later is in none of those spaces.

### Ending a group

**Remove** at the foot of **Manage…** ends a group, and takes it off every space's member list.
The spaces' pages stay where they are, for their other members; a space the group alone owned is left without an owner.
Only an admin can remove a group that is part of another group.

### Groups made of groups

When two teams share something, an admin can make a larger group out of them instead of naming everyone twice.
Under **A group of groups** on the Groups page, type a name (say `product`) and the groups it includes (`dev`, `design`), and click **Make a group of groups**.
Whoever is in `dev` or `design` is then in `product` too, including anyone who joins a team later.

An admin changes what a group includes with **Everyone in** under its **Manage…**.
Taking a group out takes its people out of the spaces they were in only through the larger group.

## Moving a page to more or fewer readers

Because the folder decides who sees a page, moving a page is how you share it, or take it back.
You can move a page if you write both where it is and where it goes.

1. Choose **Move to space…** in the page's ⋯ menu (on a private page that can only go to the main space: **Make shared…**).
2. Pick a place; each says who will see the page and who no longer will.
3. Click **Move**.

The page moves with the files it shows.
Its links to them, images too, keep showing the same files from its new place, also when you only move it to another folder.
Links to it follow wherever all their readers see the new place: in the space it goes to, and on your and its members' private pages and tasks.
Other links, also in the space it left, keep the old name and lead nowhere, so nobody there learns where it went.
The page's own links to pages that not everyone in the new place sees become plain text, their words without the link (a relative markdown link stays, leading to no page): Zonewiki lists them in its question before it moves anything.

Renaming a page into another place works the same way, and asks **Yes, move it**.
So do **Move to wiki** for a note and **Move folder…** on a folder's page list, which moves all the folder's pages at once.

People left out keep the page's versions up to the move, and find it in **Deleted Pages** ([Deleted pages](history.md#deleted-pages)).
The full rules: [Who may move a page to another space](../spec/users.md#who-may-move-a-page-to-another-space).

## For admins

### The Admin page

**Admin** in the user menu opens the Admin page, which only admins see.
Its **Users** tab lists every user with their role and groups.
"MCP" beside a name means they have an assistant token; **Disabled** or **Waiting for approval** means they can't sign in.

In each row you can:

- change the **Role** and click **Save**;
- set their **Groups** (only groups there are; new groups are made on Groups) and click **Save**;
- open the **⋯** menu at the row's end to **Disable** them, **Reset password**, or **Remove…** them;
- **Enable** a disabled user, or **Approve** someone who signed up, with the button beside the menu.

You can't disable or remove yourself here, so you can't lock yourself out; another admin can.
You can change your own role, as long as another admin remains: a wiki always keeps one admin.

### The wiki's timezone

The Admin page's **Wiki** tab has the wiki's **Timezone**.
It decides when the wiki's day begins for everyone: what counts as due today in a mail or an assistant's answer, the times in a page's history, and when the morning mail goes out (from 7:00).

Type a name such as `Europe/Vienna` or pick one from the list, or click **Use this browser's** to take the one you are in, then **Save**.
The page shows what time it is in the wiki, so you see at once whether it is right.
Save the field empty to go back to the server's time.
The full rules are in [The wiki's timezone](../spec/users.md#the-wikis-timezone).

### Listed spaces

The **Wiki** tab also has **Owners may list a space**, on unless you turn it off.
Turned off, no space is shown to anyone outside it, and **Manage…** no longer offers **Listed**.
Turned on again, the spaces listed before are listed again.

### Usage

**Settings › Usage**, for admins, shows how much the wiki is used over the last 7 days, 30 days and 8 weeks:
people active, sign-ins, pages shown, searches, changes to pages and tasks, and what assistants changed and called.
**Last active** lists the last day each user used the wiki, themselves or through their assistant; **By day** has the counts per day.

Zonewiki counts how many, never what: no page, task or search words are kept, and of a user only the day.
The counts go back 8 weeks and are kept in `.zone/usage/`, outside the wiki's history.
Whoever runs the server can read the numbers (not the names).
What each count means: [What is counted](../spec/users.md#what-is-counted).

### Adding users

Add people with an invite link, or let them sign up themselves.
There is no field for typing someone else's password: you never know it.

### Invite links

Under **Invite someone**, type a user name, pick a role, and click **Make an invite link**.
Copy the link and send it any way you like: Zonewiki doesn't mail it, and shows it only once.

The link works once, within 7 days.
It opens a page that greets them by name and asks for a password twice; **Join** makes the account and signs them in.
Opening the link alone changes nothing, so a mail scanner can't use it up.

Open links are listed under **Open links**, with **Revoke** to take one back.
A new link for the same name replaces the old one.
A link stops working when the admin who made it is no longer an admin (made an editor, disabled or removed), and stays ended if they become admin again: make a new one then.

### Sign-up

Sign-up lets people ask for an account with their mail address.
Whoever runs the server turns it on and sets up mail ([Running Zonewiki yourself](self-hosting.md)).
When it's on, the login page links to it and the Users tab says so.

They type their address and click **Send the link**; the mail's link, valid 24 hours, asks for a user name and password (**Make my account**).
Three settings shape it:

- `signup-domains` takes only addresses at your domains;
- `signup-role` makes new accounts `viewer` (the default) or `editor`;
- `signup-approval = yes` holds each account until you click **Approve** on the Users tab.

To turn someone down, remove them.

### Reset links

Click **Reset password** in a user's **⋯** menu, **Copy** the link and send it to them; it works once, within 24 hours.
Setting a new password with it signs them out everywhere and ends their assistants' connections.
Where the wiki sends mail, users with a confirmed address can get a link themselves (**Forgot your password?**); a mailed link replaces one you made.

> [!NOTE]
> A reset link sets the password for whoever opens it, you included.
> So an admin could take over an account, but not unnoticed: the user's old password stops working.

### Disabling and removing users

**Disable**, in a user's **⋯** menu, stops someone signing in and stops their assistant's token; their pages and tasks stay as they are.
**Enable** undoes it.

**Remove…** asks first, then removes the account.
Their private pages, notes and tasks stay in `~/<name>/`, seen by no one; someone added again under that name gets them back.
Their open invite or reset link goes too.

Tasks still assigned to a disabled user or a viewer show under their name as "2 open tasks to hand on", linked to the list where you select them and **Assign…** them to someone else.

### A shared account

For a demo, or a screen in the office, several people sign in to one account with one password.
Mark it with `./run.sh user shared NAME`, so that none of them locks the others out:
the **Password** tab is gone from its **Settings**, and **Connect an assistant** offers no token to make or revoke.
You set its password and token with `./run.sh user passwd NAME` and `./run.sh user token NAME`.

Each assistant that signs in through the browser is still a connection of its own.
A shared account can be an editor or a viewer, never an admin, and the **Users** tab marks it **shared**.
`./run.sh user shared NAME --remove` makes it one person's account again.
The full rules: [Shared accounts](../spec/users.md#shared-accounts).

### Mail addresses

A user's mail address is used for task mails and to tell sign-ups apart.
Where the wiki sends mail, the **Users** tab has a field for it under each name: type the address and click **Save**.
Zonewiki mails that address a link; no other mail goes there until its owner confirms, and until then the row says **not confirmed yet**.
Users set their own the same way ([Your mail address](#your-mail-address)).
Sign-up records an address as confirmed, and so does `./run.sh user email`.
Without a confirmed address a user gets no mail.

### Who changes guides

Only admins change the wiki's guide, and only a space's owners change its guides ([Who may change guides](wiki-guide.md#who-may-change-guides)).

### Commands for self-hosting admins

If you run Zonewiki yourself, you can also manage users, groups and spaces from the server's command line: [The commands an admin uses](self-hosting.md#the-commands-an-admin-uses).

## A public wiki

A wiki can also be shown to people who aren't signed in, called **visitors**.
Whoever runs the server sets this where Zonewiki is started (in `.env`, or as an environment variable for the binary: [Where settings live](self-hosting.md#where-settings-live)), not an admin in the browser:

| `ZONE_PUBLIC` | Visitors can |
|---------------|--------------|
| unset or `off` | nothing: everyone signs in (the default) |
| `view` | read the shared pages, search them and see their history |
| `edit` | also edit pages, make new ones and tick checkboxes |

Visitors see only the main space, and only while `everyone` is in it: never tasks, notes, private pages or the pages of other spaces.
They can't upload, rename, delete or change a guide.
Their edits are saved as "anonymous".
A **Sign in** button at the top right lets users sign in as usual.

> [!WARNING]
> Everything shared is public then, with its whole history, and so is every uploaded file in the shared `_assets/` folder for whoever knows its name.
> Keep what isn't for everyone in private folders or spaces.
> A wiki strangers can edit should have a rate limit in the reverse proxy in front of it.
