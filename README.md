<h1 align="center">Agent Hangar</h1>

<p align="center">One agent setup on every machine you own. Nothing spreads until you accept it.</p>

<p align="center">
  <a href="#try-it-in-two-minutes"><strong>Try it</strong></a> ·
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

## Try it in two minutes

On Linux or macOS, with the build tools from [Install](#install):

```sh
git clone https://github.com/lavindeep/agent-hangar.git
cd agent-hangar
make
scripts/demo.sh
```

The script creates three pretend machines (`linuxbox`, `macbook`, and `gaming-pc`) in a temporary folder and starts two dashboards at `http://127.0.0.1:4801` and `http://127.0.0.1:4802`. It reads and writes nothing outside that folder. The dashboards run until you stop them with the command the script prints, and running the script again starts over.

## Install

There is no tagged release yet, so build from source. The build needs make, Go 1.27.4 or newer, Node 26, and pnpm. The result is one file named `hangar` that needs only git 2.40 or newer.

```sh
git clone https://github.com/lavindeep/agent-hangar.git
cd agent-hangar
make
mkdir -p ~/.local/bin
install -m 755 hangar ~/.local/bin/hangar
```

Install `hangar` where it will stay before you run `hangar init`. The hooks and the background program run it from that exact location. Put that folder on your `PATH` so that you can type `hangar`.

On Windows, run `make release` on Linux, macOS, or WSL with the build tools, and copy `dist/hangar-windows-amd64.exe` into a folder on your `PATH` as `hangar.exe`. Turn on Developer Mode first, so that Agent Hangar can create links.

Then start the library and open the dashboard:

```sh
hangar init git@github.com:you/agent-hangar-library.git
hangar open
```

Use the address of an empty private repository of your own. Run the same `hangar init` on each other machine. The [guide](./docs/guide.md) covers what each machine needs first, and what happens to the files it already has.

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
