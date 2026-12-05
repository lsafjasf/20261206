# 20261206

Repository initialized for 20261206.

## provd — artifact provenance service

Go 1.24, standard library only. Builds a unified provenance graph over task
artifacts: versioned artifacts, execution records with run evidence,
snapshots, and resumable operations. Version relations and missing-evidence
reports are persisted as JSON files written with the configured permission.

### Run

```sh
go run ./cmd/provd -addr :8080 -data data -perm 0600
```

### API

- `POST /artifacts` — register `{id, version, contentBase64}`. Re-registering
  a version with different content is rejected (409): old references are
  never silently rebound to new content.
- `DELETE /artifacts/{id}/{version}` — refuses (409) while an active task
  depends on that intermediate artifact.
- `POST /executions` — record `{taskId, refs, evidence}`; refs pin exact
  artifact versions and must already exist.
- `POST /tasks` — register an active task and its dependencies.
- `POST /replay` — mock replay of a sample; identical content under a
  different version still issues a new receipt.
- `GET /graph` — unified provenance graph (nodes + edges).
- `POST /snapshots` — capture the graph to `snapshot_<id>.json`.
- `GET /reports/missing-evidence` — scan and persist `missing_evidence.json`.
- `GET /reports/version-relations` — persist `version_relations.json`.
- `POST /operations`, `POST /operations/{id}/resume?step=N`,
  `POST /operations/{id}/pause` — resumable operations with checkpoints
  that survive restarts.

### Test

```sh
go test ./...
```
