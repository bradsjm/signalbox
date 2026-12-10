import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import { type GetCallSummaryWindow, type Server, useGetCallSummary } from "@/api/gen/signalbox";
import { ErrorRate } from "@/components/error-rate";
import { StatePill } from "@/components/state-pill";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { containerUsage } from "@/features/servers/container-usage";
import { ServerIcon } from "@/features/servers/server-icon";
import { UsageBars } from "@/features/servers/usage-meter";
import { kindLabel } from "@/features/wizard/server-form";
import { formatLatency } from "@/lib/format";
import { needsAttention } from "@/lib/state-display";
import { cn } from "@/lib/utils";
import { useLive } from "@/live/live-store";

/** Returns the sort rank of a server: attention first, then not ready, then ready and healthy. */
function rank(server: Server): number {
  if (needsAttention(server)) {
    return 0;
  }
  return server.status.state === "Ready" && server.status.healthy ? 2 : 1;
}

/** Props of `ServerHealth`. */
type ServerHealthProps = {
  /** Servers of the gateway. */
  servers: Server[];
  /** Window of the totals. */
  window: GetCallSummaryWindow;
};

/**
 * Table of the enabled servers with state and the calls, error rate, and p95 of the window, from
 * one summary request grouped by server, and the live CPU and memory bars of container servers.
 * Servers that need attention sort first; their reasons show once, in the attention strip.
 */
export function ServerHealth({ servers, window }: ServerHealthProps) {
  /** Call totals per server for the window. */
  const summary = useGetCallSummary({ window, groupBy: "server" });
  /** Totals by server ID. */
  const totals = useMemo(
    () => new Map((summary.data?.items ?? []).map((item) => [item.serverId, item])),
    [summary.data],
  );
  /** Enabled servers in rank order; the sort is stable, so the list order stays within a rank. */
  const enabled = useMemo(
    () => servers.filter((server) => server.enabled).toSorted((a, b) => rank(a) - rank(b)),
    [servers],
  );
  /** True once the summary loaded; before that, and after a failure, figures show "-". */
  const loaded = summary.data !== undefined;
  /** Live state of the servers, with the container statistics. */
  const live = useLive((state) => state.servers);
  /**
   * True when an enabled server runs in a container. The CPU and memory column depends on this
   * and not on the statistics, so it does not appear and disappear with the samples.
   */
  const containers = enabled.some((server) => server.spec.kind !== "remote");

  return (
    <section aria-labelledby="server-health" className="sb-inset-group @container flex flex-col">
      <div className="flex min-h-12 items-center justify-between gap-2 border-b border-border px-4 py-2">
        <h2 id="server-health" className="sb-heading text-foreground">
          Server fleet
        </h2>
        <Link to="/servers" className="text-xs font-medium text-link hover:underline">
          All servers
        </Link>
      </div>
      {enabled.length === 0 ? (
        <p className="px-4 py-6 text-sm text-muted-foreground">No enabled servers.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className="pl-4">
                Server
              </TableHead>
              <TableHead scope="col">State</TableHead>
              <TableHead scope="col" className="text-right">
                Calls
              </TableHead>
              <TableHead scope="col" className="hidden text-right sm:table-cell">
                Errors
              </TableHead>
              <TableHead
                scope="col"
                className={cn(
                  "hidden text-right sm:table-cell",
                  containers ? "@max-[40rem]:pr-4" : "pr-4",
                )}
              >
                p95
              </TableHead>
              {containers ? (
                // A narrow card keeps the server names readable, so the column needs 40rem.
                <TableHead scope="col" className="hidden pr-4 @min-[40rem]:table-cell">
                  CPU and memory
                </TableHead>
              ) : null}
            </TableRow>
          </TableHeader>
          <TableBody>
            {enabled.map((server) => {
              /** Totals of the window for the server; absent when it had no calls. */
              const row = totals.get(server.id);
              /** Calls of the window. */
              const calls = row?.calls ?? 0;
              /** CPU and memory readings; undefined without live statistics. */
              const usage = containerUsage(server.spec, live[server.id]);
              return (
                <TableRow key={server.id}>
                  <TableCell className="w-full max-w-0 pl-4">
                    {/* The name track grows to its full width first; the kind label gets the rest. */}
                    <div className="grid min-w-0 grid-cols-[auto_minmax(0,max-content)_minmax(0,1fr)] items-center gap-2.5">
                      <span
                        aria-hidden="true"
                        className={cn(
                          "inline-flex size-7 shrink-0 items-center justify-center rounded-sm border",
                          needsAttention(server)
                            ? "border-[color-mix(in_oklab,var(--warning)_30%,transparent)] bg-[color-mix(in_oklab,var(--warning)_13%,transparent)] text-warning"
                            : "border-border bg-muted/60 text-foreground",
                        )}
                      >
                        <ServerIcon name={server.icon} className="size-3.5" />
                      </span>
                      <Link
                        to="/servers/$serverId"
                        params={{ serverId: server.id }}
                        search={{ tab: "overview" }}
                        className="truncate font-medium text-foreground hover:text-link hover:underline"
                      >
                        {server.displayName}
                      </Link>
                      <span className="hidden truncate text-xs text-muted-foreground md:block">
                        {kindLabel(server.spec)}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell>
                    <StatePill state={server.status.state} healthy={server.status.healthy} />
                  </TableCell>
                  <TableCell className="text-right font-mono">{loaded ? calls : "-"}</TableCell>
                  <TableCell className="hidden text-right font-mono sm:table-cell">
                    {loaded ? <ErrorRate calls={calls} errors={row?.errors ?? 0} /> : "-"}
                  </TableCell>
                  <TableCell
                    className={cn(
                      "hidden text-right font-mono text-muted-foreground sm:table-cell",
                      containers ? "@max-[40rem]:pr-4" : "pr-4",
                    )}
                  >
                    {loaded && calls > 0 ? formatLatency(row?.p95Ms ?? 0) : "-"}
                  </TableCell>
                  {containers ? (
                    <TableCell className="hidden py-1.5 pr-4 @min-[40rem]:table-cell">
                      {usage ? (
                        <UsageBars serverName={server.displayName} usage={usage} />
                      ) : (
                        <span className="text-muted-foreground">-</span>
                      )}
                    </TableCell>
                  ) : null}
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </section>
  );
}
