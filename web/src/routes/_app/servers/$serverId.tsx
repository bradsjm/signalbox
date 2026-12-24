import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { Play, RotateCw, Square, Trash2 } from "lucide-react";
import { useCallback, useState } from "react";
import { ApiError } from "@/api/errors";
import {
  getGetServerQueryOptions,
  getGetSettingsQueryOptions,
  useGetServer,
} from "@/api/gen/signalbox";
import { SubjectActivity } from "@/components/activity-list";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { DetailHeader, DetailHeaderSkeleton } from "@/components/detail-header";
import { LoadError } from "@/components/load-error";
import { StatePill } from "@/components/state-pill";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { LogsTab } from "@/features/server-detail/logs-tab";
import { OverviewTab } from "@/features/server-detail/overview-tab";
import { PromptsTab, ResourcesTab } from "@/features/server-detail/prompts-resources-tabs";
import type { ServerTabProps } from "@/features/server-detail/server-tab-props";
import { SettingsTab } from "@/features/server-detail/settings-tab";
import { useSignInResult } from "@/features/server-detail/sign-in";
import { ToolsTab } from "@/features/server-detail/tools-tab";
import { ServerIcon } from "@/features/servers/server-icon";
import { useServerActions } from "@/features/servers/use-server-actions";
import { oneOf, optional, text } from "@/routes/-search";

/** Activity tab: the calls and events of the server. */
function ActivityTab({ server }: ServerTabProps) {
  return <SubjectActivity subjectId={server.id} />;
}

/** Tabs of the server page in display order, each with its panel. */
const TABS = [
  { id: "overview", label: "Overview", Panel: OverviewTab },
  { id: "tools", label: "Tools", Panel: ToolsTab },
  { id: "prompts", label: "Prompts", Panel: PromptsTab },
  { id: "resources", label: "Resources", Panel: ResourcesTab },
  { id: "logs", label: "Logs", Panel: LogsTab },
  { id: "activity", label: "Activity", Panel: ActivityTab },
  { id: "settings", label: "Settings", Panel: SettingsTab },
] as const;

/**
 * Server detail route; the search parameter `tab` selects the open tab. The sign-in callback adds
 * `signin` and `message`, which the page shows once and removes.
 */
export const Route = createFileRoute("/_app/servers/$serverId")({
  /** Search parameter `tab` defaults to Overview; `signin` and `message` are optional. */
  validateSearch: (search: Record<string, unknown>) => ({
    // A literal list, so the tab panels stay in the code-split component chunk.
    tab:
      oneOf(search.tab, [
        "overview",
        "tools",
        "prompts",
        "resources",
        "logs",
        "activity",
        "settings",
      ]) ?? "overview",
    ...optional({
      signin: oneOf(search.signin, ["ok", "error"]),
      message: text(search.message),
      // Tools tab filters: search text, state, and annotation.
      q: text(search.q),
      enabled: oneOf(search.enabled, ["enabled", "disabled"]),
      annotation: oneOf(search.annotation, ["readOnly", "destructive"]),
    }),
  }),
  /**
   * Starts the server and the settings that the Overview tab reads.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context, params }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getGetServerQueryOptions(params.serverId)),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the header and the tabs. */
  component: ServerPage,
});

/**
 * Server page: the shared detail header with state, Start or Stop, Restart, and Delete in the
 * overflow menu, then one tab per aspect of the server.
 */
function ServerPage() {
  /** Server ID from the path. */
  const { serverId } = Route.useParams();
  /** Open tab and the sign-in outcome from the search parameters. */
  const { tab, signin, message } = Route.useSearch();
  /** Navigation function for tab changes and the redirect after delete. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Removes the sign-in outcome from the URL in place. */
  const clearSignIn = useCallback(
    () =>
      void navigate({
        search: (prev) => ({ ...prev, signin: undefined, message: undefined }),
        replace: true,
      }),
    [navigate],
  );
  useSignInResult({ signin, message }, clearSignIn);
  /** Server with status; the live stream invalidates it when the server changes. */
  const server = useGetServer(serverId);
  /** Lifecycle actions shared with the Servers grid. */
  const actions = useServerActions();
  /** True while the delete confirmation is open. */
  const [deleting, setDeleting] = useState(false);

  if (server.error instanceof ApiError && server.error.status === 404) {
    return (
      <div className="grid justify-items-start gap-3">
        <h1 className="sb-title">Server not found</h1>
        <p className="text-muted-foreground">The server does not exist or was deleted.</p>
        <Button variant="outline" render={<Link to="/servers" />}>
          Back to servers
        </Button>
      </div>
    );
  }
  if (!server.data) {
    return server.isError ? <LoadError queries={[server]} /> : <DetailHeaderSkeleton />;
  }
  /** Loaded server. */
  const data = server.data;
  return (
    // One `minmax(0, 1fr)` column, so the wide tab row scrolls instead of widening the page.
    <div className="grid grid-cols-1 gap-5">
      <DetailHeader
        backTo="/servers"
        backLabel="Servers"
        icon={<ServerIcon name={data.icon} src={data.capabilities.iconSrc} className="size-4" />}
        title={data.displayName}
        subtitle={data.slug}
        status={<StatePill state={data.status.state} healthy={data.status.healthy} />}
        actions={
          <>
            {data.enabled ? (
              <Button variant="outline" onClick={() => void actions.stop(data)}>
                <Square />
                Stop
              </Button>
            ) : (
              <Button variant="outline" onClick={() => void actions.start(data)}>
                <Play />
                Start
              </Button>
            )}
            <Button
              variant="outline"
              disabled={!data.enabled}
              onClick={() => void actions.restart(data)}
            >
              <RotateCw />
              Restart
            </Button>
          </>
        }
        menu={
          <DropdownMenuItem variant="destructive" onClick={() => setDeleting(true)}>
            <Trash2 />
            Delete server
          </DropdownMenuItem>
        }
        menuLabel={`More actions for ${data.displayName}`}
      />
      <Tabs
        value={tab}
        onValueChange={(value) =>
          void navigate({ search: { tab: value as (typeof TABS)[number]["id"] } })
        }
      >
        <TabsList
          variant="line"
          // Seven tabs exceed a phone width, so the tab row scrolls sideways there.
          className="overflow-x-auto [scrollbar-width:none]"
        >
          {TABS.filter(
            // A remote server has no container, so it has no Logs tab.
            (item) => !(item.id === "logs" && data.spec.kind === "remote"),
          ).map((item) => (
            <TabsTrigger key={item.id} value={item.id}>
              {item.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {TABS.map(({ id, Panel }) => (
          <TabsContent key={id} value={id}>
            {/* The key remounts a panel for another server, so a form starts from its values. */}
            <Panel key={data.id} server={data} />
          </TabsContent>
        ))}
      </Tabs>
      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={`Delete server ${data.displayName}?`}
        description="Its container stops and clients lose its tools."
        confirmLabel="Delete server"
        // A failed delete rejects, so the dialog stays open and shows the error.
        onConfirm={async () => {
          await actions.remove(data);
          await navigate({ to: "/servers", ignoreBlocker: true });
        }}
      />
    </div>
  );
}
