import type { AttentionReason } from "./api/types";

export const STAGE_ORDER = [
  "Plan",
  "Spec",
  "Tickets",
  "Implement",
  "Review",
  "Awaiting merge",
  "Merged/Closed",
  "Loading",
  "Unknown",
] as const;

export type PipelineStage = (typeof STAGE_ORDER)[number];

export const ACTIVE_STAGES: readonly PipelineStage[] = STAGE_ORDER.filter(
  (stage) => stage !== "Merged/Closed",
);

export const STAGE_DESCRIPTIONS: Record<PipelineStage, string> = {
  Plan: "Shaping the idea or open map before writing a specification.",
  Spec: "Drafting, reviewing, or revising the feature specification.",
  Tickets: "Breaking the spec into validated build tickets and resolving bugs.",
  Implement: "Building and reviewing open tickets.",
  Review: "All tickets are closed; waiting for final review or pull request close-out.",
  "Awaiting merge": "Pull request is open and waiting for your merge decision.",
  "Merged/Closed": "Work is merged or closed.",
  Loading: "Fetching initial flow details from GitHub.",
  Unknown: "Stage could not be determined from the available data.",
};

export function stageDescription(stage: string): string {
  return (STAGE_DESCRIPTIONS as Record<string, string>)[stage] ?? STAGE_DESCRIPTIONS.Unknown;
}

export function stageTooltip(stage: string, count: number): string {
  return `${stage} (${count}) — ${stageDescription(stage)}`;
}

export const TERM_TOOLTIPS = {
  waitingOnYou: "Flows with an open pull request waiting for you to review and merge.",
  blocked: "Open tickets waiting on another open issue before work can finish.",
  upNext: "The next unblocked open ticket ready to work on.",
} as const;

export const OVERVIEW_TILES = {
  activeFlows: {
    label: "Active flows",
    tooltip: "Flows not yet merged or closed across all repositories.",
  },
  waitingOnYou: {
    label: "Waiting on you",
    tooltip: TERM_TOOLTIPS.waitingOnYou,
  },
  blockedTickets: {
    label: "Blocked tickets",
    tooltip: TERM_TOOLTIPS.blocked,
  },
  ticketsDone: {
    label: "Tickets done",
    tooltip: "Closed tickets out of all tickets across every flow, including merged or closed flows.",
  },
} as const;

export type AttentionTone = "warning" | "info" | "muted";

export interface AttentionReasonMeta {
  label: string;
  severity: number;
  tone: AttentionTone;
  symbol: string;
  tooltip: string;
}

export const ATTENTION_REASONS: Record<AttentionReason, AttentionReasonMeta> = {
  "awaiting-merge": {
    label: "Awaiting merge",
    severity: 0,
    tone: "info",
    symbol: "◎",
    tooltip: "Waiting on you: the pull request is open and ready for your merge decision.",
  },
  "read-error": {
    label: "Read error",
    severity: 1,
    tone: "warning",
    symbol: "!",
    tooltip: "GitHub data for this flow could not be loaded on the last poll.",
  },
  "pr-body-stale": {
    label: "PR body stale",
    severity: 2,
    tone: "warning",
    symbol: "↻",
    tooltip: "The open pull request description does not match the latest pushed commit.",
  },
  "changes-requested": {
    label: "Changes requested",
    severity: 3,
    tone: "warning",
    symbol: "↺",
    tooltip: "The open spec has changes requested and needs updates before work continues.",
  },
  blocked: {
    label: "Blocked",
    severity: 4,
    tone: "warning",
    symbol: "⊘",
    tooltip: TERM_TOOLTIPS.blocked,
  },
  "close-out-pending": {
    label: "Close-out pending",
    severity: 5,
    tone: "info",
    symbol: "…",
    tooltip: "All tickets are reviewed and closed, waiting for a pull request to be opened.",
  },
};

export const ATTENTION_REASON_ORDER: readonly AttentionReason[] = (
  Object.keys(ATTENTION_REASONS) as AttentionReason[]
).sort((a, b) => ATTENTION_REASONS[a].severity - ATTENTION_REASONS[b].severity);

export const FILTER_BAR = {
  label: "Flow filters",
  searchLabel: "Search",
  searchPlaceholder: "Search repo or flow (/)",
  searchTooltip: "Match repository name or flow slug (case-insensitive). Press / to focus.",
  stageLabel: "Stage",
  stageAllOption: "All stages",
  stageTooltip: "Filter by pipeline stage. Selecting Merged/Closed overrides hiding.",
  repoLabel: "Repository",
  repoAllOption: "All repositories",
  repoTooltip: "Filter overview rows and repository cards to one repository.",
  hideMergedLabel: "Hide merged/closed",
  hideMergedTooltip: "Hide merged or closed flows. Selecting Merged/Closed in Stage overrides this toggle.",
} as const;

export const REPO_CARD_COPY = {
  miniPipelineLabel: "Flows by stage",
  noActiveFlows: "No active flows",
  ticketProgressLabel: "Tickets done",
  ticketProgressTooltip:
    "Closed tickets out of all tickets in this repository, including merged or closed flows.",
  inactiveHeading: "Inactive",
  inactiveToggleTooltip: "Show or hide repositories containing only merged or closed flows.",
  emptyActiveRepos: "No active repositories.",
  emptyMatchingRepos: "No matching repositories.",
  emptyAttentionAll: "Nothing needs attention right now.",
  emptyAttentionStage: "No flows need attention in this stage.",
  emptyAttentionFiltered: "No flows need attention for the current filters.",
  attentionCountTooltip:
    "Attention items matching the current filters. A flow appears once per reason.",
  activeFlowsTooltip: "Flows in this repository, excluding Merged/Closed flows.",
  openTicketsTooltip: "Open tickets in this repository, including Merged/Closed flows.",
} as const;

export interface FlowBadgeMeta {
  tone: AttentionTone;
  symbol: string;
  tooltip: string;
}

export const FLOW_BADGES: Record<string, FlowBadgeMeta> = {
  "open PR": {
    tone: "info",
    symbol: "◎",
    tooltip: "An open pull request is attached to this flow.",
  },
  "PR body stale": {
    tone: "warning",
    symbol: "↻",
    tooltip: ATTENTION_REASONS["pr-body-stale"].tooltip,
  },
  "closed unmerged": {
    tone: "muted",
    symbol: "⊘",
    tooltip: "The pull request was closed without merging.",
  },
  "close-out pending": {
    tone: "warning",
    symbol: "…",
    tooltip: ATTENTION_REASONS["close-out-pending"].tooltip,
  },
};

export const REPO_BOARD_COPY = {
  boardLabel: "Repository stage board",
  emptyFlows: "No ship-it flows found.",
  emptyMatching: "No matching flows.",
  emptyColumnLabel: "No flows",
  loadingFlowDetails: "Loading flow details...",
  refreshingLabel: "refreshing",
  refreshingTooltip: "Re-reading flow details from GitHub in the background.",
  readErrorLabel: "Read error",
  ticketProgressTooltip: "Closed tickets out of all tickets in this flow.",
  blockedTooltip: TERM_TOOLTIPS.blocked,
  mergedShowLabel: "Show",
  mergedHideLabel: "Hide",
  mergedShownLabel: "Shown",
  mergedToggleTooltip: "Show or hide merged or closed flows.",
  mergedLockedTooltip: "Showing merged or closed flows while Stage is set to Merged/Closed.",
} as const;

export const FLOW_COUNTERS = {
  open: {
    label: "Open",
    tooltip: "Open tickets currently tracked in this flow.",
  },
  closed: {
    label: "Closed",
    tooltip: "Closed tickets completed in this flow.",
  },
  openValidated: {
    label: "Open validated",
    tooltip: "Open tickets in this flow marked as validated.",
  },
  currentStage: {
    label: "Current stage",
    tooltip: "The derived pipeline stage for this flow.",
  },
  upNext: {
    label: "Up next",
    tooltip: TERM_TOOLTIPS.upNext,
  },
  openBlockers: {
    label: "Open blockers",
    tooltip: "Distinct open issues blocking open tickets in this flow.",
  },
} as const;

export function currentStageTooltip(stage: string | null): string {
  if (!stage) {
    return `${FLOW_COUNTERS.currentStage.tooltip} No current stage is set.`;
  }
  return `${stage} — ${stageDescription(stage)}`;
}
