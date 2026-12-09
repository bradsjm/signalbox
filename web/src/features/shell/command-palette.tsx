import { useNavigate } from "@tanstack/react-router";
import {
  Activity,
  AlertTriangle,
  Boxes,
  FileText,
  KeyRound,
  LayoutDashboard,
  Network,
  Search,
  Settings,
  Users,
  Waypoints,
} from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import {
  useGetSettings,
  useListClients,
  useListProfiles,
  useListServers,
} from "@/api/gen/signalbox";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { visibleClients } from "@/features/clients/visible-clients";
import { cn } from "@/lib/utils";

/** Single actionable entry inside the command palette. */
type CommandEntry = {
  /** Unique identifier of the entry. */
  id: string;
  /** Primary visible title. */
  title: string;
  /** Secondary context shown below or beside the title. */
  subtitle: string;
  /** Group badge displayed on the right. */
  group: "Attention" | "Servers" | "Clients" | "Profiles" | "Navigate";
  /** Extra search terms matched in addition to title and subtitle. */
  keywords: string;
  /** Icon rendered beside the entry. */
  icon: React.ComponentType<{ className?: string }>;
  /** Action invoked when the user activates the entry. */
  run: () => void;
};

/** Props of `CommandPalette`. */
type CommandPaletteProps = {
  /** True while the palette dialog is open. */
  open: boolean;
  /** Updates the open state. */
  onOpenChange: (open: boolean) => void;
};

/**
 * Global `⌘K` / `Ctrl+K` command palette that jumps directly to degraded servers, server logs,
 * client connect snippets, profiles, and settings sections.
 */
export function CommandPalette({ open, onOpenChange }: CommandPaletteProps) {
  /** Router navigation function. */
  const navigate = useNavigate();
  /** Query text typed by the admin. */
  const [query, setQuery] = useState("");
  /** Highlighted result index for keyboard navigation. */
  const [activeIndex, setActiveIndex] = useState(0);
  /** Search input element focused when the dialog opens. */
  const inputRef = useRef<HTMLInputElement>(null);
  /** Unique base ID linking the combobox input to the results listbox and active option. */
  const listboxId = useId();
  /** Servers list for direct server and logs commands. */
  const servers = useListServers({ query: { enabled: open } });
  /** Clients list for direct client and connect commands. */
  const clients = useListClients({ query: { enabled: open } });
  /** Profiles list for direct profile editing commands. */
  const profiles = useListProfiles({ query: { enabled: open } });
  /** Settings, to decide whether the anonymous client is visible. */
  const settings = useGetSettings({ query: { enabled: open } });

  // Register the global Cmd+K / Ctrl+K shortcut once.
  useEffect(() => {
    /** Toggles the palette on Meta+K or Ctrl+K. */
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        onOpenChange(!open);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onOpenChange]);

  // Reset search text and focus the input whenever the palette opens.
  useEffect(() => {
    if (open) {
      setQuery("");
      setActiveIndex(0);
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  }, [open]);

  /** Runs a navigation callback and closes the palette. */
  const closeAndRun = (fn: () => void) => {
    onOpenChange(false);
    fn();
  };

  /** Full ordered list of commands derived from live gateway objects and routes. */
  const entries = useMemo<CommandEntry[]>(() => {
    /** Built command list. */
    const list: CommandEntry[] = [];
    /** Degraded or unauthenticated servers float to the top for instant triage. */
    for (const server of servers.data ?? []) {
      /** True when the server needs admin intervention. */
      const needsHelp =
        server.enabled &&
        (server.status.state === "Failed" ||
          server.status.state === "NeedsAuth" ||
          server.status.state === "NeedsConfig" ||
          (server.status.state === "Ready" && !server.status.healthy));
      if (needsHelp) {
        list.push({
          id: `attn-${server.id}`,
          title: `Inspect ${server.displayName}`,
          subtitle: server.status.reason || server.status.state,
          group: "Attention",
          keywords: `${server.slug} ${server.status.state} fix error auth`,
          icon: AlertTriangle,
          run: () =>
            void navigate({
              to: "/servers/$serverId",
              params: { serverId: server.id },
              search: { tab: "overview" },
            }),
        });
      }
    }
    /** Servers: overview and live logs shortcuts. */
    for (const server of servers.data ?? []) {
      list.push({
        id: `srv-${server.id}`,
        title: server.displayName,
        subtitle: `${server.slug} · ${server.status.state}`,
        group: "Servers",
        keywords: `${server.slug} server tools`,
        icon: Boxes,
        run: () =>
          void navigate({
            to: "/servers/$serverId",
            params: { serverId: server.id },
            search: { tab: "overview" },
          }),
      });
      if (server.spec.kind !== "remote") {
        list.push({
          id: `logs-${server.id}`,
          title: `View logs: ${server.displayName}`,
          subtitle: server.status.containerName || server.slug,
          group: "Servers",
          keywords: `logs tail stderr ${server.slug}`,
          icon: FileText,
          run: () =>
            void navigate({
              to: "/servers/$serverId",
              params: { serverId: server.id },
              search: { tab: "logs" },
            }),
        });
      }
    }
    /** Visible clients with direct Connect snippet navigation. */
    for (const client of visibleClients(clients.data ?? [], settings.data?.clientAuthMode)) {
      list.push({
        id: `cli-${client.id}`,
        title: `Connect ${client.name}`,
        subtitle: client.tokenPrefix ? `Token ${client.tokenPrefix}…` : "Client configuration",
        group: "Clients",
        keywords: `client snippet token ${client.name}`,
        icon: Users,
        run: () =>
          void navigate({
            to: "/clients/$clientId",
            params: { clientId: client.id },
            search: { tab: "connect" },
          }),
      });
    }
    /** Profiles. */
    for (const profile of profiles.data ?? []) {
      list.push({
        id: `prof-${profile.id}`,
        title: `Edit profile: ${profile.name}`,
        subtitle: profile.description || "Tool access rules",
        group: "Profiles",
        keywords: `profile tools budget ${profile.name}`,
        icon: Waypoints,
        run: () => void navigate({ to: "/profiles/$profileId", params: { profileId: profile.id } }),
      });
    }
    /** Static top-level pages and high-value settings sections. */
    list.push(
      {
        id: "nav-dashboard",
        title: "Dashboard",
        subtitle: "Gateway health, live routing, and recent calls",
        group: "Navigate",
        keywords: "home overview kpi",
        icon: LayoutDashboard,
        run: () => void navigate({ to: "/" }),
      },
      {
        id: "nav-topology",
        title: "Topology",
        subtitle: "Live client-to-server routing graph",
        group: "Navigate",
        keywords: "graph edges flow",
        icon: Network,
        run: () => void navigate({ to: "/topology" }),
      },
      {
        id: "nav-servers",
        title: "Servers",
        subtitle: "Manage upstream MCP servers",
        group: "Navigate",
        keywords: "upstreams containers",
        icon: Boxes,
        run: () => void navigate({ to: "/servers" }),
      },
      {
        id: "nav-clients",
        title: "Clients",
        subtitle: "Tokens and client setup snippets",
        group: "Navigate",
        keywords: "agents tokens",
        icon: Users,
        run: () => void navigate({ to: "/clients" }),
      },
      {
        id: "nav-profiles",
        title: "Profiles",
        subtitle: "Tool visibility and context budget",
        group: "Navigate",
        keywords: "permissions access",
        icon: Waypoints,
        run: () => void navigate({ to: "/profiles" }),
      },
      {
        id: "nav-activity",
        title: "Activity",
        subtitle: "Tool calls and system events",
        group: "Navigate",
        keywords: "audit log calls events",
        icon: Activity,
        run: () =>
          void navigate({ to: "/activity", search: { tab: "calls", range: "24h", type: "all" } }),
      },
      {
        id: "nav-secrets",
        title: "Settings: Secrets",
        subtitle: "Create or rotate encrypted upstream credentials",
        group: "Navigate",
        keywords: "vault keys token rotate api key",
        icon: KeyRound,
        run: () => void navigate({ to: "/settings", search: { section: "secrets" } }),
      },
      {
        id: "nav-settings",
        title: "Settings",
        subtitle: "General, security, Docker, and data configuration",
        group: "Navigate",
        keywords: "docker security url timeout",
        icon: Settings,
        run: () => void navigate({ to: "/settings", search: { section: "general" } }),
      },
    );
    return list;
  }, [servers.data, clients.data, profiles.data, settings.data, navigate]);

  /** Filtered commands matching the query terms. */
  const filtered = useMemo(() => {
    /** Normalized query tokens. */
    const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (terms.length === 0) {
      return entries.slice(0, 12);
    }
    return entries
      .filter((entry) => {
        /** Searchable haystack of one entry. */
        const haystack =
          `${entry.title} ${entry.subtitle} ${entry.group} ${entry.keywords}`.toLowerCase();
        return terms.every((term) => haystack.includes(term));
      })
      .slice(0, 12);
  }, [entries, query]);

  /** Clamped highlighted index within current results. */
  const highlighted = Math.min(activeIndex, Math.max(0, filtered.length - 1));
  /** DOM ID of the currently highlighted option, or undefined when no results exist. */
  const activeOptionId = filtered.length > 0 ? `${listboxId}-opt-${highlighted}` : undefined;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent showCloseButton={false} className="gap-0 overflow-hidden p-0 sm:max-w-lg">
        <DialogTitle className="sr-only">Command palette</DialogTitle>
        <DialogDescription className="sr-only">
          Search servers, logs, clients, profiles, and settings pages.
        </DialogDescription>
        <div className="flex items-center gap-2.5 border-b border-border px-3.5 py-2.5">
          <Search className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <input
            ref={inputRef}
            type="search"
            role="combobox"
            aria-expanded={open}
            aria-controls={listboxId}
            aria-autocomplete="list"
            aria-activedescendant={activeOptionId}
            aria-label="Search commands"
            placeholder="Jump to a server, log stream, client, or setting…"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setActiveIndex(0);
            }}
            onKeyDown={(event) => {
              if (event.key === "ArrowDown") {
                event.preventDefault();
                setActiveIndex((current) =>
                  filtered.length === 0 ? 0 : (current + 1) % filtered.length,
                );
              } else if (event.key === "ArrowUp") {
                event.preventDefault();
                setActiveIndex((current) =>
                  filtered.length === 0 ? 0 : (current - 1 + filtered.length) % filtered.length,
                );
              } else if (event.key === "Enter" && filtered[highlighted]) {
                event.preventDefault();
                closeAndRun(filtered[highlighted].run);
              }
            }}
            className="w-full bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
          />
          <kbd className="sb-kbd">ESC</kbd>
        </div>
        <div
          id={listboxId}
          role="listbox"
          aria-label="Command results"
          className="sb-scroll max-h-80 overflow-y-auto p-1.5"
        >
          {filtered.length === 0 ? (
            <p className="px-3 py-6 text-center text-xs text-muted-foreground">
              No matching servers, clients, or pages.
            </p>
          ) : (
            filtered.map((entry, index) => {
              /** True while this item is highlighted by keyboard or hover. */
              const active = index === highlighted;
              /** Icon component for this entry. */
              const Icon = entry.icon;
              return (
                <button
                  key={entry.id}
                  id={`${listboxId}-opt-${index}`}
                  type="button"
                  role="option"
                  tabIndex={-1}
                  aria-selected={active}
                  onMouseEnter={() => setActiveIndex(index)}
                  onClick={() => closeAndRun(entry.run)}
                  className={cn(
                    "flex min-h-10 w-full cursor-pointer items-center gap-3 rounded-sm px-2.5 py-2 text-left transition-colors outline-none",
                    active
                      ? "bg-accent text-accent-foreground"
                      : "text-foreground hover:bg-muted/60",
                  )}
                >
                  <span
                    className={cn(
                      "inline-flex size-7 shrink-0 items-center justify-center rounded-xs border",
                      entry.group === "Attention"
                        ? "border-[color-mix(in_oklab,var(--warning)_32%,transparent)] bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-warning"
                        : "border-border bg-muted/60 text-muted-foreground",
                    )}
                  >
                    <Icon className="size-3.5" aria-hidden="true" />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">{entry.title}</span>
                    <span className="block truncate text-xs text-muted-foreground">
                      {entry.subtitle}
                    </span>
                  </span>
                  <span className="shrink-0 rounded-full border border-border bg-muted/60 px-2 py-0.5 text-[0.6875rem] font-medium text-muted-foreground">
                    {entry.group}
                  </span>
                </button>
              );
            })
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
