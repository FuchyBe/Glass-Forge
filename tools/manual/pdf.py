#!/usr/bin/env python3
"""Print the Glass Forge manual to an A4 PDF with Playwright.

Usage: python3 tools/manual/pdf.py <url-or-file> <output.pdf>

Starts nothing itself: the app must already be running when you give a URL
(e.g. http://127.0.0.1:8722/manual/). A file path (web/manual/index.html)
also works.
"""
import pathlib
import sys

from playwright.sync_api import sync_playwright

HEAD = ('<div style="width:100%;font:7.5pt Arial,sans-serif;color:#5b6770;'
        'padding:0 15mm;display:flex;justify-content:space-between">'
        '<span>Glass Forge - User manual</span><span>{version}</span></div>')
FOOT = ('<div style="width:100%;font:7.5pt Arial,sans-serif;color:#5b6770;'
        'padding:0 15mm;display:flex;justify-content:space-between">'
        '<span>BMS Glass family - Fuchs-Be</span>'
        '<span>Page <span class="pageNumber"></span> / <span class="totalPages"></span></span></div>')


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    src, out = sys.argv[1], sys.argv[2]
    if not src.startswith(("http://", "https://", "file://")):
        src = pathlib.Path(src).resolve().as_uri()
    with sync_playwright() as p:
        b = p.chromium.launch()
        page = b.new_page()
        page.goto(src, wait_until="networkidle")
        page.emulate_media(media="print")
        # version from the page title: "Glass Forge 0.1.0-alpha.3 - User manual"
        version = page.title().replace("Glass Forge", "").split(" - ")[0].strip()
        page.pdf(path=out, format="A4", print_background=True,
                 display_header_footer=True, header_template=HEAD.replace('{version}', version), footer_template=FOOT,
                 margin={"top": "18mm", "bottom": "18mm", "left": "15mm", "right": "15mm"},
                 prefer_css_page_size=False)
        b.close()
    print("wrote", out)


if __name__ == "__main__":
    main()
