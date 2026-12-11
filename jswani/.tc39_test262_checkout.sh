#!/bin/sh -e
# Download the ECMAScript Test262 test suite into testdata/test262.
# This is just the commit it was last tested with.
# Safe to re-run: if the pinned commit is already checked out, do nothing.
sha=3af36bec45bd4f72d4b57366653578e1e4dafef7

cd "$(dirname "$0")"

if [ -d testdata/test262/.git ] && [ "$(git -C testdata/test262 rev-parse HEAD 2>/dev/null)" = "$sha" ]; then
    echo "test262 is already at $sha"
    exit 0
fi

mkdir -p testdata/test262
cd testdata/test262
if [ ! -d .git ]; then
    git init
fi
git config core.autocrlf false
if git remote get-url origin >/dev/null 2>&1; then
    git remote set-url origin https://github.com/tc39/test262.git
else
    git remote add origin https://github.com/tc39/test262.git
fi
git fetch origin --depth=1 "${sha}"
git reset --hard "${sha}"
cd -
