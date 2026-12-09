import {
  BaseEdge,
  Controls,
  EdgeLabelRenderer,
  type EdgeProps,
  getStraightPath,
  Handle,
  type NodeProps,
  Position,
  ReactFlow,
  useNodesInitialized,
  useReactFlow,
  useViewportStore,
} from "@xyflow/react";
import { type Cloud, Container, Globe, Package, Server as ServerKindIcon } from "lucide-react";
import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { EraBadge } from "@/components/era-badge";
import { PresenceDot } from "@/components/presence-dot";
import { StatePill } from "@/components/state-pill";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { ServerIcon } from "@/features/servers/server-icon";
import { agentLabel } from "@/lib/agent";
import { formatLatency, formatRelative } from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  buildTopology,
  type ClientNodeData,
  type RouteEdgeData,
  type ServerNodeData,
  type ToolNodeData,
  type TopologyEdge,
  type TopologyInput,
  type TopologyNode,
  type TopologySelection,
} from "./topology-model";

/** Finished calls per second above which an edge shows a steady glow instead of single dots. */
const GLOW_ABOVE = 4;

/** Shortest time in milliseconds between two pulse dots on one edge, which caps the rate at 4 per second. */
const DOT_GAP_MS = 250;

/** Duration in milliseconds of one pulse dot along its edge. */
const DOT_MS = 800;

/** Window in milliseconds in which the finished calls of an edge count toward the glow. */
const GLOW_WINDOW_MS = 1000;

/**
 * Fit of the view: a pixel margin around the nodes (React Flow 13 reads a plain number as pixels),
 * with a deeper bottom margin that clears the zoom controls and the attribution, and no zoom above
 * 100% so the cards keep their size.
 */
const FIT_OPTIONS = { padding: { top: 24, x: 32, bottom: 56 }, maxZoom: 1 } as const;

/** Select handler that the edge labels call; the graph provides it. */
const SelectContext = createContext<((selection: TopologySelection) => void) | undefined>(
  undefined,
);

/** Icon of each server source kind. */
const KIND_ICONS: Record<string, typeof Cloud> = {
  "container-stdio": Container,
  "container-http": Container,
  package: Package,
  remote: Globe,
};

/** Returns the label text of an edge: `1 call` or `<n> calls`. */
function callsLabel(calls: number): string {
  return calls === 1 ? "1 call" : `${calls} calls`;
}

/**
 * Runs the pulse animations of one edge. Each new entry in `pulses` starts one dot, at most one
 * every `DOT_GAP_MS`. More than `GLOW_ABOVE` calls in the last second give a steady glow instead.
 * Entries that exist when the edge first renders do not replay.
 */
function useEdgePulses(pulses: number[]): { dots: number[]; glow: boolean } {
  /** Newest pulse time that the edge has handled. */
  const seen = useRef(Math.max(0, ...pulses));
  /** Time of the last dot start. */
  const lastDot = useRef(0);
  /** Start times of the dots that are running; each is the key of its animation. */
  const [dots, setDots] = useState<number[]>([]);
  /** True while the edge glows. */
  const [glow, setGlow] = useState(false);
  /** Timers that the hook owns, cleared on unmount. */
  const timers = useRef(new Set<ReturnType<typeof setTimeout>>());
  /** Timer that ends the glow. */
  const glowTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => {
    /** Pulses that arrived since the last run. */
    const fresh = pulses.filter((time) => time > seen.current);
    if (fresh.length === 0) {
      return;
    }
    seen.current = Math.max(...fresh);
    /** Current time. */
    const now = Date.now();
    if (pulses.filter((time) => time > now - GLOW_WINDOW_MS).length > GLOW_ABOVE) {
      setGlow(true);
      clearTimeout(glowTimer.current);
      glowTimer.current = setTimeout(() => setGlow(false), GLOW_WINDOW_MS);
      return;
    }
    if (
      now - lastDot.current < DOT_GAP_MS ||
      window.matchMedia("(prefers-reduced-motion: reduce)").matches
    ) {
      return;
    }
    lastDot.current = now;
    setDots((current) => [...current, now]);
    /** Timer that removes the dot after its animation. */
    const timer = setTimeout(() => {
      timers.current.delete(timer);
      setDots((current) => current.filter((start) => start !== now));
    }, DOT_MS);
    timers.current.add(timer);
  }, [pulses]);
  useEffect(() => {
    /** Timers at the time of the cleanup. */
    const owned = timers.current;
    return () => {
      for (const timer of owned) {
        clearTimeout(timer);
      }
      clearTimeout(glowTimer.current);
    };
  }, []);
  return { dots, glow };
}

/** Tooltip body of an edge label: Calls, Errors, p95, Last tool, and Last call. */
function EdgeFacts({ data }: { data: RouteEdgeData }) {
  return (
    <dl className="grid grid-cols-[auto_auto] gap-x-3 gap-y-0.5">
      <dt>Calls</dt>
      <dd>{data.calls}</dd>
      <dt>Errors</dt>
      <dd>{data.errors}</dd>
      <dt>p95</dt>
      <dd>{data.calls === 0 ? "-" : formatLatency(data.p95Ms)}</dd>
      <dt>Last tool</dt>
      <dd>{data.lastTool || "-"}</dd>
      <dt>Last call</dt>
      <dd>{data.lastCallAt ? formatRelative(data.lastCallAt) : "-"}</dd>
    </dl>
  );
}

/** Edge of the graph: the line, its label with the call count, and the pulse dots. */
function RouteEdge({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  style,
  data,
  interactionWidth,
}: EdgeProps<TopologyEdge>) {
  /** Select handler of the graph; undefined in a read-only graph. */
  const onSelect = useContext(SelectContext);
  /** Pulse animation state of this edge. */
  const { dots, glow } = useEdgePulses(data?.pulses ?? []);
  /** SVG path and the label spot. */
  const [path] = getStraightPath({ sourceX, sourceY, targetX, targetY });
  if (!data) {
    return null;
  }
  /** Place of the label on the line. */
  const at = data.labelAt;
  if (data.calls === 0 && onSelect) {
    // On the Topology page an idle edge is only its line: a click on it still opens the route, and
    // the Table view lists every route with its count. The read-only Dashboard graph keeps its
    // "0 calls" labels, which the A5 live spec reads.
    return <BaseEdge id={id} path={path} style={style} interactionWidth={interactionWidth} />;
  }
  /** Label text and style, shared by the button and the plain variant. */
  const labelClass =
    "inline-flex min-h-6 items-center rounded-md border border-border bg-card px-1.5 py-0.5 text-xs text-card-foreground shadow-xs tabular-nums";
  /** Label position in the viewport. */
  const labelStyle = {
    transform: `translate(-50%, -50%) translate(${sourceX + (targetX - sourceX) * at}px, ${sourceY + (targetY - sourceY) * at}px)`,
  };
  /** Test ID of the label. */
  const testId = data.clientId
    ? `edge-label-${data.clientId}-${data.serverId}`
    : `edge-label-${data.serverId}-${data.tool}`;
  /** Selection that a click on the label makes; a tool edge selects nothing. */
  const selection: TopologySelection | undefined = data.clientId
    ? { kind: "edge", clientId: data.clientId, serverId: data.serverId }
    : undefined;
  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        style={style}
        interactionWidth={interactionWidth}
        className={cn(glow && "edge-glow")}
      />
      {dots.map((start) => (
        <circle key={start} r={4} className="fill-primary">
          <animateMotion dur={`${DOT_MS}ms`} repeatCount="1" path={path} />
        </circle>
      ))}
      <EdgeLabelRenderer>
        <div className="nodrag nopan pointer-events-auto absolute" style={labelStyle}>
          <Tooltip>
            {onSelect && selection ? (
              <TooltipTrigger
                render={
                  <button
                    type="button"
                    data-testid={testId}
                    className={cn(
                      labelClass,
                      "cursor-pointer outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50",
                    )}
                    aria-label={`${callsLabel(data.calls)}, ${data.clientName} to ${data.serverName}`}
                    onClick={() => onSelect(selection)}
                  />
                }
              >
                {callsLabel(data.calls)}
              </TooltipTrigger>
            ) : (
              <TooltipTrigger render={<span data-testid={testId} className={labelClass} />}>
                {callsLabel(data.calls)}
              </TooltipTrigger>
            )}
            <TooltipContent>
              <EdgeFacts data={data} />
            </TooltipContent>
          </Tooltip>
        </div>
      </EdgeLabelRenderer>
    </>
  );
}

/** Props of `NodeCard`. */
type NodeCardProps = {
  /** Selection that a click, Enter, or Space makes. */
  selection: TopologySelection;
  /** Content of the card. */
  children: ReactNode;
};

/**
 * Card of a client or server node. With a select handler the card is one button named by its content, so the keyboard
 * reaches it with Tab and opens the details with Enter or Space, as a click does. Without a
 * handler (the read-only Dashboard graph) it is a plain block.
 */
function NodeCard({ selection, children }: NodeCardProps) {
  /** Select handler of the graph. */
  const onSelect = useContext(SelectContext);
  /** Classes of the card. */
  const className =
    "block min-h-14 w-60 rounded-lg border border-border bg-card px-3 py-2 text-left text-card-foreground shadow-[inset_0_1px_0_var(--specular),0_1px_2px_rgb(0_0_0/0.06)]";
  if (!onSelect) {
    return <div className={className}>{children}</div>;
  }
  return (
    <button
      type="button"
      className={cn(
        className,
        "cursor-pointer hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50 outline-none",
      )}
      onClick={() => onSelect(selection)}
    >
      {children}
    </button>
  );
}

/** Client node: name, agent label, presence, and era. */
function ClientNode({ data }: NodeProps<TopologyNode>) {
  /** Typed data of the node. */
  const client = data as ClientNodeData;
  return (
    <>
      <NodeCard selection={{ kind: "client", clientId: client.clientId }}>
        <span className="flex items-center justify-between gap-2">
          <span className="truncate font-medium">{client.name}</span>
          <EraBadge era={client.era} />
        </span>
        <span className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <span className="truncate">{agentLabel(client.agentName, client.agentVersion)}</span>
          <PresenceDot presence={client.presence} />
        </span>
      </NodeCard>
      <Handle type="source" position={Position.Right} isConnectable={false} className="opacity-0" />
    </>
  );
}

/** Server node: icon, name, kind icon, state, and tool count. */
function ServerNode({ data }: NodeProps<TopologyNode>) {
  /** Typed data of the node. */
  const server = data as ServerNodeData;
  /** Icon of the server source kind. */
  const KindIcon = KIND_ICONS[server.kind] ?? ServerKindIcon;
  return (
    <>
      <Handle type="target" position={Position.Left} isConnectable={false} className="opacity-0" />
      <NodeCard selection={{ kind: "server", serverId: server.serverId }}>
        <span className="flex items-center gap-2">
          <ServerIcon name={server.icon} />
          <span className="truncate font-medium">{server.name}</span>
          <KindIcon
            className="ml-auto size-3.5 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
        </span>
        <span className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <StatePill state={server.state} healthy={server.healthy} />
          <span>{server.tools === 1 ? "1 tool" : `${server.tools} tools`}</span>
        </span>
      </NodeCard>
      <Handle type="source" position={Position.Right} isConnectable={false} className="opacity-0" />
    </>
  );
}

/** Tool node: the tool name. */
function ToolNode({ data }: NodeProps<TopologyNode>) {
  /** Typed data of the node. */
  const tool = data as ToolNodeData;
  return (
    <div className="flex min-h-14 w-60 items-center rounded-lg border border-border bg-card px-3 text-card-foreground shadow-xs">
      <Handle type="target" position={Position.Left} isConnectable={false} className="opacity-0" />
      <span className="truncate font-mono text-xs">{tool.tool}</span>
    </div>
  );
}

/** Gateway node: a chip above the gap that the client-to-server edges span. */
function GatewayNode() {
  return (
    <div className="flex h-full w-full items-center justify-center rounded-full border border-gateway/40 bg-gateway/10 text-xs font-medium text-gateway">
      Signalbox
    </div>
  );
}

/**
 * Fits the view once React Flow has measured the nodes, and again when the canvas changes size,
 * so no node touches the canvas edge or sits under the controls and the attribution.
 */
function FitOnMeasure() {
  /** True once every node has its measured size. */
  const initialized = useNodesInitialized();
  /** Viewport functions of the flow. */
  const { fitView } = useReactFlow();
  /** Width of the canvas in pixels. */
  const width = useViewportStore((state) => state.width);
  /** Height of the canvas in pixels. */
  const height = useViewportStore((state) => state.height);
  useEffect(() => {
    if (initialized && width > 0 && height > 0) {
      void fitView(FIT_OPTIONS);
    }
  }, [initialized, width, height, fitView]);
  return null;
}

/** Node components by node type; defined once so the graph does not remount its nodes. */
const nodeTypes = {
  client: ClientNode,
  server: ServerNode,
  tool: ToolNode,
  gateway: GatewayNode,
};

/** Edge components by edge type. */
const edgeTypes = { route: RouteEdge };

/** Legend of the line styles; it sits under the graph so it never covers an edge label. */
function Legend() {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      <li>Line width: call rate</li>
      <li>Dashed line: call in flight</li>
      <li>Red line: errors in the last minute</li>
    </ul>
  );
}

/** Props of `TopologyGraph`. */
export type TopologyGraphProps = TopologyInput & {
  /** True for the small read-only graph of the Dashboard: no controls, legend, pan, or zoom. */
  compact: boolean;
  /** Height of the graph in pixels; omit it to fill the height that the parent flex column leaves. */
  height?: number;
  /** Called when the user selects a client, server, or edge; omit it for a read-only graph. */
  onSelect?: ((selection: TopologySelection) => void) | undefined;
};

/** React Flow view of the topology: clients, the gateway, servers, and optionally tools. */
export function TopologyGraph({
  compact,
  height,
  onSelect,
  clients,
  servers,
  profiles,
  live,
  window,
  clientId,
  serverId,
  activeOnly,
  toolsOf,
}: TopologyGraphProps) {
  /** Nodes and edges for the input. */
  const topology = useMemo(
    () =>
      buildTopology({
        clients,
        servers,
        profiles,
        live,
        window,
        clientId,
        serverId,
        activeOnly,
        toolsOf,
      }),
    [clients, servers, profiles, live, window, clientId, serverId, activeOnly, toolsOf],
  );
  /**
   * Key that remounts the view, and so fits it again, when the shown clients, servers, or tool
   * server change, and once when the first tool node appears, so the tool column is in view. The
   * other tool node changes are left out: they come and go with live calls, and a remount would
   * reset the zoom of the user each time.
   */
  const layoutKey = `${toolsOf ?? ""}:${topology.nodes.some((node) => node.type === "tool")}:${topology.nodes
    .filter((node) => node.type !== "tool")
    .map((node) => node.id)
    .join(",")}`;
  return (
    <SelectContext.Provider value={onSelect}>
      <div className={height === undefined ? "flex min-h-0 flex-1 flex-col gap-2" : "grid gap-2"}>
        <div
          style={height === undefined ? undefined : { height }}
          className={cn(
            "relative w-full overflow-hidden rounded-lg border border-border",
            height === undefined && "min-h-80 flex-1",
          )}
        >
          {/* The flow fills the box; absolute positioning gives it a definite height in fill mode. */}
          <div className="absolute inset-0">
            <ReactFlow
              key={layoutKey}
              nodes={topology.nodes}
              edges={topology.edges}
              nodeTypes={nodeTypes}
              edgeTypes={edgeTypes}
              fitView
              fitViewOptions={FIT_OPTIONS}
              minZoom={0.2}
              maxZoom={compact ? 1 : 2}
              nodesDraggable={false}
              nodesConnectable={false}
              nodesFocusable={false}
              edgesFocusable={false}
              panOnDrag={!compact}
              zoomOnScroll={!compact}
              zoomOnPinch={!compact}
              zoomOnDoubleClick={!compact}
              preventScrolling={!compact}
              onEdgeClick={(_, edge: TopologyEdge) => {
                if (edge.data?.clientId) {
                  onSelect?.({
                    kind: "edge",
                    clientId: edge.data.clientId,
                    serverId: edge.data.serverId,
                  });
                }
              }}
            >
              <FitOnMeasure />
              {compact ? null : (
                <Controls
                  showInteractive={false}
                  orientation="horizontal"
                  fitViewOptions={FIT_OPTIONS}
                />
              )}
            </ReactFlow>
          </div>
        </div>
        {compact ? null : <Legend />}
      </div>
    </SelectContext.Provider>
  );
}
