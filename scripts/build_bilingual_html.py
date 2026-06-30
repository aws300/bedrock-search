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

# English figure captions (the parsed caption from blog.md is Chinese; override
# per diagram for the EN article). Keyed by the canonical diagram filename.
EN_CAPTIONS = {
    "diagram-3-websearch.png": "Web Search Tool: via the AgentCore Gateway, it calls Amazon's own web search engine, the knowledge graph, and semantic snippet extraction",
    "diagram-4-browser.png": "Browser Tool: via the MCP service, it calls the AgentCore Browser Tool, driving a managed, isolated headless Chrome to read dynamic pages",
}


# Byline shown under the title (mimics the AWS China blog byline row).
BYLINE = {
    "cn": '<p class="byline">作者:李南希、Cathy Huang · 2026 年 · 分类:技术</p>',
    "en": '<p class="byline">by Nash Li and Cathy Huang · 2026 · Category: Technical</p>',
}

# Author bio cards appended at the end of each article (AWS China blog style:
# headshot on the left, name + bio on the right). Order follows the submission
# author order: Nash Li (李南希) first, Cathy Huang second.
# Each entry: (name, bio_html, photo_filename relative to out_dir).
AUTHORS = {
    "cn": [
        ("李南希",
         "亚马逊云科技解决方案架构师,拥有超过十年的头部互联网企业研发经验,在物联网、AI/ML、低代码、iDaaS 及零信任安全等领域拥有深厚背景。现专注于车联网、Agentic AI、自动驾驶及具身智能机器人的技术咨询与落地。",
         "author-nanxili.jpg"),
        ("Cathy Huang",
         "亚马逊云科技解决方案架构师,专注于汽车行业云架构与 AI 原生应用。她支持客户在智能座舱、自动驾驶数据闭环、车云协同、AI Agent 与具身智能等方向进行技术创新与架构落地,帮助企业构建面向全球化业务的智能云平台。",
         "author-raoyih.jpg"),
    ],
    "en": [
        ("Nash Li",
         "AWS Solutions Architect with 10+ years of R&amp;D experience from top-tier Chinese internet companies. Deep expertise in IoT, AI/ML, low-code, IDaaS, and zero-trust security. Currently focused on technical consulting and implementation for connected vehicles, autonomous driving, and embodied AI robotics.",
         "author-nanxili.jpg"),
        ("Cathy Huang",
         "Solutions Architect at Amazon Web Services, specializing in cloud architecture and AI-native applications for the automotive industry. She supports customers in smart cockpit, autonomous driving data loops, vehicle-cloud collaboration, AI agents, and embodied intelligence, helping enterprises build intelligent cloud platforms for global business growth.",
         "author-raoyih.jpg"),
    ],
}


def author_section(lang, out_dir):
    heading = "关于作者" if lang == "cn" else "About the authors"
    cards = []
    for name, bio, photo in AUTHORS[lang]:
        p = out_dir / photo
        img = ""
        if p.exists():
            data = base64.b64encode(p.read_bytes()).decode()
            img = f'<img class="author-photo" src="data:image/jpeg;base64,{data}" alt="{html.escape(name)}">'
        cards.append(
            f'<div class="author">{img}'
            f'<div class="author-text"><p class="author-name">{html.escape(name)}</p>'
            f'<p class="author-bio">{bio}</p></div></div>'
        )
    return f'<hr><h2>{heading}</h2>\n' + "\n".join(cards)

# Language switch links placed under the title/byline (AWS China blog style).
# Uses classes (not ids) since it appears inside both language articles.
LANGLINKS = (
    '<div class="langlinks">'
    '<a class="btn-cn active" onclick="setLang(\'cn\')">中文版本</a>'
    '<span class="sep">|</span>'
    '<a class="btn-en" onclick="setLang(\'en\')">English Version</a>'
    '</div>'
    '<hr class="rule">'
)


def render_fragment(blocks, out_dir, lang):
    """Render parsed blocks to an HTML fragment, inlining diagram images."""
    diag = DIAGRAMS[lang]
    parts = []
    for b in blocks:
        t = b["type"]
        if t == "h1":
            parts.append(f"<h1>{md2doc.inline_html(b['text'])}</h1>")
            parts.append(BYLINE[lang])
            parts.append(LANGLINKS)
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
            # EN article uses English captions; CN article uses the parsed caption.
            caption = EN_CAPTIONS.get(b["img"], b["caption"]) if lang == "en" else b["caption"]
            cap = html.escape(caption)
            if b["img"]:
                fn = diag.get(b["img"], b["img"])
                p = out_dir / fn
                data = base64.b64encode(p.read_bytes()).decode()
                parts.append(f'<p class="fig"><img src="data:image/png;base64,{data}" alt="{cap}" width="600"></p>')
            bracket = ("[" + caption + "]") if lang == "en" else ("【" + caption + "】")
            parts.append(f'<p class="cap">{html.escape(bracket)}</p>')
    parts.append(author_section(lang, out_dir))
    return "\n".join(parts)


PAGE = """<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{title}</title>
<style>
  :root {{ --aws-orange:#ec7211; --link:#0073bb; --ink:#16191f; --muted:#687078; --line:#e9ebed; --code-bg:#f2f3f3; }}
  * {{ box-sizing:border-box; }}
  body {{ margin:0; color:var(--ink); background:#fff;
         font-family:"Amazon Ember","Segoe UI","Noto Sans CJK SC","Microsoft YaHei",Arial,sans-serif; line-height:1.7; }}
  /* AWS-style slim brand bar + breadcrumb */
  .brandbar {{ background:#232f3e; color:#fff; padding:10px 0; }}
  .brandbar .in {{ max-width:860px; margin:0 auto; padding:0 22px; font-size:15px; font-weight:700; }}
  .crumb {{ border-bottom:1px solid var(--line); background:#fafafa; }}
  .crumb .in {{ max-width:860px; margin:0 auto; padding:8px 22px; font-size:13px; color:var(--muted); }}
  .crumb a {{ color:var(--muted); text-decoration:none; }}
  main {{ max-width:860px; margin:0 auto; padding:26px 22px 80px; }}
  h1 {{ font-size:30px; line-height:1.32; margin:.1em 0 .35em; font-weight:700; }}
  .byline {{ color:var(--muted); font-size:14px; margin:.2em 0 .9em; }}
  /* language switch links, AWS style: two text links above a divider */
  .langlinks {{ font-size:15px; margin:.2em 0 .2em; }}
  .langlinks a {{ color:var(--link); text-decoration:none; cursor:pointer; }}
  .langlinks a:hover {{ text-decoration:underline; }}
  .langlinks a.active {{ color:var(--ink); font-weight:700; text-decoration:none; cursor:default; }}
  .langlinks .sep {{ color:var(--line); margin:0 10px; }}
  .rule {{ border:0; border-top:1px solid var(--line); margin:14px 0 26px; }}
  h2 {{ font-size:23px; margin:1.6em 0 .5em; padding-bottom:.2em; border-bottom:2px solid var(--line); font-weight:700; }}
  h3 {{ font-size:18px; margin:1.3em 0 .4em; font-weight:700; }}
  p, li {{ font-size:16px; }}
  a {{ color:var(--link); }}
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
  .author {{ display:flex; gap:16px; align-items:flex-start; background:#f7f8f9; border:1px solid var(--line); border-radius:8px; padding:14px 18px; margin:14px 0; }}
  .author-photo {{ width:96px; height:128px; object-fit:cover; border-radius:6px; flex:0 0 auto; }}
  .author-text {{ flex:1; }}
  .author-name {{ font-weight:700; margin:0 0 .3em; }}
  .author-bio {{ margin:0; font-size:15px; color:#3b4250; }}
  @media (max-width:520px) {{ .author {{ flex-direction:column; }} .author-photo {{ width:96px; }} }}
  hr {{ border:0; border-top:1px solid var(--line); margin:2em 0; }}
  .lang {{ display:none; }}
  .lang.active {{ display:block; }}
</style>
</head>
<body>
  <div class="brandbar"><div class="in">亚马逊云科技官方博客 / Amazon Web Services Blog</div></div>
  <div class="crumb"><div class="in"><a>首页 / Home</a> &nbsp;›&nbsp; <span class="cn-only">技术</span><span class="en-only" style="display:none">Technical</span></div></div>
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
    document.querySelectorAll('.btn-cn').forEach(function(e){{ e.classList.toggle('active', cn); }});
    document.querySelectorAll('.btn-en').forEach(function(e){{ e.classList.toggle('active', !cn); }});
    document.documentElement.lang = cn ? 'zh-CN' : 'en';
    document.querySelectorAll('.cn-only').forEach(function(e){{ e.style.display = cn ? '' : 'none'; }});
    document.querySelectorAll('.en-only').forEach(function(e){{ e.style.display = cn ? 'none' : ''; }});
    try {{ localStorage.setItem('blogLang', l); }} catch (e) {{}}
  }}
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
