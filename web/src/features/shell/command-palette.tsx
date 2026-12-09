import { useNavigate } from "@tanstack/react-router";
import {
  Activity,
  AlertTriangle,
  Boxes,
  Container,
  FileText,
  KeyRound,
  LayoutDashboard,
  Network,
  Play,
  Plus,
  RotateCw,
  Search,
  Settings,
  Square,
  UserPlus,
  Users,
  Waypoints,
} from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import {
  useGetSettings,
  useListClients,
  useListProfiles,
  useListServers,
} from "@/api/gen/signalbox";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { visibleClients } from "@/features/clients/visible-clients";
import { useServerActions } from "@/features/servers/use-server-actions";
import { needsAttention, stateDisplay } from "@/lib/state-display";
import { cn } from "@/lib/utils";
import { PALETTE_PLACEHOLDER } from "./shortcut";

/**
 * Result groups in display order. Actions come last, so the first result of a typed query opens
 * a page and Enter never changes a server unless only actions match.
 */
const GROUPS = ["Attention", "Servers", "Clients", "Profiles", "Navigate", "Actions"] as const;

/** Name of one result group. */
type CommandGroup = (typeof GROUPS)[number];

/** Most results that one group lists. */
const GROUP_LIMIT = 8;

/** Single actionable entry inside the command palette. */
type CommandEntry = {
  /** Unique identifier of the entry. */
  id: string;
  /** Primary visible title. */
  title: string;
  /** Secondary context under the title; omitted when the title says enough. */
  subtitle?: string;
  /** Group under whose heading the entry shows. */
  group: CommandGroup;
  /** True when the entry shows only for a typed query, so the empty palette stays short. */
  typedOnly: boolean;
  /** Extra search terms matched in addition to title, subtitle, and group. */
  keywords: string;
  /** Icon rendered beside the entry. */
  icon: React.ComponentType<{ className?: string }>;
  /** Action invoked when the user activates the entry. */
  run: () => void;
};

/** One group of results with its entries, in display order. */
type ResultGroup = {
  /** Group name, also the visible heading. */
  name: CommandGroup;
  /** Matching entries of the group, at most `GROUP_LIMIT`. */
  entries: CommandEntry[];
};

/** Props of `CommandPalette`. */
type CommandPaletteProps = {
  /** True while the palette dialog is open. */
  open: boolean;
  /** Updates the open state. */
  onOpenChange: (open: boolean) => void;
};

/**
 * Global command palette on `⌘K` or `Ctrl+K`. The empty query lists servers that need attention,
 * pages, and global actions; a typed query also finds servers, logs, clients, profiles, and
 * server actions. Results sit under group headings and keep one active option for the keyboard.
 */
export function CommandPalette({ open, onOpenChange }: CommandPaletteProps) {
  /** Router navigation function. */
  const navigate = useNavigate();
  /** Start, stop, and restart actions of servers. */
  const actions = useServerActions();
  /** Query text typed by the admin. */
  const [query, setQuery] = useState("");
  /** Highlighted result index for keyboard navigation, across all groups. */
  const [activeIndex, setActiveIndex] = useState(0);
  /** Search input element focused when the dialog opens. */
  const inputRef = useRef<HTMLInputElement>(null);
  /** Unique base ID linking the combobox input to the results listbox, groups, and options. */
  const listboxId = useId();
  /** Servers list for attention, server, logs, and action commands. */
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

  /** Runs a command callback and closes the palette. */
  const closeAndRun = (fn: () => void) => {
    onOpenChange(false);
    fn();
  };

  /** Every command, derived from live gateway objects and routes. */
  const entries = useMemo<CommandEntry[]>(() => {
    /** Built command list. */
    const list: CommandEntry[] = [];
    for (const server of servers.data ?? []) {
      /** Visible label of the server state. */
      const stateLabel = stateDisplay(server.status.state, server.status.healthy).label;
      /** Opens the overview of the server. */
      const openServer = () =>
        void navigate({
          to: "/servers/$serverId",
          params: { serverId: server.id },
          search: { tab: "overview" },
        });
      if (needsAttention(server)) {
        list.push({
          id: `attn-${server.id}`,
          title: server.displayName,
          subtitle: server.status.reason || stateLabel,
          group: "Attention",
          typedOnly: false,
          keywords: `${server.slug} ${server.status.state} fix error auth`,
          icon: AlertTriangle,
          run: openServer,
        });
      }
      list.push({
        id: `srv-${server.id}`,
        title: server.displayName,
        subtitle: `${server.slug} · ${stateLabel}`,
        group: "Servers",
        typedOnly: true,
        keywords: "server tools",
        icon: Boxes,
        run: openServer,
      });
      if (server.spec.kind !== "remote") {
        list.push({
          id: `logs-${server.id}`,
          title: `${server.displayName} logs`,
          subtitle: server.status.containerName || server.slug,
          group: "Servers",
          typedOnly: true,
          keywords: `${server.slug} tail stderr container`,
          icon: FileText,
          run: () =>
            void navigate({
              to: "/servers/$serverId",
              params: { serverId: server.id },
              search: { tab: "logs" },
            }),
        });
      }
      if (server.enabled) {
        list.push(
          {
            id: `restart-${server.id}`,
            title: `Restart ${server.displayName}`,
            group: "Actions",
            typedOnly: true,
            keywords: `${server.slug} server`,
            icon: RotateCw,
            run: () => {
              toast(`Restarting ${server.displayName}.`);
              void actions.restart(server);
            },
          },
          {
            id: `stop-${server.id}`,
            title: `Stop ${server.displayName}`,
            group: "Actions",
            typedOnly: true,
            keywords: `${server.slug} server disable`,
            icon: Square,
            run: () => {
              toast(`Stopping ${server.displayName}.`);
              void actions.stop(server);
            },
          },
        );
      } else {
        list.push({
          id: `start-${server.id}`,
          title: `Start ${server.displayName}`,
          group: "Actions",
          typedOnly: true,
          keywords: `${server.slug} server enable`,
          icon: Play,
          run: () => {
            toast(`Starting ${server.displayName}.`);
            void actions.start(server);
          },
        });
      }
    }
    for (const client of visibleClients(clients.data ?? [], settings.data?.clientAuthMode)) {
      list.push({
        id: `cli-${client.id}`,
        title: `Connect ${client.name}`,
        subtitle: client.tokenPrefix ? `Token ${client.tokenPrefix}…` : undefined,
        group: "Clients",
        typedOnly: true,
        keywords: "client snippet token",
        icon: Users,
        run: () =>
          void navigate({
            to: "/clients/$clientId",
            params: { clientId: client.id },
            search: { tab: "connect" },
          }),
      });
    }
    for (const profile of profiles.data ?? []) {
      list.push({
        id: `prof-${profile.id}`,
        title: profile.name,
        subtitle: profile.description || undefined,
        group: "Profiles",
        typedOnly: true,
        keywords: "profile tools budget",
        icon: Waypoints,
        run: () => void navigate({ to: "/profiles/$profileId", params: { profileId: profile.id } }),
      });
    }
    list.push(
      {
        id: "nav-dashboard",
        title: "Dashboard",
        group: "Navigate",
        typedOnly: false,
        keywords: "home overview",
        icon: LayoutDashboard,
        run: () => void navigate({ to: "/" }),
      },
      {
        id: "nav-topology",
        title: "Topology",
        group: "Navigate",
        typedOnly: false,
        keywords: "graph routes edges",
        icon: Network,
        run: () => void navigate({ to: "/topology" }),
      },
      {
        id: "nav-servers",
        title: "Servers",
        group: "Navigate",
        typedOnly: false,
        keywords: "upstreams containers",
        icon: Boxes,
        run: () => void navigate({ to: "/servers" }),
      },
      {
        id: "nav-clients",
        title: "Clients",
        group: "Navigate",
        typedOnly: false,
        keywords: "agents tokens",
        icon: Users,
        run: () => void navigate({ to: "/clients" }),
      },
      {
        id: "nav-profiles",
        title: "Profiles",
        group: "Navigate",
        typedOnly: false,
        keywords: "permissions access budget",
        icon: Waypoints,
        run: () => void navigate({ to: "/profiles" }),
      },
      {
        id: "nav-activity",
        title: "Activity",
        group: "Navigate",
        typedOnly: false,
        keywords: "audit log calls events",
        icon: Activity,
        run: () =>
          void navigate({ to: "/activity", search: { tab: "calls", range: "24h", type: "all" } }),
      },
      {
        id: "nav-settings",
        title: "Settings",
        group: "Navigate",
        typedOnly: false,
        keywords: "general url timeout",
        icon: Settings,
        run: () => void navigate({ to: "/settings", search: { section: "general" } }),
      },
      {
        id: "nav-secrets",
        title: "Secrets",
        subtitle: "Settings",
        group: "Navigate",
        typedOnly: false,
        keywords: "vault keys token rotate api key",
        icon: KeyRound,
        run: () => void navigate({ to: "/settings", search: { section: "secrets" } }),
      },
      {
        id: "nav-docker",
        title: "Docker",
        subtitle: "Settings",
        group: "Navigate",
        typedOnly: true,
        keywords: "engine runtime socket containers",
        icon: Container,
        run: () => void navigate({ to: "/settings", search: { section: "docker" } }),
      },
      {
        id: "act-add-server",
        title: "Add server",
        group: "Actions",
        typedOnly: false,
        keywords: "new upstream install wizard",
        icon: Plus,
        run: () => void navigate({ to: "/servers", search: { add: true } }),
      },
      {
        id: "act-create-client",
        title: "Create client",
        group: "Actions",
        typedOnly: false,
        keywords: "new token agent",
        icon: UserPlus,
        run: () => void navigate({ to: "/clients", search: { add: true } }),
      },
    );
    return list;
  }, [servers.data, clients.data, profiles.data, settings.data, navigate, actions]);

  /** Matching entries under their groups, in group order; empty groups are left out. */
  const groups = useMemo<ResultGroup[]>(() => {
    /** Normalized query tokens. */
    const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    /** Entries that match every term; the empty query keeps the entries that are not typed-only. */
    const matches = entries.filter((entry) => {
      if (terms.length === 0) {
        return !entry.typedOnly;
      }
      /** Searchable haystack of one entry. */
      const haystack =
        `${entry.title} ${entry.subtitle ?? ""} ${entry.group} ${entry.keywords}`.toLowerCase();
      return terms.every((term) => haystack.includes(term));
    });
    return GROUPS.map((name) => ({
      name,
      entries: matches.filter((entry) => entry.group === name).slice(0, GROUP_LIMIT),
    })).filter((group) => group.entries.length > 0);
  }, [entries, query]);

  /** Results in display order, for keyboard navigation across groups. */
  const flat = useMemo(() => groups.flatMap((group) => group.entries), [groups]);
  /** Clamped highlighted index within current results. */
  const highlighted = Math.min(activeIndex, Math.max(0, flat.length - 1));
  /** DOM ID of the currently highlighted option, or undefined when no results exist. */
  const activeOptionId = flat.length > 0 ? `${listboxId}-opt-${highlighted}` : undefined;

  // Keep the highlighted option visible whenever the highlight moves; the first option of a group
  // also brings its group heading into view.
  useEffect(() => {
    if (!open || !activeOptionId) {
      return;
    }
    /** Element of the highlighted option. */
    const option = document.getElementById(activeOptionId);
    /** Element before the option; the group heading when the option is first in its group. */
    const previous = option?.previousElementSibling;
    if (previous?.getAttribute("role") === "presentation") {
      previous.scrollIntoView({ block: "nearest" });
    }
    option?.scrollIntoView({ block: "nearest" });
  }, [open, activeOptionId]);

  /** Index of the next option to render; options count across groups. */
  let optionIndex = 0;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* The top edge is fixed, so the search field stays under the cursor while the list changes height. */}
      <DialogContent
        showCloseButton={false}
        className="top-[12svh] translate-y-0 gap-0 overflow-hidden p-0 sm:max-w-lg"
      >
        <DialogTitle className="sr-only">Command palette</DialogTitle>
        <DialogDescription className="sr-only">
          Go to servers, logs, clients, profiles, and pages, or run an action.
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
            placeholder={PALETTE_PLACEHOLDER}
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setActiveIndex(0);
            }}
            onKeyDown={(event) => {
              if (event.key === "ArrowDown") {
                event.preventDefault();
                setActiveIndex(flat.length === 0 ? 0 : (highlighted + 1) % flat.length);
              } else if (event.key === "ArrowUp") {
                event.preventDefault();
                setActiveIndex(
                  flat.length === 0 ? 0 : (highlighted - 1 + flat.length) % flat.length,
                );
              } else if (event.key === "Home" && flat.length > 0) {
                event.preventDefault();
                setActiveIndex(0);
              } else if (event.key === "End" && flat.length > 0) {
                event.preventDefault();
                setActiveIndex(flat.length - 1);
              } else if (event.key === "Enter") {
                // An Enter that confirms an IME composition must not run a command.
                if (event.nativeEvent.isComposing || event.keyCode === 229) {
                  return;
                }
                /** Entry under the highlight, if any. */
                const entry = flat[highlighted];
                if (entry) {
                  event.preventDefault();
                  closeAndRun(entry.run);
                }
              }
            }}
            className="w-full bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
          />
          <kbd className="sb-kbd pointer-coarse:hidden">Esc</kbd>
        </div>
        <div
          id={listboxId}
          role="listbox"
          aria-label="Results"
          className="sb-scroll max-h-[min(22rem,60svh)] overflow-y-auto p-1.5"
        >
          {flat.length === 0 ? (
            <p className="px-3 py-6 text-center text-xs text-muted-foreground">No matches.</p>
          ) : (
            groups.map((group) => {
              /** ID of the group heading that names the group. */
              const headingId = `${listboxId}-group-${group.name}`;
              return (
                // biome-ignore lint/a11y/useSemanticElements: a fieldset is not allowed inside a listbox; ARIA groups options with role="group"
                <div
                  key={group.name}
                  role="group"
                  aria-labelledby={headingId}
                  className="not-first:mt-1.5"
                >
                  <div
                    id={headingId}
                    role="presentation"
                    className="px-2.5 pt-1.5 pb-1 text-[0.6875rem] font-medium text-muted-foreground"
                  >
                    {group.name}
                  </div>
                  {group.entries.map((entry) => {
                    /** Position of the entry across all groups. */
                    const index = optionIndex++;
                    /** True while this item is highlighted by keyboard or pointer. */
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
                        onPointerMove={() => {
                          if (!active) {
                            setActiveIndex(index);
                          }
                        }}
                        onClick={() => closeAndRun(entry.run)}
                        className={cn(
                          "flex min-h-9 w-full cursor-pointer items-center gap-3 rounded-sm px-2.5 py-1.5 text-left outline-none",
                          active ? "bg-accent text-accent-foreground" : "text-foreground",
                        )}
                      >
                        <span
                          className={cn(
                            "inline-flex size-6 shrink-0 items-center justify-center rounded-xs border",
                            entry.group === "Attention"
                              ? "border-[color-mix(in_oklab,var(--warning)_32%,transparent)] bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-warning"
                              : "border-border bg-muted/60 text-muted-foreground",
                          )}
                        >
                          <Icon className="size-3.5" aria-hidden="true" />
                        </span>
                        <span className="flex min-w-0 flex-1 items-baseline gap-2">
                          <span className="max-w-full shrink-0 truncate text-sm font-medium">
                            {entry.title}
                          </span>
                          {entry.subtitle ? (
                            <span className="min-w-0 truncate text-xs text-muted-foreground">
                              {entry.subtitle}
                            </span>
                          ) : null}
                        </span>
                      </button>
                    );
                  })}
                </div>
              );
            })
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
