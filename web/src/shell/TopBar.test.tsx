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
  });

  it("adds the repository crumb on a repo level", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client, "/repos/acme/widgets");

    expect(screen.getByRole("link", { name: "Overview" })).toHaveAttribute("href", "/");
    expect(screen.getByText("acme/widgets")).toBeInTheDocument();
  });

  it("navigates back to the overview client-side from the breadcrumb", () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
    const client = new QueryClient();
    client.setQueryData(["overview"], overviewFixture());

    renderBar(client, "/repos/acme/widgets");

    expect(fireEvent.click(screen.getByRole("link", { name: "Overview" }))).toBe(false);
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
