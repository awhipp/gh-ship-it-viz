import { memo } from "react";
import { useParams } from "react-router";
import { isNotFound } from "../api/client";
import { useFlow } from "../api/flow";
import type { FlowTotals, Issue } from "../api/types";
import { Banner } from "../components/Banner";
import { Card } from "../components/ui/card";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { NotFoundView } from "./NotFoundView";
import { FlowSkeleton } from "./FlowSkeleton";
import { FlowDiagram } from "./FlowDiagram";
import { blockerText } from "./format";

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

  if (!data || data.state === "pending") {
    return (
      <>
        {notices}
        <FlowSkeleton />
      </>
    );
  }

  return (
    <>
      {notices}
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
  const counters: [string, string | number][] = [
    ["Open", totals.open],
    ["Closed", totals.closed],
    ["Open validated", totals.openValidated],
    ["Current stage", totals.currentStage ?? "none"],
    ["Frontier ticket", totals.frontierTicket === null ? "none" : `#${totals.frontierTicket}`],
    ["Open blockers", totals.openBlockers.length],
  ];
  return (
    <dl className="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-3">
      {counters.map(([label, value]) => (
        <Card key={label} className="p-4">
          <dt className="text-sm text-muted-foreground">{label}</dt>
          <dd className="font-medium">{value}</dd>
        </Card>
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
