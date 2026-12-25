# Guide

[Set up](#set-up-the-first-machine) · [Add a machine](#add-another-machine) · [Review changes](#review-changes) · [Recover a file](#recover-a-file) · [Choose who gets a file](#give-one-tool-or-machine-something-different) · [Import](#import-a-skill-or-file) · [Update](#update-agent-hangar) · [Uninstall](#stop-using-agent-hangar)

## Before you start

- [Install Agent Hangar](../README.md#install) on each machine. Open each tool once so Agent Hangar can find its config folder. A tool you open later joins at the next sync.
- **Use a private repository.** Other machines read pending changes there before you accept them. The [secret check](../SECURITY.md#what-each-protection-covers) can miss a secret.
- Make sure Git can connect without a prompt. For HTTPS, leave the username out of the address and set up a Git credential helper. On GitHub, let `gh auth login` configure Git or run `gh auth setup-git` afterward. For SSH, keep the username and add the machine's SSH key to your account.
- Agent Hangar saves the clone address on disk. Leave out passwords, tokens, queries, and fragments.

## Set up the first machine

If you already have a library, [join it](#add-another-machine).

With the GitHub CLI signed in, run `hangar init`. It uses the private repository `agent-hangar-library` on that account or creates it if it's missing. Check which account you're using first.

To choose another repository, create an empty private one on your Git host. Run this command with its clone address.

```sh
hangar init git@github.com:you/agent-hangar-library.git
```

Add `--name laptop` to either command to give the machine a name other than its hostname.

Run `hangar open`. If setup reported that the background program didn't start, run `hangar service install` and try again. To run it in a terminal instead, use `hangar serve` and open the address it prints. Leave the terminal open.

Open **Machines** to check which tools Agent Hangar found. It adds [two hooks](./how-it-works.md#what-agent-hangar-manages) to each tool. In **Changes**, read the files those tools already use. Choose **Add to library** to share a file or **Keep local** to leave it with those tools.

If two tools have different instructions, the second file can appear under a name such as `instructions/laptop-codex.md`. Adding that file gives Codex on the laptop its own [rule](#give-one-tool-or-machine-something-different).

## Add another machine

1. On a connected machine, open **Machines** and choose **Add machine**. Copy the command it shows. You can also get the clone address from the first line of `hangar status`.
2. On the new machine, [install Agent Hangar](../README.md#install). Run the copied command, or run `hangar init` with the same address.
3. Run `hangar status`. Check the library address and the tools under the new machine's name. In the dashboard, select the machine to see its files and any problems.

![Machines shows which computers need attention and how many changes await review on each one](./machines.png)

The new machine receives the items shared with its tools. A matching copy becomes a link. A different copy stays in place for you to [review](#review-changes).

For common text files such as Markdown, YAML, and Python, Windows line endings (`CRLF`) and Unix line endings (`LF`) can match. Agent Hangar saves the original bytes in `backup.zip` before linking a file with different line endings. Executables on Linux and macOS, binary files, and unknown file types need an exact match. So does a shell script if the library copy uses `CRLF`.

Links you set up yourself, such as links into a dotfiles folder, stay in place. Agent Hangar skips them when it looks for changes. If a link blocks delivery, **Machines** and `hangar status` show the path. Decide which program should manage that path before you move the link.

## Review changes

An edit to a linked file takes effect immediately in every tool on that machine that reads it. Other machines get the edit after acceptance, usually within a minute. An offline machine catches up at its next sync.

Open **Changes** and select an item. Check the machine, the diff, and who will get the change. If several machines have a copy, check which one you're looking at before you choose.

| What you want to do | In Changes | In a terminal |
|---|---|---|
| See what needs review | Open the list | `hangar changes` |
| Read the first diff | Select the first item | `hangar diff 1` |
| Share a machine's own file | **Add to library** | `hangar accept 1` |
| Leave that copy with its current tools | **Keep local** | `hangar keep 1` |
| Share an edit to a linked file | **Accept change** | `hangar accept 1` |
| Undo a pending edit | **Discard change** | `hangar discard 1` |
| Accept a deletion | **Delete from library** | `hangar accept 1` |
| Accept the deletion of just `SKILL.md` | **Remove skill** | `hangar accept 1` |
| Bring back a file deleted on one machine | **Restore** | `hangar discard 1` |

`hangar changes` reads the last sync. Run `hangar sync` first to check now. The number refers to the last list you printed. You can also use a path such as `skills/review` if it appears only once. If the file or its recipients change, list the changes again and read the updated diff.

### Choose between copies

- **Use library copy** (`hangar discard 1` for the first item) saves the machine's copy to `backup.zip` and replaces it with a link.
- **Replace local copies** means only some tools get the library copy. Check which tools will lose their copy. **Remove local copy** means none get a replacement. Both actions back up the local files first.
- **Use laptop's copy** (`hangar accept 1` for the first item) replaces the library version with the copy on `laptop`. Check for newer edits in the library before you accept. The button uses your machine's name.
- **Keep local** leaves the selected copy where it is. Check **Changes** for copies on other machines. To reconsider, open **Machines**, select the machine, and choose **Review again** under **Kept on this machine**. The button appears when the machine can offer the file again.
- For different instructions, expand **Keep local or add as a separate file**. **Add as a separate file** gives the tools that use that copy their own file in the library.

If more than one tool on a machine has a different copy, decide on the first one to see the next. If Agent Hangar flags a possible secret, check the file and line it names on that machine. Remove the secret and sync again. Agent Hangar doesn't upload the flagged content.

### Review several changes together

Check the rows you want, or use the box beside a group. Shift-click to select a range. Select one kind at a time, such as edits or deletions. Check the file list and recipients in the confirmation.

Only changes you can decide together have checkboxes. Review competing copies, stale edits, shared settings, and `hangar.toml` individually. In a terminal, give one command several numbers, such as `hangar accept 1 2 3`. Accept `hangar.toml` on its own.

**Accept** publishes the whole selection at once. If the local sync fails afterward, check **History** before trying again. You can undo each change separately.

Keep and discard requests can succeed on one machine and fail on another. Check which items finished and which requests went out before retrying. A remote machine keeps using its copy until it syncs. If a newer save or a different replacement invalidates a request, review the change again.

### When machines disagree

If two machines edit the same file, accepting one edit leaves the other draft for review. Check the diff against the newer library copy. Edits to different files in one skill can arrive separately.

Tools on this machine can read new files inside a linked skill immediately. Other machines get them after acceptance. If you create a new skill in the library folder, Agent Hangar waits for acceptance before linking it.

To remove a skill, delete its folder. Deleting only `SKILL.md` makes the skill unavailable but leaves notes and scripts in the library. If another machine deletes a skill you've edited, your draft stays in the library folder for review.

Sync stops if a folder would replace an edited file, or the reverse. On a disk that ignores case, names such as `Review` and `review` can also collide. Check the reported path. Rename your draft or decide on the waiting change, then sync again.

### Recover a file

**Already accepted the change?** Open **History**, select it, and choose **Undo**. Check what the confirmation will remove and restore. **Redo** reapplies the original change. Other machines update at their next sync. In a terminal, use `hangar history`, then `hangar rollback <commit>`. To redo the change, reverse the undo commit.

If a later edit changed the same lines, undo that edit first. Agent Hangar also stops if undoing a new skill would leave later files without a `SKILL.md`. Undo those additions first or move the files out of the skill and accept their removal.

Undoing an addition removes the shared item. Each machine backs up the copy before removing a link it manages. A machine that stayed offline through both the addition and the undo keeps its own matching copy. That copy stays out of **Changes** until you edit it. Choose **Redo** to share the item again.

**Looking for a backup?** Open `backup.zip` in [Agent Hangar's folder](./how-it-works.md#what-else-it-writes-on-each-machine) on the machine that had the file.

| What you need | Where to look in the archive |
|---|---|
| A discarded edit to the library copy | `discarded-edits/` |
| A staged Git edit saved by Discard or Restore | `discarded-staged/` |
| Files saved before replacing or removing a link, a local copy, or a settings file | The tool's path from your home folder, such as `.claude/skills/review/SKILL.md`. Look under `outside-home/` for other paths. |
| Drafts saved from the library folder during uninstall | `library/` |

Extract the copy to a separate folder and compare it with the current file. Copy back the text you want to keep. Different versions get numbers such as `default (2).md`. Agent Hangar can reuse a backup when the contents match.

## Choose review mode or auto mode

Open **Settings** and choose **Review** or **Auto** under **Mode**. The setting applies to the whole library. In a terminal, use `hangar mode review` or `hangar mode auto`.

**Review** is the default. You decide which changes to accept.

**Auto** accepts edits and deletions after they pass the checks and stay unchanged for 30 seconds. The machine that made the change must sync for this to happen. Check the list before switching modes. Auto also applies to eligible changes already waiting.

These changes still need your review.

- Files found in a tool's own folder, including skills created there by an agent
- Skills imported from a repository link
- Shared settings and `hangar.toml`
- Edits based on an older version than the library now has

## Agents cannot accept

Open a terminal yourself for `hangar accept`, `hangar rollback`, mode changes, `hangar share`, `hangar pair`, `hangar unpair`, `hangar update`, and `hangar uninstall`. A shell or tmux session an agent started can still count as the agent's terminal.

The hooks tell agents which decisions are yours and block these commands. The terminal check also refuses them in an agent's shell. Neither can tell who clicks a dashboard button. Keep the dashboard under your control. See [what the guard covers](../SECURITY.md#what-each-protection-covers).

## Give one tool or machine something different

In **Library**, search for a file and open it. For Markdown files, **Read** shows the formatted text and **Source** shows the file as written. To edit it, copy the path and open it in your editor on the machine named there. Check **Changes** for your edit. In Auto mode, an eligible edit can go straight to **History** after the 30-second wait.

### Choose instructions

Each tool reads one whole instructions file. To share a passage between files, use the import syntax of the tool that reads them.

1. In **Library**, open **Who reads what**.
2. To set the default, choose **Change** beside **Default for all tools**. For an exception, choose **Add rule** and pick a tool on every machine, every tool on one machine, or one tool on one machine.
3. Choose the instructions file. Check **Files by tool** before saving. A tool with its own local copy can keep reading that copy even after you assign a file.
4. If a tool rule and a machine rule disagree, choose the file for that tool on that machine. This choice takes priority. Choose **Save**.

If you already have conflicting rules, the affected tool gets no instructions from the library until you resolve them. Use **Change** beside a rule to edit it.

### Limit a skill or subagent

Open the item in **Library** and choose **Change sharing**.

- **Skills** go to every tool by default. Use **Choose where** to select whole machines, one tool across machines, or individual installs.
- **Subagents** go to **All Claude Code installs** by default. Use **Choose where** to select whole machines or individual Claude Code installs.

Selecting a machine includes future installs there. A dimmed check means a broader selection already includes that tool. Check **After save** to see who gets the item and where sharing will stop, then choose **Save**.

### Add a second install of a tool

Start the tool with its second config folder once. Register that folder on the same machine. For example, this command adds a second Claude Code install.

```sh
hangar target add claude ~/.claude-open "Claude open-weight"
```

You can now give that install its own instructions and skills. You can also register `codex` or `antigravity`.

Agent Hangar has no command to remove one registered folder. To start over, first save the library address from `hangar status`. [Uninstall](#stop-using-agent-hangar) on that machine, then run `hangar init <address>`. It joins as a new machine. Its old rules no longer apply and its local files wait for review again. You also lose the custom dashboard port and device pairings on that machine.

## Import a skill or file

In **Library**, choose **Add**. Check what the skill contains before sharing it. Your agents may run its scripts.

### From your computer

Choose **File or folder**. Select a Markdown file or a folder with `SKILL.md` at the top. You can also drop it on the page. A single `SKILL.md` defaults to a skill. You can choose instructions or a Claude Code subagent instead.

Check the name and file list. In Review mode, choose **Send to Changes**, then review the diff. In Auto mode, **Add** can share the file after 30 seconds if the checks pass. After accepting instructions, use [Who reads what](#choose-instructions) to assign them.

Each uploaded file can be up to 8 MiB. A browser doesn't report executable permissions. On Linux and macOS, Agent Hangar makes a dropped file executable if it starts with `#!`.

### From a repository

Choose **Skill from a link**. Paste a GitHub or GitLab link to the skill folder on a branch, tag, or commit. You can also use the command line.

```sh
hangar import https://github.com/anthropics/skills/tree/main/skills/pdf
```

For another Git host, append the folder to the address, as in `git@example.com:owner/repo.git#skills/pdf`. Agent Hangar copies up to 32 MiB of regular files, skips symbolic links, and records the source commit. It never updates the copy from that repository. A skill from a link always waits in **Changes**, even in Auto mode.

### If an import fails or files are missing

- **Git LFS and submodules.** Download the LFS files and initialize the submodules in a trusted checkout. Check the files, then switch to **File or folder** and select the populated skill folder. Retrying the link reads the same Git objects. A folder upload can check submodule paths only if the selected folder itself contains `.gitmodules`.
- **Large files.** If a file exceeds the 8 MiB upload limit, use a link to a revision that stores the files directly in Git. The whole skill must fit within 32 MiB.
- **Filenames.** A name Windows can't use, including one ending in a dot or space, stops the whole import. So do names in the same folder that differ only by case. Rename the file or folder and try again.
- **Accented names.** Two names can look identical but use different Unicode spellings. Agent Hangar may accept both on Linux even when a Mac treats them as one. Give them visibly different names before importing.

### What stays out of a skill

Agent Hangar skips `.git`, `node_modules`, `.venv`, `__pycache__`, `.pytest_cache`, `.ruff_cache`, `.mypy_cache`, `.DS_Store`, `Thumbs.db`, and `desktop.ini`. Imports also skip `.gitignore` files and a top-level `.hangar-source.json`. Ignore rules in the skill or on your machine don't hide other files from review.

A folder called `venv` can go into the library. Before adding that skill, recreate the environment as `.venv` or outside the skill and move the old environment out of the folder. When Agent Hangar links a machine's own skill, it tries to keep `node_modules` and `.venv` with the skill on that machine. If it can't move them, check `backup.zip`.

## Share settings

Run `hangar status`. The last line shows the path to this machine's copy of the library. In that folder, create a file with only the keys you want to share.

For Claude Code, put the settings in `settings/claude.json`.

```json
{
  "permissions": { "defaultMode": "plan" }
}
```

For Codex, use `settings/codex.toml`.

```toml
approval_policy = "on-request"
```

Review the change in **Changes**. After acceptance, each machine backs up the tool's existing settings file before it writes to it. Agent Hangar sets the keys you listed and leaves the others alone. A list replaces the whole list.

Removing a shared key or undoing the change that added it leaves the last value on each machine. Change that value in the tool's own settings.

Agent Hangar won't write through a link to a settings file. If Codex stores a key in a form Agent Hangar can't edit, such as an inline table, that machine applies none of `settings/codex.toml`. Fix the reported key in that machine's `config.toml`, then run `hangar sync` there.

## Open the dashboard from another device

The dashboard listens on `127.0.0.1:4747` by default. Over SSH, run `hangar open` and follow the tunnel instructions. To reach the dashboard from a phone or laptop on your tailnet, use Tailscale Serve.

### Pair a browser

**A paired browser can do everything you can do in the dashboard, including accept changes.** A browser sends its cookie to every port on the same hostname. Share the dashboard only if you trust the other apps Tailscale serves under that name. See [dashboard access](../SECURITY.md#what-each-protection-covers).

1. On a machine that stays on, start Agent Hangar. Run `hangar share` in your own terminal. This changes [Tailscale Serve on that machine](./how-it-works.md#what-sharing-the-dashboard-writes).
2. If Tailscale asks you to enable Serve and HTTPS certificates, follow its link and run `hangar share` again.
3. Open the printed HTTPS address on the other device. Enter the code. A code works once, expires after 10 minutes, and stops working after five wrong tries.

Agent Hangar can use the Tailscale app in Applications on macOS. If Tailscale denies the change on Linux, follow the instructions it prints. If the default address is busy, `hangar share` suggests a free port. For example, `hangar share --https 8443` uses port 8443. Agent Hangar refuses addresses exposed through Tailscale Funnel.

| What you want to do | On the machine that shares the dashboard |
|---|---|
| Get a fresh code for one browser | `hangar pair` |
| List paired devices | `hangar devices` |
| Revoke one browser's access | `hangar unpair <device>` with its number or name |
| Stop sharing and unpair every device | `hangar share --off` |

A new code replaces any unused code. Pair again if you clear the cookie or it expires after 400 days.

`hangar share --off` revokes pairings first. If Tailscale still forwards the address, follow the printed instructions and retry `hangar share --off` to [finish cleanup](./how-it-works.md#what-sharing-the-dashboard-writes).

### Change the local port

If another program uses port 4747, pick a free port for the dashboard.

1. If you shared the dashboard, run `hangar share --off` first.
2. Open `config.json` in [Agent Hangar's folder](./how-it-works.md#what-else-it-writes-on-each-machine). Change the top-level `port` and keep the other keys. If the file doesn't exist, create it with a value such as `{"port": 4800}`.
3. If Agent Hangar runs in the background, run `hangar service install`, then `hangar open`. If you started `hangar serve` in a terminal, stop it and start it again. Remove the old `--port` option or set it to the new port. It overrides `config.json`.
4. If you shared the dashboard, run `hangar share` and pair your devices again.

## Update Agent Hangar

Run `hangar update` in your own terminal to install the latest stable release on this machine. To update this machine and the others running Agent Hangar in the same library, run

```sh
hangar update --all
```

Leave the command open for up to 70 seconds while Agent Hangar checks which dashboards can answer. Review the list and type `yes` within a minute. If no other machine needs an update or answers, only this machine updates.

Each machine downloads its own copy from GitHub, verifies it and restarts its dashboard on the same port. You don't need SSH. Agent Hangar waits up to two minutes for the other dashboards to report their new versions.

A machine can join the list while Agent Hangar is checking. Once you see the list, a machine that missed the check won't update when it comes back online. Run `hangar update --all` again when you want to include it, even if this machine is up to date. If a dashboard didn't confirm, check `hangar version` there and run `hangar update` if needed.

### Update by hand

Use these steps for older versions without the update command, development builds or a folder the updater can't write to. Replace the executable at the same path so the hooks and background program find it. Keep your library and setup in place.

If you run `hangar serve` in a terminal, stop it first and start it again afterward. Skip the service commands below for a manual setup.

- **Linux and macOS.** Rerun the [installer](../README.md#install). It uses `~/.local/bin` by default. If you set `HANGAR_INSTALL_DIR`, use the same directory again. If the installer asks you to restart the background program, run `hangar service install`.
- **Windows.** Run `hangar service uninstall`. Replace `hangar.exe` with the [new download](../README.md#install), then run `hangar service install`.
- **Built from source.** [Build the new version](../README.md#build-from-source) and replace your existing copy. On Windows, stop the background program first with `hangar service uninstall`. On any system that runs it in the background, restart it with `hangar service install`.

Check `hangar version`, run `hangar sync`, and reload any open dashboard tabs. Run `hangar changes` again before you use a saved number. Agent Hangar can refuse numbers from the previous version even when the files haven't changed.

If the dashboard asks you to update another machine before deciding on its files, update that machine and let it sync. Then refresh the dashboard.

## Stop using Agent Hangar

To stop the background program, run `hangar service uninstall` and stop any `hangar serve` you started in a terminal. Files and links stay in place. A new agent session still runs the sync hook. Run `hangar service install` to start the background program again.

To remove the setup from one machine, run `hangar uninstall` in your own terminal. Read the paths it prints before deleting anything.

- Agent Hangar replaces the links it manages with regular copies of what the tools read, including pending edits. It removes its hooks. Settings keys you shared stay in place.
- Agent Hangar revokes device pairings. If you see **Needs you** with a Tailscale command, run it to stop forwarding the dashboard address. Tailscale can keep forwarding it even after uninstall succeeds.
- Other machines stop listing this machine and its changes once its reports leave the repository.
- Backups stay in `backup.zip`. Agent Hangar also saves pending edits in the library folder and files hidden by Git ignore rules. If you staged, stashed or committed changes in that folder and they never reached the repository, it keeps the whole clone instead.

If cleanup fails, fix the problem it reports and rerun `hangar uninstall`. To join again later, run `hangar init` with the same library address as your other machines.

### If the binary or the repository is already gone

- If you deleted `hangar` first, a tool may report a hook error at startup. Reinstall Agent Hangar, then run `hangar uninstall`. It can remove hooks that refer to the old path.
- If the repository is gone or unreachable, `hangar uninstall` asks whether to finish on this machine only. Type `yes` to proceed locally. Agent Hangar keeps this machine's clone with its history and prints the path. If the remote repository still exists, the other machines can still see the old report.
