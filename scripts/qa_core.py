#!/usr/bin/env python3
"""Drive both scroll axes and local content results in the native App."""
import argparse
import base64
from io import BytesIO
import json
import os
from pathlib import Path
import random
import subprocess
import tempfile
from zipfile import ZipFile

from openpyxl import load_workbook
from PIL import Image, ImageChops, ImageDraw, ImageFont

from qa_history import Client, ROOT, wait


def fixtures(folder, horizontal):
    width, height, head, tail = 740, 325, 28, 18
    offsets = [0, 133, 255, 380]
    body = Image.new("RGB", (width, height - head - tail + offsets[-1]), "white")
    writer = ImageDraw.Draw(body)
    randomizer = random.Random(34)
    for line in range(body.height):
        color = tuple(randomizer.randrange(40, 180) for _ in range(3))
        writer.line((5, line, 94, line), fill=color)
    font = ImageFont.truetype("/System/Library/Fonts/Supplemental/Arial.ttf", 35)
    values = [
        ("Product", "Units", "Depot"),
        ("Apples", "104", "London"),
        ("Mangoes", "318", "Paris"),
        ("Pears", "502", "Rome"),
        ("Oranges", "203", "Tokyo"),
        ("Plums", "701", "Osaka"),
        ("Bananas", "189", "Boston"),
    ]
    for row, values_row in enumerate(values):
        top = 31 + row * 87
        writer.rectangle((122, top, 725, top + 87), outline="#515863", width=2)
        for column, value in enumerate(values_row):
            left = (122, 386, 525)[column]
            writer.line((left, top, left, top + 87), fill="#515863", width=2)
            writer.text((left + 16, top + 21), value, "#142337", font=font)

    def viewport(offset, length):
        frame = Image.new("RGB", (width, length), "#245696")
        ImageDraw.Draw(frame).rectangle((0, 0, width, head - 1), fill="#151f33")
        frame.paste(body.crop((0, offset, width, offset + length - head - tail)), (0, head))
        return frame.transpose(Image.Transpose.TRANSPOSE) if horizontal else frame

    paths = []
    for index, offset in enumerate(offsets):
        path = folder / f"frame-{index}.png"
        viewport(offset, height).save(path)
        paths.append(str(path))
    return os.pathsep.join(paths), viewport(0, height + offsets[-1])


def exercise(client, history, folder, horizontal, expected, scroll_only):
    def key(window, value):
        client.call("input", window=window, events=[{"type": "key", "key": value}])

    def node(window, name):
        return next((item for item in client.nodes(window) if item.get("key") == name), None)

    def visible_text(window, value):
        return any(value in item.get("label", "") for item in client.nodes(window))

    def ready(window, name):
        item = node(window, name)
        return item is not None and "disabled" not in item.get("states", [])

    def segment(window, label):
        item = wait(lambda: next((item for item in client.nodes(window) if item.get("label") == label), None), label)
        if "press" in item.get("actions", []):
            client.call("act", window=window, id=item["id"], action="press")
        else:
            bounds = item["bounds"]
            point = {"x": bounds["x"] + bounds["width"] / 2, "y": bounds["y"] + bounds["height"] / 2}
            client.call("input", window=window, events=[{"type": "pointerDown", **point}, {"type": "pointerUp", **point}])

    def window(title):
        return wait(lambda: client.window(title), title)["id"]

    item = "截图" if horizontal else "滚动长截图…"
    client.call("menu", window=history, path=["文件", item])
    capture = window("截图")
    client.call("input", window=capture, events=[
        {"type": "pointerDown", "x": 180, "y": 180},
        {"type": "pointerMove", "x": 556, "y": 349},
        {"type": "pointerUp", "x": 556, "y": 349},
    ])
    wait(lambda: visible_text(capture, "截图工具栏"), "selected source viewport")
    key(capture, "CmdOrCtrl+L" if horizontal else "Return")
    panel = window("滚动长截图")
    assert client.window("截图") is None
    outline = window("长截图选区")
    outline_png = base64.b64decode(client.call("capture", window=outline)["png"])
    with Image.open(BytesIO(outline_png)) as image:
        alpha = image.convert("RGBA").getchannel("A")
        assert alpha.getpixel((image.width // 2, image.height // 2)) == 0, "outline obscures the selected page"
        assert alpha.getextrema()[1] == 255, "outline has no visible border"
    if horizontal:
        segment(panel, "横向 →")
    client.press(panel, "scroll-toggle")
    width, height = expected.size
    wait(lambda: visible_text(panel, f"4 段 · {width} × {height} px"), "aligned frames", timeout=25)
    wait(lambda: ready(panel, "scroll-copy"), "export controls after automatic end detection")
    wait(lambda: client.window("长截图选区") is None, "outline gone")
    client.press(panel, "scroll-copy")
    index = folder / "data" / "history" / "index.json"
    entry = wait(lambda: json.loads(index.read_text())["entries"][0] if index.exists() else None, "long screenshot history")
    assert entry["action"] == "长截图" and entry["width"] == width and entry["height"] == height
    actual = Image.open(folder / "data" / "history" / (entry["id"] + ".png")).convert("RGB")
    assert ImageChops.difference(actual, expected).getbbox() is None, "long capture output changed pixels"

    screenshots = os.environ.get("PINWELD_QA_CORE_PNG_DIR")
    if screenshots:
        target = Path(screenshots)
        target.mkdir(parents=True, exist_ok=True)
        suffix = "horizontal" if horizontal else "vertical"
        (target / f"scroll-{suffix}.png").write_bytes(base64.b64decode(client.call("capture", window=panel)["png"]))
    if horizontal or scroll_only:
        client.press(panel, "scroll-close")
        wait(lambda: client.window("滚动长截图") is None, "scroll closed")
        return

    client.press(panel, "scroll-understand")
    recognition = window("图片内容理解")
    try:
        wait(lambda: visible_text(recognition, "识别完成") or visible_text(recognition, "识别失败") or
             visible_text(recognition, "没有识别到"), "Vision OCR", timeout=50)
        assert visible_text(recognition, "识别完成")
    except Exception:
        print(json.dumps(client.nodes(recognition), ensure_ascii=False, indent=2))
        raise
    assert ready(recognition, "understand-word"), client.nodes(recognition)
    assert visible_text(recognition, "版面分析"), "did not exercise the macOS 26 document API"
    if screenshots:
        (target / "understanding.png").write_bytes(base64.b64decode(client.call("capture", window=recognition)["png"]))
    client.press(recognition, "understand-word")
    docx = folder / "recognized.docx"
    wait(docx.exists, "Word export")
    with ZipFile(docx) as archive:
        text = archive.read("word/document.xml").decode()
        assert "Apples" in text and "Bananas" in text
    decoded = subprocess.check_output(["textutil", "-convert", "txt", "-stdout", str(docx)], text=True)
    assert "Apples" in decoded and "Bananas" in decoded

    segment(recognition, "表格")
    wait(lambda: ready(recognition, "understand-excel"), "recognized table export")
    client.press(recognition, "understand-excel")
    xlsx = folder / "recognized.xlsx"
    wait(xlsx.exists, "Excel export")
    with BytesIO(xlsx.read_bytes()) as workbook_stream:
        workbook = load_workbook(workbook_stream, read_only=True, data_only=True)
        rows = list(workbook.active.values)
        workbook.close()
    assert any(list(row[:3]) == ["Apples", "104", "London"] for row in rows), rows
    assert any(list(row[:3]) == ["Bananas", "189", "Boston"] for row in rows), rows

    segment(recognition, "公式")
    wait(lambda: ready(recognition, "understand-formula"), "formula tab")
    client.call("act", window=recognition, key="understand-formula", action="setValue", text="x^2 + y_1 = 3")
    client.press(recognition, "understand-latex")
    wait(lambda: ready(recognition, "understand-copy-latex"), "LaTeX conversion")
    client.press(recognition, "understand-copy-latex")
    wait(lambda: subprocess.check_output(["pbpaste"], text=True) == "x^{2} + y_{1} = 3", "LaTeX clipboard")

    segment(recognition, "翻译")
    wait(lambda: ready(recognition, "understand-translate"), "translation tab")
    client.press(recognition, "understand-translate")
    wait(lambda: visible_text(recognition, "尚未安装语言包") or visible_text(recognition, "已完成本机翻译"),
         "native translation or missing model guidance", timeout=44)
    print("Translation: " + ("missing language assets handled" if visible_text(recognition, "尚未安装语言包") else "translated locally"))
    client.press(recognition, "understand-close")
    wait(lambda: client.window("图片内容理解") is None, "content window closes")
    client.press(panel, "scroll-close")
    wait(lambda: client.window("滚动长截图") is None, "scroll window closes")

    client.call("menu", window=history, path=["文件", "截图"])
    capture = window("截图")
    key(capture, "3")
    wait(lambda: visible_text(capture, "截图工具栏"), "full screen selection")
    key(capture, "CmdOrCtrl+Alt+R")
    recognition = window("图片内容理解")
    wait(lambda: client.window("截图") is None, "recognition closes the selection")
    client.press(recognition, "understand-close")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--scroll-only", action="store_true", help="skip unrelated content-understanding checks")
    scroll_only = parser.parse_args().scroll_only
    with tempfile.TemporaryDirectory(prefix="snipaste-core-") as temporary:
        temp = Path(temporary)
        binary = temp / "PinweldCoreQA"
        subprocess.run(["go", "build", "-tags", "e2e", "-o", str(binary), "./cmd/pinweld"], cwd=ROOT, check=True)
        for axis in (False, True):
            folder = temp / ("horizontal" if axis else "vertical")
            folder.mkdir()
            paths, expected = fixtures(folder, axis)
            env = os.environ | {
                "PINWELD_DATA_DIR": str(folder / "data"),
                "PINWELD_HISTORY_ON_START": "1",
                "PINWELD_QA_FIXTURE": paths.split(os.pathsep)[0],
                "PINWELD_QA_SCROLL_FRAMES": paths,
                "PINWELD_QA_EXPORT_DIR": str(folder),
                "MYGO_AUTOMATION": str(folder / "app.sock"),
                "MYGO_ENV": "development",
            }
            env.pop("PINWELD_CAPTURE_ON_START", None)
            env.pop("PINWELD_DEMO", None)
            client = Client(folder / "app.sock")
            with (folder / "app.log").open("w+") as log:
                process = subprocess.Popen([str(binary)], env=env, cwd=ROOT, stdout=log, stderr=log)
                try:
                    wait(lambda: (folder / "app.sock").exists(), "automation socket")
                    history = wait(lambda: client.window("截图历史"), "history window")["id"]
                    exercise(client, history, folder, axis, expected, scroll_only)
                except Exception:
                    log.seek(0)
                    print(log.read())
                    raise
                finally:
                    process.terminate()
                    process.wait(timeout=15)
        print("PASS: native vertical/horizontal automatic stitching and transparent selection")
        if not scroll_only:
            print("PASS: Vision OCR, Word/Excel readback, LaTeX and local translation availability")


if __name__ == "__main__":
    main()
