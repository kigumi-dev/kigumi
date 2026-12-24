"""Loaders for the UCD files the unicode package is generated from.

Every loader returns a list of length 0x110000 indexed by code point, so the
generators and the verifier can compare property by property without caring how
each file spells its ranges.
"""

import os
import re

CODESPACE = 0x110000
VERSION = "18.0.0"

_LINE = re.compile(r"^([0-9A-F]+)(?:\.\.([0-9A-F]+))?\s*;\s*([^#]*?)\s*(?:#.*)?$")


def _entries(path):
    with open(path, encoding="utf-8") as f:
        for raw in f:
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            m = _LINE.match(line)
            if m is None:
                raise ValueError(f"{path}: cannot parse {line!r}")
            lo = int(m.group(1), 16)
            hi = int(m.group(2), 16) if m.group(2) else lo
            yield lo, hi, [x.strip() for x in m.group(3).split(";")]


def _fill(path, default, field=0, select=None):
    out = [default] * CODESPACE
    for lo, hi, fields in _entries(path):
        if select is not None and fields[0] != select:
            continue
        for p in range(lo, hi + 1):
            out[p] = fields[field]
    return out


def east_asian_width(ucd):
    return _fill(os.path.join(ucd, "EastAsianWidth.txt"), "N")


def general_category(ucd):
    return _fill(os.path.join(ucd, "DerivedGeneralCategory.txt"), "Cn")


def grapheme_break(ucd):
    return _fill(os.path.join(ucd, "GraphemeBreakProperty.txt"), "Other")


def extended_pictographic(ucd):
    out = [False] * CODESPACE
    for lo, hi, fields in _entries(os.path.join(ucd, "emoji-data.txt")):
        if fields[0] == "Extended_Pictographic":
            for p in range(lo, hi + 1):
                out[p] = True
    return out


def indic_conjunct_break(ucd):
    out = ["None"] * CODESPACE
    for lo, hi, fields in _entries(os.path.join(ucd, "DerivedCoreProperties.txt")):
        if fields[0] == "InCB":
            for p in range(lo, hi + 1):
                out[p] = fields[1]
    return out
