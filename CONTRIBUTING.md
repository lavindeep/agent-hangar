# Contributing to Agent Hangar

Bug reports, ideas, and pull requests are welcome. For a change larger than a bug fix, open an issue first, so we can agree on the approach before you write the code.

Report a security problem privately, as [SECURITY.md](SECURITY.md) describes. Do not open a public issue for one.

## Build and test

You need Go 1.27 or newer, Node 26, pnpm, and git 2.40 or newer.

Run every check:

```sh
make test
```

`make test` runs `go vet`, `go test`, and the dashboard type check. The same checks run on Linux, macOS, and Windows for every pull request.

Build the dashboard and the `hangar` binary:

```sh
make
```

To see a change working, run `scripts/demo.sh`. It starts three pretend machines in a temporary folder and touches nothing else on your machine.

To work on the dashboard against mock data, run `pnpm dev` inside `web/`.

## Repository layout

- `cmd/hangar`: the command line.
- `internal/hangar`: the engine. Its tests run several pretend machines against one local repository.
- `internal/place`: links, backups, settings merges, and hook installation.
- `internal/server`: the local HTTP API that the dashboard calls.
- `internal/hook`: what the agent tools run.
- `internal/checks`: the secret check and the format checks.
- `internal/manifest`: the `hangar.toml` file.
- `internal/gitx`: running git.
- `web/`: the React dashboard, which is built into the binary.

## Pull requests

- Make sure `make test` passes.
- Say what was wrong, what changes for a person using Agent Hangar, and how you checked it. The pull request template has a heading for each.
- Write a focused test for the behaviour you change. A test for the engine belongs in `internal/hangar` and goes through the same calls the command line makes.
- Ask before you add a dependency. The Go side has one dependency, a TOML parser, on purpose.
- Give the pull request a [Conventional Commits](https://www.conventionalcommits.org/) title, such as `fix: keep a rolled-back edit from returning`. Pull requests are squashed, and the title becomes the commit message.
- Add a line to [CHANGELOG.md](CHANGELOG.md) when a user can notice the change.

## Conduct and licence

The [code of conduct](CODE_OF_CONDUCT.md) applies to issues, pull requests, and every other project space.

Agent Hangar is released under the [Apache License 2.0](LICENSE). By contributing, you agree that your contribution is released under the same licence.
