#!/bin/sh
# Earlier images ran as root, so files in an existing volume belong to root.
# Hand the ones Docked writes to the docked user, by name, then run without root.
# People keep other things in these folders too (a compose file, .env, another
# container's data), and those never change owner. Where that is not possible, the
# server runs as root like the earlier images did, and says so: an update must not
# stop an installation that worked.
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

# own_files <folder> <name>...: root's regular files with these names, directly in
# the folder. Links are not followed, and a PostgreSQL folder is never entered.
own_files() {
  dir="$1"
  shift
  if [ -L "$dir" ] || [ ! -d "$dir" ] || [ -e "$dir/PG_VERSION" ]; then return 0; fi
  for pattern; do
    find "$dir" -xdev -mindepth 1 -maxdepth 1 -type f -user 0 -name "$pattern" \
      -exec chown -h docked:docked {} + 2>/dev/null
  done
}
# own_folder <folder> <name>...: a subfolder Docked itself made, and its files.
own_folder() {
  if [ -L "$1" ] || [ ! -d "$1" ] || [ -e "$1/PG_VERSION" ]; then return 0; fi
  find "$1" -xdev -maxdepth 0 -user 0 -exec chown -h docked:docked {} + 2>/dev/null
  own_files "$@"
}
# writes <folder> [command to run it with]: opening a file is the only sure test,
# since a read-only file system still looks writable to root.
writes() {
  folder_to_test="$1"
  shift
  "$@" sh -c 'f=$(mktemp "$1/.docked-XXXXXX") && rm "$f"' sh "$folder_to_test" 2>/dev/null
}
can_write() { writes "$1" su-exec docked; }

mkdir -p "$data" "$logs" "$folder" 2>/dev/null
# These folders may be links themselves.
data="$(readlink -f "$data" || echo "$data")"
logs="$(readlink -f "$logs" || echo "$logs")"
folder="$(readlink -f "$folder" || echo "$folder")"
name="$(basename "$database")"
database="$folder/$name"

# What Docked writes. A folder changes hands only when it has to: SQLite needs to
# create files beside the database.
for dir in "$data" "$logs" "$folder"; do
  can_write "$dir" || chown -h docked:docked "$dir" 2>/dev/null
done
own_files "$folder" "$name" "$name-wal" "$name-shm" "$name-journal" jwt_secret encryption_key
own_folder "$folder/backups" 'docked-*.db' 'unfinished-*'
own_files "$logs" combined.log combined.log.1
if [ ! -L "$data/avatars" ]; then
  own_folder "$data/avatars"
  for dir in "$data"/avatars/*; do # one for each account
    own_folder "$dir" avatar.jpg
    own_folder "$dir/recent" '*.jpg'
  done
fi

# What root cannot write either, such as a read-only file system, is no reason to
# stay root.
for dir in "$data" "$logs" "$folder" "$folder/backups" "$data/avatars"; do
  if [ -d "$dir" ] && ! can_write "$dir" && writes "$dir"; then
    run_as_root "the user docked (10001) cannot write to $dir. Make that user the owner of the folder and the files in it." "$@"
  fi
done
for file in "$database" "$database-wal" "$database-shm" "$folder/jwt_secret" "$folder/encryption_key" \
  "$logs/combined.log"; do
  if [ -f "$file" ] && ! su-exec docked sh -c '[ -r "$1" ] && : >>"$1"' sh "$file" 2>/dev/null &&
    sh -c ': >>"$1"' sh "$file" 2>/dev/null; then
    run_as_root "the user docked (10001) cannot use $file. Make that user its owner." "$@"
  fi
done

exec su-exec docked docked-graphql "$@"
