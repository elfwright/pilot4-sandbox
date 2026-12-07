# Writing a spec here

A spec for this repository pins down the following.

- **The API:**
  - Paths, methods and status codes, as they will read in `api/openapi.yaml`: 400 for a bad
    body, 401 without a valid token, 403 for the `unauthorized` role or a Clerk session with no
    active organization, and 404 for another organization's creative as well as a missing one.
  - Never 403 for another organization's creative: a 404 does not reveal that it exists.
  - Field names in snake_case, as the schemas use them.
- **Organization scope:** who sees what. Every creative belongs to one organization, and every
  user of that organization sees it. State the cross-organization behaviour explicitly, both
  ways.
- **Creative status:**
  - The lifecycle is `pending`, then `tagged` or `failed`. Name any new status and say whether
    it is settled, because only settled creatives are cached (`Cacheable`).
  - A creative must never stay `pending` once its workflow ends.
- **Caching:** what `X-Cache` answers for the change, `miss` or `hit`, and for how long (60 s).
  Also when a cached copy could go stale, since the worker writes behind the backend's back.
- **Tagging:**
  - Expected results come from `orchestrator/mock_results.json` (test users) or from the
    tagging service at `TAGGER_URL` (everyone else).
  - The name `FAIL_TAGGING_USER_REQUEST_ERROR` is the refused-request path.
- **Database changes:** the migration's up and down, the RLS policy or the `rls_user` grants,
  and what happens to existing rows.
- **Logins:** whether the change differs between the stand-in login and Clerk mode, and what a
  test token (`test-<external org id>-user|admin|unauthorized`, local only) may do.
