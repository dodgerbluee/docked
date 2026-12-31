#!/bin/sh
# Earlier images ran as root, so files in an existing volume belong to root.
# Hand them to the docked user, then run without root. A container started with
# its own user (`--user`, or `user:` in a compose file) is left alone.
set -e

if [ "$(id -u)" = 0 ]; then
  data="${DATA_DIR:-/data}"
  mkdir -p "$data"
  for dir in "$data" "${LOGS_DIR:-/app/logs}"; do
    mkdir -p "$dir"
    # Some mounts do not allow a change of owner. The server then reports
    # exactly which file it cannot open.
    find "$dir" ! -user docked -exec chown docked:docked {} + ||
      echo "Could not take ownership of everything in $dir" >&2
  done
  # A database kept outside the data folder, and the files SQLite puts beside it.
  if [ -n "$DATABASE_PATH" ]; then
    for file in "$DATABASE_PATH" "$DATABASE_PATH-wal" "$DATABASE_PATH-shm"; do
      [ ! -e "$file" ] || chown docked:docked "$file" || true
    done
  fi
  exec su-exec docked docked-graphql "$@"
fi

exec docked-graphql "$@"
