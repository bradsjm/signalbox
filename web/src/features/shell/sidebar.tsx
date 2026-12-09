import { Link, useRouterState } from "@tanstack/react-router";
import {
  Activity,
  Boxes,
  LayoutDashboard,
  type LucideIcon,
  Menu,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
  Users,
  Waypoints,
  XIcon,
} from "lucide-react";
import { useState, useSyncExternalStore } from "react";
import { useGetSystem, useListServers } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
import { Sheet, SheetClose, SheetContent, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { needsAttention } from "@/lib/state-display";
import { cn } from "@/lib/utils";
import { BrandMark } from "./brand-mark";

/** Local storage key of the sidebar collapse state. */
const SIDEBAR_KEY = "sb-sidebar";

/** Media query of the Tailwind `xl` breakpoint, from which the full sidebar can show. */
const WIDE_QUERY = "(min-width: 80rem)";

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

/** Subscribes to changes of the `xl` media query; returns the unsubscribe function. */
function subscribeWide(onChange: () => void): () => void {
  /** Media query list of the `xl` breakpoint. */
  const query = window.matchMedia(WIDE_QUERY);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
}

/** Returns true while the viewport is at least as wide as the `xl` breakpoint. */
function readWide(): boolean {
  return window.matchMedia(WIDE_QUERY).matches;
}

/** Returns the text that names an attention count, for tooltips and screen readers. */
function attentionText(count: number): string {
  return `${count} ${count === 1 ? "server needs" : "servers need"} attention`;
}

/** Props of `SidebarNav`. */
type SidebarNavProps = {
  /** True when the navigation shows icons only, with tooltips. */
  rail: boolean;
  /** Called after the user follows a link, so the mobile sheet can close. */
  onNavigate?: () => void;
};

/**
 * Main navigation list with the attention count of the Servers entry. Expanded, the count is a
 * badge link to the Servers attention filter; on the icon rail it is a warning dot on the icon.
 */
function SidebarNav({ rail, onNavigate }: SidebarNavProps) {
  /** Servers list, for the attention count. */
  const servers = useListServers();
  /** Count of enabled servers that need the admin. */
  const attentionCount = (servers.data ?? []).filter(needsAttention).length;

  return (
    <nav aria-label="Main" className="sb-scroll min-h-0 flex-1 overflow-y-auto p-2">
      <ul className="grid gap-0.5">
        {ITEMS.map((item) => {
          /** Attention count shown on the Servers entry; undefined for other entries or zero. */
          const badge = item.to === "/servers" && attentionCount > 0 ? attentionCount : undefined;
          /** Navigation link element. */
          const link = (
            <Link
              to={item.to}
              onClick={onNavigate}
              activeOptions={{ exact: item.to === "/" }}
              activeProps={{
                "aria-current": "page",
                className:
                  "border-border bg-card text-foreground shadow-[inset_0_1px_0_var(--specular),0_1px_2px_rgb(0_0_0/0.06)]",
              }}
              className={cn(
                "flex min-h-9 items-center gap-2.5 rounded-sm border border-transparent px-2.5 py-1.5 text-sm font-medium text-muted-foreground outline-none transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_5%,transparent)] hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/45",
                rail && "justify-center px-0",
                !rail && badge !== undefined && "pr-11",
              )}
            >
              <span className="relative inline-flex">
                <item.icon className="size-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                {rail && badge !== undefined ? (
                  <span
                    aria-hidden="true"
                    className="absolute -top-1 -right-1 size-2 rounded-full bg-warning ring-2 ring-chrome"
                  />
                ) : null}
              </span>
              <span className={cn("truncate", rail && "sr-only")}>
                {item.label}
                {rail && badge !== undefined ? `, ${attentionText(badge)}` : null}
              </span>
            </Link>
          );
          return (
            <li key={item.to} className="relative">
              {rail ? (
                <Tooltip>
                  <TooltipTrigger render={link} />
                  <TooltipContent side="right">
                    {badge !== undefined ? `${item.label}: ${attentionText(badge)}` : item.label}
                  </TooltipContent>
                </Tooltip>
              ) : (
                link
              )}
              {!rail && badge !== undefined ? (
                <Link
                  to="/servers"
                  search={{ state: "attention" }}
                  onClick={onNavigate}
                  aria-label={attentionText(badge)}
                  className="absolute top-1/2 right-1.5 inline-flex min-h-6 min-w-6 -translate-y-1/2 items-center justify-center rounded-full border border-[color-mix(in_oklab,var(--warning)_28%,transparent)] bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] px-1.5 font-mono text-[0.6875rem] font-semibold text-warning tabular-nums outline-none transition-colors hover:bg-[color-mix(in_oklab,var(--warning)_24%,transparent)] focus-visible:ring-3 focus-visible:ring-ring/45"
                >
                  {badge}
                </Link>
              ) : null}
            </li>
          );
        })}
      </ul>
    </nav>
  );
}

/**
 * Recessed macOS-style sidebar from the `md` breakpoint. It stays in view on long pages. From `md`
 * to `xl` it is an icon rail; from `xl` it is the full sidebar with a stored collapse toggle.
 */
export function Sidebar() {
  /** True while the admin keeps the full sidebar collapsed to the rail. */
  const [collapsed, setCollapsed] = useState(readCollapsed);
  /** True while the viewport is wide enough for the full sidebar. */
  const wide = useSyncExternalStore(subscribeWide, readWide);
  /** System information that holds the version. */
  const system = useGetSystem();
  /** True when the sidebar shows icons only. */
  const rail = collapsed || !wide;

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
        "sticky top-0 hidden h-svh shrink-0 flex-col self-start border-r border-border bg-chrome duration-150 motion-safe:transition-[width] md:flex",
        rail ? "w-14" : "w-56",
      )}
    >
      <div
        className={cn(
          "flex h-12 shrink-0 items-center gap-2.5 border-b border-border px-3.5",
          rail && "justify-center px-0",
        )}
      >
        <BrandMark />
        <span
          className={cn(
            "truncate text-sm font-semibold tracking-[-0.015em] text-foreground",
            rail && "sr-only",
          )}
        >
          Signalbox
        </span>
      </div>
      <SidebarNav rail={rail} />
      {wide ? (
        <div
          className={cn(
            "flex shrink-0 items-center justify-between gap-2 border-t border-border p-2",
            rail && "justify-center",
          )}
        >
          {rail ? null : (
            <span className="px-2 font-mono text-[0.6875rem] text-muted-foreground tabular-nums">
              {system.data ? `v${system.data.version}` : ""}
            </span>
          )}
          <Button
            variant="ghost"
            size="icon-sm"
            // The label names the action, so the button carries no expanded state.
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            onClick={toggle}
          >
            {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
          </Button>
        </div>
      ) : null}
    </aside>
  );
}

/**
 * Menu button of the top bar below the `md` breakpoint. It opens the main navigation in a left
 * sheet, which closes when the user follows a link or the location changes.
 */
export function MobileNav() {
  /** Current location, path and search; the sheet belongs to the location where it opened. */
  const href = useRouterState({ select: (state) => state.location.href });
  /** Location at which the sheet opened, or undefined while it is closed. */
  const [openedAt, setOpenedAt] = useState<string>();
  /** True while the sheet is open; a navigation to another location closes it. */
  const open = openedAt === href;

  return (
    <Sheet open={open} onOpenChange={(next) => setOpenedAt(next ? href : undefined)}>
      <SheetTrigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label="Navigation"
            className="-ml-1 shrink-0 md:hidden"
          />
        }
      >
        <Menu />
      </SheetTrigger>
      <SheetContent
        side="left"
        showCloseButton={false}
        className="max-w-[85vw] gap-0 bg-chrome p-0 data-[side=left]:w-64"
      >
        <div className="flex h-12 shrink-0 items-center gap-2.5 border-b border-border pr-2 pl-3.5">
          <BrandMark />
          <SheetTitle className="flex-1 truncate text-sm">Signalbox</SheetTitle>
          <SheetClose
            render={<Button variant="ghost" size="icon-sm" aria-label="Close navigation" />}
          >
            <XIcon />
          </SheetClose>
        </div>
        <SidebarNav rail={false} onNavigate={() => setOpenedAt(undefined)} />
      </SheetContent>
    </Sheet>
  );
}
