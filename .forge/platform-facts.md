# Platform facts

## The run image

`.forge/runner.Dockerfile`: Python 3.12 on Debian bookworm, with Go 1.23, Node 22 and npm, a
Java 17 runtime, git, make, curl and bash. `GOTOOLCHAIN` stays at `auto`, as in CI, so a tool
that needs a newer Go fetches one through the module proxy. Two pinned extras:

- `/opt/openapi-generator/7.28.0.jar`, the generator jar `openapitools.json` pins. Copy it to
  `.tools/openapi-generator/7.28.0.jar` before `make generate`, as the gate's `codegen-jar` step
  does, or the wrapper tries to download it from Maven Central.
- `temporal` on `PATH` (CLI 1.1.0, from the admin-tools image `docker-compose.yaml` pins). With
  it, `orchestrator/tests/test_workflow.py` runs its workflow on a local dev server instead of
  skipping, as it does in CI.

There is no `psql` client. SQL goes through psycopg (`.venv` or `.tools/db-venv`), as the gate's
`db-roles` and `db-rls-check` steps do.

Every gate-created folder (`.venv`, `.tools/`, `frontend/node_modules`) is gitignored. Keep it so:
the codegen check runs `git add --intent-to-add .` and fails on any untracked file.

## Services beside each run

- **Postgres** (`postgres:16`), the run's scratch database, reached through `DATABASE_URL`,
  `PGHOST`, `PGPORT`, `PGUSER` and `PGDATABASE`. Two roles act on it:
  - The scratch database's own role, `PGUSER`, is the database owner. It runs
    `database/init/00-roles.sql` and the migrations, and the worker and poller connect as it
    (`DB_SUPERUSER`). They need it to be SUPERUSER or to hold BYPASSRLS, and refuse to start
    otherwise. The gate's `db-rls-check` step relies on it too: it runs `SET ROLE rls_user`.
  - `rls_user` is created by `database/init/00-roles.sql` as NOSUPERUSER NOBYPASSRLS. The backend
    connects as this role, so row-level security binds it. Roles are cluster-wide, so the script
    creates it only where it is missing.
  - The Go migrate command uses lib/pq, which defaults to `sslmode=require`. Run it with
    `PGSSLMODE=disable` unless `DATABASE_URL` names its own `sslmode`.
- **Redis** (`redis:7.0-alpine`) on `127.0.0.1:6379`. `REDIS_HOST` is set to `127.0.0.1`, and
  the backend turns its read-through cache on when that is set. `REDIS_PORT` defaults to 6379.
- **Temporal dev server** (`temporalio/temporal:1.10.1`, `server start-dev --headless`) on
  `127.0.0.1:7233`, with `TEMPORAL_SERVER_ADDRESS` set. Its state is in memory, so the namespace
  is `default` and workflows last only as long as the run.
- **Browser**: a headless Chrome serving the DevTools protocol on port 9222, for QA.

Runs get no Docker daemon. No test or QA flow starts a container: the backend's tests use fakes
and miniredis, and the orchestrator's use fakes and the `temporal` CLI's own dev server.

## Services against docker-compose.yaml

This section compares the declared services with `docker-compose.yaml` and the `db-schema` CI job.

- **`db`** (`postgres:16`, with `database/init` mounted as init scripts): kept as Forge's
  `postgres` member, `postgres:16`. CI's `postgres:16.3-alpine` is the same major version. Forge's
  server mounts no init scripts, so each run applies `database/init/00-roles.sql` itself before
  migrating. This is a heavy dependency, kept for features only Postgres provides here: row-level
  security (`ENABLE`/`FORCE ROW LEVEL SECURITY`, a policy on
  `current_setting('app.organization_id')`), per-transaction `set_config`, and roles without
  BYPASSRLS. An embedded or in-memory store would prove none of these.
- **`redis`** (`redis:7.0-alpine`): kept as is. The backend's read-through cache in front of
  `GET /v1/creatives/{id}` uses plain `GET`/`SET` with a TTL. It is already a single light
  process, and nothing lighter would be the same client path.
- **`temporal`** (`temporalio/admin-tools:1.25.1-tctl-1.18.1-cli-1.1.0`, entrypoint replaced by
  `temporal`, `server start-dev --ip 0.0.0.0 --headless`): kept in the same single-process dev
  mode with the same arguments, on the Temporal CLI's own image, `temporalio/temporal:1.10.1`.
  - Why a different image: the compose file has to replace the admin-tools image's entrypoint to
    reach the CLI, and a declared service starts from its image's own entrypoint.
  - Why dev mode is enough: the code (`orchestrator/poller.py`, `worker.py`, `runtime.py`) uses
    the `default` namespace, one task queue, `start_workflow` with `REJECT_DUPLICATE` and
    activity retries. It registers no custom search attributes and runs no workflow list, count
    or visibility queries. So no cluster, database or search store sits behind it.
  - Left out: the Temporal Web UI (`--headless`, as in the compose file), which no flow reaches.
- **`migrate`** (one-shot `golang:1.23-alpine` running `go run ./cmd/migrate up`): left out as a
  service. Go is in the run image, so runs and the gate run
  `go -C database run ./cmd/migrate up` themselves.
- **`backend`, `worker`, `poller`**: not services. They are the application, which a QA round
  builds and starts from the checkout (see `.forge/qa.md`).
- **Clerk** is not in the compose file and is not declared. `AUTH_MODE=clerk` reaches Clerk's
  hosted API, while every local, test and QA flow uses the stand-in login
  (`AUTH_MODE=standin`, `ENV_TYPE=local`).
- **The tagging service** (`TAGGER_URL`) is not declared either: the repository has no image of
  it. `docker-compose.yaml` points it at `https://tagger.invalid`. A test user's creative is
  tagged by the in-process mock (`orchestrator/mock_results.json`) and never calls the service.

## Secrets

- `QA_LOGIN_USER` and `QA_LOGIN_PASSWORD` (QA account) and `SESSION_SIGNING_KEY` (run secret)
  configure the stand-in login, which the backend refuses to start without.
- `SESSION_SIGNING_KEY` must be at least 32 characters.
- The gate needs none of them: the backend's tests hold their own test values.
