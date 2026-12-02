# mini-mes-go

A small **Manufacturing Execution System (MES)** service in Go: mis-feed prevention and lot traceability
for a rubber-mixing line, with an event-driven worker, monitoring and a Kubernetes deployment.

> **Why this project exists**
> I spent four years building and running the MES of a high-volume tire plant (C#, Java, C++, Oracle).
> There I built a system that blocks wrong raw materials before they enter the mixer
> (barcode scan → validation → PLC interlock, zero mis-feeds since go-live)
> and a supply-chain traceability pipeline for EUDR.
>
> This repository rebuilds simplified versions of those ideas with a stack I had **not used in production
> before** — Go, PostgreSQL, Kafka, Prometheus/Grafana and Kubernetes — to learn it hands-on.

---

## What it does

| Feature | Description |
|---|---|
| **Work orders & lots** | Create a production order for a recipe, then start production batches (lots) for it |
| **Scan validation** | A scanned material is checked against the lot's recipe → `ALLOW`, or `BLOCK` with a reason |
| **Decision log** | Every decision is stored in PostgreSQL **before** the shop-floor PC gets the answer |
| **Genealogy** | Which materials went into a lot, and when |
| **Usage statistics** | A separate worker consumes scan events from Kafka and counts material usage per lot — idempotently |
| **Monitoring** | Prometheus metrics (scans by result, latency histogram) and a provisioned Grafana dashboard |

## Architecture

```mermaid
flowchart LR
    PC[Shop-floor PC] -->|POST /scans| API
    subgraph API[api - 2 replicas]
        V[ValidateScan]
    end
    API -->|1. lookup material + recipe<br/>2. save decision| PG[(PostgreSQL)]
    API -->|3. publish scan event| K[[Kafka<br/>topic: scan-events]]
    K -->|consume| W[worker]
    W -->|idempotent usage count| PG
    P[Prometheus] -->|scrape /metrics| API
    G[Grafana] --> P
```

**Request path of `POST /scans`**

1. Find the material by barcode, and the recipe of the lot (lot → work order → recipe).
2. `ValidateScan` (pure function, unit-tested) decides `ALLOW` / `BLOCK`.
3. Save the decision in `scan_events` (`RETURNING id`) — **if this fails, the answer is 500**.
4. Publish the event to Kafka — **if this fails, only a warning is logged**.
5. Answer the PC.

## Design decisions

| Decision | Why |
|---|---|
| Save the decision **before** publishing | The PC must never get `ALLOW` for a decision that was not recorded. A Kafka problem must not stop production. |
| Kafka between API and worker | Scan response stays fast, and follow-up work (statistics, alerts) can be slow or down without losing events. |
| Message key = lot id | All events of one lot go to the same partition, so they stay in order. |
| `RequiredAcks: RequireAll` | Publishing returns only after Kafka stored the message. |
| Idempotent consumer | Kafka delivers *at least once*. The worker records each `scan_id` in `processed_scans` (`ON CONFLICT DO NOTHING`) and updates `material_usage` in the **same transaction**, so a redelivered event is counted once. |
| Commit to Kafka only after the DB write | If the DB write fails, the event is delivered again after a restart instead of being lost. |
| Interfaces in handlers (`MaterialFinder`, `ScanPublisher`, …) | Handlers do not know about PostgreSQL or Kafka, and can be tested with fakes. |

## Failure experiments

I deliberately broke parts of the system on Kubernetes and recorded what happened:
**[docs/FAILURE_EXPERIMENTS.md](docs/FAILURE_EXPERIMENTS.md)**

| Experiment | Result |
|---|---|
| Kill an API pod | Replaced in ~10 s, no failed scans |
| Stop the worker | Scans unaffected; backlog processed on restart, counts exact (6 scans → 6) |
| Stop Kafka | Decision still saved; event lost; Kafka came back empty; worker needed a restart |

### Known limitations (found by the experiments)

- Events published while Kafka is down are lost → fix: **Transactional Outbox**.
- PostgreSQL and Kafka run as `Deployment` without volumes → fix: **StatefulSet + PersistentVolume**.
- The worker has no health check and can get stuck → fix: **liveness probe** or exit after repeated errors.

---

## API

| Method | Path | Body / result |
|---|---|---|
| `GET` | `/health` | `{"status":"ok"}` |
| `GET` | `/metrics` | Prometheus metrics |
| `POST` | `/work-orders` | `{"product":"Tire compound A","recipe_id":1,"quantity":100}` → `201` |
| `GET` | `/work-orders/{id}` | work order, or `404` |
| `POST` | `/lots` | `{"work_order_id":1}` → `201`, or `404` if the work order does not exist |
| `POST` | `/scans` | `{"lot_id":1,"barcode":"MAT-9999"}` → `{"result":"BLOCK","reason":"material SI-09 is not in recipe Compound-A"}` |
| `GET` | `/lots/{id}/genealogy` | allowed materials of the lot, oldest first |

Sample data: recipe **Compound-A** allows `NR-01`, `CB-02`, `OIL-03`.
Barcodes `MAT-0001`…`MAT-0003` are allowed; `MAT-9999` (silica, `SI-09`) is blocked. Work order 1 and lot 1 exist.

## Run with Docker Compose

```bash
docker compose up -d --build

# create the Kafka topic (once)
docker compose exec kafka /opt/kafka/bin/kafka-topics.sh \
  --bootstrap-server localhost:9092 --create --topic scan-events --partitions 1 --replication-factor 1

curl -X POST localhost:8080/scans -d '{"lot_id":1,"barcode":"MAT-0002"}'   # ALLOW
curl -X POST localhost:8080/scans -d '{"lot_id":1,"barcode":"MAT-9999"}'   # BLOCK
curl localhost:8080/lots/1/genealogy
```

| Service | URL |
|---|---|
| API | http://localhost:8080 |
| Prometheus | http://localhost:9090 |
| Grafana (admin / admin) | http://localhost:3000 → dashboard **Mini MES** |

## Run on Kubernetes

Tested with Docker Desktop Kubernetes (**kubeadm** mode, so the cluster can use locally built images).

```bash
docker compose build api                     # builds the image mini-mes-go-api:latest

kubectl apply -f k8s/postgres.yaml
kubectl create configmap postgres-init --from-file=migrations -n mini-mes
kubectl rollout restart deployment/postgres -n mini-mes
kubectl apply -f k8s/kafka.yaml
kubectl exec -n mini-mes deploy/kafka -- /opt/kafka/bin/kafka-topics.sh \
  --bootstrap-server localhost:9092 --create --topic scan-events --partitions 1 --replication-factor 1
kubectl apply -f k8s/app.yaml

kubectl get pods -n mini-mes                 # postgres, kafka, 2× api, worker
curl -X POST localhost:30080/scans -d '{"lot_id":1,"barcode":"MAT-0002"}'
```

## Tests

```bash
go test ./...
```

`ValidateScan` is covered by table-driven tests, including the first, middle and last material of a recipe
(a check that only looked at the first element would pass a naive test).

## Project layout

```
cmd/api/            HTTP server: handlers for scans, lots, work orders; metrics
cmd/worker/         Kafka consumer that counts material usage (idempotent)
internal/domain/    MES types and ValidateScan (pure function + tests)
internal/store/     PostgreSQL access (pgx)
internal/events/    Kafka publisher (kafka-go)
migrations/         schema and sample data
monitoring/         Prometheus config, Grafana datasource + dashboard (provisioned)
k8s/                Kubernetes manifests
docs/               learning log, failure experiments
```

## Stack

Go 1.26 · net/http · PostgreSQL 16 (pgx) · Apache Kafka 3.9 (kafka-go) · Prometheus · Grafana ·
Docker (multi-stage, distroless) · Docker Compose · Kubernetes

## Status

- [x] Day 1 — Go basics, skeleton, PostgreSQL schema
- [x] Day 2 — scan validation with tests, `POST /scans`, PostgreSQL store
- [x] Day 3 — genealogy, Dockerfile, Docker Compose
- [x] Day 4 — Kafka publisher, worker, idempotent consumer
- [x] Day 5 — Prometheus metrics, Grafana dashboard
- [x] Day 6 — Kubernetes deployment, probes, pod-kill test
- [x] Day 7 — failure experiments and write-up
- [ ] Next — Transactional Outbox, StatefulSets with volumes, worker health check

Daily notes: [docs/LEARNING_LOG.md](docs/LEARNING_LOG.md)
