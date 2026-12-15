#!/usr/bin/env bash
# Download offline .deb cache into <materials>/packages/ per validation/packages.json
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd -- "$SCRIPT_DIR/.." && pwd)"
MATERIALS_ROOT="$(cd -- "$PROJECT_DIR/.." && pwd)"
MANIFEST="${PROJECT_DIR}/validation/packages.json"
PKG_DIR="${QWENTAILS_PACKAGES_DIR:-$MATERIALS_ROOT/packages}"

NONINTERACTIVE=0
ASSUME_YES=0
USE_DOCKER="${QWENTAILS_DEB_USE_DOCKER:-auto}"

usage() {
    cat <<'EOF'
Usage: download_packages.sh [options]

Select package groups, confirm, then download and verify SHA256 checksums.

Options:
  -y, --yes              Skip final confirmation
  -n, --non-interactive  Enable all groups, download, no menu
  --docker yes|no|auto   Use debian:trixie container for apt (default: auto)
  -h, --help             Show help

Environment:
  QWENTAILS_PACKAGES_DIR     Output directory (default: <materials>/packages)
  QWENTAILS_DEB_USE_DOCKER   Same as --docker
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        -y|--yes) ASSUME_YES=1 ;;
        -n|--non-interactive) NONINTERACTIVE=1; ASSUME_YES=1 ;;
        --docker)
            shift
            USE_DOCKER="${1:?missing value for --docker}"
            ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown option: $1" >&2; usage; exit 2 ;;
    esac
    shift
done

if [[ "${BASH_VERSINFO[0]}" -lt 4 ]]; then
    echo "This script requires Bash 4.0 or newer." >&2
    exit 1
fi

[[ -f "$MANIFEST" ]] || { echo "Missing $MANIFEST" >&2; exit 1; }

GROUPS=(guest-gcc guest-ssh guest-screen guest-ripgrep)
declare -A ENABLED=(
    [guest-gcc]=1
    [guest-ssh]=1
    [guest-screen]=1
    [guest-ripgrep]=1
)
declare -A GROUP_DESC=(
    [guest-gcc]="GCC/build toolchain, libc dev, make, pkg-config"
    [guest-ssh]="OpenSSH server stack"
    [guest-screen]="GNU Screen"
    [guest-ripgrep]="ripgrep"
)

py() {
    MANIFEST_PATH="$MANIFEST" PKG_DIR="$PKG_DIR" python3 - "$@" <<'PY'
import hashlib, json, os, sys
from pathlib import Path
from urllib.parse import unquote

manifest = Path(os.environ["MANIFEST_PATH"])
pkg_dir = Path(os.environ.get("PKG_DIR", "."))
data = json.loads(manifest.read_text())

def group_for(name: str) -> str:
    if name.startswith("openssh"):
        return "guest-ssh"
    if name.startswith("screen_"):
        return "guest-screen"
    if name.startswith("ripgrep_"):
        return "guest-ripgrep"
    return "guest-gcc"

def enabled_groups(argv):
    keys = ("guest-gcc", "guest-ssh", "guest-screen", "guest-ripgrep")
    if not argv:
        return {k: True for k in keys}
    out = {k: False for k in keys}
    for item in argv:
        if "=" in item:
            k, v = item.split("=", 1)
            out[k] = v == "1"
    return out

cmd = sys.argv[1]
if cmd == "count":
    g = sys.argv[2]
    print(sum(1 for e in data if group_for(e["file"]) == g))
elif cmd == "list":
    en = enabled_groups(sys.argv[2:])
    for e in data:
        name = e["file"]
        if not en.get(group_for(name)):
            continue
        stem = name.removesuffix(".deb")
        pkg, version, _arch = stem.rsplit("_", 2)
        print(f"{name}\t{pkg}={unquote(version)}")
elif cmd == "manifest-count":
    print(len(data))
elif cmd == "verify":
    en = enabled_groups(sys.argv[2:])
    want = {e["file"]: e["sha256"] for e in data}
    bad = []
    missing = []
    for e in data:
        name = e["file"]
        if not en.get(group_for(name)):
            continue
        path = pkg_dir / name
        if not path.is_file():
            missing.append(name)
            continue
        got = hashlib.file_digest(path.open("rb"), "sha256").hexdigest()
        if got != want[name]:
            bad.append(name)
    if missing:
        print("Missing:", ", ".join(missing), file=sys.stderr)
    if bad:
        print("Checksum mismatch:", ", ".join(bad), file=sys.stderr)
    if missing or bad:
        raise SystemExit(1)
    n = sum(1 for e in data if en.get(group_for(e["file"])))
    print(f"Verified {n} package(s) in {pkg_dir}")
elif cmd == "cached-ok":
    name = sys.argv[2]
    want = {e["file"]: e["sha256"] for e in data}
    path = pkg_dir / name
    if not path.is_file():
        raise SystemExit(1)
    got = hashlib.file_digest(path.open("rb"), "sha256").hexdigest()
    raise SystemExit(0 if got == want[name] else 1)
else:
    raise SystemExit(f"unknown py command {cmd}")
PY
}

enabled_args() {
    local g
    for g in "${GROUPS[@]}"; do
        printf '%s=%s ' "$g" "${ENABLED[$g]}"
    done
}

print_menu() {
    echo
    echo "=== Offline Debian packages (toggle, a=all, n=none, c=continue) ==="
    echo "Manifest: $MANIFEST"
    echo "Output:   $PKG_DIR"
    echo
    local n=1 g
    MENU_ORDER=("${GROUPS[@]}")
    for g in "${GROUPS[@]}"; do
        local mark=" "
        [[ "${ENABLED[$g]}" == 1 ]] && mark="x"
        local count
        count="$(py count "$g")"
        printf "  %d) [%s] %s (%s .deb)\n" "$n" "$mark" "${GROUP_DESC[$g]}" "$count"
        ((n++)) || true
    done
}

interactive_select() {
    [[ "$NONINTERACTIVE" == 1 ]] && return 0
    while true; do
        print_menu
        read -r -p "Choice [number / a / n / c]: " choice || choice=c
        case "$choice" in
            c|C|"") break ;;
            a|A) for g in "${GROUPS[@]}"; do ENABLED["$g"]=1; done ;;
            n|N) for g in "${GROUPS[@]}"; do ENABLED["$g"]=0; done ;;
            *[!0-9]*|'') echo "Enter a menu number, a, n, or c." ;;
            *)
                local idx=$((choice - 1))
                if (( idx < 0 || idx >= ${#GROUPS[@]} )); then echo "Out of range."; continue; fi
                local key="${GROUPS[$idx]}"
                if [[ "${ENABLED[$key]}" == 1 ]]; then ENABLED["$key"]=0; else ENABLED["$key"]=1; fi
                ;;
        esac
    done
}

print_summary() {
    echo
    echo "=== Summary ==="
    local g
    for g in "${GROUPS[@]}"; do
        printf "  %-16s %s\n" "$g" "$( [[ "${ENABLED[$g]}" == 1 ]] && echo yes || echo no )"
    done
    local n
    n="$(py list $(enabled_args) | wc -l | tr -d ' ')"
    echo
    echo "  Packages to fetch: $n"
    echo "  Directory: $PKG_DIR"
    echo
}

confirm_summary() {
    [[ "$ASSUME_YES" == 1 ]] && return 0
    read -r -p "Download selected packages? [y/N] " ans
    [[ "${ans,,}" == "y" || "${ans,,}" == "yes" ]]
}

should_use_docker() {
    case "$USE_DOCKER" in
        yes|1|true) return 0 ;;
        no|0|false) return 1 ;;
        auto)
            if [[ -f /etc/os-release ]] && grep -qE 'VERSION_CODENAME=trixie|DEBIAN_VERSION_ID=13' /etc/os-release; then
                command -v apt-get >/dev/null 2>&1 && return 1
            fi
            command -v docker >/dev/null 2>&1 && return 0
            command -v apt-get >/dev/null 2>&1 && return 1
            echo "Install Docker or apt-get (Debian trixie)." >&2
            exit 1
            ;;
        *) echo "Invalid QWENTAILS_DEB_USE_DOCKER=$USE_DOCKER" >&2; exit 2 ;;
    esac
}

run_apt_download() {
    local apt_list=$1
    mkdir -p "$PKG_DIR"
    if should_use_docker; then
        command -v docker >/dev/null 2>&1 || {
            echo "Docker required (or set QWENTAILS_DEB_USE_DOCKER=no on Debian trixie)." >&2
            exit 1
        }
        docker run --rm \
            -v "$PKG_DIR:/packages" \
            -v "$apt_list:/tmp/qwentails-apt.list:ro" \
            -w /packages \
            debian:trixie-slim \
            bash -euxo pipefail -c '
                export DEBIAN_FRONTEND=noninteractive
                apt-get update
                xargs -a /tmp/qwentails-apt.list apt-get download --reinstall
            '
    else
        export DEBIAN_FRONTEND=noninteractive
        local sources drop
        sources="$(mktemp)"
        drop="$(mktemp -d)"
        cleanup() { rm -f "$sources"; rm -rf "$drop"; }
        trap cleanup EXIT
        cat >"$sources" <<'EOF'
deb http://deb.debian.org/debian trixie main
deb http://security.debian.org/debian-security trixie-security main
EOF
        apt-get -o Dir::Etc::sourcelist="$sources" -o Dir::Etc::sourceparts="$drop" -o APT::Architecture=amd64 update
        xargs -a "$apt_list" apt-get -o Dir::Etc::sourcelist="$sources" -o Dir::Etc::sourceparts="$drop" download --reinstall
        trap - EXIT
        cleanup
    fi
}

main() {
    interactive_select
    local any=0 g
    for g in "${GROUPS[@]}"; do [[ "${ENABLED[$g]}" == 1 ]] && any=1; done
    [[ "$any" == 1 ]] || { echo "No package groups selected." >&2; exit 1; }

    print_summary
    confirm_summary || { echo "Aborted."; exit 0; }

    local apt_list
    apt_list="$(mktemp)"
    cleanup_list() { rm -f "$apt_list"; }
    trap cleanup_list EXIT

    local name spec
    while IFS=$'\t' read -r name spec; do
        [[ -n "$name" ]] || continue
        if py cached-ok "$name" 2>/dev/null; then
            echo "  OK (cached): $name"
        else
            echo "$spec" >>"$apt_list"
        fi
    done < <(py list $(enabled_args))

    if [[ -s "$apt_list" ]]; then
        echo ">> Downloading via apt-get ($(wc -l <"$apt_list" | tr -d ' ') spec(s))"
        run_apt_download "$apt_list"
    else
        echo ">> All selected packages already present with valid checksums"
    fi

    py verify $(enabled_args)

    local all=1
    for g in "${GROUPS[@]}"; do [[ "${ENABLED[$g]}" == 1 ]] || all=0; done
    if [[ "$all" == 1 ]]; then
        local have want
        have="$(find "$PKG_DIR" -maxdepth 1 -name '*.deb' 2>/dev/null | wc -l | tr -d ' ')"
        want="$(py manifest-count)"
        [[ "$have" == "$want" ]] || echo "Warning: full offline cache expects $want .deb files (found $have)." >&2
    fi

    echo "Done. *.deb files in packages/ are gitignored."
}

main