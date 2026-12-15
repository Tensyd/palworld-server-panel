# Palworld Server Panel

[简体中文](README.md) · [English](README_EN.md)

[![Release](https://img.shields.io/badge/release-v4.0.0-blue.svg)](https://github.com/Tensyd/palworld-server-panel/releases/tag/v4.0.0)
[![CI](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml/badge.svg)](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml)
[![Docker Compose](https://img.shields.io/badge/deploy-Docker%20Compose-2496ED.svg)](docs/DOCKER.md)
[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg)](go.mod)
[![Rust](https://img.shields.io/badge/Rust-1.89%2B-B7410E.svg)](native/Cargo.toml)
[![License MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

Manage a Linux Palworld Dedicated Server from your browser. Install the game, back up worlds, adjust settings, deploy mods and update the server from one panel. The web interface is in Simplified Chinese.

**Version 4.0.0** uses Go for the web service and maintenance tasks. A Rust worker validates save and mod uploads. The web assets are embedded, so the panel runs without Python, Gunicorn or Node.js.

[Release notes](docs/releases/v4.0.0.md) · [Migration and rollback](docs/GO_RUST.md) · [Settings reference](docs/CONFIGURATION.md) · [Linux x86-64 installer](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-linux-amd64.tar.gz)

> [!IMPORTANT]
> The panel has no built-in login. Use localhost, an SSH tunnel, a trusted private network or an authenticated reverse proxy. Replace the sample `RCON_PASSWORD` before starting. Stop the game and back up the environment and data directories before upgrading.

![Dashboard with server status, player count, resource history and active world](docs/screenshots/dashboard.png)

[Mobile layout](docs/screenshots/mobile.png) · [Installer](docs/screenshots/installer.png) · [Update manager](docs/screenshots/updates.png)

## Choose a deployment

| Use case | Downloads and guides |
| --- | --- |
| New Docker Compose installation | [Source bundle](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-source.tar.gz) · [Docker guide](docs/DOCKER.md) |
| Ubuntu or Debian x86-64 with systemd | [Prebuilt installer](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-linux-amd64.tar.gz) · [Checksums](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/SHA256SUMS) · [Native guide](docs/SYSTEMD.md) |
| Existing 3.0 server | [Migration guide](docs/GO_RUST.md) · [FAQ](docs/FAQ.md) |

### Docker Compose quick start

Use a new directory for a fresh installation. Keep the existing `.env` when upgrading.

```bash
git clone --depth 1 --branch v4.0.0 https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
cp .env.example .env
```

Set a unique `RCON_PASSWORD` in `.env`. Compose publishes the RCON port on the host by default. If the panel is the only RCON client, remove the `RCON_PORT` mapping under `palworld.ports` in `docker-compose.yml`. Keep the RCON environment variables for communication between containers.

```bash
docker compose config --quiet
docker compose up -d --build
docker compose logs -f palworld
```

SteamCMD downloads the dedicated server on first start. Press `Ctrl+C` to stop following the logs. The containers keep running. Open [http://127.0.0.1:8080](http://127.0.0.1:8080) on the host. The default game and query ports are `8211/udp` and `27015/udp`.

```bash
docker compose ps
docker compose exec -T panel panel --version
docker compose exec -T panel panel-files --version
docker compose logs --tail=80 panel
```

### Native installation

Run these commands in a new directory on an x86-64 Ubuntu or Debian machine with systemd. They download the bundle, verify its SHA-256 digest, print both program versions and install the panel on localhost. The installer creates or updates system services and a timer.

```bash
base=https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0
pkg=palworld-server-panel-v4.0.0-linux-amd64
curl -fLO "$base/$pkg.tar.gz" &&
curl -fLO "$base/SHA256SUMS" &&
grep -F "  $pkg.tar.gz" SHA256SUMS | sha256sum --check - &&
tar -xzf "$pkg.tar.gz" &&
cd "$pkg" &&
./bin/panel --version &&
./bin/panel-files --version &&
sudo env PANEL_BIND=127.0.0.1 INSTALL_PALWORLD=false bash install.sh
```

Use the installation wizard to download the game. To install or validate it during setup, stop the game first and omit `INSTALL_PALWORLD=false`. Native settings live in `/etc/palworld-panel.env`. The installer retains nonempty values from this file, including any existing bind address.

### Upgrade from 3.0

1. Finish pending mod, update and save operations. Record the active world ID and server state. Save the world, shut down the game and stop the old panel and scheduled jobs.
2. Back up the complete data set and deployment files outside the project. Keep the old image or binaries, service definitions and environment for rollback.
3. For Docker, check out the new version in the same Compose project, retain `.env` and the original mounts, and rebuild both services. Running `docker compose up -d --build` starts the game. For systemd, use the new bundle with `INSTALL_PALWORLD=false` and review existing settings and the timer.
4. Confirm the world ID, players, settings, saves, mods, RCON and ports before reopening access. If you roll back, preserve progress made on 4.0 separately before restoring the matching old files and data.

## Daily operations

| Area | What you can do |
| --- | --- |
| Dashboard and players | Start and stop the game, inspect the game version and active world, and track CPU, memory, disk usage and system load |
| Server settings | Search by Chinese label, group or INI key, select crossplay platforms, review a diff and save changes |
| Worlds | Back up the current world, import ZIP files, create or switch slots and restore the original running or stopped state |
| Mods | Import PAK or ZIP files, stage replacements and activation changes, deploy eligible Workshop server PAKs and restore trashed entries |
| Logs and RCON | Follow logs, send commands and review administrative actions |
| Updates and setup | Compare Steam manifests, apply updates, repair files and review progress |

| [Server configuration](docs/CONFIGURATION.md) | [Save management](docs/FAQ.md) |
| --- | --- |
| ![Configuration search and fields](docs/screenshots/config.png) | ![Active world and save slots](docs/screenshots/saves.png) |

The desktop sidebar becomes bottom navigation on phones. Choose light, dark or system appearance and optionally reduce transparency. Animations follow the system’s reduced motion setting.

### Game updates and panel upgrades

The dashboard shows the **game version**. The update manager checks the dedicated server against Steam. Docker updates start on request. The systemd timer checks every 30 minutes and applies updates only if `AUTO_UPDATE_ENABLED=true`. The panel backs up an existing world while stopped and restores the previous service state after a successful update.

To upgrade the **panel**, rebuild both Docker images or install the new native bundle. Check the installed version with `panel --version` and `panel-files --version`.

### RCON shortcuts

Run `Info`, `ShowPlayers` and `Save` directly. The other five shortcuts prompt for details and confirmation before running `Broadcast`, `KickPlayer`, `BanPlayer`, `UnBanPlayer` or `Shutdown`. Player actions accept a 17-digit SteamID or a platform-prefixed ID. Use printable ASCII for broadcast and shutdown messages.

`Shutdown` defaults to 60 seconds. A value of 0 shuts down immediately. Docker may restart the game after it exits. Use **Stop** in the panel to keep it offline.

## Storage and development

Docker stores the game and worlds under `data/palworld/`, SteamCMD under `data/steamcmd/` and panel backups, save slots, mods and audit history under `data/panel/`. Keep all three directories, `.env` and any Compose overrides together when migrating.

Source builds require Go 1.25+, Rust 1.89+, Cargo, Make and a system linker. Install rustfmt, Clippy and a C compiler for the complete checks. Run the following from the repository root on Linux.

```bash
make check test build
./bin/panel --version
./bin/panel-files --version
```

[Development](docs/GO_RUST.md) · [Mod management](docs/MODS.md) · [Security](docs/SECURITY.md) · [Roadmap](ROADMAP.md) · [MIT license](LICENSE)

## Release history

[v4.0.0](docs/releases/v4.0.0.md) · [v3.0.0](docs/releases/v3.0.0.md) · [v2.0.1](docs/releases/v2.0.1.md) · [v2.0.0](docs/releases/v2.0.0.md) · [v0.1.0-beta](docs/releases/v0.1.0-beta.md)
