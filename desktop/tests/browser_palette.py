"""Exercise the real Studio command palette on loopback (requires Python Playwright)."""

import argparse
import os
from pathlib import Path
import subprocess
import tempfile
import time
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


def check_palette(page, url, screenshot):
    origin = urlsplit(url).netloc
    requests, blocked, errors = [], [], []

    def route_request(route):
        address = urlsplit(route.request.url)
        if address.scheme != "http" or address.netloc != origin:
            blocked.append(route.request.url)
            route.abort()
        else:
            if address.path.startswith("/api/"):
                requests.append(address.path)
            route.continue_()

    page.route("**/*", route_request)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("console", lambda message: errors.append(message.text) if message.type == "error" else None)
    page.goto(url)
    trigger = page.locator('[data-action="open-palette"]')
    prompt = page.locator("#prompt")
    palette = page.locator("#command-palette")
    query = page.get_by_role("combobox")
    listbox = palette.get_by_role("listbox")
    selected = lambda: listbox.get_by_role("option", selected=True)
    expect(page.locator("#status")).to_contain_text("Sẵn sàng")
    expect(trigger).to_be_enabled()
    request_count = len(requests)

    prompt.fill("Bản nháp đang giữ")
    page.keyboard.press("Control+k")
    expect(palette).to_be_visible()
    expect(query).to_be_focused()
    expect(page.locator("#sessions .session-item")).to_have_count(1)
    assert selected().count() == 1
    original = query.get_attribute("aria-activedescendant")
    page.keyboard.press("ArrowDown")
    assert query.get_attribute("aria-activedescendant") != original
    page.keyboard.press("ArrowUp")
    assert query.get_attribute("aria-activedescendant") == original
    if screenshot:
        page.screenshot(path=str(screenshot))
    query.fill("zzzz-no-command")
    expect(palette.locator("#palette-empty")).to_be_visible()
    page.keyboard.press("Enter")
    expect(palette).to_be_visible()
    assert query.get_attribute("aria-activedescendant") is None
    query.fill("diem vao")
    expect(selected()).to_contain_text("Tìm điểm bắt đầu")
    # Signals dispatched while an IME is composing must not select an action.
    query.dispatch_event("keydown", {"key": "Enter", "isComposing": True})
    expect(palette).to_be_visible()
    assert len(requests) == request_count, requests
    page.keyboard.press("Escape")
    expect(palette).not_to_be_visible()
    expect(prompt).to_be_focused()
    expect(prompt).to_have_value("Bản nháp đang giữ")

    prompt.fill("/kiem")
    prompt.press("Enter")
    expect(query).to_have_value("/kiem")
    expect(listbox.get_by_role("option")).to_have_count(1)
    page.keyboard.press("Escape")
    expect(prompt).to_have_value("/kiem")

    # Workspace selection remains an explicit subsequent action.
    trigger.click()
    expect(query).to_be_focused()
    query.fill("open folder")
    page.keyboard.press("Enter")
    expect(page.locator("#folderInput")).to_be_focused()
    assert len(requests) == request_count, requests
    page.keyboard.press("Escape")
    expect(page.locator("#dialog")).not_to_be_visible()

    prompt.fill("/")
    prompt.press("Enter")
    expect(query).to_have_value("/")
    expect(listbox.get_by_role("option")).to_have_count(3)
    query.fill("kiem-thu")
    page.keyboard.press("Enter")
    expect(palette).not_to_be_visible()
    expect(page.locator("#thread")).to_contain_text("tests/dummy_test.go")
    expect(prompt).to_have_value("")
    assert requests[request_count:] == ["/api/run"], requests

    prompt.fill("Bản nháp phiên trước")
    page.keyboard.press("Alt+n")
    expect(page.locator("#sessions .session-item")).to_have_count(2)
    expect(prompt).to_have_value("")
    prompt.fill("Bản nháp phiên mới")
    page.set_viewport_size({"width": 390, "height": 780})
    menu = page.locator("#menu")
    menu.click()
    expect(page.locator("#newSession")).to_be_focused()
    page.keyboard.press("Control+k")
    expect(query).to_be_focused()
    query.dispatch_event("keydown", {"key": "Escape", "isComposing": True})
    expect(palette).to_be_visible()
    page.keyboard.press("Escape")
    expect(palette).not_to_be_visible()
    expect(menu).to_have_attribute("aria-expanded", "true")
    expect(page.locator("#newSession")).to_be_focused()
    page.keyboard.press("Escape")
    expect(menu).to_have_attribute("aria-expanded", "false")
    trigger.click()
    expect(palette).to_be_visible()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    bounds = palette.bounding_box()
    assert bounds and bounds["x"] >= 0 and bounds["x"] + bounds["width"] <= 390, bounds
    query.fill("tim kiem thu")
    choice = listbox.locator('[id^="palette-option-session-"]').filter(has_text="Tìm kiểm thử")
    expect(choice).to_be_visible()
    choice.click()
    expect(palette).not_to_be_visible()
    expect(prompt).to_have_value("Bản nháp phiên trước")
    expect(prompt).to_be_focused()
    expect(page.locator("#modeName")).to_have_text("Ngoại tuyến")
    trigger.click()
    palette.locator('[data-action="close-palette"]').click()
    expect(trigger).to_be_focused()
    assert requests[request_count:] == ["/api/run"], requests
    assert not blocked, blocked
    assert not errors, errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--studio", type=Path, required=True)
    parser.add_argument("--chromium", type=Path)
    parser.add_argument("--screenshot", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="studio-palette-") as tmp:
        root = Path(tmp)
        project = root / "fixture"
        tests = project / "tests"
        tests.mkdir(parents=True)
        (tests / "dummy_test.go").write_text("package fixture\n", encoding="utf-8")
        (project / "README.md").write_text("Loopback test fixture\n", encoding="utf-8")
        urlfile = root / "url"
        env = {key: os.environ[key] for key in ("PATH", "SystemRoot", "WINDIR", "LD_LIBRARY_PATH") if key in os.environ}
        env.update(
            HOME=str(root),
            USERPROFILE=str(root),
            APPDATA=str(root / "appdata"),
            LOCALAPPDATA=str(root / "appdata"),
            XDG_CONFIG_HOME=str(root / "config"),
            XDG_DATA_HOME=str(root / "data"),
        )
        proc = subprocess.Popen(
            [str(args.studio.resolve()), "--no-open", "--url-file", str(urlfile), "--workspace", str(project)],
            cwd=project,
            env=env,
        )
        try:
            url = ""
            for _ in range(120):
                if proc.poll() is not None:
                    raise RuntimeError("Studio exited before URL handshake")
                if urlfile.exists():
                    url = urlfile.read_text().strip()
                    if url.startswith("http://127.0.0.1:") and "#" in url:
                        break
                time.sleep(0.05)
            else:
                raise RuntimeError("Studio did not return a loopback URL")
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch(
                    executable_path=str(args.chromium) if args.chromium else None, headless=True, args=["--no-sandbox"]
                )
                try:
                    page = browser.new_page(viewport={"width": 1280, "height": 840}, locale="vi-VN")
                    page.set_default_timeout(7000)
                    check_palette(page, url, args.screenshot)
                finally:
                    browser.close()
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=4)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
    print("Palette smoke passed: launch/focus, matching, typing composition, local actions, draft restoration, 390px, no network or console errors")


if __name__ == "__main__":
    main()
