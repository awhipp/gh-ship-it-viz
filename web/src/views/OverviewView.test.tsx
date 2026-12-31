import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { ATTENTION_REASONS, OVERVIEW_TILES, stageTooltip } from "../copy";
import { OverviewView } from "./OverviewView";
import * as format from "./format";
import { overviewFixture } from "../test/fixtures";

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function LocationProbe() {
  const { search } = useLocation();
  return <output data-testid="location-search">{search}</output>;
}

function renderView(client: QueryClient, initialEntry = "/") {
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <LocationProbe />
        <Routes>
          <Route path="/" element={<OverviewView />} />
          <Route path="/repos/:owner/:repo" element={<p>repo level</p>} />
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

describe("OverviewView", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("renders summary tiles, pipeline bar, attention empty state, and prose-free repository chips", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(overviewFixture())));

    renderView(newClient());

    expect(await screen.findByText("acme/widgets")).toHaveAttribute("href", "/repos/acme/widgets");
    expect(screen.getByRole("button", { name: /Active flows/ })).toHaveTextContent("2");
    expect(screen.getByRole("button", { name: /Waiting on you/ })).toHaveAttribute("data-muted", "true");
    expect(screen.getByRole("button", { name: /Blocked tickets/ })).toHaveAttribute("data-muted", "false");
    expect(screen.getByRole("button", { name: /Tickets done/ })).toHaveTextContent("0 / 0");
    expect(screen.getByText("Plan 1")).toBeInTheDocument();
    expect(screen.getByText("Implement 1")).toBeInTheDocument();
    expect(screen.getByText("2 active")).toBeInTheDocument();
    expect(screen.getByText("5 open")).toBeInTheDocument();
    expect(screen.getByText("Nothing needs attention right now.")).toBeInTheDocument();
    expect(screen.queryByText(/Active flows:/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Open tickets:/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Flows by stage:/)).not.toBeInTheDocument();
    expect(screen.queryByText(/awaiting human gate/i)).not.toBeInTheDocument();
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
    const stageNames = vi.spyOn(format, "stageNames");
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(overviewFixture()))
      .mockResolvedValueOnce(jsonResponse(overviewFixture({ pollCompletedAt: "2026-12-18T10:01:00Z" })));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);
    await screen.findByText("acme/widgets");
    const rendersBefore = stageNames.mock.calls.length;
    expect(rendersBefore).toBeGreaterThan(0);
    await act(() => client.refetchQueries({ queryKey: ["overview"] }));
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(stageNames.mock.calls.length).toBe(rendersBefore);
    stageNames.mockRestore();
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

  it("computes Tickets done progress ring across Merged/Closed flows and mutes zero-value tiles", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        totals: {
          repos: 1,
          activeFlows: 2,
          openTickets: 3,
          blockedTickets: 0,
          awaitingHumanGate: 0,
          flowsByStage: { Plan: 1, Implement: 1 },
        },
        flows: [
          {
            repository: "acme/widgets",
            slug: "impl-a",
            stage: "Implement",
            groupStage: "Implement",
            badges: [],
            ticketCounts: { closed: 2, open: 3, openValidated: 1 },
            blockedTickets: 0,
            openPullRequest: false,
            readError: "",
            refreshing: false,
          },
          {
            repository: "acme/widgets",
            slug: "done-b",
            stage: "Merged/Closed",
            groupStage: "Merged/Closed",
            badges: [],
            ticketCounts: { closed: 4, open: 0, openValidated: 0 },
            blockedTickets: 0,
            openPullRequest: false,
            readError: "",
            refreshing: false,
          },
          {
            repository: "acme/widgets",
            slug: "plan-c",
            stage: "Plan",
            groupStage: "Plan",
            badges: [],
            ticketCounts: null,
            blockedTickets: 0,
            openPullRequest: false,
            readError: "",
            refreshing: false,
          },
        ],
      }),
    );

    renderView(client);

    const waitingTile = screen.getByRole("button", { name: /Waiting on you/ });
    const blockedTile = screen.getByRole("button", { name: /Blocked tickets/ });
    const doneTile = screen.getByRole("button", { name: /Tickets done/ });
    expect(waitingTile).toHaveAttribute("data-muted", "true");
    expect(waitingTile).toHaveTextContent("None waiting");
    expect(blockedTile).toHaveAttribute("data-muted", "true");
    expect(blockedTile).toHaveTextContent("None blocked");
    expect(doneTile).toHaveTextContent("6 / 9");
    expect(doneTile.querySelector("svg")).toHaveAttribute("data-percent", "67");
  });

  it("orders active pipeline segments canonically, hides zero and Merged/Closed counts, and toggles stage in URL", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        totals: {
          repos: 1,
          activeFlows: 5,
          openTickets: 2,
          blockedTickets: 0,
          awaitingHumanGate: 0,
          flowsByStage: {
            Unknown: 1,
            "Merged/Closed": 3,
            Review: 1,
            Spec: 0,
            Plan: 2,
            Loading: 1,
          },
        },
      }),
    );

    renderView(client);

    const pipeline = screen.getByRole("region", { name: "Active flows by stage" });
    const buttons = within(pipeline).getAllByRole("button");
    expect(buttons.map((b) => b.getAttribute("data-stage"))).toEqual([
      "Plan",
      "Review",
      "Loading",
      "Unknown",
    ]);

    const reviewBtn = within(pipeline).getByRole("button", { name: /Review/ });
    const planBtn = within(pipeline).getByRole("button", { name: /Plan/ });

    fireEvent.click(reviewBtn);
    expect(screen.getByTestId("location-search")).toHaveTextContent("?stage=Review");
    expect(reviewBtn).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(planBtn);
    expect(screen.getByTestId("location-search")).toHaveTextContent("?stage=Plan");
    expect(planBtn).toHaveAttribute("aria-pressed", "true");
    expect(reviewBtn).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(planBtn);
    expect(screen.getByTestId("location-search")).toHaveTextContent("");
    expect(planBtn).toHaveAttribute("aria-pressed", "false");
  });

  it("filters Needs attention by overview.flows groupStage including Loading and Unknown and excludes unmatched rows", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const baseData = overviewFixture({
      totals: {
        repos: 1,
        activeFlows: 3,
        openTickets: 1,
        blockedTickets: 1,
        awaitingHumanGate: 0,
        flowsByStage: { Implement: 1, Loading: 1, Unknown: 1 },
      },
      flows: [
        {
          repository: "acme/widgets",
          slug: "impl-flow",
          stage: "Implement",
          groupStage: "Implement",
          badges: [],
          ticketCounts: { closed: 0, open: 1, openValidated: 1 },
          blockedTickets: 1,
          openPullRequest: false,
          readError: "",
          refreshing: false,
        },
        {
          repository: "acme/widgets",
          slug: "loading-flow",
          stage: null,
          groupStage: "Loading",
          badges: [],
          ticketCounts: null,
          blockedTickets: 0,
          openPullRequest: false,
          readError: "",
          refreshing: true,
        },
        {
          repository: "acme/widgets",
          slug: "unknown-err",
          stage: null,
          groupStage: "Unknown",
          badges: [],
          ticketCounts: null,
          blockedTickets: 0,
          openPullRequest: false,
          readError: "timeout",
          refreshing: false,
        },
      ],
      attention: [
        {
          repository: "acme/widgets",
          slug: "unknown-err",
          reason: "read-error",
          detail: "Could not read flow: timeout",
          url: "https://github.com/acme/widgets",
        },
        {
          repository: "acme/widgets",
          slug: "loading-flow",
          reason: "close-out-pending",
          detail: "Close-out is pending before a PR is opened",
          url: "https://github.com/acme/widgets",
        },
        {
          repository: "acme/widgets",
          slug: "impl-flow",
          reason: "blocked",
          detail: "1 blocked ticket",
          url: "https://github.com/acme/widgets/issues/9",
        },
        {
          repository: "acme/widgets",
          slug: "orphan-flow",
          reason: "blocked",
          detail: "2 blocked tickets",
          url: "https://github.com/acme/widgets/issues/10",
        },
      ],
    });

    const client = newClient();
    client.setQueryData(["overview"], baseData);

    const { unmount } = renderView(client, "/?stage=Loading");
    expect(screen.getByText("Close-out is pending before a PR is opened")).toBeInTheDocument();
    expect(screen.queryByText("Could not read flow: timeout")).not.toBeInTheDocument();
    expect(screen.queryByText("1 blocked ticket")).not.toBeInTheDocument();
    expect(screen.queryByText("2 blocked tickets")).not.toBeInTheDocument();
    unmount();

    const unknownView = renderView(client, "/?stage=Unknown");
    expect(screen.getByText("Could not read flow: timeout")).toBeInTheDocument();
    expect(screen.queryByText("Close-out is pending before a PR is opened")).not.toBeInTheDocument();
    expect(screen.queryByText("2 blocked tickets")).not.toBeInTheDocument();
    unknownView.unmount();

    renderView(client, "/?stage=Spec");
    expect(screen.getByText("No flows need attention in this stage.")).toBeInTheDocument();
  });

  it("renders Needs attention rows in severity order with non-color chips, flow links, and external GitHub links", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        attention: [
          {
            repository: "acme/widgets",
            slug: "merge-me",
            reason: "awaiting-merge",
            detail: "PR #5 is ready to merge",
            url: "https://github.com/acme/widgets/pull/5",
          },
          {
            repository: "acme/widgets",
            slug: "broken",
            reason: "read-error",
            detail: "Could not read flow: rate limit",
            url: "https://github.com/acme/widgets/issues/2",
          },
          {
            repository: "acme/widgets",
            slug: "stale-pr",
            reason: "pr-body-stale",
            detail: "PR #9 description is out of date",
            url: "https://github.com/acme/widgets/pull/9",
          },
          {
            repository: "acme/widgets",
            slug: "revise",
            reason: "changes-requested",
            detail: "Spec has changes requested",
            url: "https://github.com/acme/widgets/issues/3",
          },
          {
            repository: "acme/widgets",
            slug: "stuck",
            reason: "blocked",
            detail: "2 blocked tickets",
            url: "https://github.com/acme/widgets/issues/4",
          },
          {
            repository: "acme/widgets",
            slug: "close-me",
            reason: "close-out-pending",
            detail: "Close-out is pending before a PR is opened",
            url: "https://github.com/acme/widgets/issues/6",
          },
        ],
      }),
    );

    renderView(client);

    const inbox = screen.getByRole("region", { name: "Needs attention" });
    const rows = within(inbox).getAllByRole("listitem");
    expect(rows).toHaveLength(6);
    expect(rows[0]).toHaveTextContent("PR #5 is ready to merge");
    expect(rows[0]).toHaveTextContent(ATTENTION_REASONS["awaiting-merge"].label);
    expect(rows[0]).toHaveTextContent(ATTENTION_REASONS["awaiting-merge"].symbol);
    expect(rows[1]).toHaveTextContent("Could not read flow: rate limit");
    expect(rows[2]).toHaveTextContent("PR #9 description is out of date");
    expect(rows[3]).toHaveTextContent("Spec has changes requested");
    expect(rows[4]).toHaveTextContent("2 blocked tickets");
    expect(rows[5]).toHaveTextContent("Close-out is pending before a PR is opened");

    expect(within(rows[0]).getByRole("link", { name: "acme/widgets / merge-me" })).toHaveAttribute(
      "href",
      "/repos/acme/widgets/flows/merge-me",
    );
    const external = within(rows[0]).getByRole("link", { name: /merge-me.*GitHub/ });
    expect(external).toHaveAttribute("href", "https://github.com/acme/widgets/pull/5");
    expect(external).toHaveAttribute("target", "_blank");
    expect(external).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("opens copy-module tooltips on keyboard focus and provides visible focus rings and non-color cues", async () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        totals: {
          repos: 1,
          activeFlows: 1,
          openTickets: 2,
          blockedTickets: 1,
          awaitingHumanGate: 1,
          flowsByStage: { "Awaiting merge": 1 },
        },
        attention: [
          {
            repository: "acme/widgets",
            slug: "ship-now",
            reason: "awaiting-merge",
            detail: "PR #12 is ready to merge",
            url: "https://github.com/acme/widgets/pull/12",
          },
        ],
      }),
    );

    renderView(client);

    const tileChecks = [
      { name: /Active flows/, tooltip: OVERVIEW_TILES.activeFlows.tooltip },
      { name: /Waiting on you/, tooltip: OVERVIEW_TILES.waitingOnYou.tooltip },
      { name: /Blocked tickets/, tooltip: OVERVIEW_TILES.blockedTickets.tooltip },
      { name: /Tickets done/, tooltip: OVERVIEW_TILES.ticketsDone.tooltip },
    ];
    for (const check of tileChecks) {
      const btn = screen.getByRole("button", { name: check.name });
      expect(btn.className).toContain("focus-visible:ring-2");
      act(() => btn.focus());
      expect(await screen.findByRole("tooltip")).toHaveTextContent(check.tooltip);
      act(() => btn.blur());
    }

    const pipeline = screen.getByRole("region", { name: "Active flows by stage" });
    const segment = within(pipeline).getByRole("button", { name: /Awaiting merge/ });
    expect(segment.className).toContain("focus-visible:ring-2");
    act(() => segment.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(stageTooltip("Awaiting merge", 1));
    act(() => segment.blur());

    const inbox = screen.getByRole("region", { name: "Needs attention" });
    const reasonChip = within(inbox).getByText(ATTENTION_REASONS["awaiting-merge"].label).closest("[tabindex='0']") as HTMLElement;
    expect(reasonChip).not.toBeNull();
    expect(reasonChip.className).toContain("focus-visible:ring-2");
    act(() => reasonChip.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(ATTENTION_REASONS["awaiting-merge"].tooltip);

    const waitingTile = screen.getByRole("button", { name: /Waiting on you/ });
    const blockedTile = screen.getByRole("button", { name: /Blocked tickets/ });
    expect(waitingTile).toHaveTextContent("Action needed");
    expect(blockedTile).toHaveTextContent("Blocked");

    const flowLink = within(inbox).getByRole("link", { name: "acme/widgets / ship-now" });
    const githubLink = within(inbox).getByRole("link", { name: /ship-now.*GitHub/ });
    expect(flowLink.className).toContain("focus-visible:ring-2");
    expect(githubLink.className).toContain("focus-visible:ring-2");
  });
});
