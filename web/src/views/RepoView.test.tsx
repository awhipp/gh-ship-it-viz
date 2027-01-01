import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { FLOW_BADGES, REPO_BOARD_COPY, stageDescription, stageTooltip } from "../copy";
import { RepoView } from "./RepoView";
import * as format from "./format";
import { repoFixture } from "../test/fixtures";

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function LocationProbe() {
  const { search } = useLocation();
  return <output data-testid="location-search">{search}</output>;
}

function renderView(client: QueryClient, initialEntry = "/repos/acme/widgets") {
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <LocationProbe />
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
    expect(screen.getByText("gh: rate limited").closest("[data-variant]")).toHaveAttribute(
      "data-variant",
      "warning",
    );
    expect(screen.getByText("Read error:")).toBeInTheDocument();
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

  it("renders canonical stage columns in pipeline order, narrows empty stages, and stacks on narrow screens", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(repoFixture())));

    renderView(newClient());

    const board = await screen.findByLabelText(REPO_BOARD_COPY.boardLabel);
    expect(board).toHaveClass("flex-col", "lg:flex-row");

    const columns = board.querySelectorAll("section[data-stage]");
    expect(Array.from(columns, (col) => col.getAttribute("data-stage"))).toEqual([
      "Plan",
      "Spec",
      "Tickets",
      "Implement",
      "Review",
      "Awaiting merge",
      "Merged/Closed",
    ]);

    const planColumn = board.querySelector('section[data-stage="Plan"]') as HTMLElement;
    expect(planColumn).toHaveAttribute("data-empty", "true");
    expect(planColumn).toHaveClass("lg:w-32", "opacity-75");
    expect(within(planColumn).getByText("Plan 0")).toBeInTheDocument();
    expect(within(planColumn).getByText("0")).toBeInTheDocument();

    const implementColumn = board.querySelector('section[data-stage="Implement"]') as HTMLElement;
    expect(implementColumn).toHaveAttribute("data-empty", "false");
    expect(implementColumn).toHaveClass("lg:min-w-[16rem]", "lg:flex-1");
  });

  it("omits the repository selector, ignores repo URL param, persists q/stage/hideMerged, and focuses search on /", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          repoFixture({
            groups: [
              {
                stage: "Implement",
                flows: [
                  {
                    slug: "alpha-feature",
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
              {
                stage: "Review",
                flows: [
                  {
                    slug: "beta-fix",
                    stage: "Review",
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
        ),
      ),
    );

    renderView(newClient(), "/repos/acme/widgets?repo=other/repo");

    expect(await screen.findByRole("link", { name: "alpha-feature" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "beta-fix" })).toBeInTheDocument();
    expect(screen.queryByRole("combobox", { name: "Repository" })).not.toBeInTheDocument();

    const searchInput = screen.getByRole("searchbox", { name: "Search" });
    fireEvent.keyDown(window, { key: "/" });
    expect(searchInput).toHaveFocus();

    fireEvent.change(searchInput, { target: { value: "BETA" } });
    expect(screen.queryByRole("link", { name: "alpha-feature" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "beta-fix" })).toBeInTheDocument();
    expect(screen.getByTestId("location-search")).toHaveTextContent("q=BETA");

    // Repository substring match keeps matching flows visible.
    fireEvent.change(searchInput, { target: { value: "WIDGETS" } });
    expect(screen.getByRole("link", { name: "alpha-feature" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "beta-fix" })).toBeInTheDocument();

    fireEvent.change(searchInput, { target: { value: "" } });
    fireEvent.change(screen.getByRole("combobox", { name: "Stage" }), {
      target: { value: "Implement" },
    });
    expect(screen.getByRole("link", { name: "alpha-feature" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "beta-fix" })).not.toBeInTheDocument();
    expect(screen.getByTestId("location-search")).toHaveTextContent("stage=Implement");

    fireEvent.click(screen.getByRole("checkbox", { name: "Hide merged/closed" }));
    expect(screen.getByTestId("location-search")).toHaveTextContent("hideMerged=0");
  });

  it("collapses Merged/Closed by default on merged-only repos without showing No matching flows", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          repoFixture({
            groups: [
              {
                stage: "Merged/Closed",
                flows: [
                  {
                    slug: "done-one",
                    stage: "Merged/Closed",
                    badges: [{ text: "closed unmerged" }],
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
        ),
      ),
    );

    renderView(newClient());

    const board = await screen.findByLabelText(REPO_BOARD_COPY.boardLabel);
    expect(screen.queryByText(REPO_BOARD_COPY.emptyMatching)).not.toBeInTheDocument();
    const mergedColumn = board.querySelector('section[data-stage="Merged/Closed"]') as HTMLElement;
    expect(mergedColumn).toHaveAttribute("data-collapsed", "true");
    expect(within(mergedColumn).getByText("Merged/Closed 1")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "done-one" })).not.toBeInTheDocument();

    const toggle = within(mergedColumn).getByRole("button", { name: /Show Merged\/Closed/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(toggle);

    expect(screen.getByTestId("location-search")).toHaveTextContent("hideMerged=0");
    expect(mergedColumn).toHaveAttribute("data-collapsed", "false");
    expect(screen.getByRole("link", { name: "done-one" })).toBeInTheDocument();

    fireEvent.click(within(mergedColumn).getByRole("button", { name: /Hide Merged\/Closed/ }));
    expect(screen.getByTestId("location-search")).toHaveTextContent("");
    expect(mergedColumn).toHaveAttribute("data-collapsed", "true");
    expect(screen.queryByRole("link", { name: "done-one" })).not.toBeInTheDocument();
  });

  it("auto-expands Merged/Closed for hideMerged=0, hideMerged=false, and locks expanded for stage=Merged/Closed", async () => {
    const mergedDoc = repoFixture({
      groups: [
        {
          stage: "Merged/Closed",
          flows: [
            {
              slug: "shipped",
              stage: "Merged/Closed",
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
    });
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(mergedDoc)));

    const zero = renderView(newClient(), "/repos/acme/widgets?hideMerged=0");
    expect(await screen.findByRole("link", { name: "shipped" })).toBeInTheDocument();
    zero.unmount();

    const boolFalse = renderView(newClient(), "/repos/acme/widgets?hideMerged=false");
    expect(await screen.findByRole("link", { name: "shipped" })).toBeInTheDocument();
    boolFalse.unmount();

    renderView(newClient(), "/repos/acme/widgets?stage=Merged/Closed");
    expect(await screen.findByRole("link", { name: "shipped" })).toBeInTheDocument();
    const toggle = screen.getByRole("button", { name: /Shown Merged\/Closed/ });
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(toggle).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(toggle);
    expect(screen.getByRole("link", { name: "shipped" })).toBeInTheDocument();
    expect(screen.getByTestId("location-search")).toHaveTextContent("?stage=Merged/Closed");
  });

  it("renders rich flow cards with badge variants, open PR link and non-link fallbacks, progress, blocked chip, and tooltips", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          repoFixture({
            groups: [
              {
                stage: "Awaiting merge",
                flows: [
                  {
                    slug: "linked-pr",
                    stage: "Awaiting merge",
                    badges: [
                      { text: "open PR", url: "https://github.com/acme/widgets/pull/42" },
                      { text: "PR body stale" },
                      { text: "close-out pending" },
                      { text: "closed unmerged" },
                    ],
                    ticketCounts: { closed: 3, open: 1, openValidated: 1 },
                    blockedTickets: 2,
                    openPullRequest: true,
                    readError: "",
                    refreshing: false,
                  },
                ],
              },
              {
                stage: "Implement",
                flows: [
                  {
                    slug: "badge-without-url",
                    stage: "Implement",
                    badges: [{ text: "open PR" }],
                    ticketCounts: null,
                    blockedTickets: 0,
                    openPullRequest: true,
                    readError: "",
                    refreshing: false,
                  },
                  {
                    slug: "synthetic-open-pr",
                    stage: "Implement",
                    badges: [],
                    ticketCounts: { closed: 0, open: 2, openValidated: 0 },
                    blockedTickets: 0,
                    openPullRequest: true,
                    readError: "",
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

    const linkedCard = (await screen.findByRole("link", { name: "linked-pr" })).closest("div.bg-background") as HTMLElement;
    expect(linkedCard).toHaveTextContent(stageDescription("Awaiting merge"));

    const prLink = within(linkedCard).getByRole("link", { name: "open PR" });
    expect(prLink).toHaveAttribute("href", "https://github.com/acme/widgets/pull/42");
    expect(prLink).toHaveAttribute("target", "_blank");
    expect(prLink).toHaveAttribute("rel", "noopener noreferrer");
    expect(prLink).toHaveAttribute("data-variant", "info");
    expect(prLink).toHaveClass("focus-visible:ring-2");

    const staleBadge = within(linkedCard).getByText("PR body stale").closest("[data-variant]") as HTMLElement;
    expect(staleBadge).toHaveAttribute("data-variant", "warning");
    expect(staleBadge).toHaveAttribute("tabindex", "0");
    expect(staleBadge).toHaveClass("focus-visible:ring-2");
    expect(staleBadge).toHaveTextContent("↻");

    const closeOutBadge = within(linkedCard).getByText("close-out pending").closest("[data-variant]") as HTMLElement;
    expect(closeOutBadge).toHaveAttribute("data-variant", "warning");
    expect(closeOutBadge).toHaveTextContent("…");

    const closedUnmergedBadge = within(linkedCard).getByText("closed unmerged").closest("[data-variant]") as HTMLElement;
    expect(closedUnmergedBadge).toHaveAttribute("data-variant", "muted");
    expect(closedUnmergedBadge).toHaveTextContent("⊘");

    expect(within(linkedCard).getByText("3/4 tickets done")).toBeInTheDocument();
    const progress = within(linkedCard).getByRole("progressbar", { name: "linked-pr ticket progress" });
    expect(progress).toHaveAttribute("aria-valuenow", "3");
    expect(progress).toHaveAttribute("aria-valuemax", "4");

    const blockedChip = within(linkedCard).getByText("2 blocked").closest("[data-variant]") as HTMLElement;
    expect(blockedChip).toHaveAttribute("data-variant", "warning");
    expect(blockedChip).toHaveAttribute("tabindex", "0");
    expect(blockedChip).toHaveTextContent("⊘");

    fireEvent.focus(staleBadge);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(FLOW_BADGES["PR body stale"].tooltip);

    const noUrlCard = screen.getByRole("link", { name: "badge-without-url" }).closest("div.bg-background") as HTMLElement;
    expect(within(noUrlCard).queryByRole("link", { name: "open PR" })).not.toBeInTheDocument();
    expect(within(noUrlCard).getByText("open PR").closest("[data-variant]")).toHaveAttribute("data-variant", "info");
    expect(within(noUrlCard).queryByText(/tickets done/)).not.toBeInTheDocument();
    expect(within(noUrlCard).queryByText(/blocked/)).not.toBeInTheDocument();

    const syntheticCard = screen.getByRole("link", { name: "synthetic-open-pr" }).closest("div.bg-background") as HTMLElement;
    expect(within(syntheticCard).queryByRole("link", { name: "open PR" })).not.toBeInTheDocument();
    expect(within(syntheticCard).getByText("open PR").closest("[data-variant]")).toHaveAttribute("data-variant", "info");
    expect(within(syntheticCard).getByText("0/2 tickets done")).toBeInTheDocument();

    const planHeading = screen.getByRole("heading", { name: "Plan 0" });
    fireEvent.focus(planHeading);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(stageTooltip("Plan", 0));
  });

  it("shows distinct empty states when the repository has no flows vs when filters match zero flows", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(repoFixture({ groups: [] })))
      .mockResolvedValueOnce(jsonResponse(repoFixture()));
    vi.stubGlobal("fetch", fetchMock);

    const empty = renderView(newClient());
    expect(await screen.findByText(REPO_BOARD_COPY.emptyFlows)).toBeInTheDocument();
    empty.unmount();

    renderView(newClient(), "/repos/acme/widgets?q=does-not-exist");
    expect(await screen.findByText(REPO_BOARD_COPY.emptyMatching)).toBeInTheDocument();
  });

  it("appends optional Loading and Unknown columns only when present or selected", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(
          repoFixture({
            groups: [
              {
                stage: "Loading",
                flows: [
                  {
                    slug: "pending-one",
                    stage: null,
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
        ),
      )
      .mockResolvedValueOnce(
        jsonResponse(
          repoFixture({
            groups: [
              {
                stage: "Implement",
                flows: [
                  {
                    slug: "active-one",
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
              {
                stage: "Unknown",
                flows: [
                  {
                    slug: "mystery-one",
                    stage: null,
                    badges: [],
                    ticketCounts: null,
                    blockedTickets: 0,
                    openPullRequest: false,
                    readError: "parse failed",
                    refreshing: false,
                  },
                ],
              },
            ],
          }),
        ),
      );
    vi.stubGlobal("fetch", fetchMock);

    const loadingRun = renderView(newClient(), "/repos/acme/widgets?q=pending");
    const loadingBoard = await screen.findByLabelText(REPO_BOARD_COPY.boardLabel);
    expect(loadingBoard.querySelector('section[data-stage="Loading"]')).toBeInTheDocument();
    expect(loadingBoard.querySelector('section[data-stage="Unknown"]')).not.toBeInTheDocument();
    loadingRun.unmount();

    renderView(newClient(), "/repos/acme/widgets?stage=Unknown");
    const unknownBoard = await screen.findByLabelText(REPO_BOARD_COPY.boardLabel);
    expect(unknownBoard.querySelector('section[data-stage="Loading"]')).not.toBeInTheDocument();
    expect(unknownBoard.querySelector('section[data-stage="Unknown"]')).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "mystery-one" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "active-one" })).not.toBeInTheDocument();
  });
});
