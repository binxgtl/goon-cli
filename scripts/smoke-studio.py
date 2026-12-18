#!/usr/bin/env python3
"""Offline smoke test for a *trusted*, native Studio + CLI in one directory."""
import argparse
from contextlib import closing, contextmanager
from hashlib import sha256
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import http.client
import json
import os
from pathlib import Path
import subprocess
from queue import Empty, Queue
import tempfile
import time
from threading import Event, Thread
from urllib.parse import urlsplit


FAKE_KEY = "smoke-fixture-not-a-provider-key"
PRIVATE_MARKER = "GOON_SMOKE_DO_NOT_SEND_THIS_CONTEXT"
ANSWER = "Xin chào từ kiểm thử cục bộ."


def until(predicate, message, seconds=10):
    deadline = time.monotonic() + seconds
    while not predicate():
        if time.monotonic() >= deadline:
            raise ValueError(message)
        time.sleep(0.025)


@contextmanager
def local_fixture(enabled):
    if not enabled:
        yield None
        return
    calls, disconnected = Queue(), Queue()
    stop = Event()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_POST(self):
            size = int(self.headers.get("Content-Length", "0"))
            if (self.path != "/v1/chat/completions" or not 0 < size <= 2 * 1024 * 1024
                    or self.headers.get("Authorization") != f"Bearer {FAKE_KEY}"):
                self.send_error(400)
                return
            text = self.rfile.read(size).decode("utf-8")
            calls.put(text)
            held = any(marker in text for marker in ("hold-browser-abort", "hold-studio-quit"))
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def chunk(content, reason=None):
                event = {"id": "fixture", "choices": [
                    {"index": 0, "delta": {"content": content}, "finish_reason": reason}]}
                self.wfile.write(("data: " + json.dumps(event) + "\n\n").encode())
                self.wfile.flush()

            try:
                chunk(ANSWER)
                if held:
                    cutoff = time.monotonic() + 15
                    while not stop.wait(0.05) and time.monotonic() < cutoff:
                        # The harmless SSE comment lets the fixture detect the
                        # disconnected sidecar without adding assistant text.
                        self.wfile.write(b": fixture keepalive\n\n")
                        self.wfile.flush()
                else:
                    chunk("", "stop")
                    self.wfile.write(b"data: [DONE]\n\n")
            except (BrokenPipeError, ConnectionResetError):
                if held:
                    disconnected.put(True)

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as upstream:
        thread = Thread(target=upstream.serve_forever, daemon=True)
        thread.start()
        try:
            yield upstream.server_port, calls, disconnected
        finally:
            stop.set()
            upstream.shutdown()
            thread.join(timeout=5)


def profile_snapshot(temp):
    roots = ("home", "userprofile", "xdg_config_home", "xdg_data_home", "appdata", "localappdata")
    return {p.relative_to(temp): sha256(p.read_bytes()).digest() if p.is_file() else None
            for name in roots for p in (temp / name).rglob("*")}


def live_smoke(proc, request, open_request, ws, temp, fixture):
    port, calls, disconnected = fixture
    configured = json.loads(request("/api/connection", {}))["engine"]
    expected = f"http://127.0.0.1:{port}"
    if not configured["configured"] or not configured["hasKey"] or configured["endpoint"] != expected:
        raise ValueError("Studio did not recognize the explicit loopback fixture")
    if FAKE_KEY in json.dumps(configured):
        raise ValueError("configured secret appeared in Studio state")

    def turn(prompt):
        return {"workspace": ws, "mode": "live", "session": "live_smoke_01",
                "prompt": prompt, **{k: configured[k] for k in ("endpoint", "model", "receipt")}}

    def capture(prompt, previous=None):
        received = calls.get(timeout=5)
        messages = json.loads(received)["messages"]
        user = [m["content"] for m in messages if m["role"] == "user"]
        if (len(user) != 1 or prompt not in user[0]
                or previous is not None and previous not in user[0]
                or any(word in received for word in (PRIVATE_MARKER, FAKE_KEY))):
            raise ValueError("unexpected or private context in provider fixture request")
        return user[0]

    def completed(prompt, previous=None):
        result = request("/api/run", turn(prompt))
        events = [json.loads(line) for line in result.splitlines()]
        if not any(e.get("type") == "delta" for e in events) or not events or events[-1] != {"type": "done", "text": ANSWER}:
            raise ValueError("loopback sidecar did not complete its streamed turn")
        return capture(prompt, previous)

    def begin_held(prompt):
        # Consume through first delta to prove the browser and actual sidecar are
        # attached before aborting the connection or closing the whole launcher.
        conn, response = open_request("/api/run", turn(prompt))
        try:
            for _ in range(10):
                line = response.readline(16384)
                if not line:
                    break
                if json.loads(line).get("type") == "delta":
                    capture(prompt, "first-live-fixture")
                    return conn, response
            raise ValueError("held fixture did not stream an initial delta")
        except BaseException:
            response.close()
            conn.close()
            raise

    def profiles():
        return {p for d in (temp / "tmp", temp / "temp", temp / "tmpdir")
                for p in d.glob("goon-studio-run-*")}

    completed("first-live-fixture")
    if profiles():
        raise ValueError("completed turn left a temporary Studio profile")
    conn, response = begin_held("hold-browser-abort")
    try:
        if not profiles():
            raise ValueError("held turn did not use an isolated profile")
    finally:
        response.close()
        conn.close()
    disconnected.get(timeout=8)
    until(lambda: not profiles(), "disconnected browser left a temporary Studio profile")
    history = completed("after-browser-abort", "first-live-fixture")
    if "hold-browser-abort" in history:
        raise ValueError("canceled turn leaked into subsequent conversation context")
    print("PASS  Live loopback stream, disconnected browser cancellation, no cancelled history")
    conn, response = begin_held("hold-studio-quit")
    try:
        reply = json.loads(request("/api/quit", {}))
        if reply != {"closed": True} or proc.wait(timeout=9) != 0 or profiles():
            raise ValueError("Studio exited before live sidecar cleanup")
        disconnected.get(timeout=8)
    finally:
        response.close()
        conn.close()
    print("PASS  Quit while live stopped sidecar, reaped it, and removed the disposable profile")


def smoke(folder, test_live=False):
    studio = folder / ("Goon-Studio.exe" if os.name == "nt" else "goon-studio")
    cli = folder / ("goon.exe" if os.name == "nt" else "goon")
    if not studio.is_file() or not cli.is_file():
        raise ValueError("expected a native Studio launcher and goon CLI side by side")
    with tempfile.TemporaryDirectory(prefix="goon-smoke-") as name, local_fixture(test_live) as fixture:
        temp = Path(name).resolve()
        project = temp / "Dự án smoke"
        project.mkdir()
        (project / "README.md").write_text("Offline release-smoke fixture.", encoding="utf-8")
        # No inherited provider keys, custom tools/profiles, or proxies.
        keep = {"PATH", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "LANG", "LC_ALL"}
        env = {k: v for k, v in os.environ.items() if k.upper() in keep}
        for k in ("HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "TMP", "TEMP",
                  "TMPDIR", "APPDATA", "LOCALAPPDATA"):
            subdir = temp / k.lower()
            subdir.mkdir(exist_ok=True)
            env[k] = str(subdir)
        if fixture:
            env.update(GOON_API_KEY=FAKE_KEY, GOON_MODEL="fixture-model",
                       GOON_PROVIDER="openai-compatible", GOON_BASE_URL=f"http://127.0.0.1:{fixture[0]}/v1")
            (project / "AGENTS.md").write_text(PRIVATE_MARKER, encoding="utf-8")
        for exe, args, marker in [
            (cli, ["--version"], "goon cli "),
            (cli, ["--help"], "--stub"),
            (cli, ["--stub", "--read-only", "--no-mcp", "--no-subagents", "-p", "Hello"], "[stub] deterministic reply"),
            (studio, ["--version"], "Goon Studio "),
        ]:
            done = subprocess.run([exe, *args], env=env, cwd=project, stdin=subprocess.DEVNULL,
                                  capture_output=True, timeout=45)
            if done.returncode or marker.encode() not in done.stdout:
                raise ValueError(f"{exe.name} {args[0]} failed (exit {done.returncode})")
        print("PASS  CLI version, help, stub turn; Studio version")
        # The CLI stub can create its ordinary session files. Snapshot after
        # that check, so only new changes made by Studio count as a leak.
        before = profile_snapshot(temp)
        link = temp / "studio.url"
        proc = subprocess.Popen([studio, "--no-open", "--url-file", link, "--workspace", project],
                                env=env, cwd=project, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                                stderr=subprocess.DEVNULL)
        try:
            deadline = time.monotonic() + 20
            while not link.is_file() or link.stat().st_size == 0:
                if proc.poll() is not None or time.monotonic() >= deadline:
                    raise ValueError("Studio did not start its local service")
                time.sleep(0.05)
            url = urlsplit(link.read_text(encoding="utf-8").strip())
            if (url.scheme != "http" or url.hostname != "127.0.0.1" or not url.port
                    or url.username is not None or not url.fragment):
                raise ValueError("Studio returned an unexpected startup link")
            def open_request(path, payload=None):
                headers = {}
                data = None
                if payload is not None:
                    headers = {"Origin": f"http://127.0.0.1:{url.port}", "Content-Type": "application/json",
                               "Authorization": "Bearer " + url.fragment}
                    data = json.dumps(payload).encode()
                conn = http.client.HTTPConnection("127.0.0.1", url.port, timeout=10)
                try:
                    conn.request("GET" if payload is None else "POST", path, body=data, headers=headers)
                    resp = conn.getresponse()
                    if resp.status != 200:
                        resp.close()
                        raise ValueError(f"{path}: unexpected HTTP status {resp.status}")
                    return conn, resp
                except BaseException:
                    conn.close()
                    raise

            def request(path, payload=None):
                conn, resp = open_request(path, payload)
                with closing(conn), closing(resp):
                    return resp.read(2 * 1024 * 1024)
            if b"Goon Studio" not in request("/"):
                raise ValueError("missing Studio page")
            for asset in ("/studio.css", "/studio.js", "/mark.svg"):
                if not request(asset):
                    raise ValueError(f"{asset}: empty resource")
            state = json.loads(request("/api/state", {}))
            if not state["engine"]["hasCLI"] or not os.path.samefile(state["project"]["path"], project):
                raise ValueError("wrong workspace or missing bundled CLI")
            packets = request("/api/run", {"workspace": state["project"]["path"], "mode": "local",
                                           "action": "entry", "session": "smoke_test"})
            events = [json.loads(line) for line in packets.splitlines()]
            if not any(e.get("type") == "done" and "README.md" in e.get("text", "") for e in events):
                raise ValueError("offline Studio result did not identify the fixture README")
            print("PASS  Studio assets, Unicode workspace, bundled CLI discovery, offline result")
            if fixture:
                if not fixture[1].empty():
                    raise ValueError("offline Studio operation contacted the fixture provider")
                live_smoke(proc, request, open_request, state["project"]["path"], temp, fixture)
            else:
                request("/api/quit", {})
                if proc.wait(timeout=10) != 0:
                    raise ValueError("Studio shutdown failed")
                print("PASS  Studio closed cleanly")
            if profile_snapshot(temp) != before:
                raise ValueError("Studio wrote into the persistent user profile")
            if link.exists():
                raise ValueError("Studio left its temporary startup link behind")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path, help="trusted unpacked package or native build directory")
    parser.add_argument("--live-fixture", action="store_true", help="also test streaming and cancellation via a synthetic loopback provider")
    args = parser.parse_args()
    try:
        smoke(args.folder.resolve(), args.live_fixture)
    except Empty:
        parser.exit(1, "smoke-studio: loopback fixture did not receive or release the request in time\n")
    except (OSError, ValueError, KeyError, http.client.HTTPException, subprocess.SubprocessError) as exc:
        parser.exit(1, f"smoke-studio: {exc}\n")
