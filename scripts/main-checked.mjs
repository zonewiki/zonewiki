// Did main's run in Forgejo's CI pass every check on this commit already?
//
//   node scripts/main-checked.mjs CHECK SHA
//
// Prints that run's address and exits with 0 only when a finished run of
// ci.yml, for a push to main on exactly SHA, has a successful job for each
// check of the workflow's matrix, CHECK among them. Anything else, an answer
// it can't read too, prints nothing there, says why on stderr and exits with
// 1: the caller, scripts/ci-check.sh, then runs the check. It asks the server
// the runner itself uses (GITHUB_SERVER_URL), with the run's own token.
import { readFileSync } from "node:fs";

// Set to 0, node would send the token to a server with any certificate.
delete process.env.NODE_TLS_REJECT_UNAUTHORIZED;

const { GITHUB_SERVER_URL, GITHUB_REPOSITORY, CHECKS_TOKEN } = process.env;

// The matrix's checks, from the workflow itself, so a new one counts at once.
function matrixChecks() {
  const ci = readFileSync(new URL("../.forgejo/workflows/ci.yml", import.meta.url), "utf8");
  const lists = [...ci.matchAll(/^ +check: *(.*)$/gm)];
  const list = lists.length === 1 && /^\[(\w+(?:, \w+)*)\]$/.exec(lists[0][1]);
  if (!list) throw new Error("the matrix in ci.yml can't be read");
  return list[1].split(", ");
}

async function get(path) {
  const res = await fetch(`${GITHUB_SERVER_URL}/api/v1/repos/${GITHUB_REPOSITORY}/actions/${path}`, {
    headers: { Authorization: `token ${CHECKS_TOKEN}` },
    redirect: "error",
    signal: AbortSignal.timeout(30_000),
  });
  if (res.status !== 200) throw new Error(`Forgejo answered ${res.status} to actions/${path}`);
  return res.json();
}

// A run for a push to main on sha that has ended. It may have failed: the
// bench comes after the checks, and the jobs below say what passed. main is
// read from the push itself, as a tag can be named main too.
function isMainsRun(run, sha) {
  if (run.workflow_id !== "ci.yml" || run.commit_sha !== sha) return false;
  if (run.event !== "push" || run.trigger_event !== "push") return false;
  if (JSON.parse(run.event_payload).ref !== "refs/heads/main") return false;
  return run.status === "success" || run.status === "failure";
}

async function mainsRun(check, sha) {
  const checks = matrixChecks();
  if (!checks.includes(check)) throw new Error(`${check} is not in ci.yml's matrix`);
  const { workflow_runs: runs, total_count: total } = await get(`runs?head_sha=${sha}&limit=50`);
  if (runs.length !== total) throw new Error(`Forgejo listed ${runs.length} of ${total} runs`);
  for (const run of runs.filter((r) => isMainsRun(r, sha))) {
    const jobs = await get(`runs/${run.id}/jobs`);
    const passed = (name) => {
      const named = jobs.filter((job) => job.name === name);
      return named.length === 1 && named[0].run_id === run.id && named[0].status === "success";
    };
    if (checks.every(passed)) return run.html_url;
  }
  throw new Error(`no finished run for main on ${sha} has every check passed`);
}

try {
  const url = await mainsRun(...process.argv.slice(2));
  if (!url) throw new Error("the run has no address");
  console.log(url);
} catch (err) {
  console.error(`The checks run: ${err.message}.`);
  process.exitCode = 1;
}
