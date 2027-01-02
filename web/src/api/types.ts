export interface Counts {
  activeFlows: number;
  flowsByStage: Record<string, number>;
  openTickets: number;
  blockedTickets: number;
  awaitingHumanGate: number;
}

export interface RepoSummary extends Counts {
  repository: string;
}

export interface Totals extends Counts {
  repos: number;
}

export interface Drift {
  status: "current" | "changed" | "unavailable";
  pinnedVersion: string;
  latestVersion?: string;
}

export type ProgressPhase = "owners" | "discovery" | "reading" | "idle";

export interface Progress {
  phase: ProgressPhase;
  done: number;
  total: number;
}

export interface SnapshotEvent {
  version: number;
  progress: Progress;
  pollCompletedAt: string | null;
  nextPollAt: string | null;
  banner: string;
  bannerKind: string;
  paused: boolean;
}

export interface Envelope {
  version: number;
  progress: Progress;
  paused: boolean;
  source: "cache" | "live";
  cachedAt: string | null;
  pollCompletedAt: string | null;
  banner: string;
  bannerKind: string;
  nextPollAt: string | null;
  warnings: string[];
  drift: Drift;
}

export interface TicketCounts {
  closed: number;
  open: number;
  openValidated: number;
}

export type AttentionReason =
  | "awaiting-merge"
  | "read-error"
  | "pr-body-stale"
  | "changes-requested"
  | "blocked"
  | "close-out-pending";

export interface AttentionItem {
  repository: string;
  slug: string;
  reason: AttentionReason;
  detail: string;
  url: string;
}

export interface FlowCard {
  slug: string;
  stage: string | null;
  badges: { text: string; url?: string }[];
  ticketCounts: TicketCounts | null;
  blockedTickets: number;
  openPullRequest: boolean;
  readError: string;
  refreshing: boolean;
}

export interface FlowSummary extends FlowCard {
  repository: string;
  groupStage: string;
  pullRequestUrl?: string;
}

export interface Overview extends Envelope {
  state: "pending" | "ready";
  intervalSeconds: number;
  owners: string[];
  totals: Totals;
  repositories: RepoSummary[];
  attention: AttentionItem[];
  flows: FlowSummary[];
}

export interface StageGroup {
  stage: string;
  flows: FlowCard[];
}

export interface RepoTotals {
  flowsByStage: Record<string, number>;
  openTickets: number;
  closedTickets: number;
  blockedTickets: number;
  openPullRequests: number;
}

export interface RepoDocument extends Envelope {
  state: "pending" | "ready";
  repository: string;
  totals: RepoTotals;
  groups: StageGroup[];
}

export interface Blocker {
  number: number;
  title: string;
  url: string;
  state: string;
}

export interface PullRequest {
  number: number;
  state: string;
  url: string;
  stale: boolean;
}

export interface Issue {
  number: number;
  title: string;
  url: string;
  state: string;
  kind: string;
  labels: string[];
  blockers: Blocker[];
  frontier: boolean;
}

export interface FlowTotals {
  closed: number;
  open: number;
  openValidated: number;
  currentStage: string | null;
  frontierTicket: number | null;
  openBlockers: Blocker[];
}

export type GraphNodeKind =
  | "map"
  | "decision"
  | "spec"
  | "ticket"
  | "bug"
  | "pr"
  | "external";

export type GraphEdgeKind = "blocks" | "process";

export interface GraphNode {
  number: number;
  title: string;
  url: string;
  state: string;
  kind: GraphNodeKind;
  mark?: string;
  frontier: boolean;
  external: boolean;
  repo?: string;
}

export interface GraphEdge {
  from: number;
  to: number;
  kind: GraphEdgeKind;
}

export interface Graph {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export interface FlowDocument extends Envelope {
  state: "pending" | "ready";
  repository: string;
  slug: string;
  stage: string | null;
  badges: { text: string }[];
  branch: string;
  pullRequest: PullRequest | null;
  readError: string;
  refreshing: boolean;
  totals: FlowTotals;
  graph: Graph;
  issues: Issue[];
}
