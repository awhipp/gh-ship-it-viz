import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import type { Graph, GraphNode } from "../api/types";
import { FlowDiagram } from "./FlowDiagram";
import * as flowLayout from "./flowLayout";
import { flowFixture } from "../test/fixtures";

function graphWithNodeCount(count: number): Graph {
  const nodes: GraphNode[] = Array.from({ length: count }, (_, idx) => ({
    number: idx + 1,
    title: `Node ${idx + 1}`,
    url: `https://github.com/acme/widgets/issues/${idx + 1}`,
    state: "OPEN",
    kind: "ticket",
    mark: "open",
    frontier: idx === 0,
    external: false,
  }));
  return { nodes, edges: [] };
}

describe("FlowDiagram", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders fixed-width node cards with kind icon, label, number, stripped title tooltip, status chip, frontier tag, and external repo", async () => {
    const graph: Graph = {
      nodes: [
        {
          number: 12,
          title: "[alpha] Ticket: Build a much longer title for tooltip check",
          url: "https://github.com/acme/widgets/issues/12",
          state: "OPEN",
          kind: "ticket",
          mark: "blocked",
          frontier: true,
          external: false,
        },
        {
          number: 7,
          title: "Gate",
          url: "https://github.com/otherorg/shared/issues/7",
          state: "CLOSED",
          kind: "external",
          frontier: false,
          external: true,
          repo: "otherorg/shared",
        },
        {
          number: 55,
          title: "Pull request #55",
          url: "https://github.com/acme/widgets/pull/55",
          state: "OPEN",
          kind: "pr",
          mark: "open",
          frontier: false,
          external: false,
        },
      ],
      edges: [
        { from: 7, to: 12, kind: "blocks" },
        { from: 12, to: 55, kind: "process" },
      ],
    };

    render(<FlowDiagram graph={graph} pullRequestStale />);

    const buildTitle = screen.getByText("Build a much longer title for tooltip check");
    expect(buildTitle).toHaveClass("line-clamp-2");
    const buildCard = buildTitle.closest(".diagram-node") as HTMLElement;
    expect(buildCard).toHaveClass("blocked", "frontier");
    expect(buildCard.style.width).toBe(`${flowLayout.NODE_WIDTH}px`);
    expect(within(buildCard).getByText("Ticket")).toBeInTheDocument();
    expect(within(buildCard).getByText("#12")).toBeInTheDocument();
    expect(within(buildCard).getByText("Up next")).toBeInTheDocument();
    expect(buildCard.querySelector("svg[aria-hidden='true']")).not.toBeNull();
    const buildChip = buildCard.querySelector(".flow-status-chip");
    expect(buildChip).toHaveAttribute("data-status", "blocked");
    expect(buildChip).toHaveTextContent("Blocked");

    act(() => buildTitle.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "[alpha] Ticket: Build a much longer title for tooltip check",
    );
    act(() => buildTitle.blur());

    const gateCard = screen.getByText("Gate").closest(".diagram-node") as HTMLElement;
    expect(gateCard).toHaveClass("external");
    expect(within(gateCard).getByText("External")).toBeInTheDocument();
    expect(within(gateCard).getByText("#7")).toBeInTheDocument();
    expect(within(gateCard).getByText("otherorg/shared")).toBeInTheDocument();
    const gateChip = gateCard.querySelector(".flow-status-chip");
    expect(gateChip).toHaveAttribute("data-status", "done");
    expect(gateChip).toHaveTextContent("Done");

    const prCard = screen.getByText("Pull request #55").closest(".diagram-node") as HTMLElement;
    expect(within(prCard).getByText("Pull request")).toBeInTheDocument();
    const prChip = prCard.querySelector(".flow-status-chip");
    expect(prChip).toHaveAttribute("data-status", "open");
    expect(prChip).toHaveTextContent("Open");
    expect(within(prCard).getByText("stale")).toBeInTheDocument();
  });

  it("omits stale on merged/closed PR nodes, omits repo when absent on external nodes, and maps all statuses to data-status", () => {
    const graph: Graph = {
      nodes: [
        { number: 1, title: "Map item", url: "", state: "OPEN", kind: "map", mark: "open", frontier: false, external: false },
        { number: 2, title: "Decision item", url: "", state: "OPEN", kind: "decision", mark: "reviewed", frontier: false, external: false },
        { number: 3, title: "Spec item", url: "", state: "OPEN", kind: "spec", mark: "validated", frontier: false, external: false },
        { number: 4, title: "Ticket ready", url: "", state: "OPEN", kind: "ticket", mark: "open", frontier: false, external: false },
        { number: 5, title: "Bug blocked", url: "", state: "OPEN", kind: "bug", mark: "blocked", frontier: false, external: false },
        { number: 6, title: "Open ext", url: "", state: "OPEN", kind: "external", frontier: false, external: true },
        { number: 7, title: "Pull request #7", url: "", state: "MERGED", kind: "pr", mark: "merged", frontier: false, external: false },
        { number: 8, title: "Pull request #8", url: "", state: "CLOSED", kind: "pr", mark: "closed", frontier: false, external: false },
        { number: 9, title: "Done ticket", url: "", state: "CLOSED", kind: "ticket", mark: "closed", frontier: false, external: false },
      ],
      edges: [],
    };

    const { container } = render(<FlowDiagram graph={graph} pullRequestStale />);

    const statuses = Array.from(container.querySelectorAll(".flow-status-chip")).map((el) =>
      el.getAttribute("data-status"),
    );
    expect(new Set(statuses)).toEqual(
      new Set(["open", "reviewed", "validated", "ready", "blocked", "merged", "closed", "done"]),
    );
    expect(screen.queryByText("stale")).not.toBeInTheDocument();
    const extCard = screen.getByText("Open ext").closest(".diagram-node") as HTMLElement;
    expect(extCard.querySelector("[title]")).toBeNull();
  });

  it("opens an issue's URL in a new tab when its node is clicked", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    render(<FlowDiagram graph={flowFixture().graph} />);

    fireEvent.click(screen.getByText("Build"));

    expect(open).toHaveBeenCalledWith(
      "https://github.com/acme/widgets/issues/12",
      "_blank",
      "noopener",
    );
  });

  it("renders controls and mounts MiniMap only when there are 12 or more nodes", () => {
    const { container, rerender } = render(<FlowDiagram graph={graphWithNodeCount(11)} />);
    expect(container.querySelector(".react-flow__controls")).toBeInTheDocument();
    expect(container.querySelector(".react-flow__minimap")).not.toBeInTheDocument();

    rerender(<FlowDiagram graph={graphWithNodeCount(12)} />);
    expect(container.querySelector(".react-flow__controls")).toBeInTheDocument();
    expect(container.querySelector(".react-flow__minimap")).toBeInTheDocument();
  });

  it("skips layoutGraph for a new graph object with an unchanged signature and reruns when changed", () => {
    const layout = vi.spyOn(flowLayout, "layoutGraph");
    const { rerender } = render(<FlowDiagram graph={flowFixture().graph} pullRequestStale={false} />);
    expect(layout).toHaveBeenCalledTimes(1);

    rerender(<FlowDiagram graph={flowFixture().graph} pullRequestStale={false} />);
    expect(layout).toHaveBeenCalledTimes(1);

    rerender(<FlowDiagram graph={flowFixture().graph} pullRequestStale />);
    expect(layout).toHaveBeenCalledTimes(2);
  });

  it("renders closed arrowheads without inline stroke or fill styles", () => {
    const { container } = render(<FlowDiagram graph={flowFixture().graph} />);

    const arrowheads = container.querySelectorAll<SVGPolylineElement>(
      ".react-flow__arrowhead polyline.arrowclosed",
    );
    expect(arrowheads.length).toBeGreaterThan(0);
    for (const arrowhead of arrowheads) {
      expect(arrowhead.style.stroke).toBe("");
      expect(arrowhead.style.fill).toBe("");
    }
  });
});

