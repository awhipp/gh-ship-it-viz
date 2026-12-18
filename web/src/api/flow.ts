import { useQuery } from "@tanstack/react-query";
import { getJson, isNotFound } from "./client";
import type { FlowDocument } from "./types";

const pendingIntervalMs = 5000;
const readyIntervalMs = 60000;

export function flowRefetchInterval(doc: FlowDocument | undefined): number {
  if (!doc || doc.state === "pending") return pendingIntervalMs;
  return readyIntervalMs;
}

export function useFlow(owner: string, repo: string, slug: string) {
  return useQuery({
    queryKey: ["flow", owner, repo, slug],
    queryFn: () => getJson<FlowDocument>(`/api/repos/${owner}/${repo}/flows/${slug}`),
    refetchInterval: (query) =>
      isNotFound(query.state.error) ? false : flowRefetchInterval(query.state.data),
    // A missing flow is final, so retrying would only delay the not-found page.
    retry: (failureCount, error) => !isNotFound(error) && failureCount < 3,
  });
}
