# Contributing

One person maintains Agent Hangar, and review time is the limit. A pull request takes longer to review than to write.

Bug fixes from people who use Agent Hangar are welcome. For a feature, a new tool, or a redesign, open an issue first. A feature pull request with no agreed issue will probably be closed.

Report a security problem privately, as [SECURITY.md](./SECURITY.md) describes.

## Rules for a pull request

- **One problem per pull request.** Cleanup and a second fix go in their own pull requests.
- **Show that it works.** Say how you found the bug, how you checked the fix, and what you saw. "Tests pass" is not evidence. A dashboard change needs before and after screenshots.
- **Add a focused test** for the behaviour you change. A test for the engine belongs in `internal/hangar` and goes through the same calls the command line makes.
- **Ask before you add a dependency.** The Go side has one dependency, a TOML parser, on purpose.
- **Use a Conventional Commits title**, such as `fix: keep a rolled-back edit from returning`. Pull requests are squashed, and the title becomes the commit message.

By contributing, you agree that your contribution is released under the [Apache License 2.0](./LICENSE).

## Setup

You need make, Go 1.27.4 or newer, Node 26, pnpm, and git 2.40 or newer.

```sh
make test          # go vet, go test, and the dashboard type check
gofmt -l .         # CI fails if this prints a file
make               # build the dashboard, then the hangar binary
scripts/demo.sh    # three pretend machines in a temporary folder
```

To work on the dashboard against mock data, run `pnpm dev` inside `web/`.

If an AI agent writes your change, it reads [AGENTS.md](./AGENTS.md). That file also lists the places a change tends to miss.

## Layout

- `cmd/hangar`: the command line.
- `internal/hangar`: the engine. Its tests run several pretend machines against one local repository.
- `internal/place`: links, backups, settings merges, and hook installation.
- `internal/server`: the local HTTP API that the dashboard calls.
- `internal/api`: the JSON the API sends. `web/src/api/types.ts` is its TypeScript side.
- `internal/hook`: what the agent tools run.
- `internal/checks`: the secret check and the format checks.
- `internal/manifest`: the `hangar.toml` file.
- `internal/tools`: where each agent tool keeps its files.
- `internal/service`: running in the background on Linux, macOS, and Windows.
- `internal/update`: downloading, checking, and installing a release.
- `internal/gitx`: running git.
- `internal/testutil`: short checks the tests share.
- `web/`: the React dashboard. `internal/web` embeds the built dashboard in the binary.
