#!/bin/sh
# Starts an image in the ways people run it and checks that it answers, as which
# user it runs, and that it keeps the database.
#
#   scripts/test-entrypoint.sh <image>
set -eu
image="$1"
id="hs-docked-entry-$$"
failed=0

cleanup() {
  docker rm -f "$id" >/dev/null 2>&1 || true
  docker volume rm "$id-data" "$id-db" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# As an earlier release leaves a volume: everything belongs to root.
root_volume() {
  docker run --rm -v "$1:/v" --entrypoint sh "$image" -c "chown -R root:root /v; chmod 755 /v; $2"
}

# check <name> <expected user> <docker run arguments>
check() {
  name="$1" want="$2"
  shift 2
  docker rm -f "$id" >/dev/null 2>&1 || true
  docker run -d --name "$id" "$@" "$image" >/dev/null
  ok=""
  for _ in $(seq 1 40); do
    if docker exec "$id" wget -qO /dev/null http://127.0.0.1:3001/healthz 2>/dev/null; then ok=1; break; fi
    [ "$(docker inspect -f '{{.State.Running}}' "$id")" = true ] || break
    sleep 0.5
  done
  user="$(docker exec "$id" awk '/^Uid:/ {print $2}' /proc/1/status 2>/dev/null || true)"
  warned=no
  if docker logs "$id" 2>&1 | grep -q "WARNING: Docked runs as root"; then warned=yes; fi
  want_warning=no
  [ "$want" != 0 ] || want_warning=yes
  if [ -n "$ok" ] && [ "$user" = "$want" ] && [ "$warned" = "$want_warning" ]; then
    echo "ok    $name (user $user)"
  else
    echo "FAIL  $name: answers=${ok:-no} user=${user:-none} want=$want warned=$warned"
    docker logs "$id" 2>&1 | tail -5
    failed=1
  fi
}

fresh() {
  cleanup
  docker volume create "$id-data" >/dev/null
  docker volume create "$id-db" >/dev/null
}

check "no settings" 10001
fresh
check "new volume" 10001 -v "$id-data:/data"
fresh
root_volume "$id-data" "touch /v/users.db"
check "root-owned volume" 10001 -v "$id-data:/data"
fresh
root_volume "$id-db" "touch /v/other-app; mkdir /v/other-dir; ln -s /etc/passwd /v/docked.db-journal"
check "root-owned folder for DATABASE_PATH" 10001 -v "$id-data:/data" -v "$id-db:/db" -e DATABASE_PATH=/db/docked.db
owners="$(docker exec -u 0 "$id" stat -c '%U' /db/other-app /db/other-dir /etc/passwd /db/docked.db /db/jwt_secret | tr '\n' ' ')"
if [ "$owners" = "root root root docked docked " ]; then
  echo "ok    only Docked's own files changed hands"
else
  echo "FAIL  owners: $owners"
  failed=1
fi
check "the same folder at the next start" 10001 -v "$id-data:/data" -v "$id-db:/db" -e DATABASE_PATH=/db/docked.db
fresh
check "cap_drop ALL, new volume" 0 -v "$id-data:/data" --cap-drop ALL
fresh
root_volume "$id-data" "touch /v/users.db"
check "cap_drop ALL, root-owned volume" 0 -v "$id-data:/data" --cap-drop ALL
fresh
root_volume "$id-db" "touch /v/docked.db"
check "a mount that refuses chown" 0 -v "$id-data:/data" -v "$id-db:/db" -e DATABASE_PATH=/db/docked.db --cap-drop CHOWN
fresh
root_volume "$id-data" "touch /v/users.db"
check "read-only container" 10001 -v "$id-data:/data" --read-only
fresh
check "its own user, new volume" 1234 -v "$id-data:/data" --user 1234:1234
exit "$failed"
