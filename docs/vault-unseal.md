<!-- Modified for k9+; see NOTICE. -->

# Unseal Vault Pods

Select one Vault Pod or its StatefulSet. Press **F8**, search for
**Unseal Vault Pods**, and press **Enter**. The same screen opens with
`:vault-unseal` or **Ctrl-O** and a search for **Vault**.

![One open Pod and two sealed Pods in a test StatefulSet](evidence/vault/review.png)

## Operator steps

1. Review the context, namespace, server image and Pod list. Press **F2**
   for the full TLS name, controller UID, Pod UIDs and any blocked targets.
   Press **F2** again to return.
2. Check that every eligible Pod belongs to the same trusted Vault cluster.
   Vault may omit the cluster ID while sealed. Kubernetes ownership and
   matching thresholds alone cannot prove that all replicas use the same keys.
3. Press **Enter** to open masked fields. In a three-of-five installation,
   paste three different unseal shares, one per field. **Tab** or **Enter**
   advances. A newline never submits a run. **Ctrl-U** clears the current
   field. **Esc** discards all entries. The form expires after three minutes.
4. Press **F9** to send the shares to the reviewed sealed Pods. Leave the
   terminal open. k9+ verifies the first Pod before continuing to the next.
   Each successful row ends in **Verified**.
5. Press **Ctrl-R** for fresh status. Use **Esc** to return to the original
   resource list.

Only use this workflow if your custody policy permits a single client to
handle a threshold of shares together. If separate custodians must submit
shares independently, keep using your approved process. Never type a share
in the command bar, pass one as a command argument, or paste it into chat.
Use a trusted terminal and check clipboard history, input capture and
session recording policies before entering shares.

## Connection and permissions

- The Kubernetes connection must use verified HTTPS. The active context
  must allow changes. This runbook uses named reads of Pods and
  StatefulSets, Kubernetes self-subject access reviews, and the
  `pods/portforward` subresource with `get` or `create`. It does not
  need `pods/exec`, a Vault token, or access to Kubernetes Secrets.
- The runbook assumes a Vault server on port 8200. It defaults to Vault
  HTTPS with the TLS name `<statefulset>.<namespace>.svc` and the system
  trust store. When needed, set `VAULT_CACERT` to a local CA bundle and
  `VAULT_TLS_SERVER_NAME` to the server's certificate DNS name before
  starting k9+. The latter changes certificate verification and the HTTP
  host header. Connections still go directly to the selected Pods.
- If the Vault listener itself uses HTTP, **Ctrl-T** switches the transport
  and repeats the checks. There is no automatic downgrade. In HTTP mode
  the Kubernetes API connection is encrypted, but there is no end-to-end
  Vault TLS or certificate authentication. Only use this mode if your
  environment explicitly permits it. Correct CA and name problems in TLS
  mode instead of using HTTP for an HTTPS listener.
- Supports native StatefulSets with 1–32 replicas, the standard Vault
  server image or a server container named `vault`, and Shamir thresholds
  of 1–10. Raw Base64 and hex shares are accepted. Auto-unseal, recovery
  keys, seal migration, initialization and resetting progress are excluded.

## What happens on failure

The runbook uses direct Kubernetes port-forward streams without binding a
local port. It checks each controller and Pod identity and reads
`GET /v1/sys/seal-status`. Unsealed Pods are skipped. Unreachable,
uninitialized, incompatible and already partially unsealed Pods are
blocked. Only eligible rows receive `PUT /v1/sys/unseal` after **F9**.

If a write fails or the result is uncertain, the run stops. **Esc** during
a run cancels further work. Vault may have already accepted a share.
Recheck status before doing anything else. If a partial unseal remains,
coordinate with the original custodians. k9+ does not replay failed writes,
reset progress or reseal completed Pods.

Input is intercepted before global shortcuts. The runbook keeps shares in
memory for this attempt and clears its owned buffers. It does not save
them in taskbooks, command history, logs, process arguments or reports.
The terminal, OS, Go runtime and transport may make additional copies that
the application cannot reliably erase.

## Verification

On 2026-12-15 UTC a disposable three-node K3s lab ran Vault 1.20.4 with
integrated Raft storage, TLS and a three-of-five Shamir threshold. The first
test entered the three disposable shares and canceled. All three Pods
still reported zero progress. The second test unsealed all three and
independent Vault status reads confirmed the result.

After restarting two test Pods, the runbook skipped the open Pod and
verified the other two in an 80-column terminal. All three returned Ready.
The [review frame](evidence/vault/review.txt) came from a Pod selection.
The [result frame](evidence/vault/results.txt) came from the StatefulSet
workflow on the same three test Pods. No operator shares are included.

To run the automated checks with simulated clients and a local TLS server,
use `go test ./internal/vaultunseal ./internal/view -run 'Vault|Unseal|ShareValidation'`.
