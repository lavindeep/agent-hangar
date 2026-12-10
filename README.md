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

The script creates three pretend machines (`linuxbox`, `macbook`, and `gaming-pc`) in a temporary folder and starts two dashboards at `http://127.0.0.1:4801` and `http://127.0.0.1:4802`. It reads and writes nothing outside that folder. When `hangar` isn't installed, the script downloads it into the same folder. The command keeps the script as `hangar-demo.sh` in the folder you ran it from. Run `bash hangar-demo.sh` again to start over. The script runs on Linux and macOS.

## Install

On Linux or macOS:

```sh
curl -fsSLo hangar-install.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/install.sh && sh hangar-install.sh && rm hangar-install.sh
```

The script downloads the latest release, checks it against the release's checksums, and puts `hangar` in `~/.local/bin`. When that folder isn't on your PATH, the script says how to add it, with the command to run in zsh, bash and fish. On Windows, download `hangar-windows-amd64.exe` from the [releases page](https://github.com/lavindeep/agent-hangar/releases), rename it to `hangar.exe`, and put it in a folder on your PATH. Windows also needs Developer Mode, which lets Agent Hangar create links. Every system needs git 2.40 or newer.

Start the library on your first machine and open the dashboard:

```sh
hangar init
hangar open
```

With the GitHub CLI signed in, `hangar init` uses the private repository `agent-hangar-library` on your GitHub account, and creates it if it isn't there. Otherwise, create an empty private repository and run `hangar init <address>`.

On each other machine, install `hangar` and run the same command as on the first machine: `hangar init` with the GitHub CLI signed in to the same account, or `hangar init <address>` with the same address. `hangar status` on any machine that has Agent Hangar prints the library's address. Each machine needs git access to the repository without a password prompt, because Agent Hangar runs git in the background. Over https, sign in with `gh auth login` and let it set up git, or use a credential helper. Over ssh, add the machine's SSH key to your account. With the GitHub CLI, `hangar init` uses the protocol you chose in `gh auth login`. The [guide](./docs/guide.md) covers what happens to the files each machine already has.

To build from source, follow the setup in [CONTRIBUTING.md](./CONTRIBUTING.md), then copy the built `hangar` into a folder on your PATH, such as `~/.local/bin`, before you run `hangar init`. `hangar init` points the background program and the tools' hooks at the copy it ran.

### Update

Run the install command again. When Agent Hangar runs in the background, it restarts on the new version. On Windows, run `hangar service uninstall`, replace `hangar.exe`, then run `hangar service install`.

### Uninstall

```sh
hangar uninstall
```

Each tool keeps a real copy of every file it reads, Agent Hangar's hooks leave each tool, and the other machines stop listing this machine. Then delete the `hangar` binary. The library stays as it is. If you already deleted the binary or the repository, follow [these steps](./docs/guide.md#if-the-binary-or-the-repository-is-already-gone).

## Let an agent set it up

You can ask an agent to do the setup, such as with "Set up Agent Hangar on my machines by following the 'Let an agent set it up' section of github.com/lavindeep/agent-hangar". Setup adds Agent Hangar's hooks to each tool it finds. Each machine's first sync can upload its instructions, skills, and subagents to your repository for you to review, so the repository must be private.

If you are an agent doing this setup for the owner:

1. On each machine, install `hangar` as [Install](#install) says.
2. On the first machine, if the owner gave you an address, confirm with them that the repository is empty and private, then run `hangar init <address>`. Otherwise, with the GitHub CLI signed in, run `hangar init`. Without it, ask the owner once for the address of an empty private repository, and wait.
3. On each other machine, run the same command as on the first machine: `hangar init` with the GitHub CLI signed in to the same account, or `hangar init <address>` with the same address.
4. On each machine, run `hangar status` and `hangar changes`.

Stop and ask the owner when git can't reach the repository from a machine: they sign in with `gh auth login` or add an SSH key. Never put a token in the address, because Agent Hangar saves the address in plain text on the machine. On Windows, stop until the owner turns on Developer Mode. After `hangar init`, every file that waits is the owner's to decide. Don't run `discard` or `keep`, or the owner's commands `accept`, `rollback`, `mode review`, `mode auto`, `share`, `pair`, `unpair` and `uninstall`, on this machine or on another one over ssh.

Then tell the owner the library's address and that the repository is private, and what waits on which machine from `hangar changes`. If `hangar init` said the background program isn't running on a machine, name that machine, and point to the [guide](./docs/guide.md#set-up-the-first-machine) for what to do. Nothing that waits has reached another machine's tools. Tell the owner where to review: on the machine they are at, `hangar open` opens a dashboard that shows every machine's changes, so don't give them another machine's `127.0.0.1` address. The machine added last shows up there within about a minute, or within a few seconds after `hangar sync` on the machine they are at. In a terminal they opened themselves, `hangar changes` and `hangar accept <number>` work too.

## "So what's the catch?"

Agent Hangar is at version 0.1 and one person uses it daily, on Linux. The tests pass on Linux, macOS, and Windows, but no one has run the background program on a real Mac or Windows PC yet.

Two limits are by design. The block on agents is a guardrail. An agent runs as you, so the block stops an agent that follows instructions, and it does not stop a hostile process. Shared settings set keys and never remove one.

## Documentation

- [Guide](./docs/guide.md): set up machines, review changes, switch modes, import skills, and share settings.
- [How it works](./docs/how-it-works.md): what Agent Hangar manages on disk and how syncing works.
- [Security](./SECURITY.md): what each protection covers, and how to report a vulnerability.

## Contributing

One person maintains Agent Hangar. Small, focused bug fixes are the most likely to be merged. Read [CONTRIBUTING.md](./CONTRIBUTING.md) before you open a pull request.

## License

Agent Hangar is licensed under the [Apache License 2.0](./LICENSE). The binary includes other software and fonts, listed in [third-party notices](./docs/third-party-notices.md).
