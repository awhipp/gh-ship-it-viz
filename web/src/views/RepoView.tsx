import { memo, useId, useMemo } from "react";
import { Link, useParams } from "react-router";
import { isNotFound } from "../api/client";
import { useRepo } from "../api/repo";
import type { FlowCard, StageGroup } from "../api/types";
import { Banner } from "../components/Banner";
import { FilterBar } from "../components/FilterBar";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import {
  FLOW_BADGES,
  REPO_BOARD_COPY,
  STAGE_ORDER,
  stageDescription,
  stageTooltip,
  type AttentionTone,
} from "../copy";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { NotFoundView } from "./NotFoundView";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { RepoSkeleton } from "./RepoSkeleton";
import { groupHeading } from "./format";
import { useFlowFilters } from "./useFlowFilters";

const focusRing =
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background";

const badgeToneClasses: Record<AttentionTone, string> = {
  warning: "border-warning-border bg-warning text-warning-foreground",
  info: "border-info-border bg-info text-info-foreground",
  muted: "border-border bg-muted text-muted-foreground",
};

const stageColumnAccents: Record<string, string> = {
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

const OPTIONAL_STAGES: ReadonlySet<string> = new Set(["Loading", "Unknown"]);

const EMPTY_STAGE_GROUPS: Record<string, StageGroup> = Object.fromEntries(
  STAGE_ORDER.map((stage) => [stage, { stage, flows: [] }]),
);

function matchesQuery(value: string, needle: string): boolean {
  return value.toLowerCase().includes(needle);
}

export function RepoView() {
  const { owner = "", repo = "" } = useParams();
  const repository = `${owner}/${repo}`;
  const { data, error } = useRepo(owner, repo);
  const filters = useFlowFilters({ includeRepo: false });

  const { columns, totalMatching } = useMemo(() => {
    const groups = data?.groups ?? [];
    const byStage = new Map<string, StageGroup>();
    for (const group of groups) {
      byStage.set(group.stage, group);
    }

    const needle = filters.q.toLowerCase();
    const repoMatches = needle !== "" && matchesQuery(repository, needle);
    const built: StageGroup[] = [];
    let matchingCount = 0;

    for (const stage of STAGE_ORDER) {
      const source = byStage.get(stage);
      const hasUnfilteredFlows = source !== undefined && source.flows.length > 0;
      if (OPTIONAL_STAGES.has(stage) && !hasUnfilteredFlows && filters.stage !== stage) {
        continue;
      }

      let columnGroup: StageGroup;
      if (!source || source.flows.length === 0) {
        columnGroup = EMPTY_STAGE_GROUPS[stage];
      } else if (filters.stage && filters.stage !== stage) {
        columnGroup = EMPTY_STAGE_GROUPS[stage];
      } else if (!needle || repoMatches) {
        columnGroup = source;
      } else {
        const filtered = source.flows.filter((flow) => matchesQuery(flow.slug, needle));
        if (filtered.length === source.flows.length) {
          columnGroup = source;
        } else if (filtered.length === 0) {
          columnGroup = EMPTY_STAGE_GROUPS[stage];
        } else {
          columnGroup = { stage, flows: filtered };
        }
      }

      matchingCount += columnGroup.flows.length;
      built.push(columnGroup);
    }

    return { columns: built, totalMatching: matchingCount };
  }, [data?.groups, filters.q, filters.stage, repository]);

  if (error && isNotFound(error)) return <NotFoundView name={repository} />;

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
        <RepoSkeleton />
      </>
    );
  }

  const mergedLocked = filters.stage === "Merged/Closed";
  const mergedCollapsed = filters.hideMerged && !mergedLocked;

  return (
    <div className="space-y-4">
      {notices}
      {progressBar}
      <FilterBar
        q={filters.q}
        stage={filters.stage}
        hideMerged={filters.hideMerged}
        onQueryChange={filters.setQuery}
        onStageChange={filters.setStage}
        onHideMergedChange={filters.setHideMerged}
      />
      {data.groups.length === 0 ? (
        <p className="text-muted-foreground">{REPO_BOARD_COPY.emptyFlows}</p>
      ) : totalMatching === 0 ? (
        <Card className="p-4 text-sm text-muted-foreground">{REPO_BOARD_COPY.emptyMatching}</Card>
      ) : (
        <div
          aria-label={REPO_BOARD_COPY.boardLabel}
          data-board-layout="kanban"
          className="flex flex-col gap-3 lg:flex-row lg:items-start lg:overflow-x-auto lg:pb-2"
        >
          {columns.map((group) => {
            const isMerged = group.stage === "Merged/Closed";
            return (
              <StageColumn
                key={group.stage}
                group={group}
                repository={repository}
                collapsed={isMerged ? mergedCollapsed : false}
                toggleLocked={isMerged ? mergedLocked : false}
                onSetHideMerged={isMerged ? filters.setHideMerged : undefined}
              />
            );
          })}
        </div>
      )}
    </div>
  );
}

const StageColumn = memo(function StageColumn({
  group,
  repository,
  collapsed,
  toggleLocked,
  onSetHideMerged,
}: {
  group: StageGroup;
  repository: string;
  collapsed: boolean;
  toggleLocked: boolean;
  onSetHideMerged?: (hide: boolean) => void;
}) {
  const panelId = useId();
  const isMerged = group.stage === "Merged/Closed";
  const loading = group.stage === "Loading";
  const isEmpty = group.flows.length === 0;
  const accent = stageColumnAccents[group.stage] ?? "border-t-muted-foreground";

  const widthClass = isEmpty
    ? isMerged
      ? "opacity-80 lg:w-44 lg:shrink-0"
      : "opacity-75 lg:w-32 lg:shrink-0"
    : collapsed
      ? "lg:w-48 lg:shrink-0"
      : "lg:min-w-[16rem] lg:flex-1";

  const surfaceClass = isEmpty ? "bg-muted/40" : "bg-card";
  const toggleLabel = toggleLocked
    ? REPO_BOARD_COPY.mergedShownLabel
    : collapsed
      ? REPO_BOARD_COPY.mergedShowLabel
      : REPO_BOARD_COPY.mergedHideLabel;
  const toggleAriaLabel = toggleLocked
    ? `${REPO_BOARD_COPY.mergedShownLabel} Merged/Closed flows (locked while filtered to Merged/Closed)`
    : `${toggleLabel} Merged/Closed flows`;

  return (
    <section
      data-stage={group.stage}
      data-empty={isEmpty ? "true" : "false"}
      data-collapsed={collapsed ? "true" : "false"}
      className={`flex flex-col gap-3 rounded-lg border border-t-4 border-border p-3 ${accent} ${surfaceClass} ${widthClass}`}
    >
      <div className="flex items-center justify-between gap-2">
        <Tooltip>
          <TooltipTrigger asChild>
            <h2
              tabIndex={0}
              className={`flex min-w-0 items-center gap-2 rounded text-sm font-semibold ${focusRing}`}
            >
              <span className="sr-only">{groupHeading(group)}</span>
              <span aria-hidden="true" className="truncate">
                {group.stage}
              </span>
              <Badge aria-hidden="true" className="shrink-0 tabular-nums text-muted-foreground">
                {group.flows.length}
              </Badge>
            </h2>
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">
            {stageTooltip(group.stage, group.flows.length)}
          </TooltipContent>
        </Tooltip>

        {isMerged && onSetHideMerged && (
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-expanded={!collapsed}
                aria-controls={panelId}
                aria-disabled={toggleLocked || undefined}
                aria-label={toggleAriaLabel}
                onClick={() => {
                  if (!toggleLocked) {
                    onSetHideMerged(!collapsed);
                  }
                }}
                className={`inline-flex shrink-0 items-center gap-1 rounded-md border border-border bg-background px-2 py-0.5 text-xs font-medium text-foreground ${
                  toggleLocked ? "cursor-not-allowed opacity-70" : "hover:bg-muted"
                } ${focusRing}`}
              >
                <span aria-hidden="true">{collapsed ? "▸" : "▾"}</span>
                <span>{toggleLabel}</span>
              </button>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {toggleLocked
                ? REPO_BOARD_COPY.mergedLockedTooltip
                : REPO_BOARD_COPY.mergedToggleTooltip}
            </TooltipContent>
          </Tooltip>
        )}
      </div>

      {!collapsed && (
        <div id={panelId} className="space-y-2.5">
          {isEmpty ? (
            <p className="text-xs text-muted-foreground">{REPO_BOARD_COPY.emptyColumnLabel}</p>
          ) : (
            group.flows.map((flow) => (
              <FlowCardItem
                key={flow.slug}
                flow={flow}
                groupStage={group.stage}
                repository={repository}
                loading={loading}
              />
            ))
          )}
        </div>
      )}
    </section>
  );
});

function FlowCardItem({
  flow,
  groupStage,
  repository,
  loading,
}: {
  flow: FlowCard;
  groupStage: string;
  repository: string;
  loading: boolean;
}) {
  const hasOpenPrBadge = flow.badges.some((badge) => badge.text === "open PR");
  const showSyntheticOpenPr = !hasOpenPrBadge && flow.openPullRequest;
  const hasChips = flow.badges.length > 0 || showSyntheticOpenPr || flow.blockedTickets > 0;

  const counts = flow.ticketCounts;
  const closed = counts?.closed ?? 0;
  const total = counts ? counts.closed + counts.open : 0;
  const percent = total > 0 ? Math.round((closed / total) * 100) : 0;

  return (
    <Card className="space-y-2.5 bg-background p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Link
          to={`/repos/${repository}/flows/${flow.slug}`}
          className={`rounded font-medium underline ${focusRing}`}
        >
          {flow.slug}
        </Link>
        {!loading && flow.refreshing && (
          <Tooltip>
            <TooltipTrigger asChild>
              <span
                tabIndex={0}
                data-variant="muted"
                className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium ${badgeToneClasses.muted} ${focusRing}`}
              >
                <span aria-hidden="true">↻</span>
                <span>{REPO_BOARD_COPY.refreshingLabel}</span>
              </span>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {REPO_BOARD_COPY.refreshingTooltip}
            </TooltipContent>
          </Tooltip>
        )}
      </div>

      <p className="text-xs text-muted-foreground">
        {loading ? REPO_BOARD_COPY.loadingFlowDetails : stageDescription(flow.stage ?? groupStage)}
      </p>

      {hasChips && (
        <div className="flex flex-wrap items-center gap-1.5">
          {flow.badges.map((badge, index) => (
            <FlowBadgeChip key={`${badge.text}-${index}`} text={badge.text} url={badge.url} />
          ))}
          {showSyntheticOpenPr && <FlowBadgeChip text="open PR" />}
          {flow.blockedTickets > 0 && (
            <Tooltip>
              <TooltipTrigger asChild>
                <span
                  tabIndex={0}
                  data-variant="warning"
                  className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium tabular-nums ${badgeToneClasses.warning} ${focusRing}`}
                >
                  <span aria-hidden="true">⊘</span>
                  <span>{`${flow.blockedTickets} blocked`}</span>
                </span>
              </TooltipTrigger>
              <TooltipContent className="max-w-xs">{REPO_BOARD_COPY.blockedTooltip}</TooltipContent>
            </Tooltip>
          )}
        </div>
      )}

      {counts !== null && (
        <div className="space-y-1">
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="font-medium tabular-nums text-foreground">
              {`${closed}/${total} tickets done`}
            </span>
            <span className="tabular-nums text-muted-foreground">{`${percent}%`}</span>
          </div>
          <Tooltip>
            <TooltipTrigger asChild>
              <div
                role="progressbar"
                tabIndex={0}
                aria-label={`${flow.slug} ticket progress`}
                aria-valuemin={0}
                aria-valuemax={total}
                aria-valuenow={closed}
                className={`h-2 w-full overflow-hidden rounded-full bg-muted ${focusRing}`}
              >
                <div
                  className="h-full rounded-full bg-[var(--diagram-frontier)] transition-all"
                  style={{ width: `${percent}%` }}
                />
              </div>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {REPO_BOARD_COPY.ticketProgressTooltip}
            </TooltipContent>
          </Tooltip>
        </div>
      )}

      {flow.readError && (
        <Banner
          variant="warning"
          role="alert"
          className="flex items-start gap-1.5 px-2.5 py-2 text-xs"
        >
          <span aria-hidden="true" className="shrink-0 font-bold">
            !
          </span>
          <span className="min-w-0 break-words">
            <span className="font-semibold">{`${REPO_BOARD_COPY.readErrorLabel}: `}</span>
            <span>{flow.readError}</span>
          </span>
        </Banner>
      )}
    </Card>
  );
}

function FlowBadgeChip({ text, url }: { text: string; url?: string }) {
  const meta = FLOW_BADGES[text];
  if (!meta) {
    return <Badge>{text}</Badge>;
  }

  const trimmedUrl = url?.trim();
  if (text === "open PR" && trimmedUrl) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <a
            href={trimmedUrl}
            target="_blank"
            rel="noopener noreferrer"
            data-variant={meta.tone}
            className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium underline ${badgeToneClasses[meta.tone]} ${focusRing}`}
          >
            <span aria-hidden="true">{meta.symbol}</span>
            <span>{text}</span>
            <span aria-hidden="true">↗</span>
          </a>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">{meta.tooltip}</TooltipContent>
      </Tooltip>
    );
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
