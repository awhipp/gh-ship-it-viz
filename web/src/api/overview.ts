import { useQuery } from "@tanstack/react-query";
import { getJson } from "./client";
import type { Overview } from "./types";

const pendingIntervalMs = 5000;
const fallbackIntervalMs = 60000;

// Pending overviews retry quickly; ready ones follow the server's cadence.
export function overviewRefetchInterval(overview: Overview | undefined): number {
  if (!overview || overview.state === "pending") return pendingIntervalMs;
  return overview.intervalSeconds > 0 ? overview.intervalSeconds * 1000 : fallbackIntervalMs;
}

export function useOverview() {
  return useQuery({
    queryKey: ["overview"],
    queryFn: () => getJson<Overview>("/api/overview"),
    refetchInterval: (query) => overviewRefetchInterval(query.state.data),
  });
}
