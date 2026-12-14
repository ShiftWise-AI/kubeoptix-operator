# Contributing

This repository is one component of the KubeOptix platform.

## Branches

- Use `develop` and `main` as the long-lived branches.
- Start work from `develop` on a `feature/*` or `fix/*` branch and target `develop` in the pull request.
- `main` is the production/release branch. It accepts PRs only from `develop`, the shared `fix/components`, or a versioned `fix/<component>-X.Y.Z` branch in this repository.
- Describe the change, impact, and validation when proposing a merge from `develop` to `main`.

## Validation and releases

Run the checks documented in the README before proposing changes. GitHub Actions runs Go and release-automation tests on pull requests. Governance runs once in the separate `check-flow` workflow. `main` and `develop` require `check-flow`, `ci-required`, an up-to-date branch and at least one approval. `pedroarraes` may approve other authors' PRs at either level, but cannot approve his own PRs or bypass mandatory checks.

Merge this repository's changes into `main` **before** enabling the service pipeline changes. Services call `hack/update-components.py` from the current Operator checkout to contribute verified digest pins to one `fix/components` → `main` PR. The updater tests all pins, retains current `main` changes, rejects version rollbacks and conflicting digests, and retries non-fast-forward races without force-push. It does not approve or merge the PR. The PR author is the owner of the services' `OPERATOR_TOKEN`; because GitHub forbids self-approval, use a GitHub App or machine-account token so that `pedroarraes` can approve it. Existing individual update PRs remain for manual reconciliation; the updater does not close them.

Merges into `main` automatically reserve the next patch version and publish scanned Operator, bundle, and catalog images to Quay through `quay-release`, restricted to `main` without another approval barrier. Do not create release tags manually. Resume failures with the original merge SHA without incrementing the version again. If the automatic OLM subscription is installed, an updated `stable` catalog can trigger cluster delivery; GitHub Actions does not directly apply cluster resources.

Run all automation tests with `python -m unittest discover -s hack -p 'test_*.py' -v` and the Go suite with `go test ./...`.

## Commands

```bash
git fetch origin
git switch develop
git pull --ff-only origin develop
```