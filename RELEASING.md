# Releasing

Releases are published by one GitHub Actions workflow, `.github/workflows/release.yml`, started by pushing a version tag. The VERSION file is the single source of truth for the image version. `make release` is the operator entry point; it checks the repository, pushes the tag and follows the workflow run.

## Overview

Pushing a tag `vX.Y.Z` or `vX.Y.Z-rc.N` starts `release.yml`, the single publisher. The tag push is the approval; there is no manual gate. The job chain is:

    resolve -> checks (ci.yml) -> publish -> verify -> promote -> module-tag -> gh-release -> overview

- `resolve` requires a tag ref, requires the tagged commit to be on `main`, and reads version data and release notes with `scripts/release-info.sh`.
- `checks` runs the reusable `ci.yml`.
- `publish` builds the `linux/amd64` and `linux/arm64` image and pushes only the version tag `riftcell/epp-mock:vX.Y.Z`. It never pushes `latest`. An already published version tag is not rebuilt.
- `verify` pulls the image by digest without logging in, checks `--version` and the `org.opencontainers.image.version` label, both platforms, runs the arm64 binary, runs `scripts/smoke-image.sh` in both modes and the eppmock Testcontainers tests against the published image.
- `promote`, `module-tag`: stable only. A stable `vX.Y.Z` moves `:latest` to the verified digest and pushes the module tag `testcontainers/eppmock/v<ModuleVersion>` (for the current release `testcontainers/eppmock/v0.4.0`, taken from `eppmock.ModuleVersion`, never `v1.5.0`). While `testcontainers/eppmock/go.mod` still has a `replace` for the root module, `module-tag` logs a notice and skips without failing; see [Two-step eppmock module tag](#two-step-eppmock-module-tag).
- `gh-release` creates the GitHub release with the notes taken from the CHANGELOG section.
- `overview` syncs `docs/dockerhub.md` to the Docker Hub repository overview.

A pre-release tag `vX.Y.Z-rc.N` pushes only `:vX.Y.Z-rc.N`, creates a GitHub prerelease and reads the overview back without writing it. It never moves `latest`, never pushes a module tag (a Go proxy entry is permanent) and does not write the overview.

CI never needs registry credentials; only the `publish`, `promote` and `overview` jobs run in the `release` environment and use the Docker Hub secrets.

## One-time setup (human, once)

1. Create the `release` environment and restrict it to tags. Replace `<owner>/<repo>`:

       gh api -X PUT repos/<owner>/<repo>/environments/release -F 'deployment_branch_policy[protected_branches]=false' -F 'deployment_branch_policy[custom_branch_policies]=true'
       gh api -X POST repos/<owner>/<repo>/environments/release/deployment-branch-policies -f name='v*' -f type=tag

   Use `-F` (typed) so the two booleans are sent as booleans. Create the environment before setting its secrets; `gh secret set --env` fails with 404 otherwise. Do not add required reviewers: the tag push is the approval.
2. Create a Docker Hub personal access token (a user PAT, not an organization token). The user must be an admin of the Docker Hub repository. Scope Read & Write is enough: it is the minimum, proven for publish and the overview write (see "Docker Hub token scope" below).
3. Store the credentials as secrets of the `release` environment:

       gh secret set DOCKERHUB_USERNAME --env release
       gh secret set DOCKERHUB_TOKEN --env release

   Optional but recommended: a separate **Read-only** Docker Hub token as repository secrets, used only to pull: by CI (base image, Testcontainers ryuk image), the release `checks` and `verify` jobs and the nightly test. Anonymous pulls from shared GitHub runner IPs fail with `429 Too Many Requests` or `authentication required`. Without these secrets the pulls are anonymous. Jobs that push log in with the `release` environment token before `setup-qemu`/`setup-buildx`, which also pull from Docker Hub. Anonymous public availability is checked from outside GitHub by `make verify-release`.

       gh secret set DOCKERHUB_PULL_USERNAME
       gh secret set DOCKERHUB_PULL_TOKEN

4. Create the issue label used by the nightly job (the nightly report job also creates it with `--force`, so this is for having it before the first failure):

       gh label create nightly-failure --color B60205 --description "Nightly published-image test failed"

5. `nightly.yml` only fires from the default branch, so merge it first. GitHub pauses scheduled workflows after 60 days without repository activity; this is accepted.

## Releasing (default)

On `main` with a clean tree:

    make release VERSION=X.Y.Z

Preview without changing anything with `make release VERSION=X.Y.Z ARGS=--dry-run`. Other flags (pass through `ARGS`): `--yes` (skip prompts), `--local` (see below).

Preflight fails when: the branch is not `main`; the tree is dirty; `main` differs from `origin/main`; `scripts/release-info.sh` rejects the version (VERSION file, `eppmock.ReleaseVersion` or the CHANGELOG heading disagree, or the heading is undated); or a release tag exists on a commit other than HEAD. The script then runs `make test`, `make lint` and `make test-compat`, asks before pushing the app tag `vX.Y.Z`, and follows the run with `gh run watch`. If the workflow fails it exits non-zero and prints the failed job URLs. Without `gh` it prints the Actions URL instead. A tag already on `origin` at HEAD is skipped, so the command can be run again.

Before releasing, date the CHANGELOG heading (`## vX.Y.Z - YYYY-MM-DD`) and merge the pull request into `main`. `docs/release-notes/vX.Y.Z.md` is no longer required for the GitHub release: the notes come from the CHANGELOG section for the version.

## Pre-release (rc)

    make release VERSION=1.5.0-rc.1

The VERSION file, `eppmock.ReleaseVersion` and the CHANGELOG carry the BASE version (1.5.0), and the CHANGELOG may still say `## Unreleased (v1.5.0)`. The image `--version` output and the OCI version label carry the full `1.5.0-rc.1`. `--local` refuses an rc version.

## Recovery

If a run fails part way, use "Re-run failed jobs" in the Actions UI, or dispatch the workflow again from the tag ref:

    gh workflow run release.yml --ref vX.Y.Z

It must be the TAG ref: the `release` environment is restricted to `v*` tags, so a dispatch from a branch is rejected (and `resolve` refuses a non-tag ref). `-f overview_write=true` forces the overview write on an rc run, which is the manual proof of the write path:

    gh workflow run release.yml --ref vX.Y.Z-rc.N -f overview_write=true

Each stage skips work that is already done: the image tag is already published, `latest` already points at the digest, the module tag is already at the same SHA (a different SHA fails), the GitHub release exists, or the overview already matches.

## Local fallback (--local)

If the workflow cannot be used:

    make release VERSION=X.Y.Z ARGS=--local

This runs the full publish from your machine, in this order, asking before each push:

- a. create and push the app tag (the push also starts `release.yml`, so the script cancels that run with `gh run cancel` right after the push, or tells you to cancel it manually, to avoid two publishers racing);
- b. `make docker-release VERSION=X.Y.Z` (for example `make docker-release VERSION=1.5.0`), which builds `riftcell/epp-mock:vX.Y.Z` (for example `riftcell/epp-mock:v1.5.0`) and `latest` and checks `--version` and the version label (no push);
- c. `make docker-push VERSION=X.Y.Z` (skipped when the tag is already published and you agree);
- d. remove the local image and run `make test-testcontainers` with `EPPMOCK_IMAGE` unset so the published image is pulled;
- e. create and push the module tag `testcontainers/eppmock/v<ModuleVersion>` (v0.4.0 for the current release). `scripts/eppmock-tag-guard.sh` runs first: while the `replace` is present this step prints `SKIPPING module tag (replace present)` and continues, and any other guard failure aborts;
- f. create the GitHub release (`gh release create`, notes from the CHANGELOG), or print the releases URL when `gh` is missing;
- g. `scripts/dockerhub-overview.sh sync --repo riftcell/epp-mock`.

Needs `docker login`, and `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` exported for step g. The module tag comes after the image check so no module version points at an image that is not yet on Docker Hub.

## Two-step eppmock module tag

The `testcontainers/eppmock` module cannot be tagged while its `go.mod` replaces the root module with a local path, because consumers could not build it. So the module tag is a second step, after the root release.

1. Step 1: the root stable tag `v1.5.0` is pushed with `replace github.com/riftcell/epp-test => ../..` still in `testcontainers/eppmock/go.mod`. The `module-tag` job runs `scripts/eppmock-tag-guard.sh`, sees exit 10, logs a notice and does not tag. The job result is success, so `gh-release` and `overview` still run.
2. Step 2, after the stable release is published: open a follow-up PR that removes the `replace` and its comment, sets `require github.com/riftcell/epp-test v1.5.0`, and runs `cd testcontainers/eppmock && go mod tidy` against the public proxy. The proxy can lag a few minutes behind a fresh tag: retry. Never commit a pseudo-version or an rc. Merge the PR to `main`.
3. Then run `gh workflow run eppmock-tag.yml --ref main` and watch it. The workflow only runs from `main`, requires HEAD to be the `origin/main` tip, runs the guard, builds and vets the module with `GOWORK=off GOFLAGS=-mod=readonly` (retrying for proxy lag) and tags `testcontainers/eppmock/v0.4.0` (the `eppmock.ModuleVersion`). An existing tag at the same commit is a no-op; at a different commit it fails.

`scripts/eppmock-tag-guard.sh [--soft]` exits 0 when ready, 10 when a `replace` for the root module is present, and 1 for any other failure (no root `require`, an rc or pseudo-version, or a root tag that is not on `origin`). `--soft` turns a missing root tag into a warning; `scripts/release.sh` uses it in preflight.

Side effect: once the `replace` is gone, the eppmock tests and the `ci.yml` testcontainers job compile against the published root module. A later root change that eppmock needs must be released first, then required from `go.mod`.

## Docker Hub overview

The source is `docs/dockerhub.md`. Its first line is a paste marker and is not published. The repository comes from the Makefile `IMAGE`. `make check-overview` runs offline and fails when the marker is missing or the body exceeds 24000 bytes (the Hub limit is documented by third parties as 25,000 bytes); PR CI runs it.

`scripts/dockerhub-overview.sh` has three modes:

- `check`: validate marker and size (offline);
- `sync`: authenticate, write the overview when it differs from the file, then read it back;
- `readback`: compare the live overview with the file and report; exits 0 unless `--strict`.

The write endpoint is not in Docker's published API spec (de facto `PATCH /v2/repositories/<repo>/` after `POST /v2/auth/token`), so confirm it in the dry run below. Pasting the file into the Docker Hub UI remains a last-resort workaround only.

## Docker Hub token scope

The `DOCKERHUB_TOKEN` secret of the `release` environment needs the **Read & Write** scope; no broader scope and no separate overview token is needed. The release workflow uses this one token for everything it writes to Docker Hub: publish (push the version tag), promote (move `latest`, also a push) and the overview sync.

Proven on `v1.5.0-rc.1`:

- The tag-triggered run published the rc image with the Read & Write token.
- `gh workflow run release.yml --ref v1.5.0-rc.1 -f overview_write=true` synced the live overview on the first attempt (`overview synced and read back`), and an unauthenticated `scripts/dockerhub-overview.sh readback --strict` matched afterwards.
- The default PATCH URL `$DOCKERHUB_API/v2/repositories/<namespace>/<name>/` worked, so the `DOCKERHUB_PATCH_URL` repository variable stays unset.

If a future overview sync fails, the status code says which knob to turn:

- 403: the overview needs a broader scope (Read, Write, Delete). Raise the token's scope, or add a dedicated overview token.
- 404 or 405: the legacy URL has moved. Set the namespace form and re-dispatch:

      gh variable set DOCKERHUB_PATCH_URL --body https://hub.docker.com/v2/namespaces/<namespace>/repositories/<name>

## Nightly job

`.github/workflows/nightly.yml` runs weekly on Monday (cron `17 5 * * 1`), after each successful Release run, and on manual dispatch. A scheduled run is skipped (green) when there are no commits on `main` and no new tags in the last 7 days (`scripts/nightly-gate.sh`). It tests the newest stable tag (never an rc): it asserts `:latest` has the same digest as the tag, the manifest has amd64 and arm64, runs the version and label checks, smoke tests in both modes and the eppmock Testcontainers tests. The only secret is the optional read-only pull token.

A failure opens one issue labelled `nightly-failure` (or comments on the open one); the next green run comments and closes it.

## Verifying a release

```
make verify-release VERSION=1.5.0 [ARGS="--skip-overview"]
scripts/verify-release.sh 1.5.0-rc.1
```

`scripts/verify-release.sh` checks a published release independently of the release workflow. Run it from a checkout of the released tag (or `main` after the dating PR), because it reads `VERSION`, `ReleaseVersion` and the CHANGELOG through `scripts/release-info.sh`. It runs in a clean environment: an empty `DOCKER_CONFIG` (logged out), a fresh `GOMODCACHE`/`GOPATH`, `GOPROXY=https://proxy.golang.org` and no `GOFLAGS`/`GOPRIVATE`. The checks, each printing `PASS <name>`:

1. `dockerhub-tag`: `riftcell/epp-mock:v<version>` resolves to a digest.
2. `platforms`: the manifest has `linux/amd64` and `linux/arm64`.
3. `latest-digest`: `latest` equals the tag digest (rc: `latest` must differ, it is unchanged by an rc).
4. `image-behaviour`: `docker run` of the digest prints `mock-epp-server <version>` (`--skip-run` to skip).
5. `module-proxy`: `go list -m` and `go get` of `testcontainers/eppmock` at the module version through the public proxy. Proxy lag is handled with retries (6 attempts, 10 seconds apart; `--retries N`).
6. `github-release`: the release exists, is not a prerelease, and its body equals the CHANGELOG section.
7. `overview`: `scripts/dockerhub-overview.sh readback --strict` matches `docs/dockerhub.md` (`--skip-overview` to skip).

rc mode (`1.5.0-rc.1`) asserts the release is a prerelease, the module tag `testcontainers/eppmock/v0.4.0` does not exist on `origin`, and `latest` is not the rc digest; the proxy and overview checks are skipped.

## Live proof (Phase 25)

The pipeline was proven live before the stable v1.4.0 tag:

- `v1.4.0-rc.1` failed in `publish` before anything was pushed: `setup-qemu` pulled from Docker Hub anonymously before the login step, and anonymous pulls from shared runner IPs are refused. Fixed by logging in first in every job (guarded by `TestReleaseLoginBeforeDockerHubPulls`). The rc.1 tag was left in place.
- `v1.4.0-rc.2` ran fully green: image with linux/amd64 and linux/arm64, `latest` unchanged, no `testcontainers/eppmock/v0.3.0` tag, GitHub prerelease created, overview read back only. `make verify-release VERSION=1.4.0-rc.2` passed from outside GitHub.
- The overview write was proven by manual dispatch: `gh workflow run release.yml --ref v1.4.0-rc.2 -f overview_write=true` synced the live overview to `docs/dockerhub.md`.
- PAT scope: Read, Write, Delete was the only scope tried here; Read & Write was later proven sufficient (see "Docker Hub token scope").
- Trailing-slash PATCH required: not determined; the trailing-slash form `PATCH /v2/repositories/<repo>/` that the script uses works, the form without it was not tried.

## Live proof (Phase 39)

The v1.5.0 pipeline was proven on a release candidate before the stable tag:

- `v1.5.0-rc.1` ran fully green on the first attempt (release.yml run https://github.com/riftcell/epp-test/actions/runs/51444151417): image with linux/amd64 and linux/arm64, `latest` unchanged, `promote` and `module-tag` skipped, no `testcontainers/eppmock/v0.4.0` tag, GitHub prerelease created, overview read back only.
- `services-smoke.yml` on `riftcell/epp-mock:v1.5.0-rc.1` passed (https://github.com/riftcell/epp-test/actions/runs/51445604638): the documented GitHub Actions `services:` block starts both mocks healthy without `--health-cmd`, serves the EPP greeting over TLS, and EPP and RRI login/logout work.
- `make verify-release VERSION=1.5.0-rc.1` passed from outside GitHub.
- The overview write with the Read & Write token was proven by `gh workflow run release.yml --ref v1.5.0-rc.1 -f overview_write=true` (https://github.com/riftcell/epp-test/actions/runs/51446169740).
- Stable `v1.5.0` ran fully green (https://github.com/riftcell/epp-test/actions/runs/51449619530): image and `latest` on the same digest, GitHub release, overview already in sync. `module-tag` succeeded with the notice "Skipping module tag testcontainers/eppmock/v0.4.0: testcontainers/eppmock/go.mod still has a replace", as the two-step flow intends.
- The follow-up PR dropped the replace (eppmock now requires the published root `v1.5.0`), and `gh workflow run eppmock-tag.yml --ref main` tagged `testcontainers/eppmock/v0.4.0` on its merge commit (https://github.com/riftcell/epp-test/actions/runs/51452210468).
- `make verify-release VERSION=1.5.0` then passed all seven checks from outside GitHub, including `module-proxy` with the consumer build and `overview`.

## What CI does not do

Branch and pull request CI has no registry credentials and does not publish anything. It builds a branch image labelled `<version>-dev+<sha>` and runs the smoke, simulator and Testcontainers jobs against it.

## Rollback

The Go proxy entry for a module tag (`testcontainers/eppmock/v0.4.0`) is permanent; fix forward with a new module version instead of deleting it. If the stateful default breaks users, retag `latest` to the previous release and push it:

    docker pull riftcell/epp-mock:v1.3.0
    docker tag riftcell/epp-mock:v1.3.0 riftcell/epp-mock:latest
    docker push riftcell/epp-mock:latest

Delete a bad image tag (for example `riftcell/epp-mock:v1.4.0`) from Docker Hub. A failed release can be re-run (see Recovery). Module users can pin `testcontainers/eppmock` v0.1.0, or keep v0.2.0 and set `WithMode(eppmock.ModeStateless)`.
