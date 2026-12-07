import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { toast } from "sonner";
import {
  type Client,
  getGetClientQueryKey,
  getListClientsQueryKey,
  useGetProfile,
  useUpdateClient,
} from "@/api/gen/signalbox";
import { EraBadge } from "@/components/era-badge";
import { LoadError } from "@/components/load-error";
import { PresenceDot } from "@/components/presence-dot";
import { RelativeTime } from "@/components/relative-time";
import { Skeleton } from "@/components/ui/skeleton";
import { ConnectPanel } from "@/features/connect/connect-panel";
import { useProfilePreview } from "@/features/profiles/use-profile-preview";
import { agentLabel } from "@/lib/agent";
import { useLive } from "@/live/live-store";
import { ClientForm } from "./client-form";

/** Props of every client detail tab. */
export type ClientTabProps = {
  /** Client that the page shows. */
  client: Client;
};

/** Overview tab: the stored facts of the client and the edit form. */
export function ClientOverviewTab({ client }: ClientTabProps) {
  /** Query client that refreshes the client after a save. */
  const queryClient = useQueryClient();
  /** Mutation that saves the name, description, and profile. */
  const update = useUpdateClient();
  /** Live facts of the client; undefined until the gateway has seen a request from it. */
  const live = useLive((state) => state.clients[client.id]);
  return (
    <section className="grid gap-4" aria-labelledby="client-overview-heading">
      <h2 id="client-overview-heading" className="text-lg font-medium">
        Overview
      </h2>
      <dl className="grid max-w-xl grid-cols-[10rem_1fr] gap-x-4 gap-y-2 text-sm">
        <dt className="text-muted-foreground">Token prefix</dt>
        <dd className="font-mono">{client.tokenPrefix ? `${client.tokenPrefix}…` : "-"}</dd>
        <dt className="text-muted-foreground">Presence</dt>
        <dd>
          <PresenceDot presence={live?.presence} />
        </dd>
        <dt className="text-muted-foreground">Agent</dt>
        <dd>{agentLabel(live?.agentName, live?.agentVersion)}</dd>
        <dt className="text-muted-foreground">Era</dt>
        <dd>
          <EraBadge era={live?.era} />
        </dd>
        <dt className="text-muted-foreground">Last seen</dt>
        <dd>
          <RelativeTime iso={live?.lastSeen} />
        </dd>
        <dt className="text-muted-foreground">Open sessions</dt>
        <dd>{live?.openSessions ?? 0}</dd>
        <dt className="text-muted-foreground">Created</dt>
        <dd>
          <RelativeTime iso={client.createdAt} />
        </dd>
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
    <section className="grid gap-3" aria-labelledby="client-connect-heading">
      <h2 id="client-connect-heading" className="text-lg font-medium">
        Connect
      </h2>
      <ConnectPanel />
    </section>
  );
}

/** Access tab: the tool names that the client's profile exposes, with a link to the profile editor. */
export function ClientAccessTab({ client }: ClientTabProps) {
  /** Profile of the client, for its rules and name. */
  const profile = useGetProfile(client.profileId);
  /** Tools that the profile rules expose. */
  const preview = useProfilePreview(
    client.profileId,
    profile.data ? (profile.data.rules ?? []) : undefined,
  );
  return (
    <section className="grid gap-3" aria-labelledby="client-access-heading">
      <h2 id="client-access-heading" className="text-lg font-medium">
        Access
      </h2>
      {profile.data ? (
        <p className="text-sm">
          Profile <span className="font-medium">{profile.data.name}</span>.{" "}
          <Link
            to="/profiles/$profileId"
            params={{ profileId: client.profileId }}
            className="text-link hover:underline"
          >
            Edit profile
          </Link>
        </p>
      ) : null}
      {preview.data ? (
        preview.data.tools && preview.data.tools.length > 0 ? (
          <ul aria-label="Exposed tools" className="grid gap-1 font-mono text-sm">
            {preview.data.tools.map((name) => (
              <li key={name}>{name}</li>
            ))}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">This profile exposes no tools.</p>
        )
      ) : profile.isError || preview.isError ? (
        <LoadError queries={[profile, preview]} className="max-w-md" />
      ) : (
        <Skeleton className="h-24 max-w-md" />
      )}
    </section>
  );
}
