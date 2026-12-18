import { Link, useParams } from "react-router";
import { useOverview } from "../api/overview";
import { clock } from "../views/format";
import { AboutPopover } from "./AboutPopover";
import { ThemeToggle } from "../theme/ThemeToggle";

export function TopBar() {
  const { data } = useOverview();
  const { owner, repo, slug } = useParams();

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

