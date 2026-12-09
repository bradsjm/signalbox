import { Link } from "@tanstack/react-router";
import {
  Activity,
  Boxes,
  LayoutDashboard,
  type LucideIcon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
  Users,
  Waypoints,
} from "lucide-react";
import { useState } from "react";
import { useGetSystem, useListServers } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

/** Local storage key of the sidebar collapse state. */
const SIDEBAR_KEY = "sb-sidebar";

/** One sidebar entry. */
type NavItem = {
  /** Visible label and accessible name. */
  label: string;
  /** Route path of the entry. */
  to: "/" | "/topology" | "/servers" | "/clients" | "/profiles" | "/activity" | "/settings";
  /** Lucide icon of the entry. */
  icon: LucideIcon;
};

/** Sidebar entries in display order. */
const ITEMS: NavItem[] = [
  { label: "Dashboard", to: "/", icon: LayoutDashboard },
  { label: "Topology", to: "/topology", icon: Network },
  { label: "Servers", to: "/servers", icon: Boxes },
  { label: "Clients", to: "/clients", icon: Users },
  { label: "Profiles", to: "/profiles", icon: Waypoints },
  { label: "Activity", to: "/activity", icon: Activity },
  { label: "Settings", to: "/settings", icon: Settings },
];

/** Reads the stored collapse state; a blocked storage counts as expanded. */
function readCollapsed(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_KEY) === "collapsed";
  } catch {
    return false;
  }
}

/** Recessed macOS-style navigation sidebar with live server attention count and collapse control. */
export function Sidebar() {
  /** True while the sidebar shows icons only. */
  const [collapsed, setCollapsed] = useState(readCollapsed);
  /** System information that holds the version. */
  const system = useGetSystem();
  /** Servers list used to surface an attention count badge in the navigation rail. */
  const servers = useListServers();

  /** Count of enabled servers currently in a degraded, failed, or auth/config-needed state. */
  const attentionCount = (servers.data ?? []).filter(
    (server) =>
      server.enabled &&
      (server.status.state === "Failed" ||
        server.status.state === "NeedsAuth" ||
        server.status.state === "NeedsConfig" ||
        (server.status.state === "Ready" && !server.status.healthy)),
  ).length;

  /** Flips the collapse state and stores it. */
  function toggle() {
    /** The state after the flip. */
    const next = !collapsed;
    setCollapsed(next);
    try {
      localStorage.setItem(SIDEBAR_KEY, next ? "collapsed" : "expanded");
    } catch {
      // A blocked storage cannot keep the state; the sidebar still changes for this visit.
    }
  }

  return (
    <aside
      className={cn(
        "flex shrink-0 flex-col border-r border-border bg-chrome transition-[width] duration-150",
        collapsed ? "w-14" : "w-56",
      )}
    >
      <div className="flex min-h-12 items-center gap-2.5 border-b border-border px-3.5">
        <span
          aria-hidden="true"
          className="inline-flex size-6 shrink-0 items-center justify-center rounded-xs border border-[color-mix(in_oklab,var(--gateway)_32%,transparent)] bg-[color-mix(in_oklab,var(--gateway)_16%,var(--card))] text-gateway"
        >
          <span className="size-2.5 rotate-45 rounded-[2px] bg-current" />
        </span>
        <span
          className={cn(
            "truncate text-sm font-semibold tracking-[-0.015em] text-foreground",
            collapsed && "sr-only",
          )}
        >
          Signalbox
        </span>
      </div>
      <nav aria-label="Main" className="sb-scroll flex-1 overflow-y-auto p-2">
        <ul className="grid gap-0.5">
          {ITEMS.map((item) => {
            /** Badge count shown beside Servers when any upstream needs attention. */
            const badge = item.to === "/servers" && attentionCount > 0 ? attentionCount : undefined;
            /** Navigation link element. */
            const link = (
              <Link
                to={item.to}
                activeOptions={{ exact: item.to === "/" }}
                activeProps={{
                  "aria-current": "page",
                  className:
                    "border-border bg-card text-foreground shadow-[inset_0_1px_0_var(--specular),0_1px_2px_rgb(0_0_0/0.06)]",
                }}
                className={cn(
                  "flex min-h-9 items-center gap-2.5 rounded-sm border border-transparent px-2.5 py-1.5 text-sm font-medium text-muted-foreground transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_5%,transparent)] hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/45 outline-none",
                  collapsed && "justify-center px-0",
                )}
              >
                <item.icon className="size-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                <span className={cn("truncate", collapsed && "sr-only")}>{item.label}</span>
                {badge !== undefined && !collapsed ? (
                  <span className="ml-auto inline-flex min-h-5 min-w-5 items-center justify-center rounded-full border border-[color-mix(in_oklab,var(--warning)_28%,transparent)] bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] px-1.5 font-mono text-[0.6875rem] font-semibold text-warning tabular-nums">
                    {badge}
                    <span className="sr-only"> need attention</span>
                  </span>
                ) : null}
              </Link>
            );
            return (
              <li key={item.to}>
                {collapsed ? (
                  <Tooltip>
                    <TooltipTrigger render={link} />
                    <TooltipContent side="right">
                      {badge !== undefined ? `${item.label} (${badge} need attention)` : item.label}
                    </TooltipContent>
                  </Tooltip>
                ) : (
                  link
                )}
              </li>
            );
          })}
        </ul>
      </nav>
      <div className="flex items-center justify-between gap-2 border-t border-border p-2">
        <span
          className={cn(
            "px-2 font-mono text-[0.6875rem] text-muted-foreground tabular-nums",
            collapsed && "sr-only",
          )}
        >
          {system.data ? `v${system.data.version}` : ""}
        </span>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          aria-expanded={!collapsed}
          onClick={toggle}
        >
          {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
        </Button>
      </div>
    </aside>
  );
}
