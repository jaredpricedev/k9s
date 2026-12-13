<!-- Modified for k9+; see NOTICE. -->

# Resource explorer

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
