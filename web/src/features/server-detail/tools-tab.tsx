import { useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import {
  getGetServerCapabilitiesQueryKey,
  type ToolInfo,
  useGetServerCapabilities,
  useListProfiles,
  useUpdateToolSettings,
} from "@/api/gen/signalbox";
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
import { copyText } from "@/lib/clipboard";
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
            data: { enabled },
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

/** Read-only dialog with the formatted JSON schemas of one tool and a Copy button. */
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
        <div className="grid max-h-[60svh] gap-3 overflow-auto">
          <h3 className="text-sm font-medium">Input schema</h3>
          {/* The block scrolls, so it takes the keyboard focus. */}
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable */}
          <pre tabIndex={0} className="overflow-auto rounded-md bg-muted p-3 font-mono text-xs">
            {input}
          </pre>
          {output ? (
            <>
              <h3 className="text-sm font-medium">Output schema</h3>
              {/* biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable */}
              <pre tabIndex={0} className="overflow-auto rounded-md bg-muted p-3 font-mono text-xs">
                {output}
              </pre>
            </>
          ) : null}
        </div>
        <div>
          <Button
            variant="outline"
            onClick={() => {
              copyText(output ? `${input}\n\n${output}` : input).then(
                () => toast.success("Schema copied."),
                () => toast.error("Copy failed. Select the text and copy it by hand."),
              );
            }}
          >
            Copy
          </Button>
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
};

/** Expanded row: the input schema as a parameter table and the View JSON button. */
function ToolDetail({ tool, onViewJson }: ToolDetailProps) {
  /** Parameters of the input schema. */
  const params = schemaParams(tool.inputSchema);
  return (
    <div className="grid gap-2 py-2">
      {tool.description ? <p>{tool.description}</p> : null}
      {params.length === 0 ? (
        <p className="text-muted-foreground">This tool takes no parameters.</p>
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
      <div>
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
      { id: "title", header: "Title", accessorFn: (row) => row.title ?? "", sortFn: "text" },
      {
        id: "annotations",
        header: "Annotations",
        enableSorting: false,
        cell: ({ row }) => (
          <div className="flex flex-wrap gap-1">
            {annotationChips(row.original).map((chip) => (
              <Badge key={chip} variant="outline">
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
        cell: ({ row }) =>
          profilesIncluding(profiles.data ?? [], server.id, row.original.name).join(", ") || "-",
      },
      {
        id: "calls",
        header: "Calls 24h",
        accessorFn: (row) => row.calls ?? 0,
        sortFn: "basic",
        cell: ({ row }) => row.original.calls ?? "-",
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
      <h2 id="tools-heading" className="text-lg font-medium">
        Tools
      </h2>
      <DataTable
        caption="Tools"
        columns={columns}
        data={rows}
        getRowId={(row) => row.name}
        expandLabel={(row) => `Show parameters of ${row.name}`}
        renderExpanded={(row) => <ToolDetail tool={row} onViewJson={() => setViewing(row)} />}
        empty="This server has no cached tools. Start the server to fetch them."
      />
      {viewing ? <JsonDialog tool={viewing} onClose={() => setViewing(undefined)} /> : null}
    </section>
  );
}
