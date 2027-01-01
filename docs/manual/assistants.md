# AI assistants

An AI assistant such as Claude can search, read and write your wiki and your tasks.
It works on your behalf: it sees and changes what you may, never more, and every change it makes is in the history, where you can undo it.

## Connect in five minutes

You connect and manage assistants on the **Assistant** tab of **Settings**: open the user menu (your initial at the foot of the sidebar, on a phone at the top right) and choose **Settings**.
The tab's page is called **Connect an assistant**.

At its top is the wiki's assistant address, with a copy button: your wiki's address followed by `/mcp`, such as `https://wiki.example.com/mcp` or `http://localhost:5080/mcp`.
Above it, if your wiki has one, is a link to [the wiki's guide](wiki-guide.md), which assistants follow, with when it last changed.

There are two ways to connect:

- **Sign in from the assistant.**
  Give the assistant the address; it opens your wiki in the browser, and you allow it.
- **A token.**
  Make a token on the **Assistant** tab and paste it into the assistant's settings.
  This works with any client, also a script or one that can't open a browser.

> [!NOTE]
> Claude.ai, the Claude apps and ChatGPT run on their makers' servers: they reach only a wiki that is on the internet over https ([HTTPS with a reverse proxy](self-hosting.md#https-with-a-reverse-proxy)).
> Claude Code runs on your computer and reaches any wiki your computer does, `http://localhost:5080` too.

### Claude.ai and the Claude desktop app

1. In Claude, open the settings for connectors and add a **custom connector**.
2. Give it a name, such as `Zonewiki`, and paste the wiki's assistant address.
3. Connect it.
   Your wiki opens in the browser, asking **Connect an assistant?**
   Sign in first if you aren't.
4. Choose what it may do and see (below), type your password, and click **Allow**.
   The page says **Connected** and sends you back to Claude.

A connector you add on claude.ai is there in the desktop and mobile apps too.

### Claude Code

In a terminal, run this with your wiki's assistant address:

```sh
claude mcp add --transport http zone https://wiki.example.com/mcp
claude mcp add --transport http zone http://localhost:5080/mcp     # a wiki on your own computer
```

Then start Claude Code, type `/mcp`, pick `zone` and sign in.
Your browser opens the same **Connect an assistant?** page; click **Allow** and go back to the terminal.

If whoever runs the wiki turned off connecting by signing in from the assistant (`mcp-oauth = no`), `claude mcp list` shows the wiki as needing authentication.
Then connect with a token (below); the **Assistant** tab shows the whole command.

### ChatGPT

On chatgpt.com (not in its apps):

1. Open **Plugins**, click **+** and **Add custom MCP server**.
   On a Business workspace only admins and owners can do this.
2. Give it a name, your wiki's assistant address (`https://wiki.example.com/mcp`) and **OAuth**, without a client ID or secret.
3. Tick the acknowledgment and click **Create**.
   ChatGPT opens the same **Connect an assistant?** page; sign in and click **Allow**.

Then ask it something that needs the wiki, such as "search my wiki for the roadmap".
OpenAI offers writing on its Business, Enterprise and Edu plans and reading on Pro; in a test on 28 November 2026 the free plan could connect and write too.

### Other MCP clients

Any assistant that supports remote MCP servers can connect.
In its settings, add an MCP server or connector with the assistant address (the HTTP transport, where it asks).
If it signs in through the browser, allow it as above; if not, use a token.

Zonewiki has been tested with Claude's apps, Claude Code, ChatGPT and opencode.
In opencode, add the wiki under `mcp` in `opencode.json` as `{"type": "remote", "url": "<address>"}`, then run `opencode mcp auth <name>` to sign in.
For other clients, see their own help.

### A token for any client

1. Open the **Assistant** tab of **Settings**.
2. Under **Your token**, click **Make a token…**, type your password and click **Make a token**.
3. Copy the token: it is shown only this once.
4. Give it to your assistant:
   - Claude Code: copy the whole command the page shows,
     `claude mcp add --transport http zone <address> --header "Authorization: Bearer <token>"`.
   - Any other client: add an MCP server with the HTTP transport, the address and the header `Authorization: Bearer <token>`.

You have one token.
Once it is made, **Manage…** beside it has two buttons: **Make a new token** replaces it, and the old one stops working; **Revoke the token** ends it.
Signing out or changing your password doesn't end a token, so keep it like a password.
Whoever runs the wiki can also make either token on the server: [`user token NAME`, with `--read` for the one that only reads](self-hosting.md#the-commands-an-admin-uses).

### A token that only reads

For an assistant or a script that should only search and read, such as a local model or a nightly job, click **Make a read-only token…** under **A token that only reads**, and give it to the client the same way.
It sees what you see and is refused anything that would write.
You can have both tokens at once; each is replaced and revoked on its own.

### When an assistant doesn't connect

Whoever runs the wiki can log each step of a connect: which assistant asked for what, and why the wiki refused it.

1. Turn the log on: `./run.sh config set oauth-log yes` (with the binary, `zonewiki config set oauth-log yes`).
   It takes effect within a second, without a restart.
2. Watch it with `./run.sh logs`, and connect the assistant again: each request is a line starting `oauth-log`.
3. Turn it off when you're done: `./run.sh config unset oauth-log`.

The log never holds a password, a token, a code or a cookie.
What each line holds: [Connecting with OAuth](../spec/mcp.md#connecting-with-oauth), under "The OAuth log".

## What an assistant may do

An assistant acts on behalf of the user who connected it: it sees and changes what you may, no more.
It never sees another user's private pages, and sees a space's pages only if you are in the space (see [Teams](teams.md)).
If you are a viewer, your assistant only reads.

Every change it makes is a commit in your name, marked as an assistant's, and you can undo it ([An assistant's changes](#an-assistants-changes)).

> [!WARNING]
> An assistant reads whatever you point it at, a mail or a web page too, and such text can carry instructions meant for it.
> Give writing access to assistants you trust, and look over what they changed now and then.

An assistant makes no [share links](teams.md#share-links) and can't revoke one.
It may write into a page that strangers read through one, and is then told "Strangers with a link read this page."
Before it moves a page to where a share link shows it, it has to confirm the move.

## Give a connection less

When you click **Allow**, you can give an assistant less than you have.
The **Connect an assistant?** page asks two questions:

| Question | Choices |
|----------|---------|
| **What may it do?** | **Read and change** (the default): it reads and changes what it may see, as far as you may. **Only read**: it searches and reads that, and changes nothing. |
| **What may it see?** | **All your spaces**, also ones you join later (the default), or **Only these spaces**: tick those it may see, each under its title. **Your private pages, notes and tasks** has a tick of its own: untick it to keep them out. |

What each choice means:

- **Only read**: it is refused anything that would write, and tells you what it would have written.
- **Your private pages, notes and tasks** unticked: it can't see your private pages, notes, private lists or Inbox, and a task it adds goes into a shared list.
- **All your spaces**: it reaches every space you are in, and those you join later.
- **Only these spaces**: it reaches the ticked ones and no other, even if you tick them all and join another later.
  For this assistant, any other space is like one you aren't in, and it writes only in ticked spaces you may write in.
  With no space ticked and your private pages unticked, it reads only the wiki's guide.

Use this for an assistant you are trying out, or one you want to keep away from your private notes.
**Allow** asks for your password, so a browser left signed in isn't enough to connect one.
You can change your answers later ([See, change and end connections](#see-change-and-end-connections)).

## See, change and end connections

The **Assistant** tab lists, under **Connections**, the assistants you allowed: the name each gave, where its answers go, what it **May** do ("Sees only: …" when you gave it less), since when, and when it was last used.

- **Change…** asks the two questions of **Allow** again.
  Pick what it may do and see, and click **Save**: it applies from the assistant's next call.
  Taking something away needs no password; giving more asks for it.
  The assistant's row then says it is saved.
  With **Only these spaces**, a space you have left comes back to the assistant when you rejoin it, unless you click **Save** here in the meantime.
- **End** refuses it from then on.
  It can ask again, and you decide again.

Disconnecting Zonewiki in the assistant ends the connection too, if the assistant tells Zonewiki; if it is still listed, click **End**.
A connection also ends after 90 days unused, or when you set a new password through a reset link.
If you change your password on the **Password** tab while a reset link for you is open, your connections end too: connect your assistants again.
The full rules: [Change what a connection may do and see](../spec/mcp.md#change-what-a-connection-may-do-and-see).

## An assistant's changes

Everything an assistant changes is a normal version in the history, in your name, with a mark that an assistant made it.
On **Changes**, such a row says **through Claude** (the name the assistant gave when you connected it), or just **assistant** when it used a token.
When it said where its text came from, the row says so too ("from https://…").
**See what it changed** on the **Assistant** tab opens them, and **its changes** beside a connection opens that one's.

- Under **Filter**, tick **Only by an assistant** to see just those changes; **By** narrows it to one person's, **Through** to one assistant's, and **Only text from outside** to what it wrote from a web page, a mail or a file.
- **Undo** on a row takes that change back whole.
- On the latest change of an assistant's run of work (its changes through one connection, close together), **Undo all N** takes the whole run back at once, after asking.

An undo is a change too, and can be undone.
More in [History and undo](history.md).

## What assistants can do

An assistant has a set of tools, which it picks by itself from what you ask.

| Area | It can |
|------|--------|
| Read and search | Search the wiki and the tasks, find every place exact text occurs, read a page or one section, list pages and folders, list tags and task lists, find broken links. |
| Write pages | Create a page, edit or append to one, find and replace across pages (showing a preview first), rename or move a page or folder with links following, delete a page. |
| Tasks | Find tasks by tag, list, person, status or date (what's on for you up to Friday, what is due before the 15th); add a task; change one (dates, tags, list, assignee, done, a comment); put tasks in order; make lists, private ones or in a space you write in, and rename lists and tags. |
| Notes | Write a note, find notes, file a note into the wiki or onto a page. |
| Files | Look at an uploaded image or text file, upload a file (one on its own disk too, if it can run commands), also an [HTML file](pages.md#html-files) with a chart or a report that a page then shows. |
| History | See recent changes or a page's versions, restore an old version or a deleted page, undo changes. |
| Watching | Watch a page or a folder for you, and tell you what changed on the pages you watch; tell someone, or a group you are in, about a page, when you ask. |
| Guides | Read [your guides](wiki-guide.md) before it writes, so it follows how your wiki is kept. |
| Zonewiki's own help | Look things up in Zonewiki's documentation. |

It can't delete tasks (it closes them as won't do, as you would), change settings or users, or do anything you can't do yourself.

### Things to ask

```text
What did I write down about the garden irrigation?
Summarise my notes from this week and file each into the right page.
Add a task for Anna to send the Q3 plan by Friday, in the team list.
Put the tasks of the move list in the order we just talked about.
Which of my #work tasks are overdue?
What's on my plate up to tomorrow?
Rename the page "Meeting notes" to "Meetings" and keep the links working.
What changed in the wiki since Monday?
Undo what you just did to the Q3 plan page.
```

When it looks something up elsewhere, in your mail or on the web, and finds a fact a wiki page lacks or gets wrong, it offers to add it, and writes only when you say yes.

## Ask your assistant about Zonewiki

Your assistant can read Zonewiki's documentation, this manual too.
Ask it how Zonewiki works, in your own words:

```text
How do I make a task repeat every two weeks?
How do I share a page with only my team's space?
Where do I make a token for a script?
```

It answers from the docs instead of guessing.

## Tell assistants how your wiki is kept

Write down where things go, which tags you use and what stays private on a page called `wiki-guide`: it is for everyone who writes in the wiki, and every assistant follows it from its next session.
An assistant can't change a shared guide itself: it proposes a change, and someone who may change the guide [confirms it in the browser](wiki-guide.md#when-an-assistant-changes-a-guide).
See [The wiki guide](wiki-guide.md).
