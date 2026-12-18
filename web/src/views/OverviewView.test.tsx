import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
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
    expect(fetchMock).toHaveBeenCalledWith("/api/overview", expect.anything());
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

    expect(await screen.findByRole("alert")).toHaveTextContent("/api/overview returned 500");
    expect(screen.getByText("acme/widgets")).toBeInTheDocument();
  });
});
