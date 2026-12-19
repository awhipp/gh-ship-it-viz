import type { Progress } from "../api/types";
import { Card } from "../components/ui/card";

const phases = ["owners", "discovery", "reading"] as const;

export function shouldShowProgress(data?: {
  state: "pending" | "ready";
  pollCompletedAt: string | null;
  progress: Progress;
}): boolean {
  return !data || data.state === "pending" || (data.pollCompletedAt === null && data.progress.phase === "reading");
}

function stepLabel(phase: (typeof phases)[number], progress: Progress): string {
  if (phase === "reading" && (progress.phase === "reading" || progress.total > 0)) {
    return `reading ${progress.done} / ${progress.total}`;
  }
  return phase;
}

function progressPercent(progress: Progress): number {
  switch (progress.phase) {
    case "owners":
      return 15;
    case "discovery":
      return 33;
    case "reading":
      if (progress.total <= 0) return 33;
      return Math.min(100, Math.round((progress.done / progress.total) * 100));
    default:
      return 0;
  }
}

export function ProgressSteps({ progress }: { progress: Progress }) {
  const activeIndex = progress.phase === "idle" ? -1 : phases.indexOf(progress.phase);
  const isDeterminate = progress.phase === "reading" && progress.total > 0;
  const max = isDeterminate ? progress.total : 100;
  const value = isDeterminate ? Math.min(progress.done, progress.total) : progressPercent(progress);
  const width = `${progressPercent(progress)}%`;

  return (
    <Card className="mb-4 p-4" aria-live="polite">
      <ol className="mb-3 flex flex-wrap gap-4 text-sm">
        {phases.map((phase, idx) => {
          const active = idx === activeIndex;
          const done = activeIndex > idx;
          const textClass = active
            ? "font-medium text-foreground"
            : done
              ? "text-muted-foreground"
              : "text-muted-foreground/70";
          const dotClass = active
            ? "bg-primary animate-pulse"
            : done
              ? "bg-primary"
              : "bg-muted-foreground/40";
          return (
            <li
              key={phase}
              aria-current={active ? "step" : undefined}
              data-status={active ? "active" : done ? "done" : "pending"}
              className={`inline-flex items-center gap-2 ${textClass}`}
            >
              <span className={`inline-block h-2 w-2 rounded-full ${dotClass}`} aria-hidden="true" />
              <span>{stepLabel(phase, progress)}</span>
            </li>
          );
        })}
      </ol>
      <div
        role="progressbar"
        aria-label="Cold-start progress"
        aria-valuemin={0}
        aria-valuemax={max}
        aria-valuenow={value}
        className="h-2 w-full overflow-hidden rounded-full bg-muted"
      >
        <div
          className={`h-full rounded-full bg-primary transition-all duration-300 ${isDeterminate ? "" : "animate-pulse"}`}
          style={{ width }}
        />
      </div>
    </Card>
  );
}
