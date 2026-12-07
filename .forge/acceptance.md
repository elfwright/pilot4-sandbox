# Accepting a change here

A change is accepted when the gate passes and the behaviour still holds for the person using it:

- A signed-in user adds a creative and sees it `pending`, then settled, without reloading.
  - A test user's creative ends `tagged`, with the mock's tag.
  - `FAIL_TAGGING_USER_REQUEST_ERROR` ends `failed`, with its error.
  - Nothing stays `pending` once its workflow has ended.
- Reading a settled creative twice answers `X-Cache: miss`, then `hit`, with the same body.
  A pending creative is never served from the cache.
- One organization never sees, reads or writes another organization's creatives. Check it both
  ways, through the list and by id (404), and through the cache. Users of the same
  organization share its creatives.
- The stand-in login refuses a wrong password, and an expired or forged session returns the
  user to sign-in.
- The ticket's own behaviour is shown in that same running stack, not only in unit tests.
- The generated folders match `make generate`.
- A schema change migrates up and back down cleanly, and `database/check_schema.py` and the
  RLS check pass.

<!-- forge-composed: start. Forge writes this section from the survey's record of outside services, and a later survey pass replaces it. -->
## Checks after deploy

Once the change is live, check each of these outside services as deployed:
- PostgreSQL: the application database (creatives, organizations), with row-level security per organization: where the change alters what it does, check that the deployed service does what the change says (its definition lives in database/migrations/*.up.sql and *.down.sql (schema), database/init/00-roles.sql (rls_user role and grants)).
- Temporal: the workflow service the poller starts TagCreativeWorkflow on and the worker polls (namespace default, task queue TASK_QUEUE): where the change alters what it does, check that the deployed service does what the change says (its definition lives in orchestrator/workflows.py (TagCreativeWorkflow) and orchestrator/activities.py (TagActivities.tag_creative, mark_failed)).
- The tagging service: an HTTP API at TAGGER_URL, POST <TAGGER_URL>/tag with a TagRequest, answering a TagResult: where the change alters what it does, check that the deployed service does what the change says (its definition lives in schemas/tag_request.json and schemas/tag_result.json (generated into orchestrator/models)).
<!-- forge-composed: end -->
