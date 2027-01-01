import { memo, useMemo, useRef } from "react";
import { Controls, Handle, MiniMap, Position, ReactFlow, type NodeProps } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { Graph, GraphNodeKind } from "../api/types";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import { NODE_KIND_LABELS } from "../copy";
import { FlowStatusChip } from "./FlowStatusChip";
import { graphSignature, layoutGraph, NODE_HEIGHT, NODE_WIDTH, type IssueFlowNode } from "./flowLayout";

const MINIMAP_THRESHOLD = 12;

function KindIcon({ kind }: { kind: GraphNodeKind }) {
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

function IssueNode({ data }: NodeProps<IssueFlowNode>) {
  const classes = [
    "diagram-node",
    "flex flex-col justify-between gap-1 rounded-md border px-3 py-2 text-left",
    data.mark,
    data.external && "external",
    data.frontier && "frontier",
    data.kind === "pr" && "pr",
  ];

  return (
    <div
      className={classes.filter(Boolean).join(" ")}
      data-kind={data.kind}
      data-number={data.number}
      data-frontier={data.frontier ? "true" : undefined}
      data-external={data.external ? "true" : undefined}
      style={{ width: NODE_WIDTH, height: NODE_HEIGHT }}
    >
      <Handle type="target" position={Position.Left} isConnectable={false} />
      <div className="flex min-w-0 items-center justify-between gap-1.5 text-[11px] leading-4 text-muted-foreground">
        <span className="inline-flex min-w-0 items-center gap-1 font-medium">
          <KindIcon kind={data.kind} />
          <span className="truncate">{NODE_KIND_LABELS[data.kind]}</span>
          <span className="shrink-0 font-mono tabular-nums">{`#${data.number}`}</span>
        </span>
        {data.frontier && (
          <span className="diagram-frontier-tag shrink-0 rounded-full px-1.5 py-0 text-[11px] font-medium leading-4">
            Up next
          </span>
        )}
      </div>

      <Tooltip>
        <TooltipTrigger asChild>
          <p
            tabIndex={0}
            className="diagram-title line-clamp-2 min-w-0 rounded text-xs font-medium leading-4 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
          >
            {data.title}
          </p>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">{data.rawTitle}</TooltipContent>
      </Tooltip>

      <div className="flex min-w-0 items-center justify-between gap-1.5">
        <FlowStatusChip
          kind={data.kind}
          state={data.state}
          mark={data.mark}
          external={data.external}
          stale={data.pullRequestStale}
        />
        {data.external && data.repo && (
          <span
            className="min-w-0 truncate text-[11px] leading-4 text-muted-foreground"
            title={data.repo}
          >
            {data.repo}
          </span>
        )}
      </div>
      <Handle type="source" position={Position.Right} isConnectable={false} />
    </div>
  );
}

const nodeTypes = { issue: IssueNode };

export interface FlowDiagramProps {
  graph: Graph;
  pullRequestStale?: boolean;
}

export const FlowDiagram = memo(function FlowDiagram({
  graph,
  pullRequestStale = false,
}: FlowDiagramProps) {
  const latestRef = useRef({ graph, pullRequestStale });
  latestRef.current = { graph, pullRequestStale };

  const signature = useMemo(
    () => graphSignature(graph, pullRequestStale),
    [graph, pullRequestStale],
  );
  const cacheRef = useRef<{ signature: string; result: ReturnType<typeof layoutGraph> } | null>(
    null,
  );
  const { nodes, edges } = useMemo(() => {
    if (cacheRef.current?.signature === signature) {
      return cacheRef.current.result;
    }
    const result = layoutGraph(latestRef.current.graph, latestRef.current.pullRequestStale);
    cacheRef.current = { signature, result };
    return result;
  }, [signature]);

  return (
    <div className="mb-6 h-96 overflow-hidden rounded-md border border-border">
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        fitView
        nodesDraggable={false}
        nodesConnectable={false}
        elementsSelectable={false}
        defaultMarkerColor={null}
        onNodeClick={(_, node) => {
          if (node.data.url) {
            window.open(node.data.url, "_blank", "noopener");
          }
        }}
      >
        <Controls showInteractive={false} />
        {graph.nodes.length >= MINIMAP_THRESHOLD && <MiniMap />}
      </ReactFlow>
    </div>
  );
});

