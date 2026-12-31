import { memo, useMemo } from "react";
import { Link, useSearchParams } from "react-router";
import { useOverview } from "../api/overview";
import type { AttentionItem, FlowSummary, RepoSummary, Totals } from "../api/types";
import { Banner } from "../components/Banner";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import {
  ACTIVE_STAGES,
  ATTENTION_REASONS,
  OVERVIEW_TILES,
  stageTooltip,
  type AttentionTone,
} from "../copy";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { OverviewSkeleton } from "./OverviewSkeleton";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { stageNames } from "./format";

const focusRing =
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background";

const toneClasses: Record<AttentionTone, string> = {
  warning: "border-warning-border bg-warning text-warning-foreground",
  info: "border-info-border bg-info text-info-foreground",
  muted: "border-border bg-muted text-muted-foreground",
};

const stageSegmentAccents: Record<string, string> = {
  Plan: "border-t-muted-foreground",
  Spec: "border-t-info-border",
  Tickets: "border-t-info-border",
  Implement: "border-t-primary",
  Review: "border-t-warning-border",
  "Awaiting merge": "border-t-[var(--diagram-frontier)]",
  Loading: "border-t-muted-foreground",
  Unknown: "border-t-[var(--diagram-blocked)]",
};

export function OverviewView() {
  const { data, error } = useOverview();
  const [searchParams, setSearchParams] = useSearchParams();
  const selectedStage = searchParams.get("stage");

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

  function toggleStage(stage: string) {
    const next = new URLSearchParams(searchParams);
    if (next.get("stage") === stage) {
      next.delete("stage");
    } else {
      next.set("stage", stage);
    }
    setSearchParams(next);
  }

  function clearStage() {
    const next = new URLSearchParams(searchParams);
    next.delete("stage");
    setSearchParams(next);
  }

  return (
    <div className="space-y-6">
      {notices}
      {progressBar}
      <SummaryTiles totals={data.totals} flows={data.flows} />
      <PipelineBar
        flowsByStage={data.totals.flowsByStage}
        selectedStage={selectedStage}
        onToggleStage={toggleStage}
        onClearStage={clearStage}
      />
      <AttentionInbox
        attention={data.attention}
        flows={data.flows}
        selectedStage={selectedStage}
      />
      <section aria-label="Repositories" className="space-y-3">
        <h2 className="text-base font-semibold">Repositories</h2>
        {data.repositories.length === 0 ? (
          <p className="text-muted-foreground">No ship-it flows found.</p>
        ) : (
          data.repositories.map((repo) => <RepoRow key={repo.repository} repo={repo} />)
        )}
      </section>
    </div>
  );
}

function SummaryTiles({ totals, flows }: { totals: Totals; flows: FlowSummary[] }) {
  const { closed, total } = useMemo(() => {
    let closedSum = 0;
    let openSum = 0;
    for (const flow of flows) {
      if (flow.ticketCounts) {
        closedSum += flow.ticketCounts.closed;
        openSum += flow.ticketCounts.open;
      }
    }
    return { closed: closedSum, total: closedSum + openSum };
  }, [flows]);

  const waitingMuted = totals.awaitingHumanGate === 0;
  const blockedMuted = totals.blockedTickets === 0;
  const percent = total > 0 ? Math.round((closed / total) * 100) : 0;

  return (
    <section aria-label="Overview summary">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <TileTrigger
          label={OVERVIEW_TILES.activeFlows.label}
          tooltip={OVERVIEW_TILES.activeFlows.tooltip}
          muted={false}
          className="border-border bg-card text-card-foreground"
        >
          <span className="text-2xl font-semibold tabular-nums">{totals.activeFlows}</span>
          <span className="text-xs text-muted-foreground">
            {`Across ${totals.repos} ${totals.repos === 1 ? "repo" : "repos"}`}
          </span>
        </TileTrigger>

        <TileTrigger
          label={OVERVIEW_TILES.waitingOnYou.label}
          tooltip={OVERVIEW_TILES.waitingOnYou.tooltip}
          muted={waitingMuted}
          className={
            waitingMuted
              ? "border-border bg-muted/60 text-muted-foreground"
              : toneClasses.info
          }
        >
          <span className="flex items-center gap-2 text-2xl font-semibold tabular-nums">
            <span aria-hidden="true" className="text-base">
              {waitingMuted ? "✓" : "◎"}
            </span>
            {totals.awaitingHumanGate}
          </span>
          <span className="text-xs font-medium">
            {waitingMuted ? "None waiting" : "Action needed"}
          </span>
        </TileTrigger>

        <TileTrigger
          label={OVERVIEW_TILES.blockedTickets.label}
          tooltip={OVERVIEW_TILES.blockedTickets.tooltip}
          muted={blockedMuted}
          className={
            blockedMuted
              ? "border-border bg-muted/60 text-muted-foreground"
              : toneClasses.warning
          }
        >
          <span className="flex items-center gap-2 text-2xl font-semibold tabular-nums">
            <span aria-hidden="true" className="text-base">
              {blockedMuted ? "✓" : "⊘"}
            </span>
            {totals.blockedTickets}
          </span>
          <span className="text-xs font-medium">
            {blockedMuted ? "None blocked" : "Blocked"}
          </span>
        </TileTrigger>

        <TileTrigger
          label={OVERVIEW_TILES.ticketsDone.label}
          tooltip={OVERVIEW_TILES.ticketsDone.tooltip}
          muted={false}
          className="border-border bg-card text-card-foreground"
        >
          <span className="flex items-center gap-3">
            <ProgressRing closed={closed} total={total} percent={percent} />
            <span className="flex flex-col">
              <span className="text-2xl font-semibold tabular-nums">{`${closed} / ${total}`}</span>
              <span className="text-xs text-muted-foreground tabular-nums">{`${percent}% complete`}</span>
            </span>
          </span>
        </TileTrigger>
      </div>
    </section>
  );
}

function TileTrigger({
  label,
  tooltip,
  muted,
  className,
  children,
}: {
  label: string;
  tooltip: string;
  muted: boolean;
  className: string;
  children: React.ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          data-muted={muted ? "true" : "false"}
          className={`flex flex-col items-start gap-1 rounded-lg border p-3 text-left transition-colors ${className} ${focusRing}`}
        >
          <span className="text-sm font-medium">{label}</span>
          {children}
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs">{tooltip}</TooltipContent>
    </Tooltip>
  );
}

function ProgressRing({
  closed,
  total,
  percent,
}: {
  closed: number;
  total: number;
  percent: number;
}) {
  const size = 44;
  const strokeWidth = 4;
  const radius = (size - strokeWidth) / 2;
  const circumference = 2 * Math.PI * radius;
  const ratio = total > 0 ? Math.min(1, Math.max(0, closed / total)) : 0;
  const dashOffset = circumference * (1 - ratio);

  return (
    <svg
      width={size}
      height={size}
      viewBox={`0 0 ${size} ${size}`}
      aria-hidden="true"
      data-closed={closed}
      data-total={total}
      data-percent={percent}
      className="shrink-0 -rotate-90"
    >
      <circle
        cx={size / 2}
        cy={size / 2}
        r={radius}
        fill="none"
        stroke="var(--border)"
        strokeWidth={strokeWidth}
      />
      <circle
        cx={size / 2}
        cy={size / 2}
        r={radius}
        fill="none"
        stroke="var(--diagram-frontier)"
        strokeWidth={strokeWidth}
        strokeLinecap="round"
        strokeDasharray={circumference}
        strokeDashoffset={dashOffset}
      />
    </svg>
  );
}

function PipelineBar({
  flowsByStage,
  selectedStage,
  onToggleStage,
  onClearStage,
}: {
  flowsByStage: Record<string, number>;
  selectedStage: string | null;
  onToggleStage: (stage: string) => void;
  onClearStage: () => void;
}) {
  const activeSegments = ACTIVE_STAGES.map((stage) => ({
    stage,
    count: flowsByStage[stage] ?? 0,
  })).filter((entry) => entry.count > 0);

  return (
    <section aria-labelledby="pipeline-heading" className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="pipeline-heading" className="text-base font-semibold">
          Active flows by stage
        </h2>
        {selectedStage && (
          <button
            type="button"
            onClick={onClearStage}
            className={`rounded-full border border-border bg-muted px-2.5 py-0.5 text-xs font-medium text-foreground hover:opacity-90 ${focusRing}`}
          >
            {`Clear stage: ${selectedStage} ×`}
          </button>
        )}
      </div>
      {activeSegments.length === 0 ? (
        <Card className="p-3 text-sm text-muted-foreground">No active flows.</Card>
      ) : (
        <div className="flex w-full flex-wrap gap-1 rounded-lg border border-border bg-card p-1.5 sm:flex-nowrap">
          {activeSegments.map(({ stage, count }) => {
            const active = selectedStage === stage;
            const accent = stageSegmentAccents[stage] ?? "border-t-muted-foreground";
            return (
              <Tooltip key={stage}>
                <TooltipTrigger asChild>
                  <button
                    type="button"
                    data-stage={stage}
                    aria-pressed={active}
                    onClick={() => onToggleStage(stage)}
                    style={{ flexGrow: count, flexBasis: 0 }}
                    className={`flex min-w-[5.5rem] items-center justify-between gap-2 rounded-md border border-t-4 px-2.5 py-2 text-left text-sm transition-colors ${accent} ${
                      active
                        ? "border-primary bg-primary text-primary-foreground"
                        : "border-border bg-background text-foreground hover:bg-muted"
                    } ${focusRing}`}
                  >
                    <span className="truncate font-medium">
                      {active && (
                        <span aria-hidden="true" className="mr-1">
                          ✓
                        </span>
                      )}
                      {stage}
                    </span>
                    <span
                      className={`inline-flex shrink-0 items-center rounded-full px-1.5 py-0.5 text-xs font-semibold tabular-nums ${
                        active
                          ? "bg-primary-foreground/20 text-primary-foreground"
                          : "bg-muted text-foreground"
                      }`}
                    >
                      {count}
                    </span>
                  </button>
                </TooltipTrigger>
                <TooltipContent className="max-w-xs">{stageTooltip(stage, count)}</TooltipContent>
              </Tooltip>
            );
          })}
        </div>
      )}
    </section>
  );
}

function AttentionInbox({
  attention,
  flows,
  selectedStage,
}: {
  attention: AttentionItem[];
  flows: FlowSummary[];
  selectedStage: string | null;
}) {
  const visibleAttention = useMemo(() => {
    if (!selectedStage) return attention;
    const byKey = new Map<string, FlowSummary>();
    for (const flow of flows) {
      byKey.set(`${flow.repository}\0${flow.slug}`, flow);
    }
    return attention.filter((item) => {
      const flow = byKey.get(`${item.repository}\0${item.slug}`);
      return flow !== undefined && flow.groupStage === selectedStage;
    });
  }, [attention, flows, selectedStage]);

  return (
    <section aria-labelledby="attention-heading" className="space-y-2">
      <div className="flex items-center gap-2">
        <h2 id="attention-heading" className="text-base font-semibold">
          Needs attention
        </h2>
        <Badge className="tabular-nums text-muted-foreground">{visibleAttention.length}</Badge>
      </div>
      {visibleAttention.length === 0 ? (
        <Card className="p-4 text-sm text-muted-foreground">
          {selectedStage
            ? "No flows need attention in this stage."
            : "Nothing needs attention right now."}
        </Card>
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-lg border border-border bg-card">
          {visibleAttention.map((item) => {
            const meta = ATTENTION_REASONS[item.reason];
            return (
              <li
                key={`${item.repository}\0${item.slug}\0${item.reason}`}
                className="flex flex-wrap items-center gap-3 px-4 py-3 text-sm"
              >
                <Tooltip>
                  <TooltipTrigger asChild>
                    <span
                      tabIndex={0}
                      className={`inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium ${toneClasses[meta.tone]} ${focusRing}`}
                    >
                      <span aria-hidden="true">{meta.symbol}</span>
                      <span>{meta.label}</span>
                    </span>
                  </TooltipTrigger>
                  <TooltipContent className="max-w-xs">{meta.tooltip}</TooltipContent>
                </Tooltip>
                <span className="min-w-[12rem] flex-1 truncate text-foreground">{item.detail}</span>
                <div className="flex shrink-0 items-center gap-3">
                  <Link
                    to={`/repos/${item.repository}/flows/${item.slug}`}
                    className={`rounded font-medium underline ${focusRing}`}
                  >
                    {`${item.repository} / ${item.slug}`}
                  </Link>
                  <a
                    href={item.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    aria-label={`Open ${item.repository}/${item.slug} (${meta.label}) on GitHub`}
                    className={`inline-flex items-center gap-1 rounded text-muted-foreground underline hover:text-foreground ${focusRing}`}
                  >
                    <span>GitHub</span>
                    <span aria-hidden="true">↗</span>
                  </a>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

const RepoRow = memo(function RepoRow({ repo }: { repo: RepoSummary }) {
  const stages = stageNames(repo.flowsByStage);
  return (
    <Card className="p-4">
      <Link to={`/repos/${repo.repository}`} className={`rounded font-medium underline ${focusRing}`}>
        {repo.repository}
      </Link>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <Badge className="tabular-nums">{`${repo.activeFlows} active`}</Badge>
        {stages.map((stage) => (
          <Badge key={stage} className="tabular-nums text-muted-foreground">
            {`${stage} ${repo.flowsByStage[stage]}`}
          </Badge>
        ))}
        <Badge className="tabular-nums text-muted-foreground">{`${repo.openTickets} open`}</Badge>
        {repo.blockedTickets > 0 && (
          <Badge className={`gap-1 tabular-nums ${toneClasses.warning}`}>
            <span aria-hidden="true">⊘</span>
            <span>{`${repo.blockedTickets} blocked`}</span>
          </Badge>
        )}
        {repo.awaitingHumanGate > 0 && (
          <Badge className={`gap-1 tabular-nums ${toneClasses.info}`}>
            <span aria-hidden="true">◎</span>
            <span>{`${repo.awaitingHumanGate} waiting on you`}</span>
          </Badge>
        )}
      </div>
    </Card>
  );
});
