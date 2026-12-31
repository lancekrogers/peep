#!/usr/bin/env python3
"""Drive peep in real terminal emulators on a virtual display and check pixels.

Runs inside the container built from the Dockerfile beside this file. Protocol
tests prove which bytes peep sends; this proves a terminal turns them into a
picture, repairs it, and removes it. Screenshots go to /out.
"""
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

OUT = Path('/out')
WORK = Path('/tmp/pictures')
# The sampled area is judged by two numbers. "detail" is the share of pixels that
# differ from the pixel on their right: a noisy picture drawn in pixels changes
# almost everywhere, and one drawn in color cells only at cell edges. "flat" is
# the share of the most common color, which is high for text and empty panes.


def run(*args, **kwargs):
    return subprocess.run(args, check=True, capture_output=True, text=True, **kwargs).stdout


def sharp(detail, flat):
    return detail > .4 and flat < .2


def blocky(detail, flat):
    return .05 < detail < .25 and flat < .2


def text(detail, flat):
    return flat > .5


class Screen:
    """One terminal emulator on its own X display."""

    def __init__(self, name, display, command, tmux):
        self.name, self.tmux = name, tmux
        self.env = dict(os.environ, DISPLAY=f':{display}', LIBGL_ALWAYS_SOFTWARE='1', COLORTERM='truecolor', LANG='C.UTF-8')
        self.env.pop('TMUX', None)
        self.xvfb = subprocess.Popen(['Xvfb', f':{display}', '-screen', '0', '1200x800x24'], stderr=subprocess.DEVNULL)
        self.wait(lambda: Path(f'/tmp/.X11-unix/X{display}').exists(), 'Xvfb')
        self.log = open(OUT / f'{name}.log', 'w')
        # xdotool types into the focused window, so something has to focus one.
        self.manager = subprocess.Popen(['openbox'], env=self.env, stdout=self.log, stderr=self.log)
        time.sleep(.5)
        self.terminal = subprocess.Popen(command, env=self.env, stdout=self.log, stderr=self.log)

    def wait(self, ready, what, seconds=15):
        until = time.monotonic() + seconds
        while time.monotonic() < until:
            if ready():
                return
            time.sleep(.1)
        raise AssertionError(f'{self.name}: {what} did not happen')

    def keys(self, *keys):
        if self.tmux:
            self.tmux_run('send-keys', '-t', 'p:0.0', *keys)
            return
        names = {'Enter': 'Return', '?': 'question'}
        for key in keys:
            if len(key) > 1 and key not in ('Enter', 'Escape', 'Left', 'Right'):
                run('xdotool', 'type', '--delay', '8', key, env=self.env)
            else:
                run('xdotool', 'key', names.get(key, key), env=self.env)

    def tmux_run(self, *args):
        return run('tmux', '-L', self.name, *args, env=self.env)

    def shot(self, label):
        path = OUT / f'{self.name}-{label}.png'
        run('import', '-window', 'root', str(path), env=self.env)
        return path

    def wait_for_shell(self):
        """Keys typed before the shell reads them are lost."""
        ready = Path(f'/tmp/{self.name}-ready')
        for _ in range(20):
            time.sleep(1)
            self.keys(f'touch {ready}', 'Enter')
            time.sleep(.3)
            if ready.exists():
                return
        raise AssertionError(f'{self.name}: no shell')

    def measure(self, label):
        path = self.shot(label)
        width, height = 500, 260
        raw = subprocess.run(['convert', str(path), '-crop', f'{width}x{height}+560+140', '+repage', '-depth', '8', 'rgb:-'],
                             check=True, capture_output=True).stdout
        pixels = [raw[i:i + 3] for i in range(0, len(raw), 3)]
        changes = sum(pixels[i] != pixels[i + 1] for i in range(len(pixels) - 1) if (i + 1) % width)
        return changes / len(pixels), Counter(pixels).most_common(1)[0][1] / len(pixels)

    def until(self, label, wanted, seconds=12):
        until = time.monotonic() + seconds
        while True:
            detail, flat = self.measure(label)
            if wanted(detail, flat):
                print(f'{self.name:12} {label:14} {getattr(wanted, '__name__', '').strip('<>'):7} detail {detail:.2f} flat {flat:.2f}', flush=True)
                return
            if time.monotonic() > until:
                raise AssertionError(f'{self.name}: {label} is not {wanted.__name__}: detail {detail:.2f} flat {flat:.2f}')
            time.sleep(.2)

    def close(self):
        for process in (self.terminal, self.manager, self.xvfb):
            process.terminate()
            process.wait(timeout=10)


def fixtures():
    shutil.rmtree(WORK, ignore_errors=True)
    WORK.mkdir()
    # Smooth noise has a different color in nearly every pixel, so real pixels
    # give many times the colors that half-block cells can.
    run('convert', '-seed', '7', '-size', '960x600', 'plasma:tomato-steelblue', str(WORK / 'b.png'))
    run('convert', '-seed', '9', '-size', '600x900', 'plasma:gold-navy', str(WORK / 'c.png'))
    run('ffmpeg', '-v', 'error', '-f', 'lavfi', '-i', 'mandelbrot=size=640x360:rate=12', '-t', '8', '-pix_fmt', 'yuv420p', str(WORK / 'd.mp4'))
    shutil.copy('/examples/papers/bitcoin.pdf', WORK / 'e.pdf')
    (WORK / 'a-folder').mkdir()


def kitty(name, inner):
    return ['kitty', '--config', 'NONE', '-o', 'font_size=9', '-o', 'remember_window_size=no',
            '-o', 'initial_window_width=1200', '-o', 'initial_window_height=800', '-o', 'update_check_interval=0', *inner]


def xterm(*inner):
    # Its default geometry limit of 1000 pixels stays, to cover tiling.
    return ['xterm', '-ti', 'vt340', '-fa', 'DejaVu Sans Mono', '-fs', '9', '-geometry', '145x48', *(['-e', *inner] if inner else [])]


def in_tmux(name, display, renderer, terminal=kitty):
    inner = ['tmux', '-L', name, '-f', '/dev/null', 'new-session', '-s', 'p', 'sh']
    screen = Screen(name, display, kitty(name, inner) if terminal is kitty else terminal(*inner), True)
    try:
        time.sleep(1.5)
        screen.wait(lambda: subprocess.run(['tmux', '-L', name, 'list-clients'], env=screen.env, capture_output=True).stdout, 'tmux client')
        print(screen.tmux_run('list-clients', '-F', '#{client_termtype}|#{client_termname}|#{client_termfeatures}|#{client_width}x#{client_height}').strip())
        flag = '' if renderer == 'auto' else f' --renderer={renderer}'
        screen.keys(f'peep --doctor{flag}; peep --audio-output=null{flag} {WORK}/b.png', 'Enter')
        return screen
    except BaseException:
        screen.shot('failure')
        screen.close()
        raise


def artwork(screen, flags=''):
    """A picture people can judge, for the documentation."""
    screen.keys('q')
    time.sleep(.5)
    screen.keys(f'clear; peep --audio-output=null {flags} /examples/night-shift/01-images/01-moonrise.jpg', 'Enter')
    time.sleep(3)
    screen.shot('artwork')


def check_control():
    control = in_tmux('tmux-cells', 91, 'cells')
    try:
        control.until('image', blocky)
        artwork(control, '--renderer=cells')
    finally:
        control.close()


def check_kitty_in_tmux():
    screen = in_tmux('tmux-auto', 92, 'auto')
    try:
        screen.until('image', sharp)
        assert screen.tmux_run('show-options', '-pv', '-t', 'p:0.0', 'allow-passthrough').strip() == 'on'
        screen.keys('?')
        screen.until('help', text)
        screen.keys('?')
        screen.until('after-help', sharp)
        # tmux repaints the pane itself; the picture has to come back with it.
        screen.tmux_run('new-window', '-t', 'p:', 'sh')
        screen.until('other-window', text)
        screen.tmux_run('select-window', '-t', 'p:0')
        screen.until('window-back', sharp)
        screen.keys('q')
        screen.until('after-exit', text)
        assert screen.tmux_run('show-options', '-pv', '-t', 'p:0.0', 'allow-passthrough').strip() == '', 'pane option was not restored'
        screen.keys(f'clear; peep --audio-output=null {WORK}', 'Enter')
        time.sleep(1)
        screen.keys('G')
        time.sleep(2)
        screen.shot('pdf')
        screen.keys('Enter')
        time.sleep(1.5)
        screen.keys('j', 'j', 'j', 'j', 'j', 'j')
        time.sleep(1)
        screen.shot('pdf-scrolled')
        screen.keys('Escape')
        time.sleep(.5)
        screen.keys('k')
        time.sleep(1)
        screen.keys('Enter')
        time.sleep(3)
        screen.until('video', lambda detail, flat: detail > .3 and flat < .5)
        screen.tmux_run('split-window', '-h', '-t', 'p:0.0', 'sh')
        time.sleep(2)
        screen.shot('video-split')
        screen.tmux_run('kill-pane', '-t', 'p:0.1')
        time.sleep(1)
        screen.keys('s')
        for _ in range(4):
            screen.keys('k')
        time.sleep(1)
        screen.shot('folder')
        artwork(screen)
    except BaseException:
        screen.shot('failure')
        raise
    finally:
        screen.close()


def check_outside_tmux(name, display, command, renderer, shows):
    """The same walk through peep in a terminal with no multiplexer."""
    screen = Screen(name, display, command, False)
    try:
        screen.wait_for_shell()
        flags = f'--audio-output=null{renderer}'
        screen.keys(f'peep {flags} {WORK}/b.png', 'Enter')
        screen.until('image', shows)
        screen.keys('?')
        screen.until('help', text)
        screen.keys('?')
        screen.until('after-help', shows)
        # The next picture is tall and narrow: nothing of the wide one may stay.
        screen.keys('j')
        time.sleep(1.5)
        screen.until('next-image', lambda detail, flat: detail > .2 and flat > .2)
        screen.keys('G')
        time.sleep(2)
        screen.shot('pdf')
        screen.keys('Enter')
        time.sleep(1)
        screen.keys(*'jjjjjj')
        time.sleep(1.5)
        screen.shot('pdf-scrolled')
        screen.keys('Escape')
        time.sleep(.5)
        screen.keys('k')
        time.sleep(1)
        screen.keys('Enter')
        time.sleep(4)
        screen.shot('video')
        screen.keys('s')
        time.sleep(.5)
        screen.keys(*'kkkk')
        screen.until('folder', text)
        artwork(screen, renderer)
        screen.keys('q')
        time.sleep(.5)
        screen.until('after-exit', text)
    except BaseException:
        screen.shot('failure')
        raise
    finally:
        screen.close()


def check_xterm():
    check_outside_tmux('xterm', 93, xterm(), '', sharp)


def check_kitty():
    check_outside_tmux('kitty', 97, kitty('kitty', ['sh']), '', sharp)


KONSOLE = ['konsole', '--nofork', '--hide-menubar', '--hide-tabbar', '--geometry', '1200x780']


def check_konsole():
    check_outside_tmux('konsole', 94, KONSOLE, '', sharp)


def check_konsole_iterm2():
    # Konsole answers the Kitty query, so only the flag selects the iTerm2
    # protocol here. This proves the protocol, not the detection of WezTerm.
    # Konsole reads preserveAspectRatio backwards, so a picture may end a few
    # pixels before its last cell and show the previous one there.
    check_outside_tmux('konsole-it2', 96, KONSOLE, ' --renderer=iterm2', sharp)


def check_xterm_in_tmux():
    screen = in_tmux('tmux-xterm', 95, 'auto', xterm)
    try:
        screen.until('image', sharp)
        screen.keys('?')
        screen.until('help', text)
        screen.keys('?')
        screen.until('after-help', sharp)
        artwork(screen)
        title = screen.tmux_run('display-message', '-p', '-t', 'p:0.0', '#{pane_title}')
        assert 'a=q' not in title, f'a query became the pane title: {title}'
        screen.keys('q')
        time.sleep(.5)
        screen.until('after-exit', text)
    except BaseException:
        screen.shot('failure')
        raise
    finally:
        screen.close()


CHECKS = [check_control, check_kitty, check_kitty_in_tmux, check_xterm, check_konsole, check_konsole_iterm2, check_xterm_in_tmux]

if __name__ == '__main__':
    fixtures()
    # Two X servers starting together race to create this.
    Path('/tmp/.X11-unix').mkdir(mode=0o1777, exist_ok=True)
    wanted = [c for c in CHECKS if not sys.argv[1:] or c.__name__.removeprefix('check_') in sys.argv[1:]]
    # Two at a time: software rendering starves the terminals beyond that.
    with ThreadPoolExecutor(2) as pool:
        results = [(c.__name__, pool.submit(c)) for c in wanted]
    failed = [(name, r.exception()) for name, r in results if r.exception()]
    for name, error in failed:
        print('FAIL', name, error)
    if failed:
        sys.exit(1)
    print('PASS')
