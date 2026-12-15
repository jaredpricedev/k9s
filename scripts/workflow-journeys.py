#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Modified for k9+; see NOTICE.
"""Exercise workflow discovery, retained tabs and document navigation over a real PTY."""

import argparse
import hashlib
import json
from pathlib import Path
import runpy
import tempfile
import threading

explorer = runpy.run_path(str(Path(__file__).with_name("explorer-journeys.py")))
skins, demo = explorer["skins"], explorer["demo"]
F3, F4, F5, F8 = explorer["F3"], explorer["F4"], explorer["F5"], "\x1b[19~"


def journey(binary, output, api, width, height):
    demo.COLS, demo.ROWS = width, height
    with tempfile.TemporaryDirectory(prefix="k9plus-workflows-") as directory:
        terminal = demo.Terminal(binary, directory, api.server_port, command="pods apps",
                                 flags=["--readonly"], ui_config="    noIcons: true\n" if width == 80 else "")

        def expect(keys, *required, capture=None):
            if keys:
                terminal.keys(keys, .20)
            skins.wait_for(terminal, ["[RO]", "CONNECTED", *required])
            if capture:
                terminal.capture(output, f"{capture}-{width}", list(required))

        try:
            expect("", "pods(apps)", "investigation-api", "CrashLoopBackOff")
            expect(F8, "Workflows", "Incident timeline", "Cluster pulse", capture="workflows")
            expect("rollout", "Select a native Deployment")
            expect("\r", "Workflows", "Select a native Deployment")
            expect("\x15timeline", "1 result", "Incident timeline")
            expect("\x10\x15\t", "1 result", "Incident timeline")
            expect("\r", "INCIDENT TIMELINE", "FailedScheduling", "OOMKilled", capture="timeline")
            expect("t", "Overview", "CURRENT FINDINGS")
            expect("t", "INCIDENT TIMELINE")
            expect("\x1b", "pods(apps)")
            expect(":workflows\r", "Workflows")
            expect("capacity\r", "Capacity review", "partial evidence", capture="capacity")
            expect("7", "USAGE / REQUESTS", "No fresh complete sample")
            if width > 100:
                expect("", "RETAINED RECORDS")
                expect(F4, "USAGE / REQUESTS")
                assert "RETAINED RECORDS" not in "\n".join(terminal.screen.display)
            expect("\x1b", "pods(apps)")
            expect("y", "metadata:", "spec:")
            if width > 100:
                expect(F3, "> metadata:")
                expect(F3, "> spec:", "OUTLINE", capture="yaml")
                expect(F5, "> metadata:")
                expect("/restart\r", "Match 1/")
            expect("\x1b", "pods(apps)")
            expect("d", "Containers:")
            if width > 100:
                expect(F3, "> IP:")
                expect(F3, "> Containers:", "OUTLINE", capture="describe")
            return terminal.captures
        finally:
            terminal.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    api = skins.journeys.InvestigationAPI()
    threading.Thread(target=api.serve_forever, daemon=True).start()
    try:
        captures = []
        for width, height in [(136, 34), (80, 24)]:
            captures.extend(journey(args.binary.resolve(), args.output, api, width, height))
        writes = [r for r in api.requests if r["method"] in ("DELETE", "PUT", "PATCH")]
        if writes:
            raise AssertionError(f"Unexpected writes: {writes}")
        manifest = {"binary_sha256": hashlib.sha256(args.binary.read_bytes()).hexdigest(),
                    "result": "passed", "captures": captures}
        (args.output / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    finally:
        api.stopped.set()
        api.shutdown()
        api.server_close()


if __name__ == "__main__":
    main()
