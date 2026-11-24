#!/usr/bin/env sh
# SPDX-License-Identifier: AGPL-3.0-or-later
# Checks next-version.sh against throwaway repositories. Run from anywhere:
#   sh .github/scripts/next-version.test.sh
set -eu

script="$(cd "$(dirname "$0")" && pwd)/next-version.sh"
repo=$(mktemp -d)
trap 'rm -rf "$repo"' EXIT
cd "$repo"
git init -q
git config user.email ci@example.com
git config user.name ci

commit() { git commit -q --allow-empty -m "$1" ${2:+-m "$2"}; }
expect() {
  want=$1; shift
  got=$(sh "$script" "$@")
  if [ "$got" != "$want" ]; then
    echo "FAIL: next-version.sh $* -> '$got', want '$want'" >&2
    exit 1
  fi
}

# No semver tag: the whole history counts, from 0.0.0.
commit "fix: a"
commit "feat: b"
commit "fix(ui): c"
expect 0.1.1
expect "" --previous

# From a tag: feat resets patch, "!" resets minor and patch, the rest bumps patch.
git tag 1.2.3
expect 1.2.3                  # HEAD is the tag itself
commit "feat(api): d"
expect 1.3.0
commit "docs: e"
expect 1.3.1
commit "refactor(core)!: f"
commit "fix: g"
expect 2.0.1
expect 1.2.3 --previous

# "!" without a scope, a BREAKING CHANGE footer, an upper-case Feat.
git tag 3.0.0
commit "feat!: h"
expect 4.0.0
commit "fix: i" "BREAKING CHANGE: the config key changed"
expect 5.0.0
commit "Feat: j"
expect 5.1.0

# A pre-release tag is not a release: the count goes on from 3.0.0.
git tag 5.1.0-rc1
expect 5.1.0
expect 3.0.0 --previous

# Merge commits do not count, the commits they bring in do.
git tag 6.0.0
git checkout -q -b side
commit "feat: k"
git checkout -q -
git merge -q --no-ff -m "Merge branch side" side
expect 6.1.0

echo "next-version.sh: all checks passed"
