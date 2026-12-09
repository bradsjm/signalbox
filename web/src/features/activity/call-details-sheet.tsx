import type { CallRecord } from "@/api/gen/signalbox";
import { Outcome } from "@/components/outcome";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { agentLabel } from "@/lib/agent";
import { formatLatency } from "@/lib/format";

/** Props of `CallDetailsSheet`. */
type CallDetailsSheetProps = {
  /** Call to show, or undefined while the sheet is closed. */
  call: CallRecord | undefined;
  /** Name of the client of the call. */
  clientName: string;
  /** Display name of the server of the call. */
  serverName: string;
  /** Closes the sheet. */
  onClose: () => void;
};

/** Side sheet with inset grouped facts of one call: client, agent, server, tool, timing, outcome, and error. */
export function CallDetailsSheet({ call, clientName, serverName, onClose }: CallDetailsSheetProps) {
  /** Ordered fact rows shown inside the inset group. */
  const rows: [string, React.ReactNode][] = call
    ? [
        ["Outcome", <Outcome key="outcome" outcome={call.outcome} />],
        ["Client", clientName],
        ["Agent", agentLabel(call.agentName, call.agentVersion)],
        ["Server", serverName],
        [
          "Tool",
          <span key="tool" className="font-mono text-xs break-all">
            {call.name}
          </span>,
        ],
        [
          "Started",
          <span key="started" className="font-mono text-xs tabular-nums">
            {new Date(call.startedAt).toLocaleString("en-GB")}
          </span>,
        ],
        [
          "Duration",
          <span key="dur" className="font-mono text-xs tabular-nums">
            {formatLatency(call.durationMs)}
          </span>,
        ],
      ]
    : [];

  return (
    <Sheet open={call !== undefined} onOpenChange={(open) => !open && onClose()}>
      <SheetContent>
        <SheetHeader>
          <SheetTitle>Call details</SheetTitle>
          <SheetDescription className="sr-only">Facts of the selected call.</SheetDescription>
        </SheetHeader>
        {call ? (
          <div className="grid gap-4 px-5 pb-5">
            <dl className="sb-inset-group m-0">
              {rows.map(([label, value]) => (
                <div
                  key={label}
                  className="sb-inset-row flex items-baseline justify-between gap-4 px-3.5 py-2.5 text-sm"
                >
                  <dt className="shrink-0 text-xs text-muted-foreground">{label}</dt>
                  <dd className="text-right font-medium text-foreground">{value}</dd>
                </div>
              ))}
            </dl>
            {call.error ? (
              <div className="grid gap-1.5">
                <div className="text-xs font-medium text-destructive">Error</div>
                <pre className="m-0 overflow-x-auto rounded-lg border border-[color-mix(in_oklab,var(--destructive)_30%,transparent)] bg-[color-mix(in_oklab,var(--destructive)_9%,var(--card))] p-3 font-mono text-xs whitespace-pre-wrap break-words text-destructive">
                  {call.error}
                </pre>
              </div>
            ) : null}
          </div>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
