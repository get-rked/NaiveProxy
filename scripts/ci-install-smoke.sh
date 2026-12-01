#!/usr/bin/env bash
set -Eeuo pipefail

suffix="${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}"
base_container="naiveproxy-systemd-base-${suffix}"
container="naiveproxy-install-smoke-${suffix}"
image="naiveproxy-systemd-smoke:${suffix}"

cleanup() {
  status=$?
  if [[ "$status" -ne 0 ]] && docker inspect "$container" >/dev/null 2>&1; then
    docker logs "$container" || true
    if [[ "$(docker inspect -f '{{.State.Running}}' "$container" 2>/dev/null || true)" == "true" ]]; then
      docker exec "$container" journalctl -u naiveproxy-caddy.service -u naiveproxy-manager.service -u fail2ban.service --no-pager -n 100 || true
    fi
  fi
  docker rm -f "$container" "$base_container" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

docker run --name "$base_container" ubuntu:24.04 bash -lc \
  'apt-get update -y && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends systemd systemd-sysv procps'
docker commit "$base_container" "$image" >/dev/null
docker rm "$base_container" >/dev/null

docker run --privileged --cgroupns=host --detach --name "$container" \
  --env container=docker \
  --tmpfs /run --tmpfs /run/lock \
  --volume /sys/fs/cgroup:/sys/fs/cgroup:rw \
  "$image" /sbin/init >/dev/null

booted=0
for _ in $(seq 1 30); do
  pid1="$(docker exec "$container" ps -p 1 -o comm= 2>/dev/null | tr -d '[:space:]' || true)"
  if [[ "$pid1" == "systemd" ]]; then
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
docker cp . "$container:/root/NaiveProxy"
docker exec "$container" chown -R root:root /root/NaiveProxy
docker exec "$container" bash -lc 'printf "127.0.0.1 proxy.example.test gate.example.test\\n" >> /etc/hosts'

docker exec "$container" bash -lc '
set +e
cd /root/NaiveProxy || { echo "NaiveProxy checkout is missing"; exit 99; }
[[ -f install.sh ]] || { echo "install.sh is missing in /root/NaiveProxy"; ls -la; exit 99; }
NAIVEPROXY_DOMAIN=proxy.example.test NAIVEPROXY_PROBE_DOMAIN=gate.example.test NAIVEPROXY_SERVER_IPS=127.0.0.1 bash ./install.sh 2>&1 | sed -E -e "s/^(NAIVEPROXY_ADMIN_TOKEN=)[a-f0-9]{64}$/\\1[REDACTED]/" -e "s/^([a-f0-9]{64})$/[ADMIN_TOKEN_REDACTED]/"
install_status="${PIPESTATUS[0]}"
exit "$install_status"
'

docker exec "$container" bash -lc '
set -Eeuo pipefail
cd /root/NaiveProxy
on_failure() {
  local status=$?
  printf "install smoke failed at command: %s (status %s)\\n" "$BASH_COMMAND" "$status" >&2
  if [[ -s /tmp/naiveproxy-rollback-install.log ]]; then
    cat /tmp/naiveproxy-rollback-install.log >&2
  fi
  journalctl -u naiveproxy-caddy.service -u naiveproxy-manager.service -u fail2ban.service --no-pager -n 100 >&2 || true
  exit "$status"
}
trap on_failure ERR
cd /root/NaiveProxy
systemctl is-active --quiet naiveproxy-caddy.service
systemctl is-active --quiet naiveproxy-manager.service
systemctl is-active --quiet fail2ban.service
fail2ban-client ping
[[ -s /opt/naiveproxy/data/sites/site-one/index.html ]]
[[ -s /opt/naiveproxy/data/sites/site-two/index.html ]]
[[ "$(stat -c "%U:%G" /opt/naiveproxy/data/sites/site-one/index.html)" == "root:naiveproxy" ]]
[[ "$(stat -c "%a" /opt/naiveproxy/data/sites/site-one/index.html)" == "640" ]]
[[ "$(stat -c "%a" /opt/naiveproxy/data/sites/site-two/index.html)" == "640" ]]
if flock -n /opt/naiveproxy/data/.caddy.lock true; then echo "Caddy service did not hold its lock"; exit 1; fi
if flock -n /opt/naiveproxy/data/.manager.lock true; then echo "Manager service did not hold its lock"; exit 1; fi
for _ in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:8787/api/health >/tmp/naiveproxy-health.json; then break; fi
  sleep 1
done
grep -q status /tmp/naiveproxy-health.json && grep -q ok /tmp/naiveproxy-health.json
curl -fsS http://127.0.0.1:8787/ | grep -q "NaiveProxy Manager"
[[ "$(stat -c "%U:%G" /etc/naiveproxy/backup.key)" == "root:naiveproxy" ]]
[[ "$(stat -c "%a" /etc/naiveproxy/backup.key)" == "640" ]]
[[ "$(wc -c < /etc/naiveproxy/backup.key)" -eq 65 ]]
token="$(sed -n "s/^NAIVEPROXY_ADMIN_TOKEN=//p" /etc/naiveproxy/manager.env)"
[[ ${#token} -ge 32 ]]
panel_path="$(sed -n "s/^NAIVEPROXY_PANEL_BASE_PATH=//p" /etc/naiveproxy/manager.env)"
[[ "$panel_path" =~ ^/p-[a-f0-9]{48}$ ]]
panel_env_path="$(sed -n "s/^NAIVEPROXY_PANEL_BASE_PATH=//p" /etc/naiveproxy/panel.env)"
[[ "$panel_env_path" == "$panel_path" ]]
grep -Fq "$panel_path/assets/" /opt/naiveproxy/web/index.html
runuser -u naiveproxy -- env NAIVEPROXY_PANEL_BASE_PATH="$panel_path" /opt/naiveproxy/bin/npmgr -db /opt/naiveproxy/data/manager.db caddy-config >/dev/null
grep -Fq "admin 127.0.0.1:2019" /opt/naiveproxy/data/Caddyfile
if grep -Fq "panel.example.test" /opt/naiveproxy/data/Caddyfile; then echo "third panel hostname must not be required" >&2; exit 1; fi
runuser -u naiveproxy -- env -u NAIVEPROXY_PANEL_BASE_PATH /opt/naiveproxy/bin/npmgr -db /opt/naiveproxy/data/manager.db caddy-config >/dev/null
created="$(curl -fsS -H "Authorization: Bearer $token" -H "Content-Type: application/json" -d "{\"username\":\"ci-user\",\"password\":\"ci-password-for-install-smoke\"}" http://127.0.0.1:8787/api/v1/users)"
[[ "$created" == *"ci-user"* ]]
[[ "$created" != *"ci-password-for-install-smoke"* ]]
listed="$(curl -fsS -H "Authorization: Bearer $token" http://127.0.0.1:8787/api/v1/users)"
[[ "$listed" == *"ci-user"* ]]
backup="$(curl -fsS -X POST -H "Authorization: Bearer $token" http://127.0.0.1:8787/api/v1/backups)"
backup_name="$(printf "%s" "$backup" | sed -n "s/.*\"name\":\"\([^\"]*\)\".*/\1/p")"
[[ -n "$backup_name" ]]
systemctl stop naiveproxy-manager.service naiveproxy-caddy.service
/opt/naiveproxy/bin/npmgr -db /opt/naiveproxy/data/manager.db restore -file "/opt/naiveproxy/data/backups/$backup_name"
stat -c "%U" /opt/naiveproxy/data/manager.db | grep -qx "naiveproxy"
stat -c "%U" /opt/naiveproxy/data/manager.db.key | grep -qx "naiveproxy"
stat -c "%a" /opt/naiveproxy/data | grep -qx "700"
stat -c "%a" /opt/naiveproxy/data/manager.db.key | grep -qx "600"
systemctl start naiveproxy-caddy.service naiveproxy-manager.service
for _ in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:8787/api/health >/dev/null; then break; fi
  sleep 1
done
listed_after_restore="$(curl -fsS -H "Authorization: Bearer $token" http://127.0.0.1:8787/api/v1/users)"
[[ "$listed_after_restore" == *"ci-user"* ]]
curl -fsS -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:8787/api/v1/backups/$backup_name" >/dev/null

# Exercise the install script real failure trap against an already-running install.
old_npmgr="$(sha256sum /opt/naiveproxy/bin/npmgr)"
old_caddy="$(sha256sum /opt/naiveproxy/bin/caddy)"
old_web="$(sha256sum /opt/naiveproxy/web/index.html)"
old_env="$(sha256sum /etc/naiveproxy/manager.env)"
old_backup_key="$(sha256sum /etc/naiveproxy/backup.key)"
old_panel_env="$(sha256sum /etc/naiveproxy/panel.env)"
old_key="$(sha256sum /opt/naiveproxy/data/manager.db.key)"
old_caddyfile="$(sha256sum /opt/naiveproxy/data/Caddyfile)"
trap - ERR
if NAIVEPROXY_SKIP_DOMAIN_SETUP=1 NAIVEPROXY_TEST_FAIL_AFTER_DEPLOY=1 bash install.sh >/tmp/naiveproxy-rollback-install.log 2>&1; then
  rollback_status=0
else
  rollback_status=$?
fi
trap on_failure ERR
assert_same() {
  local label="$1" path="$2" expected="$3" actual
  actual="$(sha256sum "$path")"
  if [[ "$actual" != "$expected" ]]; then
    printf "rollback verification failed for %s\\nexpected: %s\\nactual:   %s\\n" "$label" "$expected" "$actual" >&2
    exit 1
  fi
  printf "rollback verification passed: %s\\n" "$label"
}
[[ "$rollback_status" -ne 0 ]] || { echo "forced failure unexpectedly succeeded" >&2; exit 1; }
grep -q "Тестовый отказ после развёртывания" /tmp/naiveproxy-rollback-install.log
grep -q "выполняется восстановление предыдущего состояния" /tmp/naiveproxy-rollback-install.log
assert_same "npmgr binary" /opt/naiveproxy/bin/npmgr "$old_npmgr"
assert_same "Caddy binary" /opt/naiveproxy/bin/caddy "$old_caddy"
assert_same "web UI" /opt/naiveproxy/web/index.html "$old_web"
assert_same "manager environment" /etc/naiveproxy/manager.env "$old_env"
assert_same "backup encryption key" /etc/naiveproxy/backup.key "$old_backup_key"
assert_same "panel environment" /etc/naiveproxy/panel.env "$old_panel_env"
assert_same "database key" /opt/naiveproxy/data/manager.db.key "$old_key"
assert_same "Caddyfile" /opt/naiveproxy/data/Caddyfile "$old_caddyfile"
systemctl is-active --quiet naiveproxy-caddy.service
systemctl is-active --quiet naiveproxy-manager.service
systemctl is-active --quiet fail2ban.service
health_ready=0
for _ in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:8787/api/health >/tmp/naiveproxy-health-after-rollback.json; then health_ready=1; break; fi
  sleep 1
done
[[ "$health_ready" -eq 1 ]]
grep -q ok /tmp/naiveproxy-health-after-rollback.json
listed_after_rollback="$(curl -fsS -H "Authorization: Bearer $token" http://127.0.0.1:8787/api/v1/users)"
[[ "$listed_after_rollback" == *"ci-user"* ]]
if find /var/backups/naiveproxy -maxdepth 1 -type d -name "install.*" -print -quit | grep -q .; then
  echo "installer rollback left a stale snapshot directory" >&2
  exit 1
fi
';
