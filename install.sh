#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Author: iamteedoh
# Description: Guided installer for musicGUI (Linux desktop) and musicTUI (terminal).
set -euo pipefail

REPO="iamteedoh/musicTUI"
PREFIX="${PREFIX:-$HOME/.local}"
BIN_DIR="${PREFIX}/bin"
DATA_DIR="${XDG_DATA_HOME:-$HOME/.local/share}"
APP_DIR="${DATA_DIR}/applications"
ICON_DIR="${DATA_DIR}/icons/hicolor/scalable/apps"
YTMUSIC_ENV="${PREFIX}/lib/musicGUI/ytmusic"

TARGET=""       # gui | tui | all
MODE=""         # source | prebuilt | bundle
VERSION="latest"
ASSUME_YES=0
WITH_EXTRAS=0
UNINSTALL=0

SCRIPT_DIR=""
if [[ -n "${BASH_SOURCE[0]:-}" ]] && [[ -f "${BASH_SOURCE[0]}" ]]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi

if [[ -t 1 ]]; then
  C_BOLD=$'\033[1m'
  C_GREEN=$'\033[32m'
  C_YELLOW=$'\033[33m'
  C_RED=$'\033[31m'
  C_CYAN=$'\033[36m'
  C_RESET=$'\033[0m'
else
  C_BOLD=""
  C_GREEN=""
  C_YELLOW=""
  C_RED=""
  C_CYAN=""
  C_RESET=""
fi

info()  { printf '%s==>%s %s\n' "$C_CYAN" "$C_RESET" "$*"; }
ok()    { printf '%s[ok]%s %s\n' "$C_GREEN" "$C_RESET" "$*"; }
warn()  { printf '%s[warn]%s %s\n' "$C_YELLOW" "$C_RESET" "$*" >&2; }
err()   { printf '%s[error]%s %s\n' "$C_RED" "$C_RESET" "$*" >&2; }
die()   { err "$*"; exit 1; }

usage() {
  cat <<'EOF'
Usage: ./install.sh [options]

Install musicGUI (Linux desktop) and/or musicTUI (terminal).
Works from a cloned repository, an extracted release archive, or via curl | bash.

Options:
  --gui            Install musicGUI (Linux desktop app, launcher entry, and icon)
  --tui            Install musicTUI (terminal player)
  --all            Install both musicGUI and musicTUI (Linux)
  --from-source    Build from source (default inside a cloned repository)
  --prebuilt       Download prebuilt release binaries (default outside a repo)
  --version TAG    Release tag for --prebuilt (default: latest)
  --with-extras    Also install optional streaming helpers (ytmusicapi, etc.)
  --prefix DIR     Install prefix (default: ~/.local)
  -y, --yes        Non-interactive mode (accept defaults and dependency installs)
  --uninstall      Remove installed musicGUI/musicTUI binaries and desktop files
  -h, --help       Show this help message

Examples:
  ./install.sh                  # guided install from this checkout
  ./install.sh --gui            # install musicGUI (Linux desktop)
  ./install.sh --all --yes      # install both without prompts
  ./install.sh --prebuilt --gui # download prebuilt Linux musicGUI release
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --gui)         TARGET="gui" ;;
    --tui)         TARGET="tui" ;;
    --all)         TARGET="all" ;;
    --from-source) MODE="source" ;;
    --prebuilt)    MODE="prebuilt" ;;
    --version)
      [[ $# -ge 2 ]] || die "--version requires a tag (for example, v0.5.0)"
      VERSION="$2"
      shift
      ;;
    --with-extras) WITH_EXTRAS=1 ;;
    --prefix)
      [[ $# -ge 2 ]] || die "--prefix requires a directory path"
      PREFIX="$2"
      BIN_DIR="${PREFIX}/bin"
      YTMUSIC_ENV="${PREFIX}/lib/musicGUI/ytmusic"
      shift
      ;;
    -y|--yes)      ASSUME_YES=1 ;;
    --uninstall)   UNINSTALL=1 ;;
    -h|--help)     usage; exit 0 ;;
    *)             die "Unknown option: $1 (run with --help for usage)" ;;
  esac
  shift
done

is_interactive() {
  [[ "$ASSUME_YES" -eq 0 ]] && [[ -t 0 ]]
}

confirm() {
  local prompt="$1"
  local default="${2:-y}"
  if [[ "$ASSUME_YES" -eq 1 ]]; then
    return 0
  fi
  if ! [[ -t 0 ]]; then
    [[ "$default" == "y" ]]
    return $?
  fi
  local suffix="[Y/n]"
  [[ "$default" == "n" ]] && suffix="[y/N]"
  local reply=""
  printf '%s %s ' "$prompt" "$suffix"
  read -r reply || true
  reply="${reply:-$default}"
  case "$reply" in
    y|Y|yes|YES) return 0 ;;
    *) return 1 ;;
  esac
}

detect_os() {
  case "$(uname -s)" in
    Linux)  echo "linux" ;;
    Darwin) echo "darwin" ;;
    *)      die "Unsupported OS: $(uname -s). On Windows, download the release zip or run: go run ./tools/build" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)   echo "amd64" ;;
    aarch64|arm64)  echo "arm64" ;;
    *)              die "Unsupported CPU architecture: $(uname -m)" ;;
  esac
}

detect_distro_family() {
  if [[ ! -r /etc/os-release ]]; then
    echo "unknown"
    return
  fi
  local id="" id_like=""
  # shellcheck disable=SC1091
  id="$(awk -F= '$1=="ID"{gsub(/"/,"",$2); print tolower($2)}' /etc/os-release)"
  id_like="$(awk -F= '$1=="ID_LIKE"{gsub(/"/,"",$2); print tolower($2)}' /etc/os-release)"
  local combined=" ${id} ${id_like} "
  case "$combined" in
    *" arch "*|*" omarchy "*|*" manjaro "*|*" endeavouros "*|*" cachyos "*)
      echo "arch"
      ;;
    *" debian "*|*" ubuntu "*|*" pop "*|*" linuxmint "*)
      echo "debian"
      ;;
    *" fedora "*|*" rhel "*|*" centos "*|*" rocky "*|*" alma "*)
      echo "fedora"
      ;;
    *)
      echo "unknown"
      ;;
  esac
}

is_repo_checkout() {
  local dir="$1"
  [[ -n "$dir" ]] && [[ -f "$dir/go.mod" ]] && [[ -f "$dir/desktop.go" ]] && [[ -f "$dir/tools/build/main.go" ]]
}

is_release_bundle() {
  local dir="$1"
  [[ -n "$dir" ]] && [[ -x "$dir/musicGUI" ]] && [[ -f "$dir/musicGUI.desktop" ]] && [[ -f "$dir/musicGUI.svg" ]]
}

refresh_desktop_caches() {
  if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true
  fi
  if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -f -t "${DATA_DIR}/icons/hicolor" >/dev/null 2>&1 || true
  fi
}

do_uninstall() {
  info "Removing installed musicGUI and musicTUI files"
  local removed=0
  for path in \
    "${BIN_DIR}/musicGUI" \
    "${BIN_DIR}/musicTUI" \
    "${APP_DIR}/musicGUI.desktop" \
    "${ICON_DIR}/musicGUI.svg" \
    "${APP_DIR}/musicTUI.desktop" \
    "${ICON_DIR}/musicTUI.svg"; do
    if [[ -e "$path" || -L "$path" ]]; then
      rm -f "$path"
      ok "Removed $path"
      removed=1
    fi
  done
  if [[ "$removed" -eq 0 ]]; then
    warn "No installed files found in ${BIN_DIR} or ${DATA_DIR}"
  else
    refresh_desktop_caches
    ok "Uninstall complete (your user config and library data were kept)"
  fi
  exit 0
}

if [[ "$UNINSTALL" -eq 1 ]]; then
  do_uninstall
fi

OS="$(detect_os)"
ARCH="$(detect_arch)"
DISTRO="unknown"
if [[ "$OS" == "linux" ]]; then
  DISTRO="$(detect_distro_family)"
fi

if [[ -z "$MODE" ]]; then
  if is_repo_checkout "$SCRIPT_DIR"; then
    MODE="source"
  elif is_release_bundle "$SCRIPT_DIR"; then
    MODE="bundle"
  else
    MODE="prebuilt"
  fi
fi

if [[ "$OS" == "darwin" ]]; then
  if [[ "$TARGET" == "gui" ]]; then
    die "musicGUI is currently Linux only. Run with --tui to install musicTUI on macOS."
  fi
  if [[ "$TARGET" == "all" ]]; then
    warn "musicGUI is Linux only; installing musicTUI on macOS."
  fi
  TARGET="tui"
fi

if [[ -z "$TARGET" ]]; then
  if [[ "$MODE" == "bundle" ]]; then
    TARGET="gui"
  elif is_interactive; then
    printf '\n%sWhat would you like to install?%s\n' "$C_BOLD" "$C_RESET"
    printf '  1) musicGUI + musicTUI (Recommended: desktop app and terminal player)\n'
    printf '  2) musicGUI only (Linux desktop app)\n'
    printf '  3) musicTUI only (terminal player)\n'
    choice=""
    printf 'Choose [1-3] (default: 1): '
    read -r choice || true
    case "${choice:-1}" in
      1) TARGET="all" ;;
      2) TARGET="gui" ;;
      3) TARGET="tui" ;;
      *) die "Invalid selection: $choice" ;;
    esac
  else
    TARGET="all"
  fi
fi

want_gui() { [[ "$TARGET" == "gui" || "$TARGET" == "all" ]]; }
want_tui() { [[ "$TARGET" == "tui" || "$TARGET" == "all" ]]; }

version_ge() {
  # Returns 0 if $1 >= $2 using version sort.
  local have="$1" need="$2"
  [[ "$(printf '%s\n%s\n' "$need" "$have" | sort -V | head -n1)" == "$need" ]]
}

read_min_go_version() {
  local gomod="$1"
  if [[ -f "$gomod" ]]; then
    awk '/^go[[:space:]]+[0-9]+\.[0-9]+/ { print $2; exit }' "$gomod"
  else
    echo "1.26.2"
  fi
}

run_sudo() {
  if [[ "$(id -u)" -eq 0 ]]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    sudo "$@"
  else
    die "Need root privileges to run: $*"
  fi
}

install_linux_packages() {
  local kind="$1" # build-gui | build-tui | runtime-gui
  local cmd=()
  case "$DISTRO" in
    arch)
      case "$kind" in
        build-gui)   cmd=(pacman -S --needed base-devel pkgconf alsa-lib gtk3 webkit2gtk-4.1) ;;
        build-tui)   cmd=(pacman -S --needed base-devel pkgconf alsa-lib) ;;
        runtime-gui) cmd=(pacman -S --needed gtk3 webkit2gtk-4.1 alsa-lib) ;;
      esac
      ;;
    debian)
      case "$kind" in
        build-gui)   cmd=(apt-get install -y build-essential pkg-config libasound2-dev libgtk-3-dev libwebkit2gtk-4.1-dev) ;;
        build-tui)   cmd=(apt-get install -y build-essential pkg-config libasound2-dev) ;;
        runtime-gui)
          if apt-cache show libgtk-3-0t64 >/dev/null 2>&1; then
            cmd=(apt-get install -y libwebkit2gtk-4.1-0 libgtk-3-0t64 libasound2t64)
          else
            cmd=(apt-get install -y libwebkit2gtk-4.1-0 libgtk-3-0 libasound2)
          fi
          ;;
      esac
      ;;
    fedora)
      case "$kind" in
        build-gui)   cmd=(dnf install -y gcc gcc-c++ make pkgconf-pkg-config alsa-lib-devel gtk3-devel webkit2gtk4.1-devel) ;;
        build-tui)   cmd=(dnf install -y gcc gcc-c++ make pkgconf-pkg-config alsa-lib-devel) ;;
        runtime-gui) cmd=(dnf install -y gtk3 webkit2gtk4.1 alsa-lib) ;;
      esac
      ;;
    *)
      err "Could not detect a supported package manager (pacman, apt-get, or dnf)."
      err "Install these native packages manually, then re-run ./install.sh:"
      if [[ "$kind" == "build-gui" ]]; then
        err "  C compiler, pkg-config, ALSA dev, GTK 3 dev, WebKitGTK 4.1 dev"
      elif [[ "$kind" == "build-tui" ]]; then
        err "  C compiler, pkg-config, ALSA dev"
      else
        err "  GTK 3, WebKitGTK 4.1, ALSA runtime libraries"
      fi
      return 1
      ;;
  esac

  info "Missing system packages can be installed with: sudo ${cmd[*]}"
  if confirm "Install missing system packages now?" "y"; then
    if [[ "$DISTRO" == "debian" ]]; then
      run_sudo apt-get update
    fi
    run_sudo "${cmd[@]}"
    return 0
  fi
  return 1
}

check_linux_build_deps() {
  [[ "$OS" == "linux" ]] || return 0
  local missing=()

  if ! command -v cc >/dev/null 2>&1 && ! command -v gcc >/dev/null 2>&1 && ! command -v clang >/dev/null 2>&1; then
    missing+=("C compiler")
  fi
  if ! command -v pkg-config >/dev/null 2>&1; then
    missing+=("pkg-config")
  else
    local pkgs=(alsa)
    if want_gui; then
      pkgs+=(gtk+-3.0 webkit2gtk-4.1)
    fi
    for p in "${pkgs[@]}"; do
      if ! pkg-config --exists "$p" 2>/dev/null; then
        missing+=("$p")
      fi
    done
  fi

  if [[ "${#missing[@]}" -eq 0 ]]; then
    ok "Linux build libraries are ready"
    return 0
  fi

  info "Installing missing Linux packages (${missing[*]})"
  local kind="build-tui"
  want_gui && kind="build-gui"
  install_linux_packages "$kind" || die "Install the missing packages above and re-run ./install.sh"
}

check_linux_gui_runtime_deps() {
  [[ "$OS" == "linux" ]] && want_gui || return 0
  local missing=()
  if command -v ldconfig >/dev/null 2>&1; then
    local cache=""
    cache="$(ldconfig -p 2>/dev/null || true)"
    grep -q 'libwebkit2gtk-4\.1\.so\.0' <<<"$cache" || missing+=("webkit2gtk-4.1")
    grep -q 'libgtk-3\.so\.0' <<<"$cache" || missing+=("gtk3")
    grep -q 'libasound\.so\.2' <<<"$cache" || missing+=("alsa-lib")
  fi
  if [[ "${#missing[@]}" -eq 0 ]]; then
    ok "Linux desktop runtime libraries are ready"
    return 0
  fi
  info "Installing required Linux runtime libraries (${missing[*]})"
  install_linux_packages "runtime-gui" || warn "musicGUI may fail to start until these runtime libraries are installed: ${missing[*]}"
}

mise_installed_versions() {
  local tool="$1"
  command -v mise >/dev/null 2>&1 || return 0
  # Parse `mise ls <tool>` output; installed versions appear as the second column.
  mise ls --installed "$tool" 2>/dev/null \
    | awk -v t="$tool" '$1==t && $2!="" && $2!="(missing)" { print $2 }' \
    | sort -V
}

activate_mise_tool() {
  local tool="$1"
  local ver="$2"
  local bin_name="$3"
  local bin_dir=""
  bin_dir="$(mise x "${tool}@${ver}" -- sh -c 'p="$(command -v "$1" 2>/dev/null || true)"; [ -n "$p" ] && dirname "$p"' _ "$bin_name" 2>/dev/null || true)"
  if [[ -n "$bin_dir" && -d "$bin_dir" ]]; then
    export PATH="${bin_dir}:${PATH}"
    return 0
  fi
  local dir=""
  dir="$(mise where "${tool}@${ver}" 2>/dev/null || true)"
  if [[ -n "$dir" && -d "${dir}/bin" ]]; then
    export PATH="${dir}/bin:${PATH}"
    return 0
  fi
  return 1
}

ensure_go() {
  local repo_dir="$1"
  local min_ver=""
  min_ver="$(read_min_go_version "${repo_dir}/go.mod")"

  local cur_ver=""
  if cur_ver="$(go version 2>/dev/null | awk '{sub(/^go/,"",$3); print $3}')"; then
    if [[ -n "$cur_ver" ]] && version_ge "$cur_ver" "$min_ver"; then
      ok "Go ${cur_ver} is ready"
      return 0
    fi
  fi

  if command -v mise >/dev/null 2>&1; then
    local best=""
    while IFS= read -r v; do
      [[ -n "$v" ]] || continue
      if version_ge "$v" "$min_ver"; then
        best="$v"
      fi
    done < <(mise_installed_versions go)

    if [[ -n "$best" ]] && activate_mise_tool go "$best" go; then
      ok "Using Go ${best}"
      return 0
    fi

    info "Installing Go build toolchain (one-time setup for source builds)"
    mise install go@latest
    local installed=""
    installed="$(mise_installed_versions go | tail -n1 || true)"
    if [[ -n "$installed" ]]; then
      activate_mise_tool go "$installed" go || true
    fi
    cur_ver="$(go version 2>/dev/null | awk '{sub(/^go/,"",$3); print $3}' || true)"
    if [[ -n "$cur_ver" ]] && version_ge "$cur_ver" "$min_ver"; then
      ok "Go ${cur_ver} is ready"
      return 0
    fi
  elif [[ "$DISTRO" == "arch" ]]; then
    if confirm "Install Go via pacman (sudo pacman -S --needed go)?" "y"; then
      run_sudo pacman -S --needed go
      cur_ver="$(go version 2>/dev/null | awk '{sub(/^go/,"",$3); print $3}' || true)"
      if [[ -n "$cur_ver" ]] && version_ge "$cur_ver" "$min_ver"; then
        ok "Go ${cur_ver} is ready"
        return 0
      fi
    fi
  fi

  die "Go ${min_ver} or newer is required to build from source. Install Go from https://go.dev/dl/ and re-run ./install.sh"
}

ensure_rust() {
  # Many users install rustup without restarting their shell to update PATH.
  if [[ -d "${HOME}/.cargo/bin" ]] && [[ ":${PATH}:" != *":${HOME}/.cargo/bin:"* ]]; then
    export PATH="${HOME}/.cargo/bin:${PATH}"
  fi

  if cargo --version >/dev/null 2>&1 && rustc --version >/dev/null 2>&1; then
    ok "$(rustc --version) is ready"
    return 0
  fi

  if command -v mise >/dev/null 2>&1; then
    local best=""
    best="$(mise_installed_versions rust | tail -n1 || true)"
    if [[ -n "$best" ]] && activate_mise_tool rust "$best" cargo; then
      ok "Using Rust ${best}"
      return 0
    fi

    info "Installing Rust build toolchain (one-time setup for source builds)"
    mise install rust@latest
    best="$(mise_installed_versions rust | tail -n1 || true)"
    if [[ -n "$best" ]]; then
      activate_mise_tool rust "$best" cargo || true
    fi
    if cargo --version >/dev/null 2>&1; then
      ok "$(rustc --version) is ready"
      return 0
    fi
  elif [[ "$DISTRO" == "arch" ]]; then
    if confirm "Install Rust via pacman (sudo pacman -S --needed rust)?" "y"; then
      run_sudo pacman -S --needed rust
      if cargo --version >/dev/null 2>&1; then
        ok "$(rustc --version) is ready"
        return 0
      fi
    fi
  elif command -v curl >/dev/null 2>&1; then
    info "Installing Rust build toolchain (one-time setup for source builds)"
    curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --no-modify-path
    export PATH="${HOME}/.cargo/bin:${PATH}"
    if cargo --version >/dev/null 2>&1; then
      ok "$(rustc --version) is ready"
      return 0
    fi
  fi

  die "Rust and Cargo are required to build the embedded audio engine. Install from https://rustup.rs and re-run ./install.sh"
}

install_gui_files() {
  local bin_src="$1"
  local desktop_src="$2"
  local icon_src="$3"

  mkdir -p "$BIN_DIR" "$APP_DIR" "$ICON_DIR"
  install -m755 "$bin_src" "${BIN_DIR}/musicGUI"
  install -m644 "$desktop_src" "${APP_DIR}/musicGUI.desktop"
  install -m644 "$icon_src" "${ICON_DIR}/musicGUI.svg"
  refresh_desktop_caches
  ok "Installed musicGUI to ${BIN_DIR}/musicGUI"
  ok "Installed launcher entry to ${APP_DIR}/musicGUI.desktop"
  ok "Installed app icon to ${ICON_DIR}/musicGUI.svg"
}

install_tui_files() {
  local bin_src="$1"
  local desktop_src="${2:-}"
  local icon_src="${3:-}"
  mkdir -p "$BIN_DIR"
  install -m755 "$bin_src" "${BIN_DIR}/musicTUI"
  ok "Installed musicTUI to ${BIN_DIR}/musicTUI"

  if [[ "$OS" == "linux" ]]; then
    mkdir -p "$APP_DIR" "$ICON_DIR"
    if [[ -n "$desktop_src" && -f "$desktop_src" ]]; then
      install -m644 "$desktop_src" "${APP_DIR}/musicTUI.desktop"
    else
      cat > "${APP_DIR}/musicTUI.desktop" <<'EOF'
[Desktop Entry]
Name=musicTUI
GenericName=Terminal Music Player
Comment=Play Plex, Spotify, Radio, Podcasts, YouTube Music, and SoundCloud in the terminal
Exec=musicTUI
Icon=musicTUI
Terminal=true
Type=Application
Categories=AudioVideo;Audio;Music;Player;ConsoleOnly;
Keywords=music;audio;player;terminal;tui;spotify;plex;radio;podcast;youtube;soundcloud;equalizer;visualizer;
StartupNotify=false
EOF
      chmod 644 "${APP_DIR}/musicTUI.desktop"
    fi
    if [[ -n "$icon_src" && -f "$icon_src" ]]; then
      install -m644 "$icon_src" "${ICON_DIR}/musicTUI.svg"
    fi
    refresh_desktop_caches
    ok "Installed launcher entry to ${APP_DIR}/musicTUI.desktop"
  fi
}

install_from_source() {
  local repo_dir="$1"
  info "Installing from source in ${repo_dir}"

  check_linux_build_deps
  ensure_go "$repo_dir"
  ensure_rust

  (
    cd "$repo_dir"
    if want_gui; then
      info "Building musicGUI (Rust audio bridge + Go desktop app)"
      go run ./tools/build gui
      install_gui_files "dist/musicGUI" "desktop/musicGUI.desktop" "desktop/musicGUI.svg"
    fi
    if want_tui; then
      info "Building musicTUI (Rust audio bridge + Go terminal app)"
      go run ./tools/build
      install_tui_files "dist/musicTUI" "desktop/musicTUI.desktop" "desktop/musicTUI.svg"
    fi
  )
}

resolve_release_tag() {
  if [[ "$VERSION" != "latest" ]]; then
    echo "$VERSION"
    return 0
  fi
  command -v curl >/dev/null 2>&1 || die "curl is required for --prebuilt installs"
  local api_url="https://api.github.com/repos/${REPO}/releases/latest"
  local tag=""
  tag="$(curl -fsSL "$api_url" | awk -F'"' '/"tag_name":/ { print $4; exit }')"
  [[ -n "$tag" ]] || die "Could not determine the latest release tag from ${api_url}"
  echo "$tag"
}

download_file() {
  local url="$1"
  local dest="$2"
  curl -fsSL -o "$dest" "$url"
}

install_prebuilt() {
  command -v curl >/dev/null 2>&1 || die "curl is required for --prebuilt installs"
  command -v tar >/dev/null 2>&1 || die "tar is required for --prebuilt installs"

  local tag=""
  tag="$(resolve_release_tag)"
  local suffix="${OS}-${ARCH}"
  local tmpdir=""
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' EXIT

  if want_gui; then
    check_linux_gui_runtime_deps
    local gui_tar="musicGUI-${tag}-${suffix}.tar.gz"
    local gui_url="https://github.com/${REPO}/releases/download/${tag}/${gui_tar}"
    info "Downloading ${gui_tar}"
    if download_file "$gui_url" "${tmpdir}/${gui_tar}" 2>/dev/null; then
      mkdir -p "${tmpdir}/gui"
      tar xzf "${tmpdir}/${gui_tar}" -C "${tmpdir}/gui"
      install_gui_files "${tmpdir}/gui/musicGUI" "${tmpdir}/gui/musicGUI.desktop" "${tmpdir}/gui/musicGUI.svg"
    else
      warn "Prebuilt archive ${gui_tar} is not available in release ${tag} yet."
      if is_repo_checkout "$SCRIPT_DIR"; then
        if confirm "Build musicGUI from this local repository instead?" "y"; then
          local prev_target="$TARGET"
          TARGET="gui"
          install_from_source "$SCRIPT_DIR"
          TARGET="$prev_target"
        else
          die "Aborted. Re-run with: ./install.sh --from-source --gui"
        fi
      elif command -v git >/dev/null 2>&1 && confirm "Clone ${REPO} and build musicGUI from source instead?" "y"; then
        git clone --depth 1 "https://github.com/${REPO}.git" "${tmpdir}/src"
        local prev_target="$TARGET"
        TARGET="gui"
        install_from_source "${tmpdir}/src"
        TARGET="$prev_target"
      else
        die "Clone the repository and run ./install.sh --gui to build musicGUI from source."
      fi
    fi
  fi

  if want_tui; then
    local tui_tar="musicTUI-${tag}-${suffix}.tar.gz"
    local tui_url="https://github.com/${REPO}/releases/download/${tag}/${tui_tar}"
    info "Downloading ${tui_tar}"
    download_file "$tui_url" "${tmpdir}/${tui_tar}" || die "Failed to download ${tui_url}"
    mkdir -p "${tmpdir}/tui"
    tar xzf "${tmpdir}/${tui_tar}" -C "${tmpdir}/tui"
    install_tui_files "${tmpdir}/tui/musicTUI" "${tmpdir}/tui/musicTUI.desktop" "${tmpdir}/tui/musicTUI.svg"
  fi
}

setup_extras() {
  info "Setting up optional streaming helpers"
  if command -v python3 >/dev/null 2>&1; then
    info "Installing isolated ytmusicapi into ${YTMUSIC_ENV}"
    python3 -m venv "$YTMUSIC_ENV"
    "${YTMUSIC_ENV}/bin/python3" -m pip install --disable-pip-version-check 'ytmusicapi==1.12.4'
    ok "ytmusicapi installed"
  else
    warn "python3 not found; skipping ytmusicapi setup"
  fi

  if [[ "$OS" == "linux" ]]; then
    local missing_opt=()
    command -v ffmpeg >/dev/null 2>&1 || missing_opt+=("ffmpeg")
    command -v yt-dlp >/dev/null 2>&1 || missing_opt+=("yt-dlp")
    if [[ "${#missing_opt[@]}" -gt 0 ]]; then
      case "$DISTRO" in
        arch)
          if confirm "Install optional streaming packages (${missing_opt[*]} gst-plugins-good gst-libav)?" "y"; then
            run_sudo pacman -S --needed ffmpeg yt-dlp gst-plugins-good gst-libav
          fi
          ;;
        debian)
          if confirm "Install optional streaming packages (ffmpeg yt-dlp gstreamer1.0-plugins-good gstreamer1.0-libav)?" "y"; then
            run_sudo apt-get update
            run_sudo apt-get install -y ffmpeg yt-dlp gstreamer1.0-plugins-good gstreamer1.0-libav
          fi
          ;;
        fedora)
          if confirm "Install optional streaming packages (ffmpeg yt-dlp gstreamer1-plugins-good)?" "y"; then
            run_sudo dnf install -y ffmpeg yt-dlp gstreamer1-plugins-good
          fi
          ;;
      esac
    fi
  fi
}

verify_install() {
  printf '\n'
  info "Verifying installation"
  if want_gui && [[ -x "${BIN_DIR}/musicGUI" ]]; then
    local v=""
    v="$("${BIN_DIR}/musicGUI" --version 2>&1 || true)"
    ok "musicGUI: ${v:-installed}"
  fi
  if want_tui && [[ -x "${BIN_DIR}/musicTUI" ]]; then
    local v=""
    v="$("${BIN_DIR}/musicTUI" --version 2>&1 || true)"
    ok "musicTUI: ${v:-installed}"
  fi

  if [[ ":${PATH}:" != *":${BIN_DIR}:"* ]]; then
    printf '\n'
    warn "${BIN_DIR} is not currently on your PATH."
    local shell_name=""
    shell_name="$(basename "${SHELL:-sh}")"
    case "$shell_name" in
      fish)
        printf '  Add it with:  fish_add_path %s\n' "$BIN_DIR"
        ;;
      zsh)
        printf '  Add to ~/.zshrc:  export PATH="%s:$PATH"\n' "$BIN_DIR"
        ;;
      *)
        printf '  Add to ~/.bashrc: export PATH="%s:$PATH"\n' "$BIN_DIR"
        ;;
    esac
  fi

  if [[ "$WITH_EXTRAS" -eq 0 ]]; then
    local opt_notes=()
    command -v ffmpeg >/dev/null 2>&1 || opt_notes+=("ffmpeg")
    command -v yt-dlp >/dev/null 2>&1 || opt_notes+=("yt-dlp")
    [[ -x "${YTMUSIC_ENV}/bin/python3" ]] || opt_notes+=("ytmusicapi")
    if [[ "${#opt_notes[@]}" -gt 0 ]]; then
      printf '\n'
      info "Optional streaming helpers not installed: ${opt_notes[*]}"
      printf '  For Radio, Podcasts, YouTube Music, and SoundCloud, re-run with --with-extras\n'
      printf '  (or run: make install-ytmusic).\n'
    fi
  fi

  printf '\n%sDone!%s\n' "$C_GREEN$C_BOLD" "$C_RESET"
  if want_gui; then
    printf '  Launch musicGUI from your app menu or run: musicGUI\n'
  fi
  if want_tui; then
    if [[ "$OS" == "linux" ]]; then
      printf '  Launch musicTUI from your app menu or run: musicTUI\n'
    else
      printf '  Launch musicTUI from your terminal:        musicTUI\n'
    fi
  fi
}

case "$MODE" in
  bundle)
    check_linux_gui_runtime_deps
    install_gui_files "${SCRIPT_DIR}/musicGUI" "${SCRIPT_DIR}/musicGUI.desktop" "${SCRIPT_DIR}/musicGUI.svg"
    ;;
  source)
    if is_repo_checkout "$SCRIPT_DIR"; then
      install_from_source "$SCRIPT_DIR"
    elif is_repo_checkout "$PWD"; then
      install_from_source "$PWD"
    else
      command -v git >/dev/null 2>&1 || die "git is required to clone ${REPO} for --from-source"
      TMP_SRC="$(mktemp -d)"
      trap 'rm -rf "$TMP_SRC"' EXIT
      info "Cloning ${REPO}"
      git clone --depth 1 "https://github.com/${REPO}.git" "$TMP_SRC"
      install_from_source "$TMP_SRC"
    fi
    ;;
  prebuilt)
    install_prebuilt
    ;;
  *)
    die "Unknown install mode: $MODE"
    ;;
esac

if [[ "$WITH_EXTRAS" -eq 1 ]]; then
  setup_extras
fi

verify_install
