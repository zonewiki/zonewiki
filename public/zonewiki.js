// ── Zonewiki ─────────────────────────────────────────────────────────────────────
// The entry module every page loads (templates/layout.html). The code lives
// in ES modules under js/, imported here; no build step, the browser loads
// them as they are. Each module wires up what it finds on the page.

import './js/forms.js';       // a submit only from a form where Zonewiki puts one (first: before any handler)
import './js/report.js';      // Report a problem…: the dialog, and the errors of the page's scripts it lists (before what may fail)
import './js/editcopy.js';    // copies of unsaved text, and what the browser's storage kept: another user's removed, all at Sign out (before any beforeunload handler, and before any that reads the storage)
import './js/chrome.js';      // a line said once leaves the address, the trail's record, a narrow breadcrumb, backlinks chip, side columns, module counts
import './js/updates.js';     // Updates: Mark all read for the mentions on pages
import './js/git.js';         // uncommitted changes badge, Commit buttons
import './js/search.js';      // search modal and preview, Notes filter, search highlights
import './js/actions.js';     // new note / page / task, action bar, sharing mode
import './js/pagemenu.js';    // the page's ⋯ menu and its dialogs
import './js/listsrow.js';    // the Tasks page's row of lists: More, its filter, dragging the pills
import './js/sidebar.js';     // collapsing the sidebar, opening it over the page
import './js/shortcuts.js';   // keyboard shortcuts
import './js/editor.js';      // the editor
import './js/page.js';        // the page view: checkboxes, task chips, tables
import './js/linkcard.js';    // a link's preview card in a page's text
import './js/discuss.js';     // Discuss…: a task about the page or a section; a page's linked tasks in their dialog
import './js/fold.js';        // folding sections
import './js/present.js';     // presentation mode
import './js/admin.js';       // the admin page: the Remove dialog, a Save that takes someone out of a group asks first
import './js/namepick.js';    // fields that take users or groups: those there are, as pills (Groups, the admin page)
import './js/rolepick.js';    // a space's member list: each entry with its role chosen (Spaces)
import './js/helptip.js';     // the "?" beside a label or heading: its text, on hover, click or key
import './js/copyline.js';    // lines to copy: their Copy buttons
import './js/notifications.js'; // Notifications: a box saved as it is ticked, a typed address not dropped without asking
import './js/assistant.js';   // Connect an assistant: a connection's Change… in a dialog, the password only to give more
import './js/importform.js';  // Import pages: the upload with its progress, a zip over upload-max refused before it is sent
import './tasks.js';           // tasks apps on the page

// Every module above has wired up what it found on the page: from here on
// a click or a key does what the code says, not what the plain HTML would
// (a dialog's form posted as it is). The browser tests wait for this
// before they act (tests/e2e/conftest.py); nothing else reads it.
document.documentElement.dataset.ready = '1';
