import {
  useCallback,
  useEffect,
  useMemo,
  useReducer,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import { creativesApi, statusOf, type Creative, type TokenSource } from "./api";

/** How often a shown "… ago" is brought up to date, even when the list no longer refreshes. */
const CLOCK_MS = 30_000;

// Both in the viewer's own time zone and language.
const dateTime = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "short",
});
// "always": the units below measure time elapsed, so 1 day is "1 day ago", never "yesterday",
// which names the calendar day before today and can contradict the date shown beside it.
const relative = new Intl.RelativeTimeFormat(undefined, { numeric: "always" });
// Under a minute, or a time past the viewer's clock: "now", where "always" would say "in 0 seconds".
const justNow = new Intl.RelativeTimeFormat(undefined, {
  numeric: "auto",
}).format(0, "second");

const DAY = 24 * 60 * 60;
const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * DAY],
  ["month", 30 * DAY],
  ["week", 7 * DAY],
  ["day", DAY],
  ["hour", 60 * 60],
  ["minute", 60],
];

/** How long before `now` `then` was, e.g. "5 minutes ago"; a time past the viewer's clock is "now". */
function timeAgo(then: Date, now: number): string {
  const seconds = Math.max(0, (now - then.getTime()) / 1000);
  for (const [unit, size] of UNITS) {
    if (seconds >= size)
      return relative.format(-Math.floor(seconds / size), unit);
  }
  return justNow;
}

/** When a creative was tagged, as a date and time and how long ago, e.g. "Jan 1, 2030, 9:00 AM (5 minutes ago)". */
function TaggedAt({ at, now }: { at: Date; now: number }) {
  return (
    <time dateTime={at.toISOString()}>
      {`${dateTime.format(at)} (${timeAgo(at, now)})`}
    </time>
  );
}

type Props = {
  apiBaseUrl: string;
  token: TokenSource;
  onSignOut: () => void;
  /** Shown beside the sign-out button, e.g. an organization picker. */
  extra?: ReactNode;
  /** How often the list refreshes while a creative is pending; 0 turns it off. */
  refreshMs?: number;
};

export function Creatives({
  apiBaseUrl,
  token,
  onSignOut,
  extra,
  refreshMs = 3000,
}: Props) {
  const api = useMemo(
    () => creativesApi(apiBaseUrl, token),
    [apiBaseUrl, token],
  );
  const [creatives, setCreatives] = useState<Creative[] | null>(null);
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);

  const failed = useCallback(
    (err: unknown, what: string) => {
      if (statusOf(err) === 401) onSignOut();
      else setError(`${what} failed.`);
    },
    [onSignOut],
  );

  const load = useCallback(async () => {
    try {
      setCreatives(await api.listCreatives());
    } catch (err) {
      failed(err, "Loading creatives");
    }
  }, [api, failed]);

  useEffect(() => {
    void load();
  }, [load]);

  const pending = creatives?.some((c) => c.status === "pending") ?? false;
  useEffect(() => {
    if (!pending || refreshMs <= 0) return;
    const timer = setInterval(() => void load(), refreshMs);
    return () => clearInterval(timer);
  }, [pending, refreshMs, load]);

  // The list stops refreshing once nothing is pending, so a clock re-renders it while it
  // shows a tagging time: each render reads the time anew, and "… ago" keeps counting.
  const [, tick] = useReducer((n: number) => n + 1, 0);
  const showsTaggedAt = creatives?.some((c) => c.taggedAt) ?? false;
  useEffect(() => {
    if (!showsTaggedAt) return;
    const timer = setInterval(tick, CLOCK_MS);
    return () => clearInterval(timer);
  }, [showsTaggedAt]);
  const now = Date.now();

  async function add(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      const created = await api.createCreative({
        creativeInput: { name: name.trim() },
      });
      setCreatives((list) => [created, ...(list ?? [])]);
      setName("");
    } catch (err) {
      failed(err, "Adding the creative");
    }
  }

  return (
    <main className="card">
      <header>
        <h1>Creatives</h1>
        {extra}
        <button type="button" onClick={onSignOut}>
          Sign out
        </button>
      </header>
      <form onSubmit={add} aria-label="Add a creative">
        <input
          aria-label="Creative name"
          placeholder="Creative name"
          value={name}
          maxLength={200}
          onChange={(e) => setName(e.target.value)}
          required
        />
        <button type="submit" disabled={!name.trim()}>
          Add
        </button>
      </form>
      {error && <p role="alert">{error}</p>}
      {creatives === null ? (
        <p>Loading…</p>
      ) : creatives.length === 0 ? (
        <p>No creatives yet.</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Status</th>
              <th>Tag</th>
              <th>Tagged</th>
            </tr>
          </thead>
          <tbody>
            {creatives.map((c) => (
              <tr key={c.id}>
                <td className="name">{c.name}</td>
                <td className={`status-${c.status}`} title={c.error}>
                  {c.status}
                </td>
                <td className="tag">{c.tag ?? "—"}</td>
                <td className="tagged-at">
                  {c.taggedAt && <TaggedAt at={c.taggedAt} now={now} />}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </main>
  );
}
