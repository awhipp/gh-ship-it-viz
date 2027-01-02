import { describe, it, expect } from "vitest";
import { MarkerType } from "@xyflow/react";
import type { Graph, GraphEdge, GraphNode } from "../api/types";
import {
  graphSignature,
  layoutGraph,
  NODE_HEIGHT,
  NODE_WIDTH,
  relatedSubgraph,
} from "./flowLayout";
import { flowFixture } from "../test/fixtures";

function overlaps(
  a: { position: { x: number; y: number }; width?: number; height?: number },
  b: { position: { x: number; y: number }; width?: number; height?: number },
): boolean {
  const aw = a.width ?? NODE_WIDTH;
  const ah = a.height ?? NODE_HEIGHT;
  const bw = b.width ?? NODE_WIDTH;
  const bh = b.height ?? NODE_HEIGHT;
  return (
    a.position.x < b.position.x + bw &&
    a.position.x + aw > b.position.x &&
    a.position.y < b.position.y + bh &&
    a.position.y + ah > b.position.y
  );
}

describe("layoutGraph", () => {
  it("gives each graph node an id, a label, and a URL", () => {
    const { nodes } = layoutGraph(flowFixture().graph);

    expect(nodes.map((n) => n.id).sort()).toEqual(["11", "12", "7"]);
    expect(nodes.find((n) => n.id === "12")?.data).toMatchObject({
      label: "#12 Build",
      url: "https://github.com/acme/widgets/issues/12",
      kind: "ticket",
      title: "Build",
      rawTitle: "Build",
    });
  });

  it("assigns identical fixed dimensions regardless of title length and strips prefixes while preserving rawTitle", () => {
    const graph: Graph = {
      nodes: [
        {
          number: 1,
          title: "[flow-view] Spec: Short",
          url: "https://github.com/acme/widgets/issues/1",
          state: "OPEN",
          kind: "spec",
          mark: "open",
          frontier: false,
          external: false,
        },
        {
          number: 2,
          title: "[flow-view] Ticket: Extremely long ticket title that should wrap and clamp instead of expanding card width beyond the fixed layout constant",
          url: "https://github.com/acme/widgets/issues/2",
          state: "OPEN",
          kind: "ticket",
          mark: "open",
          frontier: true,
          external: false,
        },
      ],
      edges: [{ from: 1, to: 2, kind: "process" }],
    };

    const { nodes } = layoutGraph(graph);
    expect(nodes[0].width).toBe(NODE_WIDTH);
    expect(nodes[1].width).toBe(NODE_WIDTH);
    expect(nodes[0].height).toBe(NODE_HEIGHT);
    expect(nodes[1].height).toBe(NODE_HEIGHT);
    expect(nodes[0].data.title).toBe("Short");
    expect(nodes[0].data.rawTitle).toBe("[flow-view] Spec: Short");
    expect(nodes[1].data.title).toBe(
      "Extremely long ticket title that should wrap and clamp instead of expanding card width beyond the fixed layout constant",
    );
    expect(nodes[1].data.rawTitle).toBe(graph.nodes[1].title);
  });

  it("places a blocker to the left of the ticket it blocks", () => {
    const { nodes } = layoutGraph(flowFixture().graph);
    const gate = nodes.find((n) => n.id === "7");
    const build = nodes.find((n) => n.id === "12");

    expect(gate?.position.x).toBeLessThan(build?.position.x ?? 0);
  });

  it("styles blocks edges solid with closed arrowheads and process edges dashed", () => {
    const graph: Graph = {
      nodes: [
        { number: 1, title: "Spec", url: "", state: "OPEN", kind: "spec", mark: "open", frontier: false, external: false },
        { number: 2, title: "One", url: "", state: "OPEN", kind: "ticket", mark: "open", frontier: false, external: false },
        { number: 3, title: "Two", url: "", state: "OPEN", kind: "ticket", mark: "blocked", frontier: false, external: false },
      ],
      edges: [
        { from: 1, to: 2, kind: "process" },
        { from: 2, to: 3, kind: "blocks" },
      ],
    };

    const { edges } = layoutGraph(graph);
    const processEdge = edges.find((e) => e.source === "1" && e.target === "2");
    const blocksEdge = edges.find((e) => e.source === "2" && e.target === "3");

    expect(processEdge?.data).toEqual({ kind: "process" });
    expect(processEdge?.style?.strokeDasharray).toBeTruthy();
    expect(blocksEdge?.data).toEqual({ kind: "blocks" });
    expect(blocksEdge?.style?.strokeDasharray).toBeUndefined();
    expect(blocksEdge?.markerEnd).toEqual({ type: MarkerType.ArrowClosed });
  });

  it("lays out a 40+ issue fixture left to right with zero overlapping bounding boxes", () => {
    const nodes: GraphNode[] = [
      { number: 1, title: "[scale] Map: Program overview", url: "", state: "CLOSED", kind: "map", mark: "closed", frontier: false, external: false },
      { number: 2, title: "[scale] Decision: Storage backend", url: "", state: "CLOSED", kind: "decision", mark: "closed", frontier: false, external: false },
      { number: 3, title: "[scale] Spec: Large flow specification with extra copy to ensure height fits", url: "", state: "OPEN", kind: "spec", mark: "reviewed", frontier: false, external: false },
    ];
    const edges: GraphEdge[] = [
      { from: 1, to: 2, kind: "process" },
      { from: 2, to: 3, kind: "process" },
    ];
    for (let i = 10; i < 50; i++) {
      nodes.push({
        number: i,
        title: `[scale] ${i % 5 === 0 ? "Bug" : "Ticket"}: Work item ${i} with descriptive title text`,
        url: `https://github.com/acme/widgets/issues/${i}`,
        state: i < 20 ? "CLOSED" : "OPEN",
        kind: i % 5 === 0 ? "bug" : "ticket",
        mark: i < 20 ? "closed" : i === 20 ? "open" : "blocked",
        frontier: i === 20,
        external: false,
      });
      if (i < 18) {
        edges.push({ from: 3, to: i, kind: "process" });
      } else {
        edges.push({ from: i - 8, to: i, kind: "blocks" });
      }
      if (i >= 42) {
        edges.push({ from: i, to: 100, kind: "process" });
      }
    }
    nodes.push({
      number: 99,
      title: "External dependency",
      url: "https://github.com/other/repo/issues/99",
      state: "OPEN",
      kind: "external",
      frontier: false,
      external: true,
      repo: "other/repo",
    });
    edges.push({ from: 99, to: 25, kind: "blocks" });
    nodes.push({
      number: 100,
      title: "Pull request #100",
      url: "https://github.com/acme/widgets/pull/100",
      state: "OPEN",
      kind: "pr",
      mark: "open",
      frontier: false,
      external: false,
    });

    const { nodes: placed } = layoutGraph({ nodes, edges }, true);
    expect(placed.length).toBeGreaterThanOrEqual(45);
    for (let i = 0; i < placed.length; i++) {
      expect(placed[i].width).toBe(NODE_WIDTH);
      expect(placed[i].height).toBe(NODE_HEIGHT);
      for (let j = i + 1; j < placed.length; j++) {
        expect(overlaps(placed[i], placed[j])).toBe(false);
      }
    }
    const mapNode = placed.find((n) => n.id === "1")!;
    const specNode = placed.find((n) => n.id === "3")!;
    const prNode = placed.find((n) => n.id === "100")!;
    expect(mapNode.position.x).toBeLessThan(specNode.position.x);
    expect(specNode.position.x).toBeLessThan(prNode.position.x);
  });
});

describe("graphSignature", () => {
  it("is canonical across object references, array order, and undefined vs false pullRequestStale", () => {
    const a = flowFixture().graph;
    const b: Graph = {
      nodes: [...a.nodes].reverse().map((n) => ({ ...n })),
      edges: [...a.edges].reverse().map((e) => ({ ...e })),
    };

    expect(graphSignature(a)).toBe(graphSignature(b, false));
    expect(graphSignature(a, true)).not.toBe(graphSignature(a, false));
    expect(graphSignature({ ...a, nodes: a.nodes.map((n) => (n.number === 7 ? { ...n, repo: "other/new" } : n)) })).not.toBe(
      graphSignature(a),
    );
    expect(graphSignature({ ...a, edges: [{ from: 7, to: 12, kind: "process" }] })).not.toBe(graphSignature(a));
  });
});

describe("relatedSubgraph", () => {
  it("returns the start node plus direct and transitive upstream and downstream nodes and edges across blocks and process edges while excluding siblings and unrelated nodes", () => {
    const edges: GraphEdge[] = [
      { from: 1, to: 2, kind: "process" },
      { from: 2, to: 3, kind: "process" },
      { from: 2, to: 9, kind: "process" },
      { from: 3, to: 4, kind: "blocks" },
      { from: 4, to: 5, kind: "process" },
      { from: 20, to: 21, kind: "blocks" },
    ];

    const result = relatedSubgraph(edges, 3);
    expect(result.nodeIds).toEqual(new Set([1, 2, 3, 4, 5]));
    expect(result.edgeIds).toEqual(new Set(["1-2", "2-3", "3-4", "4-5"]));
  });

  it("returns only the start node and no edges when isolated", () => {
    const edges: GraphEdge[] = [{ from: 1, to: 2, kind: "blocks" }];

    const result = relatedSubgraph(edges, 99);
    expect(result.nodeIds).toEqual(new Set([99]));
    expect(result.edgeIds).toEqual(new Set());
  });

  it("terminates cleanly on cyclic graphs and includes traversed cycle edges", () => {
    const edges: GraphEdge[] = [
      { from: 1, to: 2, kind: "blocks" },
      { from: 2, to: 3, kind: "process" },
      { from: 3, to: 1, kind: "blocks" },
      { from: 3, to: 4, kind: "process" },
      { from: 5, to: 6, kind: "blocks" },
    ];

    const result = relatedSubgraph(edges, 1);
    expect(result.nodeIds).toEqual(new Set([1, 2, 3, 4]));
    expect(result.edgeIds).toEqual(new Set(["1-2", "2-3", "3-1", "3-4"]));
  });
});

