#!/usr/bin/env python3
"""Exercise the shipped idle loop with a stale GNOME clock and controlled time."""
import json
from pathlib import Path
import tempfile
from types import ModuleType, SimpleNamespace
from unittest.mock import patch

source = (Path(__file__).resolve().parents[1] / 'overlay/usr/local/lib/qwentails-idle').read_text()

class EndClock(Exception):
    pass

def scenario(seconds, blackout_until):
    clock = [0]
    shutdowns = []
    class TestPath:
        def __new__(cls, name):
            assert name == '/run/qwentails-blackout/active'
            return SimpleNamespace(exists=lambda: clock[0] < blackout_until)
        @staticmethod
        def home(): return Path(folder)
    def sleep(delay):
        clock[0] += delay
        if clock[0] >= 60: raise EndClock()
    def command(args, **kwargs):
        if args[-1] == 'poweroff': shutdowns.append(clock[0])
    # GNOME still reports a long idle period after the monitor is restored.
    # Only the local policy's fresh grace period can prevent immediate shutdown.
    bus = SimpleNamespace(call_sync=lambda *a, **k: SimpleNamespace(unpack=lambda: (3_600_000,)))
    gi = ModuleType('gi')
    repository = ModuleType('gi.repository')
    repository.Gio = SimpleNamespace(bus_get_sync=lambda *a: bus,
                                    BusType=SimpleNamespace(SESSION=0),
                                    DBusCallFlags=SimpleNamespace(NONE=0))
    with tempfile.TemporaryDirectory() as folder:
        setting = Path(folder) / '.config/qwentails/idle-seconds'
        setting.parent.mkdir(parents=True)
        setting.write_text(str(seconds))
        with patch.dict('sys.modules', {'gi': gi, 'gi.repository': repository}), \
             patch('pathlib.Path', TestPath), patch('time.monotonic', lambda: clock[0]), \
             patch('time.sleep', sleep), patch('subprocess.run', command):
            try: exec(compile(source, 'qwentails-idle', 'exec'), {})
            except EndClock: pass
        assert setting.read_text() == str(seconds), 'Blackout changed the saved timeout'
    return shutdowns

assert scenario(10, 0) == [10]
assert scenario(10, 20) == [30], 'Expected shutdown ten seconds after Blackout ends'
assert scenario(0, 20) == [], 'A disabled timeout must stay disabled'
print(json.dumps({'passed': True, 'normal_timeout_seconds': 10,
                  'blackout_ends_at_seconds': 20, 'shutdown_at_seconds': 30,
                  'fresh_timeout_after_blackout': True, 'disabled_timeout_preserved': True}))
