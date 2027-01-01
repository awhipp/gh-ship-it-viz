import * as dagre from "@dagrejs/dagre";
import { MarkerType, Position, type Edge, type Node } from "@xyflow/react";
import type { Graph, GraphEdge, GraphNode, GraphNodeKind } from "../api/types";
import { stripTitlePrefix } from "../copy";

export const NODE_WIDTH = 240;
export const NODE_HEIGHT = 104;

export interface IssueData extends Record<string, unknown> {
  number: number;
  kind: GraphNodeKind;
  title: string;
  rawTitle: string;
  label: string;
  url: string;
  state: string;
  mark?: string;
  frontier: boolean;
  external: boolean;
  repo?: string;
  pullRequestStale: boolean;
}

export type IssueFlowNode = Node<IssueData, "issue">;

function compareStrings(a: string, b: string): number {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

function canonicalNode(n: GraphNode) {
  return {
    number: n.number,
    title: n.title,
    url: n.url,
    state: n.state,
    kind: n.kind,
    mark: n.mark ?? "",
    frontier: Boolean(n.frontier),
    external: Boolean(n.external),
    repo: n.repo ?? "",
  };
}

function compareNodes(a: ReturnType<typeof canonicalNode>, b: ReturnType<typeof canonicalNode>): number {
  return (
    a.number - b.number ||
    compareStrings(a.kind, b.kind) ||
    Number(a.external) - Number(b.external) ||
    compareStrings(a.repo, b.repo) ||
    compareStrings(a.state, b.state) ||
    compareStrings(a.mark, b.mark) ||
    Number(a.frontier) - Number(b.frontier) ||
    compareStrings(a.title, b.title) ||
    compareStrings(a.url, b.url)
  );
}

function compareEdges(a: GraphEdge, b: GraphEdge): number {
  return a.from - b.from || a.to - b.to || compareStrings(a.kind, b.kind);
}

export function graphSignature(graph: Graph, pullRequestStale = false): string {
  const nodes = graph.nodes.map(canonicalNode).sort(compareNodes);
  const edges = graph.edges
    .map((e) => ({ from: e.from, to: e.to, kind: e.kind }))
    .sort(compareEdges);
  return JSON.stringify({ nodes, edges, pullRequestStale: Boolean(pullRequestStale) });
}

export function layoutGraph(
  graph: Graph,
  pullRequestStale = false,
): { nodes: IssueFlowNode[]; edges: Edge[] } {
  const g = new dagre.graphlib.Graph();
  g.setGraph({ rankdir: "LR", nodesep: 28, ranksep: 64, marginx: 16, marginy: 16 });
  g.setDefaultEdgeLabel(() => ({}));
  graph.nodes.forEach((n) => g.setNode(String(n.number), { width: NODE_WIDTH, height: NODE_HEIGHT }));
  graph.edges.forEach((e) => g.setEdge(String(e.from), String(e.to)));
  dagre.layout(g);

  // dagre reports node centers, while React Flow positions the top-left corner.
  const nodes = graph.nodes.map((n): IssueFlowNode => {
    const placed = g.node(String(n.number));
    const title = stripTitlePrefix(n.title);
    return {
      id: String(n.number),
      type: "issue",
      position: { x: placed.x - placed.width / 2, y: placed.y - placed.height / 2 },
      width: placed.width,
      height: placed.height,
      handles: [
        { type: "target", position: Position.Left, x: 0, y: placed.height / 2 },
        { type: "source", position: Position.Right, x: placed.width, y: placed.height / 2 },
      ],
      data: {
        number: n.number,
        kind: n.kind,
        title,
        rawTitle: n.title,
        label: `#${n.number} ${title}`,
        url: n.url,
        state: n.state,
        mark: n.mark,
        frontier: n.frontier,
        external: n.external,
        repo: n.repo,
        pullRequestStale: Boolean(pullRequestStale),
      },
    };
  });

  const edges = graph.edges.map((e): Edge => {
    const isProcess = e.kind === "process";
    return {
      id: `${e.kind}-${e.from}-${e.to}`,
      source: String(e.from),
      target: String(e.to),
      className: isProcess ? "diagram-edge-process" : "diagram-edge-blocks",
      data: { kind: e.kind },
      markerEnd: { type: MarkerType.ArrowClosed },
      style: isProcess ? { strokeDasharray: "5 4", strokeWidth: 1.5 } : { strokeWidth: 1.5 },
    };
  });

  return { nodes, edges };
}

export function relatedSubgraph(
  edges: GraphEdge[],
  startId: number,
): { nodeIds: Set<number>; edgeIds: Set<string> } {
  const nodeIds = new Set<number>([startId]);
  const edgeIds = new Set<string>();

  const visitedUp = new Set<number>([startId]);
  const upQueue: number[] = [startId];
  while (upQueue.length > 0) {
    const current = upQueue.shift()!;
    for (const edge of edges) {
      if (edge.to === current) {
        edgeIds.add(`${edge.from}-${edge.to}`);
        if (!visitedUp.has(edge.from)) {
          visitedUp.add(edge.from);
          nodeIds.add(edge.from);
          upQueue.push(edge.from);
        }
      }
    }
  }

  const visitedDown = new Set<number>([startId]);
  const downQueue: number[] = [startId];
  while (downQueue.length > 0) {
    const current = downQueue.shift()!;
    for (const edge of edges) {
      if (edge.from === current) {
        edgeIds.add(`${edge.from}-${edge.to}`);
        if (!visitedDown.has(edge.to)) {
          visitedDown.add(edge.to);
          nodeIds.add(edge.to);
          downQueue.push(edge.to);
        }
      }
    }
  }

  return { nodeIds, edgeIds };
}

