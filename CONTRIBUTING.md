# Contributing

This repository is one component of the KubeOptix platform.

## Branches

- Use `develop` and `main` as the long-lived branches.
- Start work from `develop` on a `feature/*` or `fix/*` branch and target `develop` in the pull request.
- `main` is the production/release branch. It accepts PRs only from `develop` or a versioned `fix/<component>-X.Y.Z` branch in this repository.
- Describe the change, impact, and validation when proposing a merge from `develop` to `main`.

## Validation and releases

Run the checks documented in the README before proposing changes. GitHub Actions runs Go and release-automation tests on pull requests. Governance runs once in the separate `check-flow` workflow. `main` and `develop` require a PR, `check-flow`, `ci-required`, and an up-to-date branch, with no administrator bypass. No separate approval is required: `pedroarraes` reviews and merges PRs manually, including his own.

Merge the shared updater into this repository's `develop` **before** enabling the service pipeline changes. Service releases call `hack/update-components.py` from the Operator `develop` checkout to contribute verified digest pins to one `feature/components` → `develop` PR. The updater tests all pins, retains current `develop` changes, rejects version rollbacks and conflicting digests, and retries non-fast-forward races without force-push. It does not approve or merge the PR. After integrating the pins into `develop`, promote the Operator to `main` with a separate manual `develop` → `main` PR. Existing update PRs remain for manual reconciliation; the updater does not close them.

Merges into `main` automatically reserve the next patch version and publish scanned Operator, bundle, and catalog images to Quay through `quay-release`, restricted to `main` without another approval barrier. Do not create release tags manually. Resume failures with the original merge SHA without incrementing the version again. If the automatic OLM subscription is installed, an updated `stable` catalog can trigger cluster delivery; GitHub Actions does not directly apply cluster resources.

Run all automation tests with `python -m unittest discover -s hack -p 'test_*.py' -v` and the Go suite with `go test ./...`.

## Commands

```bash
git fetch origin
git switch develop
git pull --ff-only origin develop
```