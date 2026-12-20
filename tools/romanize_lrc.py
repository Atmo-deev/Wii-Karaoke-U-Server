# Copyright (c) 2026 Atmo
# SPDX-License-Identifier: AGPL-3.0-or-later

"""Romanize a Japanese .lrc (Hepburn), keeping [mm:ss.xx] timings and [xx:] tags.

usage: python romanize_lrc.py in.lrc out.lrc      (pip install pykakasi)
"""
import re
import sys

import pykakasi

kks = pykakasi.kakasi()
time_re = re.compile(r"^((?:\[\d+:\d+(?:[.:]\d+)?\])+)(.*)$")

out = []
for line in open(sys.argv[1], encoding="utf-8-sig"):
    line = line.rstrip("\r\n")
    m = time_re.match(line.strip())
    if not m:
        out.append(line)  # [ti:], [ar:], blank...
        continue
    stamps, text = m.groups()
    words = [w["hepburn"] for w in kks.convert(text.strip()) if w["hepburn"].strip()]
    out.append(f"{stamps} {' '.join(words)}".rstrip())

open(sys.argv[2], "w", encoding="utf-8").write("\n".join(out) + "\n")
print(f"{len(out)} lines -> {sys.argv[2]}")
