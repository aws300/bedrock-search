#!/usr/bin/env python3
"""Build a single self-contained bilingual (中文 / English) blog HTML with a
language toggle, in the style of AWS China blog pages.

- Reuses the block parser + inline renderer from md2doc.py.
- Renders blog.md (CN) and blog.en.md (EN) into two HTML fragments.
- Inlines the architecture diagrams as base64 (CN diagrams for the CN doc,
  *.en.png for the EN doc) so the file renders anywhere with no sibling files.
- Wraps both in one HTML with a CN/EN toggle (one language visible at a time).

Usage:
    python3 scripts/build_bilingual_html.py docs/blog.md docs/blog.en.md docs/blog-submission
"""
import base64
import html
import re
import sys
from pathlib import Path

# reuse the existing parser/renderer
sys.path.insert(0, str(Path(__file__).resolve().parent))
import md2doc  # noqa: E402

# Per-language diagram image mapping (filename relative to out_dir).
DIAGRAMS = {
    "cn": {
        "diagram-3-websearch.png": "diagram-3-websearch.png",
        "diagram-4-browser.png": "diagram-4-browser.png",
    },
    "en": {
        "diagram-3-websearch.png": "diagram-3-websearch.en.png",
        "diagram-4-browser.png": "diagram-4-browser.en.png",
    },
}


def render_fragment(blocks, out_dir, lang):
    """Render parsed blocks to an HTML fragment, inlining diagram images."""
    diag = DIAGRAMS[lang]
    parts = []
    for b in blocks:
        t = b["type"]
        if t == "h1":
            parts.append(f"<h1>{md2doc.inline_html(b['text'])}</h1>")
        elif t == "h2":
            parts.append(f"<h2>{md2doc.inline_html(b['text'])}</h2>")
        elif t == "h3":
            parts.append(f"<h3>{md2doc.inline_html(b['text'])}</h3>")
        elif t == "hr":
            parts.append("<hr>")
        elif t == "p":
            parts.append(f"<p>{md2doc.inline_html(b['text'])}</p>")
        elif t == "quote":
            parts.append(f"<blockquote><p>{md2doc.inline_html(b['text'])}</p></blockquote>")
        elif t == "ul":
            parts.append("<ul>")
            for it in b["items"]:
                parts.append(f"  <li>{md2doc.inline_html(it)}</li>")
            parts.append("</ul>")
        elif t == "code":
            body = html.escape(b["text"])
            lang_name = b.get("lang", "")
            inner = (html.escape(lang_name) + "\n" + body) if lang_name else body
            parts.append(f"<pre><code>{inner}</code></pre>")
        elif t == "table":
            parts.append('<table>')
            parts.append("  <thead><tr>" + "".join(f"<th>{md2doc.inline_html(h)}</th>" for h in b["header"]) + "</tr></thead>")
            parts.append("  <tbody>")
            for row in b["rows"]:
                parts.append("    <tr>" + "".join(f"<td>{md2doc.inline_html(c)}</td>" for c in row) + "</tr>")
            parts.append("  </tbody>")
            parts.append("</table>")
        elif t == "mermaid":
            if b["img"]:
                fn = diag.get(b["img"], b["img"])
                p = out_dir / fn
                data = base64.b64encode(p.read_bytes()).decode()
                cap = html.escape(b["caption"])
                parts.append(f'<p class="fig"><img src="data:image/png;base64,{data}" alt="{cap}" width="600"></p>')
            parts.append(f'<p class="cap">【{html.escape(b["caption"])}】</p>')
    return "\n".join(parts)


PAGE = """<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{title}</title>
<style>
  :root {{ --aws-orange:#ff9900; --ink:#16191f; --muted:#5f6b7a; --line:#e6e8eb; --code-bg:#f2f3f3; }}
  * {{ box-sizing:border-box; }}
  body {{ margin:0; color:var(--ink); font-family:"Segoe UI","Noto Sans CJK SC","Microsoft YaHei",Arial,sans-serif; line-height:1.7; background:#fff; }}
  .topbar {{ position:sticky; top:0; z-index:10; display:flex; align-items:center; justify-content:space-between;
            padding:12px 20px; background:#232f3e; color:#fff; }}
  .topbar .brand {{ font-weight:700; letter-spacing:.5px; }}
  .topbar .brand span {{ color:var(--aws-orange); }}
  .toggle {{ display:inline-flex; border:1px solid var(--aws-orange); border-radius:999px; overflow:hidden; }}
  .toggle button {{ background:transparent; color:#fff; border:0; padding:6px 16px; cursor:pointer; font-size:14px; }}
  .toggle button.active {{ background:var(--aws-orange); color:#16191f; font-weight:700; }}
  main {{ max-width:820px; margin:0 auto; padding:32px 22px 80px; }}
  h1 {{ font-size:30px; line-height:1.3; margin:.2em 0 .6em; }}
  h2 {{ font-size:23px; margin:1.6em 0 .5em; padding-bottom:.2em; border-bottom:2px solid var(--line); }}
  h3 {{ font-size:18px; margin:1.3em 0 .4em; }}
  p, li {{ font-size:16px; }}
  a {{ color:#0073bb; }}
  code {{ background:var(--code-bg); padding:1px 5px; border-radius:3px; font-family:"SFMono-Regular",Consolas,Menlo,monospace; font-size:14px; }}
  pre {{ background:var(--code-bg); padding:14px 16px; border-radius:6px; overflow:auto; border:1px solid var(--line); }}
  pre code {{ background:none; padding:0; font-size:13px; line-height:1.5; }}
  table {{ border-collapse:collapse; width:100%; margin:1em 0; font-size:15px; }}
  th, td {{ border:1px solid var(--line); padding:9px 12px; text-align:left; vertical-align:top; }}
  thead th {{ background:#232f3e; color:#fff; }}
  tbody tr:nth-child(even) {{ background:#f7f8f9; }}
  blockquote {{ margin:1em 0; padding:10px 16px; background:#fff8ec; border-left:4px solid var(--aws-orange); color:#3b4250; }}
  blockquote p {{ margin:.3em 0; }}
  .fig {{ text-align:left; margin:1.2em 0 .3em; }}
  .fig img {{ max-width:100%; height:auto; }}
  .cap {{ color:var(--muted); font-size:14px; margin:.1em 0 1.4em; }}
  hr {{ border:0; border-top:1px solid var(--line); margin:2em 0; }}
  .lang {{ display:none; }}
  .lang.active {{ display:block; }}
</style>
</head>
<body>
  <div class="topbar">
    <div class="brand">AWS · Amazon Bedrock <span>AgentCore</span></div>
    <div class="toggle" role="group" aria-label="language toggle">
      <button id="btn-cn" class="active" onclick="setLang('cn')">中文</button>
      <button id="btn-en" onclick="setLang('en')">English</button>
    </div>
  </div>
  <main>
    <article id="lang-cn" class="lang active">
{cn}
    </article>
    <article id="lang-en" class="lang">
{en}
    </article>
  </main>
<script>
  function setLang(l) {{
    var cn = l === 'cn';
    document.getElementById('lang-cn').classList.toggle('active', cn);
    document.getElementById('lang-en').classList.toggle('active', !cn);
    document.getElementById('btn-cn').classList.toggle('active', cn);
    document.getElementById('btn-en').classList.toggle('active', !cn);
    document.documentElement.lang = cn ? 'zh-CN' : 'en';
    try {{ localStorage.setItem('blogLang', l); }} catch (e) {{}}
  }}
  // restore last choice, default Chinese
  try {{ var s = localStorage.getItem('blogLang'); if (s) setLang(s); }} catch (e) {{}}
</script>
</body>
</html>
"""


def main():
    cn_md = Path(sys.argv[1])
    en_md = Path(sys.argv[2])
    out_dir = Path(sys.argv[3])
    cn_blocks = md2doc.parse_markdown(cn_md.read_text(encoding="utf-8"))
    en_blocks = md2doc.parse_markdown(en_md.read_text(encoding="utf-8"))
    cn_frag = render_fragment(cn_blocks, out_dir, "cn")
    en_frag = render_fragment(en_blocks, out_dir, "en")
    title = next((b["text"] for b in cn_blocks if b["type"] == "h1"), "AWS Bedrock AgentCore")
    page = PAGE.format(title=html.escape(title), cn=cn_frag, en=en_frag)
    out = out_dir / "blog-bilingual.html"
    out.write_text(page, encoding="utf-8")
    print("wrote", out, f"({round(len(page.encode())/1024)} KB)")


if __name__ == "__main__":
    main()
