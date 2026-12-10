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
import { DetailHeader, DetailHeaderSkeleton } from "@/components/detail-header";
import { LoadError } from "@/components/load-error";
import { StatePill } from "@/components/state-pill";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { LogsTab } from "@/features/server-detail/logs-tab";
import { OverviewTab } from "@/features/server-detail/overview-tab";
import { PromptsTab, ResourcesTab } from "@/features/server-detail/prompts-resources-tabs";
import { SettingsTab } from "@/features/server-detail/settings-tab";
import { useSignInResult } from "@/features/server-detail/sign-in";
import { ToolsTab } from "@/features/server-detail/tools-tab";
import { ServerIcon } from "@/features/servers/server-icon";
import { useServerActions } from "@/features/servers/use-server-actions";
import { oneOf, optional, text } from "@/routes/-search";

/** Tabs of the server page in display order. */
const TABS = [
  { id: "overview", label: "Overview" },
  { id: "tools", label: "Tools" },
  { id: "prompts", label: "Prompts" },
  { id: "resources", label: "Resources" },
  { id: "logs", label: "Logs" },
  { id: "activity", label: "Activity" },
  { id: "settings", label: "Settings" },
] as const;

/**
 * Server detail route; the search parameter `tab` selects the open tab. The sign-in callback adds
 * `signin` and `message`, which the page shows once and removes.
 */
export const Route = createFileRoute("/_app/servers/$serverId")({
  /** Search parameter `tab` defaults to Overview; `signin` and `message` are optional. */
  validateSearch: (search: Record<string, unknown>) => ({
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
        icon={<ServerIcon name={data.icon} className="size-4" />}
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
        <TabsContent value="overview">
          <OverviewTab server={data} />
        </TabsContent>
        <TabsContent value="tools">
          <ToolsTab server={data} />
        </TabsContent>
        <TabsContent value="prompts">
          <PromptsTab server={data} />
        </TabsContent>
        <TabsContent value="resources">
          <ResourcesTab server={data} />
        </TabsContent>
        <TabsContent value="logs">
          <LogsTab server={data} />
        </TabsContent>
        <TabsContent value="activity">
          <SubjectActivity subjectId={data.id} />
        </TabsContent>
        <TabsContent value="settings">
          <SettingsTab key={`${data.id}:${data.revision}`} server={data} />
        </TabsContent>
      </Tabs>
      <AlertDialog open={deleting} onOpenChange={setDeleting}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete server {data.displayName}?</AlertDialogTitle>
            <AlertDialogDescription>
              Its container stops and clients lose its tools.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={async () => {
                if (await actions.remove(data)) {
                  await navigate({ to: "/servers", ignoreBlocker: true });
                }
              }}
            >
              Delete server
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
