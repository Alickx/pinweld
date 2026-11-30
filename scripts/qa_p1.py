#!/usr/bin/env python3
"""Exercise the native local P1 workflows with an isolated synthetic desktop."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

from qa_history import Client, ROOT, wait


def exercise(client, history, data):
    def key(window, value):
        client.call("input", window=window, events=[{"type": "key", "key": value}])

    def drag(window, start, end):
        client.call("input", window=window, events=[
            {"type": "pointerDown", "x": start[0], "y": start[1]},
            {"type": "pointerMove", "x": end[0], "y": end[1]},
            {"type": "pointerUp", "x": end[0], "y": end[1]},
        ])

    def window(title):
        return wait(lambda: client.window(title), title)["id"]

    def toolbar(window_id):
        return next((node for node in client.nodes(window_id) if node.get("label") == "截图工具栏"), None)

    def entries():
        index = data / "history" / "index.json"
        return json.loads(index.read_text())["entries"] if index.exists() else []

    def ready(window_id, name):
        return any(node.get("key") == name and "disabled" not in node.get("states", [])
                   for node in client.nodes(window_id))

    def contains(window_id, message):
        return any(message in node.get("label", "") for node in client.nodes(window_id))

    client.call("menu", window=history, path=["文件", "截图"])
    capture = window("截图")
    key(capture, "3")
    wait(lambda: toolbar(capture), "full display selection")
    key(capture, "1")
    drag(capture, (170, 180), (540, 395))
    wait(lambda: toolbar(capture), "region selection")
    key(capture, "J")
    drag(capture, (220, 224), (340, 300))
    key(capture, "U")
    key(capture, "F5")

    def refreshed():
        current = client.window("截图")
        return current and current["id"] != capture and current["id"]

    capture = wait(refreshed, "F5 replaced the frozen window")
    wait(lambda: toolbar(capture), "F5 restored the selection")
    key(capture, "CmdOrCtrl+T")
    pinned = window("贴图")
    first = wait(lambda: entries() and entries()[0], "editable history entry")
    assert first["project"] and first["action"] == "贴图"
    project = json.loads((data / "history" / (first["id"] + ".project.json")).read_text())
    assert project["Version"] == 1 and project["Radius"] == 16 and len(project["Marks"]) == 1
    key(pinned, "Space")
    panel = wait(lambda: toolbar(pinned), "pin opened the original annotations")
    key(pinned, "R")
    drag(pinned, (330, 155), (420, 210))
    key(pinned, "Space")
    wait(lambda: not toolbar(pinned), "applied edits in the pin window")
    wait(lambda: len(entries()) == 2 and entries()[0]["action"] == "再编辑", "updated project recorded")
    updated = entries()[0]
    updated_project = json.loads((data / "history" / (updated["id"] + ".project.json")).read_text())
    assert len(updated_project["Marks"]) == 2, panel
    key(pinned, "Space")
    wait(lambda: toolbar(pinned), "Space opens the editor inside the pin")
    key(pinned, "Escape")
    wait(lambda: not toolbar(pinned), "Escape leaves unmodified pin")
    client.call("menu", window=history, path=["文件", "关闭所有贴图"])
    wait(lambda: client.window("贴图") is None, "all previous pins closed")

    client.call("act", window=history, key="history-search", action="setValue", text="不存在的结果")
    wait(lambda: contains(history, "没有匹配的截图"), "history search filters rows")
    client.call("act", window=history, key="history-search", action="setValue", text="贴图")
    wait(lambda: ready(history, "history-edit"), "filtered history loaded")
    client.press(history, "history-favorite")
    wait(lambda: any(entry["id"] == first["id"] and entry.get("favorite") for entry in entries()), "favorite persisted")
    wait(lambda: ready(history, "history-edit"), "history entry ready after favorite")
    client.press(history, "history-edit")
    restored = window("贴图")
    wait(lambda: toolbar(restored), "history opened original annotation layers")
    key(restored, "CmdOrCtrl+Alt+R")
    understanding = window("图片内容理解")
    wait(lambda: ready(understanding, "understand-reread"), "content understanding analyzed the pinned project", timeout=75)
    assert not contains(understanding, "识别失败"), client.nodes(understanding)
    client.press(understanding, "understand-close")
    wait(lambda: client.window("图片内容理解") is None and toolbar(restored), "closing content understanding returns to the pin editor")
    client.call("menu", window=history, path=["文件", "关闭所有贴图"])
    wait(lambda: client.window("贴图") is None, "restored pin closed")
    client.press(history, "history-workbench")
    workbench = window("图片工作台")
    wait(lambda: ready(workbench, "workbench-file"), "beautified first preview")
    client.press(history, "history-workbench")
    wait(lambda: contains(workbench, "2 张") and ready(workbench, "workbench-file"), "combined two pictures")
    client.press(workbench, "workbench-file")
    wait(lambda: contains(workbench, "已复制文件"), "native file clipboard")
    exports = list((data / "transfers").glob("Pinweld_*.png"))
    assert len(exports) == 1 and exports[0].read_bytes().startswith(b"\x89PNG\r\n\x1a\n")

    client.call("menu", window=history, path=["文件", "独立取色器…"])
    desk = window("独立取色器")
    client.press(desk, "color-pick")
    picker = window("截图")
    drag(picker, (140, 150), (140, 150))
    wait(lambda: contains(desk, "已复制 #"), "dedicated eyedropper copies sampled color")
    wait(lambda: (data / "picked-colors.json").exists(), "eyedropper history persisted")


def main():
    with tempfile.TemporaryDirectory(prefix="snipaste-p1-") as temporary:
        temp = Path(temporary)
        binary = temp / "PinweldQA"
        data = temp / "data"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/pinweld"], cwd=ROOT, check=True)
        env = os.environ | {
            "PINWELD_DATA_DIR": str(data),
            "PINWELD_HISTORY_ON_START": "1",
            "PINWELD_QA_FIXTURE": str(ROOT / "assets" / "readme" / "card-capture.png"),
            "MYGO_AUTOMATION": str(temp / "app.sock"),
            "MYGO_ENV": "development",
        }
        env.pop("PINWELD_CAPTURE_ON_START", None)
        env.pop("PINWELD_DEMO", None)
        client = Client(temp / "app.sock")
        with (temp / "app.log").open("w+") as log:
            process = subprocess.Popen([str(binary)], env=env, cwd=ROOT, stdout=log, stderr=log)
            try:
                wait(lambda: (temp / "app.sock").exists(), "automation socket")
                history = wait(lambda: client.window("截图历史"), "history window")["id"]
                exercise(client, history, data)
                print("PASS: native P1 refresh, pin editing, editable history, content understanding, workbench file transfer, and color history")
            except Exception:
                log.seek(0)
                print(log.read())
                raise
            finally:
                process.terminate()
                process.wait(timeout=15)


if __name__ == "__main__":
    main()
