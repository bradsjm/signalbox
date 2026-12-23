import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { Activity, KeyRound, Trash2 } from "lucide-react";
import { useState } from "react";
import { ApiError } from "@/api/errors";
import {
  getGetClientQueryOptions,
  getGetSettingsQueryOptions,
  getListServersQueryOptions,
  useGetClient,
} from "@/api/gen/signalbox";
import { SubjectActivity } from "@/components/activity-list";
import { DetailHeader, DetailHeaderSkeleton } from "@/components/detail-header";
import { LoadError } from "@/components/load-error";
import { PresenceDot } from "@/components/presence-dot";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  type ClientAction,
  ClientActionDialogs,
  hasNoToken,
  NoTokenBadge,
  useIssueToken,
} from "@/features/clients/client-action-dialogs";
import {
  ClientAccessTab,
  ClientConnectTab,
  ClientOverviewTab,
  ClientSettingsTab,
} from "@/features/clients/client-tabs";
import { ClientUsageTab } from "@/features/clients/client-usage-tab";
import { ANONYMOUS_CLIENT_ID } from "@/features/clients/visible-clients";
import { useLive } from "@/live/live-store";
import { oneOf } from "@/routes/-search";

/** Tabs of the client page in display order. */
const TABS = [
  { id: "overview", label: "Overview" },
  { id: "usage", label: "Usage" },
  { id: "access", label: "Access" },
  { id: "connect", label: "Connect" },
  { id: "activity", label: "Activity" },
  { id: "settings", label: "Settings" },
] as const;

/** Client detail route; the search parameter `tab` selects the open tab. */
export const Route = createFileRoute("/_app/clients/$clientId")({
  /** Search parameter `tab` defaults to Overview. */
  validateSearch: (search: Record<string, unknown>) => ({
    tab:
      oneOf(search.tab, ["overview", "usage", "access", "connect", "activity", "settings"]) ??
      "overview",
  }),
  /**
   * Starts the client and the lists that its tabs need.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context, params }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getGetClientQueryOptions(params.clientId)),
      context.queryClient.prefetchQuery(getListServersQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the header and the tabs. */
  component: ClientPage,
});

/** Client page: header with the presence and the actions menu, then the client tabs. */
function ClientPage() {
  /** Client ID from the path. */
  const { clientId } = Route.useParams();
  /** Open tab from the search parameter. */
  const { tab } = Route.useSearch();
  /** Navigation function for tab changes, menu items, and the redirect after delete. */
  const navigate = useNavigate({ from: Route.fullPath });
  /** The client. */
  const client = useGetClient(clientId);
  /** Presence of the client from the live state; undefined until the gateway has seen it. */
  const presence = useLive((state) => state.clients[clientId]?.presence);
  /** Action whose confirmation is open: rotate token or delete. */
  const [confirming, setConfirming] = useState<ClientAction>();
  /** Token issuer of the Create token button, with its token dialog. */
  const tokens = useIssueToken();

  if (client.error instanceof ApiError && client.error.status === 404) {
    return (
      <div className="grid gap-3">
        <h1 className="sb-title">Client not found</h1>
        <p>The client does not exist or was deleted.</p>
        <Link to="/clients" className="w-fit text-link hover:underline">
          Back to clients
        </Link>
      </div>
    );
  }
  if (!client.data) {
    return client.isError ? <LoadError queries={[client]} /> : <DetailHeaderSkeleton />;
  }
  /** Loaded client. */
  const data = client.data;
  /** True for the built-in anonymous client, which has no token to rotate and cannot be deleted. */
  const anonymous = data.id === ANONYMOUS_CLIENT_ID;
  /** True for a client without a token, which gets Create token instead of Rotate token. */
  const tokenless = hasNoToken(data);
  return (
    <div className="grid grid-cols-1 gap-5">
      <DetailHeader
        backTo="/clients"
        backLabel="Clients"
        title={data.name}
        subtitle={data.tokenPrefix ? `${data.tokenPrefix}…` : undefined}
        status={
          <>
            <PresenceDot presence={presence} />
            {tokenless ? <NoTokenBadge /> : null}
          </>
        }
        actions={
          tokenless ? (
            <Button
              type="button"
              disabled={tokens.pendingId !== undefined}
              onClick={() => void tokens.issue(data, "Creating the token")}
            >
              <KeyRound aria-hidden="true" />
              Create token
            </Button>
          ) : undefined
        }
        menuLabel={`More actions for ${data.name}`}
        menu={
          <>
            <DropdownMenuItem
              onSelect={() =>
                void navigate({
                  to: "/activity",
                  search: { tab: "calls", client: data.id, range: "24h", type: "all" },
                })
              }
            >
              <Activity aria-hidden="true" />
              View calls
            </DropdownMenuItem>
            {anonymous ? null : (
              <>
                {tokenless ? null : (
                  <DropdownMenuItem onSelect={() => setConfirming("rotate")}>
                    <KeyRound aria-hidden="true" />
                    Rotate token
                  </DropdownMenuItem>
                )}
                <DropdownMenuSeparator />
                <DropdownMenuItem variant="destructive" onSelect={() => setConfirming("delete")}>
                  <Trash2 aria-hidden="true" />
                  Delete client
                </DropdownMenuItem>
              </>
            )}
          </>
        }
      />
      <Tabs
        value={tab}
        onValueChange={(value) =>
          void navigate({ search: { tab: value as (typeof TABS)[number]["id"] } })
        }
      >
        {/* A narrow screen scrolls the tab bar sideways instead of widening the page. */}
        <TabsList variant="line" className="overflow-x-auto [scrollbar-width:none]">
          {TABS.map((item) => (
            <TabsTrigger key={item.id} value={item.id}>
              {item.label}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview">
          <ClientOverviewTab client={data} />
        </TabsContent>
        <TabsContent value="usage">
          <ClientUsageTab client={data} />
        </TabsContent>
        <TabsContent value="access">
          <ClientAccessTab client={data} />
        </TabsContent>
        <TabsContent value="connect">
          <ClientConnectTab />
        </TabsContent>
        <TabsContent value="activity">
          <SubjectActivity subjectId={data.id} />
        </TabsContent>
        <TabsContent value="settings">
          {/* The key remounts the form for another client, so it starts from its values. */}
          <ClientSettingsTab key={data.id} client={data} />
        </TabsContent>
      </Tabs>
      {tokens.dialog}
      <ClientActionDialogs
        client={data}
        action={confirming}
        onClose={() => setConfirming(undefined)}
        onDeleted={() => navigate({ to: "/clients", ignoreBlocker: true })}
      />
    </div>
  );
}
