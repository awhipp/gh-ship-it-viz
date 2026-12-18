import { describe, it, expect, vi, afterEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { FlowDiagram } from "./FlowDiagram";
import * as flowLayout from "./flowLayout";
import { flowFixture } from "../test/fixtures";

describe("FlowDiagram", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("styles each node with its mark, frontier, and external flags", () => {
    render(<FlowDiagram graph={flowFixture().graph} />);

    const build = screen.getByText("#12 Build").closest(".diagram-node");
    expect(build).toHaveClass("blocked", "frontier");
    expect(build).toHaveTextContent("blocked, frontier");
    expect(screen.getByText("#7 Gate").closest(".diagram-node")).toHaveClass("external");
  });

  it("opens an issue's URL in a new tab when its node is clicked", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    render(<FlowDiagram graph={flowFixture().graph} />);

    fireEvent.click(screen.getByText("#12 Build"));

    expect(open).toHaveBeenCalledWith(
      "https://github.com/acme/widgets/issues/12",
      "_blank",
      "noopener",
    );
  });

  it("runs the layout once for a graph object and not again when it is passed back", () => {
    const layout = vi.spyOn(flowLayout, "layoutGraph");
    const graph = flowFixture().graph;
    const { rerender } = render(<FlowDiagram graph={graph} />);

    rerender(<FlowDiagram graph={graph} />);

    expect(layout).toHaveBeenCalledTimes(1);
  });

  it("runs the layout again when it receives a new graph object", () => {
    const layout = vi.spyOn(flowLayout, "layoutGraph");
    const { rerender } = render(<FlowDiagram graph={flowFixture().graph} />);

    rerender(<FlowDiagram graph={flowFixture().graph} />);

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
