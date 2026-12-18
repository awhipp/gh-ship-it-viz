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

export interface Overview {
  state: "pending" | "ready";
  intervalSeconds: number;
  pollCompletedAt: string | null;
  nextPollAt: string | null;
  banner: string;
  bannerKind: string;
  warnings: string[];
  drift: Drift;
  owners: string[];
  totals: Totals;
  repositories: RepoSummary[];
}

export interface FlowCard {
  slug: string;
  badges: { text: string }[];
  readError: string;
}

export interface StageGroup {
  stage: string;
  flows: FlowCard[];
}

export interface RepoDocument {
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

export interface FlowDocument {
  state: "pending" | "ready";
  repository: string;
  slug: string;
  stage: string | null;
  badges: { text: string }[];
  readError: string;
  totals: FlowTotals;
  graph: Graph;
  issues: Issue[];
}
