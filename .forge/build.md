# Building in this repository

## Checks, as the gate runs them

Run these from the repository root.

- **Backend:** `go -C backend test ./...`. It needs no services: the tests use an in-memory
  store, miniredis and a fake Clerk key set.
- **Orchestrator:**
  - Set up once: `python3 -m venv .venv`, then
    `.venv/bin/pip install -r orchestrator/requirements.txt -r orchestrator/requirements-dev.txt`.
  - Run `.venv/bin/python -m pytest`, which reads `pytest.ini`. `test_workflow.py` starts its own
    Temporal dev server through the `temporal` CLI in the image.
- **Frontend:** `npm ci --prefix frontend`, then `npm run --prefix frontend test:ci`, which runs
  `tsc --noEmit` and jest.
- **Database**, against the run's scratch Postgres:
  1. Apply `database/init/00-roles.sql`.
  2. Run `PGSSLMODE=disable go -C database run ./cmd/migrate up`.
  3. Run `database/check_schema.py`.
  4. Run the gate's `db-rls-check` step.
  5. Run `migrate down`.

  The steps are spelled out in `.forge/gate.json`.
- **Codegen:**
  1. `install -D -m 644 /opt/openapi-generator/7.28.0.jar .tools/openapi-generator/7.28.0.jar`
  2. `make generate`
  3. `git add --intent-to-add . && git diff --exit-code`

## Rules that bite

- **Generated folders:** `backend/internal/models/`, `sdks/`, `orchestrator/models/`.
  - Never edit them by hand. Change `api/openapi.yaml` or `schemas/*.json`, run `make generate`,
    and commit its output in the same change.
  - The `backend/internal/models/` package also holds the generated `schemas_gen.go`.
  - The `codegen` gate step fails on any difference, including a new untracked file, so keep
    scratch output in gitignored folders.
- **Migrations:**
  - Each one is `database/migrations/NNNNNN_<name>.up.sql`, with a matching `.down.sql` that
    undoes it. Take the next number after the highest on the integration branch.
  - A table with `organization_id` must `ENABLE` and `FORCE ROW LEVEL SECURITY`, with a policy
    on `NULLIF(current_setting('app.organization_id', true), '')::uuid`.
  - A global table must `REVOKE INSERT, UPDATE, DELETE` from `rls_user`, as 000001 does.
- **Backend:**
  - Every creative query goes through `PGStore.inOrg`, so it runs in one organization's
    transaction.
  - Only settled creatives (`tagged` or `failed`) may be cached, and a cache hit is served only
    to its own organization.
- **Orchestrator:**
  - `orchestrator/workflows.py` must stay importable inside Temporal's sandbox, so it must not
    import `orchestrator.db`, psycopg or the tagger.
  - Activities get their database and tagger through `TagActivities`, so tests pass fakes.
- **Frontend:**
  - It imports the generated client from `../sdks/typescript`. Call the API through
    `src/api.ts`.
  - `npm run build` runs `tsc --noEmit` first.
- **Lint:** `.pre-commit-config.yaml` runs gofmt, ruff and prettier (on `frontend/`). Keep code
  formatted to them, though CI does not run them.

<!-- forge-composed: start. Forge writes this section from the survey's record of outside services, and a later survey pass replaces it. -->
## Both sides of a service boundary

The repository holds both sides of each outside service below. A change to what crosses its boundary on any side (a call the code makes to the service, its definition, or what its mock answers) updates the others in the same change, so its callers, its definition and its mock stay in step.
- PostgreSQL: the application database (creatives, organizations), with row-level security per organization: its callers are backend/cmd/server/main.go (run: pgxpool.New), backend/internal/app/store.go (PGStore.OrgIDByExternalID, ListCreatives, CreateCreative, GetCreative, inOrg), orchestrator/db.py (_connect, check_owner_role, load_creative, save_result, pending_ids), database/cmd/migrate/main.go (main: migrate.New, Up, Down), database/check_schema.py (main); its definition lives in database/migrations/*.up.sql and *.down.sql (schema), database/init/00-roles.sql (rls_user role and grants); its mock is backend: fakeStore and fakeOrgs, in-memory stores scoped per organization (backend/internal/app/server_test.go, auth_test.go); orchestrator: FakeDB (orchestrator/tests/fakes.py) and FakeConnection/FakeCursor (orchestrator/tests/test_db.py).
- Temporal: the workflow service the poller starts TagCreativeWorkflow on and the worker polls (namespace default, task queue TASK_QUEUE): its callers are orchestrator/runtime.py (connect: Client.connect to TEMPORAL_SERVER_ADDRESS), orchestrator/poller.py (poll_once: client.start_workflow), orchestrator/worker.py (main: Worker); its definition lives in orchestrator/workflows.py (TagCreativeWorkflow) and orchestrator/activities.py (TagActivities.tag_creative, mark_failed); its mock is a local Temporal dev server the test starts itself (WorkflowEnvironment.start_local with the temporal CLI) in orchestrator/tests/test_workflow.py; ActivityEnvironment in orchestrator/tests/test_activities.py; FakeClient in orchestrator/tests/test_poller.py.
- The tagging service: an HTTP API at TAGGER_URL, POST <TAGGER_URL>/tag with a TagRequest, answering a TagResult: its callers are orchestrator/tagger.py (HttpTaggerClient.tag, HttpTaggerClient._post), orchestrator/activities.py (TagActivities.tag_creative), orchestrator/worker.py (main: client_for with TAGGER_URL); its definition lives in schemas/tag_request.json and schemas/tag_result.json (generated into orchestrator/models); its mock is MockTaggerClient in orchestrator/tagger.py, answering from orchestrator/mock_results.json (FAIL_TAGGING_USER_REQUEST_ERROR makes it refuse); in tests also the tagging_service fixture (a local HTTP server) in orchestrator/tests/test_tagger.py and DownTagger in orchestrator/tests/fakes.py.
<!-- forge-composed: end -->
