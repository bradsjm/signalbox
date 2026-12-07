import { useForm } from "@tanstack/react-form";
import { useQueries, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import {
  type Client,
  getGetProfileQueryKey,
  getGetServerCapabilitiesQueryOptions,
  getListProfilesQueryKey,
  type Profile,
  type Server,
  type ToolInfo,
  useCreateProfile,
  useGetProfile,
  useGetSettings,
  useListClients,
  useListServers,
  useUpdateProfile,
} from "@/api/gen/signalbox";
import { CreateProfileBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { compactCount } from "@/lib/format";
import { useDebounced } from "@/lib/use-debounced";
import { zodCheck } from "@/lib/zod-check";
import { DEFAULT_PROFILE_ID } from "../clients/client-form";
import { visibleClients } from "../clients/visible-clients";
import { type ProfileTree, pruneTree, rulesToTree, treeToRules } from "./profile-rules";
import { ProfileTreeEditor, type TreeNode } from "./profile-tree";
import { PROFILE_PREVIEW_KEY, useProfilePreview } from "./use-profile-preview";

/** Milliseconds that the summary waits after the last tree change before it asks the API. */
const PREVIEW_DEBOUNCE_MS = 300;

/** Props of `SummaryCard`. */
type SummaryCardProps = {
  /** ID of an existing profile; the preview does not save the rules. */
  profileId: string;
  /** Rules to preview. */
  rules: ReturnType<typeof treeToRules>;
  /** Clients that use the profile. */
  clients: Client[];
};

/** Summary card: tool count and token estimate of the rules (debounced), and the clients that use the profile. */
function SummaryCard({ profileId, rules, clients }: SummaryCardProps) {
  /** Rules as a string, so the debounce compares by value. */
  const key = useDebounced(JSON.stringify(rules), PREVIEW_DEBOUNCE_MS);
  /** Settled rules parsed back from the key. */
  const settled = useMemo(() => JSON.parse(key) as typeof rules, [key]);
  /** Preview of the settled rules. */
  const preview = useProfilePreview(profileId, settled);
  return (
    <Card className="h-fit">
      <CardHeader>
        <h2 className="font-medium">Summary</h2>
      </CardHeader>
      <CardContent className="grid gap-2 text-sm">
        {preview.data ? (
          <>
            <div>
              <span className="text-lg font-semibold">{preview.data.tools?.length ?? 0}</span>{" "}
              {preview.data.tools?.length === 1 ? "tool" : "tools"}
            </div>
            <div>≈ {compactCount(preview.data.tokenEstimate)} tokens</div>
          </>
        ) : preview.isError ? (
          <LoadError queries={[preview]} />
        ) : (
          <Skeleton className="h-10" />
        )}
        <div>
          <div className="font-medium">
            {clients.length} {clients.length === 1 ? "client" : "clients"}
          </div>
          <div className="text-muted-foreground">
            {clients.map((client) => client.name).join(", ")}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

/** Props of `ProfileForm`. */
type ProfileFormProps = {
  /** Stored profile, or undefined for a new one. */
  profile?: Profile;
  /** Servers with their tools. */
  nodes: TreeNode[];
  /** Clients that use the profile. */
  clients: Client[];
  /** Tree of the stored rules, or an empty tree for a new profile. */
  initialTree: ProfileTree;
};

/** Profile form: Name, Description, the tree editor, the summary card, and the footer with Save. */
function ProfileForm({ profile, nodes, clients, initialTree }: ProfileFormProps) {
  /** Query client that refreshes profile data after a save. */
  const queryClient = useQueryClient();
  /** Navigation function for Cancel and the redirect after create. */
  const navigate = useNavigate();
  /** Mutation that creates the profile. */
  const create = useCreateProfile();
  /** Mutation that saves the profile. */
  const update = useUpdateProfile();
  /** Field errors that the API returned for the last submit, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state with the name, description, and tree. */
  const form = useForm({
    defaultValues: {
      name: profile?.name ?? "",
      description: profile?.description ?? "",
      tree: initialTree,
    },
    onSubmit: async ({ value }) => {
      setServerErrors({});
      /** Body of the save request. */
      const data = {
        name: value.name,
        description: value.description,
        rules: treeToRules(pruneTree(value.tree, nodes)),
      };
      try {
        if (profile) {
          await update.mutateAsync({ id: profile.id, data });
        } else {
          /** Created profile with its new ID. */
          const created = await create.mutateAsync({ data });
          await navigate({
            to: "/profiles/$profileId",
            params: { profileId: created.id },
            replace: true,
          });
        }
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: getListProfilesQueryKey() }),
          queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
          profile
            ? queryClient.invalidateQueries({ queryKey: getGetProfileQueryKey(profile.id) })
            : undefined,
        ]);
        toast.success("Profile saved.", {
          description:
            clients.length > 0 ? "Connected clients reconnect to get the new tools." : undefined,
        });
      } catch (error) {
        reportSubmitError(error, "Saving the profile", setServerErrors);
      }
    },
  });
  /** Messages for the rules, from the API. */
  const ruleErrors = Object.entries(serverErrors)
    .filter(([name]) => name.startsWith("rules"))
    .map(([, message]) => message);
  return (
    <form noValidate className="grid gap-4" onSubmit={(event) => submitForm(event, form)}>
      <div className="grid max-w-xl gap-4">
        <form.Field
          name="name"
          validators={{
            onChange: zodCheck(CreateProfileBody.shape.name),
            onSubmit: zodCheck(CreateProfileBody.shape.name),
          }}
        >
          {(field) => (
            <FieldShell
              id="profile-name"
              label="Name"
              error={
                (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                serverErrors.name
              }
            >
              {(props) => (
                <Input
                  {...props}
                  name="name"
                  autoComplete="off"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(event) => {
                    setServerErrors({});
                    field.handleChange(event.target.value);
                  }}
                />
              )}
            </FieldShell>
          )}
        </form.Field>
        <form.Field name="description">
          {(field) => (
            <FieldShell id="profile-description" label="Description">
              {(props) => (
                <Textarea
                  {...props}
                  name="description"
                  rows={2}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(event) => field.handleChange(event.target.value)}
                />
              )}
            </FieldShell>
          )}
        </form.Field>
      </div>
      <div className="grid gap-4 lg:grid-cols-[1fr_16rem]">
        <section className="grid gap-2" aria-labelledby="profile-tree-heading">
          <h2 id="profile-tree-heading" className="font-medium">
            Servers and tools
          </h2>
          {ruleErrors.map((message) => (
            <p key={message} role="alert" className="text-xs text-destructive">
              {message}
            </p>
          ))}
          <form.Field name="tree">
            {(field) => (
              <ProfileTreeEditor
                tree={field.state.value}
                nodes={nodes}
                onChange={(tree) => {
                  setServerErrors({});
                  field.handleChange(tree);
                }}
              />
            )}
          </form.Field>
        </section>
        <form.Subscribe selector={(state) => state.values.tree}>
          {(tree) => (
            <SummaryCard
              profileId={profile?.id ?? DEFAULT_PROFILE_ID}
              rules={treeToRules(pruneTree(tree, nodes))}
              clients={clients}
            />
          )}
        </form.Subscribe>
      </div>
      <form.Subscribe selector={(state) => [!state.isDefaultValue, state.isSubmitting] as const}>
        {([dirty, saving]) => (
          <div className="flex items-center justify-end gap-2 border-t border-border pt-4">
            {dirty ? (
              <span className="mr-auto text-xs text-muted-foreground">Unsaved changes</span>
            ) : null}
            <Button
              type="button"
              variant="outline"
              disabled={saving || (profile !== undefined && !dirty)}
              onClick={() => {
                if (profile) {
                  setServerErrors({});
                  form.reset();
                } else {
                  void navigate({ to: "/profiles" });
                }
              }}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={saving}>
              Save profile
            </Button>
          </div>
        )}
      </form.Subscribe>
    </form>
  );
}

/** Props of `ProfileEditor`. */
type ProfileEditorProps = {
  /** ID of the profile to edit, or undefined to create a new one. */
  profileId?: string;
};

/**
 * Profile editor page: loads the servers with their tools, the clients, and the stored profile,
 * then shows the form. The tree starts from the stored rules.
 */
export function ProfileEditor({ profileId }: ProfileEditorProps) {
  /** Stored profile; the query stays off for a new profile. */
  const profile = useGetProfile(profileId ?? "", { query: { enabled: profileId !== undefined } });
  /** Servers of the gateway. */
  const servers = useListServers();
  /** Clients, for the summary card. */
  const clients = useListClients();
  /** Settings; the anonymous client counts only in client authentication mode `none`. */
  const settings = useGetSettings();
  /** Tools of every server, loaded from its cached capabilities. */
  const capabilities = useQueries({
    queries: (servers.data ?? []).map((server) => getGetServerCapabilitiesQueryOptions(server.id)),
    combine: (results) => ({
      pending: results.some((result) => result.isPending),
      // A failed background refetch keeps its earlier data, so only a failure without data blocks.
      failed: results.filter((result) => result.isError && !result.data),
      tools: results.map((result) => result.data?.tools ?? []),
    }),
  });
  /** Servers with their tools for the tree. */
  const nodes = useMemo<TreeNode[]>(
    () =>
      (servers.data ?? []).map((server: Server, index) => ({
        id: server.id,
        displayName: server.displayName,
        resources: server.capabilities.resources,
        tools: capabilities.tools[index] as ToolInfo[],
      })),
    [servers.data, capabilities.tools],
  );
  if (profile.error instanceof ApiError && profile.error.status === 404) {
    return (
      <div className="grid gap-3">
        <h1 className="text-xl font-semibold">Profile not found</h1>
        <p>The profile does not exist or was deleted.</p>
        <Link to="/profiles" className="text-primary underline">
          Back to profiles
        </Link>
      </div>
    );
  }
  if (
    !servers.data ||
    !clients.data ||
    !settings.data ||
    capabilities.pending ||
    capabilities.failed.length > 0 ||
    (profileId !== undefined && !profile.data)
  ) {
    /** Queries that the editor needs; the profile query stays idle for a new profile. */
    const required = [servers, clients, settings, profile, ...capabilities.failed];
    if (required.some((query) => query.isError)) {
      return <LoadError queries={required} />;
    }
    return <Skeleton className="h-64" />;
  }
  /** Clients that use the profile. */
  const using = visibleClients(clients.data, settings.data.clientAuthMode).filter(
    (client) => client.profileId === profileId,
  );
  return (
    <div className="grid gap-4">
      <h1 className="text-xl font-semibold">{profile.data ? profile.data.name : "New profile"}</h1>
      <ProfileForm
        key={profile.data?.updatedAt ?? "new"}
        profile={profile.data}
        nodes={nodes}
        clients={using}
        initialTree={rulesToTree(
          profile.data?.rules ?? [],
          nodes.map((node) => ({ id: node.id, tools: node.tools.map((tool) => tool.name) })),
        )}
      />
    </div>
  );
}
