import { useGetSystem } from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Skeleton } from "@/components/ui/skeleton";
import { MCP_LABEL } from "@/features/shell/top-bar";
import { formatUptime } from "@/lib/format";
import { InsetFacts } from "./inset-rows";

/** About tab: the gateway version, its uptime, and the supported MCP versions as inset fact rows. */
export function AboutTab() {
  /** System information with the version and start time. */
  const system = useGetSystem();
  if (!system.data) {
    return system.isError ? (
      <LoadError queries={[system]} className="max-w-2xl" />
    ) : (
      <Skeleton className="h-32 max-w-2xl" />
    );
  }
  return (
    <div className="max-w-2xl">
      <InsetFacts
        rows={[
          ["Version", <code key="version">{system.data.version}</code>],
          ["Uptime", formatUptime(Date.now() - new Date(system.data.startedAt).getTime())],
          ["Protocol", MCP_LABEL],
        ]}
      />
    </div>
  );
}
