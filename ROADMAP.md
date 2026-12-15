# Roadmap

## Shipped in 4.0.0

- The Go panel serves the embedded web UI and handles game operations. A Rust worker processes save and mod uploads.
- Linux x86-64 users can choose a prebuilt systemd installer or build both Docker Compose services from the release source.
- The dashboard has desktop and mobile layouts, resource history, system appearance and reduced transparency. Animations follow the operating system’s reduced motion preference.
- The settings editor supports Chinese labels and INI key search, crossplay selection and deployment-managed fields. See the [settings reference](docs/CONFIGURATION.md).
- The panel tracks interrupted updates, checks Steam manifests and restores the original service state after successful updates and save switches.

See the [4.0.0 release notes](docs/releases/v4.0.0.md) and the [migration and rollback guide](docs/GO_RUST.md).

## Planned

- Optional scheduled backups and a restore view with sizes and timestamps.
- Optional panel login for installations behind a reverse proxy.
- More Docker host checks and clearer first-run diagnostics.

## Ideas under consideration

- Multi-server management and audit log export.
- More configuration presets and optional update notifications.
- Additional coverage of Docker upgrades, interrupted downloads and recovery.

## Outside the current scope

- Kubernetes deployment and public SaaS hosting.
- Multi-user roles and native Windows service management.
