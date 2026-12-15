<!-- Modified for k9+; see NOTICE. -->

# Resource explorer terminal captures

## Live K3s terminal

[Incident screenshot](board-k3s.png) · [Text version](board-k3s.txt) · [Recovery recording](recovery.gif)

On 2026-12-13 UTC the read-only binary ran in a 150×42 tmux terminal
against a disposable three-node iximiuz Labs K3s cluster
(`v1.37.3+k3s1`). The cluster, scheduling, probes, restart counts, metrics
and watch updates were live. The [storefront workloads](../../examples/storefront.py)
and their application logs were synthetic.

The still shows the crash loop on the first board build
(`c0d4c99f90929bc32cea5ec57da984cd131f99d9`). The recording comes from
a second run on `ddff8b2dfae96b710e443ce39a65f24d0a4e2b44`. It uses
selected terminal frames, held for readability. Playback time does not measure
cluster or application latency. Frames came from `tmux capture-pane -eNp`
and the terminal renderer in `scripts/capture-demo.py`.

The payment worker exited with code 78. Pressing F3 in its logs and then
Enter exposed the missing `QUEUE_NAME` field. A separate shell applied
the healthy manifests. The board moved from 16/19 through 18/19 to 19/19
ready. Kubernetes reported all ten Deployments available. Reapplying the
original manifests restored the three failures. [Recreate the scenario](../../explorer.md#try-the-storefront-lab).

## Local API fixture

The real k9plus binary ran in a pseudo-terminal in read-only mode against
a loopback Kubernetes API fixture with 22 synthetic Pods. Four rows had
failing readiness checks. Each PNG renders the terminal's emitted cells.
The text files contain the corresponding character rows.

| Screen | 136×34 | 80×24, no icons |
| --- | --- | --- |
| Explorer after F3 | [Side inspector](explorer-136.png) · [Text](explorer-136.txt) | [F4 stacked inspector](explorer-80.png) · [Text](explorer-80.txt) |
| F6 | [Pod board](board-136.png) · [Text](board-136.txt) | [Pod board](board-80.png) · [Text](board-80.txt) |
| Ctrl-O, search for logs | [Actions](actions-136.png) · [Text](actions-136.txt) | [Actions](actions-80.png) · [Text](actions-80.txt) |
| F1 | [Resources](resources-136.png) · [Text](resources-136.txt) | [Resources](resources-80.png) · [Text](resources-80.txt) |

The journey checks forward and backward fault navigation, responsive
inspection, the Pod board and node navigation, pinning, read-only action filtering and opening Deployments.
It uses temporary application directories and its own kubeconfig. These
checks cover a fixture and do not measure human performance or live-cluster
behavior.

The current journey also opens and cancels Kill and Delete with a hidden
marked Pod in a separate write-enabled terminal. Its disposable API rejects
writes and the test checks the request journal for unexpected mutations.
The eight screenshots above come from the read-only journeys.

## Reproduce the fixture captures

Captured 2026-12-13 UTC from source commit
`ddff8b2dfae96b710e443ce39a65f24d0a4e2b44` on Linux amd64 with a four-CPU
quota, Go 1.25.8, Python 3.12.14 and DejaVu Sans Mono. The [manifest](manifest.json)
records the binary SHA-256, screen sizes, checks and capture times. Run from a
checkout of that revision with the font installed and a Python virtual
environment active.

```sh
python -m pip install -r scripts/terminal-requirements.txt
mkdir -p execs
CGO_ENABLED=0 go build -tags netgo \
  -ldflags "-w -s -X github.com/derailed/k9s/cmd.commit=$(git rev-parse --short HEAD)" \
  -o execs/k9plus .
python scripts/explorer-journeys.py --binary ./execs/k9plus --output /tmp/k9plus-explorer
```
