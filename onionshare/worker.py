# SPDX-License-Identifier: GPL-3.0-or-later
"""Run one official OnionShare web application on a private loopback socket.

Only the Go engine owns Tor and the access key. The worker knows the service's
hostname, never its authentication secret. Only structured events go to the UI.
"""
import json
import logging
import os
from pathlib import Path
import queue
import re
import sys
import tempfile
import threading
import time

wire = sys.stdout.buffer
sys.stdout = sys.stderr
logging.disable(logging.CRITICAL)
from onionshare_cli import Common, ModeSettings, Web
from waitress.server import create_server
from gevent import sleep as yield_chat
from gevent.pywsgi import WSGIServer
from geventwebsocket.handler import WebSocketHandler

def event(kind, **fields):
    wire.write(json.dumps(dict(kind=kind, **fields), ensure_ascii=True).encode() + b"\n")
    wire.flush()

import importlib.util

def load_policy():
    spec = importlib.util.spec_from_file_location("privacier_paths", Path(__file__).with_name("path_policy.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod

policy = load_policy()

class ScratchCommon(Common):
    def __init__(self, folder):
        super().__init__()
        self.folder = folder

    def build_tmp_dir(self):
        return self.folder

    def build_persistent_dir(self):
        return self.folder

def prepare(spec, tmp):
    common = ScratchCommon(tmp)
    if common.version != "2.7.3":
        raise RuntimeError("Unexpected OnionShare version")
    mode = spec["mode"]
    opts = ModeSettings(common)
    opts.set("general", "public", spec.get("public", False))
    paths = [Path(f) for f in (spec.get("paths") or [])]
    selected = [(p, policy.local_selection(p)) for p in paths]
    if mode in ("share", "website"):
        if not paths or len(set(p.name.casefold() for p in paths)) != len(paths):
            raise ValueError("selection")
        if mode == "website" and (len(paths) != 1 or not (paths[0] / "index.html").is_file()):
            raise ValueError("index")
        for p in paths:
            if not p.is_absolute() or not p.name or (p.is_dir() and not any(p.iterdir())):
                raise ValueError("selection")
            policy.tree(p)
        opts.set("share", "autostop_sharing", not spec.get("keep", False))
    elif mode == "receive":
        if len(paths) != 1 or not paths[0].is_absolute() or not paths[0].is_dir():
            raise ValueError("destination")
        with tempfile.TemporaryFile(dir=paths[0]):
            pass
        limit = spec.get("limit", 256)
        if not 1 <= limit <= 10240:
            raise ValueError("size")
        opts.set("receive", "data_dir", str(paths[0]))
        opts.set("receive", "max_upload_size", limit * 1024 * 1024)
        opts.set("receive", "max_upload_size_total", True)
    elif mode != "chat":
        raise ValueError("mode")
    web = Web(common, True, opts, mode)
    web.privacier_selection = selected
    if mode == "receive":
        policy.protect_receiver(web.app, *selected[0])
    if mode in ("share", "website"):
        web.get_mode().set_file_info([str(p) for p in paths])
    return web

def run(spec, tmp):
    stopped = threading.Event()
    inbox = queue.Queue(maxsize=100)
    host = ""
    def read_control():
        try:
            for raw in sys.stdin.buffer:
                inbox.put_nowait(json.loads(raw))
        finally:
            stopped.set()
    threading.Thread(target=read_control, daemon=True).start()
    web = prepare(spec, tmp)
    chat = web.mode == "chat"
    if stopped.is_set():
        web.cleanup()
        return

    def guarded(environ, respond):
        # Reject localhost browsing, DNS rebinding and cross-origin POSTs.
        name = environ.get("HTTP_HOST", "").lower().removesuffix(":80")
        origin = environ.get("HTTP_ORIGIN")
        if not host or name != host or (origin and origin not in ("http://" + host, "http://" + host + ":80")):
            respond("403 Forbidden", [("Content-Length", "0")])
            return [b""]
        try:
            policy.web_name(environ.get("PATH_INFO", ""))
            for path, original in web.privacier_selection:
                policy.refresh(path, original)
            if web.mode == "receive" and environ.get("REQUEST_METHOD") == "POST":
                policy.check_multipart(environ)
            if web.mode in ("share", "website"):
                mode = web.get_mode()
                request_path = environ["PATH_INFO"].encode("latin1").decode("utf-8").strip("/")
                for key in (request_path, (request_path + "/index.html").lstrip("/")):
                    if key in mode.files:
                        file = Path(mode.files[key])
                        while file.name:
                            policy.inspect_entry(file, True)
                            if any(file == base for base, _ in web.privacier_selection):
                                break
                            file = file.parent
                        else:
                            raise ValueError("unselected file")
        except (OSError, ValueError):
            respond("403 Forbidden", [("Content-Length", "0")])
            return [b""]
        return web.app(environ, respond)

    if chat:
        if web.socketio.async_mode != "gevent":
            raise RuntimeError("Chat backend missing")
        web.chat_mode.connected_users.append("Privacier")
        broadcast = web.socketio.server.emit
        # Mirror the official server broadcasts, after its session/name checks.
        def mirror(name, data=None, *args, **kwargs):
            if name in ("chat_message", "status") and isinstance(data, dict):
                msg = data.get("msg")
                if not isinstance(msg, str) or len(msg) > 2000:
                    return
                who = data.get("username", "") if name == "chat_message" else ""
                event("message", text=(who + " · " if who else "") + msg)
            return broadcast(name, data, *args, **kwargs)
        web.socketio.server.emit = mirror
        server = WSGIServer(("127.0.0.1", 0), guarded, handler_class=WebSocketHandler,
                            log=None, error_log=None)
        server.start()
        port = server.server_port
    else:
        limit = spec.get("limit", 256) if web.mode == "receive" else 1
        web.waitress = create_server(guarded, host="127.0.0.1", port=0,
            clear_untrusted_proxy_headers=True, ident="OnionShare",
            max_request_body_size=limit*1024*1024, connection_limit=32)
        port = int(web.waitress.effective_port)
        thread = threading.Thread(target=web.waitress.run, daemon=True)
        thread.start()
    web.running = True
    try:
        event("bound", port=port)
        deadline = time.monotonic() + 20
        while not stopped.is_set():
            if chat:
                yield_chat(0.06)
                if not server.started:
                    raise RuntimeError("Chat stopped")
            elif not thread.is_alive():
                raise RuntimeError("Server stopped")
            else:
                stopped.wait(0.08)
            if not host and time.monotonic() > deadline:
                raise TimeoutError()
            while not inbox.empty():
                command = inbox.get_nowait()
                if not host:
                    host = command["host"]
                    if not re.fullmatch(r"[a-z2-7]{56}\.onion", host):
                        raise ValueError("host")
                    event("ready")
                elif chat and 0 < len(command.get("text", "")) <= 2000:
                    web.socketio.emit("chat_message", {"username":"Privacier","msg":command["text"]},
                                      namespace="/chat")
            progress = None
            for _ in range(4096):
                try:
                    item = web.q.get_nowait()
                except queue.Empty:
                    break
                if item["type"] == Web.REQUEST_UPLOAD_FINISHED:
                    event("received")
                elif item["type"] == Web.REQUEST_UPLOAD_TOO_LARGE:
                    event("limit")
                elif item["type"] == Web.REQUEST_PROGRESS:
                    data = item["data"] or {}
                    if data.get("total_bytes"):
                        progress = min(100, int(100*data["bytes"]/data["total_bytes"]))
            if progress is not None:
                event("progress", percent=progress)
            if web.mode == "share" and web.share_mode.transfer_complete:
                event("complete")
                break
    finally:
        host = ""
        web.stop_q.put(True)
        if chat:
            server.stop(timeout=0.4)
        else:
            web.stop(port)
        web.cleanup()

def main():
    with tempfile.TemporaryDirectory(prefix="Privacier-OnionShare-") as tmp:
        if sys.argv[1:] == ["--self-test"]:
            www = Path(tmp) / "demo"
            www.mkdir()
            (www / "index.html").write_text("Privacier", encoding="utf-8")
            for mode in ("chat", "receive", "website", "share"):
                web = prepare({"mode":mode,"paths":[www]}, tmp)
                assert web.app.test_client().get("/").status_code == 200
                web.cleanup()
            return
        if sys.platform == "win32":
            import ctypes
            if ctypes.windll.shell32.IsUserAnAdmin():
                event("error", text="privilege")
                return
        spec = json.loads(sys.stdin.buffer.readline())
        run(spec, tmp)

if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError):
        event("error", text="selection")
        if "--self-test" in sys.argv:
            raise
        sys.exit(1)
    except Exception:
        event("error", text="worker")
        if "--self-test" in sys.argv:
            raise
        sys.exit(1)
