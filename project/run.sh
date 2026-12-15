#!/bin/bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
iso=${QWENTAILS_ISO:-QwenTails-7.18-amd64.iso}
qemu=${QEMU:-qemu-system-x86_64}
args=(-m "${QEMU_RAM:-4G}" -smp 2 -accel tcg -cpu max
      -device qemu-xhci,id=xhci -vga std -serial mon:stdio)
if [[ -n ${QWENTAILS_USB:-} ]]; then
    [[ -f $QWENTAILS_USB ]] || { echo 'QWENTAILS_USB must name a regular working image file.' >&2; exit 1; }
    [[ $(wc -c < "$QWENTAILS_USB") -ge 7549747200 ]] || {
        echo 'Expand a working copy to at least 8 GB before booting, for example: truncate -s 16G working.img' >&2; exit 1;
    }
    args+=(-drive "file=$QWENTAILS_USB,format=raw,if=none,id=stick"
           -device usb-storage,bus=xhci.0,drive=stick,removable=on,bootindex=1)
else
    args+=(-cdrom "$iso" -boot d)
fi
if [[ ${QEMU_NET:-user} == none ]]; then
    args+=(-nic none)
else
    # Network boot is unused; do not require a separate PXE option-ROM package.
    args+=(-netdev user,id=net0 -device e1000,netdev=net0,romfile=)
fi
if [[ ${1:-bios} == uefi ]]; then
    code=${OVMF_CODE:-/usr/share/OVMF/OVMF_CODE_4M.fd}
    vars=${OVMF_VARS:-/usr/share/OVMF/OVMF_VARS_4M.fd}
    temp=$(mktemp -d)
    trap 'rm -rf -- "$temp"' EXIT
    cp -- "$vars" "$temp/vars.fd"
    args+=(-drive "if=pflash,format=raw,readonly=on,file=$code"
           -drive "if=pflash,format=raw,file=$temp/vars.fd")
fi
if [[ -n ${QEMU_VNC:-} ]]; then args+=(-display none -vnc "$QEMU_VNC"); fi
"$qemu" "${args[@]}"
