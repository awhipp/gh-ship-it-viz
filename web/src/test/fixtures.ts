import type { Overview, RepoDocument } from "../api/types";

export function repoFixture(overrides: Partial<RepoDocument> = {}): RepoDocument {
  return {
    state: "ready",
    repository: "acme/widgets",
    groups: [
      {
        stage: "Implement",
        flows: [{ slug: "alpha", badges: [{ text: "PR open" }], readError: "" }],
      },
      {
        stage: "Review",
        flows: [{ slug: "beta", badges: [], readError: "gh: rate limited" }],
      },
    ],
    ...overrides,
  };
}

export function overviewFixture(overrides: Partial<Overview> = {}): Overview {
  return {
    state: "ready",
    intervalSeconds: 30,
    pollCompletedAt: "2026-12-18T10:00:00Z",
    nextPollAt: "2026-12-18T10:00:30Z",
    totals: {
      repos: 1,
      activeFlows: 2,
      openTickets: 5,
      blockedTickets: 1,
      awaitingHumanGate: 0,
      flowsByStage: { Plan: 1, Implement: 1 },
    },
    repositories: [
      {
        repository: "acme/widgets",
        activeFlows: 2,
        openTickets: 5,
        blockedTickets: 1,
        awaitingHumanGate: 0,
        flowsByStage: { Plan: 1, Implement: 1 },
      },
    ],
    ...overrides,
  };
}
