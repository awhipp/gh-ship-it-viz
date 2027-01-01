import { createContext, memo, useCallback, useContext, useMemo, useRef, useState } from "react";
import {
  Controls,
  Handle,
  MiniMap,
  Position,
  ReactFlow,
  type Edge,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { Graph, Issue } from "../api/types";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import { DIAGRAM_LEGEND, NODE_KIND_LABELS } from "../copy";
import { FlowDetailSheet, KindIcon } from "./FlowDetailSheet";
import { FlowStatusChip } from "./FlowStatusChip";
import {
  graphSignature,
  layoutGraph,
  NODE_HEIGHT,
  NODE_WIDTH,
  relatedSubgraph,
  type IssueFlowNode,
} from "./flowLayout";

const MINIMAP_THRESHOLD = 12;

interface FlowDiagramContextValue {
  relatedNodeIds: Set<number> | null;
  onNodeEnter: (nodeNumber: number) => void;
  onNodeLeave: (nodeNumber: number) => void;
  onNodeSelect: (nodeNumber: number, trigger: HTMLElement | null) => void;
  registerNodeElement: (nodeNumber: number, element: HTMLElement | null) => void;
}

const FlowDiagramContext = createContext<FlowDiagramContextValue | null>(null);

function IssueNode({ data }: NodeProps<IssueFlowNode>) {
  const ctx = useContext(FlowDiagramContext);
  const highlight = ctx?.relatedNodeIds
    ? ctx.relatedNodeIds.has(data.number)
      ? "active"
      : "dimmed"
    : undefined;

  const classes = [
    "diagram-node",
    "flex flex-col justify-between gap-1 rounded-md border px-3 py-2 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary",
    data.mark,
    data.external && "external",
    data.frontier && "frontier",
    data.kind === "pr" && "pr",
  ];

  return (
    <div
      ref={(element) => ctx?.registerNodeElement(data.number, element)}
      role="button"
      tabIndex={0}
      aria-label={`#${data.number} ${data.rawTitle}`}
      className={classes.filter(Boolean).join(" ")}
      data-kind={data.kind}
      data-number={data.number}
      data-frontier={data.frontier ? "true" : undefined}
      data-external={data.external ? "true" : undefined}
      data-highlight={highlight}
      style={{ width: NODE_WIDTH, height: NODE_HEIGHT }}
      onMouseEnter={() => ctx?.onNodeEnter(data.number)}
      onMouseLeave={() => ctx?.onNodeLeave(data.number)}
      onKeyDown={(event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          ctx?.onNodeSelect(data.number, event.currentTarget);
        }
      }}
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

function EdgeLegendLine({ dashed }: { dashed: boolean }) {
  const strokeVar = dashed ? "var(--diagram-process)" : "var(--diagram-line)";
  return (
    <svg aria-hidden="true" viewBox="0 0 28 10" className="h-2.5 w-7 shrink-0" fill="none">
      <line
        x1="1"
        y1="5"
        x2="22"
        y2="5"
        stroke={strokeVar}
        strokeWidth="1.5"
        strokeDasharray={dashed ? "4 3" : undefined}
      />
      <path d="M21 2.2L26.5 5L21 7.8Z" fill={strokeVar} />
    </svg>
  );
}

function FlowLegend() {
  return (
    <div
      role="region"
      aria-label={DIAGRAM_LEGEND.heading}
      className="diagram-legend space-y-2 rounded-md border px-3 py-2.5 text-xs text-foreground"
    >
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-1 font-medium text-muted-foreground">
          {DIAGRAM_LEGEND.statusesHeading}
        </span>
        {DIAGRAM_LEGEND.statuses.map((item) => (
          <span
            key={item.status}
            data-status={item.status}
            className="flow-status-chip inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium leading-4"
          >
            <span aria-hidden="true" className="h-1.5 w-1.5 shrink-0 rounded-full bg-current" />
            <span>{`${item.label}: ${item.description}`}</span>
          </span>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[11px] text-muted-foreground">
        <span className="font-medium">{DIAGRAM_LEGEND.markersHeading}</span>
        <span className="inline-flex items-center gap-1.5 text-foreground">
          <span
            aria-hidden="true"
            className="diagram-legend-frontier inline-block h-3.5 w-5 rounded-sm border"
          />
          <span className="diagram-frontier-tag rounded-full px-1.5 py-0 text-[11px] font-medium leading-4">
            {DIAGRAM_LEGEND.frontier.tag}
          </span>
          <span>{DIAGRAM_LEGEND.frontier.label}</span>
        </span>
        <span className="inline-flex items-center gap-1.5 text-foreground">
          <span
            aria-hidden="true"
            className="diagram-legend-external inline-block h-3.5 w-5 rounded-sm border"
          />
          <span>{DIAGRAM_LEGEND.external.label}</span>
        </span>
        <span className="inline-flex items-center gap-1.5 text-foreground">
          <EdgeLegendLine dashed={false} />
          <span>{DIAGRAM_LEGEND.blocksEdge.label}</span>
        </span>
        <span className="inline-flex items-center gap-1.5 text-foreground">
          <EdgeLegendLine dashed />
          <span>{DIAGRAM_LEGEND.processEdge.label}</span>
        </span>
      </div>
    </div>
  );
}

export interface FlowDiagramProps {
  graph: Graph;
  pullRequestStale?: boolean;
  issues?: Issue[];
}

export const FlowDiagram = memo(function FlowDiagram({
  graph,
  pullRequestStale = false,
  issues = [],
}: FlowDiagramProps) {
  const [hoveredNodeId, setHoveredNodeId] = useState<number | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<number | null>(null);
  const activatingElementRef = useRef<HTMLElement | null>(null);
  const nodeRefs = useRef<Map<number, HTMLElement>>(new Map());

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

  const related = useMemo(
    () => (hoveredNodeId === null ? null : relatedSubgraph(graph.edges, hoveredNodeId)),
    [graph.edges, hoveredNodeId],
  );

  const displayEdges = useMemo(() => {
    if (!related) return edges;
    return edges.map((edge) => {
      const highlight = related.edgeIds.has(`${edge.source}-${edge.target}`) ? "active" : "dimmed";
      return {
        ...edge,
        domAttributes: {
          ...edge.domAttributes,
          "data-highlight": highlight,
        } as Edge["domAttributes"],
      };
    });
  }, [edges, related]);

  const onNodeEnter = useCallback((nodeNumber: number) => {
    setHoveredNodeId(nodeNumber);
  }, []);

  const onNodeLeave = useCallback((nodeNumber: number) => {
    setHoveredNodeId((current) => (current === nodeNumber ? null : current));
  }, []);

  const onNodeSelect = useCallback((nodeNumber: number, trigger: HTMLElement | null) => {
    activatingElementRef.current = trigger ?? nodeRefs.current.get(nodeNumber) ?? null;
    setSelectedNodeId(nodeNumber);
  }, []);

  const closeSheet = useCallback(() => {
    setSelectedNodeId(null);
    const trigger = activatingElementRef.current;
    activatingElementRef.current = null;
    if (trigger?.isConnected) {
      trigger.focus();
    }
  }, []);

  const registerNodeElement = useCallback((nodeNumber: number, element: HTMLElement | null) => {
    if (element) {
      nodeRefs.current.set(nodeNumber, element);
    } else {
      nodeRefs.current.delete(nodeNumber);
    }
  }, []);

  const contextValue = useMemo<FlowDiagramContextValue>(
    () => ({
      relatedNodeIds: related?.nodeIds ?? null,
      onNodeEnter,
      onNodeLeave,
      onNodeSelect,
      registerNodeElement,
    }),
    [related, onNodeEnter, onNodeLeave, onNodeSelect, registerNodeElement],
  );

  const selectedNode = useMemo(
    () => (selectedNodeId === null ? null : graph.nodes.find((n) => n.number === selectedNodeId) ?? null),
    [graph.nodes, selectedNodeId],
  );

  const selectedIssue = useMemo(
    () => (selectedNode === null ? undefined : issues.find((issue) => issue.number === selectedNode.number)),
    [issues, selectedNode],
  );

  return (
    <section className="mb-6 space-y-3" aria-label="Flow diagram">
      <div className="h-96 overflow-hidden rounded-md border border-border">
        <FlowDiagramContext.Provider value={contextValue}>
          <ReactFlow
            nodes={nodes}
            edges={displayEdges}
            nodeTypes={nodeTypes}
            fitView
            nodesDraggable={false}
            nodesConnectable={false}
            elementsSelectable={false}
            defaultMarkerColor={null}
            onNodeMouseEnter={(_, node) => onNodeEnter(node.data.number)}
            onNodeMouseLeave={(_, node) => onNodeLeave(node.data.number)}
            onNodeClick={(_, node) => {
              onNodeSelect(node.data.number, nodeRefs.current.get(node.data.number) ?? null);
            }}
          >
            <Controls showInteractive={false} />
            {graph.nodes.length >= MINIMAP_THRESHOLD && <MiniMap />}
          </ReactFlow>
        </FlowDiagramContext.Provider>
      </div>
      <FlowLegend />
      {selectedNode && (
        <FlowDetailSheet
          node={selectedNode}
          graph={graph}
          issue={selectedIssue}
          pullRequestStale={pullRequestStale}
          onClose={closeSheet}
        />
      )}
    </section>
  );
});
