import { useQueryClient } from "@tanstack/react-query";
import { getRouteApi } from "@tanstack/react-router";
import { Pencil, Play } from "lucide-react";
import { type ReactNode, useCallback, useMemo, useRef, useState } from "react";
import {
  getGetServerCapabilitiesQueryKey,
  getListServersQueryKey,
  type ToolInfo,
  type ToolPreset,
  useGetServerCapabilities,
  useGetSettings,
  useListProfiles,
  useListToolPresets,
  useUpdateToolSettings,
} from "@/api/gen/signalbox";
import { reportFailure } from "@/api/submit-error";
import { CodeBlock } from "@/components/code-block";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { ClearFilters, emptyText, SearchField, useSearchText } from "@/components/search-field";
import { Chip, Pill } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { SegmentedControl } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { profilesIncluding } from "@/features/profiles/profile-rules";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { ReadResourceSheet } from "@/features/try/read-resource-sheet";
import { type ToolDraft, TryToolSheet } from "@/features/try/try-tool-sheet";
import { annotationChips } from "./annotation-chips";
import { PresetSheet } from "./preset-sheet";
import { schemaParams } from "./schema-params";
import type { ServerTabProps } from "./server-tab-props";
import { DeletePresetDialog, ToolPresets } from "./tool-presets";
import { ToolSettingsSheet } from "./tool-settings-sheet";
import { useCallCounts } from "./use-call-counts";

/** Grid row of the Tools tab: a tool with its calls in the last 24 hours and its presets. */
type ToolRow = ToolInfo & {
  /** Calls of the tool in the last 24 hours, or undefined while the count loads. */
  calls: number | undefined;
  /** Presets of the tool ordered by name, or undefined while the presets load. */
  presets: ToolPreset[] | undefined;
};

/** Route of the server page, whose search parameters hold the toolbar filters. */
const route = getRouteApi("/_app/servers/$serverId");

/** Preset sheet target: the base tool, and the preset to edit or undefined to add one. */
type PresetTarget = {
  /** Base tool of the preset. */
  tool: ToolInfo;
  /** Stored preset to edit, or undefined for a new preset. */
  preset: ToolPreset | undefined;
};

/** Props of `EnabledSwitch`. */
type EnabledSwitchProps = {
  /** ID of the server that owns the tool. */
  serverId: string;
  /** Tool that the switch controls. */
  tool: ToolInfo;
};

/** Enabled switch of one tool; it saves on change and reloads the capabilities. */
function EnabledSwitch({ serverId, tool }: EnabledSwitchProps) {
  /** Query client that refreshes the tool list after a change. */
  const queryClient = useQueryClient();
  /** Mutation that saves the flag. */
  const update = useUpdateToolSettings();
  return (
    <Switch
      aria-label={`Enable ${tool.name}`}
      checked={tool.enabled}
      disabled={update.isPending}
      onCheckedChange={async (enabled) => {
        try {
          // The generated client puts the name into the path unescaped, so the name is encoded here.
          await update.mutateAsync({
            id: serverId,
            name: encodeURIComponent(tool.name),
            data: {
              enabled,
              alias: tool.alias,
              description: tool.descriptionOverride,
              descriptionMode: tool.descriptionMode,
            },
          });
        } catch (error) {
          reportFailure(error, `Saving ${tool.name}`);
        }
        await Promise.all([
          queryClient.invalidateQueries({
            queryKey: getGetServerCapabilitiesQueryKey(serverId),
          }),
          // The Servers grid shows the enabled tool count of each server.
          queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
          // A disabled tool leaves every profile preview that listed it.
          queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
        ]);
      }}
    />
  );
}

/** Props of `JsonDialog`. */
type JsonDialogProps = {
  /** Tool whose schemas the dialog shows. */
  tool: ToolInfo;
  /** Closes the dialog. */
  onClose: () => void;
};

/** Read-only dialog with Shiki-highlighted JSON schemas of one tool and integrated Copy buttons. */
function JsonDialog({ tool, onClose }: JsonDialogProps) {
  /** Formatted input schema. */
  const input = JSON.stringify(tool.inputSchema, null, 2);
  /** Formatted output schema, or undefined when the tool has none. */
  const output = tool.outputSchema ? JSON.stringify(tool.outputSchema, null, 2) : undefined;
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{tool.name} schema</DialogTitle>
          <DialogDescription className="sr-only">
            Formatted JSON of the tool schemas.
          </DialogDescription>
        </DialogHeader>
        <div className="sb-scroll grid max-h-[65svh] gap-4 overflow-auto">
          <CodeBlock
            code={input}
            language="json"
            title="Input schema"
            copyLabel="Copy input schema"
          />
          {output ? (
            <CodeBlock
              code={output}
              language="json"
              title="Output schema"
              copyLabel="Copy output schema"
            />
          ) : null}
        </div>
      </DialogContent>
    </Dialog>
  );
}

/** Props of `ToolDetail`. */
type ToolDetailProps = {
  /** Tool whose parameters the row shows. */
  tool: ToolInfo;
  /** Opens the JSON dialog for the tool. */
  onViewJson: () => void;
  /** Opens the Try sheet for the tool. */
  onTry: () => void;
  /** Presets section of the tool, or its loading or error state. */
  presets: ReactNode;
};

/**
 * Expanded row: the input schema as a parameter table, the Try and View JSON buttons, then the
 * presets of the tool.
 */
function ToolDetail({ tool, onViewJson, onTry, presets }: ToolDetailProps) {
  /** Parameters of the input schema. */
  const params = schemaParams(tool.inputSchema);
  return (
    <div className="grid gap-3 whitespace-normal">
      {tool.description ? <p className="max-w-prose">{tool.description}</p> : null}
      {params.length === 0 ? (
        <p className="text-muted-foreground">No parameters.</p>
      ) : (
        <Table>
          <caption className="sr-only">Parameters of {tool.name}</caption>
          <TableHeader>
            <TableRow>
              <TableHead scope="col">Name</TableHead>
              <TableHead scope="col">Type</TableHead>
              <TableHead scope="col">Required</TableHead>
              <TableHead scope="col">Description</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {params.map((param) => (
              <TableRow key={param.name}>
                <TableCell className="font-mono">{param.name}</TableCell>
                <TableCell className="font-mono">{param.type}</TableCell>
                <TableCell>{param.required ? "Yes" : "No"}</TableCell>
                <TableCell className="whitespace-normal">{param.description}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <div className="flex gap-2">
        <Button variant="outline" size="sm" onClick={onTry}>
          Try
        </Button>
        <Button variant="outline" size="sm" onClick={onViewJson}>
          View JSON
        </Button>
      </div>
      {presets}
    </div>
  );
}

/**
 * Tools tab: the tool grid with the name, annotation chips, and description of each tool, the
 * enabled switch, and the profiles that include it. Edit opens the tool settings sheet; an expanded row lists the presets of the tool.
 */
export function ToolsTab({ server }: ServerTabProps) {
  /** Cached tools of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  /** Profiles, for the Profiles column. */
  const profiles = useListProfiles();
  /** Calls of the last 24 hours per tool name. */
  const counts = useCallCounts(server, "tool");
  /** Presets of the server. */
  const presets = useListToolPresets(server.id);
  /** Settings that hold the tool separator of the exposed names. */
  const settings = useGetSettings();
  /** Tool separator; the default applies while the settings load. */
  const separator = settings.data?.toolSeparator ?? "__";
  /** Tool whose settings sheet is open. */
  const [editing, setEditing] = useState<ToolInfo>();
  /** Base tool and preset of the open preset sheet. */
  const [presetTarget, setPresetTarget] = useState<PresetTarget>();
  /** Preset whose delete confirmation is open. */
  const [deleting, setDeleting] = useState<ToolPreset>();
  /** Tool whose JSON dialog is open. */
  const [viewing, setViewing] = useState<ToolInfo>();
  /** Tool whose Try sheet is open. */
  const [trying, setTrying] = useState<ToolInfo>();
  /** URI of a resource link that the Read sheet shows over the Try sheet. */
  const [reading, setReading] = useState<string>();
  /** Toolbar filters from the URL: state and annotation; the search text comes from `query`. */
  const search = route.useSearch();
  /** Navigation of the server page. */
  const navigate = route.useNavigate();
  /** Writes toolbar filters to the URL in place; undefined removes a filter. */
  const setFilters = (next: Partial<typeof search>) =>
    void navigate({ search: (previous) => ({ ...previous, ...next }), replace: true });
  /** Search text of the field, and its setter, which also writes the URL. */
  const [query, setQuery] = useSearchText(search.q, (q) => setFilters({ q }));
  /** Last run per tool name, kept while the tab stays open. */
  const drafts = useRef(new Map<string, ToolDraft>());
  /** Saves the draft of the open tool. */
  const saveDraft = useCallback(
    (draft: ToolDraft) => {
      if (trying) {
        drafts.current.set(trying.name, draft);
      }
    },
    [trying],
  );
  /**
   * Grid rows: the tools with their call counts and presets; a new row object makes the table read
   * the new values. The call log stores the exposed name, so an aliased tool counts under its alias.
   */
  const rows = useMemo<ToolRow[]>(() => {
    /** Lower-case search text. */
    const needle = query.trim().toLowerCase();
    return (capabilities.data?.tools ?? [])
      .filter(
        (tool) =>
          (!search.enabled || tool.enabled === (search.enabled === "enabled")) &&
          (!search.annotation || tool[search.annotation]) &&
          [tool.name, tool.alias, tool.title, tool.description].some((text) =>
            text?.toLowerCase().includes(needle),
          ),
      )
      .map((tool) => ({
        ...tool,
        calls: counts ? (counts.get(tool.alias || tool.name) ?? 0) : undefined,
        presets: presets.data
          ? presets.data.filter((preset) => preset.toolName === tool.name)
          : undefined,
      }));
  }, [capabilities.data, counts, presets.data, query, search.enabled, search.annotation]);
  /** Grid columns; the Profiles column reads the loaded profile list. */
  const columns = useMemo<DataColumn<ToolRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.name,
        sortFn: "text",
        cell: ({ row }) => (
          // The text wraps, so the column shrinks before the table scrolls sideways.
          <div className="grid max-w-prose gap-0.5 whitespace-normal">
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="font-mono font-medium wrap-anywhere">{row.original.name}</span>
              {row.original.title ? <span className="text-ink-2">{row.original.title}</span> : null}
              {annotationChips(row.original).map((chip) => (
                <Chip key={chip} tone={chip === "Destructive" ? "caution" : "neutral"}>
                  {chip}
                </Chip>
              ))}
              {row.original.presets?.length ? (
                <Pill>
                  {row.original.presets.length === 1
                    ? "1 preset"
                    : `${row.original.presets.length} presets`}
                </Pill>
              ) : null}
            </span>
            {row.original.alias ? (
              <span className="text-xs text-muted-foreground">
                Alias <span className="font-mono wrap-anywhere">{row.original.alias}</span>
              </span>
            ) : null}
            {row.original.description ? (
              // The expanded row shows a long description in full.
              <span className="line-clamp-2 text-xs text-muted-foreground">
                {row.original.description}
              </span>
            ) : null}
          </div>
        ),
      },
      {
        id: "enabled",
        header: "Enabled",
        accessorFn: (row) => (row.enabled ? 1 : 0),
        sortFn: "basic",
        cell: ({ row }) => <EnabledSwitch serverId={server.id} tool={row.original} />,
      },
      {
        id: "profiles",
        header: "Profiles",
        enableSorting: false,
        meta: { hideBelow: "xl" },
        cell: ({ row }) =>
          profilesIncluding(profiles.data ?? [], server.id, row.original.name).join(", ") || "-",
      },
      {
        id: "calls",
        header: "Calls 24h",
        accessorFn: (row) => row.calls ?? 0,
        sortFn: "basic",
        meta: { align: "end", hideBelow: "sm" },
        cell: ({ row }) => <span className="tabular-nums">{row.original.calls ?? "-"}</span>,
      },
      {
        id: "try",
        header: "Actions",
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => (
          <div className="flex justify-end gap-1">
            {/* Below `sm` the two buttons move into the row menu, so the column stays narrow. */}
            <span className="sm:hidden">
              <RowActionsMenu label={`Actions for ${row.original.name}`}>
                <DropdownMenuItem onClick={() => setTrying(row.original)}>
                  <Play aria-hidden="true" />
                  Try
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => setEditing(row.original)}>
                  <Pencil aria-hidden="true" />
                  Edit
                </DropdownMenuItem>
              </RowActionsMenu>
            </span>
            <Button
              variant="ghost"
              size="sm"
              className="max-sm:hidden"
              aria-label={`Try ${row.original.name}`}
              data-testid={`try-tool-${row.original.name}`}
              onClick={() => setTrying(row.original)}
            >
              Try
            </Button>
            <Button
              variant="ghost"
              size="sm"
              className="max-sm:hidden"
              aria-label={`Edit ${row.original.name}`}
              data-testid={`edit-tool-${row.original.name}`}
              onClick={() => setEditing(row.original)}
            >
              Edit
            </Button>
          </div>
        ),
      },
    ],
    [server.id, profiles.data],
  );
  if (!capabilities.data) {
    return capabilities.isError ? (
      <LoadError queries={[capabilities]} />
    ) : (
      <Skeleton className="h-40" />
    );
  }
  /** All cached tools, before the filters. */
  const tools = capabilities.data.tools ?? [];
  /** Count of the enabled tools, for the state filter. */
  const enabledCount = tools.filter((tool) => tool.enabled).length;
  /** Resets the toolbar filters; undefined while none is set. */
  const clearFilters =
    query || search.enabled || search.annotation
      ? () => {
          setQuery("");
          setFilters({ enabled: undefined, annotation: undefined });
        }
      : undefined;
  return (
    // Not a named section: the table region has the same name, and landmark names must differ.
    <div className="grid grid-cols-1 gap-3">
      <h2 className="sr-only">Tools</h2>
      <div className="flex flex-wrap items-center gap-2.5">
        <SearchField
          label="Search tools"
          value={query}
          onChange={setQuery}
          className="w-full sm:w-56"
        />
        <SegmentedControl
          aria-label="Filter tools by state"
          options={[
            { value: "all", label: "All", count: tools.length },
            { value: "enabled", label: "Enabled", count: enabledCount },
            { value: "disabled", label: "Disabled", count: tools.length - enabledCount },
          ]}
          value={search.enabled ?? "all"}
          onValueChange={(state) => setFilters({ enabled: state === "all" ? undefined : state })}
        />
        <Select
          value={search.annotation ?? "all"}
          onValueChange={(value) =>
            setFilters({
              annotation: value === "all" ? undefined : (value as "readOnly" | "destructive"),
            })
          }
        >
          <SelectTrigger aria-label="Annotation filter" className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All annotations</SelectItem>
            <SelectItem value="readOnly">Read-only</SelectItem>
            <SelectItem value="destructive">Destructive</SelectItem>
          </SelectContent>
        </Select>
        {clearFilters ? <ClearFilters onClick={clearFilters} /> : null}
      </div>
      <DataTable
        caption="Tools"
        columns={columns}
        data={rows}
        getRowId={(row) => row.name}
        expandLabel={(row) => `Show parameters of ${row.name}`}
        expandTestId={(row) => `expand-tool-${row.name}`}
        renderExpanded={(row) => (
          <ToolDetail
            tool={row}
            onViewJson={() => setViewing(row)}
            onTry={() => setTrying(row)}
            presets={
              row.presets ? (
                <ToolPresets
                  toolName={row.name}
                  presets={row.presets}
                  onEdit={(preset) => setPresetTarget({ tool: row, preset })}
                  onDelete={setDeleting}
                />
              ) : presets.isError ? (
                <LoadError queries={[presets]} />
              ) : (
                <Skeleton className="h-16" />
              )
            }
          />
        )}
        empty={emptyText(
          tools.length > 0 ? clearFilters : undefined,
          "No tools match the filters.",
          server.enabled ? "No cached tools." : "No cached tools. Start the server to load them.",
        )}
      />
      {viewing ? <JsonDialog tool={viewing} onClose={() => setViewing(undefined)} /> : null}
      {trying ? (
        <TryToolSheet
          key={trying.name}
          server={server}
          tool={trying}
          draft={drafts.current.get(trying.name)}
          onDraft={saveDraft}
          onReadResource={setReading}
          onClose={() => setTrying(undefined)}
        />
      ) : null}
      {reading ? (
        <ReadResourceSheet
          key={reading}
          server={server}
          target={{ uri: reading }}
          onClose={() => setReading(undefined)}
        />
      ) : null}
      {editing ? (
        <ToolSettingsSheet
          key={editing.name}
          server={server}
          tool={editing}
          separator={separator}
          onClose={() => setEditing(undefined)}
        />
      ) : null}
      {presetTarget ? (
        <PresetSheet
          key={presetTarget.preset?.id ?? `new-${presetTarget.tool.name}`}
          server={server}
          tool={presetTarget.tool}
          preset={presetTarget.preset}
          separator={separator}
          onClose={() => setPresetTarget(undefined)}
        />
      ) : null}
      <DeletePresetDialog
        serverId={server.id}
        preset={deleting}
        exposedName={`${server.slug}${separator}${deleting?.name ?? ""}`}
        onClose={() => setDeleting(undefined)}
      />
    </div>
  );
}
