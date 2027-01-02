import type { AttentionReason, GraphNodeKind, Issue } from "./api/types";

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
  upNext: {
    label: "Up next",
    tooltip: TERM_TOOLTIPS.upNext,
  },
  openBlockers: {
    label: "Open blockers",
    tooltip: "Distinct open issues blocking open tickets in this flow.",
  },
} as const;

export const STEPPER_STAGES = STAGE_ORDER.filter(
  (stage): stage is Exclude<PipelineStage, "Loading" | "Unknown"> =>
    stage !== "Loading" && stage !== "Unknown",
);

export interface IssueGroupDef {
  id: "planning" | "spec" | "tickets" | "bugs";
  heading: "Planning" | "Spec" | "Tickets" | "Bugs";
  kinds: readonly string[];
}

export const ISSUE_GROUPS: readonly IssueGroupDef[] = [
  { id: "planning", heading: "Planning", kinds: ["map", "decision"] },
  { id: "spec", heading: "Spec", kinds: ["spec"] },
  { id: "tickets", heading: "Tickets", kinds: ["ticket"] },
  { id: "bugs", heading: "Bugs", kinds: ["bug"] },
];

export const NODE_KIND_LABELS: Record<GraphNodeKind, string> = {
  map: "Map",
  decision: "Decision",
  spec: "Spec",
  ticket: "Ticket",
  bug: "Bug",
  pr: "Pull request",
  external: "External",
};

export const FLOW_VIEW_COPY = {
  noStageSet: "No current stage is set.",
  emptyIssues: "No issues in this flow.",
  emptyOpenIssues: "No open issues in this flow.",
  openOnlyLabel: "Open only",
  stepperLabel: "Flow stage",
  ticketProgressLabel: "Ticket progress",
  branchLabel: "Branch",
} as const;

export interface DiagramLegendStatusItem {
  status: StatusChipKey;
  label: string;
  description: string;
}

export const DIAGRAM_LEGEND = {
  heading: "Legend",
  statusesHeading: "Node statuses",
  markersHeading: "Cards and edges",
  statuses: [
    { status: "done", label: "Done", description: "closed item" },
    { status: "blocked", label: "Blocked", description: "open blocker" },
    { status: "ready", label: "Ready", description: "unblocked ticket or bug" },
    { status: "validated", label: "Validated", description: "passed validation" },
    { status: "reviewed", label: "Reviewed", description: "passed review" },
    { status: "open", label: "Open", description: "open item or pull request" },
    { status: "merged", label: "Merged", description: "merged pull request" },
    { status: "closed", label: "Closed", description: "closed unmerged pull request" },
  ] as readonly DiagramLegendStatusItem[],
  frontier: {
    tag: "Up next",
    label: "Frontier item (accent ring)",
  },
  external: {
    label: "External blocker (dashed card)",
  },
  blocksEdge: {
    label: "Blocks edge (solid)",
  },
  processEdge: {
    label: "Process edge (dashed)",
  },
} as const;

export const DETAIL_SHEET_COPY = {
  closeLabel: "Close details",
  labelsHeading: "Labels",
  noLabels: "No labels",
  blockedByHeading: "Blocked by",
  blockingHeading: "Blocking",
  none: "None",
  openOnGitHub: "Open on GitHub",
  dialogLabel: (number: number, title: string) => `Details for #${number} ${title}`,
} as const;

const TITLE_PREFIX_RE = /^\[[^\]\s]+\]\s+(?:map|decision(?:\s+ticket)?|spec|ticket|bug):\s*/i;

export function stripTitlePrefix(title: string): string {
  const trimmed = title.trim();
  const stripped = trimmed.replace(TITLE_PREFIX_RE, "").trim();
  return stripped || trimmed;
}

export interface FormattedLabelChip {
  text: string;
  isShipIt: boolean;
}

export function formatLabelChip(label: string): FormattedLabelChip {
  if (label.startsWith("ship-it:")) {
    return { text: label.slice("ship-it:".length), isShipIt: true };
  }
  return { text: label, isShipIt: false };
}

export type IssueMark = "open" | "closed" | "validated" | "reviewed" | "blocked";

export function deriveIssueMark(issue: Pick<Issue, "state" | "labels" | "blockers">): IssueMark {
  if (issue.state.toUpperCase() === "CLOSED") return "closed";
  if (issue.blockers.some((blocker) => blocker.state.toUpperCase() === "OPEN")) return "blocked";
  if (issue.labels.includes("ship-it:reviewed")) return "reviewed";
  if (issue.labels.includes("ship-it:validated")) return "validated";
  return "open";
}

export type StatusChipKey =
  | "merged"
  | "closed"
  | "done"
  | "blocked"
  | "reviewed"
  | "validated"
  | "ready"
  | "open";

export interface StatusChipInput {
  kind?: string;
  state: string;
  mark?: string;
  external?: boolean;
  stale?: boolean;
}

export interface StatusChipMeta {
  status: StatusChipKey;
  label: string;
  stale: boolean;
}

export function statusChipMeta({
  kind,
  state,
  mark,
  external = false,
  stale = false,
}: StatusChipInput): StatusChipMeta {
  const upperState = state.toUpperCase();
  if (kind === "pr") {
    const prMark =
      mark ?? (upperState === "MERGED" ? "merged" : upperState === "CLOSED" ? "closed" : "open");
    if (prMark === "merged") return { status: "merged", label: "Merged", stale: false };
    if (prMark === "closed") return { status: "closed", label: "Closed", stale: false };
    return { status: "open", label: "Open", stale };
  }
  if (external && !mark) {
    return upperState === "CLOSED"
      ? { status: "done", label: "Done", stale: false }
      : { status: "open", label: "Open", stale: false };
  }
  const effectiveMark = mark ?? (upperState === "CLOSED" ? "closed" : "open");
  switch (effectiveMark) {
    case "closed":
      return { status: "done", label: "Done", stale: false };
    case "blocked":
      return { status: "blocked", label: "Blocked", stale: false };
    case "reviewed":
      return { status: "reviewed", label: "Reviewed", stale: false };
    case "validated":
      return { status: "validated", label: "Validated", stale: false };
    default:
      if (kind === "ticket" || kind === "bug") {
        return { status: "ready", label: "Ready", stale: false };
      }
      return { status: "open", label: "Open", stale: false };
  }
}

export interface UpNextDisplay {
  text: string;
  fullTitle: string;
}

export function upNextText(
  frontierNumber: number | null,
  issues: readonly Pick<Issue, "number" | "title">[],
): UpNextDisplay | null {
  if (frontierNumber === null) return null;
  const match = issues.find((issue) => issue.number === frontierNumber);
  if (!match) {
    const text = `Up next: #${frontierNumber}`;
    return { text, fullTitle: text };
  }
  const stripped = stripTitlePrefix(match.title);
  return {
    text: stripped ? `Up next: #${frontierNumber} ${stripped}` : `Up next: #${frontierNumber}`,
    fullTitle: match.title,
  };
}
