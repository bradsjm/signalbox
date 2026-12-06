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

/** Side sheet with the facts of one call: client, agent, server, tool, start time, duration, outcome, and error. */
export function CallDetailsSheet({ call, clientName, serverName, onClose }: CallDetailsSheetProps) {
  return (
    <Sheet open={call !== undefined} onOpenChange={(open) => !open && onClose()}>
      <SheetContent>
        <SheetHeader>
          <SheetTitle>Call details</SheetTitle>
          <SheetDescription className="sr-only">Facts of the selected call.</SheetDescription>
        </SheetHeader>
        {call ? (
          <dl className="grid grid-cols-[7rem_1fr] gap-x-4 gap-y-2 px-4 text-sm">
            <dt className="text-muted-foreground">Client</dt>
            <dd>{clientName}</dd>
            <dt className="text-muted-foreground">Agent</dt>
            <dd>{agentLabel(call.agentName, call.agentVersion)}</dd>
            <dt className="text-muted-foreground">Server</dt>
            <dd>{serverName}</dd>
            <dt className="text-muted-foreground">Tool</dt>
            <dd className="font-mono break-all">{call.name}</dd>
            <dt className="text-muted-foreground">Started</dt>
            <dd>{new Date(call.startedAt).toLocaleString("en-GB")}</dd>
            <dt className="text-muted-foreground">Duration</dt>
            <dd>{formatLatency(call.durationMs)}</dd>
            <dt className="text-muted-foreground">Outcome</dt>
            <dd>
              <Outcome outcome={call.outcome} />
            </dd>
            <dt className="text-muted-foreground">Error</dt>
            <dd className="break-words">{call.error || "-"}</dd>
          </dl>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
