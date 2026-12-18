import { describe, it, expect } from "vitest";
import { layoutGraph } from "./flowLayout";
import { flowFixture } from "../test/fixtures";

describe("layoutGraph", () => {
  it("gives each graph node an id, a label, and a URL", () => {
    const { nodes } = layoutGraph(flowFixture().graph);

    expect(nodes.map((n) => n.id).sort()).toEqual(["11", "12", "7"]);
    expect(nodes.find((n) => n.id === "12")?.data).toMatchObject({
      label: "#12 Build",
      url: "https://github.com/acme/widgets/issues/12",
    });
  });

  it("places a blocker to the left of the ticket it blocks", () => {
    const { nodes } = layoutGraph(flowFixture().graph);
    const gate = nodes.find((n) => n.id === "7");
    const build = nodes.find((n) => n.id === "12");

    expect(gate?.position.x).toBeLessThan(build?.position.x ?? 0);
  });

  it("draws one edge from each blocker to the ticket it blocks", () => {
    const { edges } = layoutGraph(flowFixture().graph);

    expect(edges).toEqual([expect.objectContaining({ source: "7", target: "12" })]);
  });
});
