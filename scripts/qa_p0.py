#!/usr/bin/env python3
"""Exercise local P0 output and pin workflows in native windows."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time

from qa_history import Client, ROOT, wait


def exercise(client, history, output, data):
    def menu(*path):
        client.call("menu", window=history, path=["文件", *path])

    def key(window, value):
        client.call("input", window=window, events=[{"type": "key", "key": value}])

    def drag(window, start, end):
        client.call("input", window=window, events=[
            {"type": "pointerDown", "x": start[0], "y": start[1]},
            {"type": "pointerMove", "x": end[0], "y": end[1]},
            {"type": "pointerUp", "x": end[0], "y": end[1]},
        ])

    def capture():
        return wait(lambda: client.window("截图"), "capture window")["id"]

    def toolbar(window):
        return any(node.get("label") == "截图工具栏" for node in client.nodes(window))

    def count():
        path = data / "history" / "index.json"
        return len(json.loads(path.read_text())["entries"] or []) if path.exists() else 0

    def files():
        return sorted(output.glob("*.jpg"))

    menu("延迟截图", "3 秒")
    assert client.window("截图") is None, "delayed capture opened immediately"
    menu("延迟截图", "取消延迟截图")
    start = time.monotonic()
    menu("延迟截图", "5 秒")
    capture_id = capture()
    assert time.monotonic() - start >= 4.8, "canceled or pending timer fired too early"
    drag(capture_id, (170, 180), (490, 340))
    wait(lambda: toolbar(capture_id), "live toolbar")
    key(capture_id, "G")
    drag(capture_id, (220, 220), (330, 290))
    wait(lambda: toolbar(capture_id), "toolbar restored after background blur")
    key(capture_id, "CmdOrCtrl+Shift+S")
    wait(lambda: count() == 1 and len(files()) == 1 and (data / "last-region.json").exists(), "quick JPG save")
    assert files()[0].read_bytes().startswith(b"\xff\xd8")

    menu("重复上次区域")
    repeated = capture()
    wait(lambda: toolbar(repeated), "repeat preselects last region")
    key(repeated, "CmdOrCtrl+T")
    pinned = wait(lambda: client.window("贴图"), "pin from repeated region")
    wait(lambda: count() == 2 and len(files()) == 2, "automatic JPG save without overwrite")
    assert any(name.stem.endswith("-2") for name in files())

    pin_id = pinned["id"]
    old = pinned["bounds"]
    focusable = next(node for node in client.nodes(pin_id) if "focus" in node.get("actions", []))
    client.call("act", window=pin_id, id=focusable["id"], action="focus")
    key(pin_id, "1")
    wait(lambda: client.window("贴图")["bounds"]["height"] == old["width"], "90-degree rotation")
    key(pin_id, "X")
    drag(pin_id, (12, 20), (82, 116))
    key(pin_id, "Enter")
    wait(lambda: client.window("贴图")["bounds"]["width"] == 70, "crop changes displayed dimensions")
    before = client.window("贴图")["bounds"]["x"]
    key(pin_id, "Right")
    wait(lambda: client.window("贴图")["bounds"]["x"] == before + 1, "nudge one point")
    key(pin_id, "L")
    menu("恢复所有贴图的鼠标操作")

    menu("重复上次区域")
    replay = capture()
    assert client.window("贴图")["visible"], "pin disappeared permanently after capture"
    wait(lambda: toolbar(replay), "selection before replay")
    key(replay, ",")
    wait(lambda: not toolbar(replay), "history replaces live editor")
    key(replay, ".")
    wait(lambda: toolbar(replay), "history returns to live selection")
    key(replay, ",")
    for _ in range(30):
        key(replay, "CmdOrCtrl+Shift+S")
        if client.window("截图") is None:
            break
        time.sleep(0.05)
    wait(lambda: len(files()) == 3 and client.window("截图") is None, "save replayed image")
    assert count() == 2, "history playback duplicated a history item"


def main():
    with tempfile.TemporaryDirectory(prefix="snipaste-p0-") as temporary:
        temp = Path(temporary)
        data, output = temp / "data", temp / "output"
        data.mkdir()
        output.mkdir()
        (data / "prefs.json").write_text(json.dumps({
            "saveDir": str(output), "autoSave": True, "outputFormat": "JPG",
            "filenameTemplate": "p0-{width}x{height}", "controlPick": False,
        }))
        binary = temp / "SnipasteP0QA"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/snipaste"], cwd=ROOT, check=True)
        env = os.environ | {
            "SNIPASTE_DATA_DIR": str(data), "SNIPASTE_HISTORY_ON_START": "1",
            "SNIPASTE_QA_FIXTURE": str(ROOT / "docs" / "screenshot.png"),
            "MYGO_AUTOMATION": str(temp / "app.sock"), "MYGO_ENV": "development",
        }
        env.pop("SNIPASTE_CAPTURE_ON_START", None)
        env.pop("SNIPASTE_DEMO", None)
        client = Client(temp / "app.sock")
        with open(temp / "app.log", "w+") as log:
            process = subprocess.Popen([str(binary)], env=env, cwd=ROOT, stdout=log, stderr=log)
            try:
                wait(lambda: (temp / "app.sock").exists(), "automation socket")
                history = wait(lambda: client.window("截图历史"), "history window")["id"]
                exercise(client, history, output, data)
                print("PASS: native delay/cancel, repeat, quick/automatic JPG, history replay, pin rotation/crop/nudge")
            except Exception:
                log.seek(0)
                print(log.read())
                raise
            finally:
                if process.poll() is None:
                    process.terminate()
                    process.wait(timeout=15)


if __name__ == "__main__":
    main()
