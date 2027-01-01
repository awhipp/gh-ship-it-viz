import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { ATTENTION_REASONS, FILTER_BAR, OVERVIEW_TILES, REPO_CARD_COPY, stageTooltip } from "../copy";
import { FilterBar } from "../components/FilterBar";
import { OverviewView } from "./OverviewView";
import { useFlowFilters } from "./useFlowFilters";
import * as format from "./format";
import { overviewFixture } from "../test/fixtures";
import type { AttentionItem, FlowSummary, RepoSummary } from "../api/types";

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

    expect(await screen.findByRole("link", { name: "acme/widgets" })).toHaveAttribute(
      "href",
      "/repos/acme/widgets",
    );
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

    expect(fireEvent.click(await screen.findByRole("link", { name: "acme/widgets" }))).toBe(false);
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

    expect(screen.getByRole("link", { name: "acme/widgets" })).toBeInTheDocument();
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
    await screen.findByRole("link", { name: "acme/widgets" });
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
    await screen.findByRole("link", { name: "acme/widgets" });
    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    const notice = await screen.findByRole("alert");
    expect(notice).toHaveTextContent("/api/overview returned 500");
    expect(notice).toHaveAttribute("data-variant", "warning");
    expect(screen.getByRole("link", { name: "acme/widgets" })).toBeInTheDocument();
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
    expect(screen.getByRole("progressbar", { name: "Cold-start progress" })).toBeInTheDocument();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    expect(await screen.findByText("reading 2 / 5")).toBeInTheDocument();
    const bar = screen.getByRole("progressbar", { name: "Cold-start progress" });
    expect(bar).toHaveAttribute("aria-valuenow", "2");
    expect(bar).toHaveAttribute("aria-valuemax", "5");
    expect(screen.getByRole("link", { name: "acme/widgets" })).toBeInTheDocument();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    await waitFor(() => {
      expect(screen.queryByRole("progressbar", { name: "Cold-start progress" })).not.toBeInTheDocument();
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
    const attentionHeader = within(inbox).getByRole("heading", { name: "Needs attention" }).parentElement as HTMLElement;
    const attentionCountBadge = within(attentionHeader).getByText("1");
    expect(attentionCountBadge).toHaveAttribute("tabindex", "0");
    expect(attentionCountBadge.className).toContain("focus-visible:ring-2");
    act(() => attentionCountBadge.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(REPO_CARD_COPY.attentionCountTooltip);
    act(() => attentionCountBadge.blur());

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

function makeFlow(overrides: Partial<FlowSummary> & Pick<FlowSummary, "repository" | "slug" | "groupStage">): FlowSummary {
  return {
    stage: overrides.groupStage === "Loading" || overrides.groupStage === "Unknown" ? null : overrides.groupStage,
    badges: [],
    ticketCounts: null,
    blockedTickets: 0,
    openPullRequest: false,
    readError: "",
    refreshing: false,
    ...overrides,
  };
}

function makeRepo(overrides: Partial<RepoSummary> & Pick<RepoSummary, "repository">): RepoSummary {
  return {
    activeFlows: 0,
    openTickets: 0,
    blockedTickets: 0,
    awaitingHumanGate: 0,
    flowsByStage: {},
    ...overrides,
  };
}

function RepoBoardFilterProbe() {
  const filters = useFlowFilters({ includeRepo: false });
  return (
    <div>
      <output data-testid="probe-state">
        {JSON.stringify({
          q: filters.q,
          stage: filters.stage,
          repo: filters.repo,
          hideMerged: filters.hideMerged,
          showMerged: filters.showMerged,
        })}
      </output>
      <FilterBar
        q={filters.q}
        stage={filters.stage}
        hideMerged={filters.hideMerged}
        onQueryChange={filters.setQuery}
        onStageChange={filters.setStage}
        onHideMergedChange={filters.setHideMerged}
      />
    </div>
  );
}

describe("OverviewView filters, cards, and Inactive folding", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("omits repository selector when repositories prop is undefined and ignores repo query when includeRepo is false", () => {
    render(
      <MemoryRouter initialEntries={["/?repo=acme/widgets&hideMerged=FALSE&stage=NotAStage&q=%20hi"]}>
        <LocationProbe />
        <RepoBoardFilterProbe />
      </MemoryRouter>,
    );

    expect(screen.queryByRole("combobox", { name: FILTER_BAR.repoLabel })).not.toBeInTheDocument();
    expect(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel })).toHaveValue(" hi");
    expect(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel })).toHaveValue("");
    expect(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel })).not.toBeChecked();
    expect(JSON.parse(screen.getByTestId("probe-state").textContent ?? "{}")).toEqual({
      q: " hi",
      stage: "",
      repo: "",
      hideMerged: false,
      showMerged: true,
    });

    fireEvent.click(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel }));
    expect(screen.getByTestId("location-search").textContent).not.toContain("hideMerged=");
  });

  it("persists q, stage, repo, and hideMerged in the URL, keeps tiles and pipeline unfiltered, and handles stage=Merged/Closed override", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    const flows: FlowSummary[] = [
      makeFlow({
        repository: "acme/alpha",
        slug: "active-spec",
        groupStage: "Spec",
        ticketCounts: { closed: 1, open: 2, openValidated: 1 },
      }),
      makeFlow({
        repository: "acme/alpha",
        slug: "done-old",
        groupStage: "Merged/Closed",
        ticketCounts: { closed: 4, open: 0, openValidated: 0 },
      }),
      makeFlow({
        repository: "acme/beta",
        slug: "build-feature",
        groupStage: "Implement",
        ticketCounts: { closed: 2, open: 3, openValidated: 1 },
      }),
      makeFlow({
        repository: "acme/gamma",
        slug: "shipped-only",
        groupStage: "Merged/Closed",
        ticketCounts: { closed: 3, open: 0, openValidated: 0 },
      }),
    ];
    const attention: AttentionItem[] = [
      {
        repository: "acme/alpha",
        slug: "active-spec",
        reason: "changes-requested",
        detail: "Spec has changes requested",
        url: "https://github.com/acme/alpha/issues/1",
      },
      {
        repository: "acme/beta",
        slug: "build-feature",
        reason: "blocked",
        detail: "1 blocked ticket",
        url: "https://github.com/acme/beta/issues/2",
      },
    ];
    client.setQueryData(
      ["overview"],
      overviewFixture({
        totals: {
          repos: 3,
          activeFlows: 2,
          openTickets: 5,
          blockedTickets: 1,
          awaitingHumanGate: 0,
          flowsByStage: { Spec: 1, Implement: 1 },
        },
        repositories: [
          makeRepo({ repository: "acme/alpha", activeFlows: 1, openTickets: 2, flowsByStage: { Spec: 1 } }),
          makeRepo({ repository: "acme/beta", activeFlows: 1, openTickets: 3, blockedTickets: 1, flowsByStage: { Implement: 1 } }),
          makeRepo({ repository: "acme/gamma", activeFlows: 0, openTickets: 0, flowsByStage: {} }),
        ],
        flows,
        attention,
      }),
    );

    const first = renderView(client, "/");

    // Default: hideMerged is checked, tiles and pipeline reflect global totals
    expect(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel })).toBeChecked();
    expect(screen.getByRole("button", { name: /Active flows/ })).toHaveTextContent("2");
    expect(screen.getByRole("button", { name: /Tickets done/ })).toHaveTextContent("10 / 15");

    // Search matches slug across alpha only while hiding merged-only matches
    fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
      target: { value: "DONE-OLD" },
    });
    expect(screen.getByTestId("location-search")).toHaveTextContent("?q=DONE-OLD");
    expect(screen.getByText(REPO_CARD_COPY.emptyAttentionFiltered)).toBeInTheDocument();
    const reposSection = screen.getByRole("region", { name: "Repositories" });
    expect(within(reposSection).queryByRole("link", { name: "acme/alpha" })).not.toBeInTheDocument();
    expect(within(reposSection).queryByRole("link", { name: "acme/beta" })).not.toBeInTheDocument();
    // Summary tiles and pipeline stay unfiltered
    expect(screen.getByRole("button", { name: /Active flows/ })).toHaveTextContent("2");
    const pipeline = screen.getByRole("region", { name: "Active flows by stage" });
    expect(within(pipeline).getAllByRole("button").map((b) => b.getAttribute("data-stage"))).toEqual([
      "Spec",
      "Implement",
    ]);

    // Uncheck Hide merged/closed -> reveals mixed repo matching done-old slug
    fireEvent.click(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel }));
    expect(screen.getByTestId("location-search").textContent).toContain("hideMerged=0");
    expect(within(reposSection).getByRole("link", { name: "acme/alpha" })).toBeInTheDocument();

    // Re-check Hide merged/closed, clear q, select repo=acme/beta
    fireEvent.click(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel }));
    fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
      target: { value: "" },
    });
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }), {
      target: { value: "acme/beta" },
    });
    expect(screen.getByTestId("location-search")).toHaveTextContent("?repo=acme%2Fbeta");
    const inbox = screen.getByRole("region", { name: "Needs attention" });
    expect(within(inbox).getByText("1 blocked ticket")).toBeInTheDocument();
    expect(within(inbox).queryByText("Spec has changes requested")).not.toBeInTheDocument();
    expect(within(reposSection).getByRole("link", { name: "acme/beta" })).toBeInTheDocument();
    expect(within(reposSection).queryByRole("link", { name: "acme/alpha" })).not.toBeInTheDocument();

    // Select stage=Merged/Closed while hideMerged is checked -> overrides hideMerged, empty attention inbox
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }), {
      target: { value: "" },
    });
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }), {
      target: { value: "Merged/Closed" },
    });
    const persistedSearch = screen.getByTestId("location-search").textContent ?? "";
    expect(persistedSearch).toContain("stage=Merged%2FClosed");
    expect(screen.getByText("No flows need attention in this stage.")).toBeInTheDocument();
    expect(within(reposSection).getByRole("link", { name: "acme/alpha" })).toBeInTheDocument();
    expect(within(reposSection).queryByRole("link", { name: "acme/beta" })).not.toBeInTheDocument();
    const inactive = screen.getByRole("region", { name: REPO_CARD_COPY.inactiveHeading });
    expect(within(inactive).getByRole("button", { name: /Inactive/ })).toHaveAttribute("aria-expanded", "true");
    expect(within(inactive).getByRole("link", { name: "acme/gamma" })).toBeInTheDocument();

    // Reload persistence at the persisted URL
    first.unmount();
    renderView(client, `/${persistedSearch}`);
    expect(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel })).toHaveValue("Merged/Closed");
    expect(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel })).toBeChecked();
    expect(screen.getByText("No flows need attention in this stage.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "acme/alpha" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "acme/gamma" })).toBeInTheDocument();
  });

  it("normalizes unrecognized stage query values to unset", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        flows: [makeFlow({ repository: "acme/widgets", slug: "one", groupStage: "Plan" })],
        attention: [
          {
            repository: "acme/widgets",
            slug: "one",
            reason: "blocked",
            detail: "1 blocked ticket",
            url: "https://github.com/acme/widgets/issues/1",
          },
        ],
      }),
    );

    renderView(client, "/?stage=Bogus");

    expect(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel })).toHaveValue("");
    expect(screen.getByText("1 blocked ticket")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Clear stage:/ })).not.toBeInTheDocument();
  });

  it("focuses search on / with preventDefault while ignoring editable targets and modifiers", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture());

    const { container } = renderView(client);
    const searchInput = screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel });

    // Editable controls ignore /
    const textarea = document.createElement("textarea");
    const editable = document.createElement("div");
    editable.setAttribute("contenteditable", "true");
    Object.defineProperty(editable, "isContentEditable", { value: true });
    container.appendChild(textarea);
    container.appendChild(editable);

    for (const target of [
      searchInput,
      screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }),
      textarea,
      editable,
    ]) {
      target.focus();
      const event = new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true });
      target.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(false);
    }

    // Modifier chords ignore /
    document.body.focus();
    for (const mod of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }]) {
      const event = new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true, ...mod });
      window.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(false);
      expect(document.activeElement).not.toBe(searchInput);
    }

    // Bare / outside editable targets prevents default and focuses search without inserting /
    const slashEvent = new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true });
    window.dispatchEvent(slashEvent);
    expect(slashEvent.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(searchInput);
    expect(searchInput).toHaveValue("");
  });

  it("sorts repository cards by severity, then attention count, then repository name, and renders mini pipeline, progress bar, and unfiltered non-zero attention chips", async () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    const flows: FlowSummary[] = [
      makeFlow({
        repository: "acme/zeta",
        slug: "merge-flow",
        groupStage: "Awaiting merge",
        ticketCounts: { closed: 3, open: 1, openValidated: 0 },
      }),
      makeFlow({
        repository: "acme/beta",
        slug: "two-blocked-a",
        groupStage: "Implement",
        ticketCounts: { closed: 1, open: 1, openValidated: 0 },
      }),
      makeFlow({
        repository: "acme/beta",
        slug: "two-blocked-b",
        groupStage: "Spec",
        ticketCounts: { closed: 1, open: 2, openValidated: 0 },
      }),
      makeFlow({
        repository: "acme/beta",
        slug: "old-merged",
        groupStage: "Merged/Closed",
        ticketCounts: { closed: 2, open: 0, openValidated: 0 },
      }),
      makeFlow({
        repository: "acme/alpha",
        slug: "one-blocked",
        groupStage: "Implement",
        ticketCounts: { closed: 0, open: 2, openValidated: 0 },
      }),
      makeFlow({
        repository: "acme/delta",
        slug: "calm",
        groupStage: "Plan",
      }),
      makeFlow({
        repository: "acme/charlie",
        slug: "calm",
        groupStage: "Plan",
      }),
    ];
    const attention: AttentionItem[] = [
      {
        repository: "acme/zeta",
        slug: "merge-flow",
        reason: "awaiting-merge",
        detail: "PR #1 is ready to merge",
        url: "https://github.com/acme/zeta/pull/1",
      },
      {
        repository: "acme/beta",
        slug: "two-blocked-a",
        reason: "blocked",
        detail: "1 blocked ticket",
        url: "https://github.com/acme/beta/issues/1",
      },
      {
        repository: "acme/beta",
        slug: "two-blocked-b",
        reason: "blocked",
        detail: "1 blocked ticket",
        url: "https://github.com/acme/beta/issues/2",
      },
      {
        repository: "acme/alpha",
        slug: "one-blocked",
        reason: "blocked",
        detail: "1 blocked ticket",
        url: "https://github.com/acme/alpha/issues/1",
      },
    ];
    client.setQueryData(
      ["overview"],
      overviewFixture({
        repositories: [
          makeRepo({ repository: "acme/delta", activeFlows: 1, flowsByStage: { Plan: 1 } }),
          makeRepo({ repository: "acme/alpha", activeFlows: 1, openTickets: 2, blockedTickets: 1, flowsByStage: { Implement: 1 } }),
          makeRepo({ repository: "acme/charlie", activeFlows: 1, flowsByStage: { Plan: 1 } }),
          makeRepo({ repository: "acme/beta", activeFlows: 2, openTickets: 3, blockedTickets: 2, flowsByStage: { Spec: 1, Implement: 1 } }),
          makeRepo({ repository: "acme/zeta", activeFlows: 1, openTickets: 1, awaitingHumanGate: 1, flowsByStage: { "Awaiting merge": 1 } }),
        ],
        flows,
        attention,
      }),
    );

    renderView(client, "/?stage=Spec");

    const reposRegion = screen.getByRole("region", { name: "Repositories" });
    // Stage=Spec leaves only acme/beta visible, yet its card stays unfiltered across mini pipeline, progress, and attention chips
    const betaCard = within(reposRegion).getByRole("link", { name: "acme/beta" }).closest("[data-repo-card]") as HTMLElement;
    expect(betaCard).not.toBeNull();
    expect(within(betaCard).getByText("Spec 1")).toBeInTheDocument();
    expect(within(betaCard).getByText("Implement 1")).toBeInTheDocument();
    const progress = within(betaCard).getByRole("progressbar");
    expect(progress).toHaveAttribute("aria-valuenow", "4");
    expect(progress).toHaveAttribute("aria-valuemax", "7");
    expect(within(betaCard).getByText("4 / 7")).toBeInTheDocument();
    expect(within(betaCard).getByText(REPO_CARD_COPY.ticketProgressLabel)).toBeInTheDocument();
    // Only non-zero attention chip (Blocked 2) renders; other reasons do not
    expect(within(betaCard).getByText(ATTENTION_REASONS.blocked.label)).toBeInTheDocument();
    expect(within(betaCard).getByText(ATTENTION_REASONS.blocked.symbol)).toBeInTheDocument();
    expect(within(betaCard).queryByText(ATTENTION_REASONS["awaiting-merge"].label)).not.toBeInTheDocument();
    expect(within(betaCard).queryByText(ATTENTION_REASONS["read-error"].label)).not.toBeInTheDocument();

    const activeBadge = within(betaCard).getByText("2 active");
    expect(activeBadge).toHaveAttribute("tabindex", "0");
    expect(activeBadge.className).toContain("focus-visible:ring-2");
    act(() => activeBadge.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(REPO_CARD_COPY.activeFlowsTooltip);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(/excluding Merged\/Closed flows/);
    act(() => activeBadge.blur());

    const openBadge = within(betaCard).getByText("3 open");
    expect(openBadge).toHaveAttribute("tabindex", "0");
    expect(openBadge.className).toContain("focus-visible:ring-2");
    act(() => openBadge.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(REPO_CARD_COPY.openTicketsTooltip);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(/including Merged\/Closed flows/);
    act(() => openBadge.blur());

    // Tooltips on mini pipeline segment, progress bar, and attention chip open on focus
    const specSegment = within(betaCard).getByText("Spec 1").closest("[tabindex='0']") as HTMLElement;
    expect(specSegment.className).toContain("focus-visible:ring-2");
    act(() => specSegment.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(stageTooltip("Spec", 1));
    act(() => specSegment.blur());

    expect(progress.className).toContain("focus-visible:ring-2");
    act(() => progress.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(REPO_CARD_COPY.ticketProgressTooltip);
    act(() => progress.blur());

    const blockedChip = within(betaCard).getByText(ATTENTION_REASONS.blocked.label).closest("[tabindex='0']") as HTMLElement;
    expect(blockedChip.className).toContain("focus-visible:ring-2");
    act(() => blockedChip.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(ATTENTION_REASONS.blocked.tooltip);
    act(() => blockedChip.blur());

    // Clear stage filter to verify sorting across all 5 repos
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }), {
      target: { value: "" },
    });
    const repoLinks = within(reposRegion).getAllByRole("link").map((el) => el.textContent);
    expect(repoLinks).toEqual([
      "acme/zeta",
      "acme/beta",
      "acme/alpha",
      "acme/charlie",
      "acme/delta",
    ]);
  });

  it("keeps zero-flow repos visible only when unfiltered and folds merged-only repos under collapsible Inactive with auto-expand and manual toggle", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        repositories: [
          makeRepo({ repository: "acme/empty" }),
          makeRepo({ repository: "acme/active", activeFlows: 1, flowsByStage: { Plan: 1 } }),
          makeRepo({ repository: "acme/legacy" }),
          makeRepo({ repository: "acme/archive" }),
        ],
        flows: [
          makeFlow({ repository: "acme/active", slug: "live-flow", groupStage: "Plan" }),
          makeFlow({ repository: "acme/legacy", slug: "old-slug", groupStage: "Merged/Closed" }),
          makeFlow({ repository: "acme/archive", slug: "done-slug", groupStage: "Merged/Closed" }),
        ],
      }),
    );

    renderView(client, "/");

    const reposRegion = screen.getByRole("region", { name: "Repositories" });
    // Unfiltered: zero-flow acme/empty is visible in active section; Inactive starts collapsed with count 2
    expect(within(reposRegion).getByRole("link", { name: "acme/empty" })).toBeInTheDocument();
    expect(within(reposRegion).getByRole("link", { name: "acme/active" })).toBeInTheDocument();
    const inactiveRegion = screen.getByRole("region", { name: REPO_CARD_COPY.inactiveHeading });
    const inactiveToggle = within(inactiveRegion).getByRole("button", { name: /Inactive/ });
    expect(inactiveToggle).toHaveTextContent("2");
    expect(inactiveToggle).toHaveAttribute("aria-expanded", "false");
    expect(inactiveToggle.className).toContain("focus-visible:ring-2");
    expect(within(inactiveRegion).queryByRole("link", { name: "acme/legacy" })).not.toBeInTheDocument();

    // Manual toggle opens and closes Inactive
    fireEvent.click(inactiveToggle);
    expect(inactiveToggle).toHaveAttribute("aria-expanded", "true");
    expect(within(inactiveRegion).getByRole("link", { name: "acme/archive" })).toBeInTheDocument();
    expect(within(inactiveRegion).getByRole("link", { name: "acme/legacy" })).toBeInTheDocument();
    fireEvent.click(inactiveToggle);
    expect(inactiveToggle).toHaveAttribute("aria-expanded", "false");

    // Non-empty q matching inactive slug hides zero-flow acme/empty and auto-expands Inactive
    fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
      target: { value: "old-" },
    });
    expect(within(reposRegion).queryByRole("link", { name: "acme/empty" })).not.toBeInTheDocument();
    expect(within(inactiveRegion).getByRole("button", { name: /Inactive/ })).toHaveAttribute("aria-expanded", "true");
    expect(within(inactiveRegion).getByRole("link", { name: "acme/legacy" })).toBeInTheDocument();
    expect(within(inactiveRegion).queryByRole("link", { name: "acme/archive" })).not.toBeInTheDocument();

    // Manual collapse while auto-expanded stays respected as query is refined
    fireEvent.click(within(inactiveRegion).getByRole("button", { name: /Inactive/ }));
    expect(within(inactiveRegion).getByRole("button", { name: /Inactive/ })).toHaveAttribute("aria-expanded", "false");
    fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
      target: { value: "old-s" },
    });
    expect(within(inactiveRegion).getByRole("button", { name: /Inactive/ })).toHaveAttribute("aria-expanded", "false");

    // Clear q, select repo matching an inactive repo -> auto-expands
    fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
      target: { value: "" },
    });
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }), {
      target: { value: "acme/archive" },
    });
    expect(within(inactiveRegion).getByRole("button", { name: /Inactive/ })).toHaveAttribute("aria-expanded", "true");
    expect(within(inactiveRegion).getByRole("link", { name: "acme/archive" })).toBeInTheDocument();

    // Non-Merged/Closed stage hides Inactive completely
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }), {
      target: { value: "" },
    });
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }), {
      target: { value: "Plan" },
    });
    expect(screen.queryByRole("region", { name: REPO_CARD_COPY.inactiveHeading })).not.toBeInTheDocument();

    // Unchecking Hide merged/closed auto-expands Inactive
    fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }), {
      target: { value: "" },
    });
    fireEvent.click(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel }));
    expect(screen.getByRole("region", { name: REPO_CARD_COPY.inactiveHeading })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Inactive/ })).toHaveAttribute("aria-expanded", "true");
  });

  it("re-expands Inactive when the same auto-expand trigger is re-applied after a manual collapse and clear", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(
      ["overview"],
      overviewFixture({
        repositories: [
          makeRepo({ repository: "acme/active", activeFlows: 1, flowsByStage: { Plan: 1 } }),
          makeRepo({ repository: "acme/legacy" }),
        ],
        flows: [
          makeFlow({ repository: "acme/active", slug: "live-flow", groupStage: "Plan" }),
          makeFlow({ repository: "acme/legacy", slug: "old-slug", groupStage: "Merged/Closed" }),
        ],
      }),
    );

    renderView(client, "/");

    const toggle = () => screen.getByRole("button", { name: /Inactive/ });
    const triggers = [
      {
        label: "hideMerged off",
        activate: () => fireEvent.click(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel })),
        clear: () => fireEvent.click(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel })),
      },
      {
        label: "stage=Merged/Closed",
        activate: () =>
          fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }), {
            target: { value: "Merged/Closed" },
          }),
        clear: () =>
          fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }), {
            target: { value: "" },
          }),
      },
      {
        label: "matching repo",
        activate: () =>
          fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }), {
            target: { value: "acme/legacy" },
          }),
        clear: () =>
          fireEvent.change(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }), {
            target: { value: "" },
          }),
      },
      {
        label: "matching q",
        activate: () =>
          fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
            target: { value: "old-" },
          }),
        clear: () =>
          fireEvent.change(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }), {
            target: { value: "" },
          }),
      },
    ];

    for (const trigger of triggers) {
      trigger.activate();
      expect(toggle(), `${trigger.label}: initial auto-expand`).toHaveAttribute("aria-expanded", "true");

      fireEvent.click(toggle());
      expect(toggle(), `${trigger.label}: manual collapse`).toHaveAttribute("aria-expanded", "false");

      trigger.clear();
      expect(toggle(), `${trigger.label}: cleared`).toHaveAttribute("aria-expanded", "false");

      trigger.activate();
      expect(toggle(), `${trigger.label}: repeated auto-expand`).toHaveAttribute("aria-expanded", "true");

      trigger.clear();
      expect(toggle(), `${trigger.label}: reset`).toHaveAttribute("aria-expanded", "false");
    }
  });

  it("gives every filter control a visible focus ring", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture());

    renderView(client);

    expect(screen.getByRole("searchbox", { name: FILTER_BAR.searchLabel }).className).toContain("focus-visible:ring-2");
    expect(screen.getByRole("combobox", { name: FILTER_BAR.stageLabel }).className).toContain("focus-visible:ring-2");
    expect(screen.getByRole("combobox", { name: FILTER_BAR.repoLabel }).className).toContain("focus-visible:ring-2");
    expect(screen.getByRole("checkbox", { name: FILTER_BAR.hideMergedLabel }).className).toContain("focus-visible:ring-2");
  });
});
