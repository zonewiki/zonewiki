// The page editor's calls that post no form: the tasks Make task makes and
// takes back, and Live changes' question. Each names the user the page was
// opened for in a header, as a save does in editor_user, and the server
// refuses one under another user's session (Whom a save is for in
// docs/spec/editor.md). Import-free, so a test runs it in Node
// (tests/test_editsync.py). names: that header, for the calls made
// elsewhere: the task app's dialog that makes Make task's tasks, the uploads,
// the editor's switch.

// user: whom the page was opened for, "" a visitor (#editor-user's value),
// null where the page doesn't say (then no one is named). pageHashUrl:
// /api/page-hash/<slug>.
export function editorCalls(user, pageHashUrl) {
  const names = user === null ? {} : { 'Zone-Editor-User': user };
  const postTasks = (url, body) => fetch(url, {
    method: 'POST', headers: { 'Content-Type': 'application/json', ...names }, body: JSON.stringify(body),
  });
  return {
    names,
    makeTask: task => postTasks('/api/tasks', task),
    deleteTasks: ids => postTasks('/api/tasks/batch-delete', { ids }),
    hash: (query, { signal }) => fetch(`${pageHashUrl}?${new URLSearchParams(query)}`, { method: 'POST', headers: names, redirect: 'manual', signal }),
    leaving: () => fetch(`${pageHashUrl}?leaving=1`, { method: 'POST', headers: names, keepalive: true }),
  };
}

// Why a tasks call wasn't allowed (403), in the server's words; '' for any
// other answer, or none.
export async function notAllowed(res) {
  if (res?.status !== 403) return '';
  return (await res.json().catch(() => null))?.error || 'Not allowed';
}
