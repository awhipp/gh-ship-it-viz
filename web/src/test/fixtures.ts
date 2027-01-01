import type { FlowDocument, Overview, RepoDocument } from "../api/types";

const envelope = {
  version: 1,
  progress: { phase: "idle" as const, done: 0, total: 0 },
  paused: false,
  source: "live" as const,
  cachedAt: null as string | null,
  pollCompletedAt: "2026-12-18T10:00:00Z" as string | null,
  banner: "",
  bannerKind: "",
  nextPollAt: null,
  warnings: [],
  drift: { status: "current" as const, pinnedVersion: "v1.0.0" },
};

export function repoFixture(overrides: Partial<RepoDocument> = {}): RepoDocument {
  return {
    ...envelope,
    state: "ready",
    repository: "acme/widgets",
    totals: {
      flowsByStage: { Implement: 1, Review: 1 },
      openTickets: 0,
      closedTickets: 0,
      blockedTickets: 0,
      openPullRequests: 1,
    },
    groups: [
      {
        stage: "Implement",
        flows: [
          {
            slug: "alpha",
            stage: "Implement",
            badges: [{ text: "PR open" }],
            ticketCounts: null,
            blockedTickets: 0,
            openPullRequest: true,
            readError: "",
            refreshing: false,
          },
        ],
      },
      {
        stage: "Review",
        flows: [
          {
            slug: "beta",
            stage: "Review",
            badges: [],
            ticketCounts: null,
            blockedTickets: 0,
            openPullRequest: false,
            readError: "gh: rate limited",
            refreshing: false,
          },
        ],
      },
    ],
    ...overrides,
  };
}

export function overviewFixture(overrides: Partial<Overview> = {}): Overview {
  return {
    state: "ready",
    intervalSeconds: 30,
    ...envelope,
    nextPollAt: "2026-12-18T10:00:30Z",
    owners: ["acme"],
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
    attention: [],
    flows: [],
    ...overrides,
  };
}

export function flowFixture(overrides: Partial<FlowDocument> = {}): FlowDocument {
  return {
    ...envelope,
    state: "ready",
    repository: "acme/widgets",
    slug: "alpha",
    stage: "Implement",
    badges: [],
    branch: "feat/alpha",
    pullRequest: null,
    readError: "",
    refreshing: false,
    totals: {
      closed: 1,
      open: 2,
      openValidated: 1,
      currentStage: "Implement",
      frontierTicket: 12,
      openBlockers: [],
    },
    graph: {
      nodes: [
        { number: 11, title: "Plan", url: "https://github.com/acme/widgets/issues/11", state: "CLOSED", kind: "ticket", mark: "closed", frontier: false, external: false },
        { number: 12, title: "Build", url: "https://github.com/acme/widgets/issues/12", state: "OPEN", kind: "ticket", mark: "blocked", frontier: true, external: false },
        { number: 7, title: "Gate", url: "https://github.com/acme/widgets/issues/7", state: "OPEN", kind: "external", frontier: false, external: true, repo: "otherorg/shared" },
      ],
      edges: [{ from: 7, to: 12, kind: "blocks" }],
    },
    issues: [
      {
        number: 11,
        title: "Plan",
        url: "https://github.com/acme/widgets/issues/11",
        state: "CLOSED",
        kind: "ticket",
        labels: ["ship-it:ticket", "ship-it:validated"],
        blockers: [],
        frontier: false,
      },
      {
        number: 12,
        title: "Build",
        url: "https://github.com/acme/widgets/issues/12",
        state: "OPEN",
        kind: "ticket",
        labels: ["ship-it:ticket"],
        blockers: [{ number: 7, title: "Gate", url: "", state: "OPEN" }],
        frontier: true,
      },
    ],
    ...overrides,
  };
}
