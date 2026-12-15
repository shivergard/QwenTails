#!/usr/bin/env bash
# Interactive download and host preparation for QwenTails remaster builds.
# See ../../README.md for usage and ../BUILDING.md for the full build steps.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd -- "$SCRIPT_DIR/.." && pwd)"
MATERIALS_ROOT="$(cd -- "$PROJECT_DIR/.." && pwd)"
PROVENANCE="${PROJECT_DIR}/PROVENANCE.json"
PACKAGES_MANIFEST="${PROJECT_DIR}/validation/packages.json"

DOWNLOAD_DIR="${QWENTAILS_DOWNLOAD_DIR:-$MATERIALS_ROOT/downloads}"
SELECTION_FILE="${DOWNLOAD_DIR}/build-selection.conf"
ENV_FILE="${DOWNLOAD_DIR}/inputs.env"

NONINTERACTIVE=0
ASSUME_YES=0
CLI_SELECTIONS=()

usage() {
    cat <<'EOF'
Usage: prepare_build_inputs.sh [options]

Interactive flow: toggle components, review summary, then download/install.

Options:
  -y, --yes              Do not ask for final confirmation (still interactive unless -n)
  -n, --non-interactive  Use defaults plus any --only flags; implies -y
  --only LIST            Comma-separated component ids (see ../../README.md)
  -h, --help             Show this help

Environment:
  QWENTAILS_DOWNLOAD_DIR   Output directory (default: <materials>/downloads)
  QWENTAILS_BUILD          Build tree root (written to inputs.env)
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        -y|--yes) ASSUME_YES=1 ;;
        -n|--non-interactive) NONINTERACTIVE=1; ASSUME_YES=1 ;;
        --only)
            shift
            [[ $# -gt 0 ]] || { echo "Missing argument to --only" >&2; exit 2; }
            IFS=',' read -r -a CLI_SELECTIONS <<< "$1"
            ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown option: $1" >&2; usage; exit 2 ;;
    esac
    shift
done

if [[ "${BASH_VERSINFO[0]}" -lt 4 ]]; then
    echo "This script requires Bash 4.0 or newer (run on your Linux build host)." >&2
    exit 1
fi

if [[ ! -f "$PROVENANCE" ]]; then
    echo "Missing PROVENANCE.json at $PROVENANCE" >&2
    exit 1
fi

# shellcheck disable=SC2034
eval "$(python3 - "$PROVENANCE" <<'PY'
import json, shlex, sys
p = json.load(open(sys.argv[1]))
iso = p["base_iso"]
model = p["model"]
go_ver = p["toolchains"]["go"].split()[0]
if go_ver.startswith("go"):
    go_ver = go_ver[2:]
fields = {
    "BASE_VERSION": p["base_version"],
    "TAILS_ISO_URL": iso["url"],
    "TAILS_ISO_SHA256": iso["sha256"],
    "TAILS_ISO_BYTES": str(iso["bytes"]),
    "MODEL_SHA256": model["sha256"],
    "MODEL_BYTES": str(model["bytes"]),
    "MODEL_NAME": "qwen3-0.6b-q8.asmbin",
    "GO_VERSION": go_ver,
}
for key, value in fields.items():
    print(f"{key}={shlex.quote(value)}")
PY
)"

TAILS_ISO_NAME="tails-amd64-${BASE_VERSION}.iso"
TAILS_ISO_PATH="${DOWNLOAD_DIR}/${TAILS_ISO_NAME}"
MODEL_PATH="${DOWNLOAD_DIR}/${MODEL_NAME}"

declare -A COMPONENT_DESC=(
    [tails-iso]="Download official Tails ${BASE_VERSION} base ISO (~$(( TAILS_ISO_BYTES / 1024 / 1024 )) MiB)"
    [qwen-model-file]="Fetch Qwen weights from a URL you provide into downloads/"
    [qwen-model-extract]="Extract ${MODEL_NAME} from an existing QwenTails or built ISO"
    [verify-package-cache]="Verify bundled packages/*.deb against validation/packages.json"
    [host-go]="Install host Go ${GO_VERSION} (linux/amd64 tarball) if system Go is too old"
    [host-qemu]="Install QEMU + OVMF for local boot tests (optional)"
)

declare -A HOST_DEB_DESC=(
    [nasm]="Assembler (llm.asm build)"
    [binutils]="GNU binutils"
    [make]="GNU make"
    [python3]="Python 3 (build scripts)"
    [squashfs-tools]="unsquashfs/mksquashfs"
    [xorriso]="ISO mastering"
    [grub-efi-amd64-bin]="GRUB EFI modules"
    [dosfstools]="FAT tools"
    [mtools]="FAT mtools"
    [isolinux]="Syslinux/isolinux for hybrid ISO"
    [gdisk]="GPT fdisk"
    [curl]="HTTP downloads"
    [ca-certificates]="TLS roots for downloads"
)

declare -A GUEST_APP_DESC=(
    [guest-gcc]="Live image: GCC, libc dev, make, pkg-config (on-device compile)"
    [guest-ssh]="Live image: OpenSSH server stack"
    [guest-screen]="Live image: GNU Screen"
    [guest-ripgrep]="Live image: ripgrep"
)

declare -A ENABLED=()

default_enable() {
    ENABLED[tails-iso]=1
    ENABLED[qwen-model-extract]=0
    ENABLED[qwen-model-file]=0
    ENABLED[verify-package-cache]=1
    ENABLED[host-go]=1
    ENABLED[host-qemu]=0
    local deb
    for deb in "${!HOST_DEB_DESC[@]}"; do ENABLED["host:$deb"]=1; done
    for app in "${!GUEST_APP_DESC[@]}"; do ENABLED["$app"]=1; done
}

apply_cli_only() {
    local key
    for key in "${!ENABLED[@]}"; do ENABLED["$key"]=0; done
    local item
    for item in "${CLI_SELECTIONS[@]}"; do
        item="${item//[[:space:]]/}"
        [[ -n "$item" ]] || continue
        if [[ -n "${COMPONENT_DESC[$item]+x}" ]]; then
            ENABLED["$item"]=1
        elif [[ "$item" == host:* ]]; then
            ENABLED["$item"]=1
        elif [[ -n "${GUEST_APP_DESC[$item]+x}" ]]; then
            ENABLED["$item"]=1
        else
            echo "Unknown --only component: $item" >&2
            exit 2
        fi
    done
}

need_cmd() {
    command -v "$1" >/dev/null 2>&1 || { echo "Required command not found: $1" >&2; exit 1; }
}

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

verify_sha256() {
    local file=$1 expected=$2
    local got
    got="$(sha256_file "$file")"
    [[ "$got" == "$expected" ]] || {
        echo "SHA256 mismatch for $file" >&2
        echo "  expected: $expected" >&2
        echo "  got:      $got" >&2
        return 1
    }
}

download_url() {
    local url=$1 dest=$2
    mkdir -p "$(dirname -- "$dest")"
    if [[ -f "$dest" ]]; then
        echo "  reusing existing file (delete to re-download): $dest"
        return 0
    fi
    echo "  downloading $url"
    if command -v curl >/dev/null 2>&1; then
        curl -fL --progress-bar -o "$dest.part" "$url"
    elif command -v wget >/dev/null 2>&1; then
        wget -O "$dest.part" "$url"
    else
        echo "Install curl or wget to download files." >&2
        return 1
    fi
    mv -f "$dest.part" "$dest"
}

print_menu() {
    echo
    echo "=== QwenTails build inputs (toggle numbers, a=all, n=none, c=continue) ==="
    echo "Materials root: $MATERIALS_ROOT"
    echo "Download dir:   $DOWNLOAD_DIR"
    echo

    local n=1
    declare -a ORDER=()
    echo "--- Large inputs ---"
    for key in tails-iso qwen-model-file qwen-model-extract verify-package-cache host-go host-qemu; do
        ORDER+=("$key")
        local mark=" "
        [[ -n "${ENABLED[$key]:-}" && "${ENABLED[$key]}" == 1 ]] && mark="x"
        printf "  %2d) [%s] %s\n" "$n" "$mark" "${COMPONENT_DESC[$key]}"
        ((n++)) || true
    done

    echo "--- Host packages (apt install on this machine) ---"
    local deb
    for deb in nasm binutils make python3 squashfs-tools xorriso grub-efi-amd64-bin \
               dosfstools mtools isolinux gdisk curl ca-certificates; do
        local key="host:$deb"
        ORDER+=("$key")
        local mark=" "
        [[ "${ENABLED[$key]:-0}" == 1 ]] && mark="x"
        printf "  %2d) [%s] %s\n" "$n" "$mark" "${HOST_DEB_DESC[$deb]}"
        ((n++)) || true
    done

    echo "--- Live image applications (offline cache / online prepare_packages) ---"
    local app
    for app in guest-gcc guest-ssh guest-screen guest-ripgrep; do
        ORDER+=("$app")
        local mark=" "
        [[ "${ENABLED[$app]:-0}" == 1 ]] && mark="x"
        printf "  %2d) [%s] %s\n" "$n" "$mark" "${GUEST_APP_DESC[$app]}"
        ((n++)) || true
    done

    MENU_ORDER=("${ORDER[@]}")
}

interactive_select() {
    default_enable
    if [[ ${#CLI_SELECTIONS[@]} -gt 0 ]]; then
        apply_cli_only
        return 0
    fi
    if [[ "$NONINTERACTIVE" == 1 ]]; then
        return 0
    fi

    while true; do
        print_menu
        echo
        read -r -p "Choice [number / a / n / c]: " choice || choice=c
        case "$choice" in
            c|C|"") break ;;
            a|A)
                local k
                for k in "${MENU_ORDER[@]}"; do ENABLED["$k"]=1; done
                ;;
            n|N)
                local k
                for k in "${MENU_ORDER[@]}"; do ENABLED["$k"]=0; done
                ;;
            *[!0-9]*|'')
                echo "Enter a menu number, a, n, or c."
                ;;
            *)
                local idx=$((choice - 1))
                if (( idx < 0 || idx >= ${#MENU_ORDER[@]} )); then
                    echo "Out of range."
                    continue
                fi
                local key="${MENU_ORDER[$idx]}"
                if [[ "${ENABLED[$key]:-0}" == 1 ]]; then
                    ENABLED["$key"]=0
                else
                    ENABLED["$key"]=1
                fi
                ;;
        esac
    done

    if [[ "${ENABLED[qwen-model-file]:-0}" == 1 && "${ENABLED[qwen-model-extract]:-0}" == 1 ]]; then
        echo "Note: both model URL download and ISO extract are enabled; extract runs only if the file is still missing."
    fi
}

print_summary() {
    echo
    echo "=== Summary ==="
    local k
    for k in tails-iso qwen-model-file qwen-model-extract verify-package-cache host-go host-qemu; do
        printf "  %-24s %s\n" "$k" "$( [[ "${ENABLED[$k]:-0}" == 1 ]] && echo yes || echo no )"
    done
    echo "  Host apt packages:"
    local deb
    for deb in nasm binutils make python3 squashfs-tools xorriso grub-efi-amd64-bin \
               dosfstools mtools isolinux gdisk curl ca-certificates; do
        local key="host:$deb"
        printf "    %-22s %s\n" "$deb" "$( [[ "${ENABLED[$key]:-0}" == 1 ]] && echo yes || echo no )"
    done
    echo "  Live image apps:"
    local app
    for app in guest-gcc guest-ssh guest-screen guest-ripgrep; do
        printf "    %-22s %s\n" "$app" "$( [[ "${ENABLED[$app]:-0}" == 1 ]] && echo yes || echo no )"
    done
    echo
    echo "  Tails ISO path:   $TAILS_ISO_PATH"
    echo "  Model path:       $MODEL_PATH"
    echo "  Selection saved:  $SELECTION_FILE"
    echo "  Build env hints:  $ENV_FILE"
    echo
}

confirm_summary() {
    [[ "$ASSUME_YES" == 1 ]] && return 0
    read -r -p "Proceed with download/install? [y/N] " ans
    [[ "${ans,,}" == "y" || "${ans,,}" == "yes" ]]
}

save_selection() {
    mkdir -p "$DOWNLOAD_DIR"
    {
        echo "# Generated by prepare_build_inputs.sh — $(date -u +%Y-%m-%dT%H:%M:%SZ)"
        echo "QWENTAILS_BUILD=${QWENTAILS_BUILD:-$MATERIALS_ROOT}"
        echo "TAILS_ISO_PATH=$TAILS_ISO_PATH"
        echo "QWENTAILS_MODEL=$MODEL_PATH"
        for k in "${!ENABLED[@]}"; do
            [[ "${ENABLED[$k]}" == 1 ]] && echo "ENABLE_${k//[^a-zA-Z0-9]/_}=1"
        done
        echo -n "QWENTAILS_GUEST_APT="
        local parts=()
        [[ "${ENABLED[guest-gcc]:-0}" == 1 ]] && parts+=(gcc libc6-dev make pkg-config)
        [[ "${ENABLED[guest-ssh]:-0}" == 1 ]] && parts+=(openssh-server)
        [[ "${ENABLED[guest-screen]:-0}" == 1 ]] && parts+=(screen)
        [[ "${ENABLED[guest-ripgrep]:-0}" == 1 ]] && parts+=(ripgrep)
        (IFS=' '; echo "${parts[*]}")
    } >"$SELECTION_FILE"

    cp -f "$SELECTION_FILE" "$ENV_FILE"
}

download_tails_iso() {
    echo ">> Tails base ISO"
    download_url "$TAILS_ISO_URL" "$TAILS_ISO_PATH"
    verify_sha256 "$TAILS_ISO_PATH" "$TAILS_ISO_SHA256"
    local size
    size=$(wc -c <"$TAILS_ISO_PATH" | tr -d ' ')
    [[ "$size" == "$TAILS_ISO_BYTES" ]] || {
        echo "Warning: size $size differs from provenance $TAILS_ISO_BYTES (checksum matched)." >&2
    }
    echo "  OK: $TAILS_ISO_PATH"
}

download_model_from_url() {
    echo ">> Qwen model (URL)"
    if [[ -f "$MODEL_PATH" ]]; then
        echo "  Model already present: $MODEL_PATH"
        verify_sha256 "$MODEL_PATH" "$MODEL_SHA256"
        return 0
    fi
    local default_url=""
    read -r -p "  HTTPS URL for ${MODEL_NAME} (empty = skip): " default_url
    [[ -n "$default_url" ]] || { echo "  Skipped."; return 0; }
    download_url "$default_url" "$MODEL_PATH"
    verify_sha256 "$MODEL_PATH" "$MODEL_SHA256"
    echo "  OK: $MODEL_PATH"
}

extract_model_from_iso() {
    echo ">> Qwen model (extract from ISO)"
    if [[ -f "$MODEL_PATH" ]]; then
        echo "  Model already present: $MODEL_PATH"
        verify_sha256 "$MODEL_PATH" "$MODEL_SHA256"
        return 0
    fi
    need_cmd unsquashfs
    local iso_path=""
    if [[ -f "${DOWNLOAD_DIR}/QwenTails-${BASE_VERSION}-amd64.iso" ]]; then
        iso_path="${DOWNLOAD_DIR}/QwenTails-${BASE_VERSION}-amd64.iso"
        echo "  Using ${iso_path}"
    else
        read -r -p "  Path to QwenTails or remaster ISO: " iso_path
    fi
    [[ -f "$iso_path" ]] || { echo "  ISO not found; skipped."; return 0; }
    local work="${DOWNLOAD_DIR}/.extract-model-$$"
    mkdir -p "$work/mnt" "$work/out"
    cleanup_extract() { umount "$work/mnt" 2>/dev/null || true; rm -rf "$work"; }
    trap cleanup_extract EXIT
    if [[ "$(id -u)" -eq 0 ]]; then
        mount -o loop,ro "$iso_path" "$work/mnt"
    else
        sudo mount -o loop,ro "$iso_path" "$work/mnt"
    fi
    local squash="$work/mnt/live/filesystem.squashfs"
    [[ -f "$squash" ]] || { echo "  Missing live/filesystem.squashfs" >&2; return 1; }
    unsquashfs -f -no-xattrs -d "$work/out" -e "opt/qwentails/models/${MODEL_NAME}" "$squash" >/dev/null
    local extracted="$work/out/opt/qwentails/models/${MODEL_NAME}"
    [[ -f "$extracted" ]] || { echo "  Model not in SquashFS" >&2; return 1; }
    install -D -m 644 "$extracted" "$MODEL_PATH"
    trap - EXIT
    cleanup_extract
    verify_sha256 "$MODEL_PATH" "$MODEL_SHA256"
    echo "  OK: $MODEL_PATH"
}

verify_package_cache() {
    echo ">> Verify offline package cache"
    python3 - "$MATERIALS_ROOT/packages" "$PACKAGES_MANIFEST" <<'PY'
import hashlib, json, sys
from pathlib import Path
pkg_dir = Path(sys.argv[1])
manifest = json.loads(Path(sys.argv[2]).read_text())
expected = {e["file"]: e["sha256"] for e in manifest}
present = {p.name for p in pkg_dir.glob("*.deb")}
missing = sorted(set(expected) - present)
extra = sorted(present - set(expected))
if missing:
    print("  Missing .deb files:", ", ".join(missing), file=sys.stderr)
if extra:
    print("  Extra .deb files (not in manifest):", ", ".join(extra), file=sys.stderr)
for name, digest in sorted(expected.items()):
    path = pkg_dir / name
    if not path.is_file():
        continue
    got = hashlib.file_digest(path.open("rb"), "sha256").hexdigest()
    if got != digest:
        print(f"  Checksum mismatch: {name}", file=sys.stderr)
        raise SystemExit(1)
print(f"  OK: {len(expected)} packages verified under {pkg_dir}")
PY
}

verify_guest_selection_offline() {
    local offline_ok=1
    local need_all=0
    local app
    for app in guest-gcc guest-ssh guest-screen guest-ripgrep; do
        [[ "${ENABLED[$app]:-0}" == 1 ]] || need_all=1
    done
    if [[ "$need_all" == 1 ]]; then
        echo ">> Guest app selection"
        echo "  Some live-image apps are disabled."
        if [[ "${ENABLED[verify-package-cache]:-0}" == 1 ]]; then
            echo "  Offline prepare_packages (QWENTAILS_OFFLINE=1) requires the full packages/ cache."
            echo "  Run: bash project/scripts/download_packages.sh"
            echo "  Or use all guest apps for offline builds, or run prepare_packages online and set:"
            # shellcheck disable=SC1090
            source "$SELECTION_FILE"
            echo "    QWENTAILS_GUEST_APT=${QWENTAILS_GUEST_APT:-}"
        fi
    fi
}

install_host_debs() {
    local any=0 deb key
    for deb in nasm binutils make python3 squashfs-tools xorriso grub-efi-amd64-bin \
               dosfstools mtools isolinux gdisk curl ca-certificates; do
        key="host:$deb"
        [[ "${ENABLED[$key]:-0}" == 1 ]] && any=1
    done
    [[ "$any" == 1 ]] || { echo ">> Host apt: skipped (none selected)"; return 0; }

    if ! command -v apt-get >/dev/null 2>&1; then
        echo ">> Host apt: skipped (apt-get not found — run on Debian/Ubuntu build host)" >&2
        return 0
    fi

    echo ">> Host apt packages"
    local install_list=()
    for deb in nasm binutils make python3 squashfs-tools xorriso grub-efi-amd64-bin \
               dosfstools mtools isolinux gdisk curl ca-certificates; do
        key="host:$deb"
        [[ "${ENABLED[$key]:-0}" == 1 ]] && install_list+=("$deb")
    done
    if [[ "${ENABLED[host-qemu]:-0}" == 1 ]]; then
        install_list+=(qemu-system-x86 ovmf)
    fi

    if [[ "$(id -u)" -ne 0 ]]; then
        echo "  sudo apt-get install ${install_list[*]}"
        sudo DEBIAN_FRONTEND=noninteractive apt-get update
        sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${install_list[@]}"
    else
        DEBIAN_FRONTEND=noninteractive apt-get update
        DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${install_list[@]}"
    fi
}

install_host_go() {
    [[ "${ENABLED[host-go]:-0}" == 1 ]] || { echo ">> Host Go: skipped"; return 0; }
    echo ">> Host Go"
    if command -v go >/dev/null 2>&1; then
        local ver
        ver="$(go version | awk '{print $3}' | sed 's/^go//')"
        if python3 - "$ver" "$GO_VERSION" <<'PY'
import sys
def parse(v):
    return tuple(int(x) for x in v.split(".")[:3] if x.isdigit())
sys.exit(0 if parse(sys.argv[1]) >= parse(sys.argv[2]) else 1)
PY
        then
            echo "  OK: go version $ver (>= ${GO_VERSION})"
            return 0
        fi
        echo "  System go $ver is older than ${GO_VERSION}; installing tarball under ${DOWNLOAD_DIR}/go"
    fi
    need_cmd curl
    local tgz="go${GO_VERSION}.linux-amd64.tar.gz"
    local url="https://go.dev/dl/${tgz}"
    download_url "$url" "${DOWNLOAD_DIR}/${tgz}"
    local prefix="${DOWNLOAD_DIR}/go-host"
    rm -rf "$prefix"
    tar -C "$DOWNLOAD_DIR" -xzf "${DOWNLOAD_DIR}/${tgz}"
    mv "${DOWNLOAD_DIR}/go" "$prefix"
    echo "  Installed: $prefix/bin/go"
    echo "  Add to PATH for build: export PATH=\"$prefix/bin:\$PATH\""
    {
        echo "export PATH=\"$prefix/bin:\$PATH\""
        echo "export GOROOT=\"$prefix\""
    } >>"$ENV_FILE"
}

main() {
    interactive_select
    print_summary
    confirm_summary || { echo "Aborted."; exit 0; }
    save_selection
    mkdir -p "$DOWNLOAD_DIR"

    [[ "${ENABLED[tails-iso]:-0}" == 1 ]] && download_tails_iso
    [[ "${ENABLED[qwen-model-file]:-0}" == 1 ]] && download_model_from_url
    [[ "${ENABLED[qwen-model-extract]:-0}" == 1 ]] && extract_model_from_iso
    [[ "${ENABLED[verify-package-cache]:-0}" == 1 ]] && verify_package_cache

    install_host_debs
    install_host_go
    verify_guest_selection_offline

    echo
    echo "Done. Source ${ENV_FILE} or read ${SELECTION_FILE}, then follow README.md and project/BUILDING.md"
    echo "Example:"
    echo "  set -a; source ${ENV_FILE}; set +a"
    echo "  export QWENTAILS_BUILD=\"\${QWENTAILS_BUILD:-$MATERIALS_ROOT}\""
    echo "  sudo mount -o loop,ro \"\$TAILS_ISO_PATH\" iso"
}

main