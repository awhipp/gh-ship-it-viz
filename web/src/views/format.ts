import type { Blocker, StageGroup } from "../api/types";

const stageOrder = ["Plan", "Spec", "Tickets", "Implement", "Review", "Awaiting merge", "Merged/Closed", "Loading", "Unknown"];

export function stageNames(byStage: Record<string, number>): string[] {
  return stageOrder.filter((stage) => byStage[stage] > 0);
}

export function stageText(byStage: Record<string, number>): string {
  return stageNames(byStage)
    .map((stage) => `${stage} ${byStage[stage]}`)
    .join(", ") || "none";
}

export function groupHeading(group: StageGroup): string {
  return `${group.stage} ${group.flows.length}`;
}

export function blockerText(blocker: Blocker): string {
  return `#${blocker.number} (${blocker.state.toLowerCase()})`;
}

export function clock(iso: string | null): string {
  return iso ? new Date(iso).toLocaleTimeString() : "-";
}
