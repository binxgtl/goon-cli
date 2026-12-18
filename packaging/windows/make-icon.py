#!/usr/bin/env python3
"""Rebuild studio.ico from the canonical SVG. Maintainers only: Inkscape + Pillow."""
from argparse import ArgumentParser
from pathlib import Path
from subprocess import run
from tempfile import TemporaryDirectory
from PIL import Image

HERE = Path(__file__).resolve().parent
parser = ArgumentParser(description=__doc__)
parser.add_argument("svg", nargs="?", type=Path, default=HERE.parents[1] / "desktop/web/mark.svg")
args = parser.parse_args()
with TemporaryDirectory() as temp:
    raster = Path(temp) / "icon.png"
    run(["inkscape", str(args.svg.resolve()), "--export-type=png", "--export-width=512",
         "--export-height=512", "--export-filename=" + str(raster)], check=True)
    with Image.open(raster) as icon:
        sizes = [(n, n) for n in (16, 20, 24, 32, 40, 48, 64, 128, 256)]
        icon.convert("RGBA").save(HERE / "studio.ico", sizes=sizes, format="ICO")
