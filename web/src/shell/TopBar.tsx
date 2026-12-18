import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";
import { overviewRefetchInterval, useOverview } from "../api/overview";
import type { Overview } from "../api/types";

export function TopBar() {
  const { data, dataUpdatedAt } = useOverview();
  const { owner, repo, slug } = useParams();
  const now = useNow(1000);

  return (
    <header className="flex items-center justify-between gap-4 border-b border-border px-4 py-2">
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
      <span className="text-sm text-muted-foreground">{pollStatus(data, dataUpdatedAt, now)}</span>
    </header>
  );
}

function pollStatus(data: Overview | undefined, updatedAt: number, now: number): string {
  if (!data) return "Connecting";
  const agoSeconds = Math.max(0, Math.floor((now - updatedAt) / 1000));
  const nextSeconds = Math.max(0, Math.ceil((updatedAt + overviewRefetchInterval(data) - now) / 1000));
  return `Updated ${agoSeconds}s ago · next in ${nextSeconds}s`;
}

function useNow(intervalMs: number): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), intervalMs);
    return () => clearInterval(id);
  }, [intervalMs]);
  return now;
}
