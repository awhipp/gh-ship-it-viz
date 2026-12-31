import { memo, useId, useMemo, useState } from "react";
import { Link } from "react-router";
import { useOverview } from "../api/overview";
import type { AttentionItem, AttentionReason, FlowSummary, RepoSummary, Totals } from "../api/types";
import { Banner } from "../components/Banner";
import { FilterBar } from "../components/FilterBar";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import {
  ACTIVE_STAGES,
  ATTENTION_REASONS,
  ATTENTION_REASON_ORDER,
  OVERVIEW_TILES,
  REPO_CARD_COPY,
  stageTooltip,
  type AttentionTone,
} from "../copy";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { OverviewSkeleton } from "./OverviewSkeleton";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { stageNames } from "./format";
import { useFlowFilters } from "./useFlowFilters";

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
  "Merged/Closed": "border-t-border",
  Loading: "border-t-muted-foreground",
  Unknown: "border-t-[var(--diagram-blocked)]",
};

const EMPTY_REPOS: RepoSummary[] = [];
const EMPTY_FLOWS: FlowSummary[] = [];
const EMPTY_ATTENTION: AttentionItem[] = [];

interface RankedRepo {
  repo: RepoSummary;
  flows: FlowSummary[];
  attention: AttentionItem[];
  minSeverity: number;
  attentionCount: number;
}

function matchesQuery(value: string, needle: string): boolean {
  return value.toLowerCase().includes(needle);
}

function compareStrings(a: string, b: string): number {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

function rankRepo(
  repo: RepoSummary,
  flows: FlowSummary[],
  attention: AttentionItem[],
): RankedRepo {
  let minSeverity = Number.POSITIVE_INFINITY;
  for (const item of attention) {
    const severity = ATTENTION_REASONS[item.reason]?.severity ?? Number.POSITIVE_INFINITY;
    if (severity < minSeverity) {
      minSeverity = severity;
    }
  }
  return {
    repo,
    flows,
    attention,
    minSeverity,
    attentionCount: attention.length,
  };
}

function compareRankedRepos(a: RankedRepo, b: RankedRepo): number {
  if (a.minSeverity !== b.minSeverity) {
    return a.minSeverity - b.minSeverity;
  }
  if (a.attentionCount !== b.attentionCount) {
    return b.attentionCount - a.attentionCount;
  }
  return compareStrings(a.repo.repository, b.repo.repository);
}

export function OverviewView() {
  const { data, error } = useOverview();
  const filters = useFlowFilters({ includeRepo: true });
  const inactiveListId = useId();

  const repositories = data?.repositories ?? EMPTY_REPOS;
  const flows = data?.flows ?? EMPTY_FLOWS;
  const attention = data?.attention ?? EMPTY_ATTENTION;

  const repositoryNames = useMemo(
    () => repositories.map((entry) => entry.repository).sort(compareStrings),
    [repositories],
  );

  const flowsByRepo = useMemo(() => {
    const map = new Map<string, FlowSummary[]>();
    for (const flow of flows) {
      const bucket = map.get(flow.repository);
      if (bucket) {
        bucket.push(flow);
      } else {
        map.set(flow.repository, [flow]);
      }
    }
    return map;
  }, [flows]);

  const attentionByRepo = useMemo(() => {
    const map = new Map<string, AttentionItem[]>();
    for (const item of attention) {
      const bucket = map.get(item.repository);
      if (bucket) {
        bucket.push(item);
      } else {
        map.set(item.repository, [item]);
      }
    }
    return map;
  }, [attention]);

  const { filteredActiveRepos, filteredInactiveRepos } = useMemo(() => {
    const needle = filters.q.toLowerCase();
    const active: RankedRepo[] = [];
    const inactive: RankedRepo[] = [];

    for (const entry of repositories) {
      const repoFlows = flowsByRepo.get(entry.repository) ?? EMPTY_FLOWS;
      const repoAttention = attentionByRepo.get(entry.repository) ?? EMPTY_ATTENTION;
      const isInactive =
        repoFlows.length > 0 && repoFlows.every((flow) => flow.groupStage === "Merged/Closed");

      if (isInactive) {
        if (filters.repo && entry.repository !== filters.repo) continue;
        if (filters.stage && filters.stage !== "Merged/Closed") continue;
        if (
          needle &&
          !matchesQuery(entry.repository, needle) &&
          !repoFlows.some((flow) => matchesQuery(flow.slug, needle))
        ) {
          continue;
        }
        inactive.push(rankRepo(entry, repoFlows, repoAttention));
        continue;
      }

      if (repoFlows.length === 0) {
        if (!filters.hasFilters) {
          active.push(rankRepo(entry, repoFlows, repoAttention));
        }
        continue;
      }

      const matches = repoFlows.some((flow) => {
        if (filters.repo && flow.repository !== filters.repo) return false;
        if (filters.stage && flow.groupStage !== filters.stage) return false;
        if (!filters.showMerged && flow.groupStage === "Merged/Closed") return false;
        if (
          needle &&
          !matchesQuery(flow.repository, needle) &&
          !matchesQuery(flow.slug, needle)
        ) {
          return false;
        }
        return true;
      });
      if (matches) {
        active.push(rankRepo(entry, repoFlows, repoAttention));
      }
    }

    active.sort(compareRankedRepos);
    inactive.sort(compareRankedRepos);
    return { filteredActiveRepos: active, filteredInactiveRepos: inactive };
  }, [
    attentionByRepo,
    filters.hasFilters,
    filters.q,
    filters.repo,
    filters.showMerged,
    filters.stage,
    flowsByRepo,
    repositories,
  ]);

  const hideMergedOff = !filters.hideMerged && filteredInactiveRepos.length > 0;
  const stageIsMerged =
    filters.stage === "Merged/Closed" && filteredInactiveRepos.length > 0;
  const repoMatchesInactive =
    filters.repo !== "" &&
    filteredInactiveRepos.some((entry) => entry.repo.repository === filters.repo);
  const queryMatchesInactive = filters.q !== "" && filteredInactiveRepos.length > 0;
  const shouldAutoExpandInactive =
    hideMergedOff || stageIsMerged || repoMatchesInactive || queryMatchesInactive;
  const autoExpandKey = `${hideMergedOff ? 1 : 0}${stageIsMerged ? 1 : 0}${repoMatchesInactive ? 1 : 0}${queryMatchesInactive ? 1 : 0}`;
  const [inactiveToggle, setInactiveToggle] = useState<{ key: string; open: boolean }>(() => ({
    key: autoExpandKey,
    open: shouldAutoExpandInactive,
  }));
  if (inactiveToggle.key !== autoExpandKey) {
    setInactiveToggle({ key: autoExpandKey, open: shouldAutoExpandInactive });
  }
  const inactiveOpen =
    inactiveToggle.key === autoExpandKey ? inactiveToggle.open : shouldAutoExpandInactive;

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
    <div className="space-y-6">
      {notices}
      {progressBar}
      <SummaryTiles totals={data.totals} flows={flows} />
      <PipelineBar
        flowsByStage={data.totals.flowsByStage}
        selectedStage={filters.stage || null}
        onToggleStage={filters.toggleStage}
        onClearStage={() => filters.setStage("")}
      />
      <FilterBar
        q={filters.q}
        stage={filters.stage}
        repo={filters.repo}
        hideMerged={filters.hideMerged}
        repositories={repositoryNames}
        onQueryChange={filters.setQuery}
        onStageChange={filters.setStage}
        onRepoChange={filters.setRepo}
        onHideMergedChange={filters.setHideMerged}
      />
      <AttentionInbox
        attention={attention}
        flows={flows}
        q={filters.q}
        repo={filters.repo}
        stage={filters.stage}
      />
      <section aria-label="Repositories" className="space-y-3">
        <h2 className="text-base font-semibold">Repositories</h2>
        {repositories.length === 0 ? (
          <p className="text-muted-foreground">No ship-it flows found.</p>
        ) : filteredActiveRepos.length === 0 && filteredInactiveRepos.length === 0 ? (
          <Card className="p-4 text-sm text-muted-foreground">
            {REPO_CARD_COPY.emptyMatchingRepos}
          </Card>
        ) : (
          <>
            {filteredActiveRepos.length === 0 ? (
              !filters.hasFilters && (
                <p className="text-sm text-muted-foreground">{REPO_CARD_COPY.emptyActiveRepos}</p>
              )
            ) : (
              <div className="space-y-3">
                {filteredActiveRepos.map((entry) => (
                  <RepoCard
                    key={entry.repo.repository}
                    repo={entry.repo}
                    flows={entry.flows}
                    attention={entry.attention}
                  />
                ))}
              </div>
            )}
            {filteredInactiveRepos.length > 0 && (
              <section aria-label={REPO_CARD_COPY.inactiveHeading} className="space-y-2 pt-2">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      aria-expanded={inactiveOpen}
                      aria-controls={inactiveListId}
                      onClick={() =>
                        setInactiveToggle({ key: autoExpandKey, open: !inactiveOpen })
                      }
                      className={`inline-flex items-center gap-2 rounded-md border border-border bg-card px-3 py-1.5 text-sm font-medium text-card-foreground hover:bg-muted ${focusRing}`}
                    >
                      <span aria-hidden="true">{inactiveOpen ? "▾" : "▸"}</span>
                      <span>{REPO_CARD_COPY.inactiveHeading}</span>
                      <Badge className="tabular-nums text-muted-foreground">
                        {filteredInactiveRepos.length}
                      </Badge>
                    </button>
                  </TooltipTrigger>
                  <TooltipContent className="max-w-xs">
                    {REPO_CARD_COPY.inactiveToggleTooltip}
                  </TooltipContent>
                </Tooltip>
                {inactiveOpen && (
                  <div id={inactiveListId} className="space-y-3">
                    {filteredInactiveRepos.map((entry) => (
                      <RepoCard
                        key={entry.repo.repository}
                        repo={entry.repo}
                        flows={entry.flows}
                        attention={entry.attention}
                      />
                    ))}
                  </div>
                )}
              </section>
            )}
          </>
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
  q,
  repo,
  stage,
}: {
  attention: AttentionItem[];
  flows: FlowSummary[];
  q: string;
  repo: string;
  stage: string;
}) {
  const hasFilters = q.length > 0 || repo !== "" || stage !== "";
  const visibleAttention = useMemo(() => {
    if (!hasFilters) return attention;
    const byKey = new Map<string, FlowSummary>();
    if (stage) {
      for (const flow of flows) {
        byKey.set(`${flow.repository}\0${flow.slug}`, flow);
      }
    }
    const needle = q.toLowerCase();
    return attention.filter((item) => {
      if (repo && item.repository !== repo) return false;
      if (
        needle &&
        !matchesQuery(item.repository, needle) &&
        !matchesQuery(item.slug, needle)
      ) {
        return false;
      }
      if (stage) {
        const flow = byKey.get(`${item.repository}\0${item.slug}`);
        return flow !== undefined && flow.groupStage === stage;
      }
      return true;
    });
  }, [attention, flows, hasFilters, q, repo, stage]);

  const emptyMessage = !hasFilters
    ? REPO_CARD_COPY.emptyAttentionAll
    : stage && !repo && !q
      ? REPO_CARD_COPY.emptyAttentionStage
      : REPO_CARD_COPY.emptyAttentionFiltered;

  return (
    <section aria-labelledby="attention-heading" className="space-y-2">
      <div className="flex items-center gap-2">
        <h2 id="attention-heading" className="text-base font-semibold">
          Needs attention
        </h2>
        <Tooltip>
          <TooltipTrigger asChild>
            <Badge tabIndex={0} className={`tabular-nums text-muted-foreground ${focusRing}`}>
              {visibleAttention.length}
            </Badge>
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">
            {REPO_CARD_COPY.attentionCountTooltip}
          </TooltipContent>
        </Tooltip>
      </div>
      {visibleAttention.length === 0 ? (
        <Card className="p-4 text-sm text-muted-foreground">{emptyMessage}</Card>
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

const RepoCard = memo(function RepoCard({
  repo,
  flows,
  attention,
}: {
  repo: RepoSummary;
  flows: FlowSummary[];
  attention: AttentionItem[];
}) {
  const stages = stageNames(repo.flowsByStage);
  const mergedCount = flows.filter((flow) => flow.groupStage === "Merged/Closed").length;

  let closed = 0;
  let open = 0;
  for (const flow of flows) {
    if (flow.ticketCounts) {
      closed += flow.ticketCounts.closed;
      open += flow.ticketCounts.open;
    }
  }
  const total = closed + open;
  const percent = total > 0 ? Math.round((closed / total) * 100) : 0;

  const attentionCounts = new Map<AttentionReason, number>();
  for (const item of attention) {
    attentionCounts.set(item.reason, (attentionCounts.get(item.reason) ?? 0) + 1);
  }

  const segments =
    stages.length > 0
      ? stages.map((stage) => ({ stage, count: repo.flowsByStage[stage] }))
      : mergedCount > 0
        ? [{ stage: "Merged/Closed", count: mergedCount }]
        : [];

  return (
    <Card data-repo-card={repo.repository} className="space-y-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Link
            to={`/repos/${repo.repository}`}
            className={`rounded font-medium underline ${focusRing}`}
          >
            {repo.repository}
          </Link>
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge tabIndex={0} className={`tabular-nums ${focusRing}`}>
                {`${repo.activeFlows} active`}
              </Badge>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {REPO_CARD_COPY.activeFlowsTooltip}
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge tabIndex={0} className={`tabular-nums text-muted-foreground ${focusRing}`}>
                {`${repo.openTickets} open`}
              </Badge>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {REPO_CARD_COPY.openTicketsTooltip}
            </TooltipContent>
          </Tooltip>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {ATTENTION_REASON_ORDER.map((reason) => {
            const count = attentionCounts.get(reason) ?? 0;
            if (count === 0) return null;
            const meta = ATTENTION_REASONS[reason];
            return (
              <Tooltip key={reason}>
                <TooltipTrigger asChild>
                  <span
                    tabIndex={0}
                    className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium tabular-nums ${toneClasses[meta.tone]} ${focusRing}`}
                  >
                    <span aria-hidden="true">{meta.symbol}</span>
                    <span>{meta.label}</span>
                    <span>{count}</span>
                  </span>
                </TooltipTrigger>
                <TooltipContent className="max-w-xs">{meta.tooltip}</TooltipContent>
              </Tooltip>
            );
          })}
        </div>
      </div>

      <div className="grid gap-3 md:grid-cols-[minmax(0,2fr)_minmax(14rem,1fr)] md:items-end">
        <div className="space-y-1">
          <span className="text-xs font-medium text-muted-foreground">
            {REPO_CARD_COPY.miniPipelineLabel}
          </span>
          {segments.length === 0 ? (
            <p className="text-xs text-muted-foreground">{REPO_CARD_COPY.noActiveFlows}</p>
          ) : (
            <div
              role="list"
              aria-label={`${repo.repository} ${REPO_CARD_COPY.miniPipelineLabel}`}
              className="flex w-full flex-wrap gap-1 rounded-md border border-border bg-background p-1 sm:flex-nowrap"
            >
              {segments.map(({ stage, count }) => {
                const accent = stageSegmentAccents[stage] ?? "border-t-muted-foreground";
                return (
                  <Tooltip key={stage}>
                    <TooltipTrigger asChild>
                      <span
                        role="listitem"
                        tabIndex={0}
                        data-stage={stage}
                        style={{ flexGrow: count, flexBasis: 0 }}
                        className={`inline-flex min-w-[4.5rem] items-center justify-center truncate rounded border border-t-4 border-border bg-card px-2 py-1 text-xs font-medium tabular-nums text-card-foreground ${accent} ${focusRing}`}
                      >
                        {`${stage} ${count}`}
                      </span>
                    </TooltipTrigger>
                    <TooltipContent className="max-w-xs">{stageTooltip(stage, count)}</TooltipContent>
                  </Tooltip>
                );
              })}
            </div>
          )}
        </div>

        <div className="space-y-1">
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="font-medium text-muted-foreground">
              {REPO_CARD_COPY.ticketProgressLabel}
            </span>
            <span className="font-medium tabular-nums text-foreground">
              <span>{`${closed} / ${total}`}</span>
              <span className="ml-1.5 text-muted-foreground">{`${percent}%`}</span>
            </span>
          </div>
          <Tooltip>
            <TooltipTrigger asChild>
              <div
                role="progressbar"
                tabIndex={0}
                aria-label={`${repo.repository} ${REPO_CARD_COPY.ticketProgressLabel}`}
                aria-valuemin={0}
                aria-valuemax={total}
                aria-valuenow={closed}
                className={`h-2.5 w-full overflow-hidden rounded-full bg-muted ${focusRing}`}
              >
                <div
                  className="h-full rounded-full bg-[var(--diagram-frontier)] transition-all"
                  style={{ width: `${percent}%` }}
                />
              </div>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {REPO_CARD_COPY.ticketProgressTooltip}
            </TooltipContent>
          </Tooltip>
        </div>
      </div>
    </Card>
  );
});
