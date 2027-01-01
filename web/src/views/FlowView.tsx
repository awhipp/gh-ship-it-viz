import { memo, useMemo, useState } from "react";
import { Link, useParams } from "react-router";
import { isNotFound } from "../api/client";
import { useFlow } from "../api/flow";
import type { Blocker, FlowDocument, Issue, PullRequest } from "../api/types";
import { Banner } from "../components/Banner";
import { Badge } from "../components/ui/badge";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import {
  deriveIssueMark,
  FLOW_BADGES,
  FLOW_COUNTERS,
  FLOW_VIEW_COPY,
  formatLabelChip,
  ISSUE_GROUPS,
  stageDescription,
  STEPPER_STAGES,
  upNextText,
  type AttentionTone,
} from "../copy";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { FlowDiagram } from "./FlowDiagram";
import { FlowSkeleton } from "./FlowSkeleton";
import { FlowStatusChip } from "./FlowStatusChip";
import { NotFoundView } from "./NotFoundView";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { blockerText } from "./format";

const focusRing =
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background";

const badgeToneClasses: Record<AttentionTone, string> = {
  warning: "border-warning-border bg-warning text-warning-foreground",
  info: "border-info-border bg-info text-info-foreground",
  muted: "border-border bg-muted text-muted-foreground",
};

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
      <FlowHeader data={data} />
      {data.graph.nodes.length > 0 && (
        <FlowDiagram
          graph={data.graph}
          pullRequestStale={data.pullRequest?.stale}
          issues={data.issues}
        />
      )}
      <GroupedIssueList issues={data.issues} />
    </>
  );
}

function FlowHeader({ data }: { data: FlowDocument }) {
  const closed = data.totals.closed;
  const total = closed + data.totals.open;
  const percent = total > 0 ? Math.round((closed / total) * 100) : 0;
  const upNext = upNextText(data.totals.frontierTicket, data.issues);

  return (
    <header className="mb-6 space-y-4 rounded-lg border border-border bg-card p-4">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h1 className="text-2xl font-semibold tracking-tight text-card-foreground">{data.slug}</h1>
        <Link
          to={`/repos/${data.repository}`}
          className={`rounded text-sm text-muted-foreground underline hover:text-foreground ${focusRing}`}
        >
          {data.repository}
        </Link>
      </div>

      <StageStepper stage={data.stage} />

      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {data.badges.map((badge, index) => (
          <FlowHeaderBadge key={`${badge.text}-${index}`} text={badge.text} />
        ))}

        {data.branch && (
          <span className="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-md border border-border bg-muted px-2 py-0.5 text-xs text-foreground">
            <span className="shrink-0 text-muted-foreground">{FLOW_VIEW_COPY.branchLabel}</span>
            <code className="truncate font-mono">{data.branch}</code>
          </span>
        )}

        {data.pullRequest && <PullRequestChip pr={data.pullRequest} />}

        <div className="inline-flex items-center gap-2 text-xs">
          <span className="font-medium tabular-nums text-foreground">
            {`${closed}/${total} tickets done`}
          </span>
          {total > 0 && (
            <div
              role="progressbar"
              aria-label={FLOW_VIEW_COPY.ticketProgressLabel}
              aria-valuemin={0}
              aria-valuemax={total}
              aria-valuenow={closed}
              className="h-2 w-24 overflow-hidden rounded-full bg-muted"
            >
              <div
                className="h-full rounded-full bg-[var(--diagram-frontier)] transition-all"
                style={{ width: `${percent}%` }}
              />
            </div>
          )}
        </div>

        {upNext && (
          <Tooltip>
            <TooltipTrigger asChild>
              <span
                tabIndex={0}
                className={`inline-flex max-w-xs items-center rounded-md border border-[var(--diagram-frontier)] bg-background px-2 py-0.5 text-xs font-medium text-[var(--diagram-frontier)] ${focusRing}`}
              >
                <span className="truncate">{upNext.text}</span>
              </span>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">{upNext.fullTitle}</TooltipContent>
          </Tooltip>
        )}

        <OpenBlockersSummary blockers={data.totals.openBlockers} />
      </div>
    </header>
  );
}

function StageStepper({ stage }: { stage: string | null }) {
  const activeIndex =
    stage === null ? -1 : STEPPER_STAGES.findIndex((step) => step === stage);
  const description = stage === null ? FLOW_VIEW_COPY.noStageSet : stageDescription(stage);

  return (
    <div className="space-y-2">
      <ol aria-label={FLOW_VIEW_COPY.stepperLabel} className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {STEPPER_STAGES.map((step, index) => {
          const status =
            activeIndex === -1
              ? "upcoming"
              : index < activeIndex
                ? "done"
                : index === activeIndex
                  ? "active"
                  : "upcoming";
          const stepClasses =
            status === "active"
              ? "border-primary bg-primary text-primary-foreground"
              : status === "done"
                ? "border-info-border bg-info text-info-foreground"
                : "border-border bg-muted text-muted-foreground";

          return (
            <li
              key={step}
              data-status={status}
              aria-current={status === "active" ? "step" : undefined}
              className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium ${stepClasses}`}
            >
              <StepIndicator status={status} />
              <span>{step}</span>
            </li>
          );
        })}
      </ol>
      <p className="text-sm text-muted-foreground">{description}</p>
    </div>
  );
}

function StepIndicator({ status }: { status: "done" | "active" | "upcoming" }) {
  if (status === "done") {
    return (
      <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
        <path d="M2.5 6.2L5 8.7L9.5 3.8" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    );
  }
  if (status === "active") {
    return (
      <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
        <circle cx="6" cy="6" r="3.5" fill="currentColor" />
      </svg>
    );
  }
  return (
    <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
      <circle cx="6" cy="6" r="3.5" stroke="currentColor" strokeWidth="1.4" />
    </svg>
  );
}

function FlowHeaderBadge({ text }: { text: string }) {
  const meta = FLOW_BADGES[text];
  if (!meta) {
    return <Badge>{text}</Badge>;
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          tabIndex={0}
          data-variant={meta.tone}
          className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium ${badgeToneClasses[meta.tone]} ${focusRing}`}
        >
          <span aria-hidden="true">{meta.symbol}</span>
          <span>{text}</span>
        </span>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs">{meta.tooltip}</TooltipContent>
    </Tooltip>
  );
}

function PullRequestChip({ pr }: { pr: PullRequest }) {
  const trimmedUrl = pr.url.trim();
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5 rounded-md border border-border bg-background px-2 py-0.5 text-xs">
      {trimmedUrl ? (
        <a
          href={trimmedUrl}
          target="_blank"
          rel="noopener noreferrer"
          className={`inline-flex items-center gap-1 rounded font-medium text-foreground underline ${focusRing}`}
        >
          <span>{`PR #${pr.number}`}</span>
          <span aria-hidden="true">↗</span>
        </a>
      ) : (
        <span className="font-medium text-foreground">{`PR #${pr.number}`}</span>
      )}
      <FlowStatusChip kind="pr" state={pr.state} stale={pr.stale} />
    </span>
  );
}

function OpenBlockersSummary({ blockers }: { blockers: Blocker[] }) {
  if (blockers.length === 0) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <span
            tabIndex={0}
            className={`inline-flex items-center rounded-md border border-border bg-muted px-2 py-0.5 text-xs tabular-nums text-muted-foreground ${focusRing}`}
          >
            0 open blockers
          </span>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">{FLOW_COUNTERS.openBlockers.tooltip}</TooltipContent>
      </Tooltip>
    );
  }

  const countLabel = `${blockers.length} open ${blockers.length === 1 ? "blocker" : "blockers"}`;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5 rounded-md border border-warning-border bg-warning px-2 py-0.5 text-xs text-warning-foreground">
      <Tooltip>
        <TooltipTrigger asChild>
          <span tabIndex={0} className={`rounded font-medium tabular-nums ${focusRing}`}>
            {countLabel}
          </span>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">{FLOW_COUNTERS.openBlockers.tooltip}</TooltipContent>
      </Tooltip>
      {blockers.map((blocker) => {
        const url = blocker.url.trim();
        return url ? (
          <a
            key={blocker.number}
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className={`rounded font-medium underline ${focusRing}`}
          >
            {`#${blocker.number}`}
          </a>
        ) : (
          <span key={blocker.number} className="font-medium">
            {`#${blocker.number}`}
          </span>
        );
      })}
    </span>
  );
}

function GroupedIssueList({ issues }: { issues: Issue[] }) {
  const [openOnly, setOpenOnly] = useState(false);

  const { groups, filteredCount } = useMemo(() => {
    const visible = openOnly
      ? issues.filter((issue) => issue.state.toUpperCase() === "OPEN")
      : issues;
    const grouped = ISSUE_GROUPS.map((group) => ({
      ...group,
      items: visible.filter((issue) => group.kinds.includes(issue.kind)),
    })).filter((group) => group.items.length > 0);
    return { groups: grouped, filteredCount: visible.length };
  }, [issues, openOnly]);

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="font-medium text-foreground">Issues</h2>
        <label className="inline-flex cursor-pointer items-center gap-2 text-sm text-foreground">
          <input
            type="checkbox"
            checked={openOnly}
            onChange={(event) => setOpenOnly(event.target.checked)}
            className={`h-4 w-4 rounded border-border accent-primary ${focusRing}`}
          />
          <span>{FLOW_VIEW_COPY.openOnlyLabel}</span>
        </label>
      </div>

      {issues.length === 0 ? (
        <p className="text-sm text-muted-foreground">{FLOW_VIEW_COPY.emptyIssues}</p>
      ) : filteredCount === 0 ? (
        <p className="text-sm text-muted-foreground">{FLOW_VIEW_COPY.emptyOpenIssues}</p>
      ) : (
        <div className="space-y-4">
          {groups.map((group) => (
            <div key={group.id} className="space-y-2">
              <h3 className="text-sm font-semibold text-foreground">{group.heading}</h3>
              <ul className="space-y-2">
                {group.items.map((issue) => (
                  <IssueRow key={issue.number} issue={issue} />
                ))}
              </ul>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

const IssueRow = memo(function IssueRow({ issue }: { issue: Issue }) {
  const url = issue.url.trim();
  const mark = deriveIssueMark(issue);
  return (
    <li className="space-y-2 rounded-md border border-border bg-background p-3">
      <div className="flex flex-wrap items-center gap-2">
        {url ? (
          <a
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className={`rounded font-medium text-foreground underline ${focusRing}`}
          >
            {`#${issue.number} ${issue.title}`}
          </a>
        ) : (
          <p className="font-medium text-foreground">{`#${issue.number} ${issue.title}`}</p>
        )}
        <FlowStatusChip kind={issue.kind} state={issue.state} mark={mark} />
        {issue.labels.map((label) => {
          const chip = formatLabelChip(label);
          const tone = chip.isShipIt
            ? "border-border bg-card text-foreground"
            : "border-border bg-muted text-muted-foreground";
          return (
            <span
              key={label}
              data-label-kind={chip.isShipIt ? "ship-it" : "other"}
              className={`inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium ${tone}`}
            >
              {chip.text}
            </span>
          );
        })}
      </div>
      {issue.blockers.length > 0 && (
        <ul className="flex flex-wrap gap-2 text-xs text-muted-foreground">
          {issue.blockers.map((blocker) => {
            const blockerUrl = blocker.url.trim();
            return (
              <li key={blocker.number}>
                {blockerUrl ? (
                  <a
                    href={blockerUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={`rounded underline ${focusRing}`}
                  >
                    {blockerText(blocker)}
                  </a>
                ) : (
                  blockerText(blocker)
                )}
              </li>
            );
          })}
        </ul>
      )}
    </li>
  );
});
