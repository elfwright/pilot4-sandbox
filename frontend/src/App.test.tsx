import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { App } from "./App";
import { SESSION_KEY } from "./SignIn";

const API = "http://api.example.test";

type Call = { method: string; url: string; auth: string | null; body: unknown };
type Reply = { status: number; body?: unknown };

let calls: Call[];

function serve(handler: (call: Call) => Reply) {
  calls = [];
  globalThis.fetch = jest.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const headers = (init?.headers ?? {}) as Record<string, string>;
      const call: Call = {
        method: init?.method ?? "GET",
        url: String(input),
        auth: headers["Authorization"] ?? null,
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      };
      calls.push(call);
      const { status, body } = handler(call);
      return { status, ok: status < 300, json: async () => body } as Response;
    },
  ) as typeof fetch;
}

const banner = {
  id: "00000000-0000-4000-8000-000000000001",
  name: "Spring launch banner",
  status: "tagged",
  tag: "display-banner",
  created_at: "2030-01-01T00:00:00Z",
};

beforeEach(() => sessionStorage.clear());
afterEach(() => jest.useRealTimers());

test("signs in with the stand-in login and lists the organization's creatives", async () => {
  serve((c) => {
    if (c.url === `${API}/v1/session`) {
      const { password } = c.body as { password: string };
      return password === "right-password"
        ? {
            status: 200,
            body: {
              token: "session-token",
              expires_at: "2030-01-01T08:00:00Z",
            },
          }
        : { status: 401, body: { error: "wrong username or password" } };
    }
    return { status: 200, body: [banner] };
  });
  render(<App apiBaseUrl={API} authMode="standin" />);

  fireEvent.change(screen.getByLabelText("Username"), {
    target: { value: "qa-tester@example.test" },
  });
  fireEvent.change(screen.getByLabelText("Password"), {
    target: { value: "wrong" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
  expect(await screen.findByRole("alert")).toHaveProperty(
    "textContent",
    "Wrong username or password.",
  );

  fireEvent.change(screen.getByLabelText("Password"), {
    target: { value: "right-password" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));

  expect(await screen.findByText("Spring launch banner")).toBeTruthy();
  expect(screen.getByText("tagged")).toBeTruthy();
  expect(screen.getByText("display-banner")).toBeTruthy();
  expect(sessionStorage.getItem(SESSION_KEY)).toBe("session-token");
  expect(calls.at(-1)).toMatchObject({
    method: "GET",
    url: `${API}/v1/creatives`,
    auth: "Bearer session-token",
  });
});

test("adds a creative, which appears as pending, and signs out", async () => {
  sessionStorage.setItem(SESSION_KEY, "session-token");
  serve((c) =>
    c.method === "POST"
      ? {
          status: 201,
          body: {
            ...banner,
            id: "00000000-0000-4000-8000-000000000002",
            status: "pending",
            tag: undefined,
          },
        }
      : { status: 200, body: [] },
  );
  render(<App apiBaseUrl={API} authMode="standin" />);
  expect(await screen.findByText("No creatives yet.")).toBeTruthy();

  fireEvent.change(screen.getByLabelText("Creative name"), {
    target: { value: "  Spring launch banner " },
  });
  fireEvent.click(screen.getByRole("button", { name: "Add" }));

  expect(await screen.findByText("pending")).toBeTruthy();
  expect(calls.at(-1)).toMatchObject({
    method: "POST",
    url: `${API}/v1/creatives`,
    auth: "Bearer session-token",
    body: { name: "Spring launch banner" },
  });

  fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
  expect(screen.getByRole("form", { name: "Sign in" })).toBeTruthy();
  expect(sessionStorage.getItem(SESSION_KEY)).toBeNull();
});

/** The text of the Tagged column in the row of the creative named `name`. */
function taggedCell(name: string): string | null {
  const column = screen
    .getAllByRole("columnheader")
    .findIndex((h) => h.textContent === "Tagged");
  const row = screen.getByText(name).closest("tr") as HTMLElement;
  return within(row).getAllByRole("cell")[column].textContent;
}

// jest.global-setup.cjs runs the tests in Asia/Kolkata, the viewer's own zone here.
const inViewersZone = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium",
  timeStyle: "short",
  timeZone: "Asia/Kolkata",
});

test("shows when a creative was tagged; one tagged before tagging times, a failed and a pending one show nothing", async () => {
  jest.useFakeTimers({ now: new Date("2030-01-01T00:05:00Z") });
  sessionStorage.setItem(SESSION_KEY, "session-token");
  serve(() => ({
    status: 200,
    body: [
      { ...banner, tagged_at: "2030-01-01T00:02:00Z" },
      {
        ...banner,
        id: "00000000-0000-4000-8000-000000000002",
        name: "Tagged before tagging times",
      },
      {
        ...banner,
        id: "00000000-0000-4000-8000-000000000003",
        name: "Refused",
        status: "failed",
        tag: undefined,
        error: "refused",
      },
      {
        ...banner,
        id: "00000000-0000-4000-8000-000000000004",
        name: "Still pending",
        status: "pending",
        tag: undefined,
      },
    ],
  }));
  render(<App apiBaseUrl={API} authMode="standin" />);

  expect(await screen.findByText("Spring launch banner")).toBeTruthy();
  expect(taggedCell("Spring launch banner")).toBe(
    `${inViewersZone.format(new Date("2030-01-01T00:02:00Z"))} (3 minutes ago)`,
  );
  expect(taggedCell("Tagged before tagging times")).toBe("");
  expect(taggedCell("Refused")).toBe("");
  expect(taggedCell("Still pending")).toBe("");
});

test("how long ago a creative was tagged keeps counting once nothing is pending", async () => {
  jest.useFakeTimers({ now: new Date("2030-01-01T00:05:00Z") });
  sessionStorage.setItem(SESSION_KEY, "session-token");
  serve(() => ({
    status: 200,
    body: [{ ...banner, tagged_at: "2030-01-01T00:02:00Z" }],
  }));
  render(<App apiBaseUrl={API} authMode="standin" />);
  expect(await screen.findByText("Spring launch banner")).toBeTruthy();
  expect(taggedCell("Spring launch banner")).toMatch(/\(3 minutes ago\)$/);

  act(() => jest.advanceTimersByTime(60_000));

  expect(taggedCell("Spring launch banner")).toMatch(/\(4 minutes ago\)$/);
  expect(calls).toHaveLength(1); // the list was not loaded again
});

test.each([
  // Server and browser clocks disagree: the tagging time is 10 s past the viewer's clock.
  ["2030-01-01T00:05:10Z"],
  // Tagged 10 s before the viewer's clock, under a minute.
  ["2030-01-01T00:04:50Z"],
])(
  "a creative tagged at %s, under a minute either side of the viewer's clock, was tagged now",
  async (taggedAt) => {
    jest.useFakeTimers({ now: new Date("2030-01-01T00:05:00Z") });
    sessionStorage.setItem(SESSION_KEY, "session-token");
    serve(() => ({
      status: 200,
      body: [{ ...banner, tagged_at: taggedAt }],
    }));
    render(<App apiBaseUrl={API} authMode="standin" />);
    expect(await screen.findByText("Spring launch banner")).toBeTruthy();
    expect(taggedCell("Spring launch banner")).toMatch(/\(now\)$/);
  },
);

function serveList(body: unknown) {
  globalThis.fetch = jest.fn(
    async () => ({ status: 200, ok: true, json: async () => body }) as Response,
  ) as typeof fetch;
}

// jest.global-setup.cjs runs the tests in Asia/Kolkata (UTC+05:30), the viewer's zone here.
test.each([
  // Tagged Jan 1 at 11:00 PM, viewed Jan 3 at 12:30 AM: 25.5 hours, two calendar days back.
  ["2030-01-01T17:30:00Z", "2030-01-02T19:00:00Z", /yesterday/],
  // Tagged Dec 15, 2028, viewed Jan 5, 2030: 386 days, two calendar years back.
  ["2028-12-15T06:30:00Z", "2030-01-05T06:30:00Z", /last year/],
])(
  "how long ago never names a calendar day or year the shown date contradicts (tagged %s, now %s)",
  async (taggedAt, now, wrong) => {
    jest.useFakeTimers({ now: new Date(now) });
    sessionStorage.setItem(SESSION_KEY, "session-token");
    serveList([
      {
        id: "00000000-0000-4000-8000-000000000001",
        name: "Spring launch banner",
        status: "tagged",
        tag: "display-banner",
        created_at: taggedAt,
        tagged_at: taggedAt,
      },
    ]);
    render(<App apiBaseUrl={API} authMode="standin" />);
    expect(await screen.findByText("Spring launch banner")).toBeTruthy();
    expect(taggedCell("Spring launch banner")).not.toMatch(wrong);
  },
);

test("an expired session returns to sign-in", async () => {
  sessionStorage.setItem(SESSION_KEY, "expired-token");
  serve(() => ({ status: 401, body: { error: "unauthorized" } }));
  render(<App apiBaseUrl={API} authMode="standin" />);
  await waitFor(() =>
    expect(screen.getByRole("form", { name: "Sign in" })).toBeTruthy(),
  );
  expect(sessionStorage.getItem(SESSION_KEY)).toBeNull();
});

test("Clerk mode without a publishable key says so", () => {
  render(<App apiBaseUrl={API} authMode="clerk" />);
  expect(screen.getByRole("alert").textContent).toContain(
    "VITE_CLERK_PUBLISHABLE_KEY",
  );
});
