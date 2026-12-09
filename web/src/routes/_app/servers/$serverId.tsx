import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, Play, RotateCw, Square, Trash2 } from "lucide-react";
import { useState } from "react";
import { z } from "zod";
import { ApiError } from "@/api/errors";
import { useGetServer } from "@/api/gen/signalbox";
import { SubjectActivity } from "@/components/activity-list";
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
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { LogsTab } from "@/features/server-detail/logs-tab";
import { OverviewTab } from "@/features/server-detail/overview-tab";
import { PromptsTab, ResourcesTab } from "@/features/server-detail/prompts-resources-tabs";
import { SettingsTab } from "@/features/server-detail/settings-tab";
import { ToolsTab } from "@/features/server-detail/tools-tab";
import { ServerIcon } from "@/features/servers/server-icon";
import { useServerActions } from "@/features/servers/use-server-actions";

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

/** Server detail route; the search parameter `tab` selects the open tab. */
export const Route = createFileRoute("/_app/servers/$serverId")({
  /** Search parameter `tab` defaults to Overview. */
  validateSearch: z.object({
    tab: z
      .enum(["overview", "tools", "prompts", "resources", "logs", "activity", "settings"])
      .catch("overview"),
  }),
  /** Renders the header and the tabs. */
  component: ServerPage,
});

/** Server page: header with state and lifecycle actions, then one tab per aspect of the server. */
function ServerPage() {
  /** Server ID from the path. */
  const { serverId } = Route.useParams();
  /** Open tab from the search parameter. */
  const { tab } = Route.useSearch();
  /** Navigation function for tab changes and the redirect after delete. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Server with status; the live stream invalidates it when the server changes. */
  const server = useGetServer(serverId);
  /** Lifecycle actions shared with the Servers grid. */
  const actions = useServerActions();
  /** True while the delete confirmation is open. */
  const [deleting, setDeleting] = useState(false);

  if (server.error instanceof ApiError && server.error.status === 404) {
    return (
      <div className="grid gap-3">
        <h1 className="text-xl font-semibold">Server not found</h1>
        <p>The server does not exist or was deleted.</p>
        <Link to="/servers" className="text-primary underline">
          Back to servers
        </Link>
      </div>
    );
  }
  if (!server.data) {
    return server.isError ? <LoadError queries={[server]} /> : <Skeleton className="h-64" />;
  }
  /** Loaded server. */
  const data = server.data;
  return (
    <div className="grid gap-4">
      <Link
        to="/servers"
        className="inline-flex w-fit items-center gap-1 text-sm text-muted-foreground hover:underline"
      >
        <ArrowLeft className="size-4" aria-hidden="true" />
        Servers
      </Link>
      <div className="flex flex-wrap items-center gap-3">
        <ServerIcon name={data.icon} className="size-5" />
        <div>
          <h1 className="text-[1.375rem] font-semibold tracking-[-0.022em]">{data.displayName}</h1>
          <div className="font-mono text-xs text-muted-foreground">{data.slug}</div>
        </div>
        <StatePill state={data.status.state} healthy={data.status.healthy} />
        <div className="ml-auto flex gap-2">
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
          <Button variant="outline" onClick={() => setDeleting(true)}>
            <Trash2 />
            Delete
          </Button>
        </div>
      </div>
      <Tabs
        value={tab}
        onValueChange={(value) =>
          void navigate({ search: { tab: value as (typeof TABS)[number]["id"] } })
        }
      >
        <TabsList variant="line">
          {TABS.map((item) => (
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
                  await navigate({ to: "/servers" });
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
