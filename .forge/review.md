# Reviewing a change here

Check, beyond the gate:

- **Row-level security:**
  - Every table with `organization_id` must `ENABLE` and `FORCE ROW LEVEL SECURITY`, with a
    `USING` and `WITH CHECK` policy on `app.organization_id`. `database/check_schema.py` checks
    the flags, not the policy's logic, so read it.
  - `rls_user` must stay NOSUPERUSER NOBYPASSRLS.
  - A global table must revoke writes from `rls_user`.
  - The backend must never connect as the owner role.
- **Organization scope in code:**
  - Backend creative queries run only inside `PGStore.inOrg`, and `set_config(..., true)` stays
    transaction-local.
  - A cache hit is served only when `cached.OrgID` is the caller's organization.
  - Only `tagged` or `failed` creatives are written to the cache.
- **Migrations:**
  - Each comes as an up/down pair with the next free number.
  - The down file restores the previous schema.
  - No destructive statement may hide in an up file without a plan for existing rows.
- **Generated code:**
  - A diff under `backend/internal/models/`, `sdks/` or `orchestrator/models/` must come from
    `make generate`, with the matching `api/openapi.yaml` or `schemas/` change.
  - Hand edits there are wrong even when the gate passes.
- **Logins:**
  - Test tokens and the stand-in login stay refused unless `ENV_TYPE=local`.
  - `LoadConfig` keeps refusing a stand-in config without a 32-character signing key, the QA
    login and an organization id.
  - No log line prints a header, a token or a secret.
- **Orchestrator:**
  - `workflows.py` imports nothing with side effects (no db, no tagger).
  - Every path out of `TagCreativeWorkflow` ends in `tagged` or `failed`.
  - Retries stay bounded for `tag_creative`.
  - The worker's and poller's owner-role check stays.
- **Secrets:** no value of `QA_LOGIN_USER`, `QA_LOGIN_PASSWORD`, `SESSION_SIGNING_KEY` or
  `CLERK_SECRET_KEY` in code, tests or config. Tests use their own obvious test values.

<!-- forge-composed: start. Forge writes this section from the survey's record of outside services, and a later survey pass replaces it. -->
## Both sides of a service boundary

The repository holds both sides of each outside service below. A change altering what crosses its boundary (a call the code makes to the service, its definition, or what its mock answers) on one side alone, leaving the others as they were, is a blocker: its callers, its definition and its mock change together.
- PostgreSQL: the application database (creatives, organizations), with row-level security per organization: its callers are backend/cmd/server/main.go (run: pgxpool.New), backend/internal/app/store.go (PGStore.OrgIDByExternalID, ListCreatives, CreateCreative, GetCreative, inOrg), orchestrator/db.py (_connect, check_owner_role, load_creative, save_result, pending_ids), database/cmd/migrate/main.go (main: migrate.New, Up, Down), database/check_schema.py (main); its definition lives in database/migrations/*.up.sql and *.down.sql (schema), database/init/00-roles.sql (rls_user role and grants); its mock is backend: fakeStore and fakeOrgs, in-memory stores scoped per organization (backend/internal/app/server_test.go, auth_test.go); orchestrator: FakeDB (orchestrator/tests/fakes.py) and FakeConnection/FakeCursor (orchestrator/tests/test_db.py).
- Temporal: the workflow service the poller starts TagCreativeWorkflow on and the worker polls (namespace default, task queue TASK_QUEUE): its callers are orchestrator/runtime.py (connect: Client.connect to TEMPORAL_SERVER_ADDRESS), orchestrator/poller.py (poll_once: client.start_workflow), orchestrator/worker.py (main: Worker); its definition lives in orchestrator/workflows.py (TagCreativeWorkflow) and orchestrator/activities.py (TagActivities.tag_creative, mark_failed); its mock is a local Temporal dev server the test starts itself (WorkflowEnvironment.start_local with the temporal CLI) in orchestrator/tests/test_workflow.py; ActivityEnvironment in orchestrator/tests/test_activities.py; FakeClient in orchestrator/tests/test_poller.py.
- The tagging service: an HTTP API at TAGGER_URL, POST <TAGGER_URL>/tag with a TagRequest, answering a TagResult: its callers are orchestrator/tagger.py (HttpTaggerClient.tag, HttpTaggerClient._post), orchestrator/activities.py (TagActivities.tag_creative), orchestrator/worker.py (main: client_for with TAGGER_URL); its definition lives in schemas/tag_request.json and schemas/tag_result.json (generated into orchestrator/models); its mock is MockTaggerClient in orchestrator/tagger.py, answering from orchestrator/mock_results.json (FAIL_TAGGING_USER_REQUEST_ERROR makes it refuse); in tests also the tagging_service fixture (a local HTTP server) in orchestrator/tests/test_tagger.py and DownTagger in orchestrator/tests/fakes.py.
<!-- forge-composed: end -->
