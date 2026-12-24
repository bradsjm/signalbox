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
import { BrandMark } from "@/features/shell/brand-mark";
import { agentLabel } from "@/lib/agent";
import { formatLatency, formatRelative } from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  buildTopology,
  type ClientNodeData,
  type RouteEdgeData,
  relatedIds,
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

/** Selection and isolation state that the node cards and edges read; the graph provides it. */
type SelectState = {
  /** Select handler that the node cards and edge labels call. */
  onSelect: (selection: TopologySelection) => void;
  /** Item that the side panel shows, or undefined when the panel is closed. */
  selected?: TopologySelection;
  /** Isolates the routes of a client or server node while the user points at it; undefined ends it. */
  onIsolate: (nodeId: string | undefined) => void;
  /** IDs of the nodes and edges that keep their look; undefined while no node is isolated. */
  isolated?: Set<string>;
};

/** Selection state of the graph; the default is a graph without a panel. */
const SelectContext = createContext<SelectState>({ onSelect: () => {}, onIsolate: () => {} });

/** Classes of a node, edge line, or edge label that fades while other routes are isolated. */
const FADE = "transition-opacity duration-150";

/** Classes of a faded item. */
const FADED = "opacity-20";

/** True when two selections name the same client, server, or route. */
function sameSelection(a: TopologySelection, b: TopologySelection | undefined): boolean {
  if (!b || a.kind !== b.kind) {
    return false;
  }
  if (a.kind === "client" && b.kind === "client") {
    return a.clientId === b.clientId;
  }
  if (a.kind === "server" && b.kind === "server") {
    return a.serverId === b.serverId;
  }
  return (
    a.kind === "edge" && b.kind === "edge" && a.clientId === b.clientId && a.serverId === b.serverId
  );
}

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
  /** Select handler, the selected item, and the isolated routes of the graph. */
  const { onSelect, selected, isolated } = useContext(SelectContext);
  /** Pulse animation state of this edge. */
  const { dots, glow } = useEdgePulses(data?.pulses ?? []);
  /** SVG path and the label spot. */
  const [path] = getStraightPath({ sourceX, sourceY, targetX, targetY });
  if (!data) {
    return null;
  }
  /** Place of the label on the line. */
  const at = data.labelAt;
  /** Selection that a click on the label makes; a tool edge selects nothing. */
  const selection: TopologySelection | undefined = data.clientId
    ? { kind: "edge", clientId: data.clientId, serverId: data.serverId }
    : undefined;
  /** True while other routes are isolated. */
  const faded = isolated !== undefined && !isolated.has(id);
  /**
   * Class of the line: Selection Blue while the side panel shows this route, and Ink 2 while it is
   * isolated, except that a line with errors stays red.
   */
  const lineClass = cn(
    FADE,
    faded && FADED,
    isolated?.has(id) && data.errors60s === 0 && "sb-edge-isolated",
    selection && sameSelection(selection, selected) && "sb-edge-selected",
    glow && "edge-glow",
  );
  if (data.calls === 0) {
    // An idle edge is only its line: a click on it still opens the route, and the Table view lists
    // every route with its count.
    return (
      <BaseEdge
        id={id}
        path={path}
        style={style}
        interactionWidth={interactionWidth}
        className={lineClass}
      />
    );
  }
  /** Label text and style, shared by the button and the plain variant: a Panel chip with Caption text. */
  const labelClass =
    "inline-flex min-h-5 items-center rounded-xs border border-border bg-card px-1.5 text-2xs font-medium text-ink-2 tabular-nums";
  /** Label position in the viewport. */
  const labelStyle = {
    transform: `translate(-50%, -50%) translate(${sourceX + (targetX - sourceX) * at}px, ${sourceY + (targetY - sourceY) * at}px)`,
  };
  /** Test ID of the label. */
  const testId = data.clientId
    ? `edge-label-${data.clientId}-${data.serverId}`
    : `edge-label-${data.serverId}-${data.tool}`;
  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        style={style}
        interactionWidth={interactionWidth}
        className={lineClass}
      />
      {dots.map((start) => (
        <circle key={start} r={4} className={cn("fill-foreground", FADE, faded && FADED)}>
          <animateMotion dur={`${DOT_MS}ms`} repeatCount="1" path={path} />
        </circle>
      ))}
      <EdgeLabelRenderer>
        <div
          className={cn("nodrag nopan pointer-events-auto absolute", FADE, faded && FADED)}
          style={labelStyle}
        >
          <Tooltip>
            {selection ? (
              <TooltipTrigger
                render={
                  <button
                    type="button"
                    data-testid={testId}
                    className={cn(
                      labelClass,
                      "cursor-pointer outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring",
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
  /** ID of the graph node. */
  nodeId: string;
  /** Selection that a click, Enter, or Space makes. */
  selection: TopologySelection;
  /** Content of the card. */
  children: ReactNode;
};

/**
 * Card of a client or server node: one button named by its content, so the keyboard reaches it
 * with Tab and opens the details with Enter or Space, as a click does. While the pointer or the
 * keyboard focus is on the card, the graph isolates its routes.
 */
function NodeCard({ nodeId, selection, children }: NodeCardProps) {
  /** Select handler, the selected item, and the isolated routes of the graph. */
  const { onSelect, selected, onIsolate, isolated } = useContext(SelectContext);
  return (
    <button
      type="button"
      aria-current={sameSelection(selection, selected) || undefined}
      className={cn(
        "block min-h-14 w-60 cursor-pointer rounded-md border border-border bg-card px-3 py-2 text-left text-card-foreground shadow-1 outline-none transition-[color,background-color,border-color,opacity] duration-150 hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring aria-[current=true]:border-selection aria-[current=true]:bg-selection-soft",
        isolated && !isolated.has(nodeId) && FADED,
      )}
      onClick={() => onSelect(selection)}
      onPointerEnter={(event) => {
        // A tap opens the details; a fade for the time of the tap would only flicker.
        if (event.pointerType !== "touch") {
          onIsolate(nodeId);
        }
      }}
      onPointerLeave={() => onIsolate(undefined)}
      onFocus={(event) => {
        if (event.currentTarget.matches(":focus-visible")) {
          onIsolate(nodeId);
        }
      }}
      onBlur={() => onIsolate(undefined)}
    >
      {children}
    </button>
  );
}

/** Client node: name, agent label, presence, and era. */
function ClientNode({ id, data }: NodeProps<TopologyNode>) {
  /** Typed data of the node. */
  const client = data as ClientNodeData;
  return (
    <>
      <NodeCard nodeId={id} selection={{ kind: "client", clientId: client.clientId }}>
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

/**
 * Server node: icon, name, kind icon, state, and tool count. The built-in Signalbox tools show the
 * brand mark and "Built-in" instead, because the gateway serves them and their tool count
 * depends on the profile of each client.
 */
function ServerNode({ id, data }: NodeProps<TopologyNode>) {
  /** Typed data of the node. */
  const server = data as ServerNodeData;
  /** Icon of the server source kind. */
  const KindIcon = KIND_ICONS[server.kind] ?? ServerKindIcon;
  return (
    <>
      <Handle type="target" position={Position.Left} isConnectable={false} className="opacity-0" />
      <NodeCard nodeId={id} selection={{ kind: "server", serverId: server.serverId }}>
        {server.builtIn ? (
          <>
            <span className="flex items-center gap-2">
              <BrandMark className="size-4 rounded-[4px]" />
              <span className="truncate font-medium">{server.name}</span>
            </span>
            <span className="flex min-h-5.5 items-center text-xs text-muted-foreground">
              Built-in
            </span>
          </>
        ) : (
          <>
            <span className="flex items-center gap-2">
              <ServerIcon name={server.icon} src={server.iconSrc} />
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
          </>
        )}
      </NodeCard>
      <Handle type="source" position={Position.Right} isConnectable={false} className="opacity-0" />
    </>
  );
}

/** Tool node: the tool name. */
function ToolNode({ id, data }: NodeProps<TopologyNode>) {
  /** Isolated routes of the graph. */
  const { isolated } = useContext(SelectContext);
  /** Typed data of the node. */
  const tool = data as ToolNodeData;
  return (
    <div
      className={cn(
        "flex min-h-14 w-60 items-center rounded-md border border-border bg-card px-3 text-card-foreground shadow-1",
        FADE,
        isolated && !isolated.has(id) && FADED,
      )}
    >
      <Handle type="target" position={Position.Left} isConnectable={false} className="opacity-0" />
      <span className="truncate font-mono text-xs">{tool.tool}</span>
    </div>
  );
}

/** Gateway node: a Panel pill with the brand tile above the gap that the client-to-server edges span. */
function GatewayNode() {
  return (
    <div className="flex h-full w-full items-center justify-center gap-2 rounded-full border border-border bg-card shadow-1">
      <BrandMark className="size-5 rounded-xs" />
      <span className="sb-heading text-foreground">Signalbox</span>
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
    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-2xs font-medium text-muted-foreground">
      <li>Line width: call rate</li>
      <li>Dashed line: call in flight</li>
      <li>Red line: errors in the last minute</li>
    </ul>
  );
}

/** Props of `TopologyGraph`. */
export type TopologyGraphProps = TopologyInput & {
  /** Called when the user selects a client, server, or edge. */
  onSelect: (selection: TopologySelection) => void;
  /** Item that the side panel shows; its node or route takes the selected look. */
  selected?: TopologySelection;
};

/** React Flow view of the topology: clients, the gateway, servers, and optionally tools. */
export function TopologyGraph({
  onSelect,
  selected,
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
  /**
   * Node whose routes are isolated, with the layout it belongs to: after a change of the shown
   * nodes, the pointer leaves the old card without an event, so the old isolation ends here.
   */
  const [isolation, setIsolation] = useState<{ nodeId: string; layoutKey: string }>();
  if (isolation && isolation.layoutKey !== layoutKey) {
    setIsolation(undefined);
  }
  /** Selection and isolation state for the node cards and edges; a new object only when an input changes. */
  const selectState = useMemo(
    () => ({
      onSelect,
      selected,
      onIsolate: (nodeId: string | undefined) =>
        setIsolation(nodeId ? { nodeId, layoutKey } : undefined),
      isolated: isolation && relatedIds(topology.edges, isolation.nodeId),
    }),
    [onSelect, selected, isolation, layoutKey, topology.edges],
  );
  return (
    <SelectContext.Provider value={selectState}>
      {/* The graph fills the height that the parent flex column leaves. */}
      <div className="flex min-h-0 flex-1 flex-col gap-2">
        <div className="sb-diagram-well relative min-h-80 w-full flex-1 overflow-hidden">
          {/* The flow fills the box; absolute positioning gives it a definite height. */}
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
              maxZoom={2}
              nodesDraggable={false}
              nodesConnectable={false}
              nodesFocusable={false}
              edgesFocusable={false}
              onEdgeClick={(_, edge: TopologyEdge) => {
                if (edge.data?.clientId) {
                  onSelect({
                    kind: "edge",
                    clientId: edge.data.clientId,
                    serverId: edge.data.serverId,
                  });
                }
              }}
            >
              <FitOnMeasure />
              <Controls
                showInteractive={false}
                orientation="horizontal"
                fitViewOptions={FIT_OPTIONS}
              />
            </ReactFlow>
          </div>
        </div>
        <Legend />
      </div>
    </SelectContext.Provider>
  );
}
