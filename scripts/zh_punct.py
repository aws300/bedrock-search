#!/usr/bin/env python3
"""Convert half-width punctuation to full-width when adjacent to Chinese text.

Conservative: skips fenced code blocks and inline `code`; only converts a mark
when Chinese (CJK) is on the relevant side. Periods avoid decimals/domains.

Usage: python3 scripts/zh_punct.py <file> [--apply]   (default: dry-run count)
"""
import re
import sys

CJK = r"㐀-鿿豈-﫿"
is_cjk = lambda ch: bool(ch) and re.match(f"[{CJK}]", ch)

PAIRS = {",": "，", ";": "；", ":": "：", "!": "！", "?": "？",
         "(": "（", ")": "）"}


def normalize_parens(s):
    """Make () pairs consistent. A pair is full-width if it sits in a Chinese
    context — i.e. it wraps CJK, OR the char just before "(" / just after ")"
    is CJK (a parenthetical inside a Chinese sentence uses full-width brackets
    even when its content is English/code). Otherwise half-width. Innermost
    first, iterated so nesting resolves."""
    has_cjk = lambda t: bool(re.search(f"[{CJK}]", t))
    cjk1 = lambda c: bool(c) and bool(re.match(f"[{CJK}]", c))
    pat = re.compile(r"[(（]([^()（）]*)[)）]")
    prev = None
    while prev != s:
        prev = s
        def repl(m):
            inner = m.group(1)
            before = s[m.start() - 1] if m.start() > 0 else ""
            after = s[m.end()] if m.end() < len(s) else ""
            chinese_ctx = has_cjk(inner) or cjk1(before) or cjk1(after)
            return ("（" + inner + "）") if chinese_ctx else ("(" + inner + ")")
        s = pat.sub(repl, s)
    return s


def convert_segment(s):
    """Convert a non-code text segment."""
    s = normalize_parens(s)
    out = []
    n = len(s)
    for i, ch in enumerate(s):
        prev = s[i - 1] if i > 0 else ""
        nxt = s[i + 1] if i + 1 < n else ""
        if ch in ",;:!?":
            # convert if Chinese on either side, OR a markdown-bold/word/closing
            # bracket precedes (catches "**标题**:" before `code`, "Chrome,似乎").
            if is_cjk(prev) or is_cjk(nxt) or prev in "*`）" \
               or (re.match(r"[A-Za-z]", prev or "") and is_cjk(nxt)):
                out.append(PAIRS[ch]); continue
        elif ch == ".":
            # period: only when Chinese before AND next is not a digit/letter
            # (protects 2.34.x, v1.5, mcp.json, URLs, file ext)
            if is_cjk(prev) and not re.match(r"[0-9A-Za-z]", nxt):
                out.append("。"); continue
        out.append(ch)
    return "".join(out)


def convert_line_protecting_inline_code(line):
    # Protect `...` inline code with placeholders so paren-pairing and
    # punctuation see the whole line (a paren may wrap an inline-code span).
    spans = []

    def stash(m):
        spans.append(m.group(0))
        return f"\x00{len(spans) - 1}\x00"

    masked = re.sub(r"`[^`]*`", stash, line)
    converted = convert_segment(masked)
    return re.sub(r"\x00(\d+)\x00", lambda m: spans[int(m.group(1))], converted)


def process(text):
    lines = text.split("\n")
    out = []
    in_fence = False
    for line in lines:
        if line.lstrip().startswith("```"):
            in_fence = not in_fence
            out.append(line); continue
        if in_fence:
            out.append(line)  # never touch code
        else:
            out.append(convert_line_protecting_inline_code(line))
    return "\n".join(out)


if __name__ == "__main__":
    path = sys.argv[1]
    apply = "--apply" in sys.argv
    orig = open(path, encoding="utf-8").read()
    new = process(orig)
    changes = sum(1 for a, b in zip(orig, new) if a != b)
    print(f"{path}: {changes} chars changed")
    if apply and new != orig:
        open(path, "w", encoding="utf-8").write(new)
        print("  applied.")
