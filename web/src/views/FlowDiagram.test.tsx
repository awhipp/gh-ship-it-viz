import { describe, it, expect, vi, afterEach } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import type { Graph, GraphNode, Issue } from "../api/types";
import { DIAGRAM_LEGEND } from "../copy";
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

  it("highlights the transitive relatedSubgraph across blocks and process edges on hover, dims unrelated nodes and edges, clears on leave, and skips layoutGraph", () => {
    const graph: Graph = {
      nodes: [
        { number: 1, title: "[flow] Spec: Root", url: "", state: "OPEN", kind: "spec", mark: "reviewed", frontier: false, external: false },
        { number: 2, title: "[flow] Ticket: Middle", url: "", state: "OPEN", kind: "ticket", mark: "open", frontier: true, external: false },
        { number: 3, title: "[flow] Ticket: Sibling", url: "", state: "OPEN", kind: "ticket", mark: "validated", frontier: false, external: false },
        { number: 4, title: "[flow] Ticket: Downstream", url: "", state: "OPEN", kind: "ticket", mark: "blocked", frontier: false, external: false },
        { number: 5, title: "Unrelated", url: "", state: "OPEN", kind: "external", frontier: false, external: true },
      ],
      edges: [
        { from: 1, to: 2, kind: "process" },
        { from: 1, to: 3, kind: "process" },
        { from: 2, to: 4, kind: "blocks" },
      ],
    };
    const layout = vi.spyOn(flowLayout, "layoutGraph");
    const { container } = render(<FlowDiagram graph={graph} />);
    expect(layout).toHaveBeenCalledTimes(1);

    const specCard = screen.getByText("Root").closest(".diagram-node") as HTMLElement;
    const middleCard = screen.getByText("Middle").closest(".diagram-node") as HTMLElement;
    const siblingCard = screen.getByText("Sibling").closest(".diagram-node") as HTMLElement;
    const downstreamCard = screen.getByText("Downstream").closest(".diagram-node") as HTMLElement;
    const unrelatedCard = screen.getByText("Unrelated").closest(".diagram-node") as HTMLElement;

    fireEvent.mouseEnter(middleCard);

    expect(specCard).toHaveAttribute("data-highlight", "active");
    expect(middleCard).toHaveAttribute("data-highlight", "active");
    expect(downstreamCard).toHaveAttribute("data-highlight", "active");
    expect(siblingCard).toHaveAttribute("data-highlight", "dimmed");
    expect(unrelatedCard).toHaveAttribute("data-highlight", "dimmed");

    expect(container.querySelector('[data-id="process-1-2"]')).toHaveAttribute("data-highlight", "active");
    expect(container.querySelector('[data-id="blocks-2-4"]')).toHaveAttribute("data-highlight", "active");
    expect(container.querySelector('[data-id="process-1-3"]')).toHaveAttribute("data-highlight", "dimmed");
    expect(layout).toHaveBeenCalledTimes(1);

    fireEvent.mouseLeave(middleCard);

    for (const card of [specCard, middleCard, siblingCard, downstreamCard, unrelatedCard]) {
      expect(card).not.toHaveAttribute("data-highlight");
    }
    for (const edge of Array.from(container.querySelectorAll(".react-flow__edge"))) {
      expect(edge).not.toHaveAttribute("data-highlight");
    }
    expect(layout).toHaveBeenCalledTimes(1);
  });

  it("opens the detail sheet on node click without calling window.open, showing raw title, labels, blocks-only relations, and GitHub link", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const graph: Graph = {
      nodes: [
        { number: 1, title: "[alpha] Spec: Overview", url: "https://github.com/acme/widgets/issues/1", state: "OPEN", kind: "spec", mark: "reviewed", frontier: false, external: false },
        { number: 7, title: "Gate", url: "https://github.com/other/repo/issues/7", state: "CLOSED", kind: "external", frontier: false, external: true, repo: "other/repo" },
        { number: 12, title: "[alpha] Ticket: Build sheet", url: "https://github.com/acme/widgets/issues/12", state: "OPEN", kind: "ticket", mark: "blocked", frontier: true, external: false },
        { number: 15, title: "[alpha] Ticket: Ship it", url: "https://github.com/acme/widgets/issues/15", state: "OPEN", kind: "ticket", mark: "blocked", frontier: false, external: false },
        { number: 55, title: "Pull request #55", url: "https://github.com/acme/widgets/pull/55", state: "OPEN", kind: "pr", mark: "open", frontier: false, external: false },
      ],
      edges: [
        { from: 1, to: 12, kind: "process" },
        { from: 7, to: 12, kind: "blocks" },
        { from: 12, to: 15, kind: "blocks" },
        { from: 12, to: 55, kind: "process" },
      ],
    };
    const issues: Issue[] = [
      {
        number: 12,
        title: "[alpha] Ticket: Build sheet",
        url: "https://github.com/acme/widgets/issues/12",
        state: "OPEN",
        kind: "ticket",
        labels: ["ship-it:ticket", "ship-it:validated", "priority:high"],
        blockers: [{ number: 7, title: "Gate", url: "https://github.com/other/repo/issues/7", state: "CLOSED" }],
        frontier: true,
      },
    ];

    render(<FlowDiagram graph={graph} issues={issues} pullRequestStale />);
    fireEvent.click(screen.getByText("Build sheet"));

    expect(open).not.toHaveBeenCalled();

    const dialog = screen.getByRole("dialog", { name: /#12 \[alpha\] Ticket: Build sheet/ });
    expect(dialog).toHaveAttribute("aria-modal", "false");
    expect(dialog).toHaveClass("fixed", "inset-y-0", "right-0", "z-50", "w-full", "max-w-md", "overflow-y-auto");
    expect(within(dialog).getByRole("heading", { name: "[alpha] Ticket: Build sheet" })).toBeInTheDocument();
    expect(within(dialog).getByText("Ticket")).toBeInTheDocument();
    expect(within(dialog).getByText("#12")).toBeInTheDocument();
    expect(dialog.querySelector("svg[aria-hidden='true']")).not.toBeNull();
    expect(dialog.querySelector(".flow-status-chip")).toHaveAttribute("data-status", "blocked");

    const ticketLabel = within(dialog).getByText("ticket");
    expect(ticketLabel).toHaveAttribute("data-label-kind", "ship-it");
    expect(within(dialog).getByText("validated")).toHaveAttribute("data-label-kind", "ship-it");
    expect(within(dialog).queryByText("ship-it:ticket")).not.toBeInTheDocument();
    const customLabel = within(dialog).getByText("priority:high");
    expect(customLabel).toHaveAttribute("data-label-kind", "other");
    expect(customLabel).toHaveClass("bg-muted", "text-muted-foreground", "border-border");

    const blockedBySection = within(dialog).getByRole("region", { name: "Blocked by" });
    expect(within(blockedBySection).getByText("#7")).toBeInTheDocument();
    expect(within(blockedBySection).getByText("Gate")).toBeInTheDocument();
    expect(blockedBySection.querySelector(".flow-status-chip")).toHaveAttribute("data-status", "done");
    expect(within(blockedBySection).queryByText("[alpha] Spec: Overview")).not.toBeInTheDocument();

    const blockingSection = within(dialog).getByRole("region", { name: "Blocking" });
    expect(within(blockingSection).getByText("#15")).toBeInTheDocument();
    expect(within(blockingSection).getByText("[alpha] Ticket: Ship it")).toBeInTheDocument();
    expect(within(blockingSection).queryByText("Pull request #55")).not.toBeInTheDocument();

    const githubLink = within(dialog).getByRole("link", { name: /Open on GitHub/ });
    expect(githubLink).toHaveAttribute("href", "https://github.com/acme/widgets/issues/12");
    expect(githubLink).toHaveAttribute("target", "_blank");
    expect(githubLink).toHaveAttribute("rel", "noopener noreferrer");

    fireEvent.click(screen.getByText("Pull request #55"));
    const prDialog = screen.getByRole("dialog", { name: /#55 Pull request #55/ });
    expect(within(prDialog).getByText("No labels")).toBeInTheDocument();
    expect(within(prDialog).getByText("stale")).toBeInTheDocument();
    expect(within(within(prDialog).getByRole("region", { name: "Blocked by" })).getByText("None")).toBeInTheDocument();
    expect(within(within(prDialog).getByRole("region", { name: "Blocking" })).getByText("None")).toBeInTheDocument();
    expect(within(prDialog).getByRole("button", { name: "Close details" })).toHaveFocus();
  });

  it("opens the detail sheet on Enter or Space, focuses the close button, and restores focus on Escape or close button click", () => {
    render(<FlowDiagram graph={flowFixture().graph} />);

    const buildCard = screen.getByRole("button", { name: "#12 Build" });
    buildCard.focus();
    const enterEvent = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    act(() => {
      buildCard.dispatchEvent(enterEvent);
    });
    expect(enterEvent.defaultPrevented).toBe(true);

    const closeButton = screen.getByRole("button", { name: "Close details" });
    expect(closeButton).toHaveFocus();

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(buildCard).toHaveFocus();

    const spaceEvent = new KeyboardEvent("keydown", { key: " ", bubbles: true, cancelable: true });
    act(() => {
      buildCard.dispatchEvent(spaceEvent);
    });
    expect(spaceEvent.defaultPrevented).toBe(true);
    expect(screen.getByRole("button", { name: "Close details" })).toHaveFocus();

    fireEvent.click(screen.getByRole("button", { name: "Close details" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(buildCard).toHaveFocus();
  });

  it("renders a diagram legend covering statuses, frontier ring, external dashed cards, and edge styles from copy.ts", () => {
    render(<FlowDiagram graph={flowFixture().graph} />);

    const legend = screen.getByRole("region", { name: DIAGRAM_LEGEND.heading });
    for (const item of DIAGRAM_LEGEND.statuses) {
      expect(within(legend).getByText(new RegExp(`^${item.label}\\b`))).toBeInTheDocument();
    }
    expect(within(legend).getByText(DIAGRAM_LEGEND.frontier.tag)).toBeInTheDocument();
    expect(within(legend).getByText(DIAGRAM_LEGEND.frontier.label)).toBeInTheDocument();
    expect(within(legend).getByText(DIAGRAM_LEGEND.external.label)).toBeInTheDocument();
    expect(within(legend).getByText(DIAGRAM_LEGEND.blocksEdge.label)).toBeInTheDocument();
    expect(within(legend).getByText(DIAGRAM_LEGEND.processEdge.label)).toBeInTheDocument();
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

