import { Link } from "@tanstack/react-router";
import { ChevronDown, ChevronUp, ListFilter } from "lucide-react";
import { type KeyboardEvent, type ReactNode, useRef } from "react";
import type { CallRecord } from "@/api/gen/signalbox";
import { EraBadge } from "@/components/era-badge";
import { Outcome } from "@/components/outcome";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { agentLabel } from "@/lib/agent";
import { formatDateTime, formatLatency } from "@/lib/format";

/** Props of `CallDetailsSheet`. */
type CallDetailsSheetProps = {
  /** Call to show, or undefined while the sheet is closed. */
  call: CallRecord | undefined;
  /** Name of the client of the call. */
  clientName: string;
  /** Display name of the server of the call. */
  serverName: string;
  /** Shows the newer call above this one in the feed, or undefined at the top. */
  onPrevious: (() => void) | undefined;
  /** Shows the older call below this one in the feed, or undefined at the bottom. */
  onNext: (() => void) | undefined;
  /** Filters the feed to the tool of the call. */
  onFilterTool: (call: CallRecord) => void;
  /** Closes the sheet. */
  onClose: () => void;
};

/** Props of `StepButton`. */
type StepButtonProps = {
  /** Accessible name and tooltip text. */
  label: string;
  /** Key that does the same, shown in the tooltip. */
  shortcut: string;
  /** Moves to the call, or undefined when there is none. */
  onClick: (() => void) | undefined;
  /** Arrow icon. */
  children: ReactNode;
};

/** Icon button that moves the sheet to the previous or next call, with its key in a tooltip. */
function StepButton({ label, shortcut, onClick, children }: StepButtonProps) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={label}
            aria-keyshortcuts={shortcut === "↑" ? "ArrowUp" : "ArrowDown"}
            // aria-disabled keeps focus on the button at the first or last call; disabled would drop
            // focus to the page and stop the arrow keys of the sheet.
            aria-disabled={!onClick}
            className="aria-disabled:cursor-default aria-disabled:opacity-50"
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label} <kbd className="sb-kbd">{shortcut}</kbd>
      </TooltipContent>
    </Tooltip>
  );
}

/** Outcomes that the upstream server causes, so its logs can explain them. */
const SERVER_FAULTS = new Set(["tool_error", "protocol_error", "not_ready", "timeout"]);

/**
 * Side sheet with inset grouped facts of one call: outcome, client, agent, era, server, tool,
 * timing, and error. Client and server link to their pages; Arrow Up and Arrow Down move to the
 * newer and older call of the feed while the sheet is open.
 */
export function CallDetailsSheet({
  call,
  clientName,
  serverName,
  onPrevious,
  onNext,
  onFilterTool,
  onClose,
}: CallDetailsSheetProps) {
  /** Ordered fact rows shown inside the inset group. */
  const rows: [string, ReactNode][] = call
    ? [
        ["Outcome", <Outcome key="outcome" outcome={call.outcome} />],
        [
          "Client",
          <Link
            key="client"
            to="/clients/$clientId"
            params={{ clientId: call.clientId }}
            search={{ tab: "overview" }}
            className="text-link hover:underline"
          >
            {clientName}
          </Link>,
        ],
        ["Agent", agentLabel(call.agentName, call.agentVersion)],
        ["Era", <EraBadge key="era" era={call.era} />],
        [
          "Server",
          // A denied or unknown call has no server, so the row shows a hyphen and no link.
          call.serverId ? (
            <Link
              key="server"
              to="/servers/$serverId"
              params={{ serverId: call.serverId }}
              search={{ tab: "overview" }}
              className="text-link hover:underline"
            >
              {serverName}
            </Link>
          ) : (
            <span key="server" className="text-muted-foreground">
              -
            </span>
          ),
        ],
        [
          "Tool",
          <span key="tool" className="font-mono text-xs break-all">
            {call.name}
          </span>,
        ],
        [
          "Started",
          <span key="started" className="font-mono text-xs tabular-nums">
            {formatDateTime(call.startedAt)}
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

  /** Link to the Logs tab of the server, for an outcome that the server caused. */
  const logsLink =
    call?.serverId && SERVER_FAULTS.has(call.outcome) ? (
      <Link
        to="/servers/$serverId"
        params={{ serverId: call.serverId }}
        search={{ tab: "logs" }}
        className="w-fit text-xs text-link hover:underline"
      >
        Server logs
      </Link>
    ) : null;

  /** Title of the sheet; it takes the focus when the sheet opens. */
  const titleRef = useRef<HTMLHeadingElement>(null);

  /** Moves to the newer or older call on Arrow Up or Arrow Down, outside text fields. */
  const onKeyDown = (event: KeyboardEvent) => {
    if (
      event.altKey ||
      event.ctrlKey ||
      event.metaKey ||
      (event.target as HTMLElement).closest("input,textarea,[role=menu],[role=listbox]")
    ) {
      return;
    }
    /** Handler of the pressed arrow, if any. */
    const step =
      event.key === "ArrowUp" ? onPrevious : event.key === "ArrowDown" ? onNext : undefined;
    if (step) {
      event.preventDefault();
      step();
    }
  };

  return (
    <Sheet open={call !== undefined} onOpenChange={(open) => !open && onClose()}>
      {/* Focus starts on the title, so no step tooltip covers the facts and one Escape closes the sheet. */}
      <SheetContent initialFocus={titleRef} onKeyDown={onKeyDown}>
        <SheetHeader className="flex-row items-center gap-2 pr-14">
          <div className="grid min-w-0 gap-1">
            <SheetTitle ref={titleRef} tabIndex={-1} className="outline-none">
              Call details
            </SheetTitle>
            <SheetDescription className="sr-only">Facts of the selected call.</SheetDescription>
          </div>
          <div className="ml-auto flex items-center gap-0.5">
            <StepButton label="Newer call" shortcut="↑" onClick={onPrevious}>
              <ChevronUp aria-hidden="true" />
            </StepButton>
            <StepButton label="Older call" shortcut="↓" onClick={onNext}>
              <ChevronDown aria-hidden="true" />
            </StepButton>
          </div>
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
                  <dd className="min-w-0 text-right font-medium text-foreground">{value}</dd>
                </div>
              ))}
            </dl>
            {call.error ? (
              <div className="grid gap-1.5">
                <div className="flex items-baseline justify-between gap-2">
                  <div className="text-xs font-medium text-destructive">Error</div>
                  {logsLink}
                </div>
                <pre className="m-0 overflow-x-auto rounded-lg border border-[color-mix(in_oklab,var(--destructive)_30%,transparent)] bg-[color-mix(in_oklab,var(--destructive)_9%,var(--card))] p-3 font-mono text-xs whitespace-pre-wrap break-words text-destructive">
                  {call.error}
                </pre>
              </div>
            ) : (
              logsLink
            )}
          </div>
        ) : null}
        {call ? (
          <SheetFooter className="flex-row">
            <Button variant="outline" size="sm" onClick={() => onFilterTool(call)}>
              <ListFilter aria-hidden="true" />
              Filter to this tool
            </Button>
          </SheetFooter>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
