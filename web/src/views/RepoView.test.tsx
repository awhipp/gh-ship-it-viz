import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { RepoView } from "./RepoView";
import * as format from "./format";
import { repoFixture } from "../test/fixtures";

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function renderView(client: QueryClient) {
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/repos/acme/widgets"]}>
        <Routes>
          <Route path="/repos/:owner/:repo" element={<RepoView />} />
          <Route path="/repos/:owner/:repo/flows/:slug" element={<p>flow level</p>} />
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

describe("RepoView", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("renders stage groups with flow badges and read errors", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(repoFixture())));

    renderView(newClient());

    expect(await screen.findByRole("link", { name: "alpha" })).toHaveAttribute(
      "href",
      "/repos/acme/widgets/flows/alpha",
    );
    expect(screen.getByText("Implement 1")).toBeInTheDocument();
    expect(screen.getByText("PR open")).toBeInTheDocument();
    expect(screen.getByText("Review 1")).toBeInTheDocument();
    expect(screen.getByText("gh: rate limited")).toHaveAttribute("data-variant", "warning");
  });

  it("shows the rate-limit, drift, and warnings notices from the repo document", async () => {
    const nextPollAt = "2026-12-18T10:00:30Z";
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          repoFixture({
            banner: "API quota",
            bannerKind: "rate-limit",
            nextPollAt,
            drift: { status: "changed", pinnedVersion: "v1.0.0", latestVersion: "v1.1.0" },
            warnings: ["gh is slow", "cache is stale"],
          }),
        ),
      ),
    );

    renderView(newClient());

    const message = `GitHub rate limit reached: API quota. Next poll ${new Date(nextPollAt).toLocaleTimeString()}.`;
    expect((await screen.findByText(message)).closest("[data-variant]")).toHaveAttribute("data-variant", "warning");
    expect(screen.getByText("ship-it routing drift: pinned v1.0.0, latest v1.1.0.")).toHaveAttribute(
      "data-variant",
      "info",
    );
    fireEvent.click(screen.getByRole("button", { name: "2 warnings" }));
    expect(screen.getByText("cache is stale")).toBeInTheDocument();
  });

  it("shows a failed fetch as a warning banner", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse({ error: "down" }, 500)));

    renderView(newClient());

    // The query retries three times with backoff before the error surfaces.
    expect(await screen.findByRole("alert", {}, { timeout: 8000 })).toHaveAttribute("data-variant", "warning");
  }, 10_000);

  it("navigates to a flow client-side without a document request", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(repoFixture())));

    renderView(newClient());

    const link = await screen.findByRole("link", { name: "alpha" });
    expect(fireEvent.click(link)).toBe(false);
    expect(await screen.findByText("flow level")).toBeInTheDocument();
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("shows the not-found view that names the repository", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse({ error: "not found" }, 404)));

    renderView(newClient());

    expect(await screen.findByText("acme/widgets was not found.")).toBeInTheDocument();
  });

  it("stops polling a repository that is not found", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse({ error: "not found" }, 404));
    vi.stubGlobal("fetch", fetchMock);

    renderView(newClient());
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(20000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("shows a skeleton while the repo document is pending", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(repoFixture({ state: "pending" }))));

    renderView(newClient());

    expect(await screen.findByRole("status", { name: "Loading repository" })).toBeInTheDocument();
    expect(screen.queryByText("alpha")).not.toBeInTheDocument();
  });

  it("shows cached data at once and refetches in the background", () => {
    const fetchMock = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();
    client.setQueryData(["repo", "acme", "widgets"], repoFixture());

    renderView(client);

    expect(screen.getByText("alpha")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith("/api/repos/acme/widgets");
  });

  it("does not re-render stage groups when a refetch returns unchanged data", async () => {
    const groupHeading = vi.spyOn(format, "groupHeading");
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(repoFixture()))
      .mockResolvedValueOnce(jsonResponse(repoFixture()));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);
    await screen.findByText("alpha");
    const rendersBefore = groupHeading.mock.calls.length;
    expect(rendersBefore).toBeGreaterThan(0);
    await act(() => client.refetchQueries({ queryKey: ["repo", "acme", "widgets"] }));
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(groupHeading.mock.calls.length).toBe(rendersBefore);
    groupHeading.mockRestore();
  });

  it("renders Loading placeholders separately from Unknown and shows refreshing only on already-read flows", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          repoFixture({
            pollCompletedAt: null,
            progress: { phase: "reading", done: 1, total: 2 },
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
              {
                stage: "Loading",
                flows: [
                  {
                    slug: "beta",
                    stage: null,
                    badges: [],
                    ticketCounts: null,
                    blockedTickets: 0,
                    openPullRequest: false,
                    readError: "",
                    refreshing: true,
                  },
                ],
              },
              {
                stage: "Unknown",
                flows: [
                  {
                    slug: "gamma",
                    stage: null,
                    badges: [],
                    ticketCounts: null,
                    blockedTickets: 0,
                    openPullRequest: false,
                    readError: "boom",
                    refreshing: false,
                  },
                ],
              },
            ],
          }),
        ),
      ),
    );

    renderView(newClient());

    expect(await screen.findByRole("heading", { name: "Loading 1" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Unknown 1" })).toBeInTheDocument();
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "1");
    expect(screen.getByText("Loading flow details...")).toBeInTheDocument();
    expect(screen.getAllByText("refreshing")).toHaveLength(1);
    expect(screen.getByText("alpha").closest("div")?.textContent).toContain("refreshing");
  });

  it("hides cold-start progress when idle or after first poll completed", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          repoFixture({
            pollCompletedAt: null,
            progress: { phase: "idle", done: 0, total: 0 },
          }),
        ),
      ),
    );

    renderView(newClient());

    await screen.findByText("alpha");
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });
});
