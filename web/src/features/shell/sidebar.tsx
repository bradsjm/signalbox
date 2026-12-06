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
import { useGetSystem } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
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

/** Collapsible navigation sidebar with the version and the collapse button in its footer. */
export function Sidebar() {
  /** True while the sidebar shows icons only. */
  const [collapsed, setCollapsed] = useState(readCollapsed);
  /** System information that holds the version. */
  const system = useGetSystem();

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
        "flex shrink-0 flex-col border-r border-border bg-card",
        collapsed ? "w-14" : "w-56",
      )}
    >
      <div className="flex h-12 items-center gap-2 px-4 font-semibold">
        <span aria-hidden="true" className="size-3 rotate-45 bg-gateway" />
        <span className={cn(collapsed && "sr-only")}>Signalbox</span>
      </div>
      <nav aria-label="Main" className="flex-1 p-2">
        <ul className="grid gap-1">
          {ITEMS.map((item) => (
            <li key={item.to}>
              <Link
                to={item.to}
                activeOptions={{ exact: item.to === "/" }}
                activeProps={{
                  "aria-current": "page",
                  className: "bg-accent text-accent-foreground",
                }}
                className="flex h-9 items-center gap-2 rounded-md px-2.5 hover:bg-accent"
              >
                <item.icon className="size-4 shrink-0" aria-hidden="true" />
                <span className={cn(collapsed && "sr-only")}>{item.label}</span>
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <div className="flex items-center justify-between gap-2 border-t border-border p-2">
        <span className={cn("px-1 text-xs text-muted-foreground", collapsed && "sr-only")}>
          {system.data ? `v${system.data.version}` : ""}
        </span>
        <Button
          variant="ghost"
          size="icon"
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
