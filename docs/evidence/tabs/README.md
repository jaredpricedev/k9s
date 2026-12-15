<!-- Modified for k9+; see NOTICE. -->

# One incident, three layouts

These are terminal captures from the published build at
[5ad16527](https://github.com/jaredpricedev/k9s/commit/5ad1652738468465351c81b71ceec358830da5fc).
The disposable iximiuz K3s cluster had three nodes, metrics-server and
[19 storefront Pods](../../explorer.md#try-the-storefront-lab). Each view
uses the same read-only session. The captures use real terminal cells,
including the cluster measurements, rendered with the repository's
terminal capture utility.

## 1. Follow the cluster

Open Pods. Press **+**, type `deployment`, and press **Enter**. Do the
same for `service`. **Tab** returns to Pods. Use **F3** to find the
payment worker. The board shows which node hosts it, which Pods are
unassigned and how much of the list has usage measurements.

![Pods, Deployments and Services tabs with the payment worker selected](board.png)

[Plain text](board.txt) · [80 columns](compact.png) · [80-column text](compact.txt)

## 2. Inspect without leaving the list

Press **.** on the worker. The last container exit is visible without
opening a log stream. **j** and **k** move the preview. **F3** and
**F5** jump between failures. **Enter** on a verified Pod requests an
investigation snapshot. **Esc** puts focus back on the current row.

![Quick Look showing the payment worker’s last exit code](quick.png)

[Plain text](quick.txt)

## 3. Make room for more rows

Press **F6** to collapse the board. **F4** hides the inspector as well.
Tabs, filters and the selected row stay in place.

![Dense Pod table with the same tabs and inspector](table.png)

[Plain text](table.txt)

## Runbook review

A separate session opened the [Vault runbook](../../vault-unseal.md)
against the three already unsealed lab replicas. All were skipped.
The review screen requested no shares.

![The Vault runbook shows three open Pods and no eligible submissions](vault.png)

[Plain text](vault.txt)

## Repeat the keyboard checks

The local fixture journey checks tabs, filter and selection restoration,
Quick Look, mark handling and the keyboard shortcuts in both terminal sizes.
Run it from the repository root with the dependencies in
`scripts/terminal-requirements.txt`.

```sh
go build -o /tmp/k9plus .
python3 scripts/explorer-journeys.py --binary /tmp/k9plus --output /tmp/k9plus-views
```
