#!/usr/bin/env bash
set -euo pipefail

REPO="${MEOWL_REPO:-CodingGeek984/Mewl-proxy}"
VERSION="${MEOWL_VERSION:-latest}"
INSTALL_DIR="${MEOWL_INSTALL_DIR:-}"
BIN_NAME="meowl"

info() { printf '[meowl] %s\n' "$*"; }
warn() { printf '[meowl] warning: %s\n' "$*" >&2; }
err()  { printf '[meowl] error: %s\n' "$*" >&2; exit 1; }

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || err "required command not found: $1"
}

detect_os() {
  case "$(uname -s)" in
    Linux*)  echo "linux" ;;
    Darwin*) echo "darwin" ;;
    MINGW*|MSYS*|CYGWIN*) echo "windows" ;;
    *) err "unsupported OS: $(uname -s). For Windows use install.ps1" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *) err "unsupported architecture: $(uname -m)" ;;
  esac
}

http_get() {
  local url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO- "$url"
  else
    err "curl or wget is required"
  fi
}

download() {
  local url="$1" out="$2"
  info "downloading: $url"
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 15 -o "$out" "$url"
  else
    wget -O "$out" "$url"
  fi
}

latest_tag() {
  local api="https://api.github.com/repos/${REPO}/releases/latest"
  local json
  json="$(http_get "$api")" || return 1
  # Extract tag_name without requiring jq
  printf '%s\n' "$json" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/'
}

pick_asset() {
  local os="$1" arch="$2"
  # Preferred asset names (produced by release workflow)
  case "$os" in
    linux)
      echo "meowl-linux-${arch}.tar.gz"
      ;;
    darwin)
      echo "meowl-darwin-${arch}.zip"
      ;;
    windows)
      echo "meowl-windows-${arch}.zip"
      ;;
  esac
}

default_install_dir() {
  local os="$1"
  if [ -n "$INSTALL_DIR" ]; then
    echo "$INSTALL_DIR"
    return
  fi
  if [ "$os" = "darwin" ]; then
    # App bundle goes to /Applications if writable, else ~/Applications
    if [ -w "/Applications" ]; then
      echo "/Applications"
    else
      echo "$HOME/Applications"
    fi
  else
    if [ "$(id -u)" -eq 0 ]; then
      echo "/usr/local/bin"
    elif [ -w "/usr/local/bin" ]; then
      echo "/usr/local/bin"
    else
      echo "$HOME/.local/bin"
    fi
  fi
}

ensure_path_hint() {
  local dir="$1"
  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      warn "$dir is not in PATH."
      warn "Add it with: export PATH=\"$dir:\$PATH\""
      ;;
  esac
}

TMP_DIR=""
cleanup() {
  if [ -n "${TMP_DIR:-}" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}
trap cleanup EXIT

detect_linux_webkit() {
  local ldcache=""
  if command -v ldconfig >/dev/null 2>&1; then
    ldcache="$(ldconfig -p 2>/dev/null || true)"
  elif [ -x /sbin/ldconfig ]; then
    ldcache="$(/sbin/ldconfig -p 2>/dev/null || true)"
  fi
  case "$ldcache" in
    *libwebkit2gtk-4.1*) echo "webkit41"; return ;;
    *libwebkit2gtk-4.0*) echo "webkit40"; return ;;
  esac
  if command -v pkg-config >/dev/null 2>&1; then
    if pkg-config --exists webkit2gtk-4.1 2>/dev/null; then
      echo "webkit41"
      return
    fi
    if pkg-config --exists webkit2gtk-4.0 2>/dev/null; then
      echo "webkit40"
      return
    fi
  fi
  echo ""
}

install_linux() {
  local tag="$1" arch="$2" tmp="$3"
  local webkit
  webkit="$(detect_linux_webkit)"

  local asset="meowl-linux-${arch}.tar.gz"
  if [ "$webkit" = "webkit41" ]; then
    asset="meowl-linux-${arch}-webkit41.tar.gz"
  elif [ "$webkit" = "webkit40" ]; then
    asset="meowl-linux-${arch}-webkit40.tar.gz"
  fi

  local url="https://github.com/${REPO}/releases/download/${tag}/${asset}"
  local archive="$tmp/$asset"

  if ! download "$url" "$archive" 2>/dev/null; then
    if [ "$asset" != "meowl-linux-${arch}.tar.gz" ]; then
      warn "asset $asset not found, falling back to meowl-linux-${arch}.tar.gz"
      asset="meowl-linux-${arch}.tar.gz"
      url="https://github.com/${REPO}/releases/download/${tag}/${asset}"
      archive="$tmp/$asset"
      download "$url" "$archive"
    else
      err "failed to download $url"
    fi
  fi

  mkdir -p "$tmp/extract"
  tar -xzf "$archive" -C "$tmp/extract"

  # Find the binary inside archive
  local bin
  bin="$(find "$tmp/extract" -type f \( -name 'meowl' -o -name 'meowl-linux-*' \) | head -n1)"
  [ -n "$bin" ] || err "meowl binary not found in archive"

  local dir
  dir="$(default_install_dir linux)"
  mkdir -p "$dir"

  local target="$dir/$BIN_NAME"
  if [ -w "$dir" ]; then
    install -m 0755 "$bin" "$target"
  else
    info "elevated permissions required to install to $dir"
    sudo install -m 0755 "$bin" "$target"
  fi

  # Also install desktop entry and icon if present
  local desktop
  desktop="$(find "$tmp/extract" -type f -name '*.desktop' | head -n1 || true)"
  if [ -n "$desktop" ]; then
    local apps_dir="$HOME/.local/share/applications"
    mkdir -p "$apps_dir"
    cp "$desktop" "$apps_dir/meowl.desktop" || true
  fi

  echo
  info "installed: $target"
  ensure_path_hint "$dir"
  check_linux_runtime_deps
  info "run: meowl"
}

check_linux_runtime_deps() {
  # Wails/webview apps on Linux need webkit2gtk and gtk3 at runtime.
  local missing=()
  local ldcache=""
  if command -v ldconfig >/dev/null 2>&1; then
    ldcache="$(ldconfig -p 2>/dev/null || true)"
  elif [ -x /sbin/ldconfig ]; then
    ldcache="$(/sbin/ldconfig -p 2>/dev/null || true)"
  fi
  if [ -n "$ldcache" ]; then
    case "$ldcache" in
      *libwebkit2gtk-4.0*|*libwebkit2gtk-4.1*) ;;
      *) missing+=("webkit2gtk") ;;
    esac
    case "$ldcache" in
      *libgtk-3*) ;;
      *) missing+=("gtk3") ;;
    esac
  fi
  if [ "${#missing[@]}" -gt 0 ]; then
    warn "runtime dependencies may be missing: ${missing[*]}"
    warn "On Ubuntu 24.04 / Mint 22+: sudo apt install libgtk-3-0t64 libwebkit2gtk-4.1-0"
    warn "On Ubuntu 22.04 / Debian:   sudo apt install libgtk-3-0 libwebkit2gtk-4.0-37"
    warn "On Fedora:                  sudo dnf install gtk3 webkit2gtk4.1"
    warn "On Arch:                    sudo pacman -S gtk3 webkit2gtk-4.1"
  fi
}

install_darwin() {
  local tag="$1" arch="$2" tmp="$3"
  local asset="meowl-darwin-${arch}.zip"
  local url="https://github.com/${REPO}/releases/download/${tag}/${asset}"
  local archive="$tmp/$asset"

  download "$url" "$archive"
  mkdir -p "$tmp/extract"
  unzip -q "$archive" -d "$tmp/extract"

  local app
  app="$(find "$tmp/extract" -maxdepth 3 -type d -name '*.app' | head -n1 || true)"
  local dir
  dir="$(default_install_dir darwin)"
  mkdir -p "$dir"

  if [ -n "$app" ]; then
    local target="$dir/Meowl.app"
    rm -rf "$target"
    cp -R "$app" "$target"
    # Remove quarantine attribute if present
    xattr -dr com.apple.quarantine "$target" 2>/dev/null || true
    echo
    info "installed: $target"
    info "run: open \"$target\""
    # Also symlink binary if it exists inside bundle
    local inner="$target/Contents/MacOS/meowl"
    if [ -f "$inner" ]; then
      local bin_dir="$HOME/.local/bin"
      mkdir -p "$bin_dir"
      ln -sf "$inner" "$bin_dir/meowl" || true
      ensure_path_hint "$bin_dir"
    fi
  else
    # Fallback: raw binary
    local bin
    bin="$(find "$tmp/extract" -type f \( -name 'meowl' -o -name 'meowl-*' \) | head -n1)"
    [ -n "$bin" ] || err "Meowl.app or binary not found in archive"
    local bin_dir="$HOME/.local/bin"
    mkdir -p "$bin_dir"
    install -m 0755 "$bin" "$bin_dir/meowl"
    echo
    info "installed: $bin_dir/meowl"
    ensure_path_hint "$bin_dir"
    info "run: meowl"
  fi
}

main() {
  need_cmd uname
  need_cmd tar
  need_cmd grep
  need_cmd sed
  need_cmd find

  local os arch
  os="$(detect_os)"
  arch="$(detect_arch)"

  if [ "$os" = "windows" ]; then
    err "detected Windows shell. Use PowerShell installer: irm https://raw.githubusercontent.com/${REPO}/main/install.ps1 | iex"
  fi

  if [ "$os" = "darwin" ]; then
    need_cmd unzip
  fi

  info "OS: $os  ARCH: $arch"

  local tag="$VERSION"
  if [ "$tag" = "latest" ]; then
    info "resolving latest release..."
    tag="$(latest_tag)" || true
  fi
  [ -n "$tag" ] || err "could not determine latest release. Check https://github.com/${REPO}/releases"

  info "version: $tag"

  TMP_DIR="$(mktemp -d)"

  case "$os" in
    linux)  install_linux "$tag" "$arch" "$TMP_DIR" ;;
    darwin) install_darwin "$tag" "$arch" "$TMP_DIR" ;;
    *) err "unsupported OS: $os" ;;
  esac
}

main "$@"
