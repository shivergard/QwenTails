#!/bin/bash
set -euo pipefail
B=/home/ubuntu/qwentails-build
cp --reflink=auto --sparse=always "$B/QwenTails-usb-candidate.img" "$B/validation/native-persistence-test.img"
truncate -s 16G "$B/validation/native-persistence-test.img"
QWENTAILS_TEST_ISO="$B/validation/native-persistence-test.img" python3 "$B/project/scripts/test_boot.py" --firmware bios --bus usb --no-qwen --native-persistence create --seconds 720 --tag persistent-first
QWENTAILS_TEST_ISO="$B/validation/native-persistence-test.img" python3 "$B/project/scripts/test_boot.py" --firmware uefi --bus usb --no-qwen --native-persistence unlock --seconds 720 --tag persistent-second
cp --reflink=auto --sparse=always "$B/QwenTails-usb-candidate.img" "$B/validation/ram-removal-test.img"
truncate -s 16G "$B/validation/ram-removal-test.img"
QWENTAILS_TEST_ISO="$B/validation/ram-removal-test.img" python3 "$B/project/scripts/test_boot.py" --firmware bios --bus usb --ram --seconds 720 --tag ram-bios-usb
QWENTAILS_TEST_ISO="$B/validation/ram-removal-test.img" python3 "$B/project/scripts/test_boot.py" --firmware uefi --bus usb --network --seconds 900 --tag uefi-usb-network
QWENTAILS_TEST_ISO="$B/validation/ram-removal-test.img" python3 "$B/project/scripts/test_boot.py" --firmware uefi --bus usb --ram --seconds 720 --tag ram-uefi-usb
QWENTAILS_TEST_ISO="$B/QwenTails-candidate.iso" python3 "$B/project/scripts/test_boot.py" --firmware bios --bus cdrom --seconds 720 --tag bios-cdrom
