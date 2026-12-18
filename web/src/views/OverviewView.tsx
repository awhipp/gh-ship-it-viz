import { memo } from "react";
import { Link } from "react-router";
import { useOverview } from "../api/overview";
import type { Counts, Overview, RepoSummary, Totals } from "../api/types";
import { Banner } from "../components/Banner";
import { WarningsControl } from "../components/WarningsControl";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import { useNow } from "../shell/useNow";
import { OverviewSkeleton } from "./OverviewSkeleton";
import { clock, stageNames, stageText } from "./format";

export function OverviewView() {
  const { data, error } = useOverview();
  const notice = error ? (
    <p role="alert" className="mb-4 rounded-md border border-border p-3 text-sm">
      Cannot reach the local server: {error.message}
    </p>
  ) : null;
  const notices = (
    <>
      {notice}
      {data && <OverviewNotices overview={data} />}
    </>
  );

  if (!data || data.state === "pending") {
    return (
      <>
        {notices}
        <OverviewSkeleton />
      </>
    );
  }

  return (
    <>
      {notices}
      <TotalsSection totals={data.totals} />
      <section className="mt-6 space-y-3">
        {data.repositories.length === 0 ? (
          <p className="text-muted-foreground">No ship-it flows found.</p>
        ) : (
          data.repositories.map((repo) => <RepoRow key={repo.repository} repo={repo} />)
        )}
      </section>
    </>
  );
}

function OverviewNotices({ overview }: { overview: Overview }) {
  const { banner, bannerKind, nextPollAt, drift, warnings } = overview;
  return (
    <div className="mb-4 space-y-2">
      {bannerKind === "rate-limit" && (
        <Banner variant="warning" className="flex flex-wrap items-center gap-2">
          <span>{`GitHub rate limit reached: ${banner}. Next poll ${clock(nextPollAt)}.`}</span>
          <NextPollCountdown nextPollAt={nextPollAt} />
        </Banner>
      )}
      {bannerKind !== "rate-limit" && banner && <Banner variant="warning">{banner}</Banner>}
      {drift.status === "changed" && (
        <Banner variant="info">
          {`ship-it routing drift: pinned ${drift.pinnedVersion}, latest ${drift.latestVersion}.`}
        </Banner>
      )}
      {drift.status === "unavailable" && <Banner variant="muted">drift check unavailable</Banner>}
      {warnings.length > 0 && (
        <Banner variant="warning">
          <WarningsControl warnings={warnings} />
        </Banner>
      )}
    </div>
  );
}

function NextPollCountdown({ nextPollAt }: { nextPollAt: string | null }) {
  const now = useNow(1000);
  if (!nextPollAt) return null;
  const seconds = Math.max(0, Math.ceil((Date.parse(nextPollAt) - now) / 1000));
  return (
    <Tooltip>
      <TooltipTrigger className="underline">{`Next poll in ${seconds}s`}</TooltipTrigger>
      <TooltipContent>{clock(nextPollAt)}</TooltipContent>
    </Tooltip>
  );
}

function TotalsSection({ totals }: { totals: Totals }) {
  const stages = stageNames(totals.flowsByStage);
  return (
    <section>
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-5">
        <Counter label="repos" value={totals.repos} />
        <Counter label="active flows" value={totals.activeFlows} />
        <Counter label="open tickets" value={totals.openTickets} />
        <Counter label="blocked tickets" value={totals.blockedTickets} />
        <Counter label="awaiting human gate" value={totals.awaitingHumanGate} />
      </dl>
      <p className="mt-3 flex flex-wrap items-center gap-2 text-sm">
        <span>Flows by stage:</span>
        {stages.length === 0 ? (
          <span>none</span>
        ) : (
          stages.map((stage) => (
            <Badge key={stage}>{`${stage} ${totals.flowsByStage[stage]}`}</Badge>
          ))
        )}
      </p>
    </section>
  );
}

function Counter({ label, value }: { label: string; value: number }) {
  return (
    <Card className="p-3">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className="text-2xl font-semibold">{value}</dd>
    </Card>
  );
}

const RepoRow = memo(function RepoRow({ repo }: { repo: RepoSummary }) {
  return (
    <Card className="p-4">
      <Link to={`/repos/${repo.repository}`} className="font-medium underline">
        {repo.repository}
      </Link>
      <p className="text-sm text-muted-foreground">{countLine(repo)}</p>
    </Card>
  );
});

function countLine(c: Counts): string {
  return (
    `Active flows: ${c.activeFlows} (${stageText(c.flowsByStage)}). ` +
    `Open tickets: ${c.openTickets}. Blocked tickets: ${c.blockedTickets}. ` +
    `Awaiting human gate: ${c.awaitingHumanGate}.`
  );
}
