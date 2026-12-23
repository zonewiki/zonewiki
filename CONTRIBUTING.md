# Contributing to Zonewiki

Bug reports, questions and ideas are welcome in the issue tracker. Zonewiki is
small on purpose (see [Why Zonewiki](README.md#why-zonewiki)), so an idea may be
declined because it doesn't fit, not because it's a bad one.

## Reporting a bug

Open an issue with the **Bug report** template. It asks for:

- **Zonewiki's version**: press `?` in Zonewiki (the shortcuts dialog shows it at the
  bottom, e.g. `Zonewiki 0.5.0 · c28ec9e 2026-09-26 19:22`), or open
  `/api/version`.
- **How you run it**: the release binary, the prebuilt image, or a checkout
  (`run.sh` with Podman or Docker, or built from source); the OS; the
  browser, and whether it's a phone.
- **Steps to reproduce**, what you expected and what happened. A few lines of
  Markdown or a `[[tasks: …]]` line that shows the problem help most.
- **The server log** around the error if there was one (`./run.sh logs`, or
  what the binary printed).

Leave out passwords, MCP tokens and anything private from your
notes. To report a security problem, don't open a public issue: report it
privately, as [SECURITY.md](SECURITY.md) says.

## Suggesting a feature

Open an issue with the **Feature request** template and describe the problem
you want solved before the solution you have in mind. Check it against
Zonewiki's principles in [AGENTS.md](AGENTS.md#goals--principles): no database,
no build step, Markdown files as the source of truth, one process.

## Changing the code

Talk about a bigger change in an issue first, so no work gets lost on
something that won't be merged. Then:

1. Read [AGENTS.md](AGENTS.md): the constraints and conventions every change
   follows. Zonewiki is written by AI coding agents, and AGENTS.md is what they
   read too, so give it to yours.
2. Read the spec file for the area you change (`docs/spec/`), and update it
   in the same change, as well as the manual (`docs/manual/`) if users see
   the difference.
3. Add tests for the new behaviour; a bug fix comes with a test that fails
   without it.
4. Run the checks before you open a pull request. CI runs the same commands,
   but leaves out the guards (the tests that read the source), so only your
   own run has them:

   ```bash
   ./run.sh test     # unit and API tests
   ./run.sh e2e      # browser tests and the task logic tests
   ./run.sh leaks    # secret scan
   ```

5. Turn on the pre-commit hook once, so a commit containing a secret is
   refused: `git config core.hooksPath .githooks`.

Keep a pull request to one topic, with a commit message that says what
changes for the user. By contributing you agree that your work is released
under the [AGPL-3.0-or-later](LICENSE).
