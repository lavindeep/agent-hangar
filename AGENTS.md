# Agent Hangar

This file is for work on Agent Hangar's code. If the owner asked you to install Agent Hangar or set up their machines, follow [Let an agent set it up](README.md#let-an-agent-set-it-up) instead.

Agent Hangar keeps one person's AI coding agent setup the same on every machine they own. A single Go binary, `hangar`, links a library from a private git repository into Claude Code, Codex, and Antigravity. It watches for edits and holds each one as a change until a person accepts it. A React dashboard is built into the binary.

## What we never give up

Every change keeps these true. A break in any of the first three is a vulnerability under [SECURITY.md](SECURITY.md).

1. **Nothing spreads without a person.** In review mode, the default, an edit reaches another machine's tools only after someone accepts it. Auto mode accepts passing edits, and it still holds back the cases the guide lists, such as found files, skills imported from another repository, and shared settings.
2. **The owner's files stay theirs.** Agent Hangar replaces a differing instructions file, skill, or subagent only after it saves a copy to `backup.zip` and the owner chooses. It backs up a tool's settings file before it sets keys in it.
3. **Secrets stay on their machine.** Content the secret check flags is never pushed, including to `refs/hangar/`.
4. **Agents can't accept.** Accepting, rolling back, and switching the mode need a person. The hook and the terminal check are guardrails for agents that follow instructions, so the messages they print stay plain and honest.
5. **Nothing hosted.** There is no account, no server, and no telemetry. Each machine talks only to the owner's repository.
6. **Small.** The Go side has one dependency, a TOML parser. Ask before you add a dependency on either side.

## A note from Lavindeep

I want Agent Hangar to stay a tool one person can read end to end. Find the real constraint, then pick the smallest change that makes the correct behaviour unsurprising. Fight scope creep, and remove complexity rather than keep it because it is already here.

Treat this file as good defaults. What I ask for in a task wins over it.

## Terminology

- **You** are the agent reading this. **The owner** is the person whose machines run Agent Hangar. The code and its messages use that word.
- **Library**: the private repository, and each machine's clone of it.
- **Target**: one tool's config folder on one machine.
- **Change**: an edit or a found file that waits for a decision.
- **Found file**: a file in a tool folder that did not come from the library, such as one the machine had before it joined. The user docs call it "a machine's own file".
- **Decisions**: accept, discard, keep (on that machine only), and roll back.

## Three ways to hurt the owner

1. **Running `hangar` against the real setup.** `hangar` works on `$HOME` and on `HANGAR_DIR`, which defaults to `agent-hangar` in the OS config folder. With the real values, it relinks the `~/.claude`, `~/.codex`, and `~/.gemini` that you are running in, and pushes to the owner's repository. Run it only as a pretend machine:
	- Set `HOME` and `HANGAR_DIR` to temporary folders, as the `d` wrapper in `scripts/demo.sh` does. On Windows, set `USERPROFILE` too, because Go reads the home folder from it.
	- Point `init` at a temporary bare repository, and pass `--no-service`. The background program is registered with the real systemd, launchd, or Windows Run key whatever `HOME` says, so leave `hangar service` alone.
	- `hangar share` changes the real Tailscale's settings whatever `HOME` says. Run it only with a stand-in `tailscale` first on `PATH`, as `cmd/hangar/share_test.go` does.
	- Go tests get all of this from `newWorld` in `internal/hangar/hangar_test.go`.
2. **Getting past the owner check.** When `accept`, `rollback`, or a mode switch refuses you, that is the product working. Test those paths through the engine in a Go test. In a demo, clicking in its dashboard through a browser is fine. The guard blocks `curl` to the owner-only API routes on purpose. Leave the terminal check, the `CLAUDECODE` variable, and the dashboard token alone.
3. **Stopping someone else's processes.** The owner's own `hangar serve` may hold `127.0.0.1:4747`, and its command line looks like yours. Stop only the PIDs you started. Run the demo in a folder and on ports of your own:

	```sh
	HANGAR_DEMO_DIR=$(mktemp -d) scripts/demo.sh 4821
	```

	With the default folder, the script kills the demo already running there and deletes its folder.

## Hit every surface

The most common defect is a change that works where you tested it and is missing everywhere else. Before you call work done, walk this list and say which entries applied:

- **Both callers.** The command line (`cmd/hangar`) and the dashboard (`internal/server` and `web/`) call the same methods in `internal/hangar`. Put behaviour in the engine. When you add or change an action, decide for each caller whether it gets it.
- **Tools.** Claude Code, Codex, and Antigravity keep files in different places (`internal/tools`). Only Claude Code has subagents. Codex runs only hooks that `config.toml` marks as trusted. Antigravity takes hooks from `hooks.json`, and shared settings exist only for Claude Code and Codex. Each tool needs a decision, even if the decision is "not supported".
- **Operating systems.** Linux, macOS, and Windows differ in links (Windows needs Developer Mode), the background program (a systemd user unit, a launch agent, a Run entry), and paths. CI runs the Go tests on all three. The owner uses Agent Hangar daily only on Linux, so macOS and Windows bugs show up late.
- **Contract.** `internal/api/types.go` and `web/src/api/types.ts` describe the same JSON. Change both, and update `web/src/api/mock.ts` so `pnpm dev` still works.
- **Reverse states.** Every decision has a way back: accept and roll back, keep and offer again, discard and `backup.zip`. A new decision needs its undo.
- **Other machines.** A decision about another machine's change is carried out there at its next sync, which can be days later. Think about a machine that is off.
- **Docs.** Check whether the change makes the README, `docs/`, `SECURITY.md`, or the `hangar help` text in `cmd/hangar/main.go` wrong. A visible dashboard change may need new `docs/*.png` screenshots.

## Verifying

- Before you push, run `make test`, `gofmt -l .`, and `make`. Together they cover what CI checks.
- For an engine fix, write the test that [CONTRIBUTING.md](CONTRIBUTING.md) asks for with `newWorld` pretend machines.
- For a dashboard change, use a demo as described above, or run `pnpm dev` in `web/` for mock data. `?mock=down` shows the offline state.

## Pull requests

Follow [CONTRIBUTING.md](CONTRIBUTING.md) and the sections in the pull request template. Upload PR screenshots to GitHub rather than committing them. The images in `docs/` are the exception, because the README and the guide show them.

## Documentation

- Each doc has one job. The README sells the project and gives the shortest path to running it. `docs/guide.md` covers tasks. `docs/how-it-works.md` covers what lands on disk and how syncing works. `SECURITY.md` covers protections and reporting. Put a fact in one place and link to it from the others.
- Write for the owner: what they do and what they see. Leave out code. Keep the numbers the owner relies on, such as the 60-second check and the 30-second wait in auto mode, and update them when the code changes.
- Match the existing voice: short sentences, active voice, one name per thing, sentence-case headings, and no em dashes.

## Where code lives

[CONTRIBUTING.md](CONTRIBUTING.md#layout) lists each package. Start in `internal/hangar`. The comment at the top of `library.go` explains the rule the engine is built on: Agent Hangar never commits in the library clone's working tree, which holds the owner's unaccepted edits, and builds every commit against a temporary index instead.

## Taste

- Keep the engine in charge. The command line and the server stay thin.
- An error message tells the owner what to do next, in plain words, like `ErrNotSetUp`. A message an agent may read speaks to the agent directly.
- Use inferred types in TypeScript, and never `any`. Use the Go standard library first.
- Write a short header comment only where intent is not obvious from the code.
- If a rule here fights the task in front of you, say so and get the owner's sign-off before you break it.
