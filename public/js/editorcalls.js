// The page editor's calls that post no form: the tasks Make task makes and
// takes back, and Live changes' question. Each names the user the page was
// opened for, as every write of a page does (js/pagewrite.js); a save names
// them in its form, as editor_user (Whom a save is for in
// docs/spec/editor.md). It imports pagewrite.js alone, so a test runs it in
// Node (tests/test_editsync.py).
import { sendWrite, whyNot } from './pagewrite.js';

// pageHashUrl: /api/page-hash/<slug>.
export function editorCalls(pageHashUrl) {
  const postTasks = (url, body) => sendWrite(url, { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  return {
    makeTask: task => postTasks('/api/tasks', task),
    deleteTasks: ids => postTasks('/api/tasks/batch-delete', { ids }),
    hash: (query, { signal }) => sendWrite(`${pageHashUrl}?${new URLSearchParams(query)}`, { redirect: 'manual', signal }),
    leaving: () => sendWrite(`${pageHashUrl}?leaving=1`, { keepalive: true }),
  };
}

// Why a tasks call wasn't allowed (403, or 401: no one is signed in), in the
// server's words; '' for any other answer, or none.
export const notAllowed = async res => [401, 403].includes(res?.status) ? whyNot(res, 'Not allowed') : '';
