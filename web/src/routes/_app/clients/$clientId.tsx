import { useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, KeyRound, Trash2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import { ApiError } from "@/api/errors";
import {
  getGetClientQueryKey,
  getListClientsQueryKey,
  useDeleteClient,
  useGetClient,
  useRotateClientToken,
} from "@/api/gen/signalbox";
import { SubjectActivity } from "@/components/activity-list";
import { LoadError } from "@/components/load-error";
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
import {
  ClientAccessTab,
  ClientConnectTab,
  ClientOverviewTab,
} from "@/features/clients/client-tabs";
import { ClientUsageTab } from "@/features/clients/client-usage-tab";
import { TokenDialog } from "@/features/clients/token-dialog";
import { ANONYMOUS_CLIENT_ID } from "@/features/clients/visible-clients";

/** Tabs of the client page in display order. */
const TABS = [
  { id: "overview", label: "Overview" },
  { id: "usage", label: "Usage" },
  { id: "connect", label: "Connect" },
  { id: "access", label: "Access" },
  { id: "activity", label: "Activity" },
] as const;

/** Client detail route; the search parameter `tab` selects the open tab. */
export const Route = createFileRoute("/_app/clients/$clientId")({
  /** Search parameter `tab` defaults to Overview. */
  validateSearch: z.object({
    tab: z.enum(["overview", "usage", "connect", "access", "activity"]).catch("overview"),
  }),
  /** Renders the header and the tabs. */
  component: ClientPage,
});

/** Client page: header with Rotate token and Delete, then the Overview, Connect, and Access tabs. */
function ClientPage() {
  /** Client ID from the path. */
  const { clientId } = Route.useParams();
  /** Open tab from the search parameter. */
  const { tab } = Route.useSearch();
  /** Navigation function for tab changes and the redirect after delete. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** Query client that refreshes the client queries after a change. */
  const queryClient = useQueryClient();
  /** The client. */
  const client = useGetClient(clientId);
  /** Mutation that rotates the token; the cache drops its result, which holds the token, at once. */
  const rotate = useRotateClientToken({ mutation: { gcTime: 0 } });
  /** Mutation that deletes the client. */
  const remove = useDeleteClient();
  /** Dialog that is open: the rotate or delete confirmation. */
  const [confirming, setConfirming] = useState<"rotate" | "delete">();
  /** Token of the rotation just done, or undefined when the token dialog is closed. */
  const [token, setToken] = useState<string>();

  if (client.error instanceof ApiError && client.error.status === 404) {
    return (
      <div className="grid gap-3">
        <h1 className="text-xl font-semibold">Client not found</h1>
        <p>The client does not exist or was deleted.</p>
        <Link to="/clients" className="text-primary underline">
          Back to clients
        </Link>
      </div>
    );
  }
  if (!client.data) {
    return client.isError ? <LoadError queries={[client]} /> : <Skeleton className="h-64" />;
  }
  /** Loaded client. */
  const data = client.data;
  /** True for the built-in anonymous client, which has no token to rotate and cannot be deleted. */
  const anonymous = data.id === ANONYMOUS_CLIENT_ID;
  return (
    <div className="grid gap-4">
      <Link
        to="/clients"
        className="inline-flex w-fit items-center gap-1 text-sm text-muted-foreground hover:underline"
      >
        <ArrowLeft className="size-4" aria-hidden="true" />
        Clients
      </Link>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{data.name}</h1>
        {anonymous ? null : (
          <div className="ml-auto flex gap-2">
            <Button variant="outline" onClick={() => setConfirming("rotate")}>
              <KeyRound />
              Rotate token
            </Button>
            <Button variant="outline" onClick={() => setConfirming("delete")}>
              <Trash2 />
              Delete
            </Button>
          </div>
        )}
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
          <ClientOverviewTab key={`${data.id}-${data.name}-${data.profileId}`} client={data} />
        </TabsContent>
        <TabsContent value="usage">
          <ClientUsageTab client={data} />
        </TabsContent>
        <TabsContent value="connect">
          <ClientConnectTab />
        </TabsContent>
        <TabsContent value="access">
          <ClientAccessTab client={data} />
        </TabsContent>
        <TabsContent value="activity">
          <SubjectActivity subjectId={data.id} />
        </TabsContent>
      </Tabs>
      <AlertDialog
        open={confirming === "rotate"}
        onOpenChange={(open) => !open && setConfirming(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Rotate token?</AlertDialogTitle>
            <AlertDialogDescription>
              The current token stops working immediately.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={async () => {
                try {
                  /** Client with its new token. */
                  const rotated = await rotate.mutateAsync({ id: data.id });
                  rotate.reset();
                  await Promise.all([
                    queryClient.invalidateQueries({ queryKey: getGetClientQueryKey(data.id) }),
                    queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() }),
                  ]);
                  setToken(rotated.token);
                } catch (error) {
                  toast.error(
                    `Rotating the token failed. ${error instanceof Error ? error.message : String(error)}`,
                  );
                }
              }}
            >
              Rotate token
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      <AlertDialog
        open={confirming === "delete"}
        onOpenChange={(open) => !open && setConfirming(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete client {data.name}?</AlertDialogTitle>
            <AlertDialogDescription>Its token stops working immediately.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={async () => {
                try {
                  await remove.mutateAsync({ id: data.id });
                  await queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() });
                  await navigate({ to: "/clients" });
                  queryClient.removeQueries({ queryKey: getGetClientQueryKey(data.id) });
                } catch (error) {
                  toast.error(
                    `Deleting ${data.name} failed. ${error instanceof Error ? error.message : String(error)}`,
                  );
                }
              }}
            >
              Delete client
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      {token ? (
        <TokenDialog clientId={data.id} token={token} onClose={() => setToken(undefined)} />
      ) : null}
    </div>
  );
}
