import { useQuery } from "@tanstack/react-query";
import { getJson } from "./client";
import { useSnapshotEventsState } from "./events";
import type { Overview } from "./types";

const pendingIntervalMs = 5000;

// Pending overviews retry quickly; ready ones follow the server's cadence.
export function overviewRefetchInterval(overview: Overview | undefined): number {
  if (!overview || overview.state === "pending") return pendingIntervalMs;
  return overview.intervalSeconds * 1000;
}

export function useOverview() {
  const { connected } = useSnapshotEventsState();
  return useQuery({
    queryKey: ["overview"],
    queryFn: () => getJson<Overview>("/api/overview"),
    refetchInterval: (query) => (connected ? false : overviewRefetchInterval(query.state.data)),
  });
}
