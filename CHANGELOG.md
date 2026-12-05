# Changelog

This file lists the changes in each release that a user of Agent Hangar can notice.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## Unreleased

The first version.

### Added

- Sync of global instructions, skills, subagents, and shared settings for Claude Code, Codex, and Antigravity through a private git repository.
- Review before anything spreads. An edit is live on its own machine at once and waits as a change, with a diff, until you accept it.
- Rollback of any accepted change from the history.
- Review mode and auto mode. Imported skills and shared settings always wait for you.
- A check that holds content that looks like a key, a token, or a private key on its machine.
- A local dashboard that shows every machine, with optional access from other devices through `tailscale serve`.
- A guard that stops agents from accepting, discarding, or rolling back changes.
- Import of a skill from another repository, pinned to a commit.
- Different instructions, skills, or subagents for one tool, one machine, or one target.
- `scripts/demo.sh`, which runs three pretend machines in a temporary folder.
