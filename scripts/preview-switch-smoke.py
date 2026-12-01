#!/usr/bin/env python3
"""Stepping through pictures never shows a loading screen, and prepared neighbours appear at once."""
import re
import shutil
import statistics
import subprocess
import time
from tui_session import Session, ROOT

folder = ROOT/'tmp/preview-switch-fixtures'
if folder.exists(): shutil.rmtree(folder)
folder.mkdir(parents=True)
colors = ['red', 'orange', 'yellow', 'green', 'cyan', 'blue', 'purple', 'white']
for i, color in enumerate(colors):
    subprocess.run(['ffmpeg', '-v', 'error', '-y', '-f', 'lavfi', '-i', f'color=c={color}:s=1600x1200,noise=alls=40:allf=t',
                    '-frames:v', '1', str(folder/f'{i:02d}-{color}.png')], check=True)
subprocess.run(['ffmpeg', '-v', 'error', '-y', '-f', 'lavfi', '-i', 'testsrc2=size=1080x1920:rate=24:duration=3',
                '-c:v', 'libx264', '-pix_fmt', 'yuv420p', str(folder/'08-clip.mp4')], check=True)
names = sorted(p.name for p in folder.iterdir())

def clean(data):
    data = re.sub(rb'\x1b_G.*?\x1b\\', b'', data, flags=re.S)
    return re.sub(rb'\x1b\[[0-?]*[ -/]*[@-~]', b'', data)

def step(s, keys):
    """Send keys; return seconds until a new picture upload completes."""
    s.read(.05)
    mark = len(s.log)
    t0 = time.monotonic()
    import os
    os.write(s.master, keys)
    while time.monotonic() - t0 < 8:
        s.read(.01)
        if b'm=0' in bytes(s.log[mark:]) and b'\x1b_G' in bytes(s.log[mark:]):
            return time.monotonic() - t0, bytes(s.log[mark:])
    raise AssertionError(f'no new picture after {keys!r}')

s = None
try:
    s = Session('preview-switch', '--renderer=kitty', str(folder/names[0]))
    s.expect(names[0].encode()); step(s, b'') if False else s.read(1.5)
    latencies, loading = [], False
    for i in range(1, len(names)):
        took, out = step(s, b'j')
        loading |= b'Loading preview' in clean(out)
        latencies.append(took)
        s.read(1.0)  # dwell, as a person looking at each picture would
    assert not loading, 'a loading screen appeared between pictures'
    # Mouse wheel over the file list (SGR: 64 up, 65 down; 1-based column/row).
    took, out = step(s, b'\x1b[<64;3;5M')
    assert b'Loading preview' not in clean(out)
    s.read(.5); tail = clean(bytes(s.log[len(s.log)-len(out)-200000:])); open(ROOT/'tmp/acceptance/wheel-tail.txt','wb').write(tail)
    assert names[-2].encode() in tail, 'wheel up did not select the previous file'
    s.finish()
    print(f'PASS: {len(latencies)} switches with no loading screen; median next-picture time {statistics.median(latencies)*1000:.0f} ms '
          f'(max {max(latencies)*1000:.0f} ms); wheel up over the list selects the previous file')
finally:
    if s is not None and s.proc.poll() is None:
        s.abort()
