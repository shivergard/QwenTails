# Rebuilding

For downloading the base Tails ISO, optional model fetch, host packages, and a
component checklist, run `scripts/prepare_build_inputs.sh` and read the
[repository README](../README.md).

Build on x86-64 Linux, with at least 20 GiB free disk space and 4 GiB RAM.
Install `nasm binutils make python3 squashfs-tools xorriso grub-efi-amd64-bin
dosfstools mtools isolinux gdisk`. GoPHPnik requires Go 1.26 or newer. This release
was built with Go 1.27.4 and vendored Go dependencies, CGO disabled.

The build-materials archive contains `project/` (this directory) and
`sources/gophpnik`, `sources/llm.asm`, `toolchains/`, and `packages/`. Place those in a dedicated build folder,
called `/home/ubuntu/qwentails-build` in the commands below. The base ISO and
model are separate large inputs; their expected hashes are in `PROVENANCE.json`.
The model is also recoverable from the final ISO's SquashFS at
`opt/qwentails/models/qwen3-0.6b-q8.asmbin`.

```sh
cd /home/ubuntu/qwentails-build
mkdir -p iso root upper work merged logs
sudo mount -o loop,ro /path/to/tails-amd64-7.18.iso iso
sudo mount -o loop,ro iso/live/filesystem.squashfs root
sudo mount -t overlay overlay \
  -o lowerdir="$PWD/root",upperdir="$PWD/upper",workdir="$PWD/work" merged
(cd sources/gophpnik && CGO_ENABLED=0 go build -mod=vendor -trimpath -o ../../php53 ./cmd/php53)
(cd sources/gophpnik && go test -mod=vendor ./cmd/php53 ./internal/php)
(cd sources/llm.asm && make inference check)
# Populate packages/*.deb first if missing: bash project/scripts/download_packages.sh
sudo env QWENTAILS_BUILD="$PWD" QWENTAILS_OFFLINE=1 \
  python3 project/scripts/prepare_packages.py >logs/packages.log 2>&1
sudo env QWENTAILS_BUILD="$PWD" \
  QWENTAILS_MODEL=/path/to/qwen3-0.6b-q8.asmbin \
  QWENTAILS_OUTPUT=/path/to/QwenTails-7.18-amd64.iso \
  python3 project/scripts/build.py >logs/build.log 2>&1
sudo env QWENTAILS_BUILD="$PWD" \
  QWENTAILS_USB_OUTPUT=/path/to/QwenTails-7.18-amd64.img \
  python3 project/scripts/build_usb.py >logs/build-usb.log 2>&1
sudo umount merged root iso
```

The output parent directory must exist. Use the model filename shown above.
Do not run services inside the target filesystem. `prepare_packages.py` installs
the archived Debian packages with service startup blocked and removes generated
SSH host keys. It restores resolver/APT hooks afterwards. Omitting
`QWENTAILS_OFFLINE=1` resolves packages from the Tails snapshot plus signed Debian
trixie/security repositories; that may select newer packages. The release's
package hashes are recorded in `validation/packages.json`. GNU Screen and its
dependencies are included in this cache for offline rebuilds. Online incremental
installs use `--no-upgrade` to preserve already-installed requested packages.
The image must contain no generated identity keys or session data.
The overlay masks `systemd-ssh-generator`: installing sshd otherwise enables
its automatic AF_VSOCK/AF_UNIX listeners in addition to the configured onion
service. Stock `ssh.service` and `ssh.socket` are masked too.
`upper/` contains only the customization; the base image is mounted read-only.
Use a fresh build directory when changing the base Tails version.

`QWENTAILS_REUSE_SQUASH=1` is available only for boot-menu changes when the
filesystem payload is already current. Never use it after changing `overlay/`.

`scripts/test_boot.py` is the recorded server-specific KVM test harness. It
selects the diagnostics boot menu, starts Tails at its welcome screen, verifies
the services in the actual guest, and waits for shutdown. Its firmware and QEMU
paths match the existing `junction.dev` build environment. The portable
`run.sh`/Dockerfile are for interactive testing on other systems.

`--ram --bus usb` selects RAM diagnostics with 6 GiB guest RAM. The harness
physically disconnects the emulated boot USB after the release check, then
requires the application tests and clean shutdown to succeed. Test both BIOS
and UEFI against the new USB image. The normal four boot cases also verify that
release is refused outside RAM mode and the stock removal watchdog remains active.

RAM and network diagnostics also exercise `Blackout`: QMP injects keys and
hotplugs a USB keyboard while the guest verifies exclusive input grabs, display
power state, idle shutdown suspension and daemon-crash recovery. The display
worker is deliberately stopped for eight seconds while a new keyboard is
attached, proving that slow display checks do not interrupt input blocking. The application
suite runs while Blackout remains active; SSH restores the console afterward,
using the onion route in the network case. No extra package is required: the
implementation uses Linux evdev, GNOME's display D-Bus API and systemd inhibitors.

`python3 scripts/test_idle.py` executes the shipped idle loop with controlled
clocks. It checks normal shutdown, a fresh timeout after Blackout despite a stale
desktop idle clock, and preservation of an explicitly disabled timer.

Use a disposable writable copy so upstream first-boot disk preparation can run:

```sh
cp --reflink=auto --sparse=always QwenTails-usb-candidate.img validation/ram-removal-test.img
truncate -s 16G validation/ram-removal-test.img
QWENTAILS_TEST_ISO="$PWD/validation/ram-removal-test.img" \
  python3 project/scripts/test_boot.py --firmware bios --bus usb --ram --tag ram-bios-usb --seconds 720
QWENTAILS_TEST_ISO="$PWD/validation/ram-removal-test.img" \
  python3 project/scripts/test_boot.py --firmware uefi --bus usb --ram --tag ram-uefi-usb --seconds 720
```

`scripts/test_codex_transport.py` checks the exact bundled CLI against a local
Responses SSE fixture without real credentials. The network boot diagnostic
serves that fixture temporarily through the PHP onion service and checks an
actual Codex client exchange over Tor. These are protocol tests, not real
OpenAI model inference or account-login tests. Codex 0.153.4's API client sent
HTTP proxy traffic to a SOCKS endpoint in testing, so the Tor launcher clears
explicit proxy variables and uses Tails' existing transparent TCP/DNS routing.

The USB builder only creates a new regular file, never a physical block device.
It uses the original Tails Syslinux installer/GPT MBR and first-boot GUID, with
one FAT32 EFI system partition. Syslinux `sysappend 0x40000` and GRUB's runtime
filesystem-UUID probe enable the unchanged upstream initramfs to relocate the
backup GPT, randomize identifiers, and resize for the actual USB capacity.
Test a disposable copy expanded to 16 GiB; never boot the installation image
itself writable or ship a tested image containing generated keys.

The native storage diagnostic requires all of: the explicit serial selftest,
a QEMU `fw_cfg` phase, USB serial `QWENTAILS_TEST_ONLY`, and exactly 16 GiB disk
capacity. It calls the real Tails persistence D-Bus API, tests wrong-passphrase
rejection and persistent files/identities on a second boot. No known test
passphrase or precreated encrypted volume is written to the released USB image.

`--no-qwen` selects the without-Qwen diagnostic entry for BIOS or UEFI. It
checks that neither Qwen nor its engine runs and no process maps the weights,
while verifying the other applications and shutdown. It leaves Qwen installed
for manual use and deliberately skips inference. Revision 6 combines this mode
with both native-persistence boots; the other four boots still test Qwen
autostart and actual inference. Pass `--no-qwen` to both persistence tests when
using `scripts/results.py` to validate this revision's six-case matrix.

`scripts/test_release.sh` records the six sequential boot commands used on
`junction.dev`. Run it only in the dedicated build folder after building and
verifying the candidate images; it creates disposable test disks in `validation/`.
