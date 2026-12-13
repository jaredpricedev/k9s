<!-- Modified for k9+; see NOTICE. -->

# Resource explorer terminal captures

The real k9plus binary ran in a pseudo-terminal in read-only mode against
a loopback Kubernetes API fixture with 22 synthetic Pods. Four rows had
failing readiness checks. Each PNG renders the terminal's emitted cells.
The text files contain the corresponding character rows.

| Screen | 136×34 | 80×24, no icons |
| --- | --- | --- |
| Explorer after F3 | [Side inspector](explorer-136.png) · [Text](explorer-136.txt) | [F4 stacked inspector](explorer-80.png) · [Text](explorer-80.txt) |
| Ctrl-O, search for logs | [Actions](actions-136.png) · [Text](actions-136.txt) | [Actions](actions-80.png) · [Text](actions-80.txt) |
| F1 | [Resources](resources-136.png) · [Text](resources-136.txt) | [Resources](resources-80.png) · [Text](resources-80.txt) |

The journey checks forward and backward fault navigation, responsive
inspection, pinning, read-only action filtering and opening Deployments.
It uses temporary application directories and its own kubeconfig. These
checks cover a fixture and do not measure human performance or live-cluster
behavior.

The current journey also opens and cancels Kill and Delete with a hidden
marked Pod in a separate write-enabled terminal. Its disposable API rejects
writes and the test checks the request journal for unexpected mutations.
This check was added after the six read-only captures below were recorded.

## Reproduce

Captured 2026-12-13 UTC from source commit
`70608c161ec582a0b4c320f3812d980915f86ab3` on Linux amd64 with a four-CPU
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
