import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { FlowView } from "./FlowView";
import * as format from "./format";
import * as flowLayout from "./flowLayout";
import {
  deriveIssueMark,
  FLOW_BADGES,
  formatLabelChip,
  stageDescription,
  statusChipMeta,
  STEPPER_STAGES,
  upNextText,
} from "../copy";
import { flowFixture } from "../test/fixtures";

function issueList() {
  return screen.getByRole("heading", { name: "Issues" }).closest("section") as HTMLElement;
}

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function renderView(client: QueryClient) {
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/repos/acme/widgets/flows/alpha"]}>
        <Routes>
          <Route path="/repos/:owner/:repo/flows/:slug" element={<FlowView />} />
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

describe("flow view helpers", () => {
  it("strips leading ship-it: prefixes and keeps other labels verbatim", () => {
    expect(formatLabelChip("ship-it:validated")).toEqual({ text: "validated", isShipIt: true });
    expect(formatLabelChip("ship-it:ticket")).toEqual({ text: "ticket", isShipIt: true });
    expect(formatLabelChip("priority:high")).toEqual({ text: "priority:high", isShipIt: false });
    expect(formatLabelChip("needs-qa")).toEqual({ text: "needs-qa", isShipIt: false });
  });

  it("derives issue marks with closed > blocked > reviewed > validated > open precedence", () => {
    expect(
      deriveIssueMark({
        state: "CLOSED",
        labels: ["ship-it:reviewed", "ship-it:validated"],
        blockers: [{ number: 1, title: "", url: "", state: "OPEN" }],
      }),
    ).toBe("closed");
    expect(
      deriveIssueMark({
        state: "OPEN",
        labels: ["ship-it:reviewed", "ship-it:validated"],
        blockers: [{ number: 1, title: "", url: "", state: "open" }],
      }),
    ).toBe("blocked");
    expect(
      deriveIssueMark({
        state: "OPEN",
        labels: ["ship-it:reviewed", "ship-it:validated"],
        blockers: [{ number: 1, title: "", url: "", state: "CLOSED" }],
      }),
    ).toBe("reviewed");
    expect(deriveIssueMark({ state: "OPEN", labels: ["ship-it:validated"], blockers: [] })).toBe("validated");
    expect(deriveIssueMark({ state: "OPEN", labels: ["ship-it:ticket"], blockers: [] })).toBe("open");
  });

  it("maps pr, markless external, and internal items to status chip metadata", () => {
    expect(statusChipMeta({ kind: "pr", state: "MERGED" })).toMatchObject({ label: "Merged", stale: false });
    expect(statusChipMeta({ kind: "pr", state: "CLOSED" })).toMatchObject({ label: "Closed", stale: false });
    expect(statusChipMeta({ kind: "pr", state: "OPEN", stale: true })).toMatchObject({ label: "Open", stale: true });
    expect(statusChipMeta({ kind: "external", state: "closed", external: true })).toMatchObject({ label: "Done" });
    expect(statusChipMeta({ kind: "external", state: "OPEN", external: true })).toMatchObject({ label: "Open" });
    expect(statusChipMeta({ kind: "ticket", state: "CLOSED", mark: "closed" })).toMatchObject({ label: "Done" });
    expect(statusChipMeta({ kind: "ticket", state: "OPEN", mark: "blocked" })).toMatchObject({ label: "Blocked" });
    expect(statusChipMeta({ kind: "spec", state: "OPEN", mark: "reviewed" })).toMatchObject({ label: "Reviewed" });
    expect(statusChipMeta({ kind: "ticket", state: "OPEN", mark: "validated" })).toMatchObject({ label: "Validated" });
    expect(statusChipMeta({ kind: "ticket", state: "OPEN", mark: "open" })).toMatchObject({ label: "Ready" });
    expect(statusChipMeta({ kind: "bug", state: "OPEN", mark: "open" })).toMatchObject({ label: "Ready" });
    expect(statusChipMeta({ kind: "map", state: "OPEN", mark: "open" })).toMatchObject({ label: "Open" });
    expect(statusChipMeta({ kind: "decision", state: "OPEN", mark: "open" })).toMatchObject({ label: "Open" });
    expect(statusChipMeta({ kind: "spec", state: "OPEN", mark: "open" })).toMatchObject({ label: "Open" });
  });

  it("formats up next text with stripped titles and preserves raw titles", () => {
    expect(upNextText(null, [{ number: 12, title: "[alpha] Ticket: Build" }])).toBeNull();
    expect(upNextText(99, [{ number: 12, title: "[alpha] Ticket: Build" }])).toEqual({
      text: "Up next: #99",
      fullTitle: "Up next: #99",
    });
    expect(upNextText(12, [{ number: 12, title: "[alpha] ticket: Build header" }])).toEqual({
      text: "Up next: #12 Build header",
      fullTitle: "[alpha] ticket: Build header",
    });
  });

  it("strips leading [slug] Kind: prefixes case-insensitively and keeps unmatched or empty results", () => {
    expect(format.stripTitlePrefix("[flow-view] Ticket: Build stepper")).toBe("Build stepper");
    expect(format.stripTitlePrefix("[flow-view] bug: Fix crash")).toBe("Fix crash");
    expect(format.stripTitlePrefix("  [flow-view] DECISION:   Choose layout  ")).toBe("Choose layout");
    expect(format.stripTitlePrefix("[flow-view] Spec:   ")).toBe("[flow-view] Spec:");
    expect(format.stripTitlePrefix("[cold] Spec")).toBe("[cold] Spec");
    expect(format.stripTitlePrefix("[flow-view] Note: keep")).toBe("[flow-view] Note: keep");
    expect(format.stripTitlePrefix("  Plain title  ")).toBe("Plain title");
  });
});

describe("FlowView", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("renders the header, single stage stepper, metadata row, and grouped issue list", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            badges: [{ text: "PR body stale" }],
            branch: "feat/alpha",
            pullRequest: {
              number: 42,
              state: "OPEN",
              url: "https://github.com/acme/widgets/pull/42",
              stale: true,
            },
            totals: {
              closed: 1,
              open: 2,
              openValidated: 1,
              currentStage: "Implement",
              frontierTicket: 12,
              openBlockers: [{ number: 7, title: "Gate", url: "https://github.com/acme/widgets/issues/7", state: "OPEN" }],
            },
            issues: [
              { number: 1, title: "[alpha] Map: Overview", url: "https://github.com/acme/widgets/issues/1", state: "CLOSED", kind: "map", labels: ["ship-it:map"], blockers: [], frontier: false },
              { number: 2, title: "[alpha] Decision: Layout", url: "https://github.com/acme/widgets/issues/2", state: "CLOSED", kind: "decision", labels: ["ship-it:decision"], blockers: [], frontier: false },
              { number: 3, title: "[alpha] Spec: Flow view", url: "https://github.com/acme/widgets/issues/3", state: "OPEN", kind: "spec", labels: ["ship-it:spec", "ship-it:validated"], blockers: [], frontier: false },
              { number: 11, title: "Plan", url: "https://github.com/acme/widgets/issues/11", state: "CLOSED", kind: "ticket", labels: ["ship-it:ticket", "ship-it:validated"], blockers: [], frontier: false },
              { number: 12, title: "[alpha] Ticket: Build header", url: "https://github.com/acme/widgets/issues/12", state: "OPEN", kind: "ticket", labels: ["ship-it:ticket", "priority:high"], blockers: [{ number: 7, title: "Gate", url: "", state: "OPEN" }], frontier: true },
              { number: 13, title: "[alpha] Bug: Crash on load", url: "https://github.com/acme/widgets/issues/13", state: "OPEN", kind: "bug", labels: ["ship-it:bug", "ship-it:ticket"], blockers: [], frontier: false },
            ],
          }),
        ),
      ),
    );

    renderView(newClient());

    expect(await screen.findByRole("heading", { level: 1, name: "alpha" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "acme/widgets" })).toHaveAttribute("href", "/repos/acme/widgets");
    expect(screen.queryByText("Current stage")).not.toBeInTheDocument();
    expect(screen.getAllByText("Implement")).toHaveLength(1);

    const stepper = screen.getByRole("list", { name: "Flow stage" });
    expect(stepper).toHaveClass("flex-wrap");
    const steps = within(stepper).getAllByRole("listitem");
    expect(steps.map((el) => el.textContent?.trim())).toEqual([...STEPPER_STAGES]);
    expect(steps[0]).toHaveAttribute("data-status", "done");
    expect(steps[1]).toHaveAttribute("data-status", "done");
    expect(steps[2]).toHaveAttribute("data-status", "done");
    expect(steps[3]).toHaveAttribute("data-status", "active");
    expect(steps[3]).toHaveAttribute("aria-current", "step");
    expect(steps[4]).toHaveAttribute("data-status", "upcoming");
    expect(screen.getByText(stageDescription("Implement"))).toBeInTheDocument();

    expect(screen.getByText("PR body stale")).toBeInTheDocument();
    const badgeTrigger = screen.getByText("PR body stale").closest("[tabindex='0']") as HTMLElement;
    act(() => badgeTrigger.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(FLOW_BADGES["PR body stale"].tooltip);
    act(() => badgeTrigger.blur());

    expect(screen.getByText("feat/alpha")).toBeInTheDocument();
    const prLink = screen.getByRole("link", { name: /PR #42/ });
    expect(prLink).toHaveAttribute("href", "https://github.com/acme/widgets/pull/42");
    expect(screen.getByText("stale")).toBeInTheDocument();

    expect(screen.getByRole("progressbar", { name: "Ticket progress" })).toHaveAttribute("aria-valuenow", "1");
    expect(screen.getByRole("progressbar", { name: "Ticket progress" })).toHaveAttribute("aria-valuemax", "3");
    expect(screen.getByText("1/3 tickets done")).toBeInTheDocument();

    const upNext = screen.getByText("Up next: #12 Build header");
    const upNextTrigger = upNext.closest("[tabindex='0']") as HTMLElement;
    act(() => upNextTrigger.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent("[alpha] Ticket: Build header");
    act(() => upNextTrigger.blur());

    expect(screen.getByText(/1 open blocker/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "#7" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/7");

    const section = issueList();
    expect(within(section).getByRole("heading", { level: 2, name: "Issues" })).toBeInTheDocument();
    expect(within(section).getByRole("heading", { level: 3, name: "Planning" })).toBeInTheDocument();
    expect(within(section).getByRole("heading", { level: 3, name: "Spec" })).toBeInTheDocument();
    expect(within(section).getByRole("heading", { level: 3, name: "Tickets" })).toBeInTheDocument();
    expect(within(section).getByRole("heading", { level: 3, name: "Bugs" })).toBeInTheDocument();

    expect(within(section).getByRole("link", { name: "#12 [alpha] Ticket: Build header" })).toHaveAttribute(
      "href",
      "https://github.com/acme/widgets/issues/12",
    );
    expect(within(section).getByText("priority:high")).toHaveClass("bg-muted", "text-muted-foreground", "border-border");
    expect(within(section).getAllByText("ticket").length).toBeGreaterThan(0);
    expect(within(section).queryByText("ship-it:ticket")).not.toBeInTheDocument();
  });

  it("marks no step current when stage is null, Loading, or Unknown and shows only the matching description", async () => {
    const cases: { stage: string | null; expectedText: string }[] = [
      { stage: null, expectedText: "No current stage is set." },
      { stage: "Loading", expectedText: stageDescription("Loading") },
      { stage: "Unknown", expectedText: stageDescription("Unknown") },
    ];

    for (const { stage, expectedText } of cases) {
      vi.stubGlobal(
        "fetch",
        vi.fn(async () =>
          jsonResponse(
            flowFixture({
              stage,
              totals: {
                closed: 0,
                open: 0,
                openValidated: 0,
                currentStage: stage,
                frontierTicket: null,
                openBlockers: [],
              },
            }),
          ),
        ),
      );

      const { unmount } = renderView(newClient());
      await screen.findByRole("heading", { name: "Issues" });

      const stepper = screen.getByRole("list", { name: "Flow stage" });
      expect(stepper.querySelector("[aria-current='step']")).toBeNull();
      for (const step of within(stepper).getAllByRole("listitem")) {
        expect(step).toHaveAttribute("data-status", "upcoming");
      }
      expect(screen.getByText(expectedText)).toBeInTheDocument();
      expect(screen.queryByText(/^Up next:/)).not.toBeInTheDocument();
      unmount();
    }
  });

  it("omits empty issue groups and supports the Open only toggle", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            issues: [
              { number: 11, title: "Plan", url: "https://github.com/acme/widgets/issues/11", state: "CLOSED", kind: "ticket", labels: ["ship-it:ticket"], blockers: [], frontier: false },
            ],
          }),
        ),
      ),
    );

    renderView(newClient());
    const section = (await screen.findByRole("heading", { name: "Issues" })).closest("section") as HTMLElement;

    expect(within(section).getByRole("heading", { level: 3, name: "Tickets" })).toBeInTheDocument();
    expect(within(section).queryByRole("heading", { level: 3, name: "Planning" })).not.toBeInTheDocument();
    expect(within(section).queryByRole("heading", { level: 3, name: "Spec" })).not.toBeInTheDocument();
    expect(within(section).queryByRole("heading", { level: 3, name: "Bugs" })).not.toBeInTheDocument();

    fireEvent.click(within(section).getByRole("checkbox", { name: "Open only" }));
    expect(within(section).getByText("No open issues in this flow.")).toBeInTheDocument();
    expect(within(section).queryByText("#11 Plan")).not.toBeInTheDocument();
  });

  it("omits branch and PR link when empty", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            branch: "",
            pullRequest: { number: 77, state: "MERGED", url: "", stale: false },
          }),
        ),
      ),
    );

    renderView(newClient());
    await screen.findByRole("heading", { name: "Issues" });

    expect(screen.queryByText("Branch")).not.toBeInTheDocument();
    expect(screen.getByText("PR #77")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /PR #77/ })).not.toBeInTheDocument();
    expect(screen.getByText("Merged")).toBeInTheDocument();
    expect(screen.queryByText("stale")).not.toBeInTheDocument();
  });

  it("shows the flow read error as a warning banner", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture({ readError: "gh: unavailable" }))));

    renderView(newClient());

    expect(await screen.findByText("gh: unavailable")).toHaveAttribute("data-variant", "warning");
  });

  it("shows the rate-limit, drift, and warnings notices from the flow document", async () => {
    const nextPollAt = "2026-12-18T10:00:30Z";
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            banner: "API quota",
            bannerKind: "rate-limit",
            nextPollAt,
            drift: { status: "unavailable", pinnedVersion: "v1.0.0" },
            warnings: ["gh is slow"],
          }),
        ),
      ),
    );

    renderView(newClient());

    const message = `GitHub rate limit reached: API quota. Next poll ${new Date(nextPollAt).toLocaleTimeString()}.`;
    expect((await screen.findByText(message)).closest("[data-variant]")).toHaveAttribute("data-variant", "warning");
    expect(screen.getByText("drift check unavailable")).toHaveAttribute("data-variant", "muted");
    expect(screen.getByRole("button", { name: "1 warning" })).toBeInTheDocument();
  });

  it("shows a failed fetch as a warning banner", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse({ error: "down" }, 500)));

    renderView(newClient());

    // The query retries three times with backoff before the error surfaces.
    expect(await screen.findByRole("alert", {}, { timeout: 8000 })).toHaveAttribute("data-variant", "warning");
  }, 10_000);

  it("draws the flow diagram with each node's external flag", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture())));

    renderView(newClient());

    const gateTitle = await screen.findByText("Gate");
    const gateCard = gateTitle.closest(".diagram-node") as HTMLElement;
    expect(gateCard).toHaveClass("external");
    expect(within(gateCard).getByText("#7")).toBeInTheDocument();
    expect(within(gateCard).getByText("otherorg/shared")).toBeInTheDocument();
  });

  it("passes pullRequest stale state into the flow diagram PR node", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            pullRequest: { number: 55, state: "OPEN", url: "https://github.com/acme/widgets/pull/55", stale: true },
            graph: {
              nodes: [
                { number: 55, title: "Pull request #55", url: "https://github.com/acme/widgets/pull/55", state: "OPEN", kind: "pr", mark: "open", frontier: false, external: false },
              ],
              edges: [],
            },
          }),
        ),
      ),
    );

    renderView(newClient());

    const prTitle = await screen.findByText("Pull request #55");
    expect(within(prTitle.closest(".diagram-node") as HTMLElement).getByText("stale")).toBeInTheDocument();
  });

  it("lays out the diagram once when a refetch returns unchanged data", async () => {
    const layout = vi.spyOn(flowLayout, "layoutGraph");
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(flowFixture()))
      .mockResolvedValueOnce(jsonResponse(flowFixture()));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);
    await screen.findByText("Gate");
    await act(() => client.refetchQueries({ queryKey: ["flow", "acme", "widgets", "alpha"] }));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(layout).toHaveBeenCalledTimes(1);
  });

  it("shows the empty-flow message in place of the diagram when the graph has no issues", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture({ graph: { nodes: [], edges: [] }, issues: [] }))));

    renderView(newClient());

    expect(await screen.findByText("No issues in this flow.")).toBeInTheDocument();
    expect(document.querySelector(".react-flow")).not.toBeInTheDocument();
  });

  it("shows each blocker as its number and lowercase state", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture())));

    renderView(newClient());

    expect(await screen.findByText("#7 (open)")).toBeInTheDocument();
  });

  it("shows the not-found view that names the repository and the slug", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse({ error: "not found" }, 404)));

    renderView(newClient());

    expect(await screen.findByText("flow alpha in acme/widgets was not found.")).toBeInTheDocument();
  });

  it("shows a skeleton while the flow document is pending", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture({ state: "pending" }))));

    renderView(newClient());

    expect(await screen.findByRole("status", { name: "Loading flow" })).toBeInTheDocument();
    expect(screen.queryByText("#12 Build")).not.toBeInTheDocument();
  });

  it("refetches a pending flow every 5 seconds", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(flowFixture({ state: "pending" })));
    vi.stubGlobal("fetch", fetchMock);

    renderView(newClient());
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(5000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("stops polling a flow that is not found", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse({ error: "not found" }, 404));
    vi.stubGlobal("fetch", fetchMock);

    renderView(newClient());
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(20000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("refetches a ready flow every 60 seconds", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(flowFixture()));
    vi.stubGlobal("fetch", fetchMock);

    renderView(newClient());
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(59000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("shows cached data at once and refetches in the background", () => {
    const fetchMock = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();
    client.setQueryData(["flow", "acme", "widgets", "alpha"], flowFixture());

    renderView(client);

    expect(within(issueList()).getByText("#12 Build")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith("/api/repos/acme/widgets/flows/alpha");
  });

  it("does not re-render the issue list when a refetch returns unchanged data", async () => {
    const blockerText = vi.spyOn(format, "blockerText");
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(flowFixture()))
      .mockResolvedValueOnce(jsonResponse(flowFixture()));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderView(client);
    await screen.findByRole("heading", { name: "Issues" });
    const rendersBefore = blockerText.mock.calls.length;
    expect(rendersBefore).toBeGreaterThan(0);
    await act(() => client.refetchQueries({ queryKey: ["flow", "acme", "widgets", "alpha"] }));
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(blockerText.mock.calls.length).toBe(rendersBefore);
    blockerText.mockRestore();
  });

  it("renders cold-start progress, refreshing marker, and discovered placeholder links", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            pollCompletedAt: null,
            progress: { phase: "reading", done: 1, total: 3 },
            stage: null,
            refreshing: true,
            totals: {
              closed: 0,
              open: 0,
              openValidated: 0,
              currentStage: null,
              frontierTicket: null,
              openBlockers: [],
            },
            graph: {
              nodes: [{ number: 42, title: "[cold] Spec", url: "https://github.com/acme/widgets/issues/42", state: "OPEN", kind: "spec", frontier: false, external: false }],
              edges: [],
            },
            issues: [{ number: 42, title: "[cold] Spec", url: "https://github.com/acme/widgets/issues/42", state: "OPEN", kind: "spec", labels: ["ship-it:spec"], blockers: [], frontier: false }],
          }),
        ),
      ),
    );

    renderView(newClient());

    expect(await screen.findByText("refreshing")).toBeInTheDocument();
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "1");
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuemax", "3");
    expect(within(issueList()).getByText("#42 [cold] Spec")).toBeInTheDocument();
  });

  it("hides cold-start progress after pollCompletedAt is set", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            pollCompletedAt: "2026-12-18T10:00:00Z",
            progress: { phase: "reading", done: 1, total: 3 },
            refreshing: false,
          }),
        ),
      ),
    );

    renderView(newClient());

    await screen.findByRole("heading", { name: "Issues" });
    expect(screen.queryByRole("progressbar", { name: "Cold-start progress" })).not.toBeInTheDocument();
    expect(screen.queryByText("refreshing")).not.toBeInTheDocument();
  });
});
