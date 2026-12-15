<!-- Modified for k9+; see NOTICE. -->

# Workflow verification

## Live K3s

These 150×42 terminal frames came from the read-only build at
`21b4ace162f80f534e9772a7e400c05311a30a1a` in a three-node iximiuz Labs
K3s cluster running `v1.37.3+k3s1` on 2026-12-13 UTC. The
[storefront workloads](../../examples/storefront.py) are synthetic.
The API responses, timestamps, scheduling, resource samples and controller
conditions are real. Frames were captured with `tmux capture-pane -eNp`
and drawn with the repository's terminal renderer.

| Screen | Captured observation | Terminal cells |
| --- | --- | --- |
| [Incident timeline](timeline-k3s.png) | The payment worker had a prior exit 78. The BackOff event had a count of 37. | [Text](timeline-k3s.txt) |
| [Rollout](release-k3s.png) | One updated replica. Unreported ready and available counts have question marks. | [Text](release-k3s.txt) |
| [Request fit](storefit-k3s.png) | 17 of 19 visible active Pods had fresh complete measurements. | [Text](storefit-k3s.txt) |

[Repeat the lab](../../explorer.md#try-the-storefront-lab) and follow the
[keyboard walkthrough](../../workflows.md). Timing and counts will vary.

## Disposable API

The following captures came from a real pseudo-terminal driven by
`scripts/workflow-journeys.py` against a local API fixture. They use the
source from the same commit. [Manifest and binary digest](manifest.json).

| Flow | Wide | Narrow, icons disabled |
| --- | --- | --- |
| F8 discovery and target restrictions | [136×34](workflows-136.png) | [80×24](workflows-80.png) |
| Grouped scheduling event and OOM termination | [136×34](timeline-136.png) | [80×24](timeline-80.png) |
| Capacity with unavailable metrics | [136×34](capacity-136.png) | [80×24](capacity-80.png) |
| Document navigation | [YAML](yaml-136.png) · [Describe](describe-136.png) | Keyboard checks |

With the same Pillow and pyte dependencies as the other terminal tests,
run the following commands from the repository root.

```sh
make build
python3 scripts/workflow-journeys.py --binary execs/k9plus --output /tmp/k9plus-workflows
```

The script checks that Enter leaves an incompatible rollout disabled,
opens a pinned timeline, switches retained tabs, checks missing samples,
navigates document sections and fails on unexpected PATCH, PUT or DELETE
requests. The live exercise did not use Hubble Relay, an external history
provider or a production cluster. Those views have synthetic test coverage.
