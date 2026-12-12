# Contributing to musicTUI

Thank you for your interest in musicTUI. Before opening an issue or pull
request, please read this policy so nobody wastes time.

## Maintenance expectations

This project is solo-maintained in spare time on a **best-effort** basis. There
is no SLA, guaranteed response timeline, or commercial support.

## What we accept: bug fixes only (issue first)

External pull requests are **only accepted for confirmed bug fixes**:

1. Search existing [Issues](https://github.com/iamteedoh/musicTUI/issues)
   and [Discussions](https://github.com/iamteedoh/musicTUI/discussions)
   first.
2. Open a [Bug Report](https://github.com/iamteedoh/musicTUI/issues/new?template=bug_report.yml)
   with clear reproduction steps and redacted environment details.
3. **Wait for the maintainer to confirm the bug** (adds the `confirmed` or
   `accepted` label) before writing code.
4. Reference the confirmed issue in your pull request body using a GitHub closing
   keyword (for example, `Fixes #123`).

**Unsolicited pull requests** — including feature PRs, speculative refactors,
or PRs that do not link an open `confirmed` or `accepted` issue — **are closed
automatically without review**.

## Feature requests (GitHub Discussions only)

Do not open GitHub Issues or pull requests for feature requests.

- Propose new features and enhancements in
  [GitHub Discussions (Ideas)](https://github.com/iamteedoh/musicTUI/discussions/categories/ideas).
- Ask usage questions in
  [GitHub Discussions (Q&A)](https://github.com/iamteedoh/musicTUI/discussions/categories/q-a).
- If the maintainer decides to adopt an idea, it will be promoted to a tracked
  issue. External feature PRs are only considered if an issue is explicitly
  labeled `accepted`.

## Forking is welcomed and encouraged

This project is free software under the [GNU Affero General Public License v3.0](LICENSE).
If you need a feature that is out of scope here, **please fork the repository
and customize it for your workflow**.

- **No support for forks:** Bugs, questions, or build issues from modified forks
  cannot be supported in this repository.
- **Distinguish your fork:** In line with AGPLv3 §7(b)/(c) and good open-source
  etiquette, rename or clearly distinguish modified forks so users do not
  confuse them with official releases or report fork bugs upstream.

## AI-assisted contributions

You are 100% responsible for every line of code you submit, regardless of what
tools helped write it.

- **Mandatory disclosure:** Complete the **AI Assistance Disclosure** section in
  the pull request template honestly.
- **Strict quality bar:** You must understand every line changed, keep the diff
  minimal and strictly scoped to the confirmed issue, and locally run and verify
  the full validation suite below before opening a PR.
- **Zero tolerance for unverified AI output:** Speculative, bloated, unverified,
  or hallucinated AI-generated PRs will be closed immediately without review,
  and repeat offenders may be blocked from the repository.
- **Clean git history:** Do not include AI co-author trailers or attribution
  boilerplate in commit messages or PR titles.

## Prerequisites

musicTUI is a Go program that embeds a small Rust audio bridge, so you need both
toolchains:

- **Go** — the version in [`go.mod`](go.mod) or newer
- **Rust** — stable toolchain (`rustup`)
- **Linux only:** ALSA headers — `sudo apt-get install libasound2-dev`
  (or your distro's equivalent)
- **Windows only:** the Visual Studio C++ build tools. Rust's default Windows
  target links with MSVC's `link.exe`, which `rustup` does **not** install:
  `winget install --id Microsoft.VisualStudio.2022.BuildTools --override "--wait --quiet --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended"`
  (or `rustup default stable-gnu` to avoid Visual Studio entirely)

## Build & run

[`tools/build`](tools/build) builds the Rust bridge, embeds it into the Go
binary and stamps the version. It's a Go program, so it runs the same way on
every platform:

```sh
go run ./tools/build          # -> dist/musicTUI[.exe] (bridge embedded)
./dist/musicTUI
```

On Linux and macOS, `make build` / `make test` / `make clean` wrap it. Windows
has no `make` — call `go run ./tools/build` directly.

A bare `go build` is **not** enough: it skips the Rust bridge, so the binary
prints `Warning: player-bridge not found` and reports **No audio engine
available** at playback. Always build through `tools/build`.

## Test & lint

```sh
go run ./tools/build test   # go test ./...  +  cargo test (bridge)
go test ./...               # Go tests only
gofmt -l .                  # should print nothing; run `gofmt -w .` to fix
go vet ./...                # static checks
```

## Testing onboarding

The first-run setup wizard only opens when no `client_id` is configured. Point
`--config-dir` at an empty directory to get a clean first run without touching
your real profile:

```sh
./dist/musicTUI --config-dir /tmp/musictui-test
```

CI runs the same checks (build, `gofmt`, `go vet`, Go + Rust tests), a secret
scan (gitleaks), and a community-files check on every pull request. Please make
sure `make test` and `gofmt` are clean before opening a PR.

## Project layout

- `main.go`, `internal/tui/` — the Bubble Tea TUI (playback, onboarding, views)
- `internal/spotify/` — Spotify playback OAuth (PKCE) + Web API client
- `internal/audio/`, `bridge/` — the Go audio engine and the Rust `player-bridge`
- `internal/importcore/` — the self-contained library-import engine
  (importer, matching, OAuth loopback, YouTube/Spotify service clients)
- `internal/importbackend/` — the TUI-facing wrapper around `importcore`
- `cmd/musictui-import/` — a standalone CLI for the import engine

## Pull request process

1. Confirm there is an open issue labeled `confirmed` or `accepted`.
2. Create a focused branch from `main`.
3. Make the smallest complete fix, add or update focused tests, and update docs
   only where relevant.
4. Run the full validation suite locally and record your verification in the PR.
5. Use a [Conventional Commit](https://www.conventionalcommits.org/) PR title
   (`fix:`, `docs:`, `test:`, `refactor:`, `ci:`, `chore:`). The PR title
   becomes the squash commit subject and drives `release-please`.
6. Complete every section of `.github/pull_request_template.md`, including
   `Fixes #<issue>` and the AI Assistance Disclosure.
7. Include `SPDX-License-Identifier: AGPL-3.0-or-later` within the first 8 lines
   of any newly added source file.
8. Wait for CI checks to pass (external fork CI runs require maintainer
   approval).

## Security vulnerabilities

**Do not open public issues or pull requests for security vulnerabilities.**
Follow [SECURITY.md](SECURITY.md) to report vulnerabilities privately.

## License (inbound = outbound)

By submitting a pull request, patch, or other contribution to this repository,
you confirm that you have the right to contribute the work and agree that your
contributions are licensed under the project's
[GNU Affero General Public License v3.0](LICENSE) (inbound = outbound, no CLA
required).
