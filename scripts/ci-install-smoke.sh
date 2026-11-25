#!/usr/bin/env bash
set -Eeuo pipefail

suffix="${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}"
base_container="naiveproxy-systemd-base-${suffix}"
container="naiveproxy-install-smoke-${suffix}"
image="naiveproxy-systemd-smoke:${suffix}"

cleanup() {
  status=$?
  if [[ "$status" -ne 0 ]] && docker inspect "$container" >/dev/null 2>&1; then
    docker exec "$container" journalctl -u naiveproxy-caddy.service -u naiveproxy-manager.service -u fail2ban.service --no-pager -n 100 || true
  fi
  docker rm -f "$container" "$base_container" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

docker run --name "$base_container" ubuntu:24.04 bash -lc \
  'apt-get update -y && DEBIAN_FRONTEND=noninteractive apt-get install -y systemd systemd-sysv procps'
docker commit "$base_container" "$image" >/dev/null
docker rm "$base_container" >/dev/null

docker run --privileged --detach --name "$container" \
  --tmpfs /run --tmpfs /run/lock \
  --volume /sys/fs/cgroup:/sys/fs/cgroup:rw \
  "$image" /sbin/init >/dev/null

booted=0
for _ in $(seq 1 30); do
  if docker exec "$container" test "$(docker exec "$container" ps -p 1 -o comm= | tr -d '[:space:]')" = systemd; then
    booted=1
    break
  fi
  sleep 2
done
if [[ "$booted" -ne 1 ]]; then
  docker exec "$container" ps -p 1 -o pid,comm,args
  exit 1
fi

git checkout -b ci-install-smoke "$GITHUB_SHA"
docker cp . "$container:/tmp/NaiveProxy"

docker exec "$container" bash -lc \
  'cd /tmp/NaiveProxy && NAIVEPROXY_REPO_URL=file:///tmp/NaiveProxy NAIVEPROXY_BRANCH=ci-install-smoke bash install.sh'

docker exec "$container" bash -lc '
set -Eeuo pipefail
systemctl is-active --quiet naiveproxy-caddy.service
systemctl is-active --quiet naiveproxy-manager.service
systemctl is-active --quiet fail2ban.service
fail2ban-client ping
for _ in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:8787/api/health >/tmp/naiveproxy-health.json; then break; fi
  sleep 1
done
grep -q status /tmp/naiveproxy-health.json && grep -q ok /tmp/naiveproxy-health.json
curl -fsS http://127.0.0.1:8787/ | grep -q "NaiveProxy Manager"
token="$(sed -n "s/^NAIVEPROXY_ADMIN_TOKEN=//p" /etc/naiveproxy/manager.env)"
[[ ${#token} -ge 32 ]]
created="$(curl -fsS -H "Authorization: Bearer $token" -H "Content-Type: application/json" -d "{\"username\":\"ci-user\",\"password\":\"ci-password-for-install-smoke\"}" http://127.0.0.1:8787/api/v1/users)"
[[ "$created" == *"ci-user"* ]]
[[ "$created" != *"ci-password-for-install-smoke"* ]]
listed="$(curl -fsS -H "Authorization: Bearer $token" http://127.0.0.1:8787/api/v1/users)"
[[ "$listed" == *"ci-user"* ]]
backup="$(curl -fsS -X POST -H "Authorization: Bearer $token" http://127.0.0.1:8787/api/v1/backups)"
backup_name="$(printf "%s" "$backup" | sed -n "s/.*\"name\":\"\([^\"]*\)\".*/\1/p")"
[[ -n "$backup_name" ]]
curl -fsS -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:8787/api/v1/backups/$backup_name" >/dev/null
stat -c "%a" /opt/naiveproxy/data | grep -qx "700"
stat -c "%a" /opt/naiveproxy/data/manager.db.key | grep -qx "600"
';
