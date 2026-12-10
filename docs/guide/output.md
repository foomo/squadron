# Output & Logging

Squadron separates what a command returns from how it reports progress and
from its internal logs:

| Stream    | Content                                                                 |
|-----------|-------------------------------------------------------------------------|
| stdout    | The command result only: rendered text or a single JSON document        |
| stderr    | Progress spinners and status lines (text format only)                   |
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
| `list`                                             | `[{"name", "units": [{"name", "tags", "chart", "priority", "builds", "bakes"}]}]` |
| `config`                                           | The merged config                                  |
| `schema`                                           | The JSON schema                                    |
| `template`, `diff`                                 | `{"output": "..."}`                                |
| `status`                                           | `[{"name", "revision", "status", "user", "branch", "commit", "squadron", "lastDeployed", "notes"}]` |
| `up`, `down`, `build`, `push`, `rollback`, `bake`  | `{"results": [{"name", "image", "status", "message", "size", "duration"}]}` |
| any command with `--output <path>`                 | `{"file": "<path>"}`                               |

Failures exit with code `1` and write `{"error": "...", "causes": [...]}`.

## Internal logs

Internal logs are discarded unless `--debug` streams them to stderr.
