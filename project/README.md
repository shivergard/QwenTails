# QwenTails 7.18

Separate custom x86-64 live ISO and USB image based on Tails 7.18 (revision 6).

## Run from RAM and remove the boot USB

Select **QwenTails in RAM (release boot USB)** in the BIOS or UEFI boot menu.
Allow extra startup time while the entire live system, including Qwen, is copied
to RAM. Use **8 GB RAM or more** for comfortable use. This mode needs several
additional GB of RAM compared with normal boot.

Start Tails without unlocking Persistent Storage, then run:

```sh
qwentails-release-usb
```

Unplug the boot stick only after **Safe to unplug the boot USB** appears.
The command verifies RAM backing, shutdown preparation, and the inactive removal
watchdog. It refuses while other disk filesystems, disk-backed swap, or encrypted mappings
are in use. Unmount other disks and lock encrypted storage before retrying.
Tails' compressed RAM swap (zram) is allowed. The RAM boot has already unmounted the boot filesystem; the command checks that
release completed and does not forcibly unmount files or power down devices.

This is a boot-time choice: it cannot convert an existing normal session to RAM.
Normal boot remains the default and still shuts down on boot-media removal.
The three-minute idle shutdown is separate; run `qwentails-timeout 0` for long
sessions. Unsaved RAM-session changes are lost on shutdown.
They do not modify the MultiQwenOS image. This is a custom derivative, not an official Tails release;
its extra applications and services have not received Tails' security review.

## Start

For a USB installation with encrypted storage, write **QwenTails-7.18-amd64.img**
to a whole USB stick of at least **8 GB** (16 GB or larger recommended). Writing
the image erases that USB; copy existing files and keys elsewhere first. The first
boot prepares the disk and expands its layout for the stick’s capacity.

Choose **QwenTails 7.18 with Qwen** (default), or
**QwenTails 7.18 without Qwen (lower RAM)** at boot. The `.iso` remains available for DVD/QEMU use,
but its hybrid ISO layout cannot create native Tails Persistent Storage.
At the normal Tails welcome screen, choose **Start Tails**. GoPHPnik opens automatically. The Qwen terminal also opens in the default mode;
the without-Qwen mode skips it. Run `qwen` manually whenever needed.
The welcome screen and Tor Connection application retain their normal network
and bridge choices. Network access is not needed for Qwen or local PHP.

The CPU must support AVX2, FMA and F16C for Qwen. Allow at least 4 GiB RAM;
8 GiB is preferable on a physical computer. The custom UEFI bootloader is
unsigned: disable Secure Boot for this image. Physical hardware and ARM Mac
emulation require separate validation; see `validation/RESULTS.json`.

## Three-minute shutdown

The default is **180 seconds without desktop keyboard/mouse activity**, starting
after session startup. A notification appears 30 seconds before shutdown. Input
cancels the countdown. Model output, PHP work, and incoming web requests do not
reset it. This is a desktop-wide policy, independent of GoPHPnik's own
`timeoutProcess()` setting. It does not count time spent at the welcome screen.

In a shell, disable it before long model jobs or hosting a website:

```sh
qwentails-timeout 0
qwentails-timeout 180   # restore the default
qwentails-timeout 600   # ten minutes
```

By default, settings, website edits, Codex sign-ins, and model conversations live
in RAM and are lost at shutdown. Native Persistent Storage saves its enabled
features and files in `~/Persistent`. SSH and onion identities also use it when
unlocked. Codex authentication and `/var/www/gophp` are not automatically persisted.
SSH activity and compilation do not reset the desktop idle timer either.

## Blackout

After setting up and testing SSH access from another machine, run in a shell:

```sh
Blackout             # same as Blackout on
Blackout status
```

This powers down the desktop displays and discards local keyboard, mouse and
touch input. Qwen, terminal applications, Tor, SSH and web services continue.
Sleep and lid-close suspend are inhibited, and the QwenTails idle shutdown timer
is paused. Blackout does not enable networking or start a model task; connect
Tor and start your work as usual first. SSH must already be running.

Restore from your SSH session (including the SSH onion service):

```sh
Blackout off
```

The configured idle timeout starts afresh on restoration. Use
`qwentails-timeout 0` if work should continue unattended afterward. There is no
local unlock key: set up your remote access before entering Blackout. Blackout
is off after reboot and does not change Persistent Storage or USB-removal
shutdown; normal boot still shuts down if its boot USB is pulled out.

The daemon releases input grabs and attempts display restoration if it exits
or fails. A failed desktop or lost SSH connection may still require a reboot.
Display power saving must be supported by GNOME and the graphics driver;
unsupported displays cause startup to fail with input restored. Additional
input devices are grabbed as they appear (there can be a short hotplug race).
This is a convenience mode, not a physical-access security lock; hardware
power buttons, firmware and privileged programs can override it. Physical
monitor/backlight behavior needs testing on your laptop.

Implementation references: [Linux input grabs](https://docs.kernel.org/driver-api/input.html)
and [Mutter display power API](https://browse.dgit.debian.org/mutter.git/tree/data/dbus-interfaces/org.gnome.Mutter.DisplayConfig.xml).

## GNU Screen

GNU Screen is preinstalled and works offline as the normal `amnesia` user:

```sh
screen -S work
# Press Ctrl-A, then D to detach.
screen -ls
screen -r work
```

Screen keeps programs running when you detach or disconnect SSH. It does not
preserve running sessions across shutdown. The desktop idle shutdown still
applies; run `qwentails-timeout 0` before long unattended jobs.

## Go, Rust, and Codex

The ISO includes **Go 1.27.4**, **Rust/Cargo 1.99.0**, GCC and libc development
files. Go and Rust standard-library programs compile offline. External modules
and crates still need downloads or your own vendored sources.

```sh
go version
rustc --version
cargo --version
codex --version          # 0.153.4, matching the CLI used to build this release
codex                   # Tor mode
codex-clearnet          # direct Internet mode, explicitly announced
```

Codex is the online CLI, not an embedded copy of OpenAI's model. Sign in with
your own ChatGPT account or API key. Tor exits may be rejected by the sign-in
service; use the clearnet mode if that happens. There is no automatic fallback
from Tor to clearnet. Each mode has a separate authentication/configuration
directory under `~/.local/share/qwentails/`. No builder credentials are included.

For headless login, use `codex login --device-auth` (or the same arguments to
`codex-clearnet`). API-key login uses stdin:

```sh
printenv OPENAI_API_KEY | codex login --with-api-key
```

Tor mode uses Tails' transparent TCP and DNS routing for Codex and its child
commands. Explicit proxy variables are cleared because this Codex version's API
transport does not speak SOCKS correctly. Clearnet mode enters Tails' existing `clearnet` network namespace and
uses the network's DNS in a private mount namespace. Codex and its commands run
as `amnesia`, not root. Clearnet exposes the direct connection to remote services;
choosing the same account in both modes links those sessions. Other applications'
network routing is unchanged. `codex --qwentails-network-check` and
`codex-clearnet --qwentails-network-check` query Tor Project's route check.

See the official [Codex CLI](https://learn.chatgpt.com/docs/codex/cli) and
[authentication documentation](https://learn.chatgpt.com/docs/auth).

## SSH onion service and persistent identities

After starting Tails and connecting Tor:

```sh
qwentails-ssh-info
```

SSH runs on `127.0.0.1:2222`, exposed through its separate onion address on port
22. Login is `amnesia`, public-key only. There is no LAN SSH listener, password
login, root login, forwarding, or shared private key baked into the image.
SFTP is available. Remote login gives access to the live user's files and tools.

With the **USB `.img`**, open **Apps → Tails → Persistent Storage**, choose a
passphrase, and create the encrypted storage. Disable the idle shutdown first
with `qwentails-timeout 0` while setting it up. Save files and projects in
`~/Persistent`; enable other features in the Persistent Storage app as needed.
On later boots, unlock it at the welcome screen before choosing **Start Tails**.
The normal Tails LUKS2/Argon2id encryption and passphrase workflow is retained.

QwenTails uses the unlocked encrypted store for SSH host keys, HTTP/SSH onion
identities, and `authorized_keys`. Creating storage preserves the current RAM
identities; subsequent unlocks load the stored identities. Without unlocking,
the session generates fresh RAM identities. Unlocking takes priority over an
attached legacy identity volume.

The earlier **ext4 volume labeled `QWENTAILS_DATA`** remains supported as an
unencrypted identity-only fallback, including when booting the ISO. Attach it
before boot. It uses a root-owned `qwentails-keys/` directory, mounted with
`nodev,nosuid,noexec`. No attached disk is formatted automatically. Duplicate
labels, a wrong filesystem, or invalid stored keys fail the identity service.
Native encrypted storage is created only after you explicitly request it and
choose a passphrase in the Persistent Storage app.

If no `authorized_keys` file is supplied, boot generates a unique client key.
Copy `/run/qwentails/ssh-client-key` locally to the client computer; it is readable
only by `amnesia` and root. Keep that copy private. Alternatively, replace the
generated login identity with your own **public** key:

```sh
qwentails-ssh-authorize < my-laptop.pub
```

This revokes the generated key and stores your public key on the selected boot
store. With Tor running on your client computer and an OpenBSD-compatible `nc`:

```sh
chmod 600 ./qwentails-client-key
ssh -i ./qwentails-client-key \
  -o 'ProxyCommand=nc -X 5 -x 127.0.0.1:9050 %h %p' \
  amnesia@THE_SSH_ADDRESS.onion
```

Verify the host fingerprint against the machine's local
`qwentails-ssh-info` output. The private key directory is root-only. Before a long
remote session, run `qwentails-timeout 0` locally or over SSH.

## Updates

Automatic upstream Tails upgrade and security-bulletin checks, plus APT periodic
updates, are disabled. The upstream **Check for Upgrades** button displays the
QwenTails policy instead of launching the Tails upgrader. Manual APT commands
remain available.

```sh
qwentails-updates
```

The future update location is **https://qwntails.dosje.in**. This build
has no updater or signing trust configured for that site and does not contact it
automatically. Do not apply an upstream Tails image upgrade to this derivative:
it would replace the added applications and services.

## PHP terminal and website

The bundled `php53` comes from `~/tmp/php5.3` (GoPHPnik 0.15.0 source snapshot).
It is a PHP language subset, not a complete PHP 5.3 distribution. Use `:quit` to
leave its automatically started REPL and reach a shell. `gman();` opens its editor.

```sh
php53 -r 'echo 6 * 7;'
php53 repl
curl --noproxy '*' http://127.0.0.1:8080/
```

Put `.php` files in **`/var/www/gophp`**. The `qwentails-web.service` background
service interprets them on each request, with no restart needed. `index.php`
prints a Hello World page and computes `6 * 7 = 42`. The listener is localhost
only; it does not expose a LAN port. The interpreter and model run as `amnesia`.

Tor exposes virtual port 80 of a v3 onion service to `127.0.0.1:8080`. After
connecting Tor using Tails' normal connection dialog, find the address with:

```sh
cat /run/qwentails/onion.txt
```

Open `http://THE_ADDRESS.onion/` in Tor Browser. A generated address does not by
itself prove Tor has connected or that the onion descriptor has propagated.
Keys are generated at boot through `ADD_ONION` and stored in the selected RAM
or persistent identity directory. They are never baked into the ISO.
The website is readable by anyone who learns the address; no client
authentication is configured. Only place PHP code you intend to run in its folder.

## Offline Qwen

```sh
qwen
qwen 'Explain this PHP loop briefly.'
```

The **without Qwen** boot choice adds `qwentails.no-qwen` for that boot only.
It keeps the model on the boot disk and starts no Qwen process. Both choices
already load model weights only when a question is submitted, so idle RAM
savings are the Qwen terminal/Python overhead, not the full model size.
Avoid the separate **in RAM** option when minimizing memory: that option copies
the live medium to RAM. Other services and the 180-second idle shutdown still run.

This is Qwen3-0.6B, Q8 weights, using the existing `llm.asm` Linux engine.
No inference server, API key, or network download is used. Responses stream to
the terminal. `/clear` resets conversation; `/quit` exits. This assistant
explains commands but does not execute them or access the web service.

The wrapper preserves its base instructions and extractively compacts older
conversation before the 2,048-token context is filled. A conservative 1,600-byte
UTF-8 prompt budget bounds tokenizer usage; answers allow 128 generated tokens.
An individual question over 950 bytes is shortened with a visible notice.
Compaction keeps recent excerpts, not a model-generated semantic summary.

## Test with QEMU

Install QEMU and run `./run.sh` beside the ISO. `./run.sh uefi` also requires
OVMF (or set `OVMF_CODE` and `OVMF_VARS` to its firmware paths). On ARM macOS:

```sh
docker build -t qwentails-test .
docker run --rm -it -p 127.0.0.1:5900:5900 \
  -v "$PWD:/images" qwentails-test
```

Open a VNC client at `localhost:5900`. Docker uses x86-64 emulation with
`-accel tcg -cpu max`; inference is substantially slower than native x86-64.
Disable the idle shutdown after login for such tests. Docker/QEMU do not turn
this x86-64 ISO into a native ARM Mac OS.
The launcher provides a NAT network adapter for Tor. Use `QEMU_NET=none ./run.sh`
for an entirely offline VM.

Use the **`.img` for physical USB installations and encrypted persistence**.
The `.iso` is hybrid and still boots via USB, but its ISO9660 layout cannot create
native Persistent Storage. Both use an unsigned custom UEFI loader.

For persistent QEMU testing, make a writable copy of the USB image and expand it
before first boot (the released image is a compact installation image):

```sh
cp QwenTails-7.18-amd64.img working.img
truncate -s 16G working.img
QWENTAILS_USB=working.img ./run.sh uefi
```

On macOS without `truncate`, use `qemu-img resize -f raw working.img 16G`.
For Docker, pass `-e QWENTAILS_USB=working.img` in addition to the volume mount.
Keep `working.img` between runs; it contains your encrypted persistent storage.

## Build materials and verification

`scripts/build.py` constructs the filesystem and boot menus. `overlay/` contains
the exact added services and programs. The build-materials archive's `sources/`
directory contains GoPHPnik and llm.asm sources including vendored dependencies
and licenses. `toolchains/` contains the exact Go, Rust, and Codex installation
inputs; `packages/` contains the added Debian packages. The original
Tails and model provenance is in `PROVENANCE.json`. Checksums cover the final
ISO, USB image, and build-materials archive.

The opt-in **QwenTails diagnostics (serial)** boot entry runs PHP execution,
dynamic PHP-file serving, actual Qwen inference, Go/Rust compilation, offline
Cargo builds, Screen detach/reattach as the desktop user, Codex version, local SSH login, service, and terminal-startup
checks, reporting to COM1. It makes no external network connections. The default
entry does not run diagnostics. `scripts/test_boot.py` additionally waits for a
real idle power-off in QEMU and retains evidence.

The separate **QwenTails onion network test** entry explicitly connects Tor,
temporarily disables idle shutdown, fetches the PHP page through its onion
address, checks Tor/clearnet routes, completes a mocked Codex Responses exchange
through the onion service, logs in through the SSH onion, and powers
off on success. Use it only when you want a live network
test. The normal entry retains the interactive Tor Connection workflow.
SSH login diagnostics use the generated test client key. Run them with a fresh
RAM-only session or a disposable test volume, rather than a volume configured
with only your own authorized public key.

References: [Tails 7.18 release](https://blog.torproject.org/new-release-tails-7_18/)
and [Tor onion-service configuration](https://community.torproject.org/onion-services/setup/).
The ephemeral service uses Tor's [ADD_ONION control API](https://spec.torproject.org/control-spec/commands.html#add_onion).

The native encrypted-storage test additionally boots a disposable writable USB
image twice, calls the normal Tails storage service to create/unlock it, rejects
an incorrect passphrase, and verifies that a saved file and the SSH/onion
identities survive reboot. In revision 6 these BIOS and UEFI boots use the
without-Qwen diagnostics: they verify no Qwen process or mapped weights and
skip inference. The other four boot checks exercise Qwen normally.
The released `.img` remains a fresh installation
image without test data or precreated encrypted storage.
