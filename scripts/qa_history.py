#!/usr/bin/env python3
"""Drive the native MyGo editor/history against a synthetic desktop.

Run from the repository: python3 scripts/qa_history.py
Only the e2e build accepts the fixture. User preferences/history are isolated.
"""
import base64
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]


class Client:
    def __init__(self, path):
        self.path = str(path)
        self.number = 0

    def call(self, method, **params):
        self.number += 1
        with socket.socket(socket.AF_UNIX) as conn:
            conn.settimeout(15)
            conn.connect(self.path)
            request = {"id": self.number, "method": method}
            if params:
                request["params"] = params
            conn.sendall(json.dumps(request).encode() + b"\n")
            reply = json.loads(conn.makefile("rb").readline())
        if "error" in reply:
            raise RuntimeError(reply["error"])
        return reply["result"]

    def windows(self):
        return self.call("windows")["windows"]

    def window(self, title):
        return next((w for w in self.windows() if w["title"] == title), None)

    def nodes(self, window):
        return self.call("tree", window=window)["nodes"]

    def press(self, window, key):
        self.call("act", window=window, key=key, action="press")


def wait(check, description, timeout=12):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(0.05)
    raise AssertionError("timed out: " + description)


def main():
    history_png = Path(os.environ.get("SNIPASTE_QA_HISTORY_PNG", ROOT / "docs" / "history.png"))
    with tempfile.TemporaryDirectory(prefix="snipaste-qa-") as temporary:
        temp = Path(temporary)
        binary = temp / "SnipasteQA"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/snipaste"], cwd=ROOT, check=True)
        env = os.environ | {
            "SNIPASTE_DATA_DIR": str(temp / "data"),
            "SNIPASTE_HISTORY_ON_START": "1",
            "SNIPASTE_QA_FIXTURE": str(ROOT / "docs" / "screenshot.png"),
            "MYGO_AUTOMATION": str(temp / "app.sock"),
            "MYGO_ENV": "development",
        }
        # No startup capture/demo from a caller's shell can alter this fixture.
        env.pop("SNIPASTE_CAPTURE_ON_START", None)
        env.pop("SNIPASTE_DEMO", None)
        client = Client(temp / "app.sock")
        process = None
        with open(temp / "app.log", "w+") as log:
            def start():
                proc = subprocess.Popen([str(binary)], env=env, cwd=ROOT, stdout=log, stderr=log)
                wait(lambda: (temp / "app.sock").exists(), "automation socket")
                return proc, wait(lambda: client.window("截图历史"), "history window")["id"]

            def stop():
                if process is not None:
                    process.terminate()
                    process.wait(timeout=15)
                    wait(lambda: not (temp / "app.sock").exists(), "socket removal")

            def count():
                path = temp / "data" / "history" / "index.json"
                return len(json.loads(path.read_text())["entries"] or []) if path.exists() else 0

            def output(action):
                previous = count()
                client.call("menu", window=history_id, path=["文件", "截图"])
                capture_id = wait(lambda: client.window("截图"), "capture window")["id"]
                client.call("input", window=capture_id, events=[
                    {"type": "pointerDown", "x": 180, "y": 180},
                    {"type": "pointerMove", "x": 580, "y": 400},
                    {"type": "pointerUp", "x": 580, "y": 400},
                ])
                client.call("idle", window=capture_id, timeout=3000)
                toolbar = next(n for n in client.nodes(capture_id) if n.get("label") == "截图工具栏")
                assert toolbar["bounds"]["y"] > 400, "toolbar did not appear below the selection on release"
                if action == "copy-button":
                    panel = toolbar["bounds"]
                    x, y = panel["x"] + panel["width"] - 106, panel["y"] + 20
                    client.call("input", window=capture_id, events=[
                        {"type": "pointerDown", "x": x, "y": y},
                        {"type": "pointerUp", "x": x, "y": y},
                    ])
                else:
                    group = next(n for n in client.nodes(capture_id) if "focus" in n.get("actions", []))
                    client.call("act", window=capture_id, id=group["id"], action="focus")
                    client.call("input", window=capture_id, events=[{"type": "key", "key": action}])
                wait(lambda: count() == previous + 1, "output recorded in history")
                wait(lambda: client.window("截图") is None, "capture closure")

            try:
                process, history_id = start()
                client.call("menu", window=history_id, path=["文件", "设置…"])
                settings_id = wait(lambda: client.window("Snipaste 设置"), "settings window")["id"]
                assert not any(n.get("key") == "capture-ui" for n in client.nodes(settings_id)), "shortcut field on capture settings page"
                client.press(settings_id, "app-keys")
                client.call("act", window=settings_id, key="capture-ui", action="setValue", text="F4")
                client.call("act", window=settings_id, key="pin-ui", action="setValue", text="NotAKey")
                client.press(settings_id, "settings-save")
                wait(lambda: any("贴图快捷键不可用" in n.get("label", "") for n in client.nodes(settings_id)), "invalid shortcut error")
                assert not (temp / "data" / "prefs.json").exists(), "invalid settings were persisted"
                client.call("act", window=settings_id, key="pin-ui", action="setValue", text="F3")
                client.call("idle", window=settings_id, timeout=3000)
                client.press(settings_id, "capture-keys")
                wait(lambda: any(n.get("key") == "pin" for n in client.nodes(settings_id)), "capture shortcuts page")
                client.press(settings_id, "record-pin")
                wait(lambda: any(n.get("key") == "record-pin" and "正在录制" in n.get("label", "")
                                 for n in client.nodes(settings_id)), "armed recorder")
                client.call("input", window=settings_id, events=[{"type": "key", "key": "F8"}])
                wait(lambda: any(n.get("key") == "pin" and n.get("value") == "F8" for n in client.nodes(settings_id)), "recorded shortcut")
                client.press(settings_id, "app-keys")
                wait(lambda: any(n.get("key") == "capture-ui" for n in client.nodes(settings_id)), "global shortcuts page")
                if preview_path := os.environ.get("SNIPASTE_QA_SETTINGS_PNG"):
                    preview = client.call("capture", window=settings_id)
                    Path(preview_path).write_bytes(base64.b64decode(preview["png"]))
                client.press(settings_id, "settings-save")
                wait(lambda: client.window("Snipaste 设置") is None, "successful settings save")
                saved = json.loads((temp / "data" / "prefs.json").read_text())
                assert (saved["captureShortcut"], saved["pinShortcut"]) == ("F4", "F3")
                assert saved["shortcuts"]["pin"] == "F8"
                output("copy-button")
                output("F8")
                client.call("menu", window=history_id, path=["文件", "关闭所有贴图"])
                stop()
                process, history_id = start()
                wait(lambda: any(n.get("key") == "history-copy" and "disabled" not in n.get("states", [])
                                 for n in client.nodes(history_id)), "restored preview")
                assert count() == 2, "restart lost history"
                preview = client.call("capture", window=history_id)
                history_png.write_bytes(base64.b64decode(preview["png"]))
                client.press(history_id, "history-copy")
                wait(lambda: any("已复制到剪贴板" in n.get("label", "") for n in client.nodes(history_id)), "history copy")
                client.press(history_id, "history-pin")
                wait(lambda: client.window("贴图"), "pin from history")
                client.call("menu", window=history_id, path=["文件", "关闭所有贴图"])
                client.press(history_id, "history-delete")
                wait(lambda: count() == 1, "single deletion")
                wait(lambda: any(n.get("key") == "history-clear" and "disabled" not in n.get("states", [])
                                 for n in client.nodes(history_id)), "history after deletion")
                client.press(history_id, "history-clear")
                wait(lambda: any(n.get("key") == "history-confirm-clear" for n in client.nodes(history_id)), "clear confirmation")
                client.press(history_id, "history-confirm-clear")
                wait(lambda: count() == 0, "clear history")
                wait(lambda: any("还没有截图" in n.get("label", "") for n in client.nodes(history_id)), "empty view")
                stop()
                env["SNIPASTE_QA_FIXTURE"] = "permission-denied"
                process, history_id = start()
                for repeat in range(2):
                    client.call("menu", window=history_id, path=["文件", "截图"])
                    shown = wait(lambda: client.window("屏幕录制权限"), "capture permission guide")
                    if repeat == 0:
                        guide_id = shown["id"]
                    assert shown["id"] == guide_id
                    assert sum(window["title"] == "屏幕录制权限" for window in client.windows()) == 1
                    assert client.window("截图") is None
                client.press(guide_id, "capture-later")
                wait(lambda: client.window("屏幕录制权限") is None, "permission guide dismissal")
                print("PASS: native settings, selection/release/toolbar copy/pin, history, and single permission guide on denied capture")
            except Exception:
                log.flush()
                log.seek(0)
                print(log.read())
                raise
            finally:
                stop()


if __name__ == "__main__":
    main()
