#!/usr/bin/env python3
"""One-shot QMP keyboard/screenshot helper for a manually controlled test VM."""
import json
import socket
import sys
import time
s = socket.socket(socket.AF_UNIX); s.settimeout(15); s.connect(sys.argv[1])
f = s.makefile('rwb', buffering=0); f.readline()
def call(name, args=None):
    f.write((json.dumps({'execute': name, 'arguments': args or {}}) + '\n').encode())
    while True:
        value = json.loads(f.readline())
        if 'error' in value: raise RuntimeError(value)
        if 'return' in value: return value['return']
call('qmp_capabilities')
def keys(names):
    call('send-key', {'keys': [{'type': 'qcode', 'data': n} for n in names], 'hold-time': 30})
    time.sleep(.07)
if sys.argv[2] == 'keys': keys(sys.argv[3:])
elif sys.argv[2] == 'screen': call('screendump', {'filename': sys.argv[3]})
elif sys.argv[2] == 'quit': call('quit')
elif sys.argv[2] == 'text':
    chars = {' ':['spc'], '\n':['ret'], '/':['slash'], '.':['dot'], '-':['minus'],
             '_':['shift','minus'], '=':['equal'], ':':['shift','semicolon'],
             ';':['semicolon'], '"':['shift','apostrophe'], "'":['apostrophe'],
             '|':['shift','backslash'], '>':['shift','dot'], '<':['shift','comma'],
             '$':['shift','4'], '(':['shift','9'], ')':['shift','0'],
             '{':['shift','bracket_left'], '}':['shift','bracket_right'],
             '[':['bracket_left'], ']':['bracket_right'], '*':['shift','8'],
             ',':['comma'], '+':['shift','equal'], '!':['shift','1'],
             '?':['shift','slash'], '@':['shift','2'], '#':['shift','3'],
             '%':['shift','5'], '&':['shift','7'], '\\':['backslash']}
    for c in sys.argv[3]: keys(chars.get(c, ['shift', c.lower()] if c.isupper() else [c]))
f.close(); s.close()
