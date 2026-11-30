#!/usr/bin/env python3
"""Drive whiteboard, annotations, PDF export and private output with native MyGo input."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

from qa_history import Client, ROOT, wait


def exercise(client, history, data):
    def key(window, value):
        client.call("input", window=window, events=[{"type": "key", "key": value}])

    def toolbar(window):
        return any(node.get("label") == "截图工具栏" for node in client.nodes(window))

    def board(transparent=False):
        client.call("menu", window=history, path=["文件", "新建白板…"])
        form = wait(lambda: client.window("新建白板"), "whiteboard configuration")["id"]
        client.call("act", window=form, key="board-width", action="setValue", text="640")
        client.call("act", window=form, key="board-height", action="setValue", text="360")
        if transparent:
            client.press(form, "board-transparent")
        client.press(form, "board-create")
        editor = wait(lambda: client.window("白板 · 640 × 360 px"), "whiteboard editor")
        bounds = editor["contentBounds"]
        width, height = bounds["width"] - 48, bounds["height"] - 174
        zoom = min(width / 640, height / 360, 2)
        left, top = 24 + (width - 640 * zoom) / 2, 24 + (height - 360 * zoom) / 2
        return editor["id"], lambda x, y: (left + x * zoom, top + y * zoom)

    def entries():
        path = data / "history" / "index.json"
        return json.loads(path.read_text())["entries"] if path.exists() else []

    def click(window, where):
        client.call("input", window=window, events=[
            {"type": event, "x": where[0], "y": where[1]}
            for event in ("pointerDown", "pointerUp")
        ])
        client.call("idle", window=window, timeout=3000)

    def focus_canvas(window):
        canvas = next(node for node in client.nodes(window) if node.get("label", "").startswith("白板画布"))
        client.call("act", window=window, id=canvas["id"], action="focus")

    def drag_text_box(window, start, end):
        client.call("input", window=window, events=[
            {"type": "pointerDown", "x": start[0], "y": start[1]},
            {"type": "pointerMove", "x": end[0], "y": end[1]},
        ])
        client.call("idle", window=window, timeout=3000)
        assert toolbar(window), "text drag hid the toolbar"
        client.call("input", window=window, events=[
            {"type": "pointerUp", "x": end[0], "y": end[1]},
        ])

    def text(window, position, tool, value, end=None, resize_end=None):
        wait(lambda: toolbar(window), "canvas is ready for text")
        focus_canvas(window)
        key(window, tool)
        click(window, position)
        if end is not None:
            assert not any(node.get("key") == "text" for node in client.nodes(window)), "text opened on click"
            drag_text_box(window, position, end)
        wait(lambda: any(node.get("key") == "text" for node in client.nodes(window)), "text editor opens")
        client.call("act", window=window, key="text", action="setValue", text=value)
        if end is not None:
            assert toolbar(window), "text input hid the toolbar"
        if resize_end is not None:
            drag_text_box(window, end, resize_end)
            assert any(node.get("key") == "text" for node in client.nodes(window)), "resizing committed the draft"
        key(window, "CmdOrCtrl+Enter")
        wait(lambda: not any(node.get("key") == "text" for node in client.nodes(window)), "text confirmed")

    def save(window, index):
        wait(lambda: toolbar(window), "toolbar is available to output", timeout=60)
        focus_canvas(window)
        key(window, "CmdOrCtrl+Shift+S")
        entry = wait(lambda: len(entries()) == index and entries()[0], "history for whiteboard output")
        assert entry["action"] == "保存" and (entry["width"], entry["height"]) == (640, 360), entry
        path = data / "history" / (entry["id"] + ".project.json")
        return entry, path

    def status(window, message, timeout=25):
        last = []

        def found():
            last[:] = [node.get("label", "") for node in client.nodes(window)]
            return any(message in label for label in last)

        try:
            wait(found, message, timeout=timeout)
        except AssertionError:
            raise AssertionError(f"{message} not observed: {last!r}") from None

    editor, on_canvas = board(transparent=True)
    wait(lambda: toolbar(editor), "first whiteboard is ready")
    focus_canvas(editor)
    key(editor, "B")
    click(editor, on_canvas(90, 70))
    text(editor, on_canvas(125, 170), "Y", "QA watermark")
    text(editor, on_canvas(80, 225), "T", "Resized text draft", end=on_canvas(240, 265), resize_end=on_canvas(296, 280))
    first, path = save(editor, 1)
    marks = json.loads(path.read_text())["Marks"]
    assert first["project"] and len(marks) == 3
    assert marks[-1]["TextBox"] and marks[-1]["Text"] == "Resized text draft", marks[-1]
    corner = marks[-1]["To"]
    assert abs(corner["X"] - 296) < 1 and abs(corner["Y"] - 280) < 1, corner
    png = (data / "history" / (first["id"] + ".png")).read_bytes()
    assert png[:8] == b"\x89PNG\r\n\x1a\n" and png[25] == 6, "alpha channel was lost"

    editor, on_canvas = board()
    text(editor, on_canvas(68, 82), "T", "REMOVE SAMPLE", end=on_canvas(300, 120))
    focus_canvas(editor)
    key(editor, "I")
    start, end = on_canvas(45, 60), on_canvas(320, 145)
    client.call("input", window=editor, events=[
        {"type": "pointerDown", "x": start[0], "y": start[1]},
        {"type": "pointerMove", "x": end[0], "y": end[1]},
        {"type": "pointerUp", "x": end[0], "y": end[1]},
    ])
    # The first local Vision request may load the system model cold.
    status(editor, "已修复 1 处", timeout=90)
    second, path = save(editor, 2)
    marks = json.loads(path.read_text())["Marks"]
    assert second["project"] and len(marks) == 2 and marks[-1]["Effect"], "Vision repair did not add a background patch"

    editor, on_canvas = board()
    text(editor, on_canvas(68, 82), "T", "qa-private@example.invalid", end=on_canvas(370, 114))
    focus_canvas(editor)
    key(editor, "CmdOrCtrl+Shift+R")
    status(editor, "已遮挡 1 处")
    third, path = save(editor, 3)
    assert not third.get("project") and not path.exists(), "a redacted history item retained its original"
    pdfs = list((data / "exports").glob("*.pdf"))
    assert len(pdfs) == 3 and all(pdf.read_bytes().startswith(b"%PDF-1.4") for pdf in pdfs)


def main():
    with tempfile.TemporaryDirectory(prefix="snipaste-extras-") as directory:
        temp = Path(directory)
        data = temp / "data"
        exports = data / "exports"
        exports.mkdir(parents=True)
        (data / "prefs.json").write_text(json.dumps({"outputFormat": "PDF", "saveDir": str(exports)}))
        binary = temp / "PinweldQA"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/pinweld"], check=True, cwd=ROOT)
        env = os.environ | {
            "PINWELD_DATA_DIR": str(data),
            "PINWELD_HISTORY_ON_START": "1",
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
                print("PASS: native whiteboard, text draft resize, sticker, watermark, PDF export, Vision repair and flattened privacy history")
            except Exception:
                log.seek(0)
                print(log.read())
                raise
            finally:
                process.terminate()
                process.wait(timeout=15)


if __name__ == "__main__":
    main()
