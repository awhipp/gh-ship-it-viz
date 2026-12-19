import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { Link, useParams } from "react-router";
import { postRefresh, type RefreshTarget } from "../api/client";
import { useSnapshotEventsState } from "../api/events";
import { useOverview } from "../api/overview";
import type { FlowDocument, RepoDocument } from "../api/types";
import { ThemeToggle } from "../theme/ThemeToggle";
import { relativeAge } from "../views/format";
import { AboutPopover } from "./AboutPopover";

type StatusKind = "rate-limited" | "refreshing" | "paused" | "up-to-date";

function futureTimeMs(iso: string | null | undefined, nowMs: number): number | null {
  if (!iso) return null;
  const ms = Date.parse(iso);
  if (Number.isNaN(ms) || ms <= nowMs) return null;
  return ms;
}

export function TopBar() {
  const { data } = useOverview();
  const { latestEvent } = useSnapshotEventsState();
  const { owner, repo, slug } = useParams();
  const queryClient = useQueryClient();

  const [nowMs, setNowMs] = useState(() => Date.now());
  const [localRetryAt, setLocalRetryAt] = useState<string | null>(null);
  const [pendingRefresh, setPendingRefresh] = useState(false);

  useEffect(() => {
    const id = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  const routeScope = owner && repo && slug ? "flow" : owner && repo ? "repo" : "overview";

  const subscribeQuery = useCallback(
    (onStoreChange: () => void) => {
      if (routeScope === "overview") return () => {};
      return queryClient.getQueryCache().subscribe(onStoreChange);
    },
    [queryClient, routeScope],
  );

  const getViewRefreshing = useCallback(() => {
    if (routeScope === "repo" && owner && repo) {
      const doc = queryClient.getQueryData<RepoDocument>(["repo", owner, repo]);
      return doc?.groups.some((g) => g.flows.some((f) => f.refreshing)) ?? false;
    }
    if (routeScope === "flow" && owner && repo && slug) {
      const doc = queryClient.getQueryData<FlowDocument>(["flow", owner, repo, slug]);
      return doc?.refreshing ?? false;
    }
    return false;
  }, [queryClient, routeScope, owner, repo, slug]);

  const viewRefreshing = useSyncExternalStore(subscribeQuery, getViewRefreshing, () => false);

  const progress = latestEvent?.progress ?? data?.progress;
  const paused = latestEvent?.paused ?? data?.paused ?? false;
  const pollCompletedAt = latestEvent?.pollCompletedAt ?? data?.pollCompletedAt ?? null;
  const bannerKind = latestEvent ? latestEvent.bannerKind : (data?.bannerKind ?? "");
  const nextPollAt = latestEvent ? latestEvent.nextPollAt : (data?.nextPollAt ?? null);

  const bannerRetryMs = bannerKind === "rate-limit" ? futureTimeMs(nextPollAt, nowMs) : null;
  const localRetryMs = futureTimeMs(localRetryAt, nowMs);
  const retryAtMs =
    bannerRetryMs !== null && localRetryMs !== null
      ? Math.max(bannerRetryMs, localRetryMs)
      : (bannerRetryMs ?? localRetryMs);
  const rateLimited = retryAtMs !== null;
  const countdownSeconds = rateLimited ? Math.max(1, Math.ceil((retryAtMs - nowMs) / 1000)) : 0;

  const progressRefreshing = progress !== undefined && progress.phase !== "idle";
  const refreshing = progressRefreshing || viewRefreshing || pendingRefresh;

  const status: StatusKind = rateLimited
    ? "rate-limited"
    : refreshing
      ? "refreshing"
      : paused
        ? "paused"
        : "up-to-date";

  const statusDotClass =
    status === "rate-limited"
      ? "bg-amber-500"
      : status === "refreshing"
        ? "animate-pulse bg-primary"
        : status === "paused"
          ? "bg-muted-foreground"
          : "bg-emerald-500";

  const statusLabel =
    status === "rate-limited"
      ? `rate-limited (${countdownSeconds}s)`
      : status === "refreshing"
        ? "refreshing"
        : status === "paused"
          ? "paused"
          : "up to date";

  const refreshTarget: RefreshTarget =
    routeScope === "flow" && owner && repo && slug
      ? { scope: "flow", repo: `${owner}/${repo}`, slug }
      : routeScope === "repo" && owner && repo
        ? { scope: "repo", repo: `${owner}/${repo}` }
        : { scope: "overview" };

  const handleRefresh = async () => {
    if (rateLimited || pendingRefresh) return;
    setPendingRefresh(true);
    try {
      const outcome = await postRefresh(refreshTarget);
      if (outcome.status === "rate-limited") {
        setNowMs(Date.now());
        setLocalRetryAt(outcome.retryAt);
      }
    } catch {
      // Leave status reflecting current snapshot state on transient failure.
    } finally {
      setPendingRefresh(false);
    }
  };

  return (
    <header className="relative flex items-center justify-between gap-4 border-b border-border px-4 py-2">
      {refreshing && (
        <div
          role="progressbar"
          aria-label="Refreshing data"
          className="absolute inset-x-0 top-0 h-0.5 overflow-hidden bg-muted"
        >
          <div className="h-full w-full animate-pulse bg-primary" />
        </div>
      )}
      <div className="flex items-center gap-3">
        <span className="font-semibold">gh-ship-it-viz</span>
        <nav aria-label="Breadcrumb" className="flex items-center gap-2 text-sm text-muted-foreground">
          <Link to="/" className="underline">
            Overview
          </Link>
          {owner && repo && (
            <>
              <span aria-hidden="true">›</span>
              <Link to={`/repos/${owner}/${repo}`} className="underline">
                {`${owner}/${repo}`}
              </Link>
            </>
          )}
          {slug && (
            <>
              <span aria-hidden="true">›</span>
              <span>{slug}</span>
            </>
          )}
        </nav>
      </div>
      <div className="flex items-center gap-4">
        <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
          <span aria-hidden="true" className={`inline-block h-2 w-2 rounded-full ${statusDotClass}`} />
          <span>{statusLabel}</span>
        </span>
        <span className="text-xs text-muted-foreground">
          {pollCompletedAt ? `updated ${relativeAge(pollCompletedAt, nowMs)}` : "Connecting"}
        </span>
        <button
          type="button"
          disabled={rateLimited || pendingRefresh}
          onClick={() => void handleRefresh()}
          className="rounded border border-border px-2 py-1 text-xs font-medium hover:bg-muted disabled:cursor-not-allowed disabled:opacity-50"
        >
          {rateLimited ? `Refresh (${countdownSeconds}s)` : "Refresh"}
        </button>
        <AboutPopover owners={data?.owners ?? []} />
        <ThemeToggle />
      </div>
    </header>
  );
}
