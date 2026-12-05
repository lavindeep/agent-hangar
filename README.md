# Agent Hangar

[![check](https://github.com/lavindeep/agent-hangar/actions/workflows/check.yml/badge.svg)](https://github.com/lavindeep/agent-hangar/actions/workflows/check.yml)
[![Licence: Apache-2.0](https://img.shields.io/badge/licence-Apache--2.0-blue)](LICENSE)

Agent Hangar keeps your AI coding agent setup the same on every machine you own, with a review step before anything spreads.

If you run Claude Code, Codex, or Antigravity on more than one machine, each tool reads global instructions, skills, subagents, and settings from its own folder on each machine. Those folders drift apart, and agents edit the files in place while they work. A dotfile manager copies the files but knows nothing about agents or review. A sync script of your own needs fixing every time a tool changes.

Agent Hangar holds one copy, called the library, in your private git repository. It links the library into each tool. An edit is live at once on the machine where it was made, and it reaches no other machine until you read the diff and accept it.

![The Changes tab lists what waits from each machine and shows the diff for one change](docs/changes.png)

Agent Hangar hosts nothing. There is no Agent Hangar account, no server, and no telemetry. Each machine talks only to your repository, so your machines never need to reach each other.

## Status

Version 0.1 has no tagged release yet. The tests pass on Linux, macOS, and Windows. Daily use so far is on Linux only: no one has run the background program on a real Mac or Windows PC yet.

## Try it in two minutes

Build the binary and run the demo script:

```sh
make
scripts/demo.sh
```

The script creates three pretend machines (`linuxbox`, `macbook`, and `gaming-pc`) inside a temporary folder. Each one has its own home folder and files, and all three share one local git repository. The script starts two dashboards at `http://127.0.0.1:4801` and `http://127.0.0.1:4802`, and prints how to stop them. It reads and writes nothing outside that temporary folder.

## Install

The build needs Go 1.27 or newer, Node 26, and pnpm. The result is one file named `hangar` that needs only git 2.40 or newer.

Build the binary and put it on your `PATH`:

```sh
make
install -m 755 hangar ~/.local/bin/hangar
```

Tagged releases will attach binaries for Linux (amd64, arm64), macOS (arm64, amd64), and Windows (amd64), with a checksums file.

## Set up the first machine

1. Create an empty private repository on any git host.
2. Start the library:

	```sh
	hangar init <repository address>
	```

	With the GitHub CLI installed and no address, `hangar init` creates a private repository named `agent-hangar-library`.
3. Open the dashboard:

	```sh
	hangar open
	```

`hangar init` leaves your existing files as they are, and starts the background program. Each instructions file, skill, and subagent already on the machine appears in the dashboard as a change. For each one, choose **Add to library** or keep it on that machine only. **Add all** adds every new file from one machine in one step. The **Machines** tab lists the files each machine keeps, and **Offer again** brings the choice back.

## Add another machine

Run the same command with the same repository address:

```sh
hangar init <repository address>
```

The machine receives everything in the library. When the machine already has its own version of a library file, Agent Hangar does not overwrite it. The dashboard shows the difference and you choose which version wins, or keep the machine's version on that machine only. For an instructions file, you can also add it to the library as a separate file that only that tool reads.

![The Machines tab shows each machine, each tool on it, and what that tool reads](docs/machines.png)

## Review changes

An edit to a linked file is live at once on the machine where it was made, in every tool that reads the file. It reaches no other machine until you accept it. An accepted change reaches every other machine within a minute.

| You want to | In the dashboard | In a terminal |
|---|---|---|
| See what waits | **Changes** tab | `hangar changes` |
| Read a diff | Select the change | `hangar diff 1` |
| Send a change to every machine | **Accept change** | `hangar accept 1` |
| Undo an edit | **Discard edit** | `hangar discard 1` |
| Undo an accepted change everywhere | **History**, then **Roll back** | `hangar rollback <commit>` |

Discarded content is saved to `backup.zip` in Agent Hangar's folder before Agent Hangar removes it.

Agent Hangar does not upload a change that looks like it holds an API key, a token, or a private key. The change stays on its machine and the dashboard names the file and line.

### Review mode and auto mode

In review mode, the default, you accept every change. In auto mode, Agent Hangar accepts an edit on its own when the edit passes every check and has not changed for 30 seconds.

Three kinds of change always wait for you, in both modes:

- Files that a machine had before it joined.
- A skill imported from someone else's repository.
- Any change to shared settings.

Switch modes in the dashboard, or run `hangar mode auto` and `hangar mode review`.

### Agents cannot accept

`hangar accept`, `hangar rollback`, and `hangar mode` need a person at a terminal. Agent Hangar also installs a hook in each tool that blocks an agent from running those commands and tells the agent to ask you. An agent runs as you, so a determined agent can get around both. The hook and the terminal check stop an agent that follows instructions.

## Give one tool or machine something different

Every target starts with the same instructions file and every skill. A target is one tool's config folder on one machine.

- **Different instructions.** In the **Library** tab, set a different instructions file for one tool, one machine, or one target. The most specific choice wins. When a tool's choice and a machine's choice disagree for a target, Agent Hangar asks you to pick.
- **A skill for some targets only.** In the **Library** tab, limit a skill to tools, machines, or targets.
- **A second install of the same tool.** Register its config folder, then give it its own instructions or skills:

	```sh
	hangar target add claude ~/.claude-open "Claude open-weight"
	```

Each target reads one whole instructions file. To share text between two files, use the import syntax of the tool that reads them.

## Import a skill from someone else's repository

Paste a link in the **Library** tab, or run:

```sh
hangar import https://github.com/anthropics/skills/tree/main/skills/pdf
```

Agent Hangar copies the skill, records the commit it copied, and holds the skill as a change for you to read. The copy never updates on its own.

## Open the dashboard from another device

The dashboard listens on `127.0.0.1:4747` only. To reach it from your phone or laptop over Tailscale, run these two commands on a machine that stays on:

```sh
tailscale serve --bg 4747
hangar allow <machine>.<tailnet>.ts.net
```

Anyone who can open that address can accept changes, so share it only on a tailnet that is yours alone.

## What Agent Hangar manages

| In the library | On each machine | How |
|---|---|---|
| `instructions/<file>.md` | `~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`, `~/.gemini/GEMINI.md` | Link |
| `skills/<name>/` | `~/.claude/skills/`, `~/.codex/skills/`, `~/.gemini/config/skills/` | One link per skill |
| `agents/<name>.md` | `~/.claude/agents/` | One link per file |
| `settings/claude.json` | `~/.claude/settings.json` | Sets the library's keys and leaves the rest |
| `settings/codex.toml` | `~/.codex/config.toml` | Sets the library's keys and leaves the rest |
| `hangar.toml` | Nothing | Records the mode and who gets what |

Agent Hangar also adds two hooks of its own to each tool: one syncs at session start, and one is the agent guard. In Codex, Agent Hangar records those hooks as trusted in `config.toml`, because Codex runs only hooks it trusts.

Agent Hangar never copies a tool's whole settings file, its MCP server definitions, or its secrets into the library. The library holds only the settings keys you put there.

### Share settings

To make a setting the same on every machine, create `settings/claude.json` or `settings/codex.toml` in a machine's copy of the library. Put in only the keys you want everywhere:

```json
{
	"permissions": { "defaultMode": "plan" }
}
```

`hangar status` prints where the copy is. The new file waits in **Changes** like any other edit. After you accept it, each machine sets those keys in the tool's own settings file and leaves every other key alone.

Agent Hangar sets keys and never removes one. When you take a key out of the library, or roll back the change that added it, each machine keeps the last value until you change it there.

## How syncing works

The background program syncs on three triggers:

- A file changes on the machine. Agent Hangar checks every 2 seconds.
- An agent session starts.
- The repository changes. Agent Hangar checks every 60 seconds with one small request.

Each machine pushes two things to refs under `refs/hangar/` in your repository: a report of its state, and a snapshot of its changes that wait. The dashboard on any machine reads those refs, so it shows every machine. Files that wait are in your private repository before you accept them, outside the `main` branch.

## Security

The dashboard listens on `127.0.0.1` only. It checks the `Host` header against an allow-list, and every request that changes something needs a token that the page gets when it loads. The secret check holds content that matches well-known key formats on its machine. It is a safety net and it can miss a secret in an unusual format.

[SECURITY.md](SECURITY.md) lists what each protection covers, what it does not cover, and how to report a vulnerability.

## Questions

### Do I need Tailscale?

No. Tailscale is one way to open the dashboard from another device. Everything else works without it.

### Where does my setup live?

In your private git repository. Agent Hangar runs no server, and your machines never talk to each other.

### Does it sync MCP servers or secrets?

No. Agent Hangar never copies a tool's whole settings file, its MCP server definitions, or its secrets into the library.

### What happens to files I already have?

Agent Hangar never overwrites them. Each one appears in the dashboard. You add it to the library, pick which version wins, or keep it on that machine only.

### What if I stop using it?

Run `hangar service uninstall` to stop the background program. Your files and links stay as they are.

### How is this different from a dotfile manager?

A dotfile manager copies files and treats every edit as yours. Agent Hangar expects agents to edit these files. It keeps each edit on its machine until you accept the diff, blocks agents from accepting their own changes, holds secrets back, sets only the settings keys you choose, and lets you roll back.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) covers the build, the package layout, and what a pull request needs. The [code of conduct](CODE_OF_CONDUCT.md) applies to every project space. [CHANGELOG.md](CHANGELOG.md) lists what changed in each release.

## Licence

Agent Hangar is released under the [Apache License 2.0](LICENSE). [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) lists the software and fonts inside the binary.
