<h1 align="center">Agent Hangar</h1>

<p align="center">One agent setup on every machine you own. Nothing spreads until you accept it.</p>

<p align="center">
  <a href="#try-it"><strong>Try it</strong></a> ·
  <a href="#install">Install</a> ·
  <a href="./docs/guide.md">Guide</a> ·
  <a href="./docs/how-it-works.md">How it works</a> ·
  <a href="./SECURITY.md">Security</a>
</p>

<p align="center">
  <img src="./docs/changes.png" width="100%" alt="The Changes page lists what waits from each machine and shows the diff for one change" />
</p>

Agent Hangar syncs the global instructions, skills, subagents, and settings that Claude Code, Codex, and Antigravity read. It keeps one copy, called the library, in your private git repository and links that copy into each tool on each machine.

Agents edit those files in place while they work. So an edit is live at once on the machine where it was made. In review mode, the default, no other machine's tools get it until you read the diff and accept it.

## What you get

- **Review before anything spreads.** Every edit waits as a change with a diff. Accept it and every machine that is on picks it up within about a minute.
- **Rollback.** Undo any accepted change from the history, on every machine.
- **Your files stay yours.** Agent Hangar never overwrites a differing instructions file, skill, or subagent that a machine already had. It offers the file, and you choose. A copy identical to the library's becomes a link.
- **Secrets stay put.** Content that looks like an API key, a token, or a private key is held on its machine and never uploaded.
- **Agents can't accept their own edits.** A hook in each tool blocks it and tells the agent to ask you.
- **One dashboard for every machine.** Your machines never talk to each other. Each one talks only to your repository.
- **Nothing hosted.** There is no account, no server, and no telemetry.

## Try it

```sh
curl -fsSLo hangar-demo.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/scripts/demo.sh && bash hangar-demo.sh
```

- The script runs on Linux and macOS. It creates three pretend machines, `linuxbox`, `macbook`, and `gaming-pc`, in a temporary folder, and reads and writes nothing outside it. When `hangar` isn't installed, the script downloads it into the same folder.
- Open the dashboards at `http://127.0.0.1:4801` and `http://127.0.0.1:4802`. Start on **Changes**, and select a change to see its diff.
- To start over, run `bash hangar-demo.sh` again. The command keeps the script as `hangar-demo.sh` in the folder you ran it from.
- To stop the demo and delete its folder, run the **Clean up** command the script prints at the end. Then delete `hangar-demo.sh` if you're done.

## Install

You need:

- git 2.40 or newer.
- Your existing private library, an empty private git repository, or the [GitHub CLI](https://cli.github.com) signed in.
- Git access to that repository from each machine, with no password prompt. See [Let git reach the repository](#let-git-reach-the-repository).
- On Windows, Developer Mode, which lets Agent Hangar create links.

1. **Install `hangar`.** On Linux or macOS, run:

   ```sh
   curl -fsSLo hangar-install.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/install.sh && sh hangar-install.sh && rm hangar-install.sh
   ```

   The script downloads the latest release, checks it against the release's checksums, and puts `hangar` in `~/.local/bin`. When that folder isn't on your PATH, the script says how to add it, with the command for a zsh, bash or fish login shell.

   **On Windows**, download `hangar-windows-amd64.exe` from the [releases page](https://github.com/lavindeep/agent-hangar/releases), rename it to `hangar.exe`, and put it in a folder on your PATH.

2. **Join or start a library.** If `hangar status` already shows your library, skip setup on this machine.

   If you have a library, check which GitHub account owns it. To use a specific address or another git host, see [Without the GitHub CLI](#without-the-github-cli).

   With the GitHub CLI signed in to the right account, run this command to use the private repository `agent-hangar-library`. It creates the repository if missing.

   ```sh
   hangar init
   ```

3. **Add each other machine.** Install `hangar`. Run `hangar init` with the same GitHub account for the default library. Otherwise, run `hangar init <address>` with the address on the first line of `hangar status` on a configured machine. The [guide](./docs/guide.md#add-another-machine) explains what happens to files already on the machine.

4. **Review what waits.** Run `hangar open` on the machine you're using. The dashboard shows changes on every machine. Select a change to read its diff and decide what to keep. You can also run `hangar changes` in a terminal. The [guide](./docs/guide.md#review-changes) lists each decision.

### Without the GitHub CLI

Use your private library's clone address. Only a new library needs an empty private repository. Check that the repository is private before you run `hangar init <address>`. Replace `<address>` with the clone address, such as `git@github.com:you/agent-hangar-library.git`.

### Let git reach the repository

Agent Hangar runs git in the background, where nobody can type a password. To give a machine access:

- Over https, sign in with `gh auth login` and let it set up git, or use a credential helper.
- Over ssh, add the machine's SSH key to your account.

With the GitHub CLI, `hangar init` uses the protocol you chose in `gh auth login`.

### Build from source

Follow the setup in [CONTRIBUTING.md](./CONTRIBUTING.md), then copy the built `hangar` into a folder on your PATH, such as `~/.local/bin`, before you run `hangar init`. `hangar init` points the background program and the tools' hooks at the copy it ran.

## Everyday commands

| Command | What it does |
|---|---|
| `hangar open` | Open the dashboard. |
| `hangar status` | List every machine, and what waits for you. |
| `hangar changes` | List the changes that wait, each with a number. |
| `hangar diff <number>` | Show what accepting a change would do. |
| `hangar accept <number>` | Put a change into the library. Needs a person at a terminal. |
| `hangar sync` | Sync this machine now. |

`hangar help` lists every command. The [guide](./docs/guide.md) covers each task.

## Update

Run the install command again. When Agent Hangar runs in the background, it restarts on the new version. On Windows, run `hangar service uninstall`, replace `hangar.exe`, then run `hangar service install`.

## Uninstall

1. On each machine, run `hangar uninstall` and type `yes`. Each tool keeps a real copy of every file it reads, Agent Hangar's hooks leave each tool, and the other machines stop listing this machine. The [guide](./docs/guide.md#stop-using-agent-hangar) lists what else stays.
2. Delete the `hangar` binary. `hangar uninstall` prints where it is.
3. The library stays as it is in your repository. To remove it too, delete the repository on your git host after you uninstall from every machine.

If you already deleted the binary or the repository, follow [these steps](./docs/guide.md#if-the-binary-or-the-repository-is-already-gone).

## Let an agent set it up

You can ask an agent to do the setup, such as with "Set up Agent Hangar on my machines by following the 'Let an agent set it up' section of github.com/lavindeep/agent-hangar". Setup adds Agent Hangar's hooks to each tool it finds. Each machine's first sync can upload its instructions, skills, and subagents to your repository for you to review, so the repository must be private.

<details>
<summary>Instructions for the agent doing the setup</summary>

1. On Windows, wait for the owner to turn on Developer Mode. Install `hangar` on each machine as [Install](#install) describes. Run `hangar status` before setup. Skip `init` wherever it already shows the right library. If it shows a different library, stop and tell the owner.
2. Find the owner's library before you create one. Use the address the owner gave you or the one `hangar status` printed on a configured machine. For the default GitHub library, replace `OWNER` with the owner's GitHub username. Run `gh repo view OWNER/agent-hangar-library --json isPrivate,nameWithOwner,url,sshUrl`. Check that the account and repository name match. If the owner has a library and you can't find it, ask for its address.
3. Confirm that the repository is private before you use its address. Run `hangar init <address>` on each machine that needs setup. Never put a token in the address. If the owner needs a new library, use `hangar init` with the GitHub CLI signed in to their account, or ask for an empty private repository. Use that same library on the other machines.
4. Run `hangar status` and `hangar changes` on each machine. Tell the owner which private repository each machine uses, which tools it found, and what waits for review. Flag any machine where the background program [didn't start](./docs/guide.md#set-up-the-first-machine).

If git can't reach the library, ask the owner to sign in with `gh auth login` or add an SSH key. Don't start a second library.

Leave all decisions to the owner. Don't run `discard`, `keep`, `accept`, `rollback`, `mode review`, `mode auto`, `share`, `pair`, `unpair`, or `uninstall` on any machine. Tell the owner to run `hangar open` on the machine they're using. Its dashboard shows every machine's changes within about a minute.

</details>

## "So what's the catch?"

Agent Hangar is at version 0.1 and one person uses it daily, on Linux. The tests pass on Linux, macOS, and Windows, but no one has run the background program on a real Mac or Windows PC yet.

Two limits are by design. The block on agents is a guardrail. It doesn't stop an agent from keeping or discarding a change. An agent runs as you, so the block stops an agent that follows instructions, and it does not stop a hostile process. Shared settings set keys and never remove one.

## Documentation

- [Guide](./docs/guide.md): set up machines, review changes, switch modes, import skills, and share settings.
- [How it works](./docs/how-it-works.md): what Agent Hangar manages on disk and how syncing works.
- [Security](./SECURITY.md): what each protection covers, and how to report a vulnerability.

## Contributing

One person maintains Agent Hangar. Small, focused bug fixes are the most likely to be merged. Read [CONTRIBUTING.md](./CONTRIBUTING.md) before you open a pull request.

## License

Agent Hangar is licensed under the [Apache License 2.0](./LICENSE). The binary includes other software and fonts, listed in [third-party notices](./docs/third-party-notices.md).
