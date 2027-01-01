import { useEffect, useMemo, useRef } from "react";
import type { Graph, GraphNode, GraphNodeKind, Issue } from "../api/types";
import { DETAIL_SHEET_COPY, formatLabelChip, NODE_KIND_LABELS } from "../copy";
import { FlowStatusChip } from "./FlowStatusChip";

const focusRing =
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background";

export function KindIcon({ kind }: { kind: GraphNodeKind }) {
  switch (kind) {
    case "map":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="2.5" cy="6" r="1.4" stroke="currentColor" strokeWidth="1.2" />
          <circle cx="9.5" cy="3" r="1.4" stroke="currentColor" strokeWidth="1.2" />
          <circle cx="9.5" cy="9" r="1.4" stroke="currentColor" strokeWidth="1.2" />
          <path d="M3.8 5.4L8.2 3.6M3.8 6.6L8.2 8.4" stroke="currentColor" strokeWidth="1.2" />
        </svg>
      );
    case "decision":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <path d="M6 1.5L10.5 6L6 10.5L1.5 6Z" stroke="currentColor" strokeWidth="1.2" strokeLinejoin="round" />
        </svg>
      );
    case "spec":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <rect x="2" y="1.5" width="8" height="9" rx="1" stroke="currentColor" strokeWidth="1.2" />
          <path d="M4 4.5H8M4 6.5H8M4 8.5H6.5" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
        </svg>
      );
    case "bug":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <rect x="3.5" y="3.5" width="5" height="6" rx="2.5" stroke="currentColor" strokeWidth="1.2" />
          <path d="M4.5 3.5V2.3M7.5 3.5V2.3M1.8 6H3.5M8.5 6H10.2M2.2 8.5L3.7 7.8M9.8 8.5L8.3 7.8" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round" />
        </svg>
      );
    case "pr":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <circle cx="3" cy="3" r="1.4" stroke="currentColor" strokeWidth="1.2" />
          <circle cx="3" cy="9" r="1.4" stroke="currentColor" strokeWidth="1.2" />
          <circle cx="9" cy="9" r="1.4" stroke="currentColor" strokeWidth="1.2" />
          <path d="M3 4.4V7.6M6 3H7.5C8.3 3 9 3.7 9 4.5V7.6" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
        </svg>
      );
    case "external":
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <path d="M5 2.5H2.5V9.5H9.5V7" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" />
          <path d="M6.8 2.5H9.5V5.2M9.5 2.5L5.2 6.8" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    default:
      return (
        <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3 w-3 shrink-0" fill="none">
          <rect x="2" y="2" width="8" height="8" rx="1.5" stroke="currentColor" strokeWidth="1.2" />
          <path d="M4.2 6.1L5.5 7.4L8 4.8" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
  }
}

export interface FlowDetailSheetProps {
  node: GraphNode;
  graph: Graph;
  issue?: Issue;
  pullRequestStale?: boolean;
  onClose: () => void;
}

function RelationList({
  heading,
  items,
  pullRequestStale,
}: {
  heading: string;
  items: GraphNode[];
  pullRequestStale: boolean;
}) {
  return (
    <section aria-label={heading} className="space-y-2">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        {heading}
      </h3>
      {items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{DETAIL_SHEET_COPY.none}</p>
      ) : (
        <ul className="space-y-2">
          {items.map((item) => (
            <li
              key={item.number}
              className="flex flex-wrap items-start justify-between gap-2 rounded-md border border-border bg-card px-3 py-2"
            >
              <div className="min-w-0 flex-1 text-sm text-card-foreground">
                <span className="mr-1.5 font-mono text-xs tabular-nums text-muted-foreground">
                  {`#${item.number}`}
                </span>
                <span className="break-words font-medium">{item.title}</span>
              </div>
              <FlowStatusChip
                kind={item.kind}
                state={item.state}
                mark={item.mark}
                external={item.external}
                stale={item.kind === "pr" ? pullRequestStale : false}
              />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export function FlowDetailSheet({
  node,
  graph,
  issue,
  pullRequestStale = false,
  onClose,
}: FlowDetailSheetProps) {
  const closeButtonRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    closeButtonRef.current?.focus();
  }, [node.number]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  const { blockedBy, blocking } = useMemo(() => {
    const nodesByNumber = new Map(graph.nodes.map((n) => [n.number, n]));
    const incoming: GraphNode[] = [];
    const outgoing: GraphNode[] = [];
    for (const edge of graph.edges) {
      if (edge.kind !== "blocks") continue;
      if (edge.to === node.number) {
        const source = nodesByNumber.get(edge.from);
        if (source) incoming.push(source);
      }
      if (edge.from === node.number) {
        const target = nodesByNumber.get(edge.to);
        if (target) outgoing.push(target);
      }
    }
    return { blockedBy: incoming, blocking: outgoing };
  }, [graph.edges, graph.nodes, node.number]);

  const labels = issue?.labels ?? [];
  const trimmedUrl = node.url.trim();

  return (
    <aside
      role="dialog"
      aria-modal="false"
      aria-label={DETAIL_SHEET_COPY.dialogLabel(node.number, node.title)}
      className="flow-detail-sheet fixed inset-y-0 right-0 z-50 w-full max-w-md overflow-y-auto border-l border-border bg-background p-5 text-foreground shadow-lg"
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          event.stopPropagation();
          onClose();
        }
      }}
    >
      <div className="space-y-5">
        <div className="flex items-start justify-between gap-3">
          <div className="inline-flex min-w-0 items-center gap-1.5 text-xs font-medium text-muted-foreground">
            <KindIcon kind={node.kind} />
            <span>{NODE_KIND_LABELS[node.kind]}</span>
            <span className="font-mono tabular-nums">{`#${node.number}`}</span>
          </div>
          <button
            ref={closeButtonRef}
            type="button"
            aria-label={DETAIL_SHEET_COPY.closeLabel}
            onClick={onClose}
            className={`inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-border bg-card text-foreground hover:bg-muted ${focusRing}`}
          >
            <svg aria-hidden="true" viewBox="0 0 12 12" className="h-3.5 w-3.5" fill="none">
              <path d="M2.5 2.5L9.5 9.5M9.5 2.5L2.5 9.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
            </svg>
          </button>
        </div>

        <div className="space-y-3">
          <h2 className="break-words text-lg font-semibold leading-snug text-foreground">
            {node.title}
          </h2>
          <div className="flex flex-wrap items-center gap-2">
            <FlowStatusChip
              kind={node.kind}
              state={node.state}
              mark={node.mark}
              external={node.external}
              stale={pullRequestStale}
            />
            {node.external && node.repo && (
              <span className="text-xs text-muted-foreground">{node.repo}</span>
            )}
          </div>
        </div>

        <section aria-label={DETAIL_SHEET_COPY.labelsHeading} className="space-y-2">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {DETAIL_SHEET_COPY.labelsHeading}
          </h3>
          {labels.length === 0 ? (
            <p className="text-sm text-muted-foreground">{DETAIL_SHEET_COPY.noLabels}</p>
          ) : (
            <ul className="flex flex-wrap gap-1.5">
              {labels.map((label) => {
                const chip = formatLabelChip(label);
                const tone = chip.isShipIt
                  ? "border-border bg-card text-foreground"
                  : "border-border bg-muted text-muted-foreground";
                return (
                  <li
                    key={label}
                    data-label-kind={chip.isShipIt ? "ship-it" : "other"}
                    className={`inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium ${tone}`}
                  >
                    {chip.text}
                  </li>
                );
              })}
            </ul>
          )}
        </section>

        <RelationList
          heading={DETAIL_SHEET_COPY.blockedByHeading}
          items={blockedBy}
          pullRequestStale={pullRequestStale}
        />

        <RelationList
          heading={DETAIL_SHEET_COPY.blockingHeading}
          items={blocking}
          pullRequestStale={pullRequestStale}
        />

        {trimmedUrl && (
          <div className="border-t border-border pt-4">
            <a
              href={trimmedUrl}
              target="_blank"
              rel="noopener noreferrer"
              className={`inline-flex items-center gap-1.5 rounded-md border border-border bg-card px-3 py-1.5 text-sm font-medium text-foreground hover:bg-muted ${focusRing}`}
            >
              <span>{DETAIL_SHEET_COPY.openOnGitHub}</span>
              <span aria-hidden="true">↗</span>
            </a>
          </div>
        )}
      </div>
    </aside>
  );
}
