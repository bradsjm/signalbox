import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import {
  AlertTriangle,
  ExternalLink,
  FileText,
  Play,
  RotateCw,
  Settings,
  Square,
  X,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import {
  getGetServerCapabilitiesQueryKey,
  type Server,
  useGetServerCapabilities,
  useUpdateToolSettings,
} from "@/api/gen/signalbox";
import { StatePill } from "@/components/state-pill";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { annotationChips } from "@/features/server-detail/annotation-chips";
import { LogsTab } from "@/features/server-detail/logs-tab";
import { kindLabel } from "@/features/wizard/server-form";
import { ServerIcon } from "./server-icon";
import type { ServerActions } from "./use-server-actions";

/** Inspector tab values. */
type InspectorTab = "tools" | "logs";

/** Options of the inspector segmented switcher. */
const INSPECTOR_TABS: SegmentedOption<InspectorTab>[] = [
  { value: "tools", label: "Tools" },
  { value: "logs", label: "Live logs" },
];

/** Props of `ServerInspector`. */
type ServerInspectorProps = {
  /** Selected server shown in the inspector pane. */
  server: Server;
  /** Lifecycle actions shared with the Servers grid. */
  actions: ServerActions;
  /** Closes the inspector pane. */
  onClose: () => void;
};

/**
 * Contextual right-hand inspector pane for the Servers page: shows state, failure reason,
 * quick lifecycle actions, inline tool enable/disable toggles, and live container logs without
 * navigating away from the server list.
 */
export function ServerInspector({ server, actions, onClose }: ServerInspectorProps) {
  /** Active inspector section. */
  const [tab, setTab] = useState<InspectorTab>("tools");
  /** Query client for refreshing capabilities after toggling a tool. */
  const queryClient = useQueryClient();
  /** Cached capabilities of the selected server. */
  const capabilities = useGetServerCapabilities(server.id);
  /** Mutation toggling a tool on or off. */
  const updateTool = useUpdateToolSettings();
  /** Source image, package name, or URL of the server. */
  const source =
    server.spec.container?.image ?? server.spec.package?.name ?? server.spec.remote?.url ?? "-";
  /** True when the server needs admin intervention. */
  const problem =
    server.status.state === "Failed" ||
    server.status.state === "NeedsAuth" ||
    server.status.state === "NeedsConfig" ||
    (server.status.state === "Ready" && !server.status.healthy);

  return (
    <aside
      aria-label={`Inspect ${server.displayName}`}
      className="sb-surface flex h-full flex-col overflow-hidden"
    >
      <div className="flex items-start gap-3 border-b border-border px-4 py-3">
        <span
          aria-hidden="true"
          className="inline-flex size-8 shrink-0 items-center justify-center rounded-sm border border-border bg-muted/60 text-foreground"
        >
          <ServerIcon name={server.icon} className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <h2 className="truncate text-sm font-semibold tracking-[-0.01em] text-foreground">
              {server.displayName}
            </h2>
            <StatePill state={server.status.state} healthy={server.status.healthy} />
          </div>
          <div className="mt-0.5 truncate font-mono text-xs text-muted-foreground">{source}</div>
        </div>
        <Button variant="ghost" size="icon-xs" aria-label="Close inspector" onClick={onClose}>
          <X />
        </Button>
      </div>

      <div className="sb-scroll grid flex-1 content-start gap-4 overflow-y-auto p-4">
        {problem && server.status.reason ? (
          <div className="flex items-start gap-2 rounded-lg border border-[color-mix(in_oklab,var(--warning)_32%,transparent)] bg-[color-mix(in_oklab,var(--warning)_10%,transparent)] px-3 py-2 text-xs text-warning">
            <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            <span className="break-words">{server.status.reason}</span>
          </div>
        ) : null}

        <div className="flex flex-wrap items-center gap-2">
          {server.enabled ? (
            <Button variant="outline" size="sm" onClick={() => void actions.stop(server)}>
              <Square className="size-3.5" />
              Stop
            </Button>
          ) : (
            <Button variant="outline" size="sm" onClick={() => void actions.start(server)}>
              <Play className="size-3.5" />
              Start
            </Button>
          )}
          <Button
            variant="outline"
            size="sm"
            disabled={!server.enabled}
            onClick={() => void actions.restart(server)}
          >
            <RotateCw className="size-3.5" />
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
            <Settings className="size-3.5" />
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
            <ExternalLink className="size-3.5" />
          </Button>
        </div>

        <dl className="grid grid-cols-2 gap-2 text-xs">
          <div className="rounded-sm border border-border bg-muted/45 px-2.5 py-2">
            <dt className="text-muted-foreground">Kind</dt>
            <dd className="mt-0.5 font-medium text-foreground">{kindLabel(server.spec)}</dd>
          </div>
          <div className="rounded-sm border border-border bg-muted/45 px-2.5 py-2">
            <dt className="text-muted-foreground">Protocol</dt>
            <dd className="mt-0.5 font-mono font-medium text-foreground">
              {server.status.era ? `${server.status.era} (${server.status.protocolVersion})` : "-"}
            </dd>
          </div>
        </dl>

        <div className="flex items-center justify-between gap-2">
          <SegmentedControl
            aria-label="Inspector section"
            size="sm"
            options={INSPECTOR_TABS}
            value={tab}
            onValueChange={setTab}
          />
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {server.capabilities.tools} {server.capabilities.tools === 1 ? "tool" : "tools"}
          </span>
        </div>

        {tab === "tools" ? (
          !capabilities.data ? (
            <Skeleton className="h-32" />
          ) : (capabilities.data.tools ?? []).length === 0 ? (
            <p className="text-xs text-muted-foreground">
              No cached tools yet. Start the server to discover tools.
            </p>
          ) : (
            <ul className="sb-inset-group m-0 list-none p-0">
              {(capabilities.data.tools ?? []).map((tool) => (
                <li
                  key={tool.name}
                  className="sb-inset-row flex items-center justify-between gap-3 px-3 py-2"
                >
                  <div className="min-w-0">
                    <div className="truncate font-mono text-xs font-medium text-foreground">
                      {tool.name}
                    </div>
                    <div className="mt-1 flex flex-wrap gap-1">
                      {annotationChips(tool).map((chip) => (
                        <Badge
                          key={chip}
                          variant={chip === "destructive" ? "warning" : "secondary"}
                          className="text-[0.6875rem]"
                        >
                          {chip}
                        </Badge>
                      ))}
                    </div>
                  </div>
                  <Switch
                    size="sm"
                    aria-label={`Toggle ${tool.name}`}
                    checked={tool.enabled}
                    disabled={updateTool.isPending}
                    onCheckedChange={async (enabled) => {
                      try {
                        await updateTool.mutateAsync({
                          id: server.id,
                          name: encodeURIComponent(tool.name),
                          data: { enabled },
                        });
                      } catch (error) {
                        toast.error(
                          `Saving ${tool.name} failed. ${error instanceof Error ? error.message : String(error)}`,
                        );
                      }
                      await Promise.all([
                        queryClient.invalidateQueries({
                          queryKey: getGetServerCapabilitiesQueryKey(server.id),
                        }),
                        queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
                      ]);
                    }}
                  />
                </li>
              ))}
            </ul>
          )
        ) : server.spec.kind === "remote" ? (
          <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/40 p-3 text-xs text-muted-foreground">
            <FileText className="size-4 shrink-0" aria-hidden="true" />
            <span>Remote servers do not produce container logs.</span>
          </div>
        ) : (
          <LogsTab server={server} />
        )}
      </div>
    </aside>
  );
}
