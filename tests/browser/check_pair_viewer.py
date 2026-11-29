"""Run with Python Playwright and Chromium via `python tests/browser/check_pair_viewer.py`."""

import argparse
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
from threading import Thread

from playwright.sync_api import expect, sync_playwright


SITE = Path(__file__).resolve().parents[2] / "site"


class QuietServer(SimpleHTTPRequestHandler):
    def log_message(self, *_):
        pass


def open_local(page, receipt):
    page.locator("#local-receipt").set_input_files({
        "name": "local-pairs.json", "mimeType": "application/json",
        "buffer": json.dumps(receipt).encode("utf-8"),
    })


def check(page, url):
    errors = []
    page.on("pageerror", lambda error: errors.append(error))
    page.goto(url)
    initial = page.locator("#open-example")
    paired = page.locator("#open-pair-example")
    rows = page.locator("#report-rows tr")
    expect(initial).to_have_attribute("aria-pressed", "true")
    expect(rows).to_have_count(8)
    expect(page.get_by_role("heading", name="Fixed group joins")).to_be_visible()

    initial.focus()
    page.keyboard.press("Tab")
    expect(paired).to_be_focused()
    assert paired.evaluate("el => getComputedStyle(el).outlineStyle") == "solid"
    page.keyboard.press("Enter")
    expect(paired).to_have_attribute("aria-pressed", "true")
    expect(initial).to_have_attribute("aria-pressed", "false")
    expect(paired).to_be_focused()
    expect(rows).to_have_count(5)
    expect(page.get_by_role("heading", name="Fixed group joins")).to_be_hidden()
    expect(page.locator("#release-before")).to_have_text("2024-07-02")
    expect(page.locator("#release-after")).to_have_text("2024-10-01")
    expect(page.locator("#changed-rows")).to_have_text("1")
    expect(page.locator("#changed-label")).to_have_text("Pairs with status changes")
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    assert paired.evaluate("el => getComputedStyle(el).textDecorationLine") == "underline"

    rename = rows.nth(1).get_by_role("cell")
    expect(rename.nth(1)).to_contain_text("Approved pair")
    expect(rename.nth(2)).to_contain_text("Previous symbol")
    expect(rename.nth(2)).to_contain_text("CIMIP5")
    for release in (rows.nth(2).get_by_role("cell").nth(1), rows.nth(2).get_by_role("cell").nth(2)):
        expect(release).to_contain_text("Ambiguous · ID supported")
        expect(release).to_contain_text("HGNC:4848")
        expect(release).to_contain_text("HGNC:15822")
    conflict = rows.nth(3).get_by_role("cell").nth(2)
    expect(conflict).to_contain_text("Different accession")
    expect(conflict).to_contain_text("HGNC:1100")
    expect(conflict).to_contain_text("HGNC:15822")
    expect(rows.nth(4).get_by_role("cell").nth(2)).to_contain_text("Not seen")

    filters = page.get_by_label("Show rows")
    filters.select_option("review")
    expect(rows).to_have_count(4)
    filters.select_option("changed")
    expect(rows).to_have_count(1)
    expect(rows.first).to_contain_text("C2orf50")
    filters.select_option("all")
    search = page.get_by_label("Find an identifier or row")
    search.fill("HGNC:4848")
    expect(rows).to_have_count(1)
    expect(rows.first).to_contain_text("Ambiguous · ID supported")

    requests = []
    page.on("request", lambda request: requests.append(request.url))
    receipt = json.loads((SITE / "examples/pairs.json").read_bytes())
    literal = '<strong data-untrusted-text="true">literal row label</strong>'
    receipt["rows"][0]["row_id"] = literal
    open_local(page, receipt)
    expect(page.locator("#report-source")).to_have_text("Local receipt · local-pairs.json")
    expect(rows.first).to_contain_text(literal)
    expect(rows.first.locator("[data-untrusted-text]")).to_have_count(0)
    expect(paired).to_have_attribute("aria-pressed", "false")
    assert not requests, f"Opening a local receipt made requests: {requests}"

    receipt["rows"][0]["before"]["accession"] = None
    open_local(page, receipt)
    expect(page.locator("#notice")).to_have_text("A pair is missing its status or separate lookup evidence.")
    expect(rows).to_have_count(5)
    initial.click()
    expect(initial).to_have_attribute("aria-pressed", "true")
    expect(rows).to_have_count(8)
    expect(page.get_by_role("heading", name="Fixed group joins")).to_be_visible()
    assert not errors, errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser", help="Path to an installed Chromium-family executable")
    args = parser.parse_args()
    handler = partial(QuietServer, directory=SITE)
    with ThreadingHTTPServer(("127.0.0.1", 0), handler) as server, sync_playwright() as playwright:
        thread = Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            browser = playwright.chromium.launch(executable_path=args.browser)
            url = f"http://127.0.0.1:{server.server_port}/"
            for width, forced in ((1280, "none"), (320, "active")):
                page = browser.new_page(viewport={"width": width, "height": 900}, forced_colors=forced)
                check(page, url)
                page.close()
            print(f"Chromium {browser.version}: desktop and 320px forced-colors viewer checks passed")
            browser.close()
        finally:
            server.shutdown()
            thread.join()


if __name__ == "__main__":
    main()
