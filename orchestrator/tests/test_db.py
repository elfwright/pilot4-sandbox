"""db.py's guards, against a stand-in connection: no database needed."""

import pytest

from orchestrator import db


class FakeCursor:
    def __init__(self, rowcount=0, row=None):
        self.rowcount = rowcount
        self._row = row

    async def fetchone(self):
        return self._row


class FakeConnection:
    def __init__(self, *cursors):
        self.cursors = list(cursors)
        self.queries = []

    async def __aenter__(self):
        return self

    async def __aexit__(self, *exc):
        return False

    async def execute(self, query, params=None):
        self.queries.append(query)
        return self.cursors.pop(0)


def use(monkeypatch, *cursors):
    conn = FakeConnection(*cursors)

    async def connect():
        return conn

    monkeypatch.setattr(db, "_connect", connect)
    return conn


async def test_save_changes_a_pending_row(monkeypatch):
    use(monkeypatch, FakeCursor(rowcount=1))
    await db.save_result("id", status="tagged", tag="t")


@pytest.mark.parametrize(
    ("status", "outcome", "records_time"),
    [("tagged", {"tag": "t"}, True), ("failed", {"error": "e"}, False)],
)
async def test_only_a_tag_records_its_time_in_the_settling_update(
    monkeypatch, status, outcome, records_time
):
    conn = use(monkeypatch, FakeCursor(rowcount=1))
    await db.save_result("id", status=status, **outcome)
    [update] = conn.queries
    assert update.endswith(" WHERE id = %s AND status = 'pending'")
    assert ("tagged_at = now()" in update) is records_time
    assert ("tagged_at" in update) is records_time


async def test_save_raises_when_a_pending_row_did_not_change(monkeypatch):
    use(monkeypatch, FakeCursor(rowcount=0), FakeCursor(row=("pending",)))
    with pytest.raises(RuntimeError, match="pending"):
        await db.save_result("id", status="failed", error="e")


@pytest.mark.parametrize("row", [("tagged",), ("failed",), None])
async def test_save_leaves_a_settled_or_gone_row(monkeypatch, row):
    use(monkeypatch, FakeCursor(rowcount=0), FakeCursor(row=row))
    await db.save_result("id", status="failed", error="e")


@pytest.mark.parametrize(
    ("bypasses", "ok"), [((True,), True), ((False,), False), (None, False)]
)
async def test_owner_role_must_bypass_row_level_security(monkeypatch, bypasses, ok):
    use(monkeypatch, FakeCursor(row=bypasses))
    if ok:
        await db.check_owner_role()
    else:
        with pytest.raises(SystemExit, match="BYPASSRLS"):
            await db.check_owner_role()
