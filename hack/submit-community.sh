#!/usr/bin/env bash
set -euo pipefail

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

[[ "${VERSION:-}" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || die "invalid version"
[[ "${COMMUNITY_FORK_OWNER:-}" =~ ^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$ ]] || die "set COMMUNITY_FORK_OWNER to the fork owner"
[[ -n "${GH_TOKEN:-}" ]] || die "set the COMMUNITY_PR_TOKEN secret"
[[ -n "${COMMUNITY_DCO_NAME:-}" && -n "${COMMUNITY_DCO_EMAIL:-}" ]] || die "set COMMUNITY_DCO_NAME and COMMUNITY_DCO_EMAIL"
[[ "$COMMUNITY_DCO_NAME" != *$'\n'* && "$COMMUNITY_DCO_EMAIL" != *$'\n'* ]] || die "DCO identity must be a single line"

upstream="redhat-openshift-ecosystem/community-operators-prod"
branch="shiftwise-operator-v${VERSION}"
fork_url="https://github.com/${COMMUNITY_FORK_OWNER}/community-operators-prod.git"
source="${RUNNER_TEMP:?}/submission/operators/shiftwise-operator/${VERSION}"
target="operators/shiftwise-operator/${VERSION}"
[[ -d "$source" ]] || die "prepared bundle not found: $source"
cd community

parent="$(gh api "repos/${COMMUNITY_FORK_OWNER}/community-operators-prod" --jq '.parent.full_name // empty')" || die "cannot inspect the community fork"
[[ "$parent" == "$upstream" ]] || die "configured repository is not a fork of $upstream"
existing="$(gh api --method GET "repos/${upstream}/pulls" -f state=open -f base=main \
  -f "head=${COMMUNITY_FORK_OWNER}:${branch}" --jq '.[0].html_url // empty')" || die "cannot check for existing pull requests"
if [[ -n "$existing" ]]; then
  echo "Existing pull request: $existing"
  echo "Community pull request: $existing" >> "${GITHUB_STEP_SUMMARY:?}"
  exit 0
fi

refs="$(git -c credential.helper= -c 'credential.helper=!gh auth git-credential' ls-remote --heads "$fork_url" "refs/heads/$branch")" || die "cannot read fork branches"
[[ -z "$refs" ]] || die "fork branch $branch already exists without an open PR; inspect it before retrying"
[[ ! -e "$target" ]] || die "version already exists in the checked-out community repository"
git switch -c "$branch"
cp -a "$source" "$target"
git add -- "$target"
git -c user.name="$COMMUNITY_DCO_NAME" -c user.email="$COMMUNITY_DCO_EMAIL" \
  commit --signoff -m "operator shiftwise-operator (${VERSION})"
git -c credential.helper= -c 'credential.helper=!gh auth git-credential' \
  push "$fork_url" "HEAD:refs/heads/$branch" || die "could not push branch $branch to the fork"
url="$(gh api --method POST "repos/${upstream}/pulls" \
  -f base=main -f "head=${COMMUNITY_FORK_OWNER}:${branch}" \
  -f "title=operator shiftwise-operator (${VERSION})" \
  -f "body=Submit the published ShiftWise Operator ${VERSION} bundle for community review." --jq .html_url)" \
  || die "branch $branch was pushed, but PR creation failed; open it manually or inspect it before retrying"
[[ -n "$url" ]] || die "PR creation returned no URL; inspect branch $branch before retrying"
echo "Community pull request: $url"
echo "Community pull request: $url" >> "${GITHUB_STEP_SUMMARY:?}"
