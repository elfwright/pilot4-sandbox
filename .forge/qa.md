# QA: creatives, end to end

The stack is the backend on 8082, a frontend build on 9000, and the worker and poller. It reaches
every declared service: Postgres, Redis (`REDIS_HOST`), the Temporal dev server
(`TEMPORAL_SERVER_ADDRESS`) and the browser.

## Bring the stack up

Run everything from the repository root.

1. Install the dependencies:
   - `python3 -m venv .venv && .venv/bin/pip install -r orchestrator/requirements.txt`
   - `npm ci --prefix frontend`
2. Prepare the database, as the scratch database's owner (`DATABASE_URL`):
   - Apply the roles, then the migrations:
     ```bash
     .venv/bin/python -c "import os, psycopg; psycopg.connect(os.environ['DATABASE_URL'], autocommit=True).execute(open('database/init/00-roles.sql').read())"
     PGSSLMODE=disable go -C database run ./cmd/migrate up
     ```
   - Confirm that `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = 'rls_user'` answers
     `false, false`. Row-level security only holds for a role without either.
   - Add two organizations. `local` is the stand-in login's organization, and `qa-other` is a
     second one:
     ```bash
     .venv/bin/python -c "import os, psycopg; psycopg.connect(os.environ['DATABASE_URL'], autocommit=True).execute(\"INSERT INTO organizations (id, name, external_org_id) VALUES ('00000000-0000-4000-8000-00000000a001', 'Local', 'local'), ('00000000-0000-4000-8000-00000000b002', 'Other', 'qa-other')\")"
     ```

   When the ticket adds a column a settled creative carries (as 000003 adds `tagged_at`), every
   migration applied at once leaves no settled row that predates it. In place of "Apply the
   roles, then the migrations" and the organizations step above, migrate only up to the version
   before the new one, add the organizations and creatives settled under the old schema, then
   migrate up. As run for SBX-13 (the version before is 000002):
   - Create the scratch folder with `mkdir -p /tmp/qa`, since no earlier step does, then save the
     creatives settled under the old schema as `/tmp/qa/pre-change-creatives.sql`:
     ```sql
     INSERT INTO creatives (id, organization_id, name, status, tag, is_test_user, created_at, updated_at) VALUES
      ('00000000-0000-4000-8000-0000000000c1', '00000000-0000-4000-8000-00000000a001', 'Tagged before the change', 'tagged', 'display-banner', true, now() - interval '2 days', now() - interval '2 days');
     INSERT INTO creatives (id, organization_id, name, status, error, is_test_user, created_at, updated_at) VALUES
      ('00000000-0000-4000-8000-0000000000c2', '00000000-0000-4000-8000-00000000a001', 'Failed before the change', 'failed', 'mock tagger: user request error', true, now() - interval '2 days', now() - interval '2 days');
     ```
   - Apply the roles and the old migrations, add the organizations and those creatives, then
     migrate up:
     ```bash
     mkdir -p /tmp/qa/mig-v2 && cp database/migrations/000001_* database/migrations/000002_* /tmp/qa/mig-v2/
     .venv/bin/python -c "import os, psycopg; psycopg.connect(os.environ['DATABASE_URL'], autocommit=True).execute(open('database/init/00-roles.sql').read())"
     PGSSLMODE=disable go -C database run ./cmd/migrate -path /tmp/qa/mig-v2 up
     .venv/bin/python -c "import os, psycopg; psycopg.connect(os.environ['DATABASE_URL'], autocommit=True).execute(\"INSERT INTO organizations (id, name, external_org_id) VALUES ('00000000-0000-4000-8000-00000000a001', 'Local', 'local'), ('00000000-0000-4000-8000-00000000b002', 'Other', 'qa-other')\")"
     .venv/bin/python -c "import os, psycopg; psycopg.connect(os.environ['DATABASE_URL'], autocommit=True).execute(open('/tmp/qa/pre-change-creatives.sql').read())"
     PGSSLMODE=disable go -C database run ./cmd/migrate up
     ```
   - Confirm `rls_user` as above. After the last migrate,
     `SELECT name, status, tagged_at FROM creatives` answers `tagged_at` NULL for both.
   - Once signed in, the list shows "Tagged before the change" and "Failed before the change",
     each with an empty Tagged cell, in place of flow 1's "No creatives yet.".

   When the ticket changes how a new creative's name is written (as SBX-16 collapses each run of
   whitespace inside it to one space), add, after the organizations step, a creative settled
   before the change whose name carries such runs, so that "existing creatives are not rewritten"
   can be checked. As run for SBX-16:
   - Create the scratch folder with `mkdir -p /tmp/qa`, then save the creative as
     `/tmp/qa/settled-whitespace-creative.sql`:
     ```sql
     INSERT INTO creatives (id, organization_id, name, status, tag, is_test_user, created_at, updated_at) VALUES
      ('00000000-0000-4000-8000-0000000000d1', '00000000-0000-4000-8000-00000000a001', E'  Settled  \t before   the change  ', 'tagged', 'display-banner', true, now() - interval '2 days', now() - interval '2 days');
     ```
   - Apply it:
     ```bash
     .venv/bin/python -c "import os, psycopg; psycopg.connect(os.environ['DATABASE_URL'], autocommit=True).execute(open('/tmp/qa/settled-whitespace-creative.sql').read())"
     ```
   - After the change, `curl -s localhost:8082/v1/creatives/00000000-0000-4000-8000-0000000000d1 -H "Authorization: Bearer $TOKEN"`
     still answers `"name":"  Settled  \t before   the change  "`, uncollapsed, and so does
     `SELECT name FROM creatives WHERE id = '00000000-0000-4000-8000-0000000000d1'`. The page shows
     it collapsed only because HTML collapses whitespace: read the cell's `textContent` to see the
     stored text.
   - Once signed in, the list shows this row in place of flow 1's "No creatives yet.".
3. Export the variables the backend, worker and poller share:
   - `ENV_TYPE=local`, `TASK_QUEUE=sandbox-task-queue`, `PYTHONUNBUFFERED=1`.
   - `DB_HOST=$PGHOST`, `DB_PORT=$PGPORT`, `DB_NAME=$PGDATABASE`.
   - `DB_SUPERUSER=$PGUSER`, and `DB_SUPERUSER_PASSWORD` set to the password `DATABASE_URL`
     holds, if it holds one.
   - `DB_USER=rls_user`, and `DB_PASSWORD` set to the password `database/init/00-roles.sql`
     gives that role. Read it from that file.
   - `TAGGER_URL=https://tagger.invalid`, as in `docker-compose.yaml`: there is no real tagging
     service.

   `REDIS_HOST` and `TEMPORAL_SERVER_ADDRESS` are already set.
4. Start the worker and the poller first, in the background:
   - The worker, which logs `worker polling task queue`. Keep its pid, since
     `pkill -f orchestrator.worker` also matches the shell that runs it:
     ```bash
     mkdir -p /tmp/qa
     nohup .venv/bin/python -m orchestrator.worker > /tmp/qa/worker.log 2>&1 & echo $! > /tmp/qa/worker.pid
     ```
   - `.venv/bin/python -m orchestrator.poller`, which logs `poller started`.
5. Start the backend in the background with
   `PORT=8082 AUTH_MODE=standin CORS_ORIGIN=http://localhost:9000 STANDIN_ORG_ID=00000000-0000-4000-8000-00000000a001 go -C backend run ./cmd/server`.
   - It reads `QA_LOGIN_USER`, `QA_LOGIN_PASSWORD` and `SESSION_SIGNING_KEY` from the round's
     environment.
   - Its `listening` log line must say `cache=true`.
   - `curl -s localhost:8082/healthz` answers `{"status":"ok"}`.
6. Serve a build, never the dev server:
   - `npm run build --prefix frontend`
   - then, in the background, `npm run preview --prefix frontend -- --host --port 9000 --strictPort`
   - Open `http://localhost:9000` by exactly that origin: it is the only one the backend's CORS
     allows.

For API calls, sign in through the stand-in login and keep the token in `$TOKEN`:

```bash
TOKEN=$(python3 -c 'import json, os; print(json.dumps({"username": os.environ["QA_LOGIN_USER"], "password": os.environ["QA_LOGIN_PASSWORD"]}))' \
  | curl -s -X POST localhost:8082/v1/session -H 'Content-Type: application/json' -d @- \
  | python3 -c 'import json, sys; print(json.load(sys.stdin)["token"])')
```

## Flows

### 1. Sign in (backend, Postgres as `rls_user`)

1. In the browser, a wrong password shows "Wrong username or password.".
2. Sign in with `$QA_LOGIN_USER` and `$QA_LOGIN_PASSWORD`. The Creatives page shows
   "No creatives yet.".
3. "Sign out" returns to the sign-in form.

### 2. A new creative is tagged by its workflow (poller, Temporal, worker, Postgres)

This flow uses the test user `test-local-user`, in the stand-in login's own organization. A test
user's creatives are tagged by the repository's mock tagger (`orchestrator/mock_results.json`).

1. Add a creative:
   ```bash
   curl -s -X POST localhost:8082/v1/creatives \
     -H 'Authorization: Bearer test-local-user' \
     -H 'Content-Type: application/json' -d '{"name":"Spring launch banner"}'
   ```
   It answers 201 with `"status":"pending"`. Keep its `id`.
2. Reload the signed-in page; the session survives a reload in the same tab. The row appears as
   `pending`. Within about 10 seconds it turns `tagged`, with the tag `display-banner`, without
   a reload: the list refreshes every 3 seconds while a creative is pending.
   - A test user's creative leaves `pending` in about 1 s. To see a pending row's empty Tagged
     cell before it settles, stop the worker with `kill $(cat /tmp/qa/worker.pid)`, add a
     creative with the curl of step 1, and reload the signed-in page: the row shows `pending`
     and an empty Tagged cell. Then start the worker again with the command in step 4 of
     "Bring the stack up".
   - Within about 10 s, and without a reload, the row turns `tagged`. Its Tagged cell reads
     the tagging time in the viewer's zone, then "(now)". The API's `tagged_at` is the
     worker's write time, not the creative's `created_at`.
3. Check the workflow itself with
   `temporal workflow describe --workflow-id tag-<id> --address "$TEMPORAL_SERVER_ADDRESS"`. It
   shows the run completed, with the result `"tagged"`.
4. Check the failure path: a creative named `FAIL_TAGGING_USER_REQUEST_ERROR` ends `failed`, with
   the error `mock tagger: user request error`, which is the status cell's tooltip and the API's
   `error`.
5. A creative added in the browser belongs to the signed-in user, so it goes to `TAGGER_URL`.
   With no tagging service it must end `failed`, never stay `pending`. That ending is expected.

### 3. Reading a creative twice: X-Cache miss, then hit (Redis)

1. Once flow 2's creative is `tagged`, read it twice with the same caller:
   `curl -si localhost:8082/v1/creatives/<id> -H "Authorization: Bearer $TOKEN"`.
   - The first read answers 200 with `X-Cache: miss`.
   - The second answers `X-Cache: hit`, with the same body and `"tag":"display-banner"`.
2. A creative still `pending` answers `miss` on every read: it is never cached.
3. The cached entry can also be read from Redis itself. Run
   `exec 3<>/dev/tcp/127.0.0.1/6379; printf 'TTL creative:%s\r\nQUIT\r\n' <id> >&3; cat <&3`.
   It answers `:N` with N from 1 to 60.

### 4. One organization never sees another's creatives, checked both ways

Isolation is per organization: users of one organization share its creatives. The second
organization has no login of its own, so its user is the test user `test-qa-other-user`.

1. As `test-qa-other-user`, add `Other org banner` and keep its id.
2. Check that the stand-in login cannot see it:
   - Neither the browser's list nor `GET /v1/creatives` with `$TOKEN` shows it.
   - `GET /v1/creatives/<its id>` with `$TOKEN` answers 404.
3. Check the other way, as `test-qa-other-user`:
   - `GET /v1/creatives` shows only its own creative.
   - `GET /v1/creatives/<flow 2's id>` answers 404 with `X-Cache: miss`, even though that
     creative is cached for the first organization.
4. Check the refusals:
   - `test-local-unauthorized` gets 403 on list and add.
   - No token gets 401, and so does a token for an organization that does not exist.

<!-- forge-composed: start. Forge writes this section from the survey's record of outside services, and a later survey pass replaces it. -->
## Signing in

Sign in for real, through the application's own sign-in, with the QA sign-in account the round is handed by its declared secrets' names. No flow signs in through a test mode, a test identity or a stand-in, save those named below.

Use the test mode only for a flow reaching one of these outside services, each of which the repository has a stand-in for, and switch it on only for that flow:
- PostgreSQL: the application database (creatives, organizations), with row-level security per organization: backend: fakeStore and fakeOrgs, in-memory stores scoped per organization (backend/internal/app/server_test.go, auth_test.go); orchestrator: FakeDB (orchestrator/tests/fakes.py) and FakeConnection/FakeCursor (orchestrator/tests/test_db.py), switched on by test fixtures: newTestServer hands the Server a fakeStore; TagActivities is built with FakeDB.load/FakeDB.save; test_db.py monkeypatches orchestrator.db._connect.
- Redis: the backend's read-through cache in front of GET /v1/creatives/{id} (keys creative:<id>, 60 s TTL): miniredis, an in-process Redis (github.com/alicebob/miniredis/v2) in backend/internal/app/server_test.go; with REDIS_HOST unset the server runs without a cache, switched on by test fixture: newTestServer(t, true) starts miniredis.RunT and points the RedisCache at it.
- Temporal: the workflow service the poller starts TagCreativeWorkflow on and the worker polls (namespace default, task queue TASK_QUEUE): a local Temporal dev server the test starts itself (WorkflowEnvironment.start_local with the temporal CLI) in orchestrator/tests/test_workflow.py; ActivityEnvironment in orchestrator/tests/test_activities.py; FakeClient in orchestrator/tests/test_poller.py, switched on by a temporal CLI on PATH (test_workflow.py skips without one); ActivityEnvironment and FakeClient are test fixtures.
- The tagging service: an HTTP API at TAGGER_URL, POST <TAGGER_URL>/tag with a TagRequest, answering a TagResult: MockTaggerClient in orchestrator/tagger.py, answering from orchestrator/mock_results.json (FAIL_TAGGING_USER_REQUEST_ERROR makes it refuse); in tests also the tagging_service fixture (a local HTTP server) in orchestrator/tests/test_tagger.py and DownTagger in orchestrator/tests/fakes.py, switched on by a creative's is_test_user flag, set when it is added with a test token (Authorization: Bearer test-<external org id>-<role>, accepted only under ENV_TYPE=local); client_for then picks the mock. Test fixtures in tests.
- Clerk: hosted authentication (the backend fetches the instance's JWKS to verify session tokens; the frontend signs users in through Clerk's components): the stand-in login: StandinSessions in backend/internal/app/auth.go behind POST /v1/session, with frontend/src/SignIn.tsx; plus test tokens under ENV_TYPE=local. In tests, ClerkVerifier.Fetch replaced in backend/internal/app/clerk_test.go and fakeVerifier in the backend tests, switched on by AUTH_MODE=standin (refused unless ENV_TYPE=local) on the backend, and VITE_AUTH_MODE unset or standin on the frontend build.

Every other flow signs in and runs for real.
<!-- forge-composed: end -->
