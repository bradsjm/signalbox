import { useRouter } from "@tanstack/react-router";
import { useVirtualizer } from "@tanstack/react-virtual";
import { AnsiUp } from "ansi_up";
import { Download, Pause, Play } from "lucide-react";
import { useDeferredValue, useEffect, useId, useMemo, useRef, useState } from "react";
import { ApiError, errorMessage } from "@/api/errors";
import { ClearFilters, emptyText, SearchField } from "@/components/search-field";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Switch } from "@/components/ui/switch";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatClock } from "@/lib/format";
import { redirectToLogin } from "@/lib/session-redirect";
import { cn } from "@/lib/utils";
import { type LogEvents, streamSSE } from "@/live/sse";
import type { ServerTabProps } from "./server-tab-props";

/** Most lines that the viewer keeps; older lines drop out first. */
const MAX_LINES = 10000;

/** Height of one log row in pixels; rows do not wrap, so the height is fixed. */
const ROW_HEIGHT = 20;

/** Milliseconds to wait before the viewer reconnects after the stream ends. */
const RECONNECT_MS = 1000;

/** Pattern of an ANSI color or style escape sequence. */
const ANSI_PATTERN = new RegExp(`${String.fromCharCode(27)}\\[[0-9;]*m`, "g");

/**
 * RFC 3339 time at the start of a line, with an explicit offset, so it converts to local time
 * without guessing the zone. The gateway does not add one; many servers print one.
 */
const LEADING_TIME = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))[ \t]?/;

/** Level filter of the viewer: every line, warnings and errors, or errors only. */
type LevelFilter = "all" | "warnings" | "errors";

/** Options of the level filter. */
const LEVEL_OPTIONS: SegmentedOption<LevelFilter>[] = [
  { value: "all", label: "All" },
  { value: "warnings", label: "Warnings" },
  { value: "errors", label: "Errors" },
];

/**
 * Level words that each filter matches as whole words, case-insensitive. Log lines carry no
 * level field, so the filter reads the words that common log formats print.
 */
const LEVEL_PATTERNS: Record<Exclude<LevelFilter, "all">, RegExp> = {
  errors: /\b(?:error|err|fatal|panic)\b/i,
  warnings: /\b(?:warn|warning|error|err|fatal|panic)\b/i,
};

/**
 * Colors of the 16 ANSI classes that the converter emits, mapped to the design tokens, so log
 * colors keep their contrast on the light and the dark code surface.
 */
const ANSI_COLORS = cn(
  "[&_:is(.ansi-red-fg,.ansi-bright-red-fg)]:text-destructive",
  "[&_:is(.ansi-green-fg,.ansi-bright-green-fg)]:text-success",
  "[&_:is(.ansi-yellow-fg,.ansi-bright-yellow-fg)]:text-warning",
  "[&_:is(.ansi-blue-fg,.ansi-bright-blue-fg,.ansi-cyan-fg,.ansi-bright-cyan-fg)]:text-link",
  "[&_:is(.ansi-magenta-fg,.ansi-bright-magenta-fg)]:text-ansi-magenta",
  "[&_:is(.ansi-black-fg,.ansi-bright-black-fg)]:text-muted-foreground",
  "[&_:is(.ansi-white-fg,.ansi-bright-white-fg)]:text-foreground",
  "[&_:is(.ansi-red-bg,.ansi-bright-red-bg)]:bg-destructive-soft",
  "[&_:is(.ansi-green-bg,.ansi-bright-green-bg)]:bg-success-soft",
  "[&_:is(.ansi-yellow-bg,.ansi-bright-yellow-bg)]:bg-warning-soft",
  "[&_:is(.ansi-blue-bg,.ansi-bright-blue-bg,.ansi-cyan-bg,.ansi-bright-cyan-bg)]:bg-selection-soft",
  "[&_:is(.ansi-magenta-bg,.ansi-bright-magenta-bg)]:bg-ansi-magenta/15",
  "[&_:is(.ansi-black-bg,.ansi-bright-black-bg)]:bg-pressed",
  "[&_:is(.ansi-white-bg,.ansi-bright-white-bg)]:bg-foreground/15",
);

/** Removes ANSI escape sequences from a log line. */
function stripAnsi(line: string): string {
  return line.replace(ANSI_PATTERN, "");
}

/** Converts one log line to HTML with color classes; the converter escapes HTML in the text. */
function lineHtml(line: string): string {
  /** Converter for this line; a new one per line keeps colors from leaking into the next line. */
  const converter = new AnsiUp();
  converter.use_classes = true;
  return converter.ansi_to_html(line);
}

/** One log line split into its leading RFC 3339 time, if any, and the rest of the text. */
type SplitLine = {
  /** Leading time as printed, or undefined when the line has none. */
  time?: string;
  /** Text after the time. */
  text: string;
};

/** Splits a valid leading RFC 3339 time from a log line. */
function splitTime(line: string): SplitLine {
  /** Match of the leading time. */
  const match = LEADING_TIME.exec(line);
  if (!match?.[1] || Number.isNaN(Date.parse(match[1]))) {
    return { text: line };
  }
  return { time: match[1], text: line.slice(match[0].length) };
}

/** Message for a failed stream: a stopped server (409) or the API error text. */
function streamMessage(error: unknown): string {
  if (error instanceof ApiError && error.status === 409) {
    return "The server is not running.";
  }
  return errorMessage(error);
}

/** Props of `LogsTab`. */
type LogsTabProps = ServerTabProps & {
  /** Shorter viewer and toolbar for the Servers inspector. */
  compact?: boolean;
};

/** Logs tab: live container log with ANSI colors, level filter, search, follow, pause, and download. */
export function LogsTab({ server, compact = false }: LogsTabProps) {
  /** Router, for the redirect after the session ends. */
  const router = useRouter();
  /** Unique base of the element IDs, so the tab and the inspector can both render. */
  const baseId = useId();
  /** True for a remote server, which has no container. */
  const remote = server.spec.kind === "remote";
  /** Lines received so far. */
  const [lines, setLines] = useState<string[]>([]);
  /** Message that replaces the viewer while no stream runs. */
  const [message, setMessage] = useState<string>();
  /** Search text. */
  const [search, setSearch] = useState("");
  /** Lower-case search text that the view filters by; it lags behind typing while many lines filter. */
  const needle = useDeferredValue(search.trim().toLowerCase());
  /** Selected level filter. */
  const [level, setLevel] = useState<LevelFilter>("all");
  /** True while the view follows new lines. */
  const [follow, setFollow] = useState(true);
  /** Copy of the lines taken when the user paused, or undefined while the view is live. */
  const [frozen, setFrozen] = useState<string[]>();
  /** Scroll container of the virtual list. */
  const scroller = useRef<HTMLDivElement>(null);

  // Drops the paused copy and turns follow on again when the tab shows another server, because
  // the route keeps this component mounted across servers.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the server ID is the trigger of the reset
  useEffect(() => {
    setFrozen(undefined);
    setFollow(true);
  }, [server.id]);

  // Opens the stream, and reopens it after it ends or fails, or when the container or the state changes.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the container name and the state restart the stream
  useEffect(() => {
    if (remote) {
      return;
    }
    /** Controller that closes the stream when the effect ends. */
    const controller = new AbortController();
    /** Timer of the pending reconnect. */
    let retry: ReturnType<typeof setTimeout> | undefined;
    /** Reads one stream; the server replays the buffered tail first, so each run starts empty. */
    const run = () => {
      setLines([]);
      setMessage(undefined);
      streamSSE<LogEvents>(`/servers/${encodeURIComponent(server.id)}/logs`, {
        signal: controller.signal,
        onEvent: (event) =>
          setLines((current) => {
            /** Lines including the new one, cut to the limit. */
            const next = [...current, event.data.line];
            return next.length > MAX_LINES ? next.slice(next.length - MAX_LINES) : next;
          }),
      }).then(
        () => {
          if (!controller.signal.aborted) {
            retry = setTimeout(run, RECONNECT_MS);
          }
        },
        (error: unknown) => {
          if (controller.signal.aborted) {
            return;
          }
          if (error instanceof ApiError && error.status === 401) {
            redirectToLogin(router);
            return;
          }
          setMessage(streamMessage(error));
          // A stopped server (409) waits for the state change; other errors retry.
          if (!(error instanceof ApiError && error.status === 409)) {
            retry = setTimeout(run, RECONNECT_MS);
          }
        },
      );
    };
    run();
    return () => {
      controller.abort();
      clearTimeout(retry);
    };
  }, [server.id, remote, server.status.containerName, server.status.state, router]);

  /** Lines that the view shows: the frozen copy while paused, filtered by level and search text. */
  const visible = useMemo(() => {
    /** Lines before the filters. */
    const base = frozen ?? lines;
    /** Pattern of the selected level, or undefined for every line. */
    const pattern = level === "all" ? undefined : LEVEL_PATTERNS[level];
    if (needle === "" && !pattern) {
      return base;
    }
    return base.filter((line) => {
      /** Line without color codes. */
      const plain = stripAnsi(line);
      if (pattern && !pattern.test(plain)) {
        return false;
      }
      if (needle === "") {
        return true;
      }
      /** Leading time of the line; the search also matches the local time that the view shows. */
      const time = splitTime(plain).time;
      /** Text that the search matches: the raw line plus the shown local time. */
      const haystack = time ? `${plain} ${formatClock(time, true)}` : plain;
      return haystack.toLowerCase().includes(needle);
    });
  }, [lines, frozen, needle, level]);

  /** Virtual list over the visible lines. */
  const virtualizer = useVirtualizer({
    count: visible.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 20,
  });

  // Marks the search text in the rendered rows with the `log-match` highlight after each render.
  useEffect(() => {
    if (!needle || !scroller.current) {
      return;
    }
    /** Ranges of the matches in the text of the rendered rows. */
    const ranges: Range[] = [];
    /** Walker over the text nodes of the rows. */
    const walker = document.createTreeWalker(scroller.current, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      /** Lower-case text of the node. */
      const text = node.textContent?.toLowerCase() ?? "";
      for (let at = text.indexOf(needle); at >= 0; at = text.indexOf(needle, at + needle.length)) {
        /** Range of one match. */
        const range = new Range();
        range.setStart(node, at);
        range.setEnd(node, at + needle.length);
        ranges.push(range);
      }
    }
    CSS.highlights.set("log-match", new Highlight(...ranges));
    return () => void CSS.highlights.delete("log-match");
  });

  // Keeps the newest line in view while follow is on.
  useEffect(() => {
    if (follow && frozen === undefined && visible.length > 0) {
      virtualizer.scrollToIndex(visible.length - 1, { align: "end" });
    }
  }, [follow, frozen, visible.length, virtualizer]);

  /** ID of the visually hidden section heading. */
  const headingId = `${baseId}-heading`;
  /** ID of the follow switch. */
  const followId = `${baseId}-follow`;
  /** Lines before the filters, the live ones or the paused copy. */
  const total = (frozen ?? lines).length;
  /** Resets the search and the level filter; undefined while neither is set. */
  const clearFilters =
    search !== "" || level !== "all"
      ? () => {
          setSearch("");
          setLevel("all");
        }
      : undefined;
  /** Text of the pause button: it freezes the view, or returns it to the live lines. */
  const pauseLabel = frozen === undefined ? "Pause" : "Resume";
  /** Freezes the view on a copy of the lines, or returns it to the live lines. */
  const togglePause = () =>
    setFrozen((current) => (current === undefined ? [...lines] : undefined));
  /** Saves the received lines as a plain-text file. */
  const download = () => {
    /** Plain-text file of the received lines. */
    const blob = new Blob([`${lines.map(stripAnsi).join("\n")}\n`], { type: "text/plain" });
    /** Temporary link that starts the download. */
    const link = document.createElement("a");
    link.href = URL.createObjectURL(blob);
    link.download = `${server.slug}.log`;
    link.click();
    URL.revokeObjectURL(link.href);
  };

  if (remote) {
    return (
      <section aria-labelledby={headingId} className="grid gap-3">
        <h2 id={headingId} className="sr-only">
          Logs
        </h2>
        <p className="text-muted-foreground">Remote servers have no container logs.</p>
      </section>
    );
  }
  return (
    <section aria-labelledby={headingId} className="grid gap-3">
      <h2 id={headingId} className="sr-only">
        Logs
      </h2>
      <div className="flex flex-wrap items-center gap-2">
        <SearchField
          label="Search logs"
          value={search}
          onChange={setSearch}
          className={cn("*:min-h-7.5 *:py-1 *:text-xs", compact ? "w-full" : "w-56")}
        />
        <SegmentedControl
          size="sm"
          aria-label="Log level"
          options={LEVEL_OPTIONS}
          value={level}
          onValueChange={setLevel}
        />
        <span className="text-xs text-muted-foreground tabular-nums">
          {clearFilters ? `${visible.length.toLocaleString()} of ` : ""}
          {total.toLocaleString()} {total === 1 ? "line" : "lines"}
        </span>
        {clearFilters ? <ClearFilters onClick={clearFilters} /> : null}
        <div className="flex min-h-7.5 items-center gap-2 px-1">
          <Switch id={followId} size="sm" checked={follow} onCheckedChange={setFollow} />
          <Label htmlFor={followId} className="text-xs">
            Follow
          </Label>
        </div>
        {compact ? (
          // The inspector pane is narrow, so its tool buttons show only their icons.
          <div className="ml-auto flex items-center gap-1">
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="outline"
                    size="icon-sm"
                    aria-label={`${pauseLabel} logs`}
                    onClick={togglePause}
                  />
                }
              >
                {frozen === undefined ? <Pause /> : <Play />}
              </TooltipTrigger>
              <TooltipContent>{pauseLabel}</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="outline"
                    size="icon-sm"
                    aria-label="Download logs"
                    disabled={lines.length === 0}
                    onClick={download}
                  />
                }
              >
                <Download />
              </TooltipTrigger>
              <TooltipContent>Download</TooltipContent>
            </Tooltip>
          </div>
        ) : (
          <div className="ml-auto flex items-center gap-2">
            <Button variant="outline" size="sm" onClick={togglePause}>
              {frozen === undefined ? <Pause /> : <Play />}
              {pauseLabel}
            </Button>
            <Button variant="outline" size="sm" disabled={lines.length === 0} onClick={download}>
              <Download />
              Download
            </Button>
          </div>
        )}
      </div>
      {message ? (
        <p className="text-muted-foreground">{message}</p>
      ) : (
        <section
          ref={scroller}
          aria-label="Server log"
          // The viewer scrolls, so it takes the keyboard focus for scrolling.
          // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
          tabIndex={0}
          className={cn(
            "sb-scroll overflow-auto rounded-sm border bg-muted py-1.5 font-mono text-xs text-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring",
            compact ? "h-80" : "h-[28rem]",
            ANSI_COLORS,
          )}
          onScroll={(event) => {
            /** Scroll container of the event. */
            const element = event.currentTarget;
            if (element.scrollHeight - element.scrollTop - element.clientHeight > ROW_HEIGHT * 2) {
              setFollow(false);
            }
          }}
        >
          {visible.length === 0 ? (
            <p className="px-3 py-1 font-sans text-muted-foreground">
              {emptyText(
                total > 0 ? clearFilters : undefined,
                "No log lines match the filters.",
                "No log lines yet.",
              )}
            </p>
          ) : null}
          <div className="relative w-max min-w-full" style={{ height: virtualizer.getTotalSize() }}>
            {virtualizer.getVirtualItems().map((item) => {
              /** Line split into its leading time and its text. */
              const { time, text } = splitTime(visible[item.index] ?? "");
              return (
                <div
                  key={item.key}
                  className="absolute left-0 w-full px-3 whitespace-pre"
                  style={{ top: item.start, height: ROW_HEIGHT, lineHeight: `${ROW_HEIGHT}px` }}
                >
                  {time ? (
                    <time dateTime={time} title={time} className="mr-2 text-muted-foreground">
                      {formatClock(time, true)}
                    </time>
                  ) : null}
                  <span
                    // The converter escapes HTML in the text, so only its color spans reach the DOM.
                    // biome-ignore lint/security/noDangerouslySetInnerHtml: escaped ANSI conversion output
                    dangerouslySetInnerHTML={{ __html: lineHtml(text) }}
                  />
                </div>
              );
            })}
          </div>
        </section>
      )}
    </section>
  );
}
