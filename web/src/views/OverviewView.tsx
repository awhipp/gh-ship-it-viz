import { memo } from "react";
import { Link } from "react-router";
import { useOverview } from "../api/overview";
import type { Counts, RepoSummary, Totals } from "../api/types";
import { Banner } from "../components/Banner";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { OverviewSkeleton } from "./OverviewSkeleton";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { stageNames, stageText } from "./format";

export function OverviewView() {
  const { data, error } = useOverview();
  const notice = error ? (
    <Banner variant="warning" role="alert" className="mb-4">
      Cannot reach the local server: {error.message}
    </Banner>
  ) : null;
  const notices = (
    <>
      {notice}
      {data && <EnvelopeNotices envelope={data} />}
    </>
  );

  const showProgress = shouldShowProgress(data);
  const progressBar = showProgress ? (
    <ProgressSteps progress={data?.progress ?? { phase: "idle", done: 0, total: 0 }} />
  ) : null;

  if (!data || data.state === "pending") {
    return (
      <>
        {notices}
        {progressBar}
        <OverviewSkeleton />
      </>
    );
  }

  return (
    <>
      {notices}
      {progressBar}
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
