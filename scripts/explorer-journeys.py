#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Modified for k9+; see NOTICE.
"""Drive the resource browser and both pickers in a real, isolated terminal."""

import argparse
import copy
from datetime import datetime, timedelta, timezone
import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import threading

spec = importlib.util.spec_from_file_location("skins", Path(__file__).with_name("skin-journeys.py"))
skins = importlib.util.module_from_spec(spec)
spec.loader.exec_module(skins)
demo = skins.demo

NAMES = """
account-api-6ff54d5f9-dcpq7 account-api-6ff54d5f9-hk5jm account-api-6ff54d5f9-ptc3q
billing-events-68f7466879-hj9pj cache-primary-0 cache-replica-0
checkout-api-5d9cf56d7b-jz2vf checkout-api-5d9cf56d7b-z3jlt
currency-worker-945fb7647-zhw2p dashboard-655ccfdf7c-xg5sq email-outbox-5695fcc4f-qcb9p
gateway-7bc6fd7dc4-46fpq gateway-7bc6fd7dc4-9mvrk inventory-db-0
inventory-sync-688547b779-qpbcc order-api-5f7cdf68b8-4rqvw order-api-5f7cdf68b8-5zfwt
payment-scheduler-29516938-bfwvg product-catalog-767b7c56ff-fjpzz
recommendation-api-86ff6595cb-cz67b search-indexer-58fd454dc7-z8t9g session-store-0
""".split()
F1, F3, F4, F5 = "\x1bOP", "\x1bOR", "\x1bOS", "\x1b[15~"
F6, F7 = "\x1b[17~", "\x1b[18~"


def workloads(api):
    template = next(obj for obj in api.objects if obj["kind"] == "Pod")
    api.objects = [obj for obj in api.objects if obj["kind"] != "Pod"]
    states = {6: "CrashLoopBackOff", 10: "ImagePullBackOff", 18: "ContainerCreating", 20: "Pending"}
    now = datetime.now(timezone.utc)
    for i, name in enumerate(NAMES):
        pod = copy.deepcopy(template)
        age = timedelta(minutes=[763, 184, 37, 392, 309, 22, 160, 20][i % 8])
        pod["metadata"].update(name=name, uid=f"fixture-pod-{i}",
                               creationTimestamp=(now-age).strftime("%Y-%m-%dT%H:%M:%SZ"))
        pod["spec"].update(nodeName=f"worker-0{i%4+1}", serviceAccountName="default")
        status = pod["status"]
        status.update(podIP=f"10.42.{i%4+1}.{13+i}", qosClass="Burstable")
        container = status["containerStatuses"][0]
        if i != 6:
            container.pop("lastState", None)
        state = states.get(i)
        container.update(ready=not state, restartCount={6: 7, 3: 1}.get(i, 0),
                         state={"waiting": {"reason": state}} if state else {"running": {}})
        status.update(phase="Pending" if state and i != 6 else "Running",
                      conditions=[{"type": "Ready", "status": "False" if state else "True"}])
        api.objects.append(pod)


def journey(binary, output, api, width, height):
    demo.COLS, demo.ROWS = width, height
    with tempfile.TemporaryDirectory(prefix="k9plus-explorer-") as directory:
        terminal = demo.Terminal(binary, directory, api.server_port, command="pods apps",
                                 flags=["--readonly"], ui_config="    noIcons: true\n" if width == 80 else "")

        def expect(keys, *required, capture=None):
            if keys:
                terminal.keys(keys, .12)
            skins.wait_for(terminal, ["[RO]", "CONNECTED", *required])
            if capture:
                terminal.capture(output, f"{capture}-{width}", list(required))

        try:
            expect("", "4 flagged", "CrashLoopBackOff", "F1 Resources", "POD BOARD", "+ New tab", ". Quick look")
            expect(F6, "F6 Pod board")
            expect(F3, "7 / 22")
            if width == 80:
                assert "INSPECTOR" not in "\n".join(terminal.screen.display)
                expect(F4, "INSPECTOR")
            expect("", "INSPECTOR", NAMES[6], "CrashLoopBackOff", capture="explorer")
            expect(F3, NAMES[10], "11 / 22")
            expect(F5, NAMES[6], "7 / 22")
            if width == 80:
                expect(F4, "F4 Inspector")
            expect(F6, "POD BOARD", "18/22 ready", "F7 Next node", capture="board")
            if width > 80:
                expect("", "PLACEMENT", "> worker-03", "RECENT CHANGES", "■ ready", "! flagged", "· other")
            expect(F7, "4 / 22")
            expect(F3, "7 / 22")
            expect(F6, "F6 Pod board", "7 / 22")
            if width == 80:
                expect(F4, "INSPECTOR")
            expect(".", "QUICK LOOK", NAMES[6], "Enter Investigate", capture="preview")
            expect("j", "QUICK LOOK", "j/k", NAMES[7], "8 / 22")
            expect(F3, "QUICK LOOK", NAMES[10], "11 / 22")
            expect(F5, "QUICK LOOK", NAMES[6], "7 / 22", "Last exit 137", "OOMKilled")
            terminal.drain(2.2)  # A watch refresh must not overwrite the preview menu.
            assert "j/k" in terminal.screen.display[1] and "Filter Mode" not in terminal.screen.display[1]
            expect("\x03", "F1 Resources", "7 / 22")
            if width == 80:
                expect(F4, "F4 Inspector")
            expect("/checkout\r", "1 / 2")
            expect("\x1b[B", "2 / 2", NAMES[7][-5:])
            expect("+deployment", "New tab", "Deployment")
            expect("\r", "deployments(apps)", "payments-api", "Tab Next")
            expect("\x1b[Z", "2 / 2", NAMES[7][-5:], "deployments", capture="tabs")
            expect("\t", "deployments(apps)", "payments-api")
            expect("\x18", "2 / 2", NAMES[7][-5:], "F6 Pod board")
            expect("\x1b", "4 flagged")
            expect(F1 + "node", "Resources", "Node")
            expect("\x14", "nodes(", "Tab Next")
            expect("\x18", "4 flagged")
            expect("\x0flogs", "/ logs", "Logs Previous", "Ctrl-P Pin", capture="actions")
            expect("\x10\x15\t", "1 result", ">* Inspect", "Logs")
            expect("\x1b", "F1 Resources")
            expect("\x0fdelete", "Read-only mode", "Delete")
            expect("\x01", "No matching actions")
            expect("\x1b", "F1 Resources")
            expect(F1, "Workload", "Deployment", "Custom", ":v1/pods", capture="resources")
            expect("deployment\r", "deployments(apps)", "payments-api")
            return terminal.captures
        finally:
            terminal.close()


class MarkedPodHandler(skins.journeys.InvestigationHandler):
    """Advertise delete and journal any attempted writes without accepting them."""

    def reply(self, obj):
        for resource in obj.get("resources", []):
            if resource.get("name") == "pods":
                resource["verbs"].append("delete")
        super().reply(obj)


def marked_pod_journey(binary):
    api = skins.journeys.InvestigationAPI()
    api.RequestHandlerClass = MarkedPodHandler
    workloads(api)
    threading.Thread(target=api.serve_forever, daemon=True).start()
    demo.COLS, demo.ROWS = 120, 34
    try:
        with tempfile.TemporaryDirectory(prefix="k9plus-marked-") as directory:
            terminal = demo.Terminal(binary, directory, api.server_port, command="pods apps", flags=[])
            try:
                def expect(keys, *required):
                    if keys:
                        terminal.keys(keys, .2)
                    skins.wait_for(terminal, ["[RW]", *required])

                expect("", "4 flagged", NAMES[0])
                expect(" " + F3, "1 marked", "7 / 22")
                expect(".", "QUICK LOOK")
                expect("\x04 +\x18", "QUICK LOOK")
                expect("\x1b", "1 marked", "7 / 22")
                expect("\x1a", "1 marked (1 hidden)", "FAULTS ONLY")
                expect("\x0fkill", "Actions  1 marked (1 hidden)  apps/" + NAMES[0])
                expect("\x10\x15\t", "1 result", "Kill")
                expect("\r", "Confirm Kill", NAMES[0], "1 marked outside", "Cancel")
                expect("\x1b", "F1 Resources")
                expect("\x04", "Delete pods apps/" + NAMES[0], "1 marked outside")
                expect("\x1b", "F1 Resources")
            finally:
                terminal.close()
        writes = [r for r in api.requests if r["method"] in ("DELETE", "PUT", "PATCH")]
        if writes:
            raise AssertionError(f"Unconfirmed writes: {writes}")
    finally:
        api.stopped.set()
        api.shutdown()
        api.server_close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    marked_pod_journey(args.binary.resolve())
    api = skins.journeys.JourneyAPI()
    workloads(api)
    threading.Thread(target=api.serve_forever, daemon=True).start()
    try:
        captures = []
        for width, height in [(80, 24), (136, 34)]:
            captures.extend(journey(args.binary.resolve(), args.output, api, width, height))
        manifest = {"binary_sha256": hashlib.sha256(args.binary.read_bytes()).hexdigest(),
                    "result": "passed", "captures": captures}
        (args.output / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    finally:
        api.stopped.set()
        api.shutdown()
        api.server_close()


if __name__ == "__main__":
    main()
