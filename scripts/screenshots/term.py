#!/usr/bin/env python3
"""Runs commands in a real xterm on the X display ($DISPLAY, e.g. Xvfb) and saves a PNG of it.

    term.py OUT.png CMDS [--setup FILE] [--cols 110] [--rows 40] [--cwd DIR] [--timeout 900]

CMDS holds commands separated by blank lines. Each is printed after a prompt, as if typed,
then really run. --setup is sourced first and not shown (exports, signing in).
"""
import argparse
import os
import shlex
import subprocess
import sys
import tempfile
import time
import uuid

from PIL import Image

BG = "#1d1f21"
PALETTE = ["#1d1f21", "#cc6666", "#b5bd68", "#f0c674", "#81a2be", "#b294bb", "#8abeb7", "#c5c8c6",
           "#969896", "#d54e53", "#b9ca4a", "#e7c547", "#7aa6da", "#c397d8", "#70c0b1", "#eaeaea"]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("out")
    ap.add_argument("cmds")
    ap.add_argument("--setup")
    ap.add_argument("--cols", type=int, default=110)
    ap.add_argument("--rows", type=int, default=40)
    ap.add_argument("--cwd", default=os.getcwd())
    ap.add_argument("--prompt-dir", default=None, help="directory name shown in the prompt")
    ap.add_argument("--timeout", type=int, default=900)
    a = ap.parse_args()

    work = tempfile.mkdtemp()
    tag = uuid.uuid4().hex[:8]
    done = os.path.join(work, "done")
    title = f"shot-{tag}"
    shown = a.prompt_dir or os.path.basename(os.path.abspath(a.cwd))
    prompt = f"\\033[1;32mamina@storefront\\033[0m:\\033[1;34m~/{shown}\\033[0m$ "

    cmds = [c.strip("\n") for c in open(a.cmds).read().split("\n\n") if c.strip()]
    lines = ["#!/usr/bin/env bash", f"cd {shlex.quote(os.path.abspath(a.cwd))}"]
    if a.setup:
        lines.append(f"source {shlex.quote(os.path.abspath(a.setup))} >/dev/null 2>&1")
    lines.append("clear")
    for i, c in enumerate(cmds):
        if i:
            lines.append("echo")
        first, *rest = c.split("\n")
        lines.append(f"printf '{prompt}%s\\n' {shlex.quote(first)}")
        for more in rest:
            lines.append(f"printf '> %s\\n' {shlex.quote(more)}")
        lines.append(c)
    lines += ["echo", f"printf '{prompt}'", f"touch {shlex.quote(done)}", "sleep 3600"]
    script = os.path.join(work, "run.sh")
    open(script, "w").write("\n".join(lines) + "\n")

    xrm = [f"XTerm*color{i}: {c}" for i, c in enumerate(PALETTE)]
    args = ["xterm", "-T", title, "-geometry", f"{a.cols}x{a.rows}+0+0", "-fa", "DejaVu Sans Mono",
            "-fs", "11", "-bg", BG, "-fg", "#c5c8c6", "-b", "14", "+sb", "-bw", "0"]
    for r in xrm:
        args += ["-xrm", r]
    term = subprocess.Popen(args + ["-e", "bash", script])

    deadline = time.time() + a.timeout
    while not os.path.exists(done):
        if time.time() > deadline or term.poll() is not None:
            term.kill()
            sys.exit(f"{a.out}: commands did not finish")
        time.sleep(0.5)
    time.sleep(1)

    xwd = os.path.join(work, "shot.xwd")
    subprocess.run(["xwd", "-name", title, "-out", xwd], check=True)
    subprocess.run(["convert", xwd, a.out], check=True)
    term.kill()
    crop(a.out)
    print(f"saved {a.out} {Image.open(a.out).size}")


def crop(path, pad=14):
    """Drop the empty rows below the last line of text."""
    img = Image.open(path).convert("RGB")
    w, h = img.size
    px = img.load()
    bg = px[w // 2, h - 4]
    last = 0
    for y in range(h - 1, 0, -1):
        if any(sum(abs(p - q) for p, q in zip(px[x, y], bg)) > 60 for x in range(0, w, 2)):
            last = y
            break
    img.crop((0, 0, w, min(h, last + pad))).save(path, optimize=True)


if __name__ == "__main__":
    main()
