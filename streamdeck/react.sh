#!/usr/bin/env bash
# react.sh — poke a reaction into the C64's mailbox over the Ultimate's REST
# API. reactions.prg (running on the C64) watches $C000 and fires the icon.
#
#   ./react.sh heart        # or: clap | celebrate
#
# Needs u64ctl on PATH (github.com/carledwards/u64ctl: `make install`) and
# the device address in U64_HOST — set it in config.sh next to this script,
# or in your environment.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
[ -f "$here/config.sh" ] && . "$here/config.sh"

: "${U64_HOST:?set U64_HOST (e.g. export U64_HOST=192.168.1.64) in config.sh or your env}"

case "${1:-}" in
  heart)     id=01 ;;
  clap)      id=02 ;;
  celebrate) id=03 ;;
  *) echo "usage: $(basename "$0") {heart|clap|celebrate}" >&2; exit 2 ;;
esac

# u64ctl write takes space-separated hex bytes; here a single mailbox byte.
exec u64ctl write 0xC000 "$id"
