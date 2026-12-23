import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { toast } from "sonner";
import {
  type Client,
  getGetClientQueryKey,
  getListClientsQueryKey,
  useGetProfile,
  useGetSettings,
  useListProfiles,
  useListServers,
  useUpdateClient,
} from "@/api/gen/signalbox";
import { FactGrid } from "@/components/fact-grid";
import { LoadError } from "@/components/load-error";
import { RelativeTime } from "@/components/relative-time";
import { Skeleton } from "@/components/ui/skeleton";
import { ConnectPanel } from "@/features/connect/connect-panel";
import { useServerTools } from "@/features/profiles/profile-editor";
import { DestructiveCount, ToolChips } from "@/features/profiles/tool-chips";
import { useProfilePreview } from "@/features/profiles/use-profile-preview";
import { agentLabel } from "@/lib/agent";
import { SIGNALBOX_SERVER_NAME } from "@/lib/server-names";
import { useLive } from "@/live/live-store";
import { groupTools } from "./access-groups";
import { ClientForm } from "./client-form";
import { clientEstimate, EXPOSURE_LABELS, effectiveExposure } from "./exposure";
import { ExposureBadge } from "./exposure-preview";

/** Props of every client detail tab. */
export type ClientTabProps = {
  /** Client that the page shows. */
  client: Client;
};

/** Overview tab: the stored and live facts of the client. */
export function ClientOverviewTab({ client }: ClientTabProps) {
  /** Profiles, for the profile name and the automatic exposure mode. */
  const profiles = useListProfiles();
  /** Profile of the client; undefined while the list loads. */
  const profile = profiles.data?.find((candidate) => candidate.id === client.profileId);
  /** Live facts of the client; undefined until the gateway has seen a request from it. */
  const live = useLive((state) => state.clients[client.id]);
  /** Fact rows; the header shows the presence. */
  const facts: [string, ReactNode][] = [
    [
      "Profile",
      profile ? (
        <Link
          key="profile"
          to="/profiles/$profileId"
          params={{ profileId: profile.id }}
          className="text-link hover:underline"
        >
          {profile.name}
        </Link>
      ) : (
        "-"
      ),
    ],
    ["Agent", agentLabel(live?.agentName, live?.agentVersion)],
    [
      "Protocol",
      live?.protocolVersion ? `${live.protocolVersion} (${live.era})` : live?.era || "-",
    ],
    [
      "Source IP",
      <span key="ip" className="font-mono tabular-nums">
        {live?.sourceIp || "-"}
      </span>,
    ],
    ["Last seen", <RelativeTime key="seen" iso={live?.lastSeen} />],
    [
      "Open sessions",
      <span key="sessions" className="tabular-nums">
        {live?.openSessions ?? 0}
      </span>,
    ],
    ["Created", <RelativeTime key="created" iso={client.createdAt} />],
    [
      "Tool exposure",
      <span key="exposure" className="inline-flex flex-wrap items-center gap-2">
        {client.exposure === "auto" ? (
          <span className="text-muted-foreground">{EXPOSURE_LABELS.auto}</span>
        ) : null}
        <ExposureBadge
          exposure={effectiveExposure(
            client.exposure,
            clientEstimate(profile?.exposure, client.pinnedTools),
          )}
        />
      </span>,
    ],
  ];
  return (
    <section aria-labelledby="client-overview-heading">
      <h2 id="client-overview-heading" className="sr-only">
        Overview
      </h2>
      <FactGrid rows={facts} />
    </section>
  );
}

/** Settings tab: the edit form of the client. */
export function ClientSettingsTab({ client }: ClientTabProps) {
  /** Query client that refreshes the client after a save. */
  const queryClient = useQueryClient();
  /** Mutation that saves the name, description, profile, exposure mode, and pinned tools. */
  const update = useUpdateClient();
  return (
    <section className="max-w-2xl" aria-labelledby="client-settings-heading">
      <h2 id="client-settings-heading" className="sr-only">
        Settings
      </h2>
      <ClientForm
        initial={{
          name: client.name,
          description: client.description,
          profileId: client.profileId,
          exposure: client.exposure,
          pinnedTools: client.pinnedTools,
        }}
        submitLabel="Save"
        onSubmit={async (values) => {
          /** Keep the saved values if the refresh fails, without overwriting a new token prefix. */
          const { name, description, profileId, exposure, pinnedTools } = await update.mutateAsync({
            id: client.id,
            data: values,
          });
          /** Detail key shared with the token dialog. */
          const queryKey = getGetClientQueryKey(client.id);
          queryClient.setQueryData<Client>(queryKey, (row) =>
            row ? { ...row, name, description, profileId, exposure, pinnedTools } : row,
          );
          await Promise.all([
            queryClient.invalidateQueries({ queryKey }),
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
  /** Tools of every server for the annotations, and presets for the preset names. */
  const serverTools = useServerTools(servers.data);
  /** Exposed tools grouped by server; undefined while a query loads. */
  const grouped =
    preview.data && servers.data && settings.data && !serverTools.pending
      ? groupTools(
          preview.data.tools ?? [],
          servers.data,
          serverTools.tools,
          serverTools.presets,
          settings.data.toolSeparator,
        )
      : undefined;
  /** Queries that the tab needs. */
  const required = [profile, preview, servers, settings, ...serverTools.failed];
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
                  <DestructiveCount tools={tools.map((entry) => entry.tool)} />
                </span>
              </div>
              <ul className="sb-inset-group m-0">
                {tools.map(({ label, tool, presetOf }) => (
                  <li
                    key={label}
                    className="sb-inset-row flex min-h-9 flex-wrap items-center gap-x-2 gap-y-1 px-3.5 py-1.5"
                  >
                    <span className="mr-auto font-mono text-xs break-all">{label}</span>
                    {presetOf ? (
                      <span className="text-xs text-muted-foreground">Preset of {presetOf}</span>
                    ) : null}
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
