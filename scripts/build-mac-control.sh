#!/bin/sh
set -eu

# Run from the repository root for both development and packaged builds.
exec /usr/bin/swiftc -O -target arm64-apple-macosx13.0 \
  packaging/computer/local/Control.swift -o "${1:?missing output path}"
