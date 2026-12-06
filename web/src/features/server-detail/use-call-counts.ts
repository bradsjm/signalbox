import { useMemo } from "react";
import { type Server, useGetCallSummary, useGetSettings } from "@/api/gen/signalbox";

/**
 * Returns the calls of the last 24 hours per upstream name of a server, for tools or prompts.
 * The call log stores the exposed name, which is the server slug, the tool separator, and the
 * upstream name, so the hook strips that prefix. The map is undefined until the data loads.
 */
export function useCallCounts(
  server: Server,
  kind: "tool" | "prompt",
): Map<string, number> | undefined {
  /** Settings that hold the tool separator. */
  const settings = useGetSettings();
  /** Call counts of the server per exposed name. */
  const summary = useGetCallSummary({ window: "24h", groupBy: "name", kind, serverId: server.id });
  return useMemo(() => {
    if (!summary.data || !settings.data) {
      return undefined;
    }
    /** Prefix that the gateway puts before each upstream name. */
    const prefix = `${server.slug}${settings.data.toolSeparator}`;
    return new Map(
      (summary.data.items ?? []).map((item) => [
        item.name.startsWith(prefix) ? item.name.slice(prefix.length) : item.name,
        item.calls,
      ]),
    );
  }, [summary.data, settings.data, server.slug]);
}
