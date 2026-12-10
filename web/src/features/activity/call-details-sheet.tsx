import { Link } from "@tanstack/react-router";
import { ChevronDown, ChevronUp, ListFilter } from "lucide-react";
import { type KeyboardEvent, type ReactNode, useId, useRef } from "react";
import { ApiError } from "@/api/errors";
import { type CallRecord, useGetCall, useGetSettings } from "@/api/gen/signalbox";
import { CodeBlock } from "@/components/code-block";
import { EraBadge } from "@/components/era-badge";
import { LoadError } from "@/components/load-error";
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
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { agentLabel } from "@/lib/agent";
import { formatDateTime, formatLatency } from "@/lib/format";
import { SIGNALBOX_SERVER_ID } from "@/lib/server-names";
import { payloadPartView, showsCaptureOffNotice } from "./call-payload";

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

/** Props of `PayloadPart`. */
type PayloadPartProps = {
  /** Heading of the code view: "Arguments" or "Result". */
  title: string;
  /** Captured part as the API returns it. */
  part: unknown;
  /** `truncated` flag of the payload. */
  truncated: boolean;
  /** Test ID of the part. */
  testId: string;
};

/**
 * One captured payload part as a read-only JSON view with a Copy button, as the Tools tab "View
 * JSON" dialog shows schemas. A part that the gateway cut at 64 KiB shows as wrapped raw text with
 * a note under it.
 */
function PayloadPart({ title, part, truncated, testId }: PayloadPartProps) {
  /** Element ID of the heading. */
  const titleId = useId();
  /** Text, language, and cut flag of the part. */
  const view = payloadPartView(part, truncated);
  return (
    <div data-testid={testId} className="grid gap-1.5">
      <CodeBlock
        code={view.code}
        language={view.language}
        title={title}
        titleId={titleId}
        copyLabel={`Copy ${title.toLowerCase()}`}
        scrollClassName="max-h-96"
        wrap={view.cut}
      />
      {view.cut ? <p className="text-xs text-muted-foreground">Truncated at 64 KiB.</p> : null}
    </div>
  );
}

/** Props of `CallPayload`. */
type CallPayloadProps = {
  /** ID of a call whose record has a payload. */
  callId: string;
};

/**
 * Arguments and result of a call with a stored payload. The list rows carry only `hasPayload`, so
 * this fetches the record by ID.
 */
function CallPayload({ callId }: CallPayloadProps) {
  /** Stored record of the call with its payload. */
  const detail = useGetCall(callId, {
    query: {
      // A stored record never changes. The key does not start with `/calls`, so the live stream
      // does not refetch up to 128 KiB of payload every few seconds while the drawer is open.
      queryKey: ["call-detail", callId],
      staleTime: Number.POSITIVE_INFINITY,
      // A live call reaches the feed up to 1 s before the gateway stores it, so a 404 retries too.
      retry: (failureCount, error) =>
        failureCount < 3 &&
        !(error instanceof ApiError && error.status < 500 && error.status !== 404),
    },
  });
  if (detail.isError) {
    return <LoadError queries={[detail]} />;
  }
  if (!detail.data) {
    // The placeholders use the code surface, because the muted skeleton color matches the dark
    // sheet background.
    return (
      <div className="grid gap-4">
        <Skeleton className="h-28 rounded-lg border border-border bg-code-bg" />
        <Skeleton className="h-28 rounded-lg border border-border bg-code-bg" />
      </div>
    );
  }
  /** Payload of the record; the API omits a stored payload that it cannot decode. */
  const payload = detail.data.payload;
  if (!payload) {
    return null;
  }
  return (
    <div className="grid gap-4">
      <PayloadPart
        title="Arguments"
        part={payload.arguments}
        truncated={payload.truncated}
        testId="call-payload-arguments"
      />
      <PayloadPart
        title="Result"
        part={payload.result}
        truncated={payload.truncated}
        testId="call-payload-result"
      />
    </div>
  );
}

/** Props of `CaptureOffNotice`. */
type CaptureOffNoticeProps = {
  /** Call without a stored payload. */
  call: CallRecord;
};

/** Notice for a call without a payload while payload capture is on now; nothing otherwise. */
function CaptureOffNotice({ call }: CaptureOffNoticeProps) {
  /** Current settings; the notice waits for them and stays hidden when they fail to load. */
  const settings = useGetSettings();
  return showsCaptureOffNotice(call, settings.data?.payloadCapture === true) ? (
    <p className="text-xs text-muted-foreground">Payload capture was off for this call.</p>
  ) : null;
}

/**
 * Side sheet with inset grouped facts of one call: outcome, client, agent, era, server, tool,
 * timing, and error, then the captured arguments and result when the call has a payload. Client
 * and server link to their pages; Arrow Up and Arrow Down move to the newer and older call of the
 * feed while the sheet is open.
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
          // A denied or unknown call has no server, so the row shows a hyphen and no link. The
          // built-in Signalbox tools have no server page, so their name is plain text.
          call.serverId === SIGNALBOX_SERVER_ID ? (
            <span key="server">{serverName}</span>
          ) : call.serverId ? (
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

  /** Link to the Logs tab of the server, for an outcome that the server caused; the built-in Signalbox tools have no logs. */
  const logsLink =
    call?.serverId && call.serverId !== SIGNALBOX_SERVER_ID && SERVER_FAULTS.has(call.outcome) ? (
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

  /**
   * Moves to the newer or older call on Arrow Up or Arrow Down, outside text fields and outside a
   * focused code view, which the arrows scroll.
   */
  const onKeyDown = (event: KeyboardEvent) => {
    if (
      event.altKey ||
      event.ctrlKey ||
      event.metaKey ||
      (event.target as HTMLElement).closest(
        "input,textarea,[role=menu],[role=listbox],[data-slot=code-scroll]",
      )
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
            {call.hasPayload ? <CallPayload callId={call.id} /> : <CaptureOffNotice call={call} />}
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
