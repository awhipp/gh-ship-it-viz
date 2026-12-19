import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { OverviewView } from "./OverviewView";
import * as format from "./format";
import { overviewFixture } from "../test/fixtures";

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function renderView(client: QueryClient) {
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <Routes>
          <Route path="/" element={<OverviewView />} />
          <Route path="/repos/:owner/:repo" element={<p>repo level</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

describe("OverviewView", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("renders totals, stage counts, and the repository list", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(overviewFixture())));

    renderView(newClient());

    expect(await screen.findByText("acme/widgets")).toHaveAttribute("href", "/repos/acme/widgets");
    expect(screen.getByText("open tickets")).toBeInTheDocument();
    expect(screen.getByText("Flows by stage:")).toBeInTheDocument();
    expect(screen.getByText("Plan 1")).toBeInTheDocument();
    expect(screen.getByText("Implement 1")).toBeInTheDocument();
    expect(screen.getByText(/Open tickets: 5/)).toBeInTheDocument();
  });

  it("navigates to a repo client-side from its row", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture()));
    vi.stubGlobal("fetch", fetchMock);

    renderView(newClient());

    expect(fireEvent.click(await screen.findByText("acme/widgets"))).toBe(false);
    expect(await screen.findByText("repo level")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("shows a skeleton while the overview is pending", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse(overviewFixture({ state: "pending" }))),
    );

    renderView(newClient());

    expect(await screen.findByRole("status", { name: "Loading overview" })).toBeInTheDocument();
    expect(screen.queryByText("acme/widgets")).not.toBeInTheDocument();
  });

  it("shows cached data at once and refetches in the background", () => {
    const fetchMock = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture());

    renderView(client);

    expect(screen.getByText("acme/widgets")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith("/api/overview");
  });

  it("does not re-render unchanged repository rows when another field of the overview changes", async () => {
    const stageText = vi.spyOn(format, "stageText");
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(overviewFixture()))
      .mockResolvedValueOnce(jsonResponse(overviewFixture({ pollCompletedAt: "2026-12-18T10:01:00Z" })));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);
    await screen.findByText("acme/widgets");
    const rendersBefore = stageText.mock.calls.length;
    expect(rendersBefore).toBeGreaterThan(0);
    await act(() => client.refetchQueries({ queryKey: ["overview"] }));
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(stageText.mock.calls.length).toBe(rendersBefore);
    stageText.mockRestore();
  });

  it("shows a rate-limit warning that names the next poll and counts down to it", async () => {
    const nextPollAt = new Date(Date.now() + 60_000).toISOString();
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({ banner: "API quota", bannerKind: "rate-limit", nextPollAt }),
    );
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);

    const message = `GitHub rate limit reached: API quota. Next poll ${new Date(nextPollAt).toLocaleTimeString()}.`;
    expect(screen.getByText(message).closest("[data-variant]")).toHaveAttribute("data-variant", "warning");
    const countdown = screen.getByRole("button", { name: /Next poll in \d+s/ });
    const initial = countdown.textContent;
    await waitFor(() => expect(countdown.textContent).not.toBe(initial), { timeout: 3000 });
  });

  it("shows the absolute next poll time in a tooltip on the countdown", async () => {
    const nextPollAt = "2026-12-18T10:00:30Z";
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({ banner: "API quota", bannerKind: "rate-limit", nextPollAt }),
    );
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);
    act(() => screen.getByRole("button", { name: /Next poll in/ }).focus());

    expect(await screen.findByRole("tooltip")).toHaveTextContent(new Date(nextPollAt).toLocaleTimeString());
  });

  it("shows any other overview banner as a warning", () => {
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture({ banner: "Disk nearly full" }));
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);

    expect(screen.getByText("Disk nearly full")).toHaveAttribute("data-variant", "warning");
  });

  it("shows a changed drift as an info banner naming both versions", () => {
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({ drift: { status: "changed", pinnedVersion: "v1.0.0", latestVersion: "v1.1.0" } }),
    );
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);

    expect(screen.getByText("ship-it routing drift: pinned v1.0.0, latest v1.1.0.")).toHaveAttribute(
      "data-variant",
      "info",
    );
  });

  it("shows an unavailable drift as a muted banner", () => {
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture({ drift: { status: "unavailable", pinnedVersion: "v1.0.0" } }));
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);

    expect(screen.getByText("drift check unavailable")).toHaveAttribute("data-variant", "muted");
  });

  it("collapses two warnings into one control that expands to the warning text", () => {
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture({ warnings: ["gh is slow", "cache is stale"] }));
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);
    const control = screen.getByRole("button", { name: "2 warnings" });
    expect(screen.queryByText("gh is slow")).not.toBeInTheDocument();

    fireEvent.click(control);

    expect(control).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("gh is slow")).toBeInTheDocument();
    expect(screen.getByText("cache is stale")).toBeInTheDocument();
  });

  it("labels a single warning as 1 warning", () => {
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture({ warnings: ["gh is slow"] }));
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));

    renderView(client);

    expect(screen.getByRole("button", { name: "1 warning" })).toBeInTheDocument();
  });

  it("keeps the last data and shows a notice when a refetch fails", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(overviewFixture()))
      .mockResolvedValueOnce(jsonResponse({ error: "down" }, 500));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);
    await screen.findByText("acme/widgets");
    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    const notice = await screen.findByRole("alert");
    expect(notice).toHaveTextContent("/api/overview returned 500");
    expect(notice).toHaveAttribute("data-variant", "warning");
    expect(screen.getByText("acme/widgets")).toBeInTheDocument();
  });

  it("renders cold-start steps and determinate progress bar while pending and reading before first poll completes", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(
          overviewFixture({
            state: "pending",
            pollCompletedAt: null,
            progress: { phase: "discovery", done: 0, total: 0 },
          }),
        ),
      )
      .mockResolvedValueOnce(
        jsonResponse(
          overviewFixture({
            state: "ready",
            pollCompletedAt: null,
            progress: { phase: "reading", done: 2, total: 5 },
          }),
        ),
      )
      .mockResolvedValueOnce(
        jsonResponse(
          overviewFixture({
            state: "ready",
            pollCompletedAt: "2026-12-18T10:00:05Z",
            progress: { phase: "idle", done: 0, total: 0 },
          }),
        ),
      );
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);

    await waitFor(() => {
      expect(screen.getByText("owners")).toBeInTheDocument();
      expect(screen.getByText("discovery").closest("li")).toHaveAttribute("data-status", "active");
    });
    expect(screen.getByRole("progressbar")).toBeInTheDocument();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    expect(await screen.findByText("reading 2 / 5")).toBeInTheDocument();
    const bar = screen.getByRole("progressbar");
    expect(bar).toHaveAttribute("aria-valuenow", "2");
    expect(bar).toHaveAttribute("aria-valuemax", "5");
    expect(screen.getByText("acme/widgets")).toBeInTheDocument();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    await waitFor(() => {
      expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    });
  });

  it("shows cached age pill on warm start and removes it once source becomes live", async () => {
    const twoHoursAgo = new Date(Date.now() - 2 * 3600 * 1000).toISOString();
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(
          overviewFixture({
            source: "cache",
            cachedAt: twoHoursAgo,
            progress: { phase: "reading", done: 1, total: 3 },
          }),
        ),
      )
      .mockResolvedValueOnce(
        jsonResponse(
          overviewFixture({
            source: "cache",
            cachedAt: twoHoursAgo,
            progress: { phase: "idle", done: 0, total: 0 },
          }),
        ),
      )
      .mockResolvedValueOnce(
        jsonResponse(
          overviewFixture({
            source: "live",
            cachedAt: null,
            progress: { phase: "idle", done: 0, total: 0 },
          }),
        ),
      );
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);

    expect(await screen.findByText("Showing data from 2h ago · refreshing")).toBeInTheDocument();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));
    expect(await screen.findByText("Showing data from 2h ago")).toBeInTheDocument();
    expect(screen.queryByText(/· refreshing/)).not.toBeInTheDocument();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));
    await waitFor(() => {
      expect(screen.queryByText(/Showing data from/)).not.toBeInTheDocument();
    });
  });
});
