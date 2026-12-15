GoPHPnik vendor patch
====================

Bubble Tea v1.1.1's tea_init.go probes terminal background colors during package
initialization. Since GoPHPnik imports the editor in its ordinary CLI, that probe
can block REPL startup or consume input before gman() is called. The probe is
removed. internal/gman.Run explicitly chooses a dark background before rendering.

After refreshing dependencies with `go mod vendor`, run:

    python3 scripts/patch_vendor.py

Build/test with the vendored dependencies. No other dependency source is patched.
