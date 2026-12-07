#!/usr/bin/env python3
"""Verify native update install transitions cleanly into App.Relaunch without hanging."""
import os
from pathlib import Path
import subprocess
import tempfile

from qa_history import Client, ROOT, wait

DEV_RELAUNCH_EXIT_CODE = 75


def exercise(client, history, process, marker):
    client.call("menu", window=history, path=["文件", "检查更新…"])
    update_win = wait(lambda: client.window("检查更新"), "update window")["id"]
    wait(
        lambda: any(
            node.get("key") == "update-install" and "disabled" not in node.get("states", [])
            for node in client.nodes(update_win)
        ),
        "update available button",
    )
    client.press(update_win, "update-install")
    wait(lambda: marker.exists() and marker.read_text().strip() == "9.9.9", "synthetic install completion")
    try:
        code = process.wait(timeout=10)
    except subprocess.TimeoutExpired as exc:
        raise AssertionError("app hung instead of exiting to relaunch after update install") from exc
    assert code == DEV_RELAUNCH_EXIT_CODE, f"expected relaunch exit code {DEV_RELAUNCH_EXIT_CODE}, got {code}"


def main():
    with tempfile.TemporaryDirectory(prefix="pinweld-updater-qa-") as temporary:
        temp = Path(temporary)
        binary = temp / "PinweldQA"
        data = temp / "data"
        marker = temp / "installed.txt"
        sock = temp / "app.sock"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/pinweld"], cwd=ROOT, check=True)
        env = os.environ | {
            "PINWELD_DATA_DIR": str(data),
            "PINWELD_HISTORY_ON_START": "1",
            "PINWELD_QA_UPDATE_VERSION": "9.9.9",
            "PINWELD_QA_UPDATE_MARKER": str(marker),
            "MYGO_AUTOMATION": str(sock),
            "MYGO_ENV": "development",
            "MYGO_DEV": "1",
        }
        env.pop("PINWELD_CAPTURE_ON_START", None)
        env.pop("PINWELD_DEMO", None)
        client = Client(sock)
        with (temp / "app.log").open("w+") as log:
            process = subprocess.Popen([str(binary)], env=env, cwd=ROOT, stdout=log, stderr=log)
            try:
                wait(lambda: sock.exists(), "automation socket")
                history = wait(lambda: client.window("截图历史"), "history window")["id"]
                exercise(client, history, process, marker)
                print("PASS: native updater install unblocks update window OnClose and completes App.Relaunch")
            except Exception:
                log.flush()
                log.seek(0)
                print(log.read())
                raise
            finally:
                if process.poll() is None:
                    process.terminate()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=5)


if __name__ == "__main__":
    main()
