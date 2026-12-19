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

export interface Overview extends Envelope {
  state: "pending" | "ready";
  intervalSeconds: number;
  owners: string[];
  totals: Totals;
  repositories: RepoSummary[];
}

export interface FlowCard {
  slug: string;
  badges: { text: string }[];
  readError: string;
  refreshing: boolean;
}

export interface StageGroup {
  stage: string;
  flows: FlowCard[];
}

export interface RepoDocument extends Envelope {
  state: "pending" | "ready";
  repository: string;
  groups: StageGroup[];
}

export interface Blocker {
  number: number;
  title: string;
  url: string;
  state: string;
}

export interface Issue {
  number: number;
  title: string;
  state: string;
  kind: string;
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

export interface GraphNode {
  number: number;
  title: string;
  url: string;
  state: string;
  mark?: string;
  frontier: boolean;
  external: boolean;
}

export interface GraphEdge {
  from: number;
  to: number;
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
  readError: string;
  refreshing: boolean;
  totals: FlowTotals;
  graph: Graph;
  issues: Issue[];
}
