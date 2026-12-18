import { describe, it, expect, vi, afterEach } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { overviewRefetchInterval, useOverview } from "./overview";
import { overviewFixture } from "../test/fixtures";

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function wrapper(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
}

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

describe("overviewRefetchInterval", () => {
  it("polls a pending overview every 5 seconds", () => {
    expect(overviewRefetchInterval(overviewFixture({ state: "pending" }))).toBe(5000);
  });

  it("polls a ready overview every intervalSeconds", () => {
    expect(overviewRefetchInterval(overviewFixture({ intervalSeconds: 30 }))).toBe(30000);
  });
});

describe("useOverview", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("fetches the overview from the JSON API", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture()));
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() => useOverview(), { wrapper: wrapper(newClient()) });

    await waitFor(() => expect(result.current.data?.totals.repos).toBe(1));
    expect(fetchMock).toHaveBeenCalledWith("/api/overview", expect.anything());
  });

  it("keeps the same object when a refetch returns unchanged data", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture()));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    const { result } = renderHook(() => useOverview(), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.data).toBeDefined());
    const first = result.current.data;

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(result.current.data).toBe(first);
  });

  it("keeps the last data and reports the error when a refetch fails", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(overviewFixture()))
      .mockResolvedValueOnce(jsonResponse({ error: "down" }, 500));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    const { result } = renderHook(() => useOverview(), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.data).toBeDefined());
    const first = result.current.data;
    expect(result.current.error).toBeNull();

    await act(() => client.refetchQueries({ queryKey: ["overview"] }));

    await waitFor(() => expect(result.current.error?.message).toBe("/api/overview returned 500"));
    expect(result.current.data).toBe(first);
  });
});

describe("useOverview polling", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("refetches a pending overview every 5 seconds", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture({ state: "pending" })));
    vi.stubGlobal("fetch", fetchMock);

    renderHook(() => useOverview(), { wrapper: wrapper(newClient()) });
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(5000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("refetches a ready overview every intervalSeconds", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture({ intervalSeconds: 30 })));
    vi.stubGlobal("fetch", fetchMock);

    renderHook(() => useOverview(), { wrapper: wrapper(newClient()) });
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(29000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("stops polling when the overview unmounts", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture({ intervalSeconds: 30 })));
    vi.stubGlobal("fetch", fetchMock);

    const { unmount } = renderHook(() => useOverview(), { wrapper: wrapper(newClient()) });
    await vi.advanceTimersByTimeAsync(0);
    unmount();
    await vi.advanceTimersByTimeAsync(120000);

    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("pauses polling while the tab is hidden", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture({ intervalSeconds: 30 })));
    vi.stubGlobal("fetch", fetchMock);
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchIntervalInBackground: false } } });

    renderHook(() => useOverview(), { wrapper: wrapper(client) });
    await vi.advanceTimersByTimeAsync(0);
    await vi.advanceTimersByTimeAsync(120000);

    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
