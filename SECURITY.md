# Security policy

## Report a vulnerability

Report a vulnerability privately with the **Report a vulnerability** button on the repository's [Security tab](https://github.com/lavindeep/agent-hangar/security). Do not open a public issue.

Include the version from `hangar version`, your operating system, and the steps that show the problem.

## Supported versions

Security fixes land on `main` and in the next release. Only the latest release receives them.

## What each protection covers

- **The dashboard.** The dashboard listens on `127.0.0.1` only. A request counts as this machine's only when its `Host` header names this machine and no proxy passed it on. Any other request needs the cookie of a paired device, which blocks DNS rebinding. The dashboard requires a page token for every action except pairing. A browser can submit a pairing code only from the dashboard's own site. Reading the dashboard changes nothing, and another site can't show it in a frame.
- **Access from another device.** Reaching the dashboard from another device is off until you run `hangar share`, which puts it on your tailnet with Tailscale Serve. A device that opens the address gets only a pairing page until someone types a one-time code from `hangar share` or `hangar pair`. A code works once, for 10 minutes, and five wrong tries use it up. Each paired device keeps its own cookie, and the machine keeps only a hash of it. A paired device can accept changes, so unpair a device you no longer trust with `hangar unpair`. A browser sends the cookie to every port of the machine's tailnet name, so another app that Tailscale serves under that name can read it. A forward that adds no forwarding headers, such as `tailscale serve --tcp` or a proxy that sends 127.0.0.1 as the name, looks like this machine to the dashboard and needs no pairing. The forward `hangar share` sets up adds them. Pairing follows [T3 Code](https://github.com/pingdotgg/t3code).
- **The secret check.** The secret check looks for well-known key formats in text and holds a match on its machine. It is a safety net, and it can miss a secret in an unusual format. It skips binary files, so a binary file up to 32 MiB is uploaded without a secret scan. It holds any file larger than 32 MiB, and any link added to the library, because a link shows each machine whatever it points to there.
- **Program updates.** Treat write access to the library as permission to request an update. Each machine checks the latest stable release at [Agent Hangar on GitHub](https://github.com/lavindeep/agent-hangar/releases) itself. It downloads only a newer release for its own system, checks GitHub's SHA-256 digest and verifies the program's version. The library can't supply a download address, executable, command or checksum. Development builds skip these updates.
- **The agent guard.** A hook in each tool checks shell commands, and the command line runs the owner's commands only from an interactive terminal that no agent tool started. Claude Code, Codex and Antigravity each mark the shells their agents use, and the command line refuses in any shell that carries that mark, even one with a terminal. Together they stop an agent that follows instructions from running those commands. Neither checks who clicks in the dashboard, so they don't stop an agent that drives a browser. An agent runs as you, so the guard is not a security boundary against a hostile process.
- **Changes that wait.** Each machine pushes its changes that wait to your repository under `refs/hangar/`, outside the `main` branch, so that you can review them from any machine. Keep that repository private.
- **Imported skills.** Importing a skill from someone else's repository copies code that agents will run. Agent Hangar pins the copy to a commit, holds it until a person accepts it, and shows where it came from. It copies only plain files from that folder of the repository, up to 32 MiB in all, and leaves out links.

## In scope

Report anything that lets:

- Content reach another machine's tools without being accepted.
- A file of yours be overwritten or deleted without a backup or a choice.
- A held secret be uploaded.
- Agent Hangar write outside the library and the tool folders it manages.
- A web page reach the local dashboard.
- A device that isn't paired read or change anything through a shared dashboard.
- A machine install anything other than the latest stable release from Agent Hangar's releases on GitHub.

## Out of scope

- A process that already runs as you and gets around the agent guard. The guard is a guardrail, as described above.
- A secret in a format that the secret check does not know. Open a normal issue to ask for a new format.
