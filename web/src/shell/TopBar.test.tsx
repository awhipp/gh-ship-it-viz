import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { TopBar } from "./TopBar";
import { overviewFixture } from "../test/fixtures";

function renderBar(client: QueryClient, path = "/") {
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/repos/:owner/:repo" element={<TopBar />} />
          <Route path="/repos/:owner/:repo/flows/:slug" element={<TopBar />} />
          <Route path="*" element={<TopBar />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("TopBar", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("shows the product name, the breadcrumb, and the poll status", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client);

    expect(screen.getByText("gh-ship-it-viz")).toBeInTheDocument();
    expect(screen.getByText("Overview")).toBeInTheDocument();
    expect(screen.getByText("Updated 0s ago · next in 30s")).toBeInTheDocument();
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

  it("ticks the poll status every second", () => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client);
    act(() => {
      vi.advanceTimersByTime(3000);
    });

    expect(screen.getByText("Updated 3s ago · next in 27s")).toBeInTheDocument();
  });
});
