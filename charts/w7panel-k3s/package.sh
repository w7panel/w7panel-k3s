#!/usr/bin/env bash
set -euo pipefail
chart_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
output_dir="${1:-$chart_dir/../../dist}"
mkdir -p "$output_dir" "$chart_dir/files"
if [ -n "${SYSRUNC_CHART_DIR:-}" ]; then
  build_dir="$(mktemp -d)"
  trap 'rm -rf -- "$build_dir"' EXIT
  helm package "$SYSRUNC_CHART_DIR" --destination "$build_dir"
  cp "$build_dir"/sysrunc-*.tgz "$chart_dir/files/sysrunc.tgz"
fi
test -s "$chart_dir/files/sysrunc.tgz" || { echo '缺少 files/sysrunc.tgz' >&2; exit 1; }
helm lint "$chart_dir" --strict
helm package "$chart_dir" --destination "$output_dir"
