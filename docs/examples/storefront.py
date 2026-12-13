#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Modified for k9+; see NOTICE.
"""Print the disposable storefront lab resources as a Kubernetes List."""
import argparse
import json

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--healthy", action="store_true", help="Repair the three intentional failures")
args = parser.parse_args()

NS = "storefront"
items = []


def add(kind, name, spec):
    meta = {"name": name, "namespace": NS, "labels": {"app": name}}
    items.append({"apiVersion": "apps/v1" if kind == "Deployment" else "v1",
                  "kind": kind, "metadata": meta, "spec": spec})


def workload(name, replicas, role="api"):
    command = """mkdir -p /tmp/site
echo "$APP" > /tmp/site/index.html
# Keep a small bounded fixture asset in shared memory for metrics-server.
dd if=/dev/zero of=/dev/shm/asset bs=1M count=$((2 + ${#APP} % 7)) 2>/dev/null
ln -s /dev/shm/asset /tmp/site/asset
httpd -p 8080 -h /tmp/site
echo "level=info msg=started app=$APP port=8080"
i=0
while true; do
  i=$((i+1))
  if [ "$APP" = "checkout-api" ] && [ $((i%4)) = 0 ]; then
    echo "level=warn msg=retrying_payment upstream=payments-api attempt=2"
  elif [ "$APP" = "checkout-api" ] && [ $((i%7)) = 0 ]; then
    echo "level=error msg=payment_timeout upstream=payments-api timeout_ms=800"
  else
    echo "level=info msg=heartbeat app=$APP sequence=$i"
  fi
  sleep 4
done"""
    if role == "crash":
        command = """echo "level=info msg=initializing_payment_worker"
if [ -z "$QUEUE_NAME" ]; then
  echo "level=error msg=missing_configuration field=QUEUE_NAME"
  exit 78
fi
echo "level=info msg=worker_ready"
while true; do sleep 30; done"""
    container = {"name": name, "image": "busybox:1.37.0", "imagePullPolicy": "IfNotPresent",
                 "command": ["sh", "-ec", command], "env": [{"name": "APP", "value": name}],
                 "resources": {"requests": {"cpu": "10m", "memory": "4Mi"},
                               "limits": {"cpu": "80m", "memory": "24Mi"}},
                 "securityContext": {"runAsNonRoot": True, "runAsUser": 1000,
                                     "allowPrivilegeEscalation": False, "capabilities": {"drop": ["ALL"]}}}
    if role == "crash" and args.healthy:
        container["env"].append({"name": "QUEUE_NAME", "value": "payments"})
    if role != "crash":
        path = "/missing" if role == "unready" and not args.healthy else "/"
        container["readinessProbe"] = {"httpGet": {"path": path, "port": 8080}, "periodSeconds": 8}
        add("Service", name, {"selector": {"app": name}, "ports": [{"port": 80, "targetPort": 8080}]})
    pod = {"automountServiceAccountToken": False, "terminationGracePeriodSeconds": 2,
           "containers": [container], "securityContext": {"seccompProfile": {"type": "RuntimeDefault"}}}
    if role == "pending" and not args.healthy:
        pod["nodeSelector"] = {"lab.example.com/pool": "unavailable"}
    labels = {"app": name}
    add("Deployment", name, {"replicas": replicas,
                              "strategy": {"type": "Recreate"} if role != "api" else {"type": "RollingUpdate"},
                              "selector": {"matchLabels": labels},
                              "template": {"metadata": {"labels": labels}, "spec": pod}})


for app in ("account-api", "cart-api", "catalog", "checkout-api", "gateway", "orders-api", "payments-api"):
    workload(app, 3 if app in ("checkout-api", "catalog") else 2)
workload("fulfillment", 1, "pending")
workload("payment-worker", 1, "crash")
workload("recommendations", 1, "unready")
print(json.dumps({"apiVersion": "v1", "kind": "List", "items": items}))
