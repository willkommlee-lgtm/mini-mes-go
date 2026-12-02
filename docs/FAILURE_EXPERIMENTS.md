# Failure experiments

All experiments were run on a local Kubernetes cluster (Docker Desktop, kubeadm)
with the manifests in [`k8s/`](../k8s): PostgreSQL, Kafka, 2 API pods and 1 worker.

The goal was to check the design rule of this project:

> The scan **decision** must never be lost and must not wait for follow-up work.
> Follow-up work (usage statistics) may be delayed, but its events should not be lost.

---

## 1. An API pod is killed

**How:** `kubectl delete pod <one api pod>` while 2 API replicas are running.

**Result**
- Kubernetes started a replacement pod within ~10 seconds (`replicas: 2` is enforced).
- A scan sent right after the delete was answered normally (`ALLOW`) by the remaining pod.
- The new pod only received traffic after its `readinessProbe` (`GET /health`) passed.

**Conclusion:** stateless API pods recover by themselves, without downtime.

---

## 2. The worker is stopped

**How:** `kubectl scale deployment/worker --replicas=0`, send scans, then scale back to 1.

**Result**
- All scans were answered normally while the worker was down.
- `material_usage` did not change during that time; the events waited in Kafka.
- After the worker was back, it processed the backlog right away.
- Check: 6 `ALLOW` scans for `MAT-0001` in `scan_events` → `scan_count = 6` in `material_usage`.
  No event lost, none counted twice (idempotent consumer with `processed_scans`).

**Conclusion:** Kafka decouples the scan path from follow-up work, as intended.

---

## 3. Kafka is stopped

**How:** `kubectl scale deployment/kafka --replicas=0`, send a scan, then scale back to 1.

**Result**
- The scan was still answered (`ALLOW`) and the decision was saved in PostgreSQL (`scan_events.id = 10`).
- The API logged `WARN publish scan event failed ... connection refused` — by design,
  a Kafka problem must not stop production.
- After Kafka came back, the topic existed but was **empty** (`scan-events:0:0`).
- The worker did **not** recover by itself: after `Group Coordinator Not Available` it stopped processing.
  After `kubectl rollout restart deployment/worker` it worked again.
- Scan 10 was never counted (`CB-02` went from 1 to 2 with the next scan, not to 3).

**Findings and fixes (not implemented yet)**

| # | Finding | Fix used in real systems |
|---|---|---|
| 1 | Events published while Kafka is down are lost (decision is safe in the DB, statistics miss it) | **Transactional Outbox**: write the event to an `outbox` table in the same DB transaction as the decision; a relay sends it to Kafka later |
| 2 | Kafka (and PostgreSQL) run as `Deployment` without storage, so a restarted pod starts empty — messages and consumer offsets are gone | Run stateful services as **StatefulSet** with a **PersistentVolume**, or use a managed service |
| 3 | The worker can get stuck after a broker failure and Kubernetes does not notice | Add a **liveness probe** to the worker, or let it exit after repeated errors so Kubernetes restarts it |

---

## What I learned

- Keeping the decision in the database **before** publishing was the right call: in every experiment the scan decision survived.
- A message queue only protects data if the queue itself is durable.
- "Running" is not the same as "working" — every long-running process needs a health signal.
