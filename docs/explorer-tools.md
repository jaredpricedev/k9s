<!-- Modified for k9+; see NOTICE. -->

# From a resource to a diagnosis

The strip below the resource title keeps the main tools visible. If your terminal intercepts function keys, enter the command in the second column.

| Key | Command | What to do |
| --- | --- | --- |
| F9 | `:glance` | Toggle the bottom drawer and move the selection. |
| F10 | `:packs` | Type a symptom or command. Tab changes groups, Ctrl-P pins a result and Enter opens it. |
| F11 | `:appboard` | Review saved applications in this context. Press **n** to track one. |

## Follow a failure

From Pods, press F3 to jump to the next flagged row. Open F9. A waiting reason, last exit and restart count can explain a crash even after Kubernetes has expired its events. The drawer prioritizes unready containers and shows up to two, followed by retained events for this UID. Press **l** to open logs or search for **previous** in F10. Opening the drawer alone never streams logs.

Workload controllers show selector matches with readiness problems first. Matching labels alone do not prove ownership. A TLS Secret shows public certificate details from the local cache. The drawer does not fetch Secrets or display key material. Other resources show recent events when available. Text and lists are bounded, so use the full review for details.

Glance temporarily takes the inspector's space. It waits 180 ms after a selection change, cancels superseded reads and can refresh on a redraw after 15 seconds. F9 closes it.

## Track applications

In F11 press **n**. Give the scope a name such as `checkout`, choose namespaces and enter a selector such as `app.kubernetes.io/name=checkout`. Save the workspace and return to Apps. Existing named workspaces for the active context appear automatically. The dashboard uses the workspace resource kinds and collection limits. It does not infer app membership from resource names or query other contexts.

Press **r** for a new snapshot. Each refresh has a 30-second budget across scopes. Compare findings and completed reads before interpreting a quiet app. **Partial** and **Unknown** indicate missing evidence. **Empty** means no matching objects. **No findings** only covers the checks performed. Enter sets the active local workspace and opens its findings.

## Add a local troubleshooting pack

F10 includes built-in reviews, targeted kubectl queries and matching local plugins. A Pod offers previous or recent logs, a Service offers EndpointSlices and supported rollout controllers offer revision history. Built-in kubectl commands open up to 32 KiB of successful output in a scrollable view. Esc returns to the list. External commands require confirmation when launched here. Review the context, selection and command before continuing. A CLI lookup by name can still observe a replacement resource.

For a multi-step pack, save this file locally as `pod-check.sh`.

```bash
#!/usr/bin/env bash
set -euo pipefail
export KUBECONFIG="${1:?pass the kubeconfig path}"
k=(kubectl --context "${2:?context}" --namespace "${3:?namespace}" --request-timeout=12s)
pod=${4:?pod}
"${k[@]}" get pod "$pod" -o wide
"${k[@]}" events --for "pod/$pod" --types=Warning
"${k[@]}" logs "$pod" --all-containers --tail=40 --prefix
if [[ -t 0 ]]; then read -rp "Press Enter to return to k9+ " _; fi
```

Add the entry under `plugins` in your local `plugins.yaml`, adjusting the absolute path and choosing an unused shortcut.

```yaml
plugins:
  pod-check:
    shortCut: Shift-K
    description: Pod check with warnings and recent logs
    scopes: [pods]
    command: bash
    confirm: true
    args:
      - /absolute/path/pod-check.sh
      - $KUBECONFIG
      - $CONTEXT
      - $NAMESPACE
      - $NAME
```

Start k9+ with an explicit kubeconfig path. Select a Pod, open F10 and search for **Pod check**. Only install scripts you trust. Local scripts control their own credentials, destinations and side effects. Read-only mode cannot sandbox Bash. Mark mutating plugins as dangerous. Logs and events may contain sensitive data.
