# How it works

Your private git repository holds the library. A background program on each machine links the library into each tool, watches for edits, and talks to the repository. No machine talks to another machine.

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

## What else it writes on each machine

Outside the library, Agent Hangar writes these on each machine:

| What | Where |
|---|---|
| Its hooks | Claude Code: `~/.claude/settings.json`. Codex: `~/.codex/hooks.json` and the trust records in `~/.codex/config.toml`. Antigravity: `~/.gemini/config/hooks.json`. The same files in each folder you added with `hangar target add`. |
| Agent Hangar's folder | Linux: `~/.config/agent-hangar`, or `$XDG_CONFIG_HOME/agent-hangar` when that is set. macOS: `~/Library/Application Support/agent-hangar`. Windows: `%AppData%\agent-hangar`. It holds this machine's copy of the library, `backup.zip`, the machine's own records, and `config.json` once you set a port or share the dashboard. |
| The background program | Linux: a systemd user service, `~/.config/systemd/user/hangar.service`. Its log: `journalctl --user -u hangar`. macOS: a launch agent, `~/Library/LaunchAgents/dev.hangar.serve.plist`. Its log: `~/Library/Logs/hangar.log`. Windows: an `Agent Hangar` entry under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, with no log. |

## How syncing works

The background program syncs on three triggers:

- A file changes on the machine. Agent Hangar checks every 2 seconds.
- An agent session starts.
- The repository changes. Agent Hangar checks every 60 seconds with one small request.

Each machine pushes two things to refs under `refs/hangar/` in your repository: a report of its state, and a snapshot of its changes that wait. The dashboard on any machine reads those refs, so it shows every machine. Files that wait are in your private repository before you accept them, outside the `main` branch.

Accepting another machine's change puts it into the library at once. Discarding it, keeping it on that machine, or offering it again travels as a request under `refs/hangar/requests/`. The other machine carries out the request at its next sync, so a discarded edit stays live there until then.

## How this differs from a dotfile manager

A dotfile manager copies files and treats every edit as yours. Agent Hangar expects agents to edit these files. It keeps each edit out of other machines' tools until the diff is accepted, blocks agents from accepting their own changes, holds secrets back, sets only the settings keys you choose, and lets you roll back.
