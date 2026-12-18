"""Run a real browser against the built launcher. Requires Python Playwright.

  python tests/browser_smoke.py --studio /abs/goon-studio --chromium /abs/headless-shell
  Optional: --cli /abs/scoped-goon --screenshots /tmp/goon-previews
No real keys/providers. Synthetic HTTP server is on loopback only.
"""
import argparse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import tempfile
import threading
import time

def main():
    from playwright.sync_api import expect, sync_playwright
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--studio", type=Path, required=True)
    parser.add_argument("--chromium", type=Path)
    parser.add_argument("--cli", type=Path)
    parser.add_argument("--screenshots", type=Path)
    opts = parser.parse_args()
    fixture_opened, stop_upstream = threading.Event(), threading.Event()
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args): pass
        def do_POST(self):
            if self.path != "/v1/chat/completions":
                self.send_error(404); return
            msg = self.rfile.read(int(self.headers["Content-Length"])).decode()
            assert "STUDIO_SCOPE_CANARY" not in msg
            delayed = "WAIT_FOR_STOP" in msg
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            def chunk(content, reason=None):
                self.wfile.write(("data: "+json.dumps({"id":"local-fixture","choices":[{"index":0,"delta":{"content":content},"finish_reason":reason}]})+"\n\n").encode()); self.wfile.flush()
            try:
                chunk("Đang xử lý" if delayed else "Đã kết nối fixture cục bộ.")
                if delayed:
                    fixture_opened.set()
                    stop_upstream.wait(12)
                chunk("", "stop")
                self.wfile.write(b"data: [DONE]\n\n")
            except (BrokenPipeError, ConnectionResetError):
                pass
    upstream=ThreadingHTTPServer(("127.0.0.1",0), Handler)
    threading.Thread(target=upstream.serve_forever,daemon=True).start()
    try:
      with tempfile.TemporaryDirectory() as td:
        root=Path(td);proj=root/"sample-project";(proj/"src").mkdir(parents=True);(proj/"tests").mkdir()
        (proj/"README.md").write_text("STUDIO_SCOPE_CANARY",encoding="utf-8")
        (proj/"src"/"main.rs").write_text("fn main() {}",encoding="utf-8")
        (proj/"tests"/"fixture_test.go").write_text("test fixture",encoding="utf-8")
        env={**os.environ,"GOON_BASE_URL":f"http://127.0.0.1:{upstream.server_port}/v1","GOON_MODEL":"studio-fixture","GOON_PROVIDER":"openai-compatible","GOON_KEY_ENV":"GOON_STUDIO_TEST_KEY","GOON_API_KEY":"not-a-real-key","XDG_CONFIG_HOME":str(root/"private-config"),"XDG_DATA_HOME":str(root/"private-data")}
        args=[str(opts.studio.resolve()),"--no-open","--url-file",str(root/"url")]
        if opts.cli: args+=["--cli",str(opts.cli.resolve())]
        proc=subprocess.Popen(args,cwd=root,env=env)
        try:
          for _ in range(100):
            if (root/"url").exists():break
            if proc.poll() is not None:raise RuntimeError("launcher exited early")
            time.sleep(.05)
          url=(root/"url").read_text().strip()
          with sync_playwright() as pw:
            browser=pw.chromium.launch(executable_path=str(opts.chromium) if opts.chromium else None,
                                       headless=True,args=["--no-sandbox"])
            page=browser.new_page(viewport={"width":1280,"height":840},device_scale_factor=1,locale="vi-VN")
            errors=[];page.on("pageerror",lambda error:errors.append(str(error)))
            csp=[];page.on("console",lambda msg:csp.append(msg.text) if msg.type=="error" and "Content Security Policy" in msg.text else None)
            page.set_default_timeout(10000)
            page.goto(url)
            try:
                expect(page.locator("#version")).not_to_have_text("")
            except AssertionError as err:
                raise AssertionError(f"Studio did not initialize: page errors={errors!r}, CSP={csp!r}, status={page.locator('#status').text_content()!r}") from err
            page.locator("#workspace").click()
            page.get_by_label("Đường dẫn tuyệt đối").fill(str(proj))
            page.get_by_role("button",name="Mở thư mục",exact=True).click()
            page.get_by_role("button",name="sample-project").wait_for()
            def shot(name):
                if opts.screenshots:
                    opts.screenshots.mkdir(parents=True,exist_ok=True)
                    page.screenshot(path=str(opts.screenshots / (name+".png")))
            shot("studio-desktop")
            page.get_by_role("button",name="Tổng quan dự án").click()
            page.get_by_text("Đã thấy 3 tệp và 2 thư mục con",exact=False).wait_for()
            assert page.locator("#thread").inner_text().count("STUDIO_SCOPE_CANARY")==0
            with page.expect_download() as dl:
                page.get_by_role("button",name="Lưu bản chép .txt").click()
            path=dl.value.path()
            assert path and "Rust" in Path(path).read_text(encoding="utf-8")
            # The command palette has its own keyboard/filter coverage; close it
            # and check the separate shortcut for starting a local session.
            page.keyboard.press("Control+k")
            page.locator("#command-palette[open]").wait_for()
            page.keyboard.press("Escape")
            page.keyboard.press("Alt+n")
            assert page.locator("#sessions .session-item").count()==2
            page.locator("#prompt").fill("/diem-vao")
            page.locator("#prompt").press("Enter")
            page.locator("#thread").get_by_text("src/main.rs",exact=True).wait_for()
            page.get_by_role("button",name="Đổi giao diện").click()
            assert page.locator("html").get_attribute("data-theme")=="dark"
            shot("studio-transcript-dark")
            page.locator("#newSession").click()
            page.locator("#prompt").fill("some free-form question")
            page.locator("#prompt").press("Enter")
            page.locator("#command-palette[open]").wait_for()
            page.keyboard.press("Escape")
            if opts.cli:
                page.locator("#mode").click()
                page.get_by_text(f"http://127.0.0.1:{upstream.server_port}",exact=True).wait_for()
                page.get_by_role("button",name="Dùng API chỉ đọc").click()
                page.locator("#prompt").fill("A fixture-only connection check")
                page.locator("#prompt").press("Enter")
                page.locator("#thread .msg-body p").filter(has_text="Đã kết nối fixture cục bộ.").wait_for()
                page.get_by_role("button",name="Sao chép",exact=True).wait_for()
                page.locator("#prompt").fill("WAIT_FOR_STOP")
                page.locator("#prompt").press("Enter")
                assert fixture_opened.wait(15)
                page.get_by_role("button",name="Dừng phản hồi").click()
                page.locator("#thread").get_by_text("Đã dừng theo yêu cầu.").wait_for()
                stop_upstream.set()
                page.locator("#mode").click()
                page.get_by_role("button",name="Dùng ngoại tuyến").click()
                page.locator("#prompt").fill("/kiem-thu")
                page.locator("#prompt").press("Enter")
                page.locator("#thread").get_by_text("tests/fixture_test.go",exact=True).wait_for()
            page.set_viewport_size({"width":390,"height":844})
            page.get_by_role("button",name="Mở thanh bên").click()
            page.locator("#theme").click()
            page.locator("#newSession").click()
            page.locator("#welcome h1").wait_for()
            assert page.evaluate("document.documentElement.scrollWidth<=window.innerWidth")
            shot("studio-mobile")
            assert not errors,errors
            assert not csp,csp
            page.set_viewport_size({"width":1280,"height":840})
            page.locator("#exit").click()
            page.locator("#dialog").get_by_role("button",name="Thoát Studio",exact=True).click()
            assert proc.wait(timeout=8)==0
            browser.close()
          print("Browser smoke passed: desktop/mobile, chosen workspace, offline actions, history/shortcut, export, theme, responsive layout"+(", live streaming/stop/return offline." if opts.cli else "."))
        finally:
          if proc.poll() is None:
            proc.terminate()
            try:proc.wait(timeout=4)
            except subprocess.TimeoutExpired:proc.kill();proc.wait()
    finally:
        stop_upstream.set();upstream.shutdown();upstream.server_close()
if __name__=="__main__":main()
