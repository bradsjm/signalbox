import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import type { Client, Server } from "@/api/gen/signalbox";
import { EraBadge } from "@/components/era-badge";
import { Outcome } from "@/components/outcome";
import { PresenceDot } from "@/components/presence-dot";
import { RelativeTime } from "@/components/relative-time";
import { StatePill } from "@/components/state-pill";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { agentLabel } from "@/lib/agent";
import { formatClock } from "@/lib/format";
import { SIGNALBOX_SERVER_ID, serverNames } from "@/lib/server-names";
import type { LiveState } from "@/live/live-state";
import { counters, type TopologySelection, type TopologyWindow } from "./topology-model";

/** Number of recent calls that the panel lists. */
const PANEL_CALLS = 20;

/** Props of `TopologyPanel`. */
export type TopologyPanelProps = {
  /** Selected item, or undefined while the panel is closed. */
  selection: TopologySelection | undefined;
  /** Called when the user closes the panel. */
  onClose: () => void;
  /** Clients that the page knows. */
  clients: Client[];
  /** Servers that the page knows. */
  servers: Server[];
  /** Live state with the tool edges and the recent calls. */
  live: LiveState;
  /** Window of the call counters. */
  window: TopologyWindow;
};

/** Side panel with the facts of the selected client, server, or client-to-server edge. */
export function TopologyPanel({
  selection,
  onClose,
  clients,
  servers,
  live,
  window,
}: TopologyPanelProps) {
  /** Client of the selection, if any. */
  const client = clients.find(
    (candidate) =>
      selection !== undefined && selection.kind !== "server" && candidate.id === selection.clientId,
  );
  /** Server ID of the selection, if any; it can be the built-in Signalbox tools, which no listed server has. */
  const serverId = selection !== undefined && selection.kind !== "client" ? selection.serverId : "";
  /** Listed server of the selection, if any. */
  const server = servers.find((candidate) => candidate.id === serverId);
  /** Display name of each server by ID, with the built-in Signalbox tools. */
  const names = useMemo(() => serverNames(servers), [servers]);
  /** Display name of the selected server, or empty without one. */
  const serverName = names.get(serverId) ?? "";
  /** True when the built-in Signalbox tools are selected; they have no server page and no state. */
  const signalbox = serverId === SIGNALBOX_SERVER_ID;
  /** Tool call counts on the selected path, most calls first, and the newest calls of the path. */
  const { tools, calls } = useMemo(() => {
    /** True when a record belongs to the selected path. */
    const matches = (clientId: string, recordServerId: string): boolean =>
      (!client || client.id === clientId) && (!serverName || serverId === recordServerId);
    return {
      tools: Object.values(live.toolEdges)
        .filter((edge) => matches(edge.clientId, edge.serverId))
        .map((edge) => ({
          key: `${edge.clientId}|${edge.serverId}|${edge.tool}`,
          label:
            (client
              ? ""
              : `${clients.find((c) => c.id === edge.clientId)?.name ?? edge.clientId}: `) +
            (serverName ? "" : `${names.get(edge.serverId) ?? edge.serverId} / `) +
            edge.tool,
          calls: counters(edge, window).calls,
        }))
        .filter((tool) => tool.calls > 0)
        .sort((a, b) => b.calls - a.calls),
      calls: live.recentCalls
        .filter((call) => matches(call.clientId, call.serverId))
        .slice(0, PANEL_CALLS),
    };
  }, [client, serverId, serverName, clients, names, live.toolEdges, live.recentCalls, window]);
  /** Live facts of the client. */
  const clientLive = client ? live.clients[client.id] : undefined;
  /** Live facts of the server. */
  const serverLive = server ? live.servers[server.id] : undefined;
  return (
    <Sheet open={selection !== undefined} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>
            {selection?.kind === "edge"
              ? `${client?.name ?? ""} to ${serverName}`
              : (client?.name ?? (serverName || "Details"))}
          </SheetTitle>
          <SheetDescription>
            {selection?.kind === "edge"
              ? "Route from a client to a server."
              : selection?.kind === "client"
                ? "Client"
                : signalbox
                  ? "Built-in tools"
                  : "Server"}
          </SheetDescription>
        </SheetHeader>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4 px-4 pb-4">
          {client ? (
            <section aria-labelledby="topology-client" className="grid gap-1">
              <h3 id="topology-client" className="sb-heading">
                <Link
                  to="/clients/$clientId"
                  params={{ clientId: client.id }}
                  search={{ tab: "overview" }}
                  className="text-link hover:underline"
                >
                  Client {client.name}
                </Link>
              </h3>
              <dl className="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-1">
                <dt className="text-muted-foreground">Presence</dt>
                <dd>
                  <PresenceDot presence={clientLive?.presence} />
                </dd>
                <dt className="text-muted-foreground">Agent</dt>
                <dd>{agentLabel(clientLive?.agentName, clientLive?.agentVersion)}</dd>
                <dt className="text-muted-foreground">Era</dt>
                <dd>
                  <EraBadge era={clientLive?.era} />
                </dd>
                <dt className="text-muted-foreground">Last seen</dt>
                <dd>
                  <RelativeTime iso={clientLive?.lastSeen} />
                </dd>
              </dl>
            </section>
          ) : null}
          {server ? (
            <section aria-labelledby="topology-server" className="grid gap-1">
              <h3 id="topology-server" className="sb-heading">
                <Link
                  to="/servers/$serverId"
                  params={{ serverId: server.id }}
                  search={{ tab: "overview" }}
                  className="text-link hover:underline"
                >
                  Server {server.displayName}
                </Link>
              </h3>
              <dl className="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-1">
                <dt className="text-muted-foreground">State</dt>
                <dd>
                  <StatePill
                    state={serverLive?.state ?? server.status.state}
                    healthy={serverLive?.healthy ?? server.status.healthy}
                  />
                </dd>
                <dt className="text-muted-foreground">Tools</dt>
                <dd>{server.capabilities.tools}</dd>
              </dl>
            </section>
          ) : null}
          <section aria-labelledby="topology-panel-tools" className="grid gap-1">
            <h3 id="topology-panel-tools" className="sb-heading">
              Calls per tool
            </h3>
            {tools.length === 0 ? (
              <p className="text-muted-foreground">No calls in the window.</p>
            ) : (
              <ul className="grid gap-0.5">
                {tools.map((tool) => (
                  <li key={tool.key} className="flex justify-between gap-2">
                    <span className="truncate font-mono text-xs">{tool.label}</span>
                    <span className="tabular-nums">{tool.calls}</span>
                  </li>
                ))}
              </ul>
            )}
          </section>
          <section aria-labelledby="topology-calls" className="grid gap-1">
            <h3 id="topology-calls" className="sb-heading">
              Recent calls
            </h3>
            {calls.length === 0 ? (
              <p className="text-muted-foreground">No recent calls.</p>
            ) : (
              <ul className="grid gap-0.5">
                {calls.map((call) => (
                  <li key={call.id} className="flex items-center gap-2 text-xs">
                    <time dateTime={call.startedAt} className="text-ink-2 tabular-nums">
                      {formatClock(call.startedAt)}
                    </time>
                    <span className="truncate font-mono">{call.name}</span>
                    <span className="ml-auto">
                      <Outcome outcome={call.outcome} />
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      </SheetContent>
    </Sheet>
  );
}
