# Output & Logging

Squadron separates what a command returns from how it reports progress and
from its internal logs:

| Stream    | Content                                                                 |
|-----------|-------------------------------------------------------------------------|
| stdout    | The command result only: rendered text or a single JSON document        |
| stderr    | Progress and status lines (text format only)                            |
| `--debug` | Internal logs on stderr: executed commands, subprocess output, task state changes |

## Output format

Select the format with `--format text|json` or the `SQUADRON_FORMAT`
environment variable. Without an explicit choice, squadron writes JSON when it
detects a coding agent through one of these environment variables and text
otherwise:

`CLAUDECODE`, `CURSOR_AGENT`, `GEMINI_CLI`, `CODEX_SANDBOX`, `OPENCODE`, `AGENT`

Pass `--format text` to force text output inside an agent.

In JSON format progress is not rendered and stdout holds exactly one document:

| Command                                            | JSON result                                        |
|----------------------------------------------------|----------------------------------------------------|
| `version`                                          | `{"version": "..."}`                               |
| `list`                                             | `[{"name", "units": [{"name", "tags", "chart", "priority", "builds", "bakes"}]}]`; unit fields beyond `name` only with the matching `--with-*` flag |
| `config`                                           | The merged config                                  |
| `schema`                                           | The JSON schema                                    |
| `template`                                         | `{"output": "..."}`                                |
| `diff`                                             | `{"output": "...", "unchanged": ["<unit>", ...]}`  |
| `status`                                           | `[{"name", "revision", "status", "user", "branch", "commit", "squadron", "lastDeployed", "notes"}]` |
| `up`, `down`, `build`, `push`, `rollback`, `bake`  | `{"results": [{"name", "image", "status", "message", "size", "duration"}]}` |
| any command with `--output <path>`                 | `{"file": "<path>"}`                               |

Failures exit with code `1` and write `{"error": "...", "causes": [...]}`.

## Text output

Commands that run tasks (`up`, `down`, `build`, `push`, `rollback`, `bake`)
render one row per task on stderr: name, image, and the duration aligned to
the right. On a terminal the rows update live; the live area is capped to the
terminal height. With `--debug`, with `CI` set, or when stderr is not a
terminal, squadron prints a plain line when each task starts and ends instead.
Failure messages are printed after all tasks finished.

- `push` also shows the transferred size of each image, if docker reports it.
- `bake` shows one row per bake target. With `--debug` or your own
  `--progress` argument, docker's progress output is shown instead.
- `diff` prints a unified diff of the changed manifests with a few context
  lines; pass `--full` for the complete manifests. Units without changes are
  listed with `± 0`.

## Internal logs

Internal logs are discarded unless `--debug` streams them to stderr. Set
`SQUADRON_SCOPE` to prefix every log line with a scope.
