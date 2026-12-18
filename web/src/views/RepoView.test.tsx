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
    expect(fetchMock).toHaveBeenCalledWith("/api/repos/acme/widgets", expect.anything());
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
});
