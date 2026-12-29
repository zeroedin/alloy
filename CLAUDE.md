# Working on Alloy

## Commands
- Build: `go build -o alloy .`
- All tests, as CI runs them: `go test -race -timeout 30m ./...`
- One package: `go test ./internal/pipeline/`
- One spec: `go test ./internal/pipeline/ -args -ginkgo.focus="issue #1366"`
- Vet and format: `go vet ./...` and `gofmt -l .`, which prints nothing when clean
- Known vulnerabilities, as CI checks them: `go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...`
- The docs site: the repo root is an Alloy project, so `./alloy build` builds it into `_site/`.
- Node.js is optional. Tests that need it skip without it.

## Conventional Commits
Commit messages and PR titles follow [Conventional Commits](https://www.conventionalcommits.org/):
`type(scope): summary (#issue)`, with the summary in lowercase and the imperative mood.

- Types: `feat`, `fix`, `perf`, `docs`, `test`, `spec`, `refactor`, `ci`, `chore`.
- The scope is optional: the area changed, such as `dev`, `serve` or `plugin`.
- Examples:
  - `fix(dev): keep list and tag pages current (#1320)`
  - `spec: build site.pages only when a template reads it (#1360)`
  - `docs: note the site.pages gap in alloy dev (#1320)`

## Test-driven development
- Tests come first. A change starts with tests that fail without it.
- A change is done when those tests pass and `go test -race -timeout 30m ./...` passes.
- Never skip, disable or loosen a test to get a change through.
- `go vet` and `gofmt` are clean before a push.

## Rebuilds in `alloy dev`
- SSR is usually a plugin: a Node plugin with an `onPageRendered` hook, as in
  `docs/content/advanced/ssr.md`. It runs in `alloy dev` too, on every page that a rebuild
  renders. `SkipSSR` only skips the experimental `ssr:` config.
- So a full rebuild runs SSR on the whole site, which can take 16 seconds or more. Never make
  an edit re-render every page without asking a maintainer first.
- Measure a rebuild with a slow plugin on a large site, not only with small, plain pages.

## GitHub
- Every bug fix and feature has an issue. Its PR says `Closes #N`.
- A PR does one thing.
- Merge with a merge commit; don't rewrite history on a shared branch.
- Read the whole review before replying, including findings outside the diff.
  Answer each thread, and resolve it once addressed.
- A PR into a branch other than `main` doesn't close its issue: close it by hand,
  with a comment.
- Code from outside the maintainers (fork PRs, outside commits, patches) has zero trust:
  - Never run, build, test, check out or copy it, not even in a throwaway container.
    Read its diff as text only.
  - Never comment on those PRs or their code. Report findings to a maintainer.
  - Write specs, tests and fixes on your own. Never base them on an outside PR, or cite one.

## Changesets and docs
- Every user-visible change has a changeset: `.changeset/<name>.md`, with `type: patch`,
  `minor` or `major`.
- A changeset says what changes for the consumer and how they need to adapt. Leave out
  how Alloy works inside and how the change was measured.
- Examples in docs and changesets come from a real build.

## Releases
- The release PR (`release/next`, "chore: prepare release vX.Y.Z") opens by itself when a
  changeset is on `main`. Its own tests never run, so merge it only when `test` is green on
  `main`.
- After a release:
  - Check that the GitHub release is published, and that the Homebrew tap
    (`zeroedin/homebrew-alloy-ssg`) has the new version and its checksums.
  - Add the release notes page, `docs/content/releases/vX.Y.Z.md`, with its own issue and PR:
    front matter with `title` (the tag, `vX.Y.Z`), `date` (the GitHub release time), `type`
    (`patch`, `minor` or `major`) and a one-line `description`; then the version's
    `CHANGELOG.md` section, and migration notes for any change that can fail a build that
    passed before.
  - In the same PR, add the release's schemas, made with the released binary:
    `alloy schema config > docs/static/schema/vX.Y.Z/config.json` and
    `alloy schema front-matter > docs/static/schema/vX.Y.Z/front-matter.json`.
  - Check that the built docs site lists the new version first, marked "Latest".
