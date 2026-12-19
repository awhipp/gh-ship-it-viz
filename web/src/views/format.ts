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

export function relativeAge(iso: string | null, nowMs: number): string {
  if (!iso) return "";
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return "";
  const elapsedSeconds = Math.max(0, Math.floor((nowMs - ms) / 1000));
  if (elapsedSeconds < 60) {
    return `${elapsedSeconds}s ago`;
  }
  const elapsedMinutes = Math.floor(elapsedSeconds / 60);
  if (elapsedMinutes < 60) {
    return `${elapsedMinutes}m ago`;
  }
  const elapsedHours = Math.floor(elapsedMinutes / 60);
  return `${elapsedHours}h ago`;
}
