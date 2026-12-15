#!/usr/bin/env bash
set -Eeuo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
BASE_DIR=/opt
BIN_DIR=/usr/local/bin
SYSTEMD_DIR=/etc/systemd/system

die() {
  printf 'Error: %s\n' "$*" >&2
  exit 1
}

verify_package() {
  local file
  for file in ARCH VERSION checksums.txt 1panel-core 1panel-agent 1pctl 1panel-core.service 1panel-agent.service; do
    [[ -f "$SCRIPT_DIR/$file" ]] || die "Package is missing $file"
  done
  [[ -x "$SCRIPT_DIR/1panel-core" ]] || die "1panel-core is not executable"
  [[ -x "$SCRIPT_DIR/1panel-agent" ]] || die "1panel-agent is not executable"

  PACKAGE_ARCH="$(<"$SCRIPT_DIR/ARCH")"
  VERSION="$(<"$SCRIPT_DIR/VERSION")"
  [[ "$PACKAGE_ARCH" == amd64 || "$PACKAGE_ARCH" == arm64 ]] || die "Unsupported package architecture: $PACKAGE_ARCH"
  [[ "$VERSION" =~ ^[A-Za-z0-9._+-]+$ ]] || die "Invalid package version"

  (cd "$SCRIPT_DIR" && sha256sum --check --status checksums.txt) || die "Package checksum validation failed"
}

verify_package

if [[ "${1:-}" == --check-package && $# -eq 1 ]]; then
  printf 'Package verified: %s (%s)\n' "$VERSION" "$PACKAGE_ARCH"
  exit 0
fi

[[ $# -eq 0 ]] || die "Usage: $0 [--check-package]"
[[ "$(uname -s)" == Linux ]] || die "This installer supports Linux only"
[[ "$(id -u)" -eq 0 ]] || die "Run this installer as root"
command -v systemctl >/dev/null 2>&1 || die "systemd is required"

case "$(uname -m)" in
  x86_64|amd64) HOST_ARCH=amd64 ;;
  aarch64|arm64) HOST_ARCH=arm64 ;;
  *) die "Unsupported host architecture: $(uname -m)" ;;
esac
[[ "$HOST_ARCH" == "$PACKAGE_ARCH" ]] || die "Package architecture $PACKAGE_ARCH does not match host $HOST_ARCH"

for path in \
  "$BIN_DIR/1panel-core" \
  "$BIN_DIR/1panel-agent" \
  "$BIN_DIR/1pctl" \
  "$SYSTEMD_DIR/1panel-core.service" \
  "$SYSTEMD_DIR/1panel-agent.service"; do
  [[ ! -e "$path" ]] || die "Existing installation file found: $path"
done

if [[ -d "$BASE_DIR/1panel" ]] && find "$BASE_DIR/1panel" -mindepth 1 -maxdepth 1 -print -quit | grep -q .; then
  die "Existing data found in $BASE_DIR/1panel; refusing to overwrite it"
fi

password="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
entrance="$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
[[ ${#password} -eq 32 && ${#entrance} -eq 16 ]] || die "Failed to generate installation credentials"

install -d -m 0755 "$BASE_DIR/1panel/db" "$BASE_DIR/1panel/log" "$BASE_DIR/1panel/tmp"
install -m 0755 "$SCRIPT_DIR/1panel-core" "$BIN_DIR/1panel-core"
install -m 0755 "$SCRIPT_DIR/1panel-agent" "$BIN_DIR/1panel-agent"
install -m 0644 "$SCRIPT_DIR/1panel-core.service" "$SYSTEMD_DIR/1panel-core.service"
install -m 0644 "$SCRIPT_DIR/1panel-agent.service" "$SYSTEMD_DIR/1panel-agent.service"
sed \
  -e "s/@VERSION@/$VERSION/g" \
  -e "s/@PASSWORD@/$password/g" \
  -e "s/@ENTRANCE@/$entrance/g" \
  "$SCRIPT_DIR/1pctl" > "$BIN_DIR/1pctl"
chmod 0700 "$BIN_DIR/1pctl"

systemctl daemon-reload
systemctl enable 1panel-core.service 1panel-agent.service
systemctl start 1panel-core.service
systemctl start 1panel-agent.service

printf '\n1Panel installation completed.\n'
printf 'Version: %s\n' "$VERSION"
printf 'Panel URL: http://<server-ip>:9999/%s\n' "$entrance"
printf 'Username: admin\n'
printf 'Password: %s\n' "$password"
printf 'Manage services with: 1pctl {start|stop|restart|status|logs|version}\n'
printf 'Open TCP port 9999 in your firewall if remote access is required.\n'
