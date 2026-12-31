#!/bin/sh
set -eu
case "${1:-api}" in
  api)
    # These are separate executable commands, not API startup side effects.
    /usr/local/bin/migrate
    /usr/local/bin/seeder
    exec /usr/local/bin/api
    ;;
  migrate|seeder)
    command="$1"
    shift
    exec "/usr/local/bin/$command" "$@"
    ;;
  *)
    exec "$@"
    ;;
esac
