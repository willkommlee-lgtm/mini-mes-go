# Learning log

One short entry per day, in English. Write it as if explaining to an interviewer.

## Day 1 — Go basics & skeleton
- **What I built:** Project skeleton with a health check, PostgreSQL running in Docker with schema and sample data.
- **New concepts:** structs and methods, maps, pointers, interfaces, goroutines and channels, graceful shutdown.
- **Compared to C# / Java:** Errors are return values, not exceptions. Interfaces are satisfied implicitly — no `implements`. Structs are copied by default; use a pointer to change the original.
- **Key insight:** Validate synchronously, send the "allow" signal first, and hand off recording to a background worker. Records may be delayed but must not be lost — that is why I will use Kafka on Day 4.

## Day 2 — Scan validation, REST API, PostgreSQL
- **What I built:** `ValidateScan` as a pure function with table-driven tests, `POST /scans`, and a PostgreSQL store (`pgxpool`) for material lookup, the recipe of a lot (lot → work order → recipe), and saving each decision to `scan_events`.
- **New concepts:** `go test`, table-driven tests, `QueryRow` vs `Query` + `rows.Next()`, `append`, `$1` placeholders, `errors.Is`, wrapping `pgx.ErrNoRows` into my own `ErrNotFound`.
- **Mistake I made:** in a practice exercise I returned `false` inside the loop's `else`, so only the first recipe item was ever checked. That is why the tests check the first, middle **and** last material.
- **Design decision and why:** the decision is saved **before** answering the PC. If the save fails, the PC gets 500 instead of `ALLOW` — a material must never enter the mixer without a record. Not-found errors (unknown barcode or lot) return 404; everything else returns 500 and is logged.

## Day 3 — Genealogy, Dockerfile, Docker Compose
- **What I built:** `GET /lots/{id}/genealogy` (JOIN of `scan_events` and `materials`, only `ALLOW`), a multi-stage Dockerfile (Go build stage → distroless image), and the API in `docker-compose.yml`.
- **New concepts:** `r.PathValue`, `strconv.ParseInt`, multi-stage builds, distroless/non-root images, container networking (`postgres:5432` inside Compose vs `localhost:5432` from my PC), `depends_on` with a health check.
- **Mistake I made:** I put `FROM` at the end of the SQL. Go compiled fine — to Go, SQL is just a string — and the error only appeared at runtime in the log. Lesson: test the query in `psql` first.

## Day 4 — Kafka
- **What I built:** a publisher (`kafka-go`) that sends every saved scan to the `scan-events` topic, and a separate worker that consumes the events and counts material usage per lot.
- **Why an event stream here instead of a direct DB write?** The scan answer stays fast, and follow-up work (statistics, alerts) can be slow or down without losing events — they wait in Kafka. The decision itself does not depend on Kafka: it is already in the DB.
- **What happens if a message is delivered twice?** Kafka is at-least-once: if the worker crashes after processing but before committing the offset, it gets the message again. The worker records `scan_id` in `processed_scans` with `ON CONFLICT DO NOTHING`; if no row was inserted, it is a duplicate. That insert and the `+1` run in **one transaction**. I tested it by sending the same event again by hand.
- **Mistake I made:** my first duplicate test used the wrong id (6 instead of 5), so it was counted as a new event. I cleaned up the data and re-tested — the idempotency only works if the event id is right.
- **Other decisions:** message key = lot id (same lot → same partition → in order); `RequiredAcks: RequireAll`; a Kafka publish failure is only a warning, because production must not stop for statistics.

## Day 5 — Metrics and monitoring
- **What I built:** `/metrics` with `mes_scans_total{result}` and the histogram `mes_scan_duration_seconds`, Prometheus scraping every 5 s, and a Grafana dashboard (scans per minute, block ratio, p95 latency). The datasource and dashboard are provisioned from files, so they appear automatically.
- **New concepts:** counter vs histogram, PromQL (`rate`, `sum by`, `histogram_quantile`), why p95 instead of the average, Grafana provisioning, fixing the datasource `uid` so the dashboard works on any machine.
- **Problems I solved:** `go get` raised `go.mod` to Go 1.26 but the Dockerfile still used `golang:1.25`; a duplicated import broke the build, and because the build failed, Docker kept running the **old** container — so my changes seemed to do nothing. Lesson: check `CREATED` in `docker compose ps` and read the build output to the end.
- **Observation:** p95 was around 100 ms. Most of it is probably the synchronous Kafka publish with `RequireAll`.

## Day 6 — Kubernetes
- **What I built:** manifests for PostgreSQL (SQL files via a ConfigMap), Kafka, 2 API replicas with readiness and liveness probes on `/health`, a NodePort service, and the worker (same image, `command: ["/worker"]`).
- **New concepts:** Namespace, Deployment, Service, labels and selectors, ConfigMap, `imagePullPolicy: Never`, rolling updates, `kubectl logs/exec/scale/rollout`.
- **Problems I solved:** `ErrImageNeverPull` — Docker Desktop was running Kubernetes in **kind** mode, which cannot see locally built images; switching to **kubeadm** fixed it. The fresh database also showed that the sample work order and lot had never been added to the seed SQL.
- **What happens when a pod is killed?** I deleted one API pod. Kubernetes created a new one in about 10 seconds to keep `replicas: 2`, and a scan sent at the same time was answered by the other pod.

## Day 7 — Failure experiments
- **What I did:** stopped the worker, then stopped Kafka, and recorded what happened. Details: [FAILURE_EXPERIMENTS.md](FAILURE_EXPERIMENTS.md).
- **Worker down:** scans kept working; 6 events waited in Kafka and were counted exactly once when the worker came back.
- **Kafka down:** the decision was still saved, but the event was lost; Kafka came back **empty** because it had no volume; the worker got stuck and needed a restart.
- **Key insight:** saving the decision first was the right call — it survived every experiment. A queue only protects data if the queue itself is durable, and every long-running process needs a health check.
- **Next:** Transactional Outbox, StatefulSets with persistent volumes, a health check for the worker.
