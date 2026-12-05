# Agent Hangar

Agent Hangar keeps one person's AI coding agent setup the same on every machine they own. A single Go binary, `hangar`, links a library from a private git repository into Claude Code, Codex and Antigravity. It watches for edits and holds each one as a change until a person accepts it. A React dashboard is built into the binary.

## What we never give up

Every change keeps these true. [SECURITY.md](SECURITY.md) treats a break in any of them as a vulnerability.

1. **Nothing spreads without a person.** An edit reaches another machine's tools only after someone accepts it. Auto mode accepts passing edits, and it still holds back found files, imported skills and shared settings.
2. **The owner's files stay theirs.** Agent Hangar overwrites or deletes a file a machine already had only after it saves a copy to `backup.zip` and the owner chooses.
3. **Secrets stay on their machine.** Content the secret check flags is never pushed, including to `refs/hangar/`.
4. **Agents can't accept.** `accept`, `rollback` and `mode` need a person. The hook and the terminal check are guardrails for agents that follow instructions, so the messages they print stay plain and honest.
5. **Nothing hosted.** There is no account, no server and no telemetry. Each machine talks only to the owner's repository.
6. **Small.** The Go side has one dependency, a TOML parser. Ask before you add a dependency on either side.

## A note from Lavindeep

I want Agent Hangar to stay a tool one person can read end to end. Find the real constraint, then pick the smallest change that makes the correct behaviour unsurprising. Fight scope creep, and remove complexity rather than keep it because it is already here.

Treat this file as good defaults. What I ask for in a task wins over it.

## Terminology

- **You** are the agent reading this. **The owner** is the person whose machines run Agent Hangar. The code and its messages use that word.
- **Library**: the private repository, and each machine's clone of it.
- **Target**: one tool's config folder on one machine.
- **Change**: an edit or a found file that waits for a decision.
- **Found file**: a file a machine had before it joined.
- **Decisions**: accept, discard, keep (on that machine only) and roll back.

## Three ways to hurt the owner

1. **Running `hangar` against the real setup.** `hangar` works on `$HOME` and on `HANGAR_DIR`, which defaults to `agent-hangar` in the OS config folder. Run with the real values, it relinks the `~/.claude`, `~/.codex` and `~/.gemini` that you are running in, and pushes to the owner's repository. Always run it as a pretend machine: use `scripts/demo.sh`, or set `HOME` and `HANGAR_DIR` to temporary folders as the script's `d` wrapper does. Go tests do the same through `newWorld` in `internal/hangar/hangar_test.go`.
2. **Getting past the owner check.** When `accept`, `rollback` or `mode` refuses you, that is the product working. Test those paths through the engine in a Go test, or ask the owner to click. Leave the terminal check, the `CLAUDECODE` variable and the dashboard token alone.
3. **Stopping the owner's background program.** The owner's own `hangar serve` may hold `127.0.0.1:4747`, and its command line looks like yours. Start servers with `--port` (the demo uses 4801 and up), and stop only the PIDs you started. The demo writes them to `pids` in its folder.

## Hit every surface

The most common defect is a change that works where you tested it and is missing everywhere else. Before you call work done, walk this list and say which entries applied:

- **Both callers.** The command line (`cmd/hangar`) and the dashboard (`internal/server` and `web/`) call the same methods in `internal/hangar`. Put behaviour in the engine. When you add or change an action, decide for each caller whether it gets it.
- **Tools.** Claude Code, Codex and Antigravity keep files in different places (`internal/tools`). Only Claude Code has subagents. Codex runs only hooks that `config.toml` marks as trusted. Antigravity takes hooks from `hooks.json`, and shared settings exist only for Claude Code and Codex. Each tool needs a decision, even if the decision is "not supported".
- **Operating systems.** Linux, macOS and Windows differ in links (Windows needs Developer Mode), the background program (a systemd user unit, a launch agent, a Run entry) and paths. CI runs the Go tests on all three. Only Linux runs it daily.
- **Contract.** `internal/api/types.go` and `web/src/api/types.ts` describe the same JSON. Change both, and update `web/src/api/mock.ts` so `pnpm dev` still works.
- **Reverse states.** Every decision has a way back: accept and roll back, keep and offer again, discard and `backup.zip`. A new decision needs its undo.
- **Other machines.** A decision made on one machine is carried out on another at its next sync, which can be days later. Think about a machine that is off.
- **Docs.** Check whether the change makes the README, `docs/`, `SECURITY.md` or the `hangar help` text in `cmd/hangar/main.go` wrong. A visible dashboard change may need new `docs/*.png` screenshots.

## Verifying

- `make test` runs `go vet`, `go test` and the dashboard type check. CI also runs `gofmt -l .` and `pnpm build`. Run all four before you push.
- For an engine fix, add one test in `internal/hangar` that fails without the fix. Use `newWorld` and go through the same calls the command line makes.
- For a dashboard change, run `make`, then `scripts/demo.sh`, and use the dashboards it prints. `pnpm dev` in `web/` serves mock data, and `?mock=down` shows the offline state. Take before and after screenshots.

## Pull requests

Follow [CONTRIBUTING.md](CONTRIBUTING.md) and the sections in the pull request template. Upload PR screenshots to GitHub rather than committing them. The images in `docs/` are the exception, because the README and the guide show them.

## Documentation

- Each doc has one job. The README sells the project and gives the shortest path to running it. `docs/guide.md` covers tasks. `docs/how-it-works.md` covers what lands on disk and how syncing works. `SECURITY.md` covers protections and reporting. Put a fact in one place and link to it from the others.
- Write for the owner: what they do and what they see. Leave out code. Keep the numbers the owner relies on, such as the 60-second check and the 30-second wait in auto mode, and update them when the code changes.
- Match the existing voice: short sentences, active voice, one name per thing, sentence-case headings, and no em dashes.

## Where code lives

[CONTRIBUTING.md](CONTRIBUTING.md#layout) lists each package. Start in `internal/hangar`. The package comment in `env.go` explains how the engine fits together.

## Taste

- Keep the engine in charge. The command line and the server stay thin.
- An error message tells the owner what to do next, in plain words, like `ErrNotSetUp`. A message an agent may read speaks to the agent directly.
- Use inferred types in TypeScript, and never `any`. Use the Go standard library first.
- Write a short header comment only where intent is not obvious from the code.
- If a rule here fights the task in front of you, say so and get the owner's sign-off before you break it.
