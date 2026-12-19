import { afterEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { SnapshotEventsProvider, useSnapshotEvents, useSnapshotEventsState } from "./events";
import { useFlow } from "./flow";
import { useOverview } from "./overview";
import { useRepo } from "./repo";
import type { SnapshotEvent } from "./types";
import { flowFixture, overviewFixture, repoFixture } from "../test/fixtures";

type Listener = (event: Event) => void;

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  readonly url: string;
  closed = false;
  private listeners = new Map<string, Set<Listener>>();

  constructor(url: string) {
    this.url = url;
    FakeEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: Listener) {
    let set = this.listeners.get(type);
    if (!set) {
      set = new Set();
      this.listeners.set(type, set);
    }
    set.add(listener);
  }

  removeEventListener(type: string, listener: Listener) {
    this.listeners.get(type)?.delete(listener);
  }

  close() {
    this.closed = true;
  }

  emitOpen() {
    for (const listener of this.listeners.get("open") ?? []) {
      listener(new Event("open"));
    }
  }

  emitMessage(data: string) {
    for (const listener of this.listeners.get("message") ?? []) {
      listener(new MessageEvent("message", { data }));
    }
  }

  emitError() {
    for (const listener of this.listeners.get("error") ?? []) {
      listener(new Event("error"));
    }
  }
}

function eventPayload(version: number, overrides: Partial<SnapshotEvent> = {}): string {
  const payload: SnapshotEvent = {
    version,
    progress: { phase: "idle", done: 0, total: 0 },
    pollCompletedAt: null,
    nextPollAt: null,
    banner: "",
    bannerKind: "",
    paused: false,
    ...overrides,
  };
  return JSON.stringify(payload);
}

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function queryWrapper(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
}

function providerWrapper(client: QueryClient, activeQueryKey: readonly string[]) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <SnapshotEventsProvider activeQueryKey={activeQueryKey}>{children}</SnapshotEventsProvider>
    </QueryClientProvider>
  );
}

function jsonResponse(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
}

describe("useSnapshotEvents", () => {
  afterEach(() => {
    FakeEventSource.instances = [];
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("opens one EventSource, skips initial baseline matching cache, and invalidates only on version change", () => {
    vi.stubGlobal("EventSource", FakeEventSource);
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture({ version: 5 }));
    const invalidateSpy = vi.spyOn(client, "invalidateQueries");

    const { result, rerender } = renderHook(
      ({ key }: { key: readonly string[] }) => useSnapshotEvents(key),
      { initialProps: { key: ["overview"] as readonly string[] }, wrapper: queryWrapper(client) },
    );

    expect(FakeEventSource.instances).toHaveLength(1);
    const es = FakeEventSource.instances[0];
    expect(es.url).toBe("/api/events");

    act(() => es.emitOpen());
    expect(result.current.connected).toBe(true);

    // Malformed frames are ignored.
    act(() => {
      es.emitMessage("{not-json");
      es.emitMessage(JSON.stringify({ progress: { phase: "idle", done: 0, total: 0 } }));
    });
    expect(result.current.latestEvent).toBeNull();
    expect(invalidateSpy).not.toHaveBeenCalled();

    // Initial baseline matching cached version updates latestEvent without invalidating.
    act(() => es.emitMessage(eventPayload(5)));
    expect(result.current.latestEvent?.version).toBe(5);
    expect(invalidateSpy).not.toHaveBeenCalled();

    // Same version again does not invalidate.
    act(() => es.emitMessage(eventPayload(5, { paused: true })));
    expect(result.current.latestEvent?.paused).toBe(true);
    expect(invalidateSpy).not.toHaveBeenCalled();

    // Navigating to a repo route reuses the same connection.
    rerender({ key: ["repo", "acme", "widgets"] });
    expect(FakeEventSource.instances).toHaveLength(1);

    // Bumped version invalidates both the active repo query and overview.
    act(() => es.emitMessage(eventPayload(6)));
    expect(invalidateSpy).toHaveBeenCalledTimes(2);
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["repo", "acme", "widgets"] });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["overview"] });

    // Bumped version on flow route invalidates both flow and overview.
    invalidateSpy.mockClear();
    rerender({ key: ["flow", "acme", "widgets", "alpha"] });
    act(() => es.emitMessage(eventPayload(7)));
    expect(invalidateSpy).toHaveBeenCalledTimes(2);
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["flow", "acme", "widgets", "alpha"] });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["overview"] });
  });

  it("invalidates immediately when initial event differs from cached query version", () => {
    vi.stubGlobal("EventSource", FakeEventSource);
    const client = newClient();
    client.setQueryData(["overview"], overviewFixture({ version: 2 }));
    const invalidateSpy = vi.spyOn(client, "invalidateQueries");

    renderHook(() => useSnapshotEvents(["overview"]), { wrapper: queryWrapper(client) });
    const es = FakeEventSource.instances[0];

    act(() => es.emitMessage(eventPayload(3)));
    expect(invalidateSpy).toHaveBeenCalledTimes(1);
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["overview"] });
  });

  it("reconnects with capped exponential backoff and cancels timers on unmount", () => {
    vi.useFakeTimers();
    vi.stubGlobal("EventSource", FakeEventSource);
    const client = newClient();

    const { result, unmount } = renderHook(() => useSnapshotEvents(["overview"]), {
      wrapper: queryWrapper(client),
    });

    const expectedDelays = [1000, 2000, 4000, 8000, 15000, 30000, 30000];
    for (let i = 0; i < expectedDelays.length; i += 1) {
      const current = FakeEventSource.instances[i];
      act(() => current.emitError());
      expect(current.closed).toBe(true);
      expect(result.current.connected).toBe(false);

      act(() => {
        vi.advanceTimersByTime(expectedDelays[i] - 1);
      });
      expect(FakeEventSource.instances).toHaveLength(i + 1);

      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(FakeEventSource.instances).toHaveLength(i + 2);
    }

    const latest = FakeEventSource.instances[FakeEventSource.instances.length - 1];
    act(() => latest.emitOpen());
    expect(result.current.connected).toBe(true);

    // Unmount closes the open stream and does not schedule another connection.
    unmount();
    expect(latest.closed).toBe(true);
    act(() => {
      vi.advanceTimersByTime(60000);
    });
    expect(FakeEventSource.instances).toHaveLength(expectedDelays.length + 1);
  });

  it("disables polling while connected and falls back to interval polling on stream error", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("EventSource", FakeEventSource);
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/flows/")) return jsonResponse(flowFixture());
      if (url.startsWith("/api/repos/")) return jsonResponse(repoFixture());
      return jsonResponse(overviewFixture({ intervalSeconds: 30 }));
    });
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderHook(
      () => ({
        events: useSnapshotEventsState(),
        overview: useOverview(),
        repo: useRepo("acme", "widgets"),
        flow: useFlow("acme", "widgets", "alpha"),
      }),
      { wrapper: providerWrapper(client, ["overview"]) },
    );

    const es = FakeEventSource.instances[0];
    act(() => es.emitOpen());
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(fetchMock).toHaveBeenCalledTimes(3);

    // No interval polling while SSE is connected.
    await act(() => vi.advanceTimersByTimeAsync(120000));
    expect(fetchMock).toHaveBeenCalledTimes(3);

    // Dropping the stream restores interval polling.
    act(() => es.emitError());
    await act(() => vi.advanceTimersByTimeAsync(30000));
    expect(fetchMock).toHaveBeenCalledTimes(4); // overview polled at 30s
    await act(() => vi.advanceTimersByTimeAsync(30000));
    expect(fetchMock).toHaveBeenCalledTimes(7); // overview, repo, and flow polled at 60s
  });

  it("falls back to interval polling when EventSource is undefined", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("EventSource", undefined);
    const fetchMock = vi.fn(async () => jsonResponse(overviewFixture({ intervalSeconds: 30 })));
    vi.stubGlobal("fetch", fetchMock);
    const client = newClient();

    renderHook(
      () => ({
        events: useSnapshotEventsState(),
        overview: useOverview(),
      }),
      { wrapper: providerWrapper(client, ["overview"]) },
    );

    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await act(() => vi.advanceTimersByTimeAsync(30000));
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
});
