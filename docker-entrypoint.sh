#!/bin/sh
# Earlier images ran as root, so files in an existing volume belong to root.
# Hand them to the docked user, then run without root. Where that is not
# possible, the server runs as root like the earlier images did, and says so:
# an update must not stop an installation that worked.
#
# A container started with its own user (`--user`, or `user:` in a compose file)
# is left alone.

run_as_root() {
  echo "WARNING: Docked runs as root, because $1" >&2
  shift
  exec docked-graphql "$@"
}

[ "$(id -u)" = 0 ] || exec docked-graphql "$@"

# Asked before anything changes hands: with `cap_drop: ALL`, root could not use
# files that belong to someone else either.
if ! su-exec docked true 2>/dev/null; then
  run_as_root "this container may not switch users. Set \`user: \"10001:10001\"\` and give that user the data folder, or allow the capabilities CHOWN, DAC_OVERRIDE, SETGID and SETUID." "$@"
fi

data="${DATA_DIR:-/data}"
logs="${LOGS_DIR:-/app/logs}"
database="${DATABASE_PATH:-$data/users.db}"
folder="$(dirname "$database")"

# -h changes a symbolic link itself, never the file it points to.
give() { chown -h docked:docked "$@" 2>/dev/null; }
# writes <folder> [command to run it with]: opening a file is the only sure test,
# since a read-only file system still looks writable to root.
writes() {
  folder_to_test="$1"
  shift
  "$@" sh -c 'f=$(mktemp "$1/.docked-XXXXXX") && rm "$f"' sh "$folder_to_test" 2>/dev/null
}
can_write() { writes "$1" su-exec docked; }

for dir in "$data" "$logs"; do
  mkdir -p "$dir" 2>/dev/null
  find "$dir" ! -user docked -exec chown -h docked:docked {} + 2>/dev/null
done

# DATABASE_PATH can be in a folder that other apps use too, so only what Docked
# keeps there changes hands, and the folder itself only when it has to: SQLite
# needs to create files beside the database.
mkdir -p "$folder" 2>/dev/null
can_write "$folder" || give "$folder"
for file in "$database" "$database-wal" "$database-shm" "$database-journal" \
  "$folder/jwt_secret" "$folder/encryption_key" "$folder/backups" "$folder"/backups/docked-*.db; do
  if [ -e "$file" ] || [ -L "$file" ]; then give "$file"; fi
done

# What root cannot write either, such as a read-only file system, is no reason to
# stay root.
for dir in "$data" "$logs" "$folder" "$folder/backups"; do
  if [ -d "$dir" ] && ! can_write "$dir" && writes "$dir"; then
    run_as_root "the user docked (10001) cannot write to $dir. Make that user the owner of the folder and the files in it." "$@"
  fi
done
for file in "$database" "$database-wal" "$database-shm" "$folder/jwt_secret" "$folder/encryption_key"; do
  if [ -f "$file" ] && ! su-exec docked sh -c '[ -r "$1" ] && : >>"$1"' sh "$file" 2>/dev/null &&
    sh -c ': >>"$1"' sh "$file" 2>/dev/null; then
    run_as_root "the user docked (10001) cannot use $file. Make that user its owner." "$@"
  fi
done

exec su-exec docked docked-graphql "$@"
