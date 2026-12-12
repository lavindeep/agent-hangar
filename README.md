<h1 align="center">Agent Hangar</h1>

<p align="center">
  Keep Claude Code, Codex, and Antigravity in sync across your machines.<br>
  Review each change before it reaches another machine.
</p>

<p align="center">
  <a href="#install"><strong>Install</strong></a> ·
  <a href="#let-an-agent-set-it-up">Let an agent set it up</a> ·
  <a href="#try-it">Try the demo</a> ·
  <a href="./docs/guide.md">Guide</a> ·
  <a href="./SECURITY.md">Security</a>
</p>

![A change to the review skill on linuxbox, with the diff and the two machines that will receive it](./docs/changes.png)

Ask Claude Code on your laptop to add a regression check to your review skill. Read the diff, accept it, and Codex on your desktop will use the updated skill too.

Agent Hangar keeps your skills and global instructions in a private Git repository called your **library**. Edits to linked files take effect on that machine right away. In review mode, the default, you decide when they reach the rest.

- **Changes** shows the diff, where the edit is already live, and which machines will get it. Once you accept, online machines usually pick it up within a minute.
- **Machines** shows what each tool reads. Keep a laptop's instructions local or share them everywhere.
- **History** lets you roll back an accepted change. Offline machines catch up when they reconnect.

A single binary runs the sync service and the local dashboard. You use your own Git host. There's no Agent Hangar account or telemetry.

## Install

You need Git 2.40 or newer. Open each agent tool once so Agent Hangar can find it. If [Releases](https://github.com/lavindeep/agent-hangar/releases) has no download for your system, [build from source](#build-from-source).

**Linux and macOS** · The installer verifies the SHA-256 checksum and puts `hangar` in `~/.local/bin`. It shows how to add that folder to your `PATH` if needed.

```sh
curl -fsSLo hangar-install.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/install.sh && sh hangar-install.sh && rm hangar-install.sh
```

**Windows x64** · Turn on Developer Mode so Agent Hangar can create links. Download `hangar-windows-amd64.exe` from [Releases](https://github.com/lavindeep/agent-hangar/releases), rename it to `hangar.exe`, and put it in a folder on your `PATH`.

### Build from source

<details>
<summary>Linux and macOS</summary>

Install make, Go 1.27.4 or newer, Node 26, and pnpm.

```sh
git clone https://github.com/lavindeep/agent-hangar.git
cd agent-hangar
make
mkdir -p "$HOME/.local/bin"
install -m 755 hangar "$HOME/.local/bin/hangar"
```

Add `~/.local/bin` to your `PATH`. Use the installed copy for setup. Hooks and the background program use its full path.

</details>

## Connect your machines

**Use a private repository.** The first sync can upload files for review before you accept them. Agent Hangar holds back [recognized secrets](./SECURITY.md#what-each-protection-covers), but it can miss unfamiliar formats and skips binary files.

**Already have a library?** Run `hangar status` on a connected machine. Copy the address from the first line and use it on each new machine in place of the example below. Skip setup on machines that already show the right library.

```sh
hangar init git@github.com:you/agent-hangar-library.git
```

**Starting fresh?** Sign in to the [GitHub CLI](https://cli.github.com/) with `gh auth login` and let it configure Git. Run this on each machine with the same account. It finds the private repository `agent-hangar-library` or creates it if it's missing.

```sh
hangar init
```

You can also start with an empty private repository on any Git host and pass its address to `hangar init`. Use an SSH key or credential helper so Git can connect in the background. Keep tokens out of the address.

### Review your first change

```sh
hangar open
```

Check **Machines** for the tools you expect. In **Changes**, pick a skill and choose **Add to library**. If another machine already has a different version, you choose which one to use. Identical copies become links automatically.

Agent Hangar also supports Claude Code subagents and [selected settings](./docs/guide.md#share-settings) for Claude Code and Codex. Your tool logins stay on each machine. See [what changes on disk](./docs/how-it-works.md) for the files, hooks, and backups.

## Let an agent set it up

Give your agent this prompt on each machine.

> Set up Agent Hangar on this machine. Follow <https://github.com/lavindeep/agent-hangar#let-an-agent-set-it-up>. Reuse my private library if I have one. Leave every review decision to me.

<details>
<summary>Setup instructions for the agent</summary>

1. Follow [Install](#install). On Windows, wait for the owner to enable Developer Mode. Run `hangar status`. Skip `init` if this machine already uses the right library. Stop and tell the owner if it uses a different one.
2. Use the owner's clone address or the one from `hangar status` on a connected machine. For the default GitHub library, replace `OWNER` with the owner's username and run `gh repo view OWNER/agent-hangar-library --json isPrivate,nameWithOwner,url,sshUrl`. Verify the owner, name, and privacy. If you can't find an existing library, ask for its address.
3. Run `hangar init <address>` with the confirmed private address. Use plain `hangar init` only to start a new library on the owner's GitHub account. If Git can't connect, ask the owner to sign in or add an SSH key. Never create a second library to work around an access problem.
4. Run `hangar status` and `hangar changes`. Report the library, tools, and pending changes. Flag a [background program that didn't start](./docs/guide.md#set-up-the-first-machine). Ask the owner to run `hangar open`.

Leave the dashboard and all decisions to the owner. Don't accept, keep, discard, roll back, change modes, share the dashboard, pair or unpair devices, or uninstall.

</details>

## Try it

The demo runs three pretend machines against a local Git repository on Linux or macOS. It leaves your tools and private library alone. With `hangar` installed or a release available, run this in a fresh folder.

```sh
curl -fsSLo hangar-demo.sh https://raw.githubusercontent.com/lavindeep/agent-hangar/main/scripts/demo.sh && bash hangar-demo.sh
```

From a [source build](#build-from-source), run `scripts/demo.sh` instead.

Open [linuxbox](http://127.0.0.1:4801), select **release-notes**, and choose **Add to library**. Within about a minute, look for the skill in **Library** on [macbook](http://127.0.0.1:4802). Try **History → Roll back**. When you're done, run the **Clean up** command the demo printed.

## Daily use

Run `hangar changes` to list pending changes, then `hangar diff 1` to read the first one. Use `hangar sync` to check now or `hangar help` for all commands.

- **Update** by rerunning the installer. On Windows, run `hangar service uninstall`, replace `hangar.exe`, then run `hangar service install`.
- **Uninstall** with `hangar uninstall` on each machine. Your tools keep regular copies of their files and your repository stays intact. See [removal and recovery](./docs/guide.md#stop-using-agent-hangar).

**Platform support** · Background sync has been tested on Linux, macOS, and Windows. On macOS and Windows, run `hangar open` after your next sign-in. If the dashboard doesn't open, follow the [startup instructions](./docs/guide.md#set-up-the-first-machine).

[Guide](./docs/guide.md) · [How it works](./docs/how-it-works.md) · [Contributing](./CONTRIBUTING.md) · [Apache 2.0](./LICENSE) · [Third-party notices](./docs/third-party-notices.md)
