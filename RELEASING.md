# Releasing

Releases are automated with [release-please](https://github.com/googleapis/release-please). Nobody
pushes tags or edits `CHANGELOG.md` by hand.

## How it works

```mermaid
flowchart LR
  pr["Pull request with a Conventional Commit title"] -- "squash merge" --> main
  main -- "release workflow" --> rpr["Release pull request: chore: release X.Y.Z"]
  rpr -- "merge" --> rel["Tag vX.Y.Z and GitHub release"]
  rel --> gor["GoReleaser attaches the builds"]
  gor --> e2e["E2E run, waiting for a reviewer"]
```

1. Pull requests are squash merged, so their titles become the commits on `main`. Titles follow
   [Conventional Commits](https://www.conventionalcommits.org/). Nothing checks them yet, so a
   title that isn't conventional is just left out of the changelog.
2. On every push to `main`, the release workflow (`.github/workflows/release.yml`) runs
   release-please. It opens, or updates, a pull request titled `chore: release X.Y.Z`. That pull
   request bumps the version in `.release-please-manifest.json` and `version.txt`, and adds the
   changes since the last release to `CHANGELOG.md`.
3. To release, merge the release pull request. Review its `CHANGELOG.md` entry first; you can edit
   it in the pull request before merging.
4. release-please then tags the merge commit `vX.Y.Z` and creates a draft GitHub release with the
   changelog entry as its notes.
5. In the same workflow run, GoReleaser builds the provider, uploads the zips, `SHA256SUMS` and
   the registry manifest to that draft, and publishes it. It keeps release-please's notes. The
   repository has immutable releases, so files can only be added while the release is a draft;
   once published, a release and its tag can't change.
6. Last, the workflow calls the e2e workflow on the release commit. It waits for a reviewer in the
   `e2e` environment; approve it in the run, or reject it to skip the AWS deploy.

## Versions

The project is pre-1.0, so the version bump is:

| Commit type | Bump | In the changelog |
| --- | --- | --- |
| `feat` | minor (0.14.0 to 0.15.0) | Features |
| `fix` | patch (0.14.0 to 0.14.1) | Bug Fixes |
| `feat!`, `fix!` or a `BREAKING CHANGE:` footer | minor | Features or Bug Fixes, marked breaking |
| `docs`, `test`, `chore`, `ci`, `refactor` and others | none | not listed |

Only `feat` and `fix` changes start a release. Use them only for changes to the provider
(`internal/`), and describe the change for users in the pull request title, since it becomes the
changelog line.

To release a specific version instead, add a `Release-As: X.Y.Z` footer to a commit on `main`.

## Notes

- The release pull request is created with the workflow's `GITHUB_TOKEN`, and GitHub doesn't run
  other workflows for it. So the test workflows don't run on it. That is fine: it only changes the
  version files and the changelog, and the commits it releases were already tested.
- The same goes for the tag: the e2e workflow's tag trigger doesn't fire for release-please's tags,
  which is why the release workflow calls it directly.
- The `GITHUB_TOKEN` needs permission to create pull requests. `infra/github` sets it
  (`can_approve_pull_request_reviews`).
- Releases aren't GPG signed or published to the Terraform Registry yet.
- If GoReleaser fails, the release stays a draft. Fix the cause and re-run the failed job; it
  finds the same draft again. Don't publish the draft by hand, since a published release can't
  get its files afterwards.
