#!/usr/bin/env bash
set -eu

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
exec node "$project_dir/scripts/dev.cjs"
