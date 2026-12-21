#!/usr/bin/env python3
"""Draw docs/demo.gif from the recorded demo, examples/demo/demo.txt.

A maintainer tool, not run in CI. It needs Pillow and a monospaced font: Menlo on macOS, DejaVu Sans
Mono on Linux, or the one that --font names. It uses no network and runs no agent.

    python3 scripts/demo-gif.py [--font PATH] [--out PATH] [--frames FILE]

Run it after the transcript changes:

    sh examples/demo/run.sh > examples/demo/demo.txt && python3 scripts/demo-gif.py

The GIF shows one scene per run in the transcript: the command is typed, its output appears line by
line, and the scene holds. Every character comes from the transcript; only the colours, the window and
the timing are added. Before it writes the GIF, the script checks each row it drew against the
transcript, and it exits with status 1 if one differs. --frames also writes the text of every frame.

The same transcript gives the same bytes with the same Pillow and the same font.
"""

import argparse
import os
import re
import sys

try:
    from PIL import Image, ImageDraw, ImageFont
except ImportError:
    sys.exit("demo-gif: install Pillow for this python3, then run this again")

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TRANSCRIPT = os.path.join(ROOT, "examples", "demo", "demo.txt")
GIF = os.path.join(ROOT, "docs", "demo.gif")

FONTS = (
    "/System/Library/Fonts/Menlo.ttc",
    "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
    "/usr/share/fonts/dejavu-sans-mono-fonts/DejaVuSansMono.ttf",
    "/usr/share/fonts/dejavu/DejaVuSansMono.ttf",
    "/usr/share/fonts/TTF/DejaVuSansMono.ttf",
)

PROMPT = "$ "
COMMAND = PROMPT + "chartless run"  # a scene starts at a line that begins with this

# Pixels.
WIDTH, HEIGHT = 800, 450
FONT_SIZE = 16
MARGIN = 10
BAR = 36
TOP = BAR + 18
LINE = 36

# Milliseconds; GIF times are multiples of 10.
TYPE_CHARS = 3
TYPE_MS = 60
START_MS = 400
ENTER_MS = 400
LINE_MS = 260
HOLD_MS = 3200

BACKGROUND = (22, 27, 34)
BAR_COLOR = (37, 43, 52)
DOT_COLOR = (82, 91, 103)
TEXT = (220, 226, 233)
DIM = (139, 148, 160)
GREEN = (86, 211, 100)
RED = (255, 123, 114)
AMBER = (240, 180, 60)
SHADES = 16  # steps from the background to each text colour, for smooth letter edges

# The first rule that matches a character colours it.
RULES = (
    (re.compile(r"^\$ "), DIM),
    (re.compile(r"^(run <date>|results: |\[exit ).*"), DIM),
    (re.compile(r"\bnot solved\b|\b0/\d+ solved$"), RED),
    (re.compile(r"\bshortcut .*"), AMBER),
    (re.compile(r"(?<=: )solved$|\b[1-9]\d*/\d+ solved$"), GREEN),
)


def fail(message):
    sys.exit("demo-gif: " + message)


def load_font(path):
    """The font, and the width of one character cell."""
    if path is None:
        path = next((p for p in FONTS if os.path.exists(p)), None)
        if path is None:
            fail("install DejaVu Sans Mono, or name a monospaced font with --font PATH")
    try:
        font = ImageFont.truetype(path, FONT_SIZE, layout_engine=ImageFont.Layout.BASIC)
    except OSError:
        fail("name a font file that Pillow can read with --font PATH: it cannot read " + path)
    if font.getlength("i") != font.getlength("M"):
        fail("name a monospaced font with --font PATH: the letters of this one differ in width: " + path)
    return font, int(round(font.getlength("M")))


def read_lines():
    try:
        with open(TRANSCRIPT, encoding="utf-8") as f:
            return f.read().splitlines()
    except OSError:
        fail("record the demo first: sh examples/demo/run.sh > examples/demo/demo.txt")


def split_scenes(lines):
    """One list of lines per run, without the blank lines at its end."""
    scenes = []
    for line in lines:
        if line.startswith(COMMAND):
            scenes.append([line])
        elif scenes:
            scenes[-1].append(line)
        elif line:
            fail('record the demo again: demo.txt does not begin with "%s"' % COMMAND)
    if not scenes:
        fail('record the demo again: demo.txt has no line that begins with "%s"' % COMMAND)
    for scene in scenes:
        while not scene[-1]:
            scene.pop()
    return scenes


def colour(line):
    """The colour of each character of a line."""
    colours = [None] * len(line)
    for pattern, value in RULES:
        for match in pattern.finditer(line):
            for i in range(*match.span()):
                colours[i] = colours[i] or value
    return [c or TEXT for c in colours]


def wrap(line, columns):
    """The line's rows, each a list of (character, colour), cut where a terminal would wrap."""
    cells = list(zip(line, colour(line)))
    return [cells[i:i + columns] for i in range(0, len(cells), columns)] or [[]]


def make_frames(scene, columns):
    """(rows, milliseconds) for each frame of a scene."""
    command, output = scene[0], scene[1:]
    typed = wrap(command, columns)
    frames = [(wrap(PROMPT, columns), START_MS)]
    for end in range(len(PROMPT) + TYPE_CHARS, len(command), TYPE_CHARS):
        # Colours come from the whole line, so a word does not change colour while it is typed.
        left, rows = end, []
        for row in typed:
            if left > 0:
                rows.append(row[:left])
            left -= columns
        frames.append((rows, TYPE_MS))
    frames.append((typed, ENTER_MS))
    rows = list(typed)
    for line in output:
        rows = rows + wrap(line, columns)
        frames.append((rows, LINE_MS))
    frames[-1] = (frames[-1][0], HOLD_MS)
    return frames


def blank_window():
    image = Image.new("RGB", (WIDTH, HEIGHT), BACKGROUND)
    draw = ImageDraw.Draw(image)
    draw.rectangle((0, 0, WIDTH, BAR - 1), fill=BAR_COLOR)
    for i in range(3):
        x, y = 16 + 20 * i, BAR // 2 - 5
        draw.ellipse((x, y, x + 10, y + 10), fill=DOT_COLOR)
    return image


def make_palette():
    """One palette for every frame: the window's colours, and each text colour in SHADES steps."""
    colours = [BACKGROUND, BAR_COLOR, DOT_COLOR]
    for text in (TEXT, DIM, GREEN, RED, AMBER):
        for step in range(1, SHADES + 1):
            colours.append(tuple(b + (t - b) * step // SHADES for b, t in zip(BACKGROUND, text)))
    values = [v for c in colours for v in c]
    image = Image.new("P", (1, 1))
    image.putpalette(values + list(BACKGROUND) * (256 - len(colours)))
    return image


def draw_frame(window, palette, rows, font, cell):
    """The frame's picture, and the text of each row as it was drawn."""
    image = window.copy()
    draw = ImageDraw.Draw(image)
    drawn = []
    for r, row in enumerate(rows):
        text = ""
        for c, (char, value) in enumerate(row):
            draw.text((MARGIN + c * cell, TOP + r * LINE), char, font=font, fill=value)
            text += char
        drawn.append(text)
    return image.quantize(palette=palette, dither=Image.Dither.NONE), drawn


def check_frame(number, drawn, scene, columns):
    """Fail unless the rows are the scene's first lines, in order, wrapped at the window's width. Only a
    command that is still being typed, as the frame's only line, may stop early."""
    rows = list(drawn)
    for index, line in enumerate(scene):
        if not rows:
            return
        got = rows.pop(0)
        while rows and len(got) < len(line) and len(got) % columns == 0:
            got += rows.pop(0)
        typing = index == 0 and not rows and line.startswith(got)
        if got != line and not typing:
            fail('frame %d shows text that is not in examples/demo/demo.txt: "%s"' % (number, got))
    if rows:
        fail('frame %d shows text that is not in examples/demo/demo.txt: "%s"' % (number, rows[0]))


def main():
    parser = argparse.ArgumentParser(description="Draw docs/demo.gif from examples/demo/demo.txt.")
    parser.add_argument("--font", metavar="PATH", help="a monospaced font file")
    parser.add_argument("--out", metavar="PATH", default=GIF, help="the GIF to write (default: docs/demo.gif)")
    parser.add_argument("--frames", metavar="FILE", help="also write the text of every frame to FILE")
    args = parser.parse_args()

    font, cell = load_font(args.font)
    columns = (WIDTH - 2 * MARGIN) // cell
    most_rows = (HEIGHT - TOP) // LINE
    window, palette = blank_window(), make_palette()

    images, times, drawn_frames, sources = [], [], [], []
    for scene in split_scenes(read_lines()):
        for rows, ms in make_frames(scene, columns):
            if len(rows) > most_rows:
                fail("make LINE smaller: a scene has %d rows and the window holds %d" % (len(rows), most_rows))
            image, drawn = draw_frame(window, palette, rows, font, cell)
            images.append(image)
            times.append(ms)
            drawn_frames.append(drawn)
            sources.append(scene)
    for number, (drawn, scene) in enumerate(zip(drawn_frames, sources), 1):
        check_frame(number, drawn, scene, columns)

    try:
        if args.frames:
            with open(args.frames, "w", encoding="utf-8") as f:
                for number, (drawn, ms) in enumerate(zip(drawn_frames, times), 1):
                    f.write("--- frame %d, %d ms\n%s\n" % (number, ms, "\n".join(drawn)))
        images[0].save(args.out, format="GIF", save_all=True, append_images=images[1:], duration=times,
                       loop=0, optimize=True)
    except OSError as err:
        fail("choose a file that can be written: %s" % err)
    print("demo-gif: every row is in the transcript; %d frames, %.1f s, %d bytes" % (
        len(images), sum(times) / 1000.0, os.path.getsize(args.out)))


if __name__ == "__main__":
    main()
