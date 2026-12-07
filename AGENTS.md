# AGENTS.md

A small creatives service: a user adds a creative, and a background Temporal workflow tags it.
`README.md` describes the parts. This file is how to work in them.

## Layout

| Path | What | Check |
| --- | --- | --- |
| `backend/` | Go 1.23 HTTP API (`cmd/server`, `internal/app`), on Postgres as `rls_user`, with a Redis read-through cache | `go -C backend test ./...` |
| `database/` | SQL migrations (`migrations/NNNNNN_*.up.sql` / `.down.sql`) applied by `go -C database run ./cmd/migrate up\|down`; roles in `init/00-roles.sql`; `check_schema.py`; `rls_check.sql` | the `db-*` steps in `.forge/gate.json` |
| `orchestrator/` | Python 3.12: Temporal worker (`python -m orchestrator.worker`) and poller (`python -m orchestrator.poller`) | `.venv/bin/python -m pytest` from the root |
| `frontend/` | React 19 + TypeScript on Vite | `npm ci --prefix frontend && npm run --prefix frontend test:ci` |
| `api/openapi.yaml`, `schemas/` | the API contract and the tagging call's JSON schemas | `make generate`, then no diff |
| `backend/internal/models/`, `sdks/`, `orchestrator/models/` | **generated**: never edit by hand | |

## Setup

```bash
python3 -m venv .venv
.venv/bin/pip install -r orchestrator/requirements.txt -r orchestrator/requirements-dev.txt
npm ci --prefix frontend
```

## Codegen

`make generate` rebuilds every generated folder from `api/openapi.yaml` and `schemas/`. It needs
java, go, python3 and npx, and installs its tools under `.tools/`.

In Forge's image, copy the pinned generator jar into place first, so nothing is downloaded from
Maven Central:

```bash
install -D -m 644 /opt/openapi-generator/7.28.0.jar .tools/openapi-generator/7.28.0.jar
make generate
git add --intent-to-add . && git diff --exit-code   # what the codegen check runs
```

Commit the regenerated files in the same change as the contract or schema change.

## Database rules

- **Numbering:** take the next number after the highest on the integration branch, and renumber
  yours if another change took it first. Every up file has a down file that undoes it.
- **Organization tables:** a table with `organization_id` must `ENABLE` and
  `FORCE ROW LEVEL SECURITY` and carry a policy on
  `NULLIF(current_setting('app.organization_id', true), '')::uuid`. `check_schema.py` fails
  otherwise.
- **Global tables** (such as `organizations`) revoke `INSERT, UPDATE, DELETE` from `rls_user`.
- **Roles:**
  - The backend connects as `rls_user`, which must stay NOSUPERUSER NOBYPASSRLS. It sets
    `app.organization_id` per transaction (`PGStore.inOrg`).
  - The worker and the poller connect as the owner (`DB_SUPERUSER`), which must be SUPERUSER or
    hold BYPASSRLS.
- **Running the migrations:** the migrate command uses lib/pq, which defaults to
  `sslmode=require`. Against a local server without TLS, set `PGSSLMODE=disable` or put
  `sslmode=disable` in `DATABASE_URL`.

## Behaviour to keep

- **Test tokens:** `Authorization: Bearer test-<external org id>-<user|admin|unauthorized>` is
  accepted only under `ENV_TYPE=local`.
  - A test user's creative is tagged by `MockTaggerClient` (`orchestrator/mock_results.json`).
  - Everyone else's goes to `TAGGER_URL`.
  - The name `FAIL_TAGGING_USER_REQUEST_ERROR` makes the mock refuse.
- **The cache:** only `tagged` or `failed` creatives are cached, for 60 s under
  `creative:<id>`, and a hit is served only to the creative's organization.
  - `X-Cache` is `miss` or `hit` when Redis is configured, and absent otherwise.
  - Redis errors fall back to the database.
- **The workflow:** `TagCreativeWorkflow` always ends a creative `tagged` or `failed`.
  - `workflows.py` must not import the database or the tagger, because Temporal's sandbox
    replays it.
  - The poller starts each workflow once, as `tag-<creative id>` with `REJECT_DUPLICATE`.
- **The stand-in login:** `AUTH_MODE=standin` needs `ENV_TYPE=local`, and reads:
  - `SESSION_SIGNING_KEY`, at least 32 characters;
  - `QA_LOGIN_USER` and `QA_LOGIN_PASSWORD`;
  - `STANDIN_ORG_ID`, an organization's id.

  Never commit a value for any of these. Tests use their own obvious test values.

## Style

`.pre-commit-config.yaml` runs gofmt, ruff and prettier (on `frontend/`), and skips the
generated folders. Format code to them.
