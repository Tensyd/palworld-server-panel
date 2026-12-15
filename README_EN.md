# Palworld Server Panel

[简体中文](README.md) | [English](README_EN.md)

[![CI](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml/badge.svg)](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
[![Docker Compose](https://img.shields.io/badge/deploy-Docker%20Compose-2496ED.svg)](docs/DOCKER.md)
[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg)](go.mod)
[![Rust](https://img.shields.io/badge/Rust-1.89%2B-B7410E.svg)](native/Cargo.toml)
[![Release](https://img.shields.io/badge/release-v3.0.0-blue.svg)](docs/releases/v3.0.0.md)

A modern web panel for managing a Palworld Dedicated Server. It focuses on **automation, low-maintenance operations, and a liquid glass interface**. Features include one-command Docker Compose deployment, an installation wizard, save management, visual configuration, RCON, logs, host monitoring, manual updates, audit history, and PAK mod management. It is designed for personal servers, friends-only servers, and private-network administration.

> The panel does not include authentication by default. Run it only on a private network or behind Tailscale, ZeroTier, or a trusted authenticated reverse proxy.

This branch migrates v3.0.0 to Go and Rust while keeping the same browser interface, data directories and HTTP routes. Back up your data before upgrading. See the [migration and rollback guide](docs/GO_RUST.md).

## Why Use It

- **Straightforward deployment**: Docker Compose is the recommended option, with a native Ubuntu/Debian systemd installer also available.
- **Guided installation**: The built-in wizard checks the environment and installs or repairs Palworld, SteamCMD, systemd services, and permissions.
- **Reliable updates**: Check for updates and start background updates from the panel, with stale manifest recovery, interrupted-download resumption, and visible status and logs.
- **Save management**: Create backups, import ZIP archives, create worlds, switch save slots, and delete saves.
- **Mod management** covers standalone PAK and multi-PAK ZIP import, staged changes, background deployment, and trash recovery.
- **Server settings** can be searched by Chinese label or INI key. Select crossplay platforms, identify deployment-managed options and review a diff before saving only the fields you changed.
- **Liquid glass interface** with a grouped sidebar and mobile bottom navigation. Select a metric to view CPU, memory or disk history, or switch to system load. The appearance menu offers light, dark and system themes plus reduced transparency. Animations follow the system’s reduced motion preference.
- **Complete operations view**: Server status, online players, logs, configuration, RCON, saves, updates, audit history, and host monitoring are available on one page.
- **Auditable operations**: Administrative actions are written to an audit log.
- **Native build** uses Go for the control API, maintenance tasks and embedded pages. A Rust worker validates uploads on demand. The browser uses plain CSS and JavaScript.

## Screenshots

![Dashboard](docs/screenshots/dashboard.png)

[View the mobile layout](docs/screenshots/mobile.png)

| Visual Configuration | Save Management |
| --- | --- |
| ![Config](docs/screenshots/config.png) | ![Save slots](docs/screenshots/saves.png) |

| Manual Updates | Installation Wizard |
| --- | --- |
| ![Update manager](docs/screenshots/updates.png) | ![Installer](docs/screenshots/installer.png) |

## Automation

- **First-run setup**: In Docker mode, the Palworld container installs SteamCMD and Palworld Dedicated Server on its first start.
- **Environment checks**: The installation wizard checks apt, systemd, the Rust file worker, curl, tar, SteamCMD, Palworld, environment variables, and service state.
- **Configuration workflow**: Before saving, the panel shows changed fields. Save-and-restart displays each step from writing the configuration through service recovery.
- **Save switching**: The panel backs up the world while stopped, switches saves, then restores the original running or stopped state. An interrupted switch can be recovered on restart.
- **Applying PAK changes** backs up the active world and restores the prior service state. If deployment fails, the panel attempts to restore the previous files.
- **Update workflow**: The panel compares Steam depot manifests and runs updates in the background. SteamCMD uses TCP mode, backs up and refreshes rejected manifests, and resumes interrupted updates after a container restart.
- **Audit trail**: Start, stop, restart, configuration, RCON, and save actions are recorded.

## Features

| Category | Features |
| --- | --- |
| Server control | Start, stop, restart, runtime state, online players |
| Configuration | Visual `PalWorldSettings.ini` editing, change confirmation, save and restart |
| Saves | Backup, ZIP import, new world creation, slot switching, deletion |
| Mods | PAK and ZIP import, staged changes, file replacement, background deployment and recovery, trash recovery, and Workshop server PAK extraction and archiving |
| Logs and RCON | Live logs, manual command input, and eight RCON shortcuts |
| Host monitoring | CPU, memory, disk, load, uptime, compact trend charts |
| Updates | Manual update checks and background update execution |
| Installation wizard | Environment checks, Palworld installation, SteamCMD checks, permission and service repair |
| Audit history | Start, stop, restart, configuration, RCON, and save-operation records |
| Deployment | Recommended Docker Compose deployment and optional native systemd deployment |

## Recommended Deployment: Docker Compose

This is the recommended deployment method for most users.

```bash
git clone https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
cp .env.example .env
```

Set a unique RCON password in `.env` before the first start.

```env
RCON_PASSWORD=change-this-password
```

Start the services:

```bash
docker compose up -d --build
```

The panel binds to `127.0.0.1:8080` on the host by default. Access it through a reverse proxy on the same host, an SSH tunnel, or Tailscale Funnel/Serve. Example Nginx location block:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

On the first start, the `palworld` container installs SteamCMD and Palworld Dedicated Server. The required time depends on network and disk performance.

See the [Docker deployment guide](docs/DOCKER.md) for details.

## Native Ubuntu/Debian Deployment

For a prebuilt Linux bundle, extract it and run the last command below. A source install requires either Docker BuildKit or Go 1.25+, Rust 1.89+, Cargo, Make and a system linker.

```bash
git clone https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
sudo bash install.sh
```

See the [systemd deployment guide](docs/SYSTEMD.md) for details. For development on Linux, run `make check test build` to verify the code and create `bin/panel` and `bin/panel-files`.

## RCON Shortcuts

In the **RCON console**, enter commands manually or use the built-in shortcuts.

- **Run immediately** with `Info` for server details, `ShowPlayers` for the player list, or `Save` to save the world.
- **Enter details and confirm** before using `Broadcast`, `KickPlayer`, `BanPlayer`, `UnBanPlayer`, or `Shutdown`. For player actions, enter the 17-digit SteamID returned by `ShowPlayers` and the panel adds `steam_` automatically. You can also enter a player ID that already includes its platform prefix.
- Broadcasts and shutdown notices accept printable ASCII, such as `Maintenance_in_5_minutes`. Scheduled shutdown defaults to 60 seconds. Enter 0 to shut down immediately. With Docker automatic restart enabled, the container starts again after the game process exits. Use **Stop** in the panel to keep the server stopped.

## Auto Update

Native systemd deployments have two separate update entry points. Do not confuse them:

```bash
# Scheduled check (every 30 minutes); AUTO_UPDATE_ENABLED decides whether to apply
systemctl status palworld-panel-update.timer
journalctl -u palworld-panel-auto-update.service -n 100

# "Update now" in the panel starts this unit and ignores AUTO_UPDATE_ENABLED
systemctl status palworld-panel-update.service
```

Enable automatic apply (off by default):

```bash
sudo sed -i 's/^AUTO_UPDATE_ENABLED=.*/AUTO_UPDATE_ENABLED=true/' /etc/palworld-panel.env
sudo systemctl restart palworld-panel.service
```

With it disabled the timer still checks every 30 minutes, so the panel keeps reporting "update available" — it just will not stop your server on its own.

Full flow: detect → broadcast countdown → RCON save → stop → back up saves → SteamCMD → fix ownership → start → verify manifest. SteamCMD always uses `-tcp`, retries three times with a 30 minute cap per attempt, and moves a stale `appmanifest` aside when it sees `Access Denied` or `StateFlags=6` instead of failing forever.

Tunables (set in `/etc/palworld-panel.env`):

| Variable | Default | Purpose |
|---|---|---|
| `AUTO_UPDATE_ENABLED` | `false` | Whether the timer applies updates |
| `AUTO_UPDATE_WARN_MINUTES` | `10` | In-game countdown when players are online |
| `STEAMCMD_RETRIES` | `3` | SteamCMD attempt count |
| `STEAMCMD_ATTEMPT_TIMEOUT` | `1800` | Per-attempt timeout in seconds |
| `STEAMCMD_TCP` | `true` | Force SteamCMD over TCP |
| `RCON_SAVE_REQUIRED` | `false` | Abort the update when the RCON save fails |
| `STEAM_MANIFEST_URL` | `https://api.steamcmd.net/v1/info/{app}` | Version check endpoint, may point at a mirror |

Troubleshooting: start with `journalctl -u palworld-panel-auto-update.service -n 200`, then look for the `steamcmd:` lines in `/home/demo/palworld-panel/update.log` — that is where each attempt's raw output lands.

## Data Directories

Docker mode uses these persistent paths by default:

```text
data/palworld  # Palworld server files, configuration, and saves
data/steamcmd  # SteamCMD
data/panel     # Panel logs, audit data, save slots, and status files
```

Mod data is also stored in persistent directories:

```text
data/palworld/Pal/Content/Paks/~mods  # Deployed PAK/SIG files
data/panel/mod-library                # Mod library, deployment job, and trash records
```

Native mode uses these paths by default:

```text
/home/demo/palworld
/home/demo/steamcmd
/home/demo/palworld-panel
/etc/palworld-panel.env
```

## Common Commands

Docker:

```bash
docker compose ps
docker compose logs -f palworld
docker compose logs -f panel
docker compose restart palworld
docker compose down
```

Native systemd:

```bash
systemctl status palworld-panel.service
systemctl status palworld.service
journalctl -u palworld-panel.service -f
journalctl -u palworld.service -f
```

## Security

- The panel has no built-in login system. Keep it on a trusted network.
- Docker mode mounts `/var/run/docker.sock`. The panel restricts itself to the Palworld container configured in `.env`, but access to the Docker socket is inherently privileged.
- Native mode installs restricted sudoers rules for specific systemd, journalctl, and required chown operations.
- Never commit `.env`, `/etc/palworld-panel.env`, save data, or audit logs to a public repository.

See the [security guide](docs/SECURITY.md) for more information.

## Intended Users

- People who want a modern panel for a personal, family, or friends-only Palworld server.
- Administrators who prefer performing start, stop, restart, configuration, save, and update operations from a browser.
- Users who want quick Docker Compose deployment while retaining a native systemd option.
- Environments already protected by a private network, Tailscale, ZeroTier, or a trusted reverse proxy.

If you intend to expose the panel to the public internet, add authentication and access control at the reverse proxy first.

## Documentation

- [Docker deployment](docs/DOCKER.md)
- [Native Ubuntu/Debian deployment](docs/SYSTEMD.md)
- [Mod management](docs/MODS.md)
- [FAQ](docs/FAQ.md)
- [Security](docs/SECURITY.md)
- [Roadmap](ROADMAP.md)
- [v3.0.0 release notes](docs/releases/v3.0.0.md)
- [v2.0.1 release notes](docs/releases/v2.0.1.md)
- [v2.0.0 release notes](docs/releases/v2.0.0.md)
- [v0.1.0-beta release notes](docs/releases/v0.1.0-beta.md)

## Project Status

- The systemd deployment has been validated on a real server.
- Docker Compose is the recommended deployment method; the current release is v3.0.0. On first deployment or after an upgrade, monitor the `palworld` container logs until the server download and startup complete.
- The Linux server can deploy compatible PAK mods. The panel extracts PAKs from eligible Workshop packages that declare server PAK rules with no dependencies. Other compatible uploads can be kept in the library as archives. Check the mod author's supported game versions and client requirements before deploying. [Mod management guide](docs/MODS.md)
- The panel does not include authentication and is intended for personal use, private networks, Tailscale, ZeroTier, or trusted reverse proxies.
- Issues covering Docker deployment, systemd installation, save management, configuration, and UI behavior are welcome.

## License

MIT
