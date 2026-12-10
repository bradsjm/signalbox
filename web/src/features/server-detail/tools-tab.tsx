import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import {
  getGetServerCapabilitiesQueryKey,
  getListServersQueryKey,
  type ToolInfo,
  useGetServerCapabilities,
  useListProfiles,
  useUpdateToolSettings,
} from "@/api/gen/signalbox";
import { CodeBlock } from "@/components/code-block";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { schemaParams } from "./schema-params";
import type { ServerTabProps } from "./server-tab-props";
import { useCallCounts } from "./use-call-counts";

/** Grid row of the Tools tab: a tool with its calls in the last 24 hours. */
type ToolRow = ToolInfo & {
  /** Calls of the tool in the last 24 hours, or undefined while the count loads. */
  calls: number | undefined;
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
          toast.error(
            `Saving ${tool.name} failed. ${error instanceof Error ? error.message : String(error)}`,
          );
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
};

/** Expanded row: the input schema as a parameter table, then the Try and View JSON buttons. */
function ToolDetail({ tool, onViewJson, onTry }: ToolDetailProps) {
  /** Parameters of the input schema. */
  const params = schemaParams(tool.inputSchema);
  return (
    <div className="grid gap-3 py-2 whitespace-normal">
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
    </div>
  );
}

/** Tools tab: the tool grid with annotation chips, the enabled switch, and the profiles that include each tool. */
export function ToolsTab({ server }: ServerTabProps) {
  /** Cached tools of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  /** Profiles, for the Profiles column. */
  const profiles = useListProfiles();
  /** Calls of the last 24 hours per tool name. */
  const counts = useCallCounts(server, "tool");
  /** Tool whose JSON dialog is open. */
  const [viewing, setViewing] = useState<ToolInfo>();
  /** Tool whose Try sheet is open. */
  const [trying, setTrying] = useState<ToolInfo>();
  /** URI of a resource link that the Read sheet shows over the Try sheet. */
  const [reading, setReading] = useState<string>();
  /** Form values and last run per tool name, kept while the tab stays open. */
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
  /** Grid rows: the tools with their call counts; a new row object makes the table read the new count. */
  const rows = useMemo<ToolRow[]>(
    () =>
      (capabilities.data?.tools ?? []).map((tool) => ({
        ...tool,
        calls: counts ? (counts.get(tool.name) ?? 0) : undefined,
      })),
    [capabilities.data, counts],
  );
  /** Grid columns; the Profiles column reads the loaded profile list. */
  const columns = useMemo<DataColumn<ToolRow>[]>(
    () => [
      {
        id: "name",
        header: "Name",
        accessorFn: (row) => row.name,
        sortFn: "text",
        cell: ({ row }) => <span className="font-mono">{row.original.name}</span>,
      },
      {
        id: "title",
        header: "Title",
        accessorFn: (row) => row.title ?? "",
        sortFn: "text",
        meta: { hideBelow: "lg" },
        cell: ({ row }) => row.original.title || "-",
      },
      {
        id: "annotations",
        header: "Annotations",
        enableSorting: false,
        meta: { hideBelow: "md" },
        cell: ({ row }) =>
          annotationChips(row.original).length === 0 ? (
            "-"
          ) : (
            <div className="flex flex-wrap gap-1">
              {annotationChips(row.original).map((chip) => (
                <Badge key={chip} variant={chip === "destructive" ? "warning" : "secondary"}>
                  {chip}
                </Badge>
              ))}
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
        cell: ({ row }) => (
          <span className="font-mono tabular-nums">{row.original.calls ?? "-"}</span>
        ),
      },
      {
        id: "try",
        header: "Actions",
        enableSorting: false,
        meta: { align: "end" },
        cell: ({ row }) => (
          <Button
            variant="ghost"
            size="sm"
            aria-label={`Try ${row.original.name}`}
            data-testid={`try-tool-${row.original.name}`}
            onClick={() => setTrying(row.original)}
          >
            Try
          </Button>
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
  return (
    <section className="grid gap-3" aria-labelledby="tools-heading">
      <h2 id="tools-heading" className="sr-only">
        Tools
      </h2>
      <DataTable
        caption="Tools"
        columns={columns}
        data={rows}
        getRowId={(row) => row.name}
        expandLabel={(row) => `Show parameters of ${row.name}`}
        renderExpanded={(row) => (
          <ToolDetail tool={row} onViewJson={() => setViewing(row)} onTry={() => setTrying(row)} />
        )}
        empty={
          server.enabled ? "No cached tools." : "No cached tools. Start the server to load them."
        }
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
    </section>
  );
}
