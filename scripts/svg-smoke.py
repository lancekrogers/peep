#!/usr/bin/env python3
"""SVG preview in a PTY: picture by default, R for code, broken files, no tools, clipboard."""
import base64
import os
from pathlib import Path
import re
import struct
import sys
import tempfile
from tui_session import Session, ROOT, ARTIFACTS

SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100">\n  <title>CODE_MARKER</title>\n  %s<rect width="100" height="100" fill="#e33"/>\n</svg>\n'
MASK = '<mask id="m"><rect width="50" height="100" fill="#fff"/></mask>'

def pngs(log):
    """Every complete Kitty PNG upload, in the order peep sent them."""
    found, encoded = [], None
    for header, payload in re.findall(rb'\x1b_G([^;\x1b]*);?([^\x1b]*)\x1b\\', log):
        if b'a=t' in header: encoded = b''
        if encoded is None or b'a=p' in header or b'a=d' in header: continue
        encoded += payload
        if b'm=0' in header:
            found.append(base64.b64decode(encoded))
            encoded = None
    return found

with tempfile.TemporaryDirectory(prefix='svg-smoke-', dir=ROOT/'tmp') as temp:
    folder = Path(temp)
    art = folder/'art'; art.mkdir()
    (art/'logo.svg').write_text(SVG % '')
    (art/'masked.svg').write_text(SVG % MASK)
    (art/'broken.svg').write_text('<svg><g>BROKEN_MARKER</svg>')
    (art/'page.md').write_text('# Page\n\n![logo](logo.svg)\n\nAfter the logo.\n')
    empty = folder/'empty'; empty.mkdir()
    tools = folder/'tools'; tools.mkdir()
    clipboard = folder/'clipboard'
    helper = f'#!{sys.executable}\nimport sys\nfrom pathlib import Path\nPath({str(clipboard)!r}).write_bytes(sys.stdin.buffer.read())\n'
    for name in ('osascript', 'pbcopy', 'wl-copy'):
        (tools/name).write_text(helper); (tools/name).chmod(0o700)
    # No converter on PATH: the picture comes from peep itself.
    bare = {'PATH': str(empty)}
    desktop = {'PATH': str(tools), 'SSH_CONNECTION': '', 'SSH_TTY': '', 'WAYLAND_DISPLAY': 'peep-fixture'}
    sessions = []
    def open_peep(name, *args, env):
        sessions.append(Session('svg-'+name, *args, env_override=env))
        return sessions[-1]
    try:
        s = open_peep('native', '--renderer=kitty', str(art/'logo.svg'), env=desktop)
        s.expect(b'R view code'); s.read(1)
        picture = pngs(bytes(s.log))[-1]
        assert struct.unpack('>II', picture[16:24]) == (1600, 800), 'unexpected picture size'
        assert b'CODE_MARKER' not in s.log, 'code shown by default'
        (ARTIFACTS/'svg.png').write_bytes(picture)
        s.send(b'Y'); s.expect(b'Copied image')
        assert clipboard.read_bytes().startswith(b'\x89PNG'), 'pixels not copied'
        s.send(b'w'); s.expect(b'Exit full window')
        s.send(b'R'); s.expect(b'CODE_MARKER')
        s.send(b'Y'); s.expect(b'Copied text')
        assert clipboard.read_bytes() == (art/'logo.svg').read_bytes(), 'code changed while copying'
        s.send(b'/rect\r'); s.expect(b'Find: rect')
        before = len(pngs(bytes(s.log)))
        s.send(b'R'); s.expect(b'R view code'); s.read(.5)
        assert len(pngs(bytes(s.log))) > before, 'picture did not come back'
        s.resize(80, 24); s.read(.5); s.finish()

        s = open_peep('cells', str(art/'logo.svg'), env=bare)
        s.expect(b'R view code'); s.read(1)
        assert '▀'.encode() in s.log or '▄'.encode() in s.log, 'no cell picture'
        s.send(b'R'); s.expect(b'CODE_MARKER'); s.finish()

        s = open_peep('simplified', '--renderer=kitty', str(art/'masked.svg'), env=bare)
        s.expect(b'Simplified preview'); s.finish()

        s = open_peep('broken', '--renderer=kitty', str(art/'broken.svg'), env=bare)
        s.expect(b'BROKEN_MARKER'); assert b'invalid SVG' in s.log; s.finish()

        s = open_peep('markdown', '--renderer=kitty', str(art/'page.md'), env=bare)
        s.expect(b'After the logo'); s.read(1.5)
        assert pngs(bytes(s.log)), 'SVG in Markdown not drawn'
        s.finish()
        print('PASS: SVG picture, code toggle, search, copy, cells, simplified label, broken file, Markdown image')
    finally:
        for s in sessions:
            if s.proc.poll() is None: s.abort()
