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

export interface Overview {
  state: "pending" | "ready";
  intervalSeconds: number;
  pollCompletedAt: string | null;
  nextPollAt: string | null;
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
