#!/usr/bin/env python3
"""The open folder picks up new files on its own without interrupting playback."""
import re
import shutil
import subprocess
import time
from tui_session import Session, ROOT

folder = ROOT/'tmp/folder-watch-fixtures'
if folder.exists(): shutil.rmtree(folder)
folder.mkdir(parents=True)
(folder/'alpha.txt').write_text('alpha\n')
shutil.copyfile(ROOT/'tmp/fixtures/03-video.mp4', folder/'clip.mp4')

def decoders(s):
    rows = [line.strip().split(None, 2) for line in subprocess.check_output(['ps', '-axo', 'pid=,ppid=,command=']).decode().splitlines()]
    tree, found = {s.proc.pid}, set()
    for _ in range(5):
        tree |= {int(pid) for pid, ppid, _ in rows if int(ppid) in tree}
    for pid, _, command in rows:
        if int(pid) in tree and command.startswith('ffmpeg') and 'clip.mp4' in command and 'image2pipe' in command:
            found.add(int(pid))
    return found

def screen(s):
    return re.sub(rb'\x1b_G.*?\x1b\\', b'', bytes(s.log), flags=re.S)

s = None
try:
    s = Session('folder-watch', '--renderer=kitty', '--play', str(folder/'clip.mp4'))
    s.expect(b'[Playing]'); s.read(.5)
    before = decoders(s)
    assert before, 'no video decoder'
    (folder/'zeta-new.txt').write_text('new\n')
    deadline = time.monotonic() + 5
    while b'zeta-new.txt' not in screen(s) and time.monotonic() < deadline:
        s.read(.1)
    assert b'zeta-new.txt' in screen(s), 'new file did not appear without input'
    seen = time.monotonic() - deadline + 5
    s.read(.5)
    assert decoders(s) == before, ('playback decoder restarted', before, decoders(s))
    assert b'[Playing]' in re.sub(rb'\x1b\[[0-?]*[ -/]*[@-~]', b'', screen(s)[-6000:]), 'playback stopped'
    s.finish()
    print(f'PASS: new file listed {seen:.1f}s after it was written, with no keypress; playback kept its decoder')
finally:
    if s is not None and s.proc.poll() is None:
        s.abort()
