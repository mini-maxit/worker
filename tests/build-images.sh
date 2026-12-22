#!/bin/bash
# Builds the runtime images from this checkout, so a changed runtime script works before its images are published.
#
#   tests/build-images.sh 3.11 ...   the C++ image and one Python image for each version
set -euo pipefail
cd "$(dirname "$0")/.."

scripts=(internal/runtimescript/run_tests.sh internal/runtimescript/nofork/nofork.c)
# Must match runtimescript.ImageTag().
tag="script-$(cat "${scripts[@]}" | openssl dgst -sha256 -r | cut -c1-12)"
context=$(mktemp -d)
trap 'rm -rf "$context"' EXIT
cp "${scripts[@]}" "$context/"

docker build -t "ghcr.io/mini-maxit/runtime-cpp:$tag" -f internal/stages/executor/cpp/Dockerfile "$context"
for version in "$@"; do
    docker build -t "ghcr.io/mini-maxit/runtime-python-$version:$tag" --build-arg "PYTHON_VERSION=$version" \
        -f internal/stages/executor/python/Dockerfile "$context"
done
