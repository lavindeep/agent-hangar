# How it works

Your private Git repository holds the library. Each machine has a copy. Tools read files through links into that copy, so a local edit takes effect immediately. Machines exchange accepted changes, drafts, and review decisions through Git. They can sync even if they're never online at the same time.

## What Agent Hangar manages

| In the library | On each machine | How |
|---|---|---|
| `instructions/<file>.md` | `~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`, `~/.gemini/GEMINI.md` | Link |
| `skills/<name>/` | `~/.claude/skills/`, `~/.codex/skills/`, `~/.gemini/config/skills/` | One link per skill |
| `agents/<name>.md` | `~/.claude/agents/` | One link per file |
| `settings/claude.json` | `~/.claude/settings.json` | Sets the library's keys and leaves the rest |
| `settings/codex.toml` | `~/.codex/config.toml` | Sets the library's keys and leaves the rest |
| `hangar.toml` | Nothing | Records the mode and who gets what |

Agent Hangar installs two hooks in each tool. One [syncs when a session starts](#how-syncing-works). The other [reserves decisions for you](./guide.md#agents-cannot-accept). Claude Code stores them in `~/.claude/settings.json`, Codex in `~/.codex/hooks.json`, and Antigravity in `~/.gemini/config/hooks.json`. Codex also needs trust records in `~/.codex/config.toml`. A second install uses the same paths relative to the folder you registered with `hangar target add`.

Agent Hangar doesn't upload your tool settings files. It shares only the keys you [put in the library](./guide.md#share-settings).

## What else it writes on each machine

Run `hangar status` to find the library folder. Its parent holds the machine's records and backups. You can override the default folder with `HANGAR_DIR`.

| System | Agent Hangar's folder |
|---|---|
| Linux | `~/.config/agent-hangar` or `$XDG_CONFIG_HOME/agent-hangar` if set |
| macOS | `~/Library/Application Support/agent-hangar` |
| Windows | `%AppData%\agent-hangar` |

| File or folder | What it holds |
|---|---|
| `library/` | This machine's Git clone, including edits waiting for review |
| `backup.zip` | [Backups](./guide.md#recover-a-file) of local files, settings, and discarded edits, including staged Git changes |
| `machine.json` | The machine's ID, name, library address, and setup date |
| `local.json` | Extra tool folders, choices to keep files local, decisions already carried out for other machines, and the versions and times used to track edits |
| `check.json` | When the background program last asked the repository for changes, and a fingerprint of what it saw |
| `state.json` | The last report of this machine's tools, problems, and pending changes |
| `listed.json` | The numbered list saved by `hangar changes` |
| `config.json` | The dashboard port if you set one, plus any sharing and pairing records |
| `serve.port` | The port `hangar open` can use to find the running dashboard |
| `move.json` | Progress through an update to the library folder |
| `library/.git/hangar-discard.json` | Progress through a discard |

When replacing a tool's own copy, Agent Hangar can keep the original beside it in a hidden `.hangar-replaced-` folder and record its path under `replaced/`. This lets it check for a save made through an editor that still had the original open. If an update or discard stops midway, leave the records and temporary files in place and run `hangar sync` to resume.

### Where the background program starts

| System | Startup entry | Log |
|---|---|---|
| Linux | `~/.config/systemd/user/hangar.service` | `journalctl --user -u hangar` |
| macOS | `~/Library/LaunchAgents/dev.hangar.serve.plist` | `~/Library/Logs/hangar.log` |
| Windows | `Agent Hangar` under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` | No background log |

### What sharing the dashboard writes

[Sharing the dashboard](./guide.md#open-the-dashboard-from-another-device) changes the machine-wide Tailscale Serve configuration. It forwards the HTTPS address on your tailnet to the local dashboard. The forwarding survives restarts.

The `share` record in that machine's `config.json` holds its tailnet name, the HTTPS port, and the local dashboard port. While a pairing code is active, it also holds the code's hash, expiry time, and count of wrong attempts. Each paired device has a name, pairing time, and cookie hash. The browser keeps the cookie itself. These records stay on the machine that shares the dashboard.

`hangar share --off` revokes pairings and cancels any unused code first. It removes the `/` route only if it still points to this dashboard, then clears the `share` record. Other Tailscale Serve routes stay in place. If Tailscale can't remove the route, Agent Hangar keeps the record so you can retry `hangar share --off`.

## How syncing works

The background program looks for local edits every 2 seconds and checks the repository for changes every 60 seconds. A new agent session also triggers a sync if the last check is old. You can run `hangar sync` at any time.

If the background program or a sync found this machine up to date in the last 90 seconds, a new session starts without a sync. It can miss a change you accepted on another machine since then. The background program still puts that change in place, usually within a minute, but a running session may keep the instructions it started with. Repairs on this machine, such as restoring a shared setting that a tool removed, wait for the next sync.

Otherwise, a new session waits up to 8 seconds for the repository and for any other Agent Hangar run on that machine. Then it starts with the files the machine has, and a line in the session says they may be old. The next sync catches up.

The `main` branch holds the accepted library. Each machine publishes a report under `refs/hangar/`. Agent Hangar creates the other refs as needed.

| Git ref | Contents |
|---|---|
| `refs/hangar/state/<id>` | The machine's report |
| `refs/hangar/pending/<id>` | A snapshot of the accepted library with this machine's eligible drafts applied |
| `refs/hangar/requests/<id>` | Decisions queued for that machine's next sync |

When a machine has no more drafts to send, it removes its pending ref. A draft the [secret check](../SECURITY.md#what-each-protection-covers) flags stays on that machine. Its report can name the file and line. Binary files can reach the repository without a scan.

Accepting an edit writes a commit to `main`. Agent Hangar builds that commit separately from your working files so unrelated edits stay out of it. **Undo** and **Redo** add commits to the same history.

Keeping or discarding another machine's file sends a request to that machine. The file stays in use until the machine syncs. It checks the request against the current copy before it acts. [Review changes](./guide.md#review-changes) explains what to do if the copy or its destination changed.

## How program updates work

A dashboard reports its running version and a fresh session ID when it starts. `hangar update --all` uses temporary Git refs under `refs/hangar-live/` to check which sessions are online. These refs point to the accepted library commit. Each answer includes a random ID that only that running dashboard will use. When you confirm the list, the command authorizes those answers and waits for a new session to report the installed version.

The command and the dashboards remove their refs when they finish. If a connection fails, leftover refs can't authorize a new session or a later attempt. A regular sync never installs an update.

The updater stages the verified download next to the executable. A hidden folder there (`.hangar.updates` or `.hangar.exe.updates`) holds the installation lock and a version record for each verified checksum. On Windows, it also keeps the replaced program until the next update, because Windows can't delete a program while it runs. The dashboard uses these records to recognize a replacement and restart on the same port.
