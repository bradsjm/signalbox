import { useMemo } from "react";
import {
  type PromptInfo,
  type ResourceInfo,
  type TemplateInfo,
  useGetServerCapabilities,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { LoadError } from "@/components/load-error";
import { Skeleton } from "@/components/ui/skeleton";
import type { ServerTabProps } from "./server-tab-props";
import { useCallCounts } from "./use-call-counts";

/** Grid row of the Prompts tab: a prompt with its calls in the last 24 hours. */
type PromptRow = PromptInfo & {
  /** Calls of the prompt in the last 24 hours, or undefined while the count loads. */
  calls: number | undefined;
};

/** Columns of the prompt grid: name, arguments with required arguments marked, and calls in the last 24 hours. */
const PROMPT_COLUMNS: DataColumn<PromptRow>[] = [
  {
    id: "name",
    header: "Name",
    accessorFn: (row) => row.name,
    sortFn: "text",
    cell: ({ row }) => <span className="font-mono">{row.original.name}</span>,
  },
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
    cell: ({ row }) => <span className="font-mono tabular-nums">{row.original.calls ?? "-"}</span>,
  },
];

/** Columns of the resource grid: URI, name, and media type. */
const RESOURCE_COLUMNS: DataColumn<ResourceInfo>[] = [
  {
    id: "uri",
    header: "URI",
    accessorFn: (row) => row.uri,
    sortFn: "text",
    cell: ({ row }) => <span className="font-mono">{row.original.uri}</span>,
  },
  { id: "name", header: "Name", accessorFn: (row) => row.name, sortFn: "text" },
  {
    id: "mimeType",
    meta: { hideBelow: "md" },
    header: "MIME type",
    accessorFn: (row) => row.mimeType ?? "",
    sortFn: "text",
    cell: ({ row }) => <span className="font-mono">{row.original.mimeType ?? "-"}</span>,
  },
];

/** Columns of the resource template grid: URI template and name. */
const TEMPLATE_COLUMNS: DataColumn<TemplateInfo>[] = [
  {
    id: "uriTemplate",
    header: "URI template",
    accessorFn: (row) => row.uriTemplate,
    sortFn: "text",
    cell: ({ row }) => <span className="font-mono">{row.original.uriTemplate}</span>,
  },
  { id: "name", header: "Name", accessorFn: (row) => row.name, sortFn: "text" },
];

/** Prompts tab: the grid of cached prompts with their arguments. */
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
  if (!capabilities.data) {
    return capabilities.isError ? (
      <LoadError queries={[capabilities]} />
    ) : (
      <Skeleton className="h-40" />
    );
  }
  return (
    <section className="grid gap-3" aria-labelledby="prompts-heading">
      <h2 id="prompts-heading" className="sr-only">
        Prompts
      </h2>
      <DataTable
        caption="Prompts"
        columns={PROMPT_COLUMNS}
        data={rows}
        getRowId={(row) => row.name}
        empty="This server has no cached prompts."
      />
    </section>
  );
}

/** Resources tab: the grid of cached resources and a second grid of resource templates. */
export function ResourcesTab({ server }: ServerTabProps) {
  /** Cached definitions of the server. */
  const capabilities = useGetServerCapabilities(server.id);
  if (!capabilities.data) {
    return capabilities.isError ? (
      <LoadError queries={[capabilities]} />
    ) : (
      <Skeleton className="h-40" />
    );
  }
  return (
    <section className="grid gap-6" aria-labelledby="resources-heading">
      <div className="grid gap-3">
        <h2 id="resources-heading" className="sr-only">
          Resources
        </h2>
        <DataTable
          caption="Resources"
          columns={RESOURCE_COLUMNS}
          data={capabilities.data.resources ?? []}
          getRowId={(row) => row.uri}
          empty="This server has no cached resources."
        />
      </div>
      <div className="grid gap-3">
        <h3 className="sb-heading">Templates</h3>
        <DataTable
          caption="Resource templates"
          columns={TEMPLATE_COLUMNS}
          data={capabilities.data.templates ?? []}
          getRowId={(row) => row.uriTemplate}
          empty="This server has no cached resource templates."
        />
      </div>
    </section>
  );
}
