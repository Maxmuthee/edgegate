#!/usr/bin/env python3
"""page.py URL OUT.png [width height wait_ms]: screenshot of a web page with headless Chromium."""
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1], sys.argv[2]
w, h, wait = (int(x) for x in (sys.argv[3:6] + ["1600", "1000", "6000"][len(sys.argv[3:6]):]))
with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_page(viewport={"width": w, "height": h})
    page.goto(url, wait_until="domcontentloaded")
    page.wait_for_timeout(wait)
    page.screenshot(path=out)
    browser.close()
print("saved", out)
