import { useGetSystem } from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Skeleton } from "@/components/ui/skeleton";
import { MCP_LABEL } from "@/features/shell/top-bar";
import { formatUptime } from "@/lib/format";

/** About tab: the gateway version, its uptime, and the supported MCP versions. */
export function AboutTab() {
  /** System information with the version and start time. */
  const system = useGetSystem();
  if (!system.data) {
    return system.isError ? (
      <LoadError queries={[system]} className="max-w-xl" />
    ) : (
      <Skeleton className="h-24 max-w-xl" />
    );
  }
  /** Rows of label and value pairs. */
  const rows: [string, string][] = [
    ["Version", system.data.version],
    ["Uptime", formatUptime(Date.now() - new Date(system.data.startedAt).getTime())],
    ["Protocol", MCP_LABEL],
  ];
  return (
    <dl className="grid max-w-xl grid-cols-[max-content_1fr] gap-x-6 gap-y-1">
      {rows.map(([label, value]) => (
        <div key={label} className="contents">
          <dt className="text-muted-foreground">{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  );
}
