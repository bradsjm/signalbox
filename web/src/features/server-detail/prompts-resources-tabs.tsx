import {
  type PromptInfo,
  type ResourceInfo,
  type TemplateInfo,
  useGetServerCapabilities,
} from "@/api/gen/signalbox";
import { type DataColumn, DataTable } from "@/components/data-table";
import { Skeleton } from "@/components/ui/skeleton";
import type { ServerTabProps } from "./server-tab-props";

/** Columns of the prompt grid: name and arguments, with required arguments marked. */
const PROMPT_COLUMNS: DataColumn<PromptInfo>[] = [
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
  if (!capabilities.data) {
    return <Skeleton className="h-40" />;
  }
  return (
    <section className="grid gap-3" aria-labelledby="prompts-heading">
      <h2 id="prompts-heading" className="text-lg font-medium">
        Prompts
      </h2>
      <DataTable
        caption="Prompts"
        columns={PROMPT_COLUMNS}
        data={capabilities.data.prompts ?? []}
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
    return <Skeleton className="h-40" />;
  }
  return (
    <section className="grid gap-6" aria-labelledby="resources-heading">
      <div className="grid gap-3">
        <h2 id="resources-heading" className="text-lg font-medium">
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
        <h3 className="text-base font-medium">Templates</h3>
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
