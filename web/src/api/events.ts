import { useQueryClient } from "@tanstack/react-query";
import { createContext, createElement, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { Envelope, SnapshotEvent } from "./types";

const reconnectDelaysMs = [1000, 2000, 4000, 8000, 15000, 30000];

export interface SnapshotEventsState {
  connected: boolean;
  latestEvent: SnapshotEvent | null;
}

const defaultState: SnapshotEventsState = {
  connected: false,
  latestEvent: null,
};

export const SnapshotEventsContext = createContext<SnapshotEventsState>(defaultState);

export function useSnapshotEventsState(): SnapshotEventsState {
  return useContext(SnapshotEventsContext);
}

function parseSnapshotEvent(raw: string): SnapshotEvent | null {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (
      typeof parsed !== "object" ||
      parsed === null ||
      typeof (parsed as SnapshotEvent).version !== "number"
    ) {
      return null;
    }
    return parsed as SnapshotEvent;
  } catch {
    return null;
  }
}

export function useSnapshotEvents(activeQueryKey: readonly string[]): SnapshotEventsState {
  const queryClient = useQueryClient();
  const [connected, setConnected] = useState(false);
  const [latestEvent, setLatestEvent] = useState<SnapshotEvent | null>(null);
  const activeQueryKeyRef = useRef<readonly string[]>(activeQueryKey);
  const lastVersionRef = useRef<number | null>(null);

  activeQueryKeyRef.current = activeQueryKey;

  useEffect(() => {
    if (typeof EventSource === "undefined") {
      return;
    }

    let disposed = false;
    let attempt = 0;
    let source: EventSource | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

    const connect = () => {
      if (disposed) return;

      const es = new EventSource("/api/events");
      source = es;

      es.addEventListener("open", () => {
        if (disposed || source !== es) return;
        attempt = 0;
        setConnected(true);
      });

      es.addEventListener("message", (message) => {
        if (disposed || source !== es) return;
        const event = parseSnapshotEvent(String((message as MessageEvent).data));
        if (!event) return;

        const lastVersion = lastVersionRef.current;
        lastVersionRef.current = event.version;
        setLatestEvent(event);

        const key = activeQueryKeyRef.current;
        const shouldInvalidate =
          lastVersion === null
            ? (() => {
                const cached = queryClient.getQueryData<Partial<Envelope>>(key);
                return (
                  cached !== undefined &&
                  cached.version !== undefined &&
                  cached.version !== event.version
                );
              })()
            : lastVersion !== event.version;

        if (shouldInvalidate) {
          void queryClient.invalidateQueries({ queryKey: key });
          if (key[0] !== "overview") {
            void queryClient.invalidateQueries({ queryKey: ["overview"] });
          }
        }
      });

      es.addEventListener("error", () => {
        if (disposed || source !== es) return;
        setConnected(false);
        es.close();
        source = null;
        const delay = reconnectDelaysMs[Math.min(attempt, reconnectDelaysMs.length - 1)];
        attempt += 1;
        reconnectTimer = setTimeout(connect, delay);
      });
    };

    connect();

    return () => {
      disposed = true;
      if (reconnectTimer !== null) {
        clearTimeout(reconnectTimer);
      }
      if (source !== null) {
        source.close();
        source = null;
      }
    };
  }, [queryClient]);

  return useMemo(() => ({ connected, latestEvent }), [connected, latestEvent]);
}

export function SnapshotEventsProvider({
  activeQueryKey,
  children,
}: {
  activeQueryKey: readonly string[];
  children: ReactNode;
}) {
  const value = useSnapshotEvents(activeQueryKey);
  return createElement(SnapshotEventsContext.Provider, { value }, children);
}
