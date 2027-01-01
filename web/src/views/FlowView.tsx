import { memo } from "react";
import { useParams } from "react-router";
import { isNotFound } from "../api/client";
import { useFlow } from "../api/flow";
import type { FlowTotals, Issue } from "../api/types";
import { Banner } from "../components/Banner";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import { currentStageTooltip, FLOW_COUNTERS } from "../copy";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { NotFoundView } from "./NotFoundView";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { FlowSkeleton } from "./FlowSkeleton";
import { FlowDiagram } from "./FlowDiagram";
import { blockerText } from "./format";

const focusRing =
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background";

export function FlowView() {
  const { owner = "", repo = "", slug = "" } = useParams();
  const repository = `${owner}/${repo}`;
  const { data, error } = useFlow(owner, repo, slug);

  if (error && isNotFound(error)) return <NotFoundView name={`flow ${slug} in ${repository}`} />;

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
        <FlowSkeleton />
      </>
    );
  }

  return (
    <>
      {notices}
      {progressBar}
      {data.refreshing && (
        <p className="mb-4">
          <Badge className="text-muted-foreground">refreshing</Badge>
        </p>
      )}
      {data.readError && (
        <Banner variant="warning" className="mb-4">
          {data.readError}
        </Banner>
      )}
      <Counters totals={data.totals} />
      {data.graph.nodes.length > 0 ? (
        <FlowDiagram graph={data.graph} />
      ) : (
        <p className="mb-6 text-sm text-muted-foreground">No issues in this flow.</p>
      )}
      <IssueList issues={data.issues} />
    </>
  );
}

function Counters({ totals }: { totals: FlowTotals }) {
  const counters: { label: string; value: string | number; tooltip: string }[] = [
    {
      label: FLOW_COUNTERS.open.label,
      value: totals.open,
      tooltip: FLOW_COUNTERS.open.tooltip,
    },
    {
      label: FLOW_COUNTERS.closed.label,
      value: totals.closed,
      tooltip: FLOW_COUNTERS.closed.tooltip,
    },
    {
      label: FLOW_COUNTERS.openValidated.label,
      value: totals.openValidated,
      tooltip: FLOW_COUNTERS.openValidated.tooltip,
    },
    {
      label: FLOW_COUNTERS.currentStage.label,
      value: totals.currentStage ?? "none",
      tooltip: currentStageTooltip(totals.currentStage),
    },
    {
      label: FLOW_COUNTERS.upNext.label,
      value: totals.frontierTicket === null ? "none" : `#${totals.frontierTicket}`,
      tooltip: FLOW_COUNTERS.upNext.tooltip,
    },
    {
      label: FLOW_COUNTERS.openBlockers.label,
      value: totals.openBlockers.length,
      tooltip: FLOW_COUNTERS.openBlockers.tooltip,
    },
  ];
  return (
    <dl className="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-3">
      {counters.map(({ label, value, tooltip }) => (
        <Tooltip key={label}>
          <TooltipTrigger asChild>
            <Card tabIndex={0} className={`p-4 transition-colors ${focusRing}`}>
              <dt className="text-sm text-muted-foreground">{label}</dt>
              <dd className="font-medium">{value}</dd>
            </Card>
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">{tooltip}</TooltipContent>
        </Tooltip>
      ))}
    </dl>
  );
}

function IssueList({ issues }: { issues: Issue[] }) {
  return (
    <section>
      <h2 className="mb-2 font-medium">Issues</h2>
      <ul className="space-y-2">
        {issues.map((issue) => (
          <IssueRow key={issue.number} issue={issue} />
        ))}
      </ul>
    </section>
  );
}

const IssueRow = memo(function IssueRow({ issue }: { issue: Issue }) {
  return (
    <li className="rounded-md border border-border p-3">
      <p className="font-medium">{`#${issue.number} ${issue.title}`}</p>
      {issue.blockers.length > 0 && (
        <ul className="mt-2 space-y-1 text-sm">
          {issue.blockers.map((blocker) => (
            <li key={blocker.number}>{blockerText(blocker)}</li>
          ))}
        </ul>
      )}
    </li>
  );
});
