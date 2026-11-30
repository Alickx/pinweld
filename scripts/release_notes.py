#!/usr/bin/env python3
"""Print the CHANGELOG.md section for a version, as mygo's update notes read it."""

import argparse
import pathlib
import sys


def notes(changelog: str, version: str) -> str:
    version = version.removeprefix("v")
    collected: list[str] = []
    inside = False
    for line in changelog.replace("\r\n", "\n").split("\n"):
        if line.startswith("## "):
            if inside:
                break
            fields = line[3:].split()
            heading = fields[0] if fields else ""
            if heading.startswith("["):
                heading = heading[1:].split("]", 1)[0]
            inside = heading.removeprefix("v") == version
            continue
        if inside:
            collected.append(line)
    return "\n".join(collected).strip()


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version", help="release version, with or without a leading v")
    parser.add_argument("--changelog", default="CHANGELOG.md", help="changelog file (default: CHANGELOG.md)")
    parser.add_argument("--out", help="write the notes to this file instead of stdout")
    args = parser.parse_args()

    text = pathlib.Path(args.changelog).read_text(encoding="utf-8")
    body = notes(text, args.version)
    if not body:
        print(
            f'{args.changelog} has no notes for {args.version}: add a "## {args.version}" section',
            file=sys.stderr,
        )
        return 1
    body += "\n"
    if args.out:
        pathlib.Path(args.out).write_text(body, encoding="utf-8")
    else:
        sys.stdout.write(body)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
