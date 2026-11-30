#!/usr/bin/env sh
# Rewrite the Go module path so the project lives under your own namespace.
#
#   ./scripts/set-module.sh github.com/<your-name>/appvault
#
set -eu

if [ $# -ne 1 ]; then
  echo "usage: $0 github.com/<owner>/appvault" >&2
  exit 1
fi

old="github.com/appvault/appvault"
new="$1"

if [ "$old" = "$new" ]; then
  echo "module path already set to $new"
  exit 0
fi

find . -name '*.go' -not -path './vendor/*' -exec sed -i "s|$old|$new|g" {} +
sed -i "s|^module .*|module $new|" go.mod

for f in README.md .github/workflows/*.yml; do
  [ -f "$f" ] && sed -i "s|$old|$new|g" "$f"
done

echo "module path set to $new"
echo "next: go mod tidy && go build ./... && go test ./..."
