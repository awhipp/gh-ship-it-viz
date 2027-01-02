import type { Blocker, StageGroup } from "../api/types";
import { STAGE_ORDER } from "../copy";

export { stripTitlePrefix } from "../copy";

export function stageNames(byStage: Record<string, number>): string[] {
  return STAGE_ORDER.filter((stage) => byStage[stage] > 0);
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
