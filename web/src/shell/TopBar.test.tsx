import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SnapshotEventsContext, type SnapshotEventsState } from "../api/events";
import { flowFixture, overviewFixture, repoFixture } from "../test/fixtures";
import { TopBar } from "./TopBar";

function renderBar(client: QueryClient, path = "/", events?: SnapshotEventsState) {
  const tree = (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/repos/:owner/:repo" element={<TopBar />} />
          <Route path="/repos/:owner/:repo/flows/:slug" element={<TopBar />} />
          <Route path="*" element={<TopBar />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>
  );
  return render(
    events ? <SnapshotEventsContext.Provider value={events}>{tree}</SnapshotEventsContext.Provider> : tree,
  );
}

describe("TopBar", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("shows the product name, breadcrumb, status dot, ticking age, and Refresh button", () => {
    vi.useFakeTimers();
    const now = new Date("2026-12-18T10:00:12Z");
    vi.setSystemTime(now);
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const overview = overviewFixture({ pollCompletedAt: "2026-12-18T10:00:00Z" });
    const client = new QueryClient();
    client.setQueryData(["overview"], overview);

    renderBar(client);

    expect(screen.getByText("gh-ship-it-viz")).toBeInTheDocument();
    expect(screen.getByText("Overview")).toBeInTheDocument();
    expect(screen.getByText("up to date")).toBeInTheDocument();
    expect(screen.getByText("updated 12s ago")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Refresh" })).toBeEnabled();
    expect(screen.getByRole("group", { name: "Theme" })).toBeInTheDocument();

    act(() => {
      vi.advanceTimersByTime(5000);
    });
    expect(screen.getByText("updated 17s ago")).toBeInTheDocument();
  });

  it("adds the repository crumb on a repo level", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client, "/repos/acme/widgets");

    expect(screen.getByRole("link", { name: "Overview" })).toHaveAttribute("href", "/");
    expect(screen.getByText("acme/widgets")).toBeInTheDocument();
  });

  it("adds the repository and flow crumbs on a flow level", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client, "/repos/acme/widgets/flows/alpha");

    expect(screen.getByRole("link", { name: "acme/widgets" })).toHaveAttribute("href", "/repos/acme/widgets");
    expect(screen.getByText("alpha")).toBeInTheDocument();
  });

  it("navigates back to the overview client-side from the breadcrumb", async () => {
    const fetchMock = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal("fetch", fetchMock);
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={["/repos/acme/widgets"]}>
          <Routes>
            <Route path="/repos/:owner/:repo" element={<TopBar />} />
            <Route path="/" element={<p>overview level</p>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(fireEvent.click(screen.getByRole("link", { name: "Overview" }))).toBe(false);
    expect(await screen.findByText("overview level")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("shows Connecting before the first poll completes", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture({ state: "pending", pollCompletedAt: null }));

    renderBar(client);

    expect(screen.getByText("Connecting")).toBeInTheDocument();
  });

  it("renders a thin top progress bar and refreshing status while refreshing and hides them when idle", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({ source: "cache", cachedAt: "2026-12-18T08:00:00Z", progress: { phase: "reading", done: 1, total: 3 } }),
    );

    const { rerender } = renderBar(client);
    expect(screen.getByRole("progressbar", { name: "Refreshing data" })).toBeInTheDocument();
    expect(screen.getByText("refreshing")).toBeInTheDocument();

    const idleEvents: SnapshotEventsState = {
      connected: true,
      latestEvent: {
        version: 2,
        progress: { phase: "idle", done: 0, total: 0 },
        pollCompletedAt: "2026-12-18T10:00:05Z",
        nextPollAt: null,
        banner: "",
        bannerKind: "",
        paused: false,
      },
    };
    rerender(
      <SnapshotEventsContext.Provider value={idleEvents}>
        <QueryClientProvider client={client}>
          <MemoryRouter initialEntries={["/repos/acme/widgets"]}>
            <Routes>
              <Route path="/repos/:owner/:repo" element={<TopBar />} />
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>
      </SnapshotEventsContext.Provider>,
    );
    expect(screen.queryByRole("progressbar", { name: "Refreshing data" })).not.toBeInTheDocument();
    expect(screen.getByText("up to date")).toBeInTheDocument();

    const activeEvents: SnapshotEventsState = {
      connected: true,
      latestEvent: {
        ...idleEvents.latestEvent!,
        version: 3,
        progress: { phase: "discovery", done: 0, total: 0 },
      },
    };
    rerender(
      <SnapshotEventsContext.Provider value={activeEvents}>
        <QueryClientProvider client={client}>
          <MemoryRouter initialEntries={["/repos/acme/widgets"]}>
            <Routes>
              <Route path="/repos/:owner/:repo" element={<TopBar />} />
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>
      </SnapshotEventsContext.Provider>,
    );
    expect(screen.getByRole("progressbar", { name: "Refreshing data" })).toBeInTheDocument();
    expect(screen.getByText("refreshing")).toBeInTheDocument();
  });

  it("shows paused status when poller is paused and idle", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture({ paused: true }));

    renderBar(client);

    expect(screen.getByText("paused")).toBeInTheDocument();
  });

  it("reflects active repo and flow document refreshing flags via query cache", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());
    client.setQueryData(
      ["repo", "acme", "widgets"],
      repoFixture({
        groups: [
          {
            stage: "Implement",
            flows: [
              {
                slug: "alpha",
                stage: "Implement",
                badges: [],
                ticketCounts: null,
                blockedTickets: 0,
                openPullRequest: false,
                readError: "",
                refreshing: false,
              },
            ],
          },
        ],
      }),
    );

    const { unmount } = renderBar(client, "/repos/acme/widgets");
    expect(screen.getByText("up to date")).toBeInTheDocument();

    act(() => {
      client.setQueryData(
        ["repo", "acme", "widgets"],
        repoFixture({
          groups: [
            {
              stage: "Implement",
              flows: [
                {
                  slug: "alpha",
                  stage: "Implement",
                  badges: [],
                  ticketCounts: null,
                  blockedTickets: 0,
                  openPullRequest: false,
                  readError: "",
                  refreshing: true,
                },
              ],
            },
          ],
        }),
      );
    });
    expect(screen.getByText("refreshing")).toBeInTheDocument();
    unmount();

    const flowClient = new QueryClient();
    flowClient.setQueryData(["overview"], overviewFixture());
    flowClient.setQueryData(["flow", "acme", "widgets", "alpha"], flowFixture({ refreshing: true }));
    renderBar(flowClient, "/repos/acme/widgets/flows/alpha");
    expect(screen.getByText("refreshing")).toBeInTheDocument();
  });

  it("dispatches Refresh scoped to overview, repo, or flow", async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response(null, { status: 202 })));
    vi.stubGlobal("fetch", fetchMock);

    for (const [path, wantUrl] of [
      ["/", "/api/refresh?scope=overview"],
      ["/repos/acme/widgets", "/api/refresh?scope=repo&repo=acme%2Fwidgets"],
      ["/repos/acme/widgets/flows/alpha", "/api/refresh?scope=flow&repo=acme%2Fwidgets&slug=alpha"],
    ] as const) {
      fetchMock.mockClear();
      const client = new QueryClient();
      client.setQueryData(["overview"], overviewFixture());
      const { unmount } = renderBar(client, path);

      fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
      await waitFor(() => {
        expect(fetchMock).toHaveBeenCalledWith(wantUrl, { method: "POST" });
      });
      unmount();
    }
  });

  it("disables Refresh with countdown on rate-limit envelope event", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-18T10:00:00Z"));
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    const events: SnapshotEventsState = {
      connected: true,
      latestEvent: {
        version: 4,
        progress: { phase: "idle", done: 0, total: 0 },
        pollCompletedAt: "2026-12-18T10:00:00Z",
        nextPollAt: "2026-12-18T10:00:30Z",
        banner: "rate limit exceeded",
        bannerKind: "rate-limit",
        paused: false,
      },
    };

    renderBar(client, "/", events);

    expect(screen.getByText("rate-limited (30s)")).toBeInTheDocument();
    const button = screen.getByRole("button", { name: "Refresh (30s)" });
    expect(button).toBeDisabled();

    act(() => {
      vi.advanceTimersByTime(10_000);
    });
    expect(screen.getByText("rate-limited (20s)")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Refresh (20s)" })).toBeDisabled();

    act(() => {
      vi.advanceTimersByTime(20_000);
    });
    expect(screen.getByText("up to date")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Refresh" })).toBeEnabled();
  });

  it("disables Refresh with countdown after a 429 response", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-18T10:00:00Z"));
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ retryAt: "2026-12-18T10:00:15Z" }), {
          status: 429,
          headers: { "Content-Type": "application/json", "Retry-After": "15" },
        }),
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client);

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    });

    expect(screen.getByText("rate-limited (15s)")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Refresh (15s)" })).toBeDisabled();

    act(() => {
      vi.advanceTimersByTime(15_000);
    });
    expect(screen.getByRole("button", { name: "Refresh" })).toBeEnabled();
    expect(screen.getByText("up to date")).toBeInTheDocument();
  });
});
