import { describe, it, expect, vi, afterEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { TopBar } from "./TopBar";
import { SnapshotEventsContext, type SnapshotEventsState } from "../api/events";
import { overviewFixture } from "../test/fixtures";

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
    vi.unstubAllGlobals();
  });

  it("shows the product name, the breadcrumb, and the last updated timestamp", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const overview = overviewFixture();
    const client = new QueryClient();
    client.setQueryData(["overview"], overview);

    renderBar(client);

    expect(screen.getByText("gh-ship-it-viz")).toBeInTheDocument();
    expect(screen.getByText("Overview")).toBeInTheDocument();
    expect(
      screen.getByText(`Last updated ${new Date(overview.pollCompletedAt!).toLocaleTimeString()}`),
    ).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Theme" })).toBeInTheDocument();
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

  it("renders a thin top progress bar while refreshing and hides it when idle", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({ source: "cache", cachedAt: "2026-12-18T08:00:00Z", progress: { phase: "reading", done: 1, total: 3 } }),
    );

    const { rerender } = renderBar(client);
    expect(screen.getByRole("progressbar", { name: "Refreshing data" })).toBeInTheDocument();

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
  });
});
