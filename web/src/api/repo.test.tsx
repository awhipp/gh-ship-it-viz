import { describe, it, expect, vi, afterEach } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { repoRefetchInterval, useRepo } from "./repo";
import { repoFixture } from "../test/fixtures";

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

describe("repoRefetchInterval", () => {
  it("polls a pending repo document every 5 seconds", () => {
    expect(repoRefetchInterval(repoFixture({ state: "pending" }))).toBe(5000);
  });

  it("polls a ready repo document every 60 seconds", () => {
    expect(repoRefetchInterval(repoFixture())).toBe(60000);
  });
});

describe("useRepo", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("fetches the repo document from the JSON API", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(repoFixture()));
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() => useRepo("acme", "widgets"), { wrapper: wrapper(newClient()) });

    await waitFor(() => expect(result.current.data?.repository).toBe("acme/widgets"));
    expect(fetchMock).toHaveBeenCalledWith("/api/repos/acme/widgets", expect.anything());
  });

  it("refetches a pending repo every 5 seconds", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(repoFixture({ state: "pending" })));
    vi.stubGlobal("fetch", fetchMock);

    renderHook(() => useRepo("acme", "widgets"), { wrapper: wrapper(newClient()) });
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await act(() => vi.advanceTimersByTimeAsync(4999));
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(fetchMock).toHaveBeenCalledTimes(2);
    vi.useRealTimers();
  });

  it("refetches a ready repo every 60 seconds", async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async () => jsonResponse(repoFixture()));
    vi.stubGlobal("fetch", fetchMock);

    renderHook(() => useRepo("acme", "widgets"), { wrapper: wrapper(newClient()) });
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await act(() => vi.advanceTimersByTimeAsync(59999));
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(fetchMock).toHaveBeenCalledTimes(2);
    vi.useRealTimers();
  });

  it("keeps the same object when a refetch returns unchanged data", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(repoFixture()));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    const { result } = renderHook(() => useRepo("acme", "widgets"), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.data).toBeDefined());
    const first = result.current.data;

    await act(() => client.refetchQueries({ queryKey: ["repo", "acme", "widgets"] }));

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(result.current.data).toBe(first);
  });
});
