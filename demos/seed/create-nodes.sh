#!/bin/sh
# Fake worker Nodes for the demo k3s cluster (it runs no kubelet). The
# heartbeat is set far in the future so the node lifecycle controller keeps
# them Ready instead of flipping them to NotReady after its grace period.
set -e
ts="2099-01-01T00:00:00Z"
for i in 1 2 3; do
  name="harbor-k3s-node-0$i"
  cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: Node
metadata:
  name: $name
  labels:
    node-role.kubernetes.io/worker: ""
EOF
  kubectl patch node "$name" --subresource=status --type=merge -p "{\"status\":{\"conditions\":[{\"type\":\"Ready\",\"status\":\"True\",\"reason\":\"KubeletReady\",\"message\":\"kubelet is posting ready status\",\"lastHeartbeatTime\":\"$ts\",\"lastTransitionTime\":\"$ts\"}],\"capacity\":{\"cpu\":\"8\",\"memory\":\"32Gi\",\"pods\":\"110\"},\"allocatable\":{\"cpu\":\"8\",\"memory\":\"32Gi\",\"pods\":\"110\"},\"nodeInfo\":{\"kubeletVersion\":\"v1.32.2+k3s1\",\"operatingSystem\":\"linux\",\"architecture\":\"amd64\"}}}" >/dev/null
  # The Ready condition is driven by the node Lease: renew it far in the
  # future so the node lifecycle controller keeps the node healthy.
  cat <<EOF | kubectl apply -f -
apiVersion: coordination.k8s.io/v1
kind: Lease
metadata:
  name: $name
  namespace: kube-node-lease
spec:
  holderIdentity: $name
  leaseDurationSeconds: 40
  renewTime: "2099-01-01T00:00:00.000000Z"
EOF
done
kubectl get nodes
