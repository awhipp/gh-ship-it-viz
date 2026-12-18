import * as dagre from "@dagrejs/dagre";
import { MarkerType, type Edge, type Node } from "@xyflow/react";
import type { Graph, GraphNode } from "../api/types";

export interface IssueData extends Record<string, unknown> {
  label: string;
  url: string;
  mark?: string;
  frontier: boolean;
  external: boolean;
}

export type IssueFlowNode = Node<IssueData, "issue">;

const nodeHeight = 56;

// Sized from the label so long titles fit without a fixed column width.
function nodeWidth(node: GraphNode): number {
  return Math.max(160, `#${node.number} ${node.title}`.length * 7.5 + 24);
}

export function layoutGraph(graph: Graph): { nodes: IssueFlowNode[]; edges: Edge[] } {
  const g = new dagre.graphlib.Graph();
  g.setGraph({ rankdir: "LR", nodesep: 24, ranksep: 60, marginx: 12, marginy: 12 });
  g.setDefaultEdgeLabel(() => ({}));
  graph.nodes.forEach((n) => g.setNode(String(n.number), { width: nodeWidth(n), height: nodeHeight }));
  graph.edges.forEach((e) => g.setEdge(String(e.from), String(e.to)));
  dagre.layout(g);

  // dagre reports node centers, while React Flow positions the top-left corner.
  const nodes = graph.nodes.map((n): IssueFlowNode => {
    const placed = g.node(String(n.number));
    return {
      id: String(n.number),
      type: "issue",
      position: { x: placed.x - placed.width / 2, y: placed.y - placed.height / 2 },
      width: placed.width,
      height: placed.height,
      data: {
        label: `#${n.number} ${n.title}`,
        url: n.url,
        mark: n.mark,
        frontier: n.frontier,
        external: n.external,
      },
    };
  });
  const edges = graph.edges.map((e): Edge => ({
    id: `${e.from}-${e.to}`,
    source: String(e.from),
    target: String(e.to),
    markerEnd: { type: MarkerType.ArrowClosed },
  }));
  return { nodes, edges };
}
