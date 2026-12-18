const stageOrder = ["Plan", "Spec", "Tickets", "Implement", "Review", "Awaiting merge", "Merged/Closed", "Unknown"];

export function stageNames(byStage: Record<string, number>): string[] {
  return stageOrder.filter((stage) => byStage[stage] > 0);
}

export function stageText(byStage: Record<string, number>): string {
  return stageNames(byStage)
    .map((stage) => `${stage} ${byStage[stage]}`)
    .join(", ") || "none";
}
