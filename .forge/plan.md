# Planning a change here

- **Contract first.** For a change to an endpoint or a payload:
  1. Start from `api/openapi.yaml`.
  2. For a change to the worker's tagging call, start from `schemas/tag_request.json` or
     `schemas/tag_result.json` instead.
  3. Plan a `make generate` step, and the consumers of what it regenerates:
     - The backend handlers in `backend/internal/app/` use `backend/internal/models`.
     - The frontend reaches `sdks/typescript` through `frontend/src/api.ts`.
     - `orchestrator/tagger.py` and `activities.py` use `orchestrator/models`.
- **Schema changes are migrations.** Each one is a numbered up/down pair in
  `database/migrations/`.
  - Plan the row-level security of every new table that holds `organization_id`.
  - Plan the `rls_user` grants of every new global table.
  - Number it after the highest number on the integration branch. Two plans in flight may need
    renumbering.
- **Which processes a change touches.** The backend serves the API as `rls_user`. The worker
  and the poller run as the database owner and tag creatives in the background. A change to
  what a creative holds usually touches all three, the frontend table, and both `fakeStore`
  (`backend/internal/app/server_test.go`) and `FakeDB` (`orchestrator/tests/fakes.py`).
- **The cache.** A change to what `GET /v1/creatives/{id}` returns, or to when a creative
  settles, must keep `Cacheable` and the per-organization hit check in
  `backend/internal/app/cache.go` and `server.go` true.
- **Logins.**
  - Plan both login modes: the stand-in login (`AUTH_MODE=standin`, local only) and Clerk
    (`AUTH_MODE=clerk`).
  - Test tokens (`test-<external org id>-<role>`) are accepted only under `ENV_TYPE=local`.
    Nothing may widen that.
- **Split** a large change along these seams: contract and generated code, migration, backend,
  orchestrator, frontend. Each slice must pass the gate on its own.
