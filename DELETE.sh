#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
if [[ ! -f app.json || ! -f package.json || ! -f backend/go.mod ]]; then
  printf '%s\n' 'Run this script from the Ledgify project root.' >&2
  exit 1
fi
# Delete only obsolete, unreferenced assets and the superseded environment example.
# Keep the active icon, adaptive icon, splash and favicon paths used by Expo.
for path in \
  assets/images/react-logo.png \
  assets/images/react-logo@2x.png \
  assets/images/react-logo@3x.png \
  assets/images/partial-react-logo.png \
  backend/.env.example; do
  if [[ -e "$path" || -L "$path" ]]; then
    rm -- "$path"
    printf 'Deleted: %s\n' "$path"
  else
    printf 'Already absent: %s\n' "$path"
  fi
done
