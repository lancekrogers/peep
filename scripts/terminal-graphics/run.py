#!/usr/bin/env python3
"""Drive peep in real terminal emulators on a virtual display and check pixels.

Runs inside the container built from the Dockerfile beside this file. Protocol
tests prove which bytes peep sends; this proves a terminal turns them into a
picture, repairs it, and removes it. Screenshots go to /out.
"""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

OUT = Path('/out')
WORK = Path('/tmp/pictures')
# Distinct colors in the sampled area: a picture in pixels has far more than
# SHARP, color cells far fewer than BLOCKY, and text or an empty pane under TEXT.
SHARP, BLOCKY, TEXT = 20000, 8000, 1500


def run(*args, **kwargs):
    return subprocess.run(args, check=True, capture_output=True, text=True, **kwargs).stdout


class Screen:
    """One terminal emulator on its own X display."""

    def __init__(self, name, display, command, tmux):
        self.name, self.tmux = name, tmux
        self.env = dict(os.environ, DISPLAY=f':{display}', LIBGL_ALWAYS_SOFTWARE='1', COLORTERM='truecolor', LANG='C.UTF-8')
        self.env.pop('TMUX', None)
        self.xvfb = subprocess.Popen(['Xvfb', f':{display}', '-screen', '0', '1200x800x24'], stderr=subprocess.DEVNULL)
        self.wait(lambda: Path(f'/tmp/.X11-unix/X{display}').exists(), 'Xvfb')
        self.log = open(OUT / f'{name}.log', 'w')
        self.terminal = subprocess.Popen(command, env=self.env, stdout=self.log, stderr=self.log)

    def wait(self, ready, what, seconds=15):
        until = time.monotonic() + seconds
        while time.monotonic() < until:
            if ready():
                return
            time.sleep(.1)
        raise AssertionError(f'{self.name}: {what} did not happen')

    def keys(self, *keys):
        self.tmux_run('send-keys', '-t', 'p:0.0', *keys)

    def tmux_run(self, *args):
        return run('tmux', '-L', self.name, *args, env=self.env)

    def shot(self, label):
        path = OUT / f'{self.name}-{label}.png'
        run('import', '-window', 'root', str(path), env=self.env)
        return path

    def colors(self, label):
        """Distinct colors in the middle of the preview pane."""
        path = self.shot(label)
        return int(run('convert', str(path), '-crop', '500x260+560+140', '+repage', '-format', '%k', 'info:'))

    def until(self, label, wanted, seconds=12):
        until = time.monotonic() + seconds
        while True:
            count = self.colors(label)
            if wanted(count):
                print(f'{self.name:12} {label:16} {count} colors', flush=True)
                return count
            if time.monotonic() > until:
                raise AssertionError(f'{self.name}: {label} shows {count} colors')
            time.sleep(.2)

    def close(self):
        for process in (self.terminal, self.xvfb):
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


def tmux_in_kitty(display, renderer):
    name = 'tmux-' + renderer
    screen = Screen(name, display, kitty(name, ['tmux', '-L', name, '-f', '/dev/null', 'new-session', '-s', 'p', 'sh']), True)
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


def check_tmux():
    control = tmux_in_kitty(91, 'cells')
    try:
        control.until('image', lambda n: TEXT < n < BLOCKY)
        artwork(control, '--renderer=cells')
    finally:
        control.close()
    sharp = lambda n: n > SHARP
    text = lambda n: n < TEXT
    screen = tmux_in_kitty(92, 'auto')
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
        screen.until('video', lambda n: n > 100)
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


if __name__ == '__main__':
    fixtures()
    check_tmux()
    print('PASS')
