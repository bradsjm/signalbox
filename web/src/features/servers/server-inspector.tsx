import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import {
  AlertTriangle,
  ArrowRight,
  CircleX,
  Play,
  RotateCw,
  Settings,
  Square,
  X,
} from "lucide-react";
import { type ReactNode, useState } from "react";
import {
  type GetServerCapabilitiesQueryResult,
  getGetServerCapabilitiesQueryKey,
  getListServersQueryKey,
  getUpdateToolSettingsMutationKey,
  type Server,
  useGetServerCapabilities,
  useUpdateToolSettings,
} from "@/api/gen/signalbox";
import { reportFailure } from "@/api/submit-error";
import { LoadError } from "@/components/load-error";
import { StatePill } from "@/components/state-pill";
import { Chip } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { annotationChips } from "@/features/server-detail/annotation-chips";
import { LogsTab } from "@/features/server-detail/logs-tab";
import { SignInAction, usesOAuth } from "@/features/server-detail/sign-in";
import { kindLabel } from "@/features/wizard/server-form";
import { needsAttention, stateDisplay } from "@/lib/state-display";
import { cn } from "@/lib/utils";
import { useLive } from "@/live/live-store";
import { containerUsage } from "./container-usage";
import { ServerIcon } from "./server-icon";
import { UsageMeter } from "./usage-meter";
import type { ServerActions } from "./use-server-actions";

/** Inspector tab values. */
type InspectorTab = "tools" | "logs";

/** Props of `ToolList`. */
type ToolListProps = {
  /** Server whose cached tools the list shows. */
  server: Server;
};

/**
 * Cached tools of one server as divided rows, each with its enabled switch. A switch changes at
 * once and goes back when the save fails; only a switch whose save runs is read-only (A27).
 */
function ToolList({ server }: ToolListProps) {
  /** Query client that refreshes the tool counts after a change. */
  const queryClient = useQueryClient();
  /** Cached capabilities of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  /** Mutation that saves the enabled flag of a tool. */
  const updateTool = useUpdateToolSettings();
  /** Names of the tools whose save runs. */
  const [saving, setSaving] = useState<ReadonlySet<string>>(new Set());
  /** Query key of the cached capabilities. */
  const key = getGetServerCapabilitiesQueryKey(server.id);
  /** Sets the enabled flag of one cached tool. */
  const setEnabled = (name: string, enabled: boolean) =>
    queryClient.setQueryData<GetServerCapabilitiesQueryResult>(
      key,
      (old) =>
        old && {
          ...old,
          tools: (old.tools ?? []).map((tool) =>
            tool.name === name ? { ...tool, enabled } : tool,
          ),
        },
    );

  if (!capabilities.data) {
    return capabilities.isError ? (
      <div className="p-4">
        <LoadError queries={[capabilities]} />
      </div>
    ) : (
      <div className="grid gap-2 p-4" aria-busy="true">
        <Skeleton className="h-8" />
        <Skeleton className="h-8" />
        <Skeleton className="h-8" />
      </div>
    );
  }
  /** Cached tools with their enabled flags. */
  const tools = capabilities.data.tools ?? [];
  if (tools.length === 0) {
    return (
      <p className="px-4 py-3 text-xs text-muted-foreground">
        {server.enabled ? "No cached tools." : "No cached tools. Start the server to load them."}
      </p>
    );
  }
  return (
    <ul aria-label="Tools" className="m-0 list-none border-t p-0">
      {tools.map((tool) => (
        <li
          key={tool.name}
          className="sb-inset-row flex items-center justify-between gap-3 px-4 py-2"
        >
          <div className="min-w-0">
            <div className="truncate font-mono text-xs font-medium text-foreground">
              {tool.name}
            </div>
            {annotationChips(tool).length > 0 ? (
              <div className="mt-1 flex flex-wrap gap-1">
                {annotationChips(tool).map((chip) => (
                  <Chip key={chip} tone={chip === "Destructive" ? "caution" : "neutral"}>
                    {chip}
                  </Chip>
                ))}
              </div>
            ) : null}
          </div>
          <Switch
            size="sm"
            aria-label={`Enable ${tool.name}`}
            checked={tool.enabled}
            // Read-only instead of disabled, so the switch keeps the focus while it saves.
            readOnly={saving.has(tool.name)}
            onCheckedChange={async (enabled) => {
              setSaving((names) => new Set(names).add(tool.name));
              // A refetch that is in flight would overwrite the new flag with the old one.
              await queryClient.cancelQueries({ queryKey: key });
              setEnabled(tool.name, enabled);
              try {
                // The generated client puts the name into the path unescaped, so it is encoded here.
                await updateTool.mutateAsync({
                  id: server.id,
                  name: encodeURIComponent(tool.name),
                  data: {
                    enabled,
                    alias: tool.alias,
                    description: tool.descriptionOverride,
                    descriptionMode: tool.descriptionMode,
                  },
                });
              } catch (error) {
                setEnabled(tool.name, !enabled);
                reportFailure(error, `Saving ${tool.name}`);
              }
              setSaving((names) => new Set([...names].filter((name) => name !== tool.name)));
              /** True while another tool save runs; a refetch now would return its old flag. */
              const othersSave =
                queryClient.isMutating({ mutationKey: getUpdateToolSettingsMutationKey() }) > 0;
              await Promise.all([
                othersSave ? undefined : queryClient.invalidateQueries({ queryKey: key }),
                // The grid shows the enabled tool count of each server.
                queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
                queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
              ]);
            }}
          />
        </li>
      ))}
    </ul>
  );
}

/** Props of `ServerInspector`. */
type ServerInspectorProps = {
  /** Selected server shown in the inspector. */
  server: Server;
  /** Lifecycle actions shared with the Servers grid. */
  actions: ServerActions;
  /** Closes the inspector. */
  onClose: () => void;
  /** Classes of the outer element: the pane surface and height, or the sheet height. */
  className?: string;
};

/**
 * Inspector of the Servers page: state, the reason of a server that needs attention, lifecycle
 * actions, key facts with the live CPU and memory bars of a container, inline tool switches, and
 * live container logs, without leaving the list. The header stays in place while the body scrolls.
 */
export function ServerInspector({ server, actions, onClose, className }: ServerInspectorProps) {
  /** Selected inspector tab. */
  const [tab, setTab] = useState<InspectorTab>("tools");
  /** True for a remote server, which has no container logs. */
  const remote = server.spec.kind === "remote";
  /** Source image, package name, or URL of the server. */
  const source =
    server.spec.container?.image ?? server.spec.package?.name ?? server.spec.remote?.url ?? "-";
  /** Danger tone for a failed server, warning tone for the other attention states. */
  const danger = stateDisplay(server.status.state, server.status.healthy).tone === "danger";
  /** Live state of the server, with the container statistics. */
  const live = useLive((state) => state.servers[server.id]);
  /** CPU and memory readings of the container; undefined without live statistics. */
  const usage = containerUsage(server.spec, live);
  /** Label and value of each fact row; the CPU and Memory rows show only with statistics. */
  const facts: [string, ReactNode][] = [
    ["Kind", kindLabel(server.spec)],
    [
      "Protocol",
      server.status.era ? `${server.status.era} (${server.status.protocolVersion})` : "-",
    ],
    [
      "Tools enabled",
      server.capabilities.fetchedAt
        ? `${server.capabilities.enabledTools} of ${server.capabilities.tools}`
        : "-",
    ],
    ["CPU", usage && <UsageMeter key="cpu" label="CPU" reading={usage.cpu} variant="full" />],
    [
      "Memory",
      usage && <UsageMeter key="memory" label="Memory" reading={usage.memory} variant="full" />,
    ],
  ];

  return (
    <aside
      aria-labelledby={`inspector-title-${server.id}`}
      className={cn("flex min-h-0 flex-col overflow-hidden", className)}
    >
      <div className="flex items-start gap-3 border-b px-4 py-3">
        <span
          aria-hidden="true"
          className="inline-flex size-7 shrink-0 items-center justify-center rounded-sm border bg-muted text-ink-2"
        >
          <ServerIcon name={server.icon} src={server.capabilities.iconSrc} className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h2 id={`inspector-title-${server.id}`} className="sb-heading truncate">
              {server.displayName}
            </h2>
            <StatePill state={server.status.state} healthy={server.status.healthy} />
          </div>
          <div className="mt-0.5 truncate font-mono text-xs text-muted-foreground" title={source}>
            {source}
          </div>
        </div>
        <Button variant="ghost" size="icon-sm" aria-label="Close inspector" onClick={onClose}>
          <X />
        </Button>
      </div>

      {needsAttention(server) && server.status.reason ? (
        <div
          className={cn(
            "flex items-start gap-2 border-b px-4 py-2.5 text-xs",
            danger ? "bg-destructive-soft text-destructive" : "bg-warning-soft text-warning",
          )}
        >
          {danger ? (
            <CircleX className="size-4 shrink-0" aria-hidden="true" />
          ) : (
            <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
          )}
          <span className="min-w-0 break-words">{server.status.reason}</span>
        </div>
      ) : null}

      <div className="sb-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="flex flex-wrap items-center gap-2 px-4 py-3">
          {usesOAuth(server) ? <SignInAction server={server} size="sm" /> : null}
          {server.enabled ? (
            <Button variant="outline" size="sm" onClick={() => void actions.stop(server)}>
              <Square />
              Stop
            </Button>
          ) : (
            <Button variant="outline" size="sm" onClick={() => void actions.start(server)}>
              <Play />
              Start
            </Button>
          )}
          <Button
            variant="outline"
            size="sm"
            disabled={!server.enabled}
            onClick={() => void actions.restart(server)}
          >
            <RotateCw />
            Restart
          </Button>
          <Button
            variant="outline"
            size="sm"
            render={
              <Link
                to="/servers/$serverId"
                params={{ serverId: server.id }}
                search={{ tab: "settings" }}
              />
            }
          >
            <Settings />
            Settings
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="ml-auto"
            render={
              <Link
                to="/servers/$serverId"
                params={{ serverId: server.id }}
                search={{ tab: "overview" }}
              />
            }
          >
            Full detail
            <ArrowRight />
          </Button>
        </div>

        <dl className="m-0 border-t px-4 text-xs">
          {facts
            .filter(([, value]) => value !== undefined)
            .map(([label, value]) => (
              <div
                key={label}
                className="sb-inset-row flex items-baseline justify-between gap-3 py-2"
              >
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="m-0 min-w-0 truncate text-right font-medium text-foreground">
                  {value}
                </dd>
              </div>
            ))}
        </dl>

        {remote ? (
          <section aria-labelledby={`inspector-tools-${server.id}`} className="border-t">
            <h3 id={`inspector-tools-${server.id}`} className="sb-heading px-4 pt-3 pb-2">
              Tools
            </h3>
            <ToolList server={server} />
          </section>
        ) : (
          <Tabs
            value={tab}
            onValueChange={(value) => setTab(value as InspectorTab)}
            className="gap-0 border-t"
          >
            {/* The 4px inset plus the 12px tab padding puts the tab text on the 16px edge of the rows. */}
            <TabsList variant="line" className="px-1 pt-1">
              <TabsTrigger value="tools">Tools</TabsTrigger>
              <TabsTrigger value="logs">Live logs</TabsTrigger>
            </TabsList>
            <TabsContent value="tools">
              <ToolList server={server} />
            </TabsContent>
            <TabsContent value="logs" className="p-4">
              <LogsTab server={server} compact />
            </TabsContent>
          </Tabs>
        )}
      </div>
    </aside>
  );
}
