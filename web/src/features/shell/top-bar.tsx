import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Check, CheckCircle2, Container, Copy, LogOut, Search, User, XCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { useGetDockerStatus, useGetSettings, useGetSystem, useLogout } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover";
import { copyText } from "@/lib/clipboard";
import { formatUptime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { reconnectLive } from "@/live/live-provider";
import { type LiveStatus, useLiveStatus } from "@/live/live-store";
import { PALETTE_KEYS, PALETTE_PLACEHOLDER, PALETTE_SHORTCUT } from "./shortcut";
import { MobileNav } from "./sidebar";
import { ThemeMenu } from "./theme-menu";

/** Protocol label of the gateway. */
export const MCP_LABEL = "MCP 2026-07-28 + legacy";

/** Endpoint chip: the MCP endpoint URL in Mono on Inset Fill, with a ghost copy button. */
function EndpointCopy() {
  /** Settings that hold the public URL. */
  const settings = useGetSettings();
  /** Briefly true right after copying. */
  const [copied, setCopied] = useState(false);
  if (!settings.data) {
    return null;
  }
  /** Full MCP endpoint URL of the gateway. */
  const endpoint = `${settings.data.publicURL.replace(/\/+$/, "")}/mcp`;
  /** Shortened display URL without the protocol scheme. */
  const display = endpoint.replace(/^https?:\/\//, "");
  return (
    <div className="hidden min-h-7 max-w-64 items-center gap-1 rounded-sm bg-muted py-0.5 pr-0.5 pl-2.5 lg:inline-flex">
      <code title={endpoint} className="truncate font-mono text-xs text-ink-2">
        {display}
      </code>
      <Button
        variant="ghost"
        size="icon-xs"
        aria-label="Copy MCP endpoint URL"
        onClick={() => {
          copyText(endpoint).then(
            () => {
              setCopied(true);
              toast.success("Endpoint URL copied.");
              setTimeout(() => setCopied(false), 1600);
            },
            () => toast.error("Copy failed. Select the URL and copy it by hand."),
          );
        }}
      >
        {copied ? (
          <Check className="size-3.5 text-success" aria-hidden="true" />
        ) : (
          <Copy className="size-3.5" aria-hidden="true" />
        )}
      </Button>
    </div>
  );
}

/**
 * Gateway runtime chip and popover: Docker state on the chip (engine version from `xl`), and
 * version, protocol, uptime, and Docker details in the popover.
 */
function RuntimeStatusPopover() {
  /** Container runtime status. */
  const docker = useGetDockerStatus();
  /** System information that holds version and start time. */
  const system = useGetSystem();
  /** Current time in milliseconds, refreshed every 30 seconds. */
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    /** Interval that refreshes displayed uptime. */
    const id = setInterval(() => setNow(Date.now()), 30_000);
    return () => clearInterval(id);
  }, []);

  if (!docker.data && !system.data) {
    return null;
  }
  /** True when Docker access is configured. */
  const enabled = docker.data ? docker.data.mode !== "none" : false;
  /** True when Docker is configured but unreachable. */
  const failed = Boolean(docker.data && enabled && !docker.data.connected);
  /** Status icon matching the Docker connection state. */
  const Icon = failed ? XCircle : enabled ? CheckCircle2 : Container;
  /** Formatted uptime string once system metadata loads. */
  const uptime = system.data ? formatUptime(now - new Date(system.data.startedAt).getTime()) : "-";

  return (
    <Popover>
      <PopoverTrigger
        render={
          <button
            type="button"
            className={cn(
              "inline-flex min-h-7 shrink-0 items-center gap-1.5 rounded-sm px-2.5 text-xs font-medium whitespace-nowrap transition-colors duration-150 focus-visible:ring-3 focus-visible:ring-ring outline-none cursor-pointer hover:bg-muted aria-expanded:bg-muted",
              failed ? "text-destructive" : "text-ink-2 hover:text-foreground",
            )}
          />
        }
      >
        <Icon
          className={cn("size-4 shrink-0", !failed && enabled && "text-success")}
          aria-hidden="true"
        />
        <span className="sr-only">Gateway runtime: </span>
        <span className="max-sm:sr-only">
          {failed ? "Docker offline" : enabled ? "Docker" : "Remote only"}
          {!failed && enabled && docker.data?.engineVersion ? (
            <span className="hidden xl:inline"> {docker.data.engineVersion}</span>
          ) : null}
        </span>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 gap-3 p-3.5">
        <PopoverHeader>
          <PopoverTitle>Gateway runtime</PopoverTitle>
        </PopoverHeader>
        <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 text-xs">
          {system.data ? (
            <>
              <dt className="text-muted-foreground">Version</dt>
              <dd className="text-right font-mono tabular-nums">{system.data.version}</dd>
            </>
          ) : null}
          <dt className="text-muted-foreground">Protocol</dt>
          <dd className="text-right font-medium">{MCP_LABEL}</dd>
          <dt className="text-muted-foreground">Uptime</dt>
          <dd className="text-right tabular-nums">{uptime}</dd>
          {docker.data ? (
            <>
              <dt className="text-muted-foreground">Docker mode</dt>
              <dd className="text-right font-mono">{docker.data.mode}</dd>
              {enabled ? (
                <>
                  <dt className="text-muted-foreground">Engine</dt>
                  <dd
                    className={
                      docker.data.connected && docker.data.engineVersion
                        ? "text-right font-mono"
                        : "text-right"
                    }
                  >
                    {docker.data.connected
                      ? docker.data.engineVersion || "Connected"
                      : "Not connected"}
                  </dd>
                </>
              ) : null}
            </>
          ) : null}
        </dl>
      </PopoverContent>
    </Popover>
  );
}

/** Dot color and label of each stream status. */
const LIVE_DISPLAY: Record<LiveStatus, { label: string; dot: string }> = {
  live: { label: "Live", dot: "bg-signal-green" },
  connecting: { label: "Connecting", dot: "bg-signal-amber" },
  reconnecting: { label: "Reconnecting", dot: "bg-signal-amber" },
  offline: { label: "Offline", dot: "bg-signal-red" },
};

/** Text that the screen reader region announces for each status after the first connect. */
const LIVE_ANNOUNCEMENT: Record<LiveStatus, string> = {
  live: "Live data connected",
  connecting: "Live data reconnecting",
  reconnecting: "Live data reconnecting",
  offline: "Live data stopped",
};

/**
 * Chip with the status of the live stream. Keeps a single button element so keyboard focus stays
 * intact across transitions; acts when offline to reconnect immediately.
 */
function LiveChip() {
  /** Status of the live stream. */
  const status = useLiveStatus();
  /** True once the stream has been live; announcements start after the first connect. */
  const connectedOnce = useRef(false);
  /** Text of the screen reader region. */
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => {
    if (connectedOnce.current) {
      setAnnouncement(LIVE_ANNOUNCEMENT[status]);
    } else if (status === "live") {
      connectedOnce.current = true;
    }
  }, [status]);
  /** Dot color and label of the status. */
  const display = LIVE_DISPLAY[status];
  /** True while the chip can retry the stream. */
  const offline = status === "offline";
  return (
    <>
      <button
        type="button"
        aria-label={offline ? "Offline, reconnect live data" : undefined}
        aria-disabled={offline ? undefined : true}
        title={offline ? "Reconnect live data" : undefined}
        data-testid="live-chip"
        data-status={status}
        onClick={offline ? reconnectLive : undefined}
        className={cn(
          "inline-flex min-h-7 shrink-0 items-center gap-1.5 rounded-sm px-2.5 text-xs font-medium whitespace-nowrap transition-colors duration-150 focus-visible:ring-3 focus-visible:ring-ring outline-none",
          // Only the Offline chip has a fill: it is the reconnect button and needs the admin.
          offline
            ? "cursor-pointer rounded-full bg-destructive-soft ps-2 pe-2.5 text-destructive"
            : "cursor-default text-ink-2",
        )}
      >
        <span aria-hidden="true" className={cn("size-2 rounded-full", display.dot)} />
        {display.label}
      </button>
      <span aria-live="polite" className="sr-only">
        {announcement}
      </span>
    </>
  );
}

/** Menu of the signed-in admin with the log out action. */
function UserMenu() {
  /** Navigation function of the router. */
  const navigate = useNavigate();
  /** Query client whose cache the logout clears. */
  const queryClient = useQueryClient();
  /** Mutation that ends the session. */
  const logout = useLogout();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={<Button variant="ghost" size="icon-sm" aria-label="User menu" />}
      >
        <User />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem
          onSelect={async () => {
            // A failed logout request still clears local state and opens the login page.
            try {
              await logout.mutateAsync();
            } catch {
              // Session is unusable either way, so no extra toast is needed.
            }
            queryClient.clear();
            // The session is gone, so no form can save; the leave dialog must not ask.
            await navigate({ to: "/login", search: {}, ignoreBlocker: true });
          }}
        >
          <LogOut />
          Log out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Props of `TopBar`. */
type TopBarProps = {
  /** Opens the global command palette. */
  onOpenCommand: () => void;
};

/**
 * Top utility bar on opaque Panel, 52 px high like the sidebar brand row: navigation menu below `md`, palette
 * search, endpoint copy, runtime popover, live chip, theme, and user menu.
 */
export function TopBar({ onOpenCommand }: TopBarProps) {
  return (
    <header className="sticky top-0 z-20 flex h-13 shrink-0 items-center gap-2 border-b border-border bg-card px-3 sm:gap-2.5 sm:px-4">
      <MobileNav />
      <button
        type="button"
        onClick={onOpenCommand}
        aria-keyshortcuts={PALETTE_KEYS}
        className="flex min-h-8 w-full max-w-xs min-w-0 cursor-pointer items-center gap-2 rounded-sm bg-muted ps-2.5 pe-1.5 text-left text-sm text-muted-foreground transition-colors duration-150 hover:bg-pressed focus-visible:ring-3 focus-visible:ring-ring outline-none"
      >
        <Search className="size-4 shrink-0" aria-hidden="true" />
        <span className="truncate">{PALETTE_PLACEHOLDER}</span>
        <span
          aria-hidden="true"
          className="sb-kbd ml-auto hidden sm:inline-flex pointer-coarse:hidden"
        >
          {PALETTE_SHORTCUT}
        </span>
      </button>
      <div className="ml-auto flex shrink-0 items-center gap-1.5 sm:gap-2">
        <EndpointCopy />
        <RuntimeStatusPopover />
        <LiveChip />
        <ThemeMenu />
        <UserMenu />
      </div>
    </header>
  );
}
