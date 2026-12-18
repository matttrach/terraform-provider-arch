# Releasing

Releases are automated with [release-please](https://github.com/googleapis/release-please). Nobody
pushes tags or edits `CHANGELOG.md` by hand.

## How it works

```mermaid
flowchart LR
  pr["Pull request with a Conventional Commit title"] -- "CI passed, auto-merged by squash" --> main
  main -- "release workflow" --> rpr["Release pull request: chore: release X.Y.Z"]
  rpr --> e2e["E2E run of its head merged into main"]
  e2e -- "passed" --> rc["Tag vX.Y.Z-rc.N and publish a prerelease"]
  rc -- "checks green" --> merge["Merged by the release App"]
  merge --> rel["Tag vX.Y.Z and GitHub release"]
  rel --> gor["GoReleaser attaches the builds"]
```

1. Pull requests are squash merged, so their titles become the commits on `main`. Titles follow
   [Conventional Commits](https://www.conventionalcommits.org/). Nothing checks them yet, so a
   title that isn't conventional is just left out of the changelog. The auto-merge workflow
   (`.github/workflows/auto-merge.yml`) turns on auto-merge for each pull request to `main`, so
   it merges as soon as the Tests workflow's `CI` check passes, which the `main` ruleset
   requires. If GitHub leaves one open after `CI` passes, the workflow runs again when the
   Tests workflow completes and merges it. Drafts, pull requests to other branches (such as
   the upper pull requests of a stack), the release pull request and pull requests that change
   `.github/workflows` are left for a person to merge.
   `gh variable set AUTO_MERGE --body false` stops it turning auto-merge on for new pull
   requests.
2. On every push to `main`, the release workflow (`.github/workflows/release.yml`) runs
   release-please. It opens, or updates, a pull request titled `chore: release X.Y.Z`. That pull
   request bumps the version in `.release-please-manifest.json` and `version.txt`, and adds the
   changes since the last release to `CHANGELOG.md`.
3. In the same run, the workflow calls the e2e workflow on the release pull request's head
   merged into `main`'s current head, in the `e2e-nightly` environment, which has no reviewers.
   The e2e job makes that merge itself rather than waiting for GitHub's test merge commit, which
   can lag behind `main` for a long time. The merge is what the squash merge releases: after a
   commit release-please doesn't list, the pull request's head stays behind `main`. Its result
   shows on the pull request as the `E2E: bird_photography` status. E2E runs wait for each other;
   if several merges update the release pull request while one runs, only the newest update gets
   the next run. When release-please leaves the pull request the same (after a commit it doesn't
   list, such as `ci` or `docs`, or when the run is re-run), the workflow tests the open release
   pull request anyway, unless its e2e run passed already with `main` at the same commit; then it
   only merges it. So to retry a failed e2e run, re-run the release workflow, or run it from the
   Actions tab.
4. When the e2e run passes, the workflow tags a release candidate of the version in the pull
   request's title at `main`'s head, `vX.Y.Z-rc.1` and then `rc.2` and so on, one for each
   passing run. `main`'s head has the code the e2e run tested, since the pull request only adds
   the changelog and version files. GoReleaser builds it with `.goreleaser.rc.yml` and the
   workflow publishes it as a prerelease, which isn't marked as the latest release. See
   [Release candidates](#release-candidates).
5. Then the workflow waits for the pull request's other checks, and merges it
   if they pass too and nothing was pushed to it or to `main` since the tested commit (after a
   push to `main`, that push's run tests and merges it). So every `feat` or `fix`
   merge becomes a release once it passes e2e, and merges that land during a run are released
   together. You can still merge the release pull request by hand; then it skips the e2e run.
6. The merge is a push to `main`, so the release workflow runs again: release-please tags the
   merge commit `vX.Y.Z` and creates a draft GitHub release with the changelog entry as its notes.
7. In that run, GoReleaser builds the provider, uploads the zips, `SHA256SUMS` and the registry
   manifest to the draft, and publishes it. It keeps release-please's notes. The repository has
   immutable releases, so files can only be added while the release is a draft; once published, a
   release and its tag can't change.

To hold releases back for a while, run `gh variable set RELEASE_AUTO_MERGE --body false`. The
release pull request is still tested, but it keeps collecting changes until you merge it or
delete the variable (`gh variable delete RELEASE_AUTO_MERGE`). Don't push
to the release pull request yourself: the release workflow only runs on pushes to `main`, so
your commit isn't tested or merged, and release-please replaces it on the next push to `main`.

## Release candidates

Each passing e2e run of the release pull request makes a release candidate (step 4), so the
builds can be tried before the release. The tag numbers count up per version, from `rc.1`. A
re-run with the same `main` reuses the tag already on that commit, and does nothing once its
prerelease is published. If GoReleaser fails, the prerelease stays a draft; re-run the job and
it replaces the draft. Merging the release pull request makes the release itself, from the
merge commit, with release-please's notes; the candidates stay as prereleases. The merge waits
for the candidate, so the candidate comes first, but a failed candidate doesn't stop the merge.

While releases merge on their own, each release gets one candidate just before it. To let
candidates collect before a release, such as 1.0.0:

1. Run `gh variable set RELEASE_AUTO_MERGE --body false`, so the release pull request stays
   open.
2. End the next pull request's description with a `Release-As: 1.0.0` line. The squash commit
   message is the description, so the line becomes a footer of the commit on `main`, the release
   pull request is titled `chore: release 1.0.0`, and its candidates are `v1.0.0-rc.N`.
3. Every merge to `main` starts an e2e run of the release pull request, and each passing run
   tags the next candidate. Merge the release pull request when the candidates are good (for
   1.0.0, after three e2e runs of `main` in a row pass; see M29 in `plans/roadmap.md`), and
   then delete the variable (`gh variable delete RELEASE_AUTO_MERGE`).

## The release App

release-please and the merge use a GitHub App's installation token rather than the workflow's
`GITHUB_TOKEN`, because GitHub doesn't start workflows for what the `GITHUB_TOKEN` does: a merge
made with it wouldn't start the release workflow, and the test runs of a pull request opened
with it wait for a maintainer to approve them.

[infra/github](infra/github/README.md#the-release-app) sets it up: a script creates the App
from its manifest and installs it on the repository, and Terraform gives the release workflow
its client id (the `RELEASE_APP_CLIENT_ID` variable) and private key (the
`RELEASE_APP_PRIVATE_KEY` secret). The App can read and write contents, pull requests and
issues, and has no webhook.

Without `RELEASE_APP_CLIENT_ID`, release-please uses the `GITHUB_TOKEN` as before, the e2e run
still reports on the release pull request, and merging it is left to you.

The auto-merge workflow turns auto-merge on with the same App, for the same reason: the App
makes the merge, so the push to `main` starts the release workflow. The App has no `workflows`
permission, so it can't merge pull requests that change `.github/workflows`; the auto-merge
workflow leaves those to you.

## Versions

The project is pre-1.0, so the version bump is:

| Commit type                                          | Bump                     | In the changelog                       |
| ---------------------------------------------------- | ------------------------ | -------------------------------------- |
| `feat`                                               | minor (0.14.0 to 0.15.0) | Features                               |
| `fix`                                                | patch (0.14.0 to 0.14.1) | Bug Fixes                              |
| `feat!`, `fix!` or a `BREAKING CHANGE:` footer       | minor                    | Features or Bug Fixes, marked breaking |
| `docs`, `test`, `chore`, `ci`, `refactor` and others | none                     | not listed                             |

Only `feat` and `fix` changes start a release. Use them only for changes to the provider
(`internal/`), and describe the change for users in the pull request title, since it becomes the
changelog line.

To release a specific version instead, add a `Release-As: X.Y.Z` footer to a commit on `main`.

## Notes

- The tag is created with the App's token, so it could start workflows, but no workflow runs on
  tags: the release pull request was already tested.
- Without the App, the `GITHUB_TOKEN` needs permission to create pull requests. `infra/github`
  sets it (`can_approve_pull_request_reviews`).
- Releases aren't GPG signed or published to the Terraform Registry yet.
- If GoReleaser fails, the release stays a draft. Fix the cause and re-run the failed job; it
  finds the same draft again. Don't publish the draft by hand, since a published release can't
  get its files afterwards.
