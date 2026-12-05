# 20261206

Repository initialized for 20261206.

## Boundary-sample service (Go 1.24, stdlib only)

Historical failure clusters assist in generating new boundary samples,
but provenance is never fabricated: every candidate traces to a real
evidence input through an explicit variant relation.

Run:

```sh
go run ./cmd/server -addr :8080 -data data
```

Flow:

1. `POST /patterns` — register a failure pattern (cluster).
2. `POST /evidence` — register a real input; `source` is required.
3. `POST /mock/perturb` — local mock verifies current evidence state,
   then emits unvalidated perturbations (it never judges truth).
4. `POST /candidates/generate` — compose pattern + evidence + variant
   into a candidate; duplicate content is merged first, and the
   generation rationale is archived under the current dataset version.
5. `GET /candidates?stage=pending_review` — item-by-item review queue.
6. `POST /candidates/{id}/review` — `accept` or `reject` (rejections
   require a reason, archived per version).
7. `GET /archive/{version}` — read `data/archive/v<version>.json`.

Candidates keep the original evidence ID and variant version; accepts
bump the dataset version so the JSON archive stays version-aligned.
