#!/usr/bin/env bash
set -Eeuo pipefail

if (( EUID != 0 )); then
  echo "Run as root: sudo bash install.sh" >&2
  exit 1
fi
if ! command -v apt-get >/dev/null; then
  echo "This installer requires Debian or Ubuntu with apt-get." >&2
  exit 1
fi

export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y ca-certificates curl tar sudo lib32gcc-s1 lib32stdc++6

source_dir="$(cd "$(dirname "${BASH_SOURCE[0]:-./install.sh}")" && pwd)"
build_dir="$(mktemp -d)"
trap 'rm -rf -- "$build_dir"' EXIT
if [[ ! -f "$source_dir/go.mod" && ! -x "$source_dir/bin/panel" && -n "${PANEL_REPO_URL:-}" ]]; then
  apt-get install -y git
  git clone --depth 1 -- "$PANEL_REPO_URL" "$build_dir/source"
  source_dir="$build_dir/source"
fi

cd "$source_dir"
if [[ -f go.mod && -f native/Cargo.toml ]]; then
  if command -v go >/dev/null && command -v cargo >/dev/null && command -v make >/dev/null; then
    make build
  elif command -v docker >/dev/null && docker info >/dev/null 2>&1; then
    docker build --target binaries --output "type=local,dest=$build_dir/bin" -f Dockerfile.panel .
    source_dir="$build_dir"
  fi
fi
if [[ ! -x "$source_dir/bin/panel" || ! -x "$source_dir/bin/panel-files" ]]; then
  echo "Use the native bundle, run make build first, or install Docker with BuildKit." >&2
  exit 1
fi

export PANEL_ROOT_EXEC_DIR="${PANEL_ROOT_EXEC_DIR:-${ROOT_EXEC_DIR:-/usr/local/lib/palworld-panel}}"
install -d -o root -g root -m 755 "$PANEL_ROOT_EXEC_DIR"
for program in panel-files panel; do
  install -o root -g root -m 755 "$source_dir/bin/$program" "$PANEL_ROOT_EXEC_DIR/.$program.new"
  mv -fT "$PANEL_ROOT_EXEC_DIR/.$program.new" "$PANEL_ROOT_EXEC_DIR/$program"
done

"$PANEL_ROOT_EXEC_DIR/panel" install --install-panel
if [[ "${INSTALL_PALWORLD:-true}" == true ]]; then
  "$PANEL_ROOT_EXEC_DIR/panel" install --install-palworld
fi
echo "Palworld panel installed. Settings: ${PANEL_ENV_FILE:-/etc/palworld-panel.env}"
