<!-- Modified for k9+; see NOTICE. -->

# From a symptom to evidence

Press **F8** or enter `:workflows`. Search for a symptom such as `OOM`, a
task such as `rollout`, or a command such as `:network-review`. The finder
uses the selected resource and destination. A disabled entry explains which
selection it needs. **Ctrl-A** hides unavailable entries, **Ctrl-P** pins a
favorite for this session, and **Tab** or **Shift-Tab** changes groups.
**Ctrl-U** clears the search. **Esc** closes the finder.

![Workflow finder for a selected Pod](evidence/workflows/workflows-136.png)

Use **F1** to find a resource, **Ctrl-O** for the current screen's actions,
and **?** for its key reference. In Help, **Tab** and **Shift-Tab** jump
between sections. You can still scroll individual rows or page up and down.

## Investigate a restart

1. Open Pods and use **F3** to find a flagged row. The inspector shows the
   namespace and resource identity. **F4** toggles the inspector.
2. Press **F8**, type `timeline` and press **Enter**. The newest observations
   appear first in UTC. A repeated event occupies one row at its last observed
   time. **x37** means Kubernetes reported 37 occurrences. Times from different
   nodes can disagree. Records without a reported time appear separately.
3. **2** opens container state, **3** opens events, **5** shows evidence and
   coverage, and **t** toggles the timeline. These views share a capture.
   Press **r** for a new observation. **l** opens the selected Pod's logs.
4. Press **g** to inspect related resources. Use **Tab** to filter by kind,
   **a** for all, **c** for coverage, and **n** or **p** for another page of
   evidence. Check the basis for a relationship before drawing conclusions
   about ownership or traffic.

![K3s worker with an exit and a repeated BackOff event](evidence/workflows/timeline-k3s.png)

In this [storefront exercise](explorer.md#try-the-storefront-lab), exit 78
and a BackOff event were clues. The worker log identified the missing
`QUEUE_NAME` setting. A timeline is a partial history of the retained
observation. It does not establish causality or retrieve deleted events.

## Compare live usage with requests

Open **Capacity** on a Namespace, Node, supported workload or Pod. Press
**7** for **Request fit**. Each bar compares one measured value with that
Pod's positive request. The bar fills at 100%. The number continues above
100%, which Kubernetes permits. Pods are ordered by their highest available
CPU or memory ratio. An unavailable measurement cannot produce a ratio.
Completed Pods are excluded.

![Namespace-level request fit from K3s](evidence/workflows/storefit-k3s.png)

These are single observations. Select a Pod and enter `:history-review`
to request a historical window from a configured metrics source. The
24 buckets show peak values within each series. A dot shows zero and a
blank shows no sample. Scales are local to each series. Provider mapping
and the identity of historical Pods with the same name remain unverified.

## Shortcuts by screen

| Screen | What to try |
| --- | --- |
| YAML, Describe and supported text reports | **F3** and **F5** move by section. **F4** toggles an outline on wider displays. Search, copy and save use the report content. |
| Capacity, Storage, Configuration, GitOps, Network, Maintenance, Backup and Operator | Use numbers or **Tab** to switch sections. Click the section list in a wide terminal. **F4** toggles the summary when space permits. Counts describe retained records, including partial results. |
| [Vault unseal](vault-unseal.md) | Select a Vault Pod or StatefulSet. **F2** reviews targets, **Enter** opens masked fields and **F9** starts the run. |
| Pulse | **F3** and **F5** visit flags and coverage problems. Trends keep up to 24 fresh observations per series. **c** changes chart mode in wide terminals with icons enabled. |
| XRay | **Left** collapses or moves to the parent. **Right** expands or moves to a child. **F3** and **F5** move between flagged branches. |
| Hubble peers | **m** freezes a map of observed, directed traffic. **Enter** drills into a group. **Esc** returns. **F3** and **F5** visit drops or errors. Requires [Hubble Relay](hubble.md). |
| Daily and Fleet | Daily shows related findings for the same captured identity. In Fleet press **d** to isolate differences and unknowns across two chosen contexts. |
| Rollout, Job and change set | Read observed replica counts, retained run history and the number of hidden selections. A filter with no matches leaves no row for Space to toggle. |
| Helm and Flux | Inspect release or revision fields. **r** opens Helm releases. **g** opens related resources in Flux. |
| Local sessions | Wide views show the selected destination and its recent lifecycle events. **Enter** opens the full receipt. |

[Terminal captures, test commands and scope](evidence/workflows/README.md)
