# Local GeoIP and ASN databases

NaiveProxy reads MaxMind MMDB files locally. No IP address is sent to a third-party lookup API during a client connection.

## Data shown in the panel

For public client IP addresses, the active-device tooltip can show country, region, city, ASN and autonomous-system organization (usually the ISP or hosting provider). Results depend on database coverage and are approximate. Private, loopback, link-local and invalid IP addresses are not geolocated.

The proxy continues working when databases are absent or a lookup has no match. The database files are optional.

## Configure the free GeoLite2 source

1. Create a free account at https://www.maxmind.com/en/geolite2/signup.
2. In the MaxMind account, create a license key for GeoIP Update and note the Account ID. Treat the key as a password.
3. On the server, create `/etc/GeoIP.conf` with root-only permissions:

```ini
AccountID YOUR_ACCOUNT_ID
LicenseKey YOUR_LICENSE_KEY
EditionIDs GeoLite2-City GeoLite2-ASN
DatabaseDirectory /opt/NaiveProxy/data/geoip
```

For example:

```bash
sudo install -o root -g root -m 0600 /dev/null /etc/GeoIP.conf
sudoedit /etc/GeoIP.conf
```

Do not commit this file or share its contents. The installer installs the `geoipupdate` package and the `naiveproxy-geoip-update.service` / `naiveproxy-geoip-update.timer` units.

4. Run the first update and enable daily checks:

```bash
sudo systemctl start naiveproxy-geoip-update.service
sudo systemctl enable --now naiveproxy-geoip-update.timer
```

The updater compares database checksums and restarts Caddy only when a database actually changes. If a download fails, GeoIP Update leaves the previously installed database in place; a failed update does not stop the proxy. The next daily timer run retries.

## Files and permissions

- `/opt/NaiveProxy/data/geoip/GeoLite2-City.mmdb`
- `/opt/NaiveProxy/data/geoip/GeoLite2-ASN.mmdb`
- `/etc/GeoIP.conf` — root-only credentials, never stored in the repository.
- `/usr/local/lib/naiveproxy/geoip-update.sh` — updater wrapper installed by the manager.
- `naiveproxy-geoip-update.timer` — daily update check with a randomized delay.

The database directory is root-owned and readable by the NaiveProxy service group. GeoIP enrichment is done locally by the proxy process and is stored with active-session metadata. Active device records are ephemeral and are cleared when the proxy restarts, consistent with the existing active-session model.

## Attribution and licensing

GeoLite2 is provided by MaxMind and is subject to the GeoLite2 End User License Agreement. Review the current terms at https://www.maxmind.com/en/geolite2/eula. GeoLite2 requires attribution to MaxMind; include the following notice where required:

> This product includes GeoLite2 data created by MaxMind, available from https://www.maxmind.com.

MaxMind recommends keeping databases current; GeoLite2 City and ASN releases are published on different schedules. The daily timer checks for updates without assuming a fixed release day.
