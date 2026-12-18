import { describe, it, expect, vi, afterEach } from "vitest";
import { act, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TopBar } from "./TopBar";
import { overviewFixture } from "../test/fixtures";

function renderBar(client: QueryClient) {
  return render(
    <QueryClientProvider client={client}>
      <TopBar />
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
