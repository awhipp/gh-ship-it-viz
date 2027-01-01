import { statusChipMeta, type StatusChipInput, type StatusChipKey } from "../copy";

export interface FlowStatusChipProps extends StatusChipInput {
  className?: string;
}

const statusToneClasses: Record<StatusChipKey, string> = {
  done: "border-border bg-muted text-muted-foreground",
  merged: "border-info-border bg-info text-info-foreground",
  closed: "border-border bg-muted text-muted-foreground",
  blocked: "border-[var(--diagram-blocked)] bg-background text-[var(--diagram-blocked)]",
  reviewed: "border-warning-border bg-warning text-warning-foreground",
  validated: "border-info-border bg-info text-info-foreground",
  ready: "border-[var(--diagram-frontier)] bg-background text-[var(--diagram-frontier)]",
  open: "border-border bg-background text-foreground",
};

function StatusIcon({ status }: { status: StatusChipKey }) {
  switch (status) {
    case "done":
    case "merged":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.4" />
          <path d="M3.7 6.1L5.2 7.6L8.3 4.5" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case "closed":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.4" />
          <path d="M4.2 4.2L7.8 7.8M7.8 4.2L4.2 7.8" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      );
    case "blocked":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.4" />
          <path d="M3.5 6H8.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      );
    case "reviewed":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <path d="M6 1.5L10.5 6L6 10.5L1.5 6Z" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" />
          <circle cx="6" cy="6" r="1.2" fill="currentColor" />
        </svg>
      );
    case "validated":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.4" />
          <circle cx="6" cy="6" r="2" fill="currentColor" />
        </svg>
      );
    case "ready":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <path d="M4 2.8L9.2 6L4 9.2Z" stroke="currentColor" strokeWidth="1.3" strokeLinejoin="round" fill="currentColor" />
        </svg>
      );
    default:
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.4" />
        </svg>
      );
  }
}

export function FlowStatusChip({
  kind,
  state,
  mark,
  external,
  stale,
  className = "",
}: FlowStatusChipProps) {
  const meta = statusChipMeta({ kind, state, mark, external, stale });
  return (
    <span
      data-status={meta.status}
      className={`inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium leading-4 ${statusToneClasses[meta.status]} ${className}`}
    >
      <StatusIcon status={meta.status} />
      <span>{meta.label}</span>
      {meta.stale && (
        <span
          data-stale="true"
          className="ml-0.5 rounded-full border border-warning-border bg-warning px-1.5 py-0 text-[11px] font-medium text-warning-foreground"
        >
          stale
        </span>
      )}
    </span>
  );
}
