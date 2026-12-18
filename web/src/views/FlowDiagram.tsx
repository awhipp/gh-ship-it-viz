import { memo, useMemo } from "react";
import { Handle, Position, ReactFlow, type NodeProps } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { Graph } from "../api/types";
import { layoutGraph, type IssueFlowNode } from "./flowLayout";

function IssueNode({ data }: NodeProps<IssueFlowNode>) {
  const flags = [data.external ? "external" : data.mark, data.frontier ? "frontier" : undefined];
  const classes = ["diagram-node", data.mark, data.external && "external", data.frontier && "frontier"];
  return (
    <div className={classes.filter(Boolean).join(" ")}>
      <Handle type="target" position={Position.Left} isConnectable={false} />
      <p className="diagram-title">{data.label}</p>
      <p className="diagram-state">{flags.filter(Boolean).join(", ")}</p>
      <Handle type="source" position={Position.Right} isConnectable={false} />
    </div>
  );
}

const nodeTypes = { issue: IssueNode };

export const FlowDiagram = memo(function FlowDiagram({ graph }: { graph: Graph }) {
  const { nodes, edges } = useMemo(() => layoutGraph(graph), [graph]);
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
        onNodeClick={(_, node) => window.open(node.data.url, "_blank", "noopener")}
      />
    </div>
  );
});
