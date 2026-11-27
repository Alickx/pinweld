#!/usr/bin/env python3
"""Exercise native pin groups, multi-selection and restart with synthetic captures."""
import base64
import json
import os
from pathlib import Path
import subprocess
import tempfile

from qa_history import Client, ROOT, wait


def exercise(client, start, stop, data):
    history, desk = start()
    index_path = data / "pin-workspace" / "index.json"

    def state():
        return json.loads(index_path.read_text()) if index_path.exists() else {}

    def records():
        return state().get("Pins") or []

    def windows():
        return [win for win in client.windows() if win["title"] == "贴图"]

    def state_label(text):
        return any(text in node.get("label", "") for node in client.nodes(desk))

    def click_row(label, mods=()):
        node = wait(lambda: next((node for node in client.nodes(desk)
                                  if node.get("label") == label and node.get("bounds")), None), label)
        bounds = node["bounds"]
        client.call("input", window=desk, events=[{
            "type": "click", "x": bounds["x"] + bounds["width"] / 2,
            "y": bounds["y"] + bounds["height"] / 2, "mods": mods,
        }])

    def key(window, value):
        client.call("input", window=window, events=[{"type": "key", "key": value}])

    def group_name(form, name):
        client.press(desk, form)
        client.call("act", window=desk, key="pin-group-name", action="setValue", text=name)
        client.press(desk, "pin-group-save")

    def capture_pin(start_at, end_at):
        known = {win["id"] for win in windows()}
        client.call("menu", window=history, path=["文件", "截图"])
        overlay = wait(lambda: client.window("截图"), "capture overlay")["id"]
        client.call("input", window=overlay, events=[
            {"type": "pointerDown", "x": start_at[0], "y": start_at[1]},
            {"type": "pointerMove", "x": end_at[0], "y": end_at[1]},
            {"type": "pointerUp", "x": end_at[0], "y": end_at[1]},
        ])
        key(overlay, "CmdOrCtrl+T")
        return wait(lambda: next((win for win in windows() if win["id"] not in known and win["visible"]), None), "new pin")

    group_name("pin-group-add", "收集箱")
    wait(lambda: state().get("Active") == "收集箱", "new active group persisted")
    first = capture_pin((100, 145), (296, 255))
    pin = first["id"]
    key(pin, "Shift+Right")
    key(pin, "=")
    client.call("input", window=pin, events=[{"type": "wheel", "x": 20, "y": 20, "dy": 150, "mods": ["ctrl"]}])
    key(pin, "5")
    wait(lambda: records() and records()[0]["Gray"] and records()[0]["Zoom"] > 1 and records()[0]["Opacity"] < 1,
         "pin position, zoom, opacity and filter published")
    assert records()[0]["X"] == first["bounds"]["x"] + 10
    second = capture_pin((310, 174), (547, 316))
    wait(lambda: len(records()) == 2 and all(win["visible"] for win in windows()), "both pins visible after another freeze")
    group_name("pin-group-rename", "资料")
    wait(lambda: state().get("Active") == "资料" and all(entry["Group"] == "资料" for entry in records()), "renamed group retained its pins")

    click_row("贴图 1")
    click_row("贴图 2", ["cmdOrCtrl"])
    wait(lambda: state_label("已选 2 张"), "two rows selected with Cmd-click")
    client.press(desk, "pin-hide")
    wait(lambda: all(not win["visible"] for win in windows()), "batch hide")
    client.press(desk, "pin-show")
    wait(lambda: all(win["visible"] for win in windows()), "batch show")
    client.press(desk, "pin-lock")
    wait(lambda: len(records()) == 2 and all(entry["Passthrough"] for entry in records()), "batch passthrough")
    client.press(desk, "pin-move-group")
    wait(lambda: len(records()) == 2 and all(entry["Group"] == "默认分组" for entry in records()), "batch reassignment")
    assert all(not win["visible"] for win in windows())
    click_row("默认分组")
    wait(lambda: all(win["visible"] for win in windows()), "group switch shows its pins")
    client.press(desk, "pin-select-all")
    client.press(desk, "pin-move-group")
    click_row("资料")
    wait(lambda: all(win["visible"] for win in windows()), "group switch keeps the pin windows")
    client.press(desk, "pin-select-all")
    client.press(desk, "pin-unlock")
    click_row("贴图 2")
    client.press(desk, "pin-hide")
    saved = wait(lambda: len(records()) == 2 and not records()[0]["Hidden"] and records()[1]["Hidden"] and
                 not any(entry["Passthrough"] for entry in records()) and state(), "mixed visibility saved")
    before = {win["id"]: win for win in windows()}
    assert before[pin]["visible"] and not before[second["id"]]["visible"]
    if target := os.environ.get("SNIPASTE_QA_PIN_WORKSPACE_PNG"):
        result = client.call("capture", window=desk)
        Path(target).write_bytes(base64.b64decode(result["png"]))

    stop()
    history, desk = start()
    wait(lambda: len(windows()) == 2 and state_label("资料 · 2 张"), "workspace restored in native windows")
    shown = wait(lambda: [win for win in windows() if win["visible"]], "active group visible after restart")
    assert len(shown) == 1 and shown[0]["bounds"] == before[pin]["bounds"], (shown, before)
    assert state() == saved, "restoration altered saved state"
    click_row("贴图 2")
    client.press(desk, "pin-session-only")
    wait(lambda: state_label("仅本次") and len(records()) == 1, "session-only pin removed from persistent set")
    wait(lambda: len(list((index_path.parent / "images").glob("*.png"))) == 1, "session-only image cleaned from the workspace")
    assert len(windows()) == 2, "session-only pin should still be usable"

    stop()
    history, desk = start()
    wait(lambda: len(windows()) == 1 and state_label("资料 · 1 张"), "session-only pin did not return")
    client.press(desk, "pin-group-delete")
    client.press(desk, "pin-confirm-group-delete")
    wait(lambda: state().get("Groups") == ["默认分组"] and records()[0]["Group"] == "默认分组", "delete moves pins to default")
    wait(lambda: state_label("默认分组 · 1 张"), "default group rendered after deletion")
    client.press(desk, "pin-select-all")
    wait(lambda: state_label("已选 1 张"), "remaining pin selected")
    client.press(desk, "pin-remove")
    wait(lambda: state_label("移除 1 张贴图？"), "removal confirmation")
    client.press(desk, "pin-confirm-remove")
    wait(lambda: not windows() and not records(), "batch removal tears down the window and saved record")


def main():
    with tempfile.TemporaryDirectory(prefix="snipaste-pins-") as temporary:
        temp = Path(temporary)
        binary = temp / "SnipasteQA"
        data = temp / "data"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/snipaste"], cwd=ROOT, check=True)
        env = os.environ | {
            "SNIPASTE_DATA_DIR": str(data),
            "SNIPASTE_HISTORY_ON_START": "1",
            "SNIPASTE_QA_FIXTURE": str(ROOT / "docs" / "screenshot.png"),
            "MYGO_AUTOMATION": str(temp / "app.sock"),
            "MYGO_ENV": "development",
        }
        env.pop("SNIPASTE_CAPTURE_ON_START", None)
        env.pop("SNIPASTE_DEMO", None)
        client = Client(temp / "app.sock")
        process = None
        with (temp / "app.log").open("w+") as log:
            def start():
                nonlocal process
                process = subprocess.Popen([str(binary)], env=env, cwd=ROOT, stdout=log, stderr=log)
                wait(lambda: (temp / "app.sock").exists(), "automation socket")
                history = wait(lambda: client.window("截图历史"), "history window")["id"]
                client.call("menu", window=history, path=["文件", "贴图工作区…"])
                desk = wait(lambda: client.window("贴图工作区"), "workspace window")["id"]
                wait(lambda: any(node.get("key") == "pin-group-add" and "disabled" not in node.get("states", [])
                                 for node in client.nodes(desk)), "workspace is ready")
                return history, desk

            def stop():
                nonlocal process
                if process is not None:
                    if process.poll() is None:
                        process.terminate()
                    process.wait(timeout=15)
                    wait(lambda: not (temp / "app.sock").exists(), "socket removal")
                    process = None

            try:
                exercise(client, start, stop, data)
                print("PASS: native pin groups, Cmd multi-selection, batch actions, window restoration and local asset cleanup")
            except Exception:
                log.seek(0)
                print(log.read())
                raise
            finally:
                stop()


if __name__ == "__main__":
    main()
