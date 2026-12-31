import { describe, it, expect, vi, afterEach } from "vitest";
import { act, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { FlowView } from "./FlowView";
import * as format from "./format";
import * as flowLayout from "./flowLayout";
import { stageDescription, TERM_TOOLTIPS } from "../copy";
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

describe("FlowView", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("renders the counters and the issue list", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture())));

    renderView(newClient());

    expect(await screen.findByRole("heading", { name: "Issues" })).toBeInTheDocument();
    expect(within(issueList()).getByText("#12 Build")).toBeInTheDocument();
    expect(screen.getByText("Up next")).toBeInTheDocument();
    expect(screen.queryByText("Frontier ticket")).not.toBeInTheDocument();
    expect(screen.getByText("#12")).toBeInTheDocument();
  });

  it("shows plain-language tooltips on keyboard focus for all flow-view counters", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse(flowFixture())));

    renderView(newClient());

    await screen.findByRole("heading", { name: "Issues" });
    const expectedCounters: { label: string; tooltip: string | RegExp }[] = [
      { label: "Open", tooltip: /open tickets/i },
      { label: "Closed", tooltip: /closed tickets/i },
      { label: "Open validated", tooltip: /validated/i },
      { label: "Current stage", tooltip: stageDescription("Implement") },
      { label: "Up next", tooltip: TERM_TOOLTIPS.upNext },
      { label: "Open blockers", tooltip: /open issues blocking/i },
    ];

    for (const { label, tooltip } of expectedCounters) {
      const trigger = screen.getByText(label).closest("[tabindex='0']") as HTMLElement | null;
      expect(trigger).not.toBeNull();
      expect(trigger).toHaveClass("focus-visible:ring-2");

      act(() => trigger!.focus());
      expect(await screen.findByRole("tooltip")).toHaveTextContent(tooltip);
      act(() => trigger!.blur());
    }
    expect(screen.queryByText("Frontier ticket")).not.toBeInTheDocument();
  });

  it("shows a fallback tooltip when current stage is null", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse(
          flowFixture({
            totals: {
              closed: 0,
              open: 0,
              openValidated: 0,
              currentStage: null,
              frontierTicket: null,
              openBlockers: [],
            },
          }),
        ),
      ),
    );

    renderView(newClient());

    await screen.findByRole("heading", { name: "Issues" });
    const trigger = screen.getByText("Current stage").closest("[tabindex='0']") as HTMLElement | null;
    expect(trigger).not.toBeNull();
    expect(trigger).toHaveClass("focus-visible:ring-2");

    act(() => trigger!.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(/no current stage/i);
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

    expect(await screen.findByText("#7 Gate")).toBeInTheDocument();
    expect(screen.getByText("#7 Gate").closest(".diagram-node")).toHaveClass("external");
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
    await screen.findByText("#7 Gate");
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
              nodes: [{ number: 42, title: "[cold] Spec", url: "https://github.com/acme/widgets/issues/42", state: "OPEN", frontier: false, external: false }],
              edges: [],
            },
            issues: [{ number: 42, title: "[cold] Spec", state: "OPEN", kind: "spec", blockers: [], frontier: false }],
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
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    expect(screen.queryByText("refreshing")).not.toBeInTheDocument();
  });
});
