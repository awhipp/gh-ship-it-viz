import { useQuery } from "@tanstack/react-query";
import { getJson, isNotFound } from "./client";
import { useSnapshotEventsState } from "./events";
import type { RepoDocument } from "./types";

const pendingIntervalMs = 5000;
const readyIntervalMs = 60000;

export function repoRefetchInterval(doc: RepoDocument | undefined): number {
  if (!doc || doc.state === "pending") return pendingIntervalMs;
  return readyIntervalMs;
}

export function useRepo(owner: string, repo: string) {
  const { connected } = useSnapshotEventsState();
  return useQuery({
    queryKey: ["repo", owner, repo],
    queryFn: () => getJson<RepoDocument>(`/api/repos/${owner}/${repo}`),
    refetchInterval: (query) =>
      connected || isNotFound(query.state.error) ? false : repoRefetchInterval(query.state.data),
    // A missing repository is final, so retrying would only delay the not-found page.
    retry: (failureCount, error) => !isNotFound(error) && failureCount < 3,
  });
}
