# NaiveProxy Server Manager

Отчёт о проверках и известных ограничениях: [TESTING.md](TESTING.md).

Автономная программа для установки и сопровождения для установки и сопровождения серверной части
NaïveProxy на чистом Ubuntu VPS.

Версия программы: `0.1.0`

Поддерживаемые ОС: Ubuntu Server `22.04` и `24.04`

Поддерживаемые архитектуры: `amd64`, `arm64`

Стандартный listener: `TCP/443` с HTTP/2. HTTP/3 не включается автоматически.

> [!WARNING]
> `klzgrad/forwardproxy` помечен авторами как experimental. Он не даёт
> абсолютной гарантии незаметности или безопасности в среде, где ошибка может
> угрожать свободе или физической безопасности пользователя.

## Что устанавливается

Сервер NaïveProxy — не отдельный процесс `naive`. Программа собирает Caddy с
naïve-веткой `forwardproxy`, которая принимает HTTP CONNECT, выполняет Basic
Auth, padding negotiation и проксирование.

По умолчанию используется воспроизводимая комбинация:

- Caddy `v2.11.4`;
- `klzgrad/forwardproxy` commit
  `d62c80d3dd2c706b6b87579844d2397bddd18317`;
- Go `1.26.5`;
- xcaddy `0.4.5`.

Загрузки Go и xcaddy проверяются по закреплённым SHA-256. Упрощённая сборка
всегда использует актуальную source build; выбор устаревшего prebuilt asset
через установочное меню отключён.

## Возможности

### Установка и управление

- Установочное меню содержит только `Установка / обновление` и `Выход`.
- При установке запрашиваются два имени: домен прокси и отдельный домен probe.
- DNS, TLS/ACME, сборка Caddy, hardened ACL и запуск сервиса настраиваются автоматически.
- Создаётся один пользователь с криптографически случайным паролем; количество пользователей не запрашивается.
- HTTP/2 включён по умолчанию, без выбора транспортных вариантов.
- Команда `get-naiveproxy` запускает меню управления пользователями,
  диагностики, дополнительных настроек, обновления, отката и удаления.
- Дополнительные параметры транспорта, портов, ACL и обычного сайта доступны
  только через `get-naiveproxy`.
- `Non-interactive manifest` оставлен для автоматизированных развёртываний.

### TLS и transport

- автоматический публичный сертификат Caddy/ACME;
- существующие `fullchain.pem` и private key;
- проверка cert/key pair, SAN и срока действия;
- HTTPS через HTTP/2 по умолчанию;
- QUIC через HTTP/3 можно включить позднее через `get-naiveproxy`;
- опциональное отключение HTTP→HTTPS redirect.

Naïve forwardproxy должен быть catch-all listener на `:443`. Программа намеренно
не обещает нестандартный серверный порт, потому что upstream прямо требует,
чтобы адрес начинался с `:443`.

### Пользователи

- от 1 до 500 пользователей;
- автоматическая CSPRNG-генерация;
- ручной ввод без отображения пароля;
- импорт `login<TAB>password`;
- добавление и удаление пользователей;
- ротация отдельного пароля;
- защита от дубликатов;
- логины и пароли не передаются через CLI arguments.

### Обычный сайт и probe resistance

- встроенный многофайловый адаптивный сайт;
- reverse proxy на другой HTTPS-сайт;
- HTTP redirect;
- нейтральный `404`;
- отдельный второй DNS-домен для `probe_resistance` / browser-auth challenge;
- секретный PAC endpoint.

Встроенный сайт содержит HTML, CSS, JavaScript и дополнительную страницу. Это
важно для новых клиентов NaïveProxy, которые могут использовать URL со
стартовой HTML-страницы для preamble-трафика.

### Egress и privacy

- `hide_ip`;
- `hide_via`;
- web-only destination ports `80 443`;
- расширенный или собственный список портов;
- unrestricted-режим с предупреждением;
- усиленная блокировка loopback, RFC1918, CGNAT, link-local, metadata, ULA и
  multicast;
- собственный deny-list;
- allow-list;
- встроенный ACL плагина;
- upstream proxy hop в упрощённой сборке отключён, чтобы не обходить обязательный hardened ACL.

`upstream` несовместим с `ports` и `acl` в самом forwardproxy. Мастер
автоматически исключает это невозможное сочетание.

### Эксплуатация

- отдельный binary `/usr/local/bin/caddy-naive`;
- отдельный `naiveproxy-caddy.service`;
- отдельный непривилегированный пользователь;
- systemd hardening и только `CAP_NET_BIND_SERVICE`;
- синхронизация собственных правил активного UFW;
- `caddy adapt --validate` и `caddy validate` от service user;
- TLS/ALPN H2, TCP/UDP listeners и authenticated CONNECT smoke, если выбранные
  ACL/порты допускают стандартную контрольную цель;
- config drift detection;
- глобальный `flock`;
- snapshot до первой мутации управляемых файлов;
- автоматический rollback при ошибке или сигнале;
- обнаружение незавершённой transaction после аварии;
- ручной откат к предыдущему snapshot;
- безопасное удаление только файлов, созданных NaiveProxy Manager.

## Требования

- чистый Ubuntu Server 22.04 или 24.04;
- root или `sudo`;
- публичный IPv4;
- два отдельных домена (прокси и probe), каждый с A-записью на VPS;
- корректные AAAA-записи обоих доменов, если они существуют;
- DNS-запись без CDN/reverse proxy, который не пропускает CONNECT;
- свободный TCP/443;
- свободный UDP/443, только если HTTP/3 позднее включён через `get-naiveproxy`;
- свободный TCP/80 для надёжного ACME и redirect;
- открытые security group/firewall порты у VPS-провайдера;
- исходящий HTTPS-доступ к GitHub, `go.dev` и Go module proxy/source hosts.

Для source build желательно не менее 1.5 GiB суммарной RAM+swap и около 3 GiB
свободного диска после распаковки toolchain. Если памяти меньше, мастер временно
создаёт swap-файл 2 GiB в собственном build-каталоге и удаляет его после сборки.
В этом случае требуется около 5 GiB свободного диска после распаковки toolchain.

Программа не может автоматически изменить NAT, CGNAT, DNS-панель или внешний
firewall VPS-провайдера без отдельных API-доступов.

## Запуск

### Установка одной командой с GitHub

```bash
sudo apt-get update && sudo apt-get install -y curl
curl -fL https://raw.githubusercontent.com/get-rked/NaiveProxy/experiment/upstream-naiveproxy-baseline/upstream/NaiveProxy/naiveproxy-server-manager.sh -o naiveproxy-server-manager.sh
chmod 700 naiveproxy-server-manager.sh
sudo bash ./naiveproxy-server-manager.sh
```

При работе непосредственно под `root` уберите `sudo`.

### Запуск из скопированного проекта

Перенесите файлы проекта на VPS и запустите:

```bash
chmod 700 naiveproxy-server-manager.sh
sudo bash ./naiveproxy-server-manager.sh
```

После установки исполняемый файл размещается в `/usr/local/sbin/naiveproxy-manager`, а команда
управления устанавливается как `/usr/local/bin/get-naiveproxy`.

Установка или обновление:

```bash
sudo naiveproxy-manager
```

Управление установленным сервером:

```bash
sudo get-naiveproxy
```

### Non-interactive quick

```bash
sudo bash ./naiveproxy-server-manager.sh \
  --apply-quick proxy.example.com probe.example.com --yes
```

Пароли генерируются внутри root-процесса и не появляются в командной строке.

### Non-interactive manifest

```bash
sudo bash ./naiveproxy-server-manager.sh \
  --apply-manifest /root/settings.json /root/users.tsv --yes
```

Для автоматизированной установки через manifest подготовьте settings JSON и
users TSV с правами `0600`. Основные enum:

- `tls.mode`: `acme` или `existing`; для `existing` задайте абсолютные исходные
  пути `tls.certificate` и `tls.private_key`;
- `decoy.mode`: `static`, `reverse_proxy`, `redirect`, `respond`;
- `privacy.probe_mode`: для этой сборки `secret_domain`; `privacy.probe_secret` — второй домен;
- `egress.target_ports_mode`: `web`, `common`, `custom`, `unrestricted`;
- `egress.acl_mode`: `hardened`, `custom_deny`, `allowlist`; hardened deny rules добавляются при любом из этих режимов;
- `server_build_mode`: `source_patched` или `upstream_prebuilt`
  (`upstream_prebuilt` только для `amd64`).

`egress.upstream` должен оставаться пустым: upstream hop отключён в этой сборке,
так как forwardproxy не совмещает его с `ports`/`acl`, а hardened ACL обязателен.

`users.tsv`:

```text
alice<TAB>long-random-password
bob<TAB>another-long-random-password
```

Оба входных файла должны принадлежать `root`, иметь права `0600` и не быть
symlink:

```bash
sudo chown root:root /root/settings.json /root/users.tsv
sudo chmod 600 /root/settings.json /root/users.tsv
```

## Клиентские файлы

По умолчанию (HTTP/2):

```text
/root/naiveproxy-clients/
```

Для каждого пользователя создаются:

- `native-<N>-<user>-h2.json`;
- `native-<N>-<user>-h3.json`, если включён HTTP/3;
- `sing-box-<N>-<user>-h2.json`;
- `sing-box-<N>-<user>-h3.json`, если включён HTTP/3.

Общие файлы:

- `clients.txt`;
- `install-report.json` без credentials;
- `checksums.sha256`.

Каталог имеет права `0700`, файлы — `0600`. Терминал показывает только путь,
но не пароли.

Пример native client:

```json
{
  "listen": "socks://127.0.0.1:1080",
  "proxy": "https://user:password@proxy.example.com"
}
```

Для QUIC используется `quic://`.

### Первый запуск клиента

Скопируйте защищённый bundle с VPS на свою машину по SSH:

```bash
scp -r root@SERVER_IP:/root/naiveproxy-clients ./
```

Скачайте native NaïveProxy из официального релиза
[`v150.0.7871.63-1`](https://github.com/klzgrad/naiveproxy/releases/tag/v150.0.7871.63-1)
для своей ОС и архитектуры, распакуйте и запустите H2-конфигурацию:

```bash
./naive ./naiveproxy-clients/native-001-user-001-h2.json
```

Затем проверьте локальный SOCKS:

```bash
curl --proxy socks5h://127.0.0.1:1080 https://www.cloudflare.com/cdn-cgi/trace
```

Для HTTP/3 запустите соответствующий файл `*-h3.json`. Bundle содержит секреты:
храните его как пароль и не отправляйте в публичные чаты или репозитории.

## Файлы сервера

```text
/usr/local/bin/caddy-naive
/usr/local/sbin/naiveproxy-manager
/etc/naiveproxy/
/var/lib/naiveproxy/
/var/lib/naiveproxy/backups/
/var/www/naiveproxy/
/var/log/naiveproxy/
/etc/systemd/system/naiveproxy-caddy.service
/root/naiveproxy-clients/
```

Данные авторизации хранятся в `/etc/naiveproxy/users.tsv`, сгенерированном
Caddyfile, `clients.txt`, клиентских JSON и transaction backup. Basic Auth по
определению требует обратимо доступного секрета; это не хеш пароля. Рабочие
серверные файлы доступны только root и service group, client bundle — только
root. Старые rotated/revoked credentials остаются в защищённых backup до их
ручного удаления; автоматической retention-политики пока нет.

## Диагностика

Откройте меню управления и диагностики:

```bash
sudo get-naiveproxy
```

Краткая сводка без открытия меню:

```bash
sudo naiveproxy-manager --status
```

```bash
sudo naiveproxy-manager --diagnose
```

Проверяются:

- systemd active/enabled;
- Caddy version;
- наличие `http.handlers.forward_proxy`;
- config drift;
- TCP/443;
- UDP/443 согласно выбранному transport;
- публичный TLS;
- ALPN `h2`;
- авторизованный CONNECT до внешнего HTTPS-сайта, если ACL и список портов
  разрешают стандартную контрольную цель; иначе этот шаг явно пропускается.

## Тестирование

Windows (Git Bash):

```powershell
python tests/test_manager.py
shellcheck -x naiveproxy-server-manager.sh
```

Linux:

```bash
bash -n naiveproxy-server-manager.sh
python3 tests/test_manager.py
shellcheck -x naiveproxy-server-manager.sh
```

Набор автоматических проверок охватывает validation, Caddyfile renderer, H2/H3, hardened ACL,
reverse proxy, управление пользователями, URI encoding, client bundle,
разделение установочного меню и CLI-управления.

## Объективные ограничения

- Нельзя гарантировать работу у любого VPS-провайдера.
- HTTP/3 может блокироваться или ограничиваться сетью.
- CDN перед доменом обычно несовместим с обычным CONNECT NaïveProxy.
- Self-signed TLS не поддерживается как production-вариант: он заметно меняет
  сетевой профиль.
- Программа не изменяет автоматически объединять неизвестный существующий
  Caddy/Nginx на 443.
- apt-зависимости и созданный системный пользователь не удаляются при
  автоматическом rollback.
- Backup не очищаются автоматически и могут содержать старые credentials.
- Внешний smoke с отдельного клиента необходим перед реальным использованием.
- Клиент NaïveProxy следует регулярно обновлять вместе с Chromium.

## Upstream

- [NaïveProxy](https://github.com/klzgrad/naiveproxy)
- [naïve forwardproxy](https://github.com/klzgrad/forwardproxy/tree/naive)
- [Caddy](https://github.com/caddyserver/caddy)
- [xcaddy](https://github.com/caddyserver/xcaddy)
- [sing-box Naive outbound](https://sing-box.sagernet.org/configuration/outbound/naive/)
