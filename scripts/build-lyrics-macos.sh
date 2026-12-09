#!/usr/bin/env bash
# Older checkouts and release workflows use this entry point.
exec "$(dirname "$0")/build-rust-macos.sh" "$@"
