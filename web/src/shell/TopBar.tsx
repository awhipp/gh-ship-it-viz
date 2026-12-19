import { Link, useParams } from "react-router";
import { useSnapshotEventsState } from "../api/events";
import { useOverview } from "../api/overview";
import { clock } from "../views/format";
import { AboutPopover } from "./AboutPopover";
import { ThemeToggle } from "../theme/ThemeToggle";

export function TopBar() {
  const { data } = useOverview();
  const { latestEvent } = useSnapshotEventsState();
  const { owner, repo, slug } = useParams();
  const progress = latestEvent?.progress ?? data?.progress;
  const refreshing = progress !== undefined && progress.phase !== "idle";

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
        <span className="text-xs text-muted-foreground">
          {data?.pollCompletedAt ? `Last updated ${clock(data.pollCompletedAt)}` : "Connecting"}
        </span>
        <AboutPopover owners={data?.owners ?? []} />
        <ThemeToggle />
      </div>
    </header>
  );
}

