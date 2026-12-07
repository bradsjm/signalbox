import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { CheckCircle2, Container, Copy, LogOut, User, XCircle } from "lucide-react";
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
import { copyText } from "@/lib/clipboard";
import { formatUptime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { reconnectLive } from "@/live/live-provider";
import { type LiveStatus, useLiveStatus } from "@/live/live-store";
import { ThemeMenu } from "./theme-menu";

/** Protocol label of the gateway. */
export const MCP_LABEL = "MCP 2026-07-28 + legacy";

/** Shows the MCP endpoint URL with a button that copies it. */
function EndpointCopy() {
  /** Settings that hold the public URL. */
  const settings = useGetSettings();
  if (!settings.data) {
    return null;
  }
  /** Full MCP endpoint URL of the gateway. */
  const endpoint = `${settings.data.publicURL.replace(/\/+$/, "")}/mcp`;
  return (
    <div className="flex min-w-0 items-center gap-1">
      <code className="truncate rounded-md bg-muted px-2 py-1 font-mono text-xs">{endpoint}</code>
      <Button
        variant="ghost"
        size="icon"
        aria-label="Copy MCP endpoint URL"
        onClick={() => {
          copyText(endpoint).then(
            () => toast.success("Endpoint URL copied."),
            () => toast.error("Copy failed. Select the URL and copy it by hand."),
          );
        }}
      >
        <Copy />
      </Button>
    </div>
  );
}

/** Chip with the Docker mode and engine version; red with an icon when Docker is not connected. */
function DockerChip() {
  /** Container runtime status. */
  const docker = useGetDockerStatus();
  if (!docker.data) {
    return null;
  }
  /** True when Docker access is configured. */
  const enabled = docker.data.mode !== "none";
  /** True when Docker is configured but the daemon does not answer. */
  const failed = enabled && !docker.data.connected;
  /** Status icon: a check for connected, a cross for failed, the Docker mark when disabled. */
  const Icon = failed ? XCircle : enabled ? CheckCircle2 : Container;
  return (
    <span
      className={
        failed
          ? "inline-flex items-center gap-1 rounded-md bg-destructive/10 px-2 py-1 text-xs text-destructive"
          : "inline-flex items-center gap-1 rounded-md bg-muted px-2 py-1 text-xs"
      }
    >
      <Icon className="size-3.5" aria-hidden="true" />
      {failed
        ? `Docker ${docker.data.mode}: not connected`
        : enabled
          ? `Docker ${docker.data.mode} ${docker.data.engineVersion}`
          : "Docker: none"}
    </span>
  );
}

/** Shows the time since the gateway started and refreshes it every 30 seconds. */
function Uptime() {
  /** System information that holds the start time. */
  const system = useGetSystem();
  /** Current time in milliseconds, refreshed by the interval. */
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    /** Interval that refreshes the displayed time. */
    const id = setInterval(() => setNow(Date.now()), 30_000);
    return () => clearInterval(id);
  }, []);
  if (!system.data) {
    return null;
  }
  return (
    <span className="text-xs text-muted-foreground">
      Up {formatUptime(now - new Date(system.data.startedAt).getTime())}
    </span>
  );
}

/** Dot color and label of each stream status. */
const LIVE_DISPLAY: Record<LiveStatus, { label: string; dot: string }> = {
  live: { label: "Live", dot: "bg-success" },
  connecting: { label: "Connecting", dot: "bg-warning" },
  reconnecting: { label: "Reconnecting", dot: "bg-warning" },
  offline: { label: "Offline", dot: "bg-destructive" },
};

/** Text that the screen reader region announces for each status after the first connect. */
const LIVE_ANNOUNCEMENT: Record<LiveStatus, string> = {
  live: "Live data connected",
  connecting: "Live data reconnecting",
  reconnecting: "Live data reconnecting",
  offline: "Live data stopped",
};

/**
 * Chip with the status of the live stream. It is always the same button element, so keyboard focus
 * stays on it when a click changes the status; it acts only while offline, where it retries now. A
 * hidden polite region announces later status changes, but not the first connect.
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
          "inline-flex items-center gap-1.5 rounded-md bg-muted px-2 py-1 text-xs",
          offline ? "hover:bg-accent" : "cursor-default",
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
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label="User menu">
          <User />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem
          onSelect={async () => {
            // A failed logout request still clears the local state and opens the login page.
            try {
              await logout.mutateAsync();
            } catch {
              // The session is unusable either way, so the error needs no report.
            }
            queryClient.clear();
            await navigate({ to: "/login", search: {} });
          }}
        >
          <LogOut />
          Log out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Top bar: MCP endpoint, protocol label, Docker chip, uptime, live chip, theme menu, and user menu. */
export function TopBar() {
  return (
    <header className="flex h-12 shrink-0 items-center gap-3 border-b border-border bg-card px-4">
      <EndpointCopy />
      <span className="hidden text-xs text-muted-foreground md:inline">{MCP_LABEL}</span>
      <div className="ml-auto flex items-center gap-3">
        <DockerChip />
        <Uptime />
        <LiveChip />
        <ThemeMenu />
        <UserMenu />
      </div>
    </header>
  );
}
