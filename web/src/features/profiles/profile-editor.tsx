import { useForm, useStore } from "@tanstack/react-form";
import { useQueries, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouter } from "@tanstack/react-router";
import { Trash2 } from "lucide-react";
import { type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import {
  type Client,
  getGetProfileQueryKey,
  getGetServerCapabilitiesQueryOptions,
  getListProfilesQueryKey,
  getListToolPresetsQueryOptions,
  getProfile,
  type Profile,
  type ProfileSignalboxTools,
  type Rule,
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
import { DetailHeader, DetailHeaderSkeleton } from "@/components/detail-header";
import { FormActionBar } from "@/components/form-action-bar";
import { SegmentedField, TextareaField, TextField } from "@/components/form-fields";
import { LoadError } from "@/components/load-error";
import { FormRoot } from "@/components/submit-form";
import { Chip, Pill } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { BudgetMeter, type MeterTone } from "@/components/ui/meter";
import type { SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { compactCount } from "@/lib/format";
import { redirectToLogin } from "@/lib/session-redirect";
import { useDebounced } from "@/lib/use-debounced";
import { zodCheck } from "@/lib/zod-check";
import { getLive } from "@/live/live-store";
import { DEFAULT_PROFILE_ID } from "../clients/client-form";
import { visibleClients } from "../clients/visible-clients";
import { CautionLine } from "../settings/inset-rows";
import { DeleteProfileDialog } from "./delete-profile-dialog";
import { pruneTree, rulesToTree, sameProfileValues, treeToRules } from "./profile-rules";
import { ProfileTreeEditor, type TreeNode, type TreeTool } from "./profile-tree";
import { PROFILE_PREVIEW_KEY, useProfilePreview } from "./use-profile-preview";

/** Milliseconds that the summary waits after the last tree change before it asks the API. */
const PREVIEW_DEBOUNCE_MS = 300;

/** Signalbox tools levels in the order of the level control, each with its hint (TDS 5.11.7). */
const SIGNALBOX_LEVELS: (SegmentedOption<ProfileSignalboxTools> & {
  /** Hint under the label while the level is selected; empty for Off. */
  hint: ReactNode;
})[] = [
  { value: "off", label: "Off", hint: "" },
  {
    value: "read",
    label: "Read",
    hint: "Server state and logs, calls, activity, clients, and profiles.",
  },
  {
    value: "operate",
    label: "Operate",
    hint: "Read, and start, stop, or restart servers and turn tools on or off.",
  },
  {
    value: "manage",
    label: "Manage",
    hint: (
      <>
        Operate, and create, change, or delete servers, clients, and profiles. New servers run
        containers on the Docker host.
        <CautionLine>
          A client can read stored secret values by pointing a server that uses them at its own
          image or URL.
        </CautionLine>
      </>
    ),
  },
];

/**
 * Returns the tools and the parameter presets of every server by server index, from the cached
 * capabilities and preset lists. `pending` is true until all load; `failed` holds the queries
 * that failed without data, because a failed background refetch keeps its earlier data.
 */
export function useServerTools(servers: Server[] | null | undefined) {
  /** Capabilities of every server. */
  const capabilities = useQueries({
    queries: (servers ?? []).map((server) => getGetServerCapabilitiesQueryOptions(server.id)),
  });
  /** Parameter presets of every server. */
  const presets = useQueries({
    queries: (servers ?? []).map((server) => getListToolPresetsQueryOptions(server.id)),
  });
  /** Queries of both lists. */
  const queries = [...capabilities, ...presets];
  return {
    pending: queries.some((query) => query.isPending),
    /** Only complete rows may turn a server rule into a list of individual tools. */
    ready: capabilities.map(
      (query, index) => query.data !== undefined && presets[index]?.data !== undefined,
    ),
    failed: queries.filter((query) => query.isError && !query.data),
    tools: capabilities.map((query) => query.data?.tools ?? []),
    presets: presets.map((query) => query.data ?? []),
  };
}

/**
 * Returns the preview of edited rules and a Signalbox tools level of an existing profile (or the
 * Default profile for a new one), with its tool count and token estimate; the preview saves
 * nothing. It asks the API once the values rest for the debounce time.
 */
function useSummary(profileId: string, rules: Rule[], signalboxTools: ProfileSignalboxTools) {
  /** Rules and level as a string, so the debounce compares by value. */
  const key = useDebounced(JSON.stringify({ rules, signalboxTools }), PREVIEW_DEBOUNCE_MS);
  /** Settled rules and level parsed back from the key; the query key compares them by value. */
  const settled = JSON.parse(key) as { rules: Rule[]; signalboxTools: ProfileSignalboxTools };
  /** Preview of the settled rules and level. */
  const preview = useProfilePreview(profileId, settled.rules, settled.signalboxTools);
  return {
    preview,
    tokens: preview.data?.tokenEstimate ?? 0,
    toolCount: preview.data?.tools?.length ?? 0,
  };
}

/** Soft context-window token reference ceiling for the profile budget meter. */
const TOKEN_BUDGET_REF = 20_000;

/**
 * Summary card: tool count, context-token budget meter (debounced), the client instructions, and
 * assigned clients.
 */
function SummaryCard({
  summary: { preview, tokens, toolCount },
  clients,
}: {
  /** Preview of the edited rules and level. */
  summary: ReturnType<typeof useSummary>;
  /** Clients that use the profile. */
  clients: Client[];
}) {
  /** Instructions that clients of the previewed rules receive; empty when no server is included. */
  const instructions = preview.data?.instructions ?? "";
  /** Whether the instructions dialog is open. */
  const [viewing, setViewing] = useState(false);
  /**
   * Budget status from the estimated token footprint. The budget is an estimate, so it is never
   * green or red: No tools and Optimal are neutral, Moderate and Heavy are amber.
   */
  const health: { label: string; tone: MeterTone } =
    toolCount === 0
      ? { label: "No tools", tone: "default" }
      : tokens <= 8_000
        ? { label: "Optimal", tone: "default" }
        : tokens <= 16_000
          ? { label: "Moderate", tone: "warning" }
          : { label: "Heavy", tone: "warning" };
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border pb-3">
        <h2 className="sb-heading">Context budget</h2>
        {preview.data ? (
          health.tone === "warning" ? (
            <Chip tone="caution">{health.label}</Chip>
          ) : (
            <Pill>{health.label}</Pill>
          )
        ) : null}
      </CardHeader>
      <CardContent className="grid gap-3.5 text-sm">
        {preview.data ? (
          <div className="grid gap-2">
            <div className="flex items-baseline justify-between gap-2 tabular-nums">
              <span className="sb-metric">
                ≈ {compactCount(tokens)}{" "}
                <span className="text-xs font-normal text-muted-foreground">tokens</span>
              </span>
              <span
                data-testid="profile-tool-count"
                data-count={toolCount}
                className="text-xs text-muted-foreground"
              >
                {toolCount} {toolCount === 1 ? "tool" : "tools"}
              </span>
            </div>
            <BudgetMeter
              value={tokens}
              max={TOKEN_BUDGET_REF}
              label="Estimated context tokens"
              tone={health.tone}
              size="summary"
            />
          </div>
        ) : preview.isError ? (
          <LoadError queries={[preview]} />
        ) : (
          <Skeleton className="h-12" />
        )}
        {instructions ? (
          <div className="flex items-center justify-between gap-2 border-t border-border pt-3">
            <span className="text-xs font-medium text-foreground">Client instructions</span>
            <Button type="button" variant="outline" size="sm" onClick={() => setViewing(true)}>
              View
            </Button>
            {/* Read-only dialog with the MCP server instructions that clients receive. */}
            <Dialog open={viewing} onOpenChange={setViewing}>
              <DialogContent className="sm:max-w-2xl">
                <DialogHeader>
                  <DialogTitle>Client instructions</DialogTitle>
                  <DialogDescription>
                    Clients of this profile receive this text as MCP server instructions.
                  </DialogDescription>
                </DialogHeader>
                <pre className="sb-scroll m-0 max-h-[65svh] overflow-auto rounded-sm border border-border bg-muted p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words">
                  {instructions}
                </pre>
              </DialogContent>
            </Dialog>
          </div>
        ) : null}
        <div className="border-t border-border pt-3">
          <div className="text-xs font-medium text-foreground">
            {clients.length} {clients.length === 1 ? "client" : "clients"}
          </div>
          <div className="mt-0.5 text-xs text-muted-foreground">
            {clients.length > 0 ? clients.map((client) => client.name).join(", ") : "None assigned"}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

/** Keep discovery history outside the form so listing a granted server is never a user edit. */
function profileBaseline(profile: Profile | undefined, listed: Set<string>) {
  /** One selection per server even if the profile arrived before the server list. */
  const tree = rulesToTree(profile?.rules ?? []);
  return {
    /** Stored version for the preflight comparison. */
    profile,
    /** Grants that have never appeared in a server list. */
    pending: Object.keys(tree.servers).filter((id) => !listed.has(id)),
    /** Only editable fields participate in the form's dirty check. */
    defaults: {
      /** Name shown in the profile list. */
      name: profile?.name ?? "",
      /** Optional description shown when assigning a client. */
      description: profile?.description ?? "",
      tree,
      /** Access to built-in tools starts disabled. */
      signalboxTools: profile?.signalboxTools ?? ("off" as ProfileSignalboxTools),
    },
  };
}

/** Props of `ProfileForm`. */
type ProfileFormProps = {
  /** Stored profile, or undefined for a new one. */
  profile?: Profile;
  /** Servers with their tools. */
  nodes: TreeNode[];
  /** Clients that use the profile. */
  clients: Client[];
  /** Discovery status for each server in the tree. */
  discovery: ReturnType<typeof useServerTools>;
};

/**
 * Profile form: Name, Description, the tree editor, the Signalbox tools level, the summary card,
 * and the sticky save bar.
 */
function ProfileForm({ profile: initialProfile, nodes, clients, discovery }: ProfileFormProps) {
  /** Listing a server and loading its tools are separate steps. */
  const listed = new Set(nodes.map((node) => node.id));
  /** The saved values stay fixed while the user edits, even if server discovery continues. */
  const [baseline, setBaseline] = useState(() => profileBaseline(initialProfile, listed));
  /** The profile and its saved grants can arrive before the server list. */
  const { profile, pending, defaults } = baseline;
  /** Router for an expired session during the direct preflight read. */
  const router = useRouter();
  /** Query client that refreshes profile data after a save. */
  const queryClient = useQueryClient();
  /** Navigation function for Cancel and the redirect after create. */
  const navigate = useNavigate();
  /** Mutation that creates the profile. */
  const create = useCreateProfile();
  /** Mutation that saves the profile. */
  const update = useUpdateProfile();
  /** API messages for the rules, which no field shows; a tree change or Cancel clears them. */
  const [ruleErrors, setRuleErrors] = useState<string[]>([]);
  /** Form state with the name, description, tree, and Signalbox tools level. */
  const form = useForm({
    defaultValues: defaults,
    onSubmit: async ({ value }) => {
      setRuleErrors([]);
      /** Body of the save request; the API sets an omitted level to off, so the body always has it. */
      const data = {
        name: value.name,
        description: value.description,
        rules: treeToRules(pruneTree(value.tree, listed, pending)),
        signalboxTools: value.signalboxTools,
      };
      try {
        if (profile) {
          /** Server creation can add a rule without updating the profile timestamp. */
          const current = await getProfile(profile.id);
          if (!sameProfileValues(profile, current)) {
            setRuleErrors([
              "This profile changed. Copy your edits, then reload to review the latest version.",
            ]);
            return;
          }
          /** Keep the confirmed values even if the follow-up refresh fails. */
          const saved = await update.mutateAsync({ id: profile.id, data });
          queryClient.setQueryData(getGetProfileQueryKey(profile.id), saved);
        } else {
          /** Created profile with its new ID. */
          const created = await create.mutateAsync({ data });
          await navigate({
            to: "/profiles/$profileId",
            params: { profileId: created.id },
            replace: true,
            // The form still holds the created values, so the leave dialog must not ask.
            ignoreBlocker: true,
          });
        }
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: getListProfilesQueryKey() }),
          queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
          profile
            ? queryClient.invalidateQueries({ queryKey: getGetProfileQueryKey(profile.id) })
            : undefined,
        ]);
        // The saved values are the new baseline, so the form is clean and Save keeps the focus.
        form.reset(value);
        // Only open legacy sessions keep the tool list of their start; others get the new tools.
        toast.success("Profile saved.", {
          description: clients.some((client) => getLive().clients[client.id]?.openSessions)
            ? "Connected clients reconnect to get the new tools."
            : undefined,
        });
      } catch (error) {
        if (error instanceof ApiError && error.status === 401) {
          redirectToLogin(router);
          return;
        }
        reportSubmitError(error, "Saving the profile", form, {
          onUnmatched: (errors) => setRuleErrors(Object.values(errors)),
        });
      }
    },
  });
  /** Prevent edits that the pending save would overwrite when it resets the form. */
  const saving = useStore(form.store, (state) => state.isSubmitting);
  /** A blur marks a field touched even when its value has not changed. */
  const pristine = useStore(form.store, (state) => state.isDefaultValue);
  useLayoutEffect(() => {
    if (pristine && !saving && profile !== initialProfile) {
      /** Replace clean values and defaults together, even if a field has lost focus. */
      const next = profileBaseline(initialProfile, listed);
      setBaseline(next);
      form.reset(next.defaults);
      setRuleErrors([]);
    } else if (pending.some((id) => listed.has(id))) {
      // Once listed, a grant must not reappear if its server is later deleted.
      setBaseline({ ...baseline, pending: pending.filter((id) => !listed.has(id)) });
    }
  }, [baseline, form, initialProfile, listed, pending, pristine, profile, saving]);
  /** A long tool tree can put the explanation of a rejected save outside the viewport. */
  const ruleAlert = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (!saving && ruleErrors.length) {
      ruleAlert.current?.focus();
    }
  }, [saving, ruleErrors]);
  /** Tree and Signalbox tools level of the form. */
  const [tree, signalboxTools] = useStore(
    form.store,
    (state) => [state.values.tree, state.values.signalboxTools] as const,
  );
  /** Preview of the edits for the summary card and, below 1024px, the save bar. */
  const summary = useSummary(
    profile?.id ?? DEFAULT_PROFILE_ID,
    treeToRules(pruneTree(tree, listed, pending)),
    signalboxTools,
  );
  return (
    <FormRoot form={form} className="grid gap-6">
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_17rem]" inert={saving}>
        <div className="grid max-w-xl gap-4">
          <form.Field
            name="name"
            validators={{
              onChange: zodCheck(CreateProfileBody.shape.name),
            }}
          >
            {(field) => (
              <TextField field={field} id="profile-name" label="Name" autoComplete="off" />
            )}
          </form.Field>
          <form.Field name="description">
            {(field) => (
              <TextareaField
                field={field}
                id="profile-description"
                label="Description"
                optional
                rows={2}
              />
            )}
          </form.Field>
        </div>
        {/* The summary follows the fields on a narrow screen and sits beside the tree on a wide one. */}
        <div className="lg:sticky lg:top-16 lg:col-start-2 lg:row-span-2 lg:row-start-1">
          <SummaryCard summary={summary} clients={clients} />
        </div>
        <section className="grid min-w-0 gap-3" aria-labelledby="profile-tree-heading">
          <h2 id="profile-tree-heading" className="sb-heading">
            Servers and tools
          </h2>
          {ruleErrors.map((message, index) => (
            <p
              key={message}
              ref={index === 0 ? ruleAlert : undefined}
              tabIndex={-1}
              role="alert"
              className="text-xs text-destructive"
            >
              {message}
            </p>
          ))}
          {discovery.failed.length > 0 ? <LoadError queries={discovery.failed} /> : null}
          <form.Field name="tree">
            {(field) => (
              <ProfileTreeEditor
                tree={field.state.value}
                nodes={nodes.filter((_, index) => discovery.ready[index])}
                onChange={(next) => {
                  setRuleErrors([]);
                  field.handleChange(next);
                }}
              />
            )}
          </form.Field>
        </section>
        <section
          className="grid min-w-0 gap-3 lg:col-start-1"
          aria-labelledby="profile-signalbox-heading"
        >
          <h2 id="profile-signalbox-heading" className="sb-heading">
            Signalbox tools
          </h2>
          <div className="sb-inset-group">
            <form.Field name="signalboxTools">
              {(field) => (
                <SegmentedField
                  field={field}
                  id="profile-signalbox-tools"
                  label="Access level"
                  hint={SIGNALBOX_LEVELS.find((level) => level.value === field.state.value)?.hint}
                  inset
                  options={SIGNALBOX_LEVELS}
                />
              )}
            </form.Field>
          </div>
        </section>
      </div>
      <FormActionBar
        form={form}
        status={
          summary.preview.data ? (
            <span className="tabular-nums lg:hidden">
              {summary.toolCount} {summary.toolCount === 1 ? "tool" : "tools"} · ≈{" "}
              {compactCount(summary.tokens)} tokens
            </span>
          ) : null
        }
        submitLabel="Save profile"
        // A new profile saves from its empty state too, so a missing name shows its error.
        allowPristineSubmit={profile === undefined}
        onCancel={() => {
          if (profile) {
            setRuleErrors([]);
            form.reset();
          } else {
            // Cancel discards the new profile, so the leave dialog must not ask again.
            void navigate({ to: "/profiles", ignoreBlocker: true });
          }
        }}
      />
    </FormRoot>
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
  /** Tools and parameter presets of every server; a tool rule includes a preset by its name. */
  const serverTools = useServerTools(servers.data);
  /**
   * Servers with their tools for the tree: the listed tools, then each preset whose base tool the
   * server lists, with the annotations of the base tool, as the gateway orders them.
   */
  const nodes = (servers.data ?? []).map((server, index): TreeNode => {
    /** Listed tools of the server. */
    const tools = (serverTools.tools[index] ?? []) as ToolInfo[];
    /** Presets as tool rows; a preset of a tool that the server no longer lists is left out. */
    const presetTools = (serverTools.presets[index] ?? []).flatMap((preset): TreeTool[] => {
      /** Base tool of the preset. */
      const base = tools.find((tool) => tool.name === preset.toolName);
      return base
        ? [
            {
              ...base,
              name: preset.name,
              description: preset.description || base.description,
              presetOf: base.name,
            },
          ]
        : [];
    });
    return {
      id: server.id,
      displayName: server.displayName,
      icon: server.icon,
      iconSrc: server.capabilities.iconSrc,
      resources: server.capabilities.resources,
      tools: [...tools, ...presetTools],
    };
  });
  /** Only the initial discovery can replace the form and its navigation guard with a skeleton. */
  const [opened, setOpened] = useState(false);
  /** True while the delete confirmation is open. */
  const [deleteOpen, setDeleteOpen] = useState(false);
  /** Navigation function that leaves the editor after a delete. */
  const navigate = useNavigate();
  if (profile.error instanceof ApiError && profile.error.status === 404) {
    return (
      <div className="grid gap-3">
        <h1 className="sb-title">Profile not found</h1>
        <p>The profile does not exist or was deleted.</p>
        <Link to="/profiles" className="w-fit text-link hover:underline">
          Back to profiles
        </Link>
      </div>
    );
  }
  if (
    !servers.data ||
    !clients.data ||
    !settings.data ||
    (!opened && (serverTools.pending || serverTools.failed.length > 0)) ||
    (profileId !== undefined && !profile.data)
  ) {
    /** Queries that the editor needs; the profile query stays idle for a new profile. */
    const required = [servers, clients, settings, profile, ...serverTools.failed];
    if (required.some((query) => query.isError)) {
      return <LoadError queries={required} />;
    }
    return <DetailHeaderSkeleton />;
  }
  if (!opened) {
    setOpened(true);
  }
  /** Clients that use the profile. */
  const using = visibleClients(clients.data, settings.data.clientAuthMode).filter(
    (client) => client.profileId === profileId,
  );
  /** Stored profile; undefined for a new one. */
  const stored = profile.data;
  return (
    <div className="grid grid-cols-1 gap-6">
      <DetailHeader
        backTo="/profiles"
        backLabel="Profiles"
        title={stored ? stored.name : "New profile"}
        status={stored?.builtIn ? <Pill>Built-in</Pill> : undefined}
        menuLabel={stored ? `More actions for ${stored.name}` : undefined}
        menu={
          stored && !stored.builtIn ? (
            <DropdownMenuItem variant="destructive" onSelect={() => setDeleteOpen(true)}>
              <Trash2 aria-hidden="true" />
              Delete profile
            </DropdownMenuItem>
          ) : undefined
        }
      />
      <ProfileForm profile={stored} nodes={nodes} clients={using} discovery={serverTools} />
      <DeleteProfileDialog
        profile={stored}
        open={deleteOpen}
        clients={clients.data}
        onClose={() => setDeleteOpen(false)}
        onDeleted={() => void navigate({ to: "/profiles", ignoreBlocker: true })}
      />
    </div>
  );
}
