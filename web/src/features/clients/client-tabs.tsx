import { useQueries, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { type ReactNode, useMemo } from "react";
import { toast } from "sonner";
import {
  type Client,
  getGetClientQueryKey,
  getGetServerCapabilitiesQueryOptions,
  getListClientsQueryKey,
  type Server,
  type ToolInfo,
  useGetProfile,
  useGetSettings,
  useListServers,
  useUpdateClient,
} from "@/api/gen/signalbox";
import { EraBadge } from "@/components/era-badge";
import { LoadError } from "@/components/load-error";
import { RelativeTime } from "@/components/relative-time";
import { Skeleton } from "@/components/ui/skeleton";
import { ConnectPanel } from "@/features/connect/connect-panel";
import { DestructiveCount, destructiveCount, ToolChips } from "@/features/profiles/tool-chips";
import { useProfilePreview } from "@/features/profiles/use-profile-preview";
import { agentLabel } from "@/lib/agent";
import { SIGNALBOX_SERVER_ID, SIGNALBOX_SERVER_NAME } from "@/lib/server-names";
import { useLive } from "@/live/live-store";
import { ClientForm } from "./client-form";

/** Props of every client detail tab. */
export type ClientTabProps = {
  /** Client that the page shows. */
  client: Client;
};

/** Overview tab: the stored and live facts of the client, then the edit form. */
export function ClientOverviewTab({ client }: ClientTabProps) {
  /** Query client that refreshes the client after a save. */
  const queryClient = useQueryClient();
  /** Mutation that saves the name, description, and profile. */
  const update = useUpdateClient();
  /** Live facts of the client; undefined until the gateway has seen a request from it. */
  const live = useLive((state) => state.clients[client.id]);
  /** Fact rows of the inset group; the header shows the presence. */
  const facts: [string, ReactNode][] = [
    ["Agent", agentLabel(live?.agentName, live?.agentVersion)],
    ["Era", <EraBadge key="era" era={live?.era} />],
    [
      "Source IP",
      <span key="ip" className="font-mono tabular-nums">
        {live?.sourceIp || "-"}
      </span>,
    ],
    ["Protocol version", live?.protocolVersion || "-"],
    ["Last seen", <RelativeTime key="seen" iso={live?.lastSeen} />],
    [
      "Open sessions",
      <span key="sessions" className="tabular-nums">
        {live?.openSessions ?? 0}
      </span>,
    ],
    ["Created", <RelativeTime key="created" iso={client.createdAt} />],
  ];
  return (
    <section className="grid max-w-2xl gap-6" aria-labelledby="client-overview-heading">
      <h2 id="client-overview-heading" className="sr-only">
        Overview
      </h2>
      <dl className="sb-inset-group m-0">
        {facts.map(([label, value]) => (
          <div
            key={label}
            className="sb-inset-row flex min-h-10 items-center justify-between gap-4 px-4 py-2 text-sm"
          >
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-right">{value}</dd>
          </div>
        ))}
      </dl>
      <ClientForm
        initial={{
          name: client.name,
          description: client.description,
          profileId: client.profileId,
        }}
        submitLabel="Save"
        onSubmit={async (values) => {
          await update.mutateAsync({ id: client.id, data: values });
          await Promise.all([
            queryClient.invalidateQueries({ queryKey: getGetClientQueryKey(client.id) }),
            queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() }),
          ]);
          toast.success("Client saved.");
        }}
      />
    </section>
  );
}

/** Connect tab: the setup snippets with the token placeholder, because the token is shown once. */
export function ClientConnectTab() {
  return (
    <section className="grid grid-cols-1 gap-3" aria-labelledby="client-connect-heading">
      <h2 id="client-connect-heading" className="sr-only">
        Connect
      </h2>
      <ConnectPanel />
    </section>
  );
}

/** Tools of one server that a profile exposes. */
type ServerGroup = {
  /** Server of the tools. */
  server: Server;
  /** Exposed tools of the server, in the order of the preview. */
  tools: ToolInfo[];
};

/**
 * Groups exposed tool names by server. The exposed name of a tool is the server slug, the tool
 * name separator, and the tool name, so each listed tool maps back to its server exactly. A name
 * with the prefix of the built-in Signalbox tools that no listed tool produces lands in
 * `signalbox` without its prefix; any other name lands in `unknown`.
 */
function groupTools(
  names: string[],
  servers: Server[],
  toolsByServer: ToolInfo[][],
  separator: string,
): { groups: ServerGroup[]; signalbox: string[]; unknown: string[] } {
  /** Server and tool of every exposed name that a listed tool produces. */
  const byName = new Map<string, { server: Server; tool: ToolInfo }>();
  servers.forEach((server, index) => {
    /** One tool of the server. */
    for (const tool of toolsByServer[index] ?? []) {
      byName.set(`${server.slug}${separator}${tool.name}`, { server, tool });
    }
  });
  /** Groups by server ID, in the order of their first tool. */
  const groups = new Map<string, ServerGroup>();
  /** Names of the built-in Signalbox tools, without their prefix. */
  const signalbox: string[] = [];
  /** Names without a listed tool. */
  const unknown: string[] = [];
  /** Prefix of the exposed names of the built-in Signalbox tools. */
  const signalboxPrefix = `${SIGNALBOX_SERVER_ID}${separator}`;
  /** One exposed name. */
  for (const name of names) {
    /** Server and tool of the name, if a listed tool produces it. */
    const match = byName.get(name);
    if (!match) {
      if (name.startsWith(signalboxPrefix)) {
        signalbox.push(name.slice(signalboxPrefix.length));
      } else {
        unknown.push(name);
      }
      continue;
    }
    /** Group of the server so far. */
    const group = groups.get(match.server.id) ?? { server: match.server, tools: [] };
    group.tools.push(match.tool);
    groups.set(match.server.id, group);
  }
  return {
    groups: [...groups.values()].sort((a, b) =>
      a.server.displayName.localeCompare(b.server.displayName),
    ),
    signalbox,
    unknown,
  };
}

/** Access tab: the tools that the client's profile exposes, grouped by server with their annotations. */
export function ClientAccessTab({ client }: ClientTabProps) {
  /** Profile of the client, for its rules and name. */
  const profile = useGetProfile(client.profileId);
  /** Tools that the profile rules expose. */
  const preview = useProfilePreview(
    client.profileId,
    profile.data ? (profile.data.rules ?? []) : undefined,
  );
  /** Servers, to group the exposed names. */
  const servers = useListServers();
  /** Settings with the tool name separator of the exposed names. */
  const settings = useGetSettings();
  /** Tools of every server from its cached capabilities, for the annotations. */
  const capabilities = useQueries({
    queries: (servers.data ?? []).map((server) => getGetServerCapabilitiesQueryOptions(server.id)),
    combine: (results) => ({
      pending: results.some((result) => result.isPending),
      // A failed background refetch keeps its earlier data, so only a failure without data blocks.
      failed: results.filter((result) => result.isError && !result.data),
      tools: results.map((result) => result.data?.tools ?? []),
    }),
  });
  /** Exposed tools grouped by server; undefined while a query loads. */
  const grouped = useMemo(
    () =>
      preview.data && servers.data && settings.data && !capabilities.pending
        ? groupTools(
            preview.data.tools ?? [],
            servers.data,
            capabilities.tools,
            settings.data.toolSeparator,
          )
        : undefined,
    [preview.data, servers.data, settings.data, capabilities.pending, capabilities.tools],
  );
  /** Queries that the tab needs. */
  const required = [profile, preview, servers, settings, ...capabilities.failed];
  /** Number of exposed tools. */
  const total = preview.data?.tools?.length ?? 0;
  /** Number of servers with exposed tools; the built-in Signalbox tools count as one. */
  const serverCount = grouped ? grouped.groups.length + (grouped.signalbox.length > 0 ? 1 : 0) : 0;
  return (
    <section className="grid grid-cols-1 gap-5" aria-labelledby="client-access-heading">
      <h2 id="client-access-heading" className="sr-only">
        Access
      </h2>
      {profile.data ? (
        <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
          <span className="text-muted-foreground">Profile</span>
          <Link
            to="/profiles/$profileId"
            params={{ profileId: client.profileId }}
            className="font-medium text-link hover:underline"
          >
            {profile.data.name}
          </Link>
          {grouped ? (
            <span className="text-muted-foreground tabular-nums">
              {total} {total === 1 ? "tool" : "tools"} on {serverCount}{" "}
              {serverCount === 1 ? "server" : "servers"}
            </span>
          ) : null}
        </p>
      ) : null}
      {required.some((query) => query.isError) ? (
        <LoadError queries={required} className="max-w-md" />
      ) : !grouped ? (
        <Skeleton className="h-48 max-w-2xl" />
      ) : total === 0 ? (
        <p className="text-sm text-muted-foreground">The profile exposes no tools.</p>
      ) : (
        <div className="grid items-start gap-5 xl:grid-cols-2">
          {grouped.groups.map(({ server, tools }) => (
            <section
              key={server.id}
              aria-labelledby={`access-${server.id}`}
              className="grid min-w-0 gap-1.5"
            >
              <div className="flex items-baseline gap-2 px-1">
                <h3 id={`access-${server.id}`} className="sb-heading">
                  <Link
                    to="/servers/$serverId"
                    params={{ serverId: server.id }}
                    search={{ tab: "tools" }}
                    className="hover:underline"
                  >
                    {server.displayName}
                  </Link>
                </h3>
                <span className="text-xs text-muted-foreground tabular-nums">
                  {tools.length} {tools.length === 1 ? "tool" : "tools"}
                </span>
                <span className="ml-auto">
                  <DestructiveCount count={destructiveCount(tools)} />
                </span>
              </div>
              <ul className="sb-inset-group m-0">
                {tools.map((tool) => (
                  <li
                    key={tool.name}
                    className="sb-inset-row flex min-h-9 flex-wrap items-center gap-x-2 gap-y-1 px-3.5 py-1.5"
                  >
                    <span className="mr-auto font-mono text-xs break-all">{tool.name}</span>
                    <ToolChips tool={tool} />
                  </li>
                ))}
              </ul>
            </section>
          ))}
          {grouped.signalbox.length > 0 ? (
            <section aria-labelledby="access-signalbox" className="grid min-w-0 gap-1.5">
              <div className="flex items-baseline gap-2 px-1">
                {/* The built-in tools have no server page, so the heading is not a link. */}
                <h3 id="access-signalbox" className="sb-heading">
                  {SIGNALBOX_SERVER_NAME}
                </h3>
                <span className="text-xs text-muted-foreground tabular-nums">
                  {grouped.signalbox.length} {grouped.signalbox.length === 1 ? "tool" : "tools"}
                </span>
              </div>
              <ul className="sb-inset-group m-0">
                {grouped.signalbox.map((name) => (
                  <li
                    key={name}
                    className="sb-inset-row flex min-h-9 items-center px-3.5 py-1.5 font-mono text-xs break-all"
                  >
                    {name}
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
          {grouped.unknown.length > 0 ? (
            <section aria-labelledby="access-unknown" className="grid min-w-0 gap-1.5">
              <h3 id="access-unknown" className="sb-heading px-1">
                Other tools
              </h3>
              <ul className="sb-inset-group m-0">
                {grouped.unknown.map((name) => (
                  <li key={name} className="sb-inset-row px-3.5 py-2 font-mono text-xs break-all">
                    {name}
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
        </div>
      )}
    </section>
  );
}
