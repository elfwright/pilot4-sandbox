"""The worker's and the poller's database access, as the database owner.

They connect as DB_SUPERUSER, the database owner, which must be SUPERUSER or hold BYPASSRLS:
they read every organization's pending creatives and record each tagging result, so
row-level security must not bind them. It is SUPERUSER in docker-compose.yaml, in the QA run
and in CI. check_owner_role() refuses to start otherwise. The backend, by contrast, connects
as rls_user and sees one organization at a time.
"""

from __future__ import annotations

import os
from dataclasses import dataclass

import psycopg
from psycopg.conninfo import make_conninfo


@dataclass(frozen=True)
class CreativeRow:
    id: str
    name: str
    status: str
    is_test_user: bool


def owner_conninfo() -> str:
    params = {
        "host": os.environ.get("DB_HOST", "127.0.0.1"),
        "port": os.environ.get("DB_PORT", "5432"),
        "dbname": os.environ.get("DB_NAME", "sandbox"),
        "user": os.environ.get("DB_SUPERUSER", "sandbox_user"),
        "password": os.environ.get("DB_SUPERUSER_PASSWORD"),
        "connect_timeout": "10",
    }
    return make_conninfo(**{k: v for k, v in params.items() if v})


async def _connect() -> psycopg.AsyncConnection:
    return await psycopg.AsyncConnection.connect(owner_conninfo(), autocommit=True)


async def check_owner_role() -> None:
    """Exit unless the owner role bypasses row-level security (SUPERUSER or BYPASSRLS)."""
    try:
        async with await _connect() as conn:
            cur = await conn.execute(
                "SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user"
            )
            row = await cur.fetchone()
    except psycopg.OperationalError as e:
        raise SystemExit(f"cannot reach the database as DB_SUPERUSER: {e}") from None
    if not row or not row[0]:
        raise SystemExit(
            "DB_SUPERUSER must be SUPERUSER or hold BYPASSRLS: row-level security would hide "
            "the creatives the worker and the poller handle"
        )


async def load_creative(creative_id: str) -> CreativeRow | None:
    async with await _connect() as conn:
        cur = await conn.execute(
            "SELECT id::text, name, status, is_test_user FROM creatives WHERE id = %s",
            (creative_id,),
        )
        row = await cur.fetchone()
    return CreativeRow(*row) if row else None


async def save_result(
    creative_id: str, *, status: str, tag: str | None = None, error: str | None = None
) -> None:
    """Record a tagging outcome on a pending creative.

    A creative already settled, or gone, is left as it is. A pending creative the update did
    not change raises, so the write is retried rather than lost.

    A tag also records its time, tagged_at, in the same guarded UPDATE: a retried or late save
    finds the creative settled and never moves or adds the time, and a failure records none.
    """
    tagged_at = ", tagged_at = now()" if status == "tagged" else ""
    async with await _connect() as conn:
        cur = await conn.execute(
            "UPDATE creatives SET status = %s, tag = %s, error = %s, updated_at = now()"
            + tagged_at
            + " WHERE id = %s AND status = 'pending'",
            (status, tag, error, creative_id),
        )
        if cur.rowcount != 0:
            return
        cur = await conn.execute(
            "SELECT status FROM creatives WHERE id = %s", (creative_id,)
        )
        row = await cur.fetchone()
    if row is not None and row[0] == "pending":
        raise RuntimeError(
            f"creative {creative_id} is pending but the update changed no row"
        )


async def pending_ids(limit: int = 100) -> list[str]:
    async with await _connect() as conn:
        cur = await conn.execute(
            "SELECT id::text FROM creatives WHERE status = 'pending' ORDER BY created_at LIMIT %s",
            (limit,),
        )
        return [r[0] for r in await cur.fetchall()]
