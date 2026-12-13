#!/usr/bin/env bash
# Build the Rust libraries for each requested MyGo architecture. With no
# argument, build for the architecture of the local Go app.
set -euo pipefail

cd "$(dirname "$0")/.."
if [ "$#" -eq 0 ]; then
  set -- "$(go env GOARCH)"
fi

for arch in "$@"; do
  case "$arch" in
    arm64) target=aarch64-apple-darwin ;;
    amd64) target=x86_64-apple-darwin ;;
    *) echo "Usage: $0 [arm64|amd64] ..." >&2; exit 2 ;;
  esac
  rustup target add "$target"
  dir="resources/darwin-$arch"
  mkdir -p "$dir"
  for module in lyrics queue audio library netease storage jobs; do
    cargo build --locked --manifest-path "rust/$module/Cargo.toml" --target-dir build/rust \
      --release --target "$target"
    lib="libcloudy_${module}.dylib"
    # A running dev app may still have the previous library mapped.
    tmp=$(mktemp "$dir/.$lib.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    install -m 755 "build/rust/$target/release/$lib" "$tmp"
    mv -f "$tmp" "$dir/$lib"
    trap - EXIT
  done
done
