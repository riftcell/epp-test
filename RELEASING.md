# Releasing

Publishing is manual. CI never has registry credentials and never pushes images or tags. This file describes the v1.3.0 release; for a later release replace the version numbers.

The VERSION file is the single source of truth for the image version.

## Preconditions

Work is on the feature branch (`gsd/v1.3-realistic-epp-mock-server` for v1.3.0). `main` is the release line and must equal `origin/main` until the release.

- `make all` passes locally.
- `make test-testcontainers-local` passes locally (builds the image and runs the module tests against it).
- CI is green on the pull request to `main`.
- The VERSION file, `eppmock.ReleaseVersion` and the CHANGELOG.md heading all name the release version, and the heading carries the release date (`## v1.3.0 - YYYY-MM-DD`, not `unreleased`). `cd testcontainers/eppmock && go test ./...` checks this, and also checks that the release notes and this file mention it.

## Quick path

Steps 1 and 2 below stay manual: date the changelog, then merge the pull request into `main`. Then, on `main` with a clean tree:

    make release VERSION=1.3.0 ARGS=--dry-run
    make release VERSION=1.3.0

The dry run runs the full preflight and prints every command without executing it. The real run performs steps 3 to 9 in order and asks for confirmation before each tag push, image push and GitHub release. Flags (pass through `ARGS`): `--dry-run`, `--yes` (skip prompts; an already published image is not pushed again).

Preflight fails when: the branch is not `main`; the tree is dirty; `main` differs from `origin/main`; VERSION, the VERSION file and `eppmock.ReleaseVersion` disagree; the CHANGELOG heading is undated; the release notes are missing; a release tag exists on a commit other than HEAD; or Docker is unreachable.

The script is resumable: a tag that already exists on `origin` at HEAD is skipped, so after a failed run fix the cause and run it again. The module version comes from `eppmock.ModuleVersion` in `testcontainers/eppmock/version.go`, the single source of truth for the `testcontainers/eppmock/v0.2.0` tag.

## Steps (manual fallback)

These are the steps the script automates; use them if the script cannot be used.

1. In CHANGELOG.md replace `unreleased` in the `## v1.3.0` heading with the release date, commit, and push the branch.
2. Merge the pull request into `main`. Do not commit feature work directly on `main`.
3. On `main`, tag and push the release: `git tag -a v1.3.0 -m "v1.3.0"` then `git push origin v1.3.0`.
4. Build and verify the image: `make docker-release VERSION=1.3.0`. This builds `riftcell/epp-mock:v1.3.0` and `latest`, checks that `--version` prints `mock-epp-server 1.3.0`, and checks that the `org.opencontainers.image.version` label is `1.3.0`. It does not push.
5. Log in with `docker login`, then push: `make docker-push VERSION=1.3.0`. This pushes `riftcell/epp-mock:v1.3.0` and `riftcell/epp-mock:latest`.
6. Verify the published tag. Remove the local image and run the module tests with `EPPMOCK_IMAGE` unset so that `DefaultImage` is pulled from Docker Hub: `docker rmi riftcell/epp-mock:v1.3.0 && make test-testcontainers`.
7. Tag and push the module: `git tag -a testcontainers/eppmock/v0.2.0 -m "testcontainers/eppmock v0.2.0"` then `git push origin testcontainers/eppmock/v0.2.0`.
8. Create the GitHub release: `gh release create v1.3.0 --title "v1.3.0" --notes-file docs/release-notes/v1.3.0.md`.
9. Paste the contents of `docs/dockerhub.md` into the Docker Hub repository overview.
10. After the release keep VERSION at `1.3.0` until the next release is prepared. Bumping it earlier moves `DefaultImage` to a tag that has not been published.

The order matters: the module tag comes last so that no module version points at an image that is not yet on Docker Hub.

## What CI does not do

CI has no registry credentials and does not publish anything. It builds a branch image labelled `<version>-dev+<sha>` and runs the smoke, simulator and Testcontainers jobs against it.

## Rollback

If the stateful default breaks users, retag `latest` to the previous release and push it:

    docker pull riftcell/epp-mock:v1.2.2
    docker tag riftcell/epp-mock:v1.2.2 riftcell/epp-mock:latest
    docker push riftcell/epp-mock:latest

Module users can pin `testcontainers/eppmock` v0.1.0, or keep v0.2.0 and set `WithMode(eppmock.ModeStateless)`.
