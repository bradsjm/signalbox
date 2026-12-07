import { useRouter } from "@tanstack/react-router";
import { useVirtualizer } from "@tanstack/react-virtual";
import { AnsiUp } from "ansi_up";
import { Download, Pause, Play } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { ApiError } from "@/api/errors";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { redirectToLogin } from "@/lib/session-redirect";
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

/** Removes ANSI escape sequences from a log line. */
function stripAnsi(line: string): string {
  return line.replace(ANSI_PATTERN, "");
}

/** Converts one log line to HTML with inline colors; the converter escapes HTML in the text. */
function lineHtml(line: string): string {
  return new AnsiUp().ansi_to_html(line);
}

/** Message for a failed stream: a stopped server (409) or the API error text. */
function streamMessage(error: unknown): string {
  if (error instanceof ApiError && error.status === 409) {
    return "The server is not running.";
  }
  return error instanceof Error ? error.message : String(error);
}

/** Logs tab: live container log with ANSI colors, search, follow, pause, and download. */
export function LogsTab({ server }: ServerTabProps) {
  /** Router, for the redirect after the session ends. */
  const router = useRouter();
  /** True for a remote server, which has no container. */
  const remote = server.spec.kind === "remote";
  /** Lines received so far. */
  const [lines, setLines] = useState<string[]>([]);
  /** Message that replaces the viewer while no stream runs. */
  const [message, setMessage] = useState<string>();
  /** Search text. */
  const [search, setSearch] = useState("");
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

  /** Lines that the view shows: the frozen copy while paused, filtered by the search text. */
  const visible = useMemo(() => {
    /** Lines before the filter. */
    const base = frozen ?? lines;
    /** Lower-case search text. */
    const needle = search.trim().toLowerCase();
    return needle === ""
      ? base
      : base.filter((line) => stripAnsi(line).toLowerCase().includes(needle));
  }, [lines, frozen, search]);

  /** Virtual list over the visible lines. */
  const virtualizer = useVirtualizer({
    count: visible.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 20,
  });

  // Keeps the newest line in view while follow is on.
  useEffect(() => {
    if (follow && frozen === undefined && visible.length > 0) {
      virtualizer.scrollToIndex(visible.length - 1, { align: "end" });
    }
  }, [follow, frozen, visible.length, virtualizer]);

  if (remote) {
    return (
      <section aria-labelledby="logs-heading" className="grid gap-3">
        <h2 id="logs-heading" className="text-lg font-medium">
          Logs
        </h2>
        <p>Remote servers have no container logs.</p>
      </section>
    );
  }
  return (
    <section aria-labelledby="logs-heading" className="grid gap-3">
      <h2 id="logs-heading" className="text-lg font-medium">
        Logs
      </h2>
      <div className="flex flex-wrap items-center gap-3">
        <Input
          type="search"
          aria-label="Search logs"
          placeholder="Search logs"
          className="w-64"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
        <div className="flex items-center gap-2">
          <Switch id="logs-follow" checked={follow} onCheckedChange={setFollow} />
          <Label htmlFor="logs-follow">Follow</Label>
        </div>
        <Button
          variant="outline"
          aria-pressed={frozen !== undefined}
          onClick={() => setFrozen((current) => (current === undefined ? [...lines] : undefined))}
        >
          {frozen === undefined ? <Pause /> : <Play />}
          {frozen === undefined ? "Pause" : "Resume"}
        </Button>
        <Button
          variant="outline"
          disabled={lines.length === 0}
          onClick={() => {
            /** Plain-text file of the received lines. */
            const blob = new Blob([`${lines.map(stripAnsi).join("\n")}\n`], { type: "text/plain" });
            /** Temporary link that starts the download. */
            const link = document.createElement("a");
            link.href = URL.createObjectURL(blob);
            link.download = `${server.slug}.log`;
            link.click();
            URL.revokeObjectURL(link.href);
          }}
        >
          <Download />
          Download
        </Button>
      </div>
      {message ? (
        <p>{message}</p>
      ) : (
        <section
          ref={scroller}
          aria-label="Server log"
          // The viewer scrolls, so it takes the keyboard focus for scrolling.
          // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
          tabIndex={0}
          className="h-[28rem] overflow-auto rounded-lg border bg-zinc-950 font-mono text-xs text-zinc-100"
          onScroll={(event) => {
            /** Scroll container of the event. */
            const element = event.currentTarget;
            if (element.scrollHeight - element.scrollTop - element.clientHeight > ROW_HEIGHT * 2) {
              setFollow(false);
            }
          }}
        >
          <div className="relative w-max min-w-full" style={{ height: virtualizer.getTotalSize() }}>
            {virtualizer.getVirtualItems().map((item) => (
              <div
                key={item.key}
                className="absolute left-0 w-full px-3 whitespace-pre"
                style={{ top: item.start, height: ROW_HEIGHT, lineHeight: `${ROW_HEIGHT}px` }}
                // The converter escapes HTML in the text, so only its color spans reach the DOM.
                // biome-ignore lint/security/noDangerouslySetInnerHtml: escaped ANSI conversion output
                dangerouslySetInnerHTML={{ __html: lineHtml(visible[item.index] ?? "") }}
              />
            ))}
          </div>
        </section>
      )}
      {!message && lines.length === 0 ? (
        <p className="text-muted-foreground">No log lines yet.</p>
      ) : null}
    </section>
  );
}
