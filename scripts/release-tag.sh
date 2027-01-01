#!/bin/sh
# Tag the current commit with the version from package.json (v1.2.3) and push it, together with
# harness/v1.2.3: `go install` finds the versions of a module in a subfolder only under such tags.
# The release workflow builds the muxon binaries and publishes the GitHub release from the first. Run
# by the "version" workflow after a "Release" PR merges, or by hand after `pnpm release:version` on main.
set -eu
cd "$(dirname "$0")/.."
version=$(node -p "require('./package.json').version")
tag="v$version"
module_tag="harness/$tag"
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
  echo "tag $tag already exists; nothing to do"
  exit 0
fi
[ -z "$(git status --porcelain)" ] || { echo "working tree not clean"; exit 1; }
git tag -a "$tag" -m "muxon $version"
git tag -a "$module_tag" -m "muxon $version"
# both or neither, or a second run would see the first tag and leave the other one out
git push --atomic origin "$tag" "$module_tag"
echo "pushed $tag and $module_tag"
