# Guide

This guide covers daily use of Agent Hangar. [How it works](./how-it-works.md) covers what Agent Hangar changes on disk.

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

![The Machines tab shows each machine, each tool on it, and what that tool reads](./machines.png)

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

## Choose review mode or auto mode

In review mode, the default, you accept every change. In auto mode, Agent Hangar accepts an edit on its own when the edit passes every check and has not changed for 30 seconds.

Three kinds of change always wait for you, in both modes:

- Files that a machine had before it joined.
- A skill imported from someone else's repository.
- Any change to shared settings.

Switch modes in the dashboard, or run `hangar mode auto` and `hangar mode review`.

## Agents cannot accept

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

## Share settings

To make a setting the same on every machine, create `settings/claude.json` or `settings/codex.toml` in a machine's copy of the library. Put in only the keys you want everywhere:

```json
{
	"permissions": { "defaultMode": "plan" }
}
```

`hangar status` prints where the copy is. The new file waits in **Changes** like any other edit. After you accept it, each machine sets those keys in the tool's own settings file and leaves every other key alone.

Agent Hangar sets keys and never removes one. When you take a key out of the library, or roll back the change that added it, each machine keeps the last value until you change it there.

## Open the dashboard from another device

The dashboard listens on `127.0.0.1:4747` only. You do not need Tailscale to use Agent Hangar. To reach the dashboard from your phone or laptop over Tailscale, run these two commands on a machine that stays on:

```sh
tailscale serve --bg 4747
hangar allow <machine>.<tailnet>.ts.net
```

Anyone who can open that address can accept changes, so share it only on a tailnet that is yours alone.

## Stop using Agent Hangar

Run `hangar service uninstall` to stop the background program. Your files and links stay as they are.
