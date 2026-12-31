#!/bin/sh
set -eu
case "${1:-api}" in
  api)
    # One container: schema and seed commands finish before the API starts.
    /usr/local/bin/migrate
    /usr/local/bin/seeder
    exec /usr/local/bin/api
    ;;
  migrate)
    shift
    exec /usr/local/bin/migrate "$@"
    ;;
  seed|seeder)
    shift
    exec /usr/local/bin/seeder "$@"
    ;;
  *)
    exec "$@"
    ;;
esac
