#!/usr/bin/env python3
"""Convert docs/blog.md into blog.docx + blog.html for AWS China Blog submission.

The AWS China Blog Publish Guide accepts only Doc / HTML (not markdown). This
script produces both from the single markdown source. The two ```mermaid blocks
are replaced by references to pre-rendered PNGs (diagram-3 / diagram-4) plus a
short text caption, satisfying the SEO guidance against image-only core content.

The docx follows 《AWS-CN 博客撰写规范》 so the auto-conversion tool recognizes it:
  - 标题1 = 博客标题(仅一次) / 标题2 = 章节 / 标题3 = 子标题 (Word built-in styles)
  - 代码块 = 1 行 1 列灰底表格,第一行写语言名(无语言则留空)
  - 行内代码 = 灰色底纹
  - 图片描述用【】,居左,默认 600px 宽,图与文换行

Usage:
    python3 scripts/md2doc.py docs/blog.md docs/blog-submission
"""
import html
import re
import sys
from pathlib import Path

from docx import Document
from docx.shared import Pt, Inches, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

GRAY_FILL = "F2F2F2"  # 代码块/行内代码灰底


def _shade(element, fill=GRAY_FILL):
    """Apply a gray background shading to a run/cell <w:rPr>/<w:tcPr> element."""
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear")
    shd.set(qn("w:color"), "auto")
    shd.set(qn("w:fill"), fill)
    element.append(shd)

# ---- inline parsing: **bold**, `code`, [text](url) --------------------------
INLINE_RE = re.compile(r"(\*\*.+?\*\*|`[^`]+`|\[[^\]]+\]\([^)]+\))")
LINK_RE = re.compile(r"\[([^\]]+)\]\(([^)]+)\)")


def parse_inline(text):
    """Return list of tuples. kind in {plain, bold, code, link}.

    link tuples are ("link", anchor_text, url); others are (kind, text).
    """
    out = []
    for tok in INLINE_RE.split(text):
        if not tok:
            continue
        if tok.startswith("**") and tok.endswith("**"):
            out.append(("bold", tok[2:-2]))
        elif tok.startswith("`") and tok.endswith("`"):
            out.append(("code", tok[1:-1]))
        elif tok.startswith("[") and (m := LINK_RE.fullmatch(tok)):
            out.append(("link", m.group(1), m.group(2)))
        else:
            out.append(("plain", tok))
    return out


# ---- block model ------------------------------------------------------------
# Each block is a dict: {type, ...}. Types: h1 h2 h3 p ul table code mermaid hr quote
MERMAID_MAP = [
    ("diagram-3-websearch.png", "Web Search 工具:经 AgentCore Gateway 调用 Amazon 自营互联网搜索引擎、知识图谱与语义片段抽取"),
    ("diagram-4-browser.png", "Browser 工具:经 MCP 服务调用 AgentCore Browser Tool,驱动托管的隔离无头 Chrome 读取动态网页"),
]


def parse_markdown(md):
    lines = md.split("\n")
    blocks = []
    i = 0
    mermaid_idx = 0
    while i < len(lines):
        line = lines[i]
        stripped = line.strip()

        # fenced code / mermaid
        if stripped.startswith("```"):
            lang = stripped[3:].strip()
            i += 1
            buf = []
            while i < len(lines) and not lines[i].strip().startswith("```"):
                buf.append(lines[i])
                i += 1
            i += 1  # skip closing fence
            if lang == "mermaid":
                img, cap = MERMAID_MAP[mermaid_idx] if mermaid_idx < len(MERMAID_MAP) else (None, "")
                mermaid_idx += 1
                blocks.append({"type": "mermaid", "img": img, "caption": cap})
            else:
                blocks.append({"type": "code", "lang": lang, "text": "\n".join(buf)})
            continue

        # headings
        if stripped.startswith("# "):
            blocks.append({"type": "h1", "text": stripped[2:].strip()})
            i += 1
            continue
        if stripped.startswith("## "):
            blocks.append({"type": "h2", "text": stripped[3:].strip()})
            i += 1
            continue
        if stripped.startswith("### "):
            blocks.append({"type": "h3", "text": stripped[4:].strip()})
            i += 1
            continue

        # horizontal rule
        if stripped == "---":
            blocks.append({"type": "hr"})
            i += 1
            continue

        # table (line with | and next line is separator)
        if "|" in line and i + 1 < len(lines) and re.match(r"^\s*\|?[\s:|-]+\|[\s:|-]+$", lines[i + 1]):
            header = [c.strip() for c in stripped.strip("|").split("|")]
            i += 2  # skip header + separator
            rows = []
            while i < len(lines) and "|" in lines[i] and lines[i].strip():
                rows.append([c.strip() for c in lines[i].strip().strip("|").split("|")])
                i += 1
            blocks.append({"type": "table", "header": header, "rows": rows})
            continue

        # blockquote (may span multiple lines)
        if stripped.startswith(">"):
            buf = []
            while i < len(lines) and lines[i].strip().startswith(">"):
                buf.append(lines[i].strip()[1:].strip())
                i += 1
            blocks.append({"type": "quote", "text": " ".join(b for b in buf if b)})
            continue

        # unordered list
        if re.match(r"^[-*] ", stripped):
            items = []
            while i < len(lines):
                s = lines[i].strip()
                if re.match(r"^[-*] ", s):
                    items.append(s[2:].strip())
                    i += 1
                elif s and not re.match(r"^(#{1,3} |```|>|[-*] )", s) and (lines[i].startswith("  ") or lines[i].startswith("\t")):
                    # continuation line of previous item
                    items[-1] += " " + s
                    i += 1
                else:
                    break
            blocks.append({"type": "ul", "items": items})
            continue

        # blank
        if not stripped:
            i += 1
            continue

        # paragraph (gather contiguous non-empty, non-special lines)
        buf = [stripped]
        i += 1
        while i < len(lines):
            s = lines[i].strip()
            if not s or re.match(r"^(#{1,3} |```|>|[-*] |---$)", s) or "|" in lines[i]:
                break
            buf.append(s)
            i += 1
        blocks.append({"type": "p", "text": " ".join(buf)})
    return blocks


# ---- docx renderer ----------------------------------------------------------
def add_hyperlink(paragraph, anchor, url):
    """Insert a real clickable hyperlink run (python-docx has no native API)."""
    part = paragraph.part
    r_id = part.relate_to(
        url,
        "http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink",
        is_external=True,
    )
    hyperlink = OxmlElement("w:hyperlink")
    hyperlink.set(qn("r:id"), r_id)
    run = OxmlElement("w:r")
    rpr = OxmlElement("w:rPr")
    rstyle = OxmlElement("w:rStyle")
    rstyle.set(qn("w:val"), "Hyperlink")
    rpr.append(rstyle)
    run.append(rpr)
    wt = OxmlElement("w:t")
    wt.text = anchor
    run.append(wt)
    hyperlink.append(run)
    paragraph._p.append(hyperlink)


def add_runs(paragraph, text):
    """Render inline markdown. 行内代码加灰色底纹(规范 3.2);链接为可点击超链接。"""
    for item in parse_inline(text):
        kind = item[0]
        if kind == "link":
            add_hyperlink(paragraph, item[1], item[2])
            continue
        t = item[1]
        run = paragraph.add_run(t)
        if kind == "bold":
            run.bold = True
        elif kind == "code":
            run.font.name = "Consolas"
            run.font.size = Pt(10)
            rpr = run._element.get_or_add_rPr()
            _shade(rpr)


def add_code_block(doc, lang, text):
    """代码块 = 1 行 1 列灰底表格,第一行写语言名(规范 3.1.1)。"""
    tbl = doc.add_table(rows=1, cols=1)
    cell = tbl.rows[0].cells[0]
    _shade(cell._element.get_or_add_tcPr())
    cell.paragraphs[0].text = ""  # clear default empty para
    lines = []
    if lang:  # 有语言:第一行写语言名
        lines.append(lang)
    lines.extend(text.split("\n"))
    for k, line in enumerate(lines):
        p = cell.paragraphs[0] if k == 0 else cell.add_paragraph()
        run = p.add_run(line)
        run.font.name = "Consolas"
        run.font.size = Pt(9)


def render_docx(blocks, out_dir, out_path):
    doc = Document()
    style = doc.styles["Normal"]
    style.font.name = "Microsoft YaHei"
    style.font.size = Pt(11)

    for b in blocks:
        t = b["type"]
        # 规范一:标题1=博客标题(仅一次)/标题2=章节/标题3=子标题
        if t == "h1":
            doc.add_heading(b["text"], level=1)
        elif t == "h2":
            doc.add_heading(b["text"], level=2)
        elif t == "h3":
            doc.add_heading(b["text"], level=3)
        elif t == "hr":
            doc.add_paragraph().add_run().add_break()
        elif t == "p":
            add_runs(doc.add_paragraph(), b["text"])
        elif t == "quote":
            p = doc.add_paragraph(style="Intense Quote")
            add_runs(p, b["text"])
        elif t == "ul":
            for it in b["items"]:
                add_runs(doc.add_paragraph(style="List Bullet"), it)
        elif t == "code":
            add_code_block(doc, b.get("lang", ""), b["text"])
        elif t == "table":
            tbl = doc.add_table(rows=1, cols=len(b["header"]))
            tbl.style = "Light Grid Accent 1"
            for j, h in enumerate(b["header"]):
                add_runs(tbl.rows[0].cells[j].paragraphs[0], h)
            for row in b["rows"]:
                cells = tbl.add_row().cells
                for j, c in enumerate(row):
                    if j < len(cells):
                        add_runs(cells[j].paragraphs[0], c)
        elif t == "mermaid":
            # 规范六:图片居左,默认 600px 宽,图与文换行
            img_path = out_dir / b["img"] if b["img"] else None
            if img_path and img_path.exists():
                p = doc.add_paragraph()
                p.alignment = WD_ALIGN_PARAGRAPH.LEFT
                p.add_run().add_picture(str(img_path), width=Inches(6.25))  # ~600px
            # 图片描述用【】,居左(规范六)
            cap = doc.add_paragraph()
            cap.alignment = WD_ALIGN_PARAGRAPH.LEFT
            cap.add_run("【" + b["caption"] + "】")
    doc.save(str(out_path))


# ---- html renderer ----------------------------------------------------------
def inline_html(text):
    out = []
    for item in parse_inline(text):
        kind = item[0]
        if kind == "link":
            out.append(f'<a href="{html.escape(item[2])}">{html.escape(item[1])}</a>')
            continue
        esc = html.escape(item[1])
        if kind == "bold":
            out.append(f"<strong>{esc}</strong>")
        elif kind == "code":
            out.append(f'<code style="background:#f2f2f2;padding:1px 4px">{esc}</code>')
        else:
            out.append(esc)
    return "".join(out)


def render_html(blocks, out_path):
    parts = [
        "<!DOCTYPE html>",
        '<html lang="zh-CN">',
        "<head>",
        '<meta charset="utf-8">',
        "<title>利用 AWS AgentCore 快速为您的 Agent 接入联网搜索和网页浏览</title>",
        "</head>",
        "<body>",
    ]
    for b in blocks:
        t = b["type"]
        if t == "h1":
            parts.append(f"<h1>{inline_html(b['text'])}</h1>")
        elif t == "h2":
            parts.append(f"<h2>{inline_html(b['text'])}</h2>")
        elif t == "h3":
            parts.append(f"<h3>{inline_html(b['text'])}</h3>")
        elif t == "hr":
            parts.append("<hr>")
        elif t == "p":
            parts.append(f"<p>{inline_html(b['text'])}</p>")
        elif t == "quote":
            parts.append(f"<blockquote><p>{inline_html(b['text'])}</p></blockquote>")
        elif t == "ul":
            parts.append("<ul>")
            for it in b["items"]:
                parts.append(f"  <li>{inline_html(it)}</li>")
            parts.append("</ul>")
        elif t == "code":
            # 代码块第一行写语言名(规范 3.1),灰底由 <pre> 样式承载
            body = html.escape(b["text"])
            lang = b.get("lang", "")
            inner = (html.escape(lang) + "\n" + body) if lang else body
            parts.append(f'<pre style="background:#f2f2f2;padding:12px"><code>{inner}</code></pre>')
        elif t == "table":
            parts.append("<table border=\"1\" cellspacing=\"0\" cellpadding=\"6\">")
            parts.append("  <thead><tr>" + "".join(f"<th>{inline_html(h)}</th>" for h in b["header"]) + "</tr></thead>")
            parts.append("  <tbody>")
            for row in b["rows"]:
                parts.append("    <tr>" + "".join(f"<td>{inline_html(c)}</td>" for c in row) + "</tr>")
            parts.append("  </tbody>")
            parts.append("</table>")
        elif t == "mermaid":
            # 规范六:图片居左,~600px,描述用【】另起一行
            if b["img"]:
                parts.append(f'<p><img src="{b["img"]}" alt="{html.escape(b["caption"])}" width="600"></p>')
            parts.append(f'<p>【{html.escape(b["caption"])}】</p>')
    parts.append("</body>")
    parts.append("</html>")
    out_path.write_text("\n".join(parts), encoding="utf-8")


def main():
    src = Path(sys.argv[1])
    out_dir = Path(sys.argv[2])
    md = src.read_text(encoding="utf-8")
    blocks = parse_markdown(md)
    render_docx(blocks, out_dir, out_dir / "blog.docx")
    render_html(blocks, out_dir / "blog.html")
    print(f"blocks: {len(blocks)}")
    print("wrote", out_dir / "blog.docx")
    print("wrote", out_dir / "blog.html")


if __name__ == "__main__":
    main()
