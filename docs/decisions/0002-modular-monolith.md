# 0002: Modular Go monolith with workers
Status: proposed

Context: one-person agent-built team, PoC speed, factory stack is Go.
Decision: one API service with internal packages, plus ingest and doc-pipeline workers from the same codebase, Postgres-based job queue. No microservices until a boundary hurts.
Consequences: simple deploys and tracing; split later along the package boundaries in docs/specs/architecture.md.
