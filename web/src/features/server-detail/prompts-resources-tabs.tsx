import { useMemo, useState } from "react";
import {
  type PromptInfo,
  type ResourceInfo,
  type TemplateInfo,
  useGetServerCapabilities,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { PromptPreviewSheet } from "@/features/try/prompt-preview-sheet";
import { ReadResourceSheet, type ReadTarget } from "@/features/try/read-resource-sheet";
import type { ServerTabProps } from "./server-tab-props";
import { useCallCounts } from "./use-call-counts";

/** Grid row of the Prompts tab: a prompt with its calls in the last 24 hours. */
type PromptRow = PromptInfo & {
  /** Calls of the prompt in the last 24 hours, or undefined while the count loads. */
  calls: number | undefined;
};

/** Returns a sortable grid column whose value is machine text in the mono face; "-" when empty. */
function monoColumn<T extends object>(
  id: string,
  header: string,
  value: (row: T) => string,
  hideBelow?: "md",
): DataColumn<T> {
  return {
    id,
    header,
    accessorFn: value,
    sortFn: "text",
    meta: { hideBelow },
    cell: ({ row }) => <span className="font-mono">{value(row.original) || "-"}</span>,
  };
}

/** Columns of the prompt grid: name, arguments with required arguments marked, and calls in the last 24 hours. */
const PROMPT_COLUMNS: DataColumn<PromptRow>[] = [
  monoColumn("name", "Name", (row) => row.name),
  {
    id: "arguments",
    header: "Arguments",
    enableSorting: false,
    cell: ({ row }) =>
      (row.original.arguments ?? []).length === 0 ? (
        "-"
      ) : (
        <span className="font-mono">
          {(row.original.arguments ?? [])
            .map((argument) => (argument.required ? `${argument.name} (required)` : argument.name))
            .join(", ")}
        </span>
      ),
  },
  {
    id: "calls",
    header: "Calls 24h",
    accessorFn: (row) => row.calls ?? 0,
    sortFn: "basic",
    meta: { align: "end" },
    cell: ({ row }) => <span className="tabular-nums">{row.original.calls ?? "-"}</span>,
  },
];

/** Columns of the resource grid: URI, name, and media type. */
const RESOURCE_COLUMNS: DataColumn<ResourceInfo>[] = [
  monoColumn("uri", "URI", (row) => row.uri),
  { id: "name", header: "Name", accessorFn: (row) => row.name, sortFn: "text" },
  monoColumn("mimeType", "MIME type", (row) => row.mimeType ?? "", "md"),
];

/** Columns of the resource template grid: URI template and name. */
const TEMPLATE_COLUMNS: DataColumn<TemplateInfo>[] = [
  monoColumn("uriTemplate", "URI template", (row) => row.uriTemplate),
  { id: "name", header: "Name", accessorFn: (row) => row.name, sortFn: "text" },
];

/** Returns the last grid column with one action button per row; its test ID is `<testId>-<name>`. */
function actionColumn<T extends object>(
  label: string,
  name: (row: T) => string,
  testId: string,
  onClick: (row: T) => void,
): DataColumn<T> {
  return {
    id: "actions",
    header: "Actions",
    enableSorting: false,
    meta: { align: "end" },
    cell: ({ row }) => (
      <Button
        variant="ghost"
        size="sm"
        aria-label={`${label} ${name(row.original)}`}
        data-testid={`${testId}-${name(row.original)}`}
        onClick={() => onClick(row.original)}
      >
        {label}
      </Button>
    ),
  };
}

/** Loading or error view of the capabilities query while it has no data. */
function Pending({ query }: { query: ReturnType<typeof useGetServerCapabilities> }) {
  return query.isError ? <LoadError queries={[query]} /> : <Skeleton className="h-40" />;
}

/** Prompts tab: the grid of cached prompts with their arguments and a Preview action. */
export function PromptsTab({ server }: ServerTabProps) {
  /** Cached definitions of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  /** Calls of the last 24 hours per prompt name. */
  const counts = useCallCounts(server, "prompt");
  /** Grid rows: the prompts with their call counts; a new row object makes the table read the new count. */
  const rows = useMemo<PromptRow[]>(
    () =>
      (capabilities.data?.prompts ?? []).map((prompt) => ({
        ...prompt,
        calls: counts ? (counts.get(prompt.name) ?? 0) : undefined,
      })),
    [capabilities.data, counts],
  );
  /** Prompt whose preview sheet is open. */
  const [previewing, setPreviewing] = useState<PromptInfo>();
  /** Grid columns with the Preview action. */
  const columns = useMemo(
    () => [
      ...PROMPT_COLUMNS,
      actionColumn<PromptRow>("Preview", (row) => row.name, "preview-prompt", setPreviewing),
    ],
    [],
  );
  if (!capabilities.data) {
    return <Pending query={capabilities} />;
  }
  return (
    <section className="grid gap-3" aria-labelledby="prompts-heading">
      <h2 id="prompts-heading" className="sr-only">
        Prompts
      </h2>
      <DataTable
        caption="Prompts"
        columns={columns}
        data={rows}
        getRowId={(row) => row.name}
        empty="This server has no cached prompts."
      />
      {previewing ? (
        <PromptPreviewSheet
          key={previewing.name}
          server={server}
          prompt={previewing}
          onClose={() => setPreviewing(undefined)}
        />
      ) : null}
    </section>
  );
}

/** Resources tab: the grid of cached resources and a second grid of resource templates, each with a Read action. */
export function ResourcesTab({ server }: ServerTabProps) {
  /** Cached definitions of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  /** Resource or template whose Read sheet is open. */
  const [reading, setReading] = useState<ReadTarget>();
  /** Resource grid columns with the Read action. */
  const resourceColumns = useMemo(
    () => [
      ...RESOURCE_COLUMNS,
      actionColumn<ResourceInfo>(
        "Read",
        (row) => row.uri,
        "read-resource",
        (row) => setReading({ uri: row.uri }),
      ),
    ],
    [],
  );
  /** Template grid columns with the Read action. */
  const templateColumns = useMemo(
    () => [
      ...TEMPLATE_COLUMNS,
      actionColumn<TemplateInfo>(
        "Read",
        (row) => row.uriTemplate,
        "read-template",
        (row) => setReading({ template: row }),
      ),
    ],
    [],
  );
  if (!capabilities.data) {
    return <Pending query={capabilities} />;
  }
  return (
    <section className="grid gap-6" aria-labelledby="resources-heading">
      <div className="grid gap-3">
        <h2 id="resources-heading" className="sr-only">
          Resources
        </h2>
        <DataTable
          caption="Resources"
          columns={resourceColumns}
          data={capabilities.data.resources ?? []}
          getRowId={(row) => row.uri}
          empty="This server has no cached resources."
        />
      </div>
      <div className="grid gap-3">
        <h3 className="sb-heading">Templates</h3>
        <DataTable
          caption="Resource templates"
          columns={templateColumns}
          data={capabilities.data.templates ?? []}
          getRowId={(row) => row.uriTemplate}
          empty="This server has no cached resource templates."
        />
      </div>
      {reading ? (
        <ReadResourceSheet
          key={"uri" in reading ? reading.uri : reading.template.uriTemplate}
          server={server}
          target={reading}
          onClose={() => setReading(undefined)}
        />
      ) : null}
    </section>
  );
}
