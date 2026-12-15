# QwenTails build materials

Source tree to **remaster** [Tails](https://tails.net) 7.18 into **QwenTails**
(custom live ISO/USB). This is not upstream Tails source; you need the official
Tails ISO as input.

| Directory | Contents |
|-----------|----------|
| `project/` | Overlay, build scripts, [end-user guide](project/README.md), [remaster steps](project/BUILDING.md) |
| `sources/` | GoPHPnik (`gophpnik/`) and Qwen engine (`llm.asm/`) |
| `packages/` | Offline Debian package cache for the live image |
| `toolchains/` | Go, Rust, and Codex SDKs baked into the live system (see below) |
| `validation/` | Release checksums and QEMU test artifacts |
| `downloads/` | **Local only** (gitignored): Tails ISO, model, `inputs.env` |

**Git clone:** only `project/` and `sources/` are meant for git (~20 MiB). Keep these
directories next to the clone on disk (or unpack from the full build-materials archive):

- `toolchains/` — ~1.2 GiB SDKs  
- `packages/` — offline `.deb` cache for `QWENTAILS_OFFLINE=1` (run `project/scripts/download_packages.sh`)  
- `validation/` at repo root — release test artifacts (checksum manifests are under `project/validation/`)

After a bad `git add` pulled in `toolchains`, prune loose objects: `git gc --prune=now`.

Version and pin details: `project/PROVENANCE.json`.

## Build setup (start here)

Use this before [project/BUILDING.md](project/BUILDING.md). The interactive script
fetches large inputs, optionally prepares the Linux build host, and records paths in
`downloads/build-selection.conf`.

### Requirements

- **Bash 4+** (standard on Ubuntu/Debian build VMs)
- **python3** (read `PROVENANCE.json`, verify packages)
- **curl** or **wget** for HTTP downloads
- For model extraction: **unsquashfs** (`squashfs-tools`) and **root** loop mounts

The remaster runs only on **x86-64 Linux** with `sudo`. You can run the setup script
on that machine, or download the ISO elsewhere and copy it into `downloads/`.

### Quick start

```sh
cd /path/to/QwenTails-build-materials
bash project/scripts/prepare_build_inputs.sh
```

Offline image packages (~54 MiB, not in git):

```sh
bash project/scripts/download_packages.sh
```

Flow (prepare_build_inputs):

1. **Menu** — toggle each line with its number; `a` = all, `n` = none, `c` = continue.
2. **Summary** — paths, yes/no for every component.
3. **Confirm** — then download, verify checksums, and optional `apt` / Go install.

Outputs (default):

| Path | Purpose |
|------|---------|
| `downloads/tails-amd64-7.18.iso` | Official base image |
| `downloads/qwen3-0.6b-q8.asmbin` | Qwen weights (URL or extract) |
| `downloads/build-selection.conf` | Your choices + paths |
| `downloads/inputs.env` | Same; `source` before building |

Override the download directory:

```sh
export QWENTAILS_DOWNLOAD_DIR=/srv/qwentails/downloads
bash project/scripts/prepare_build_inputs.sh
```

### Component reference

#### Large inputs

| ID | Default | Meaning |
|----|---------|---------|
| `tails-iso` | on | Download Tails from `PROVENANCE.json` and verify SHA256 |
| `qwen-model-file` | off | You paste an HTTPS URL for the `.asmbin` file |
| `qwen-model-extract` | off | Pull model from an existing QwenTails ISO SquashFS |
| `verify-package-cache` | on | Check all `packages/*.deb` against `project/validation/packages.json` |
| `host-go` | on | Use system Go ≥ provenance version, or unpack Go tarball under `downloads/` |
| `host-qemu` | off | Adds QEMU + OVMF to the host apt install list |

There is **no** public model URL in the repository. Use **extract** if you already
have a QwenTails ISO, or **file** if you host the weights yourself.

#### Host packages (`host:*`)

Debian packages on the **build machine** (see BUILDING.md). Each appears as its
own menu line, e.g. `host:nasm`, `host:squashfs-tools`.

#### Live image applications (`guest-*`)

These mirror what `prepare_packages.py` adds inside the remastered Tails system:

| ID | Apt names (online install) | Bundled `.deb` group |
|----|---------------------------|----------------------|
| `guest-gcc` | `gcc`, `libc6-dev`, `make`, `pkg-config` | Compiler toolchain deps |
| `guest-ssh` | `openssh-server` | SSH server stack |
| `guest-screen` | `screen` | GNU Screen |
| `guest-ripgrep` | `ripgrep` | ripgrep |

**Offline builds** (`QWENTAILS_OFFLINE=1`) need the **full** `packages/` directory
shipped with the materials. If you turn off any guest app, use an **online**
`prepare_packages.py` run and install only the selected set (the script writes
`QWENTAILS_GUEST_APT` into `build-selection.conf` for that case).

### Non-interactive use

```sh
bash project/scripts/prepare_build_inputs.sh -n -y \
  --only tails-iso,verify-package-cache,host:curl,host:ca-certificates
```

`-n` turns off anything not listed in `--only`; list every component you want.

Download ISO + verify cache only:

```sh
bash project/scripts/prepare_build_inputs.sh -y --only tails-iso,verify-package-cache
```

### After the script

```sh
set -a
source downloads/inputs.env
set +a
export QWENTAILS_BUILD=/path/to/QwenTails-build-materials
```

Then follow [project/BUILDING.md](project/BUILDING.md).

### Security notes

- The script verifies the Tails ISO against the SHA256 pinned in `PROVENANCE.json`.
  For OpenPGP verification, use the official [Tails download page](https://tails.net/install/download/index.en.html).
- Only download the model from sources you trust; the script checks SHA256 against
  provenance after download.

### Troubleshooting

| Issue | Action |
|-------|--------|
| `Bash 4.0 or newer` | Run on Ubuntu/Debian, not macOS `/bin/bash` 3.2 |
| `apt-get not found` | Host package lines are skipped; install BUILDING.md deps manually |
| Model extract needs mount | Run extract on Linux with `sudo`, or use URL download |
| Partial guest apps + offline | Enable all guest apps or switch to online `prepare_packages` |

## Further reading

- [project/BUILDING.md](project/BUILDING.md) — full remaster procedure
- [project/README.md](project/README.md) — using the QwenTails live image