# Guide

This guide covers daily use of Agent Hangar. [How it works](./how-it-works.md) covers what Agent Hangar changes on disk.

## Before you start

- Install `hangar` on each machine, as the [README](../README.md#install) shows.
- Agent Hangar saves your library's clone address on disk. Leave out passwords, tokens, queries, and fragments.
- Git needs to connect in the background without a prompt. For HTTPS, leave the username out of the address and use a credential helper or `gh auth login`. For SSH, keep the username in the address and add the machine's SSH key to your account.
- Open each agent tool once on each machine. Agent Hangar finds a tool by its config folder, such as `~/.claude`, and links nothing into a tool whose folder does not exist yet. A tool you open for the first time later joins at the next sync.

## Set up the first machine

If you already have a private library, [join it](#add-another-machine). The repository can hold files you accepted before.

1. Create an empty private repository on any git host. With the GitHub CLI signed in, you can skip this step and let `hangar init` create one.
2. Start the library:

	```sh
	hangar init git@github.com:you/agent-hangar-library.git
	```

	Replace the address with your repository's. If you skipped step 1, run `hangar init` with no address. It uses the private repository `agent-hangar-library` on your GitHub account, and creates it if it isn't there. Add `--name <name>` to call the machine something other than its hostname.
3. Open the dashboard:

	```sh
	hangar open
	```

	If `hangar init` said that the background program is not running, start it with `hangar service install`. Or run `hangar serve` in a terminal instead, and open the address it prints.

`hangar init` adds Agent Hangar's two hooks to each tool's settings. It leaves your instructions files, skills, and subagents as they are. Each one appears in the dashboard as a change. For each one, choose **Add to library** or keep it on that machine only. When one machine has two or more files that can be added, **Add all** adds them in one step. To decide only some of them, [tick them](#review-changes) instead. If one of them can't be added, none of them is, and the dashboard says why. The **Machines** page lists the files each machine keeps, and **Offer again** brings the choice back. When another tool on the machine has a different instructions file, it waits as a separate file named after the machine and the tool, such as `instructions/<machine>-<tool>.md`. For an install added with `hangar target add`, the install's name takes the tool's place. Adding the file gives that tool on that machine an [exception](#give-one-tool-or-machine-something-different), so it keeps reading its own file.

A skill never takes these into the library: `.git`, `node_modules`, `.venv`, `__pycache__`, `.pytest_cache`, `.ruff_cache`, `.mypy_cache`, and the `.DS_Store`, `Thumbs.db` and `desktop.ini` files that operating systems leave behind. They stay on the machine that has them. When a machine's skill becomes a link to the library, Agent Hangar moves its `node_modules` and `.venv` into the library's copy on that machine, so the skill can still use them. If it can't move one, your copy stays in `backup.zip`. Everything else in a machine's own skill is part of the skill, even a folder that ignores itself with a `.gitignore` of its own. A Python environment under another name, such as `venv`, goes into the library with the skill. Before you add the skill, create the environment again as `.venv` or outside the skill's folder, then delete the old `venv`. A skill you import, from a link or from your computer, also leaves out `.git` in any letter case, every `.gitignore`, a `.hangar-source.json` at its top, and any file or folder whose name ends in a dot or a space.

An instructions file, skill, or subagent that is a link to another folder, such as one a dotfiles manager made, stays in place and isn't offered as a change. When Agent Hangar lists such a link, `hangar init`, `hangar status` and the **Machines** page show where it points. A real file in a link's place is treated like any other file on this machine. If the library sends that tool an item where the link is, the link stays and Agent Hangar doesn't put the item there. For as long as that lasts, `hangar status` and the **Machines** page show it as a problem. Agent Hangar doesn't mention this problem when an agent session starts, because you decide what to do about the link.

## Add another machine

Install `hangar`, then run one of these.

If your library is `agent-hangar-library` on GitHub, sign in to the account that owns it with the GitHub CLI. Then run the following command. Check the account first, since the command creates a library if it can't find one.

```sh
hangar init
```

To use a specific address or work without the GitHub CLI, pass the library's clone address.

```sh
hangar init git@github.com:you/agent-hangar-library.git
```

Copy the address from your private repository or the first line of `hangar status` on a configured machine.

The machine receives everything in the library. Matching copies become links. For common text files such as Markdown, YAML and Python, Windows line endings (CRLF) and Mac or Linux line endings (LF) count as a match. If the line endings differ, Agent Hangar saves the original in `backup.zip` before linking to the library's copy. Executable files on Mac and Linux, binary files and unknown file types must match byte for byte. A shell script with CRLF in the library also needs an exact match because those line endings can stop the script from running.

When the machine has different content, Agent Hangar leaves it in place. The dashboard shows the difference and you choose which version wins, or keep the machine's version on that machine only. When two tools on the machine have different versions, the change is about one of them and names the other, which shows up as its own change once you decide. For an instructions file, you can also add it to the library as a separate file that only that tool reads.

Run `hangar status` to check that each machine lists the tools you expect.

![The Machines page shows each machine, each tool on it, and what that tool reads](./machines.png)

## Review changes

An edit to a linked file is live at once on the machine where it was made, in every tool that reads the file. Until you accept it, the edit waits in your repository, where the dashboard on any machine can show it, and no other machine's tools get it. After you accept it, each machine that is on picks it up within about a minute, and a machine that is off picks it up when it next starts. A machine with its own unaccepted edit to the same file keeps that edit, and the edit waits as a change. A skill, subagent or instructions file that a machine added while the library had none by that name, such as an import, is different: until you accept or discard it, no tool on that machine reads it, and that machine's tools don't get the library's version either. If the library deleted a skill that a machine has edited, that machine keeps the whole skill, and it waits as the change. If the library put a folder where a machine has an edited file, or a file where it has an edited folder, that machine stops taking library changes and names the file until you accept or discard the edit. The same happens on a disk that ignores letter case, such as a Mac's or a Windows PC's, when the library gets a skill, a subagent, an instructions file or a file in a skill whose name differs only by case from one that waits on that machine. That machine can't hold both, so discard or rename the one that waits. Discarding saves a copy to `backup.zip`.

| You want to | In the dashboard | In a terminal |
|---|---|---|
| See what waits | **Changes** | `hangar changes` |
| Read a diff | Select the change | `hangar diff 1` |
| Send a change to every machine | **Accept change** | `hangar accept 1` |
| Undo an edit | **Discard edit** | `hangar discard 1` |
| Choose between a machine's own file and the library's version | **Use** *machine*'s **version** or **Use the library's version** | `hangar accept 1` for the machine's, `hangar discard 1` for the library's |
| Keep a machine's own file on that machine only | **Keep on** *machine* **only** | `hangar keep 1` |
| Offer a kept file again | **Machines**, then **Offer again** | Dashboard only |
| Add a machine's own instructions as a separate file | **Add as a separate file** | Dashboard only |
| Undo an accepted change everywhere | **History**, then **Roll back** | `hangar history`, then `hangar rollback <commit>` |
| Decide several changes at once | Tick them in **Changes**, then choose in the bar at the bottom of the list | `hangar accept 1 2 3`, and the same for `discard` and `keep` |

The number is the change's place in the last list that `hangar changes` printed. If that change was edited or stopped waiting since then, the command changes nothing and asks you to list the changes again. You can give the path that `hangar changes` prints instead, such as `skills/review`, when that path appears only once in the list.

Each waiting change in **Changes** has a box. Shift-click a box to tick or untick every change between it and the last box you clicked, or use the box above the list to tick them all. A change that gets a newer version loses its tick. The bar offers only the decisions that fit every ticked change: **Add to library**, **Accept**, **Keep on their machines**, or **Discard**. It says in a few words why it leaves out the others. A change that is a choice between two versions, is marked **Newer version in library**, or changes `hangar.toml`, is decided on its own. Before it decides, the dashboard lists the ticked changes by machine and asks you to confirm. If one of them changed after you ticked it, or no longer waits, none of them is decided. Another machine carries out its part when it next reports. If that machine changed one of them in the meantime, it skips that one, which then waits for you again.

An accept applies only to the diff you read. If the change or the library's copy of the same file changes before you confirm, that change is not accepted, and you look at the new diff first.

A change marked **Newer version in library** was made to an older version of the file. Accepting it replaces the newer version, so read the diff first.

A rollback fails when a later change touched the same lines. Roll back the later change first.

Rolling back the add of a file takes it out of every tool that has it, on the machine it came from too. Before a machine takes it out of a tool where Agent Hangar linked it, the machine saves a copy to `backup.zip`. If a machine was off while one of its own files was accepted and then rolled back, it keeps its copy when it returns. The file is not offered again until its content changes. To bring it back, roll back the rollback.

Agent Hangar saves discarded content to `backup.zip` on the machine where the content was, before it removes it. Every copy stays. A later copy of the same file gets a number, such as `default (2).md`. A copy with the same content as one already there isn't added again. The file is in [Agent Hangar's folder](how-it-works.md#what-else-it-writes-on-each-machine).

Agent Hangar does not upload a change that looks like it holds an API key, a token, or a private key. The change stays on its machine and the dashboard names the file and line.

## Choose review mode or auto mode

In review mode, the default, you accept every change. In auto mode, Agent Hangar accepts an edit on its own when the edit passes every check and Agent Hangar has seen it unchanged for 30 seconds. That includes deleting a file or skill. The library holds the mode, so it is the same on every machine.

These changes always wait for you, in both modes:

- A machine's own file: an instructions file, skill, or subagent in a tool's folder that didn't come from the library. That includes one the machine had before it joined, and a new skill or subagent an agent created there.
- A skill imported from someone else's repository.
- Any change to shared settings or to `hangar.toml`.
- An edit made to an older version of a file than the library has now.

Switch modes with **Review** and **Auto** at the bottom of the dashboard's sidebar, or run `hangar mode auto` and `hangar mode review`.

## Agents cannot accept

`hangar accept`, `hangar rollback`, `hangar mode auto` or `hangar mode review`, `hangar share`, `hangar pair`, `hangar unpair`, and `hangar uninstall` need a person at a terminal. A shell that Claude Code, Codex or Antigravity started doesn't count, even one with a terminal, and neither does a shell that inherits from one, such as a tmux session an agent started. Run them in a new terminal window of your own. Agent Hangar also tells each agent session at its start that these decisions are yours, and installs a hook in each tool that blocks an agent from running those commands and tells the agent to ask you. The hook and the terminal check stop an agent that follows instructions from running those commands. Neither one sees clicks in the dashboard, so don't let an agent drive a browser on it. An agent runs as you, so a determined agent can get around both.

## Give one tool or machine something different

Every target starts with the same instructions file and every skill. A target is one tool's config folder on one machine.

- **Different instructions.** On the **Library** page, add an exception that gives one tool, one machine, or one target a different instructions file. There is no command for this. The most specific exception wins. When a tool's exception and a machine's exception disagree for a target, Agent Hangar gives that target no instructions file from the library until you add an exception for that target.
- **A skill for some targets only.** On the **Library** page, limit a skill to tools, machines, or targets. There is no command for this.
- **A second install of the same tool.** Register its config folder, then give it its own instructions or skills. The folder must exist.

	```sh
	hangar target add claude ~/.claude-open "Claude open-weight"
	```

	Agent Hangar has no command to remove a registered folder. The only way is to note the library's address from `hangar status`, run `hangar uninstall` on that machine, then run `hangar init <address>`. The machine then joins as a new machine. The instructions, skills, and subagents you set for it no longer apply. It forgets which files you kept on that machine only, so they wait for you again. It stops sharing the dashboard, and it loses its paired devices and the dashboard port you set.

Each target reads one whole instructions file. To share text between two files, use the import syntax of the tool that reads them.

## Import a skill or file

To copy a skill from someone else's repository, paste a link in the **Import** section of the **Library** page, or run:

```sh
hangar import https://github.com/anthropics/skills/tree/main/skills/pdf
```

The link can point at any branch, tag or commit, so a GitHub permalink works too. A GitLab page link works the same way. For any other git address, add the skill's folder after `#`, like `git@example.com:owner/repo.git#skills/pdf`. Agent Hangar copies the skill, records the commit it copied, and holds the skill as a change for you to read. The copy never updates on its own.

In the dashboard, **Import** also takes a skill folder, an instructions file, or a subagent from your computer. A browser doesn't say which files are runnable, so on Linux and macOS a dropped file that starts with `#!` is made runnable. In auto mode, Agent Hangar accepts these like your own edits, once they pass every check and have not changed for 30 seconds.

Either way, Agent Hangar leaves out the skill's `.gitignore` files, so their rules can't hide files from your review. Your own git ignore rules can't hide them either, such as `dist/` in `~/.config/git/ignore` or a `.gitignore` at the top of your library.

## Share settings

To make a setting the same on every machine, add a settings file to a machine's copy of the library:

1. Run `hangar status`. Its last line prints where this machine's copy is.
2. In that folder, create `settings/claude.json` for Claude Code or `settings/codex.toml` for Codex. Put in only the keys you want everywhere.

	`settings/claude.json`:

	```json
	{
		"permissions": { "defaultMode": "plan" }
	}
	```

	`settings/codex.toml`:

	```toml
	approval_policy = "on-request"
	```

The new file waits in **Changes** like any other edit. After you accept it, each machine sets those keys in the tool's own settings file and leaves every other key alone. A list replaces the whole list in the tool's settings. When a machine's `config.toml` holds one of those keys in a form Agent Hangar can't edit, such as an inline table, that machine applies none of `settings/codex.toml` and reports the key to fix. Fix it in that machine's `config.toml`, then run `hangar sync` there.

Agent Hangar sets keys and never removes one. When you take a key out of the library, or roll back the change that added it, each machine keeps the last value until you change it there.

## Open the dashboard from another device

The dashboard listens on `127.0.0.1:4747` only. When another program uses port 4747, first run `hangar share --off` if you shared the dashboard. Then create `config.json` in [Agent Hangar's folder](how-it-works.md#what-else-it-writes-on-each-machine) with a free port, such as `{"port": 4800}`. If the file is already there, change the number after `"port"` to the free port and keep its other keys. Then run `hangar service install`. If you shared the dashboard, run `hangar share` and pair your devices again. You do not need Tailscale to use Agent Hangar. To reach the dashboard from your phone or laptop over Tailscale, run this on a machine that stays on, while Agent Hangar runs there:

```sh
hangar share
```

It asks Tailscale for the machine's tailnet name, has Tailscale Serve forward `https://<machine>.<tailnet>.ts.net` to the dashboard, and prints that address with a code. It needs a person at a terminal. On a Mac with only the Tailscale app in Applications, it uses the app's own `tailscale`, so you don't need to install the app's command line. If Tailscale denies the change on Linux, run `sudo tailscale set --operator=$USER` once, then run your `hangar share` command again. The first time, Tailscale may ask you to turn on Serve and HTTPS certificates for your tailnet. Open the link it prints, then run your `hangar share` command again.

Open the address on your phone or laptop. It shows a page that asks for the code and nothing else. Type the code, and that device is paired. It keeps a cookie and sees the dashboard from then on. A paired device can do everything the dashboard on the machine can, such as accept changes.

A code works once, for 10 minutes, and five wrong tries use it up. For the next device, run `hangar pair` for a new code. `hangar devices` lists the paired devices, and `hangar unpair <device>` takes one device's access away. Both `hangar pair` and `hangar unpair` need a person at a terminal. A device pairs again after 400 days, because browsers keep a cookie no longer.

When Tailscale already serves something at that address, `hangar share` changes nothing and names a free port. `hangar share --https 8443` then shares the dashboard at `https://<machine>.<tailnet>.ts.net:8443`. It never uses an address that Tailscale Funnel puts on the internet. A browser sends a paired device's cookie to every port of that name, so every other app Tailscale serves there can read it and act as that device. Share the dashboard on another port only when you trust those apps with it.

Tailscale keeps serving the address after a restart. `hangar share --off` unpairs every device and stops Tailscale serving the address. It leaves everything else Tailscale serves as it is. `hangar uninstall` does the same.

## Stop using Agent Hangar

To stop the background program on one machine, run `hangar service uninstall`, and stop any `hangar serve` you started in a terminal. Your files and links stay as they are, and each agent session still syncs the machine when it starts. `hangar service install` starts the background program again.

To take Agent Hangar off a machine, run `hangar uninstall`:

- Each link becomes a real copy of the file the tool reads now, including edits nobody accepted.
- Agent Hangar's hooks leave each tool.
- This machine's reports leave the repository, so the other machines stop listing it and its waiting changes.
- Settings keys the library set stay.
- Copies Agent Hangar saved before it changed, replaced or removed your files stay in `backup.zip` in Agent Hangar's folder. The command prints where.
- Edits nobody accepted in this machine's copy of the library, and files a `.gitignore` hides there, go to `backup.zip` too. If you stashed or staged anything there with git, the whole copy is kept instead, and the command prints where.

To join again later, run the same `hangar init` as on your other machines.

### If the binary or the repository is already gone

- If you deleted the `hangar` binary first, each tool's hooks fail when a session starts. Install Agent Hangar again at any path, then run `hangar uninstall`. It removes the hooks that run the old binary.
- If the repository is gone, or this machine can't reach it anymore, `hangar uninstall` says so and asks whether to finish on this machine only. Type `yes`. The other machines keep listing this one, because its report stays in the repository. This machine's copy of the library is kept with its history, because it may be the only copy left. The command prints where.
