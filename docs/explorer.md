<!-- Modified for k9+; see NOTICE. -->

# Resource explorer

## Work across resources

On a top-level Kubernetes list, press **+** to choose another resource.
Type a name and press **Enter**. From the regular **F1** picker, **Ctrl-T**
opens the highlighted resource in a new tab. **Enter** there replaces
the current view as before.

| Key | On a resource list |
| --- | --- |
| **Tab** / **Shift-Tab** | Cycle through open tabs. With one tab, open the new tab picker. |
| **Ctrl-X** | Close the active tab. The last tab stays open. |
| **.** | Open Quick Look. Move with **j/k**, arrow keys, **F3/F5** or the mouse wheel. |
| **Esc** | Close Quick Look on the current selection. The filter and marks stay in place. |
| **Enter** in Quick Look | On a Pod with a known UID, open its read-only investigation. |

Up to eight resource tabs can share a context. Returning to one restores
its namespace, query, sort, board and inspector preferences. k9+ starts
a fresh list and checks the previous selection against the current object
UID. If the object changed, check the current row before acting. Marks
are cleared when leaving a tab. Background tabs keep no running browser
watch or stored API objects. Changing context or replacing a cluster
session clears the tabs. Use **Esc** to leave nested views before switching.
Inside prompts, pickers and forms, **Tab** keeps its local meaning.

Quick Look uses the current table. On Pods it can also show the most
recent exit of up to two containers from the local cache. A missing exit
record means the cache has no matching record to show. Opening the
preview itself makes no additional Kubernetes request.

[Compare the dashboard, Quick Look and dense table](evidence/tabs/README.md)

## From a Pod list to the first failure

1. Press **F2** to check the full context, namespace and connection. The header
   shows `[RO]` for read-only mode and `[RW]` when k9+ allows writes. Kubernetes
   permissions still apply. A configured production context also shows
   `PRODUCTION`.
2. Press **F1**, type `pod` and choose Pod with **Enter**. Use `/` to filter
   the table if needed.
3. Press **F3** to select the next flagged Pod. **F5** goes back. Both wrap in
   the current sort order and keep the filter, other rows and marks intact.
4. Check readiness, restarts and the reported reason in the inspector.
   **F4** shows or hides it. On a small screen, it opens below the table.
5. Press **Ctrl-O**, type `logs` and choose current or previous logs. In the
   [log workbench](log-workbench.md), **F3** and **F5** move between warnings
   and errors in the displayed entries. A match freezes the live view while
   collection continues. Press `s` to resume.

![A selected Pod with a failing readiness check and seven restarts](evidence/explorer/explorer-136.png)

## Follow placement and recovery

The board opens with Pods when space permits. Headless mode starts with
the table. Switch layouts with **F6** or search for `Pod board` in **Ctrl-O**.
The table keeps its cursor, marks and commands. A filter such as
`/payment` or **Ctrl-Z** narrows both the table and the board.

![Pod board during a three-node K3s incident](evidence/tabs/board.png)

- **F7** visits nodes by name, then Pods without a node assignment. It
  selects the first flagged Pod on that node, or its first result if none
  are flagged. Only nodes in the current results appear.
- The highlighted marker follows the cursor. A `!` means at least one Pod
  in that cell is flagged. With mouse support enabled, click a node name
  or a marker. A grouped marker selects its first flagged Pod when possible.
- **Ready** counts running Pods with all containers ready and no failing
  check. Completed Jobs do not count as running. The ring shows the ready
  percentage, rounded down. In the compact summary, the restart bar shows
  the fraction of Pods with a nonzero restart count. Restart totals belong
  to the current Pods and can fall when Kubernetes replaces a Pod.
- **CPU** and **memory** sum reported table values in millicores and MiB.
  The compact bars show sample coverage. For example, `17/19 sampled` excludes
  two Pods from that total. If there are no samples the value is `n/a`.
  These sums can differ from cluster totals due to scope, timing and rounding.
- **Pod peaks** in the wide inspector compares Pods in table order.
  Each row scales to its own largest value. For more than 24 results,
  each position shows the largest sample in one group of adjacent rows.
  A dot indicates no sample, a dash means zero, and the highlighted
  position follows the selected Pod. The horizontal axis follows the
  current sort order, with no time axis.
- **Recent changes** in the side inspector holds up to five observed changes
  to result membership, status, readiness or restarts. Times are local
  observation times. A Pod leaving the results can have several causes.
  Use Kubernetes events for a fuller history. Changing filters, namespace
  or session resets the list. Closing the board clears it.

The board reads the current table without opening another watch. Short
terminals drop the placement rows first, then the summary. Hide the stacked
inspector with **F4** to make room.

## Try the storefront lab

Use a disposable Linux Kubernetes cluster with a fresh `storefront` namespace.
Run these commands from the repository root. The example creates ten
Deployments and nine internal Services. The 19 BusyBox Pods use synthetic
traffic and logs. Three workloads deliberately fail. Metrics are optional.

```sh
kubectl config current-context
kubectl create namespace storefront
python3 docs/examples/storefront.py | kubectl apply -f -
k9plus --readonly -n storefront -c pods
```

Once the other workloads settle, use **F3** to visit the
three failures. Open the payment worker with `l`, then press **F3** and
**Enter** to inspect the error. The parsed field names `QUEUE_NAME`.
Press **Esc** twice to return to the board.

| Workload | What to look for | Cause |
| --- | --- | --- |
| fulfillment | Pending, in Unassigned | Its node selector matches no lab node. |
| payment-worker | Error or CrashLoopBackOff, exit 78 | The queue name is missing. |
| recommendations | Running, 0/1 ready | The HTTP readiness probe requests a missing path. |

In a second shell on the same disposable cluster, apply the healthy version.
Follow rollout progress in the first shell until all 19 Pods are ready.

```sh
python3 docs/examples/storefront.py --healthy | kubectl apply -f -
kubectl -n storefront get deployments
```

Reapply the original manifest to replay the incident. When finished,
discard the lab or remove only the example workloads with
`python3 docs/examples/storefront.py | kubectl delete -f -`.

[Watch the recorded recovery](evidence/explorer/recovery.gif) · [Capture details](evidence/explorer/README.md)

## Read the table

The count and strip above the headers use the same checks as **Ctrl-Z**
(faults only). The strip maps the current sorted results from left to right.
A vertical mark (`!` in text-only mode) means at least one row in that
section is flagged. The highlighted section contains the selection. The number
counts individual flagged rows, even when several share a mark. A check can
flag a Pod still starting up. Zero flags only covers checks in these results.
Tables without these checks omit the count and strip.

The inspector uses a limited set of fields from the selected table row.
Moving the cursor causes no extra Kubernetes reads. When space permits the
pane includes the check message and shortcuts. Use `d` to describe a Pod,
`y` to read its YAML or `:troubleshoot` to collect a separate snapshot.

At 120 columns with 16 rows of content the inspector opens automatically on
the right. **Ctrl-W** makes room for wide columns by hiding the automatic
pane. A manual **F4** choice stays with the browser across resizes. Smaller
layouts need at least 42 columns and 12 rows of content to show a stacked
pane. **Ctrl-E** toggles the full header and **Ctrl-G** toggles the path.
See [terminal sizing and skins](presentation.md).

## Review the target before a change

**Space** marks a row. **Ctrl-Space** marks the range from an existing mark
to the cursor, including both endpoints. A `>*` cursor is also marked.
Filtering or jumping to a fault keeps the marks. The header shows how many
are hidden by the current results. `Ctrl-\` clears all marks.

When marks exist, check the **Ctrl-O** title as you move between actions.
For example, Describe follows the cursor, while Delete and Kill act on the
marked set. For a single mark the title names the target even when a filter
hides it. Review the confirmation and use **PgUp** and **PgDn** to inspect
long lists of targets.

**Ctrl-K** on Pods now asks for confirmation before requesting deletion
with a one-second grace period. **Esc** cancels. If Kubernetes replaces a
marked Pod with another Pod of the same name, the guarded operation stops.
Clear the marks and review the current objects before selecting them again.

## Find and pin a command

**F1** searches resource kinds, short names and API paths from local discovery.
It includes registered custom resources whose API advertises list support.
Discovery can succeed even if your account cannot list those objects. Opening
a result uses the same navigation and permission checks as a typed command.
Exact kinds, short names and API paths take priority over partial matches
even when those matches are pinned. When installed custom resources share
a plural name, the table title includes the API group and version.
A failed initial load keeps the target visible. Press `Ctrl-R` to retry.

**Ctrl-O** searches the current view's actions. Unavailable actions explain
what is missing. **Ctrl-A** toggles the available-only filter. Each picker
uses a snapshot while you type. Reopen it to refresh the list. Enter checks
the current view, context and action again. Actions requiring a selected
resource also check its identity before they run.

| In either picker | Effect |
| --- | --- |
| Type one or more words | Match all words, ignoring case. Exact labels and shortcuts rank first. |
| Tab / Shift-Tab | Move through categories including Pinned. |
| Up / Down, Enter | Choose and open a result. |
| Ctrl-P | Pin or unpin a command or resource type for this session. |
| Ctrl-U | Clear the search and keep the category. |
| Esc | Close the picker. |

Pins keep a command identifier and shortcut in memory until you quit.
They follow the action where it exists and never select a saved Pod or
context. Saved workspace searches and resource pins remain separate.

![Searching for log actions in an 80-column terminal](evidence/explorer/actions-80.png)
