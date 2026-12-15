#!/usr/bin/env python3
"""Reapply GoPHPnik's terminal-safe Bubble Tea patch after go mod vendor."""
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
target = ROOT / 'vendor/github.com/charmbracelet/bubbletea/tea_init.go'
source = target.read_text()
marker = '// GoPHPnik: terminal initialization is deferred until gman() opens the UI.'
if marker not in source:
    if '_ = lipgloss.HasDarkBackground()' not in source:
        raise SystemExit('Bubble Tea init changed; review its terminal probe before patching')
    target.write_text('package tea\n\n' + marker + '\n'
                      '// Importing the editor must not read stdin or emit OSC/DSR probes.\n'
                      '// internal/gman.Run selects a background before rendering.\n')
print('Bubble Tea startup probe disabled.')
