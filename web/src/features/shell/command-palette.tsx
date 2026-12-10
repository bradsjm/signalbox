import { Autocomplete } from "@base-ui/react/autocomplete";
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
import { type ComponentType, useEffect, useMemo, useState } from "react";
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
 * Result groups in display order for the empty query. Actions come last, so Enter on the empty
 * palette never changes a server; a typed query orders the groups by their best match.
 */
const GROUPS = ["Attention", "Servers", "Clients", "Profiles", "Navigate", "Actions"] as const;

/** Name of one result group. */
type CommandGroup = (typeof GROUPS)[number];

/** Most results that one group lists. */
const GROUP_LIMIT = 8;

/** Local storage key of the IDs of the last entries run, newest first, one per line. */
const RECENT_KEY = "sb:palette:recent";

/** Number of entries that the Recent group keeps. */
const RECENT_LIMIT = 5;

/** Extra search word of each server action: Start and Stop also match enable and disable. */
const ACTION_WORDS = { Start: "enable", Stop: "disable", Restart: "" };

/** Start of a word: a letter or digit after another character, or a capital after a small letter. */
const WORD_START = /(?<![\p{L}\p{N}])[\p{L}\p{N}]|(?<=\p{Ll})\p{Lu}/gu;

/** Single actionable entry inside the command palette. */
type CommandEntry = {
  /** Unique identifier of the entry. */
  id: string;
  /** Primary visible title. */
  title: string;
  /** Secondary context after the title; omitted when the title says enough. */
  subtitle?: string;
  /** Group under whose heading the entry shows. */
  group: CommandGroup;
  /** True when the empty query lists the entry; the others show only for a typed query, so the empty palette stays short. */
  listed?: boolean;
  /** Extra search terms matched after the title and the subtitle. */
  keywords: string;
  /** Icon rendered beside the entry. */
  icon: ComponentType<{ className?: string }>;
  /** Action invoked when the user activates the entry. */
  run: () => void;
};

/** Entry fields that the search reads. */
type SearchFields = Pick<CommandEntry, "title" | "subtitle" | "group" | "keywords">;

/** One group of results with its entries, in display order. */
type ResultGroup = {
  /** Visible heading of the group. */
  value: string;
  /** Entries of the group, at most `GROUP_LIMIT`. */
  items: CommandEntry[];
};

/**
 * Matches a lower-case term against a title. Returns the score (6 the exact title, 5 a prefix, 4 a
 * word start or an acronym of the words, camel-case parts included, 3 text inside, 0 no match) and
 * the positions of the matched characters.
 */
function titleMatch(title: string, term: string): [number, number[]] {
  /** Lower-case title. */
  const lower = title.toLowerCase();
  /** UTF-16 positions of the word starts. */
  const starts = Array.from(title.matchAll(WORD_START), (match) => match.index);
  /** Position of the first word that starts with the term. */
  const word = starts.find((start) => lower.startsWith(term, start));
  /** Position of the term in the first letters of the words, or -1. */
  const acronym = starts
    .map((start) => lower[start])
    .join("")
    .indexOf(term);
  /** Position of the term anywhere in the title, or -1. */
  const at = lower.indexOf(term);
  /** Returns the positions of the term from its first character. */
  const from = (first: number) => Array.from({ length: term.length }, (_, index) => first + index);
  if (word !== undefined) {
    return [lower === term ? 6 : word === 0 ? 5 : 4, from(word)];
  }
  if (acronym >= 0) {
    return [4, starts.slice(acronym, acronym + term.length)];
  }
  return at >= 0 ? [3, from(at)] : [0, []];
}

/** Returns how well one lower-case term matches an entry: the title score, 2 the subtitle, 1 only the group or a keyword, 0 no match. */
function termScore(entry: SearchFields, term: string): number {
  return (
    titleMatch(entry.title, term)[0] ||
    (entry.subtitle?.toLowerCase().includes(term) ? 2 : 0) ||
    (`${entry.group} ${entry.keywords}`.toLowerCase().includes(term) ? 1 : 0)
  );
}

/**
 * Scores an entry for a typed query, from 0 (no match) to 6 (exact title). The whole query counts
 * first; otherwise every word must match, and the weakest word sets the score.
 */
export function scoreEntry(entry: SearchFields, query: string): number {
  /** Lower-case query without outer spaces. */
  const text = query.trim().toLowerCase();
  return Math.max(
    termScore(entry, text),
    Math.min(...text.split(/\s+/).map((term) => termScore(entry, term))),
  );
}

/** Returns the title with the characters that each query word matched in bold. */
function markMatches(title: string, query: string) {
  /** Positions of the matched characters. */
  const marked = new Set(
    query
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .flatMap((term) => titleMatch(title, term)[1]),
  );
  /** One digit per title character: 1 for a matched character, 0 for another. */
  const mask = Array.from({ length: title.length }, (_, index) => (marked.has(index) ? 1 : 0));
  return Array.from(mask.join("").matchAll(/0+|1+/g), ({ 0: run, index }) => {
    /** Characters of the run. */
    const text = title.slice(index, index + run.length);
    return run[0] === "1" ? (
      <mark key={index} className="bg-transparent font-semibold text-inherit">
        {text}
      </mark>
    ) : (
      text
    );
  });
}

/** Props of `CommandPalette`. */
type CommandPaletteProps = {
  /** True while the palette dialog is open. */
  open: boolean;
  /** Updates the open state. */
  onOpenChange: (open: boolean) => void;
};

/**
 * Global command palette on `⌘K` or `Ctrl+K`. The empty query lists the recent pages, servers that
 * need attention, pages, and global actions; a typed query also finds servers, logs, clients,
 * profiles, and server actions, best match first.
 */
export function CommandPalette({ open, onOpenChange }: CommandPaletteProps) {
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
        <PaletteSearch onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

/** Props of `PaletteSearch`. */
type PaletteSearchProps = {
  /** Closes the palette. */
  onClose: () => void;
};

/**
 * Search field and results of the open palette. It mounts with the dialog, so each opening starts
 * with an empty query, and the Base UI autocomplete owns the highlight and the arrow and Enter keys.
 */
function PaletteSearch({ onClose }: PaletteSearchProps) {
  /** Router navigation function. */
  const navigate = useNavigate();
  /** Start, stop, and restart actions of servers. */
  const actions = useServerActions();
  /** Query text typed by the admin. */
  const [query, setQuery] = useState("");
  /** IDs of the last entries run, newest first; empty while the browser blocks storage. */
  const [recent] = useState(() => {
    try {
      return (localStorage.getItem(RECENT_KEY) ?? "").split("\n").filter(Boolean);
    } catch {
      return [];
    }
  });
  /** Servers list for attention, server, logs, and action commands. */
  const servers = useListServers();
  /** Clients list for direct client and connect commands. */
  const clients = useListClients();
  /** Profiles list for direct profile editing commands. */
  const profiles = useListProfiles();
  /** Settings, to decide whether the anonymous client is visible. */
  const settings = useGetSettings();

  /** Every command, derived from live gateway objects and routes. */
  const entries = useMemo<CommandEntry[]>(() => {
    /** Returns a Navigate entry that the empty query lists, with the given fields changed. */
    const page = (
      id: string,
      title: string,
      icon: CommandEntry["icon"],
      keywords: string,
      run: () => void,
      more?: Partial<CommandEntry>,
    ): CommandEntry => ({
      id,
      title,
      group: "Navigate",
      listed: true,
      keywords,
      icon,
      run,
      ...more,
    });
    /** Built command list. */
    const list: CommandEntry[] = [];
    for (const server of servers.data ?? []) {
      /** Visible label of the server state. */
      const stateLabel = stateDisplay(server.status.state, server.status.healthy).label;
      /** Opens one tab of the server page. */
      const openTab = (tab: "overview" | "logs") => () =>
        void navigate({
          to: "/servers/$serverId",
          params: { serverId: server.id },
          search: { tab },
        });
      /** Returns an action entry of the server that a typed query lists. */
      const action = (verb: "Start" | "Stop" | "Restart", icon: CommandEntry["icon"]) => ({
        id: `${verb.toLowerCase()}-${server.id}`,
        title: `${verb} ${server.displayName}`,
        group: "Actions" as const,
        keywords: `${server.slug} server ${ACTION_WORDS[verb]}`,
        icon,
        run: () => {
          toast(`${verb === "Stop" ? "Stopping" : `${verb}ing`} ${server.displayName}.`);
          void actions[verb.toLowerCase() as Lowercase<typeof verb>](server);
        },
      });
      if (needsAttention(server)) {
        list.push({
          id: `attn-${server.id}`,
          title: server.displayName,
          subtitle: server.status.reason || stateLabel,
          group: "Attention",
          listed: true,
          keywords: `${server.slug} ${server.status.state} fix error auth`,
          icon: AlertTriangle,
          run: openTab("overview"),
        });
      }
      list.push({
        id: `srv-${server.id}`,
        title: server.displayName,
        subtitle: `${server.slug} · ${stateLabel}`,
        group: "Servers",
        keywords: "server tools",
        icon: Boxes,
        run: openTab("overview"),
      });
      if (server.spec.kind !== "remote") {
        list.push({
          id: `logs-${server.id}`,
          title: `${server.displayName} logs`,
          subtitle: server.status.containerName || server.slug,
          group: "Servers",
          keywords: `${server.slug} tail stderr container`,
          icon: FileText,
          run: openTab("logs"),
        });
      }
      list.push(
        ...(server.enabled
          ? [action("Restart", RotateCw), action("Stop", Square)]
          : [action("Start", Play)]),
      );
    }
    for (const client of visibleClients(clients.data ?? [], settings.data?.clientAuthMode)) {
      list.push({
        id: `cli-${client.id}`,
        title: `Connect ${client.name}`,
        subtitle: client.tokenPrefix ? `Token ${client.tokenPrefix}…` : undefined,
        group: "Clients",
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
        keywords: "profile tools budget",
        icon: Waypoints,
        run: () => void navigate({ to: "/profiles/$profileId", params: { profileId: profile.id } }),
      });
    }
    list.push(
      page("nav-dashboard", "Dashboard", LayoutDashboard, "home overview", () =>
        navigate({ to: "/" }),
      ),
      page("nav-topology", "Topology", Network, "graph routes edges", () =>
        navigate({ to: "/topology" }),
      ),
      page("nav-servers", "Servers", Boxes, "upstreams containers", () =>
        navigate({ to: "/servers" }),
      ),
      page("nav-clients", "Clients", Users, "agents tokens", () => navigate({ to: "/clients" })),
      page("nav-profiles", "Profiles", Waypoints, "permissions access budget", () =>
        navigate({ to: "/profiles" }),
      ),
      page("nav-activity", "Activity", Activity, "audit log calls events", () =>
        navigate({ to: "/activity", search: { tab: "calls", range: "24h", type: "all" } }),
      ),
      page("nav-settings", "Settings", Settings, "general url timeout", () =>
        navigate({ to: "/settings", search: { section: "general" } }),
      ),
      page(
        "nav-secrets",
        "Secrets",
        KeyRound,
        "vault keys token rotate api key",
        () => navigate({ to: "/settings", search: { section: "secrets" } }),
        { subtitle: "Settings" },
      ),
      page(
        "nav-docker",
        "Docker",
        Container,
        "engine runtime socket containers",
        () => navigate({ to: "/settings", search: { section: "docker" } }),
        { subtitle: "Settings", listed: false },
      ),
      page(
        "act-add-server",
        "Add server",
        Plus,
        "new upstream install wizard",
        () => navigate({ to: "/servers", search: { add: true } }),
        { group: "Actions" },
      ),
      page(
        "act-create-client",
        "Create client",
        UserPlus,
        "new token agent",
        () => navigate({ to: "/clients", search: { add: true } }),
        { group: "Actions" },
      ),
    );
    return list;
  }, [servers.data, clients.data, profiles.data, settings.data, navigate, actions]);

  /**
   * Result groups. The empty query lists Recent first, then the listed entries.
   * A typed query sorts each group by score and the groups by their best score; Navigate wins a
   * tie, so a page name opens the page.
   */
  const groups = useMemo<ResultGroup[]>(() => {
    if (query.trim() === "") {
      /** Recent entries that still exist, newest first. */
      const recentEntries = recent.flatMap((id) => entries.find((entry) => entry.id === id) ?? []);
      return [
        { value: "Recent", items: recentEntries },
        ...GROUPS.map((name) => ({
          value: name,
          items: entries
            .filter(
              (entry) => entry.group === name && entry.listed && !recentEntries.includes(entry),
            )
            .slice(0, GROUP_LIMIT),
        })),
      ].filter((group) => group.items.length > 0);
    }
    /** Matching entries with their scores, best first; the sort keeps the list order on a tie. */
    const scored = entries
      .map((entry) => ({ entry, score: scoreEntry(entry, query) }))
      .filter((match) => match.score > 0)
      .sort((a, b) => b.score - a.score);
    return GROUPS.map((name) => ({
      value: name,
      best: scored.find((match) => match.entry.group === name)?.score ?? 0,
      items: scored
        .filter((match) => match.entry.group === name)
        .slice(0, GROUP_LIMIT)
        .map((match) => match.entry),
    }))
      .filter((group) => group.best > 0)
      .sort(
        (a, b) =>
          b.best - a.best || Number(b.value === "Navigate") - Number(a.value === "Navigate"),
      );
  }, [entries, query, recent]);

  /** Number of listed results. */
  const count = groups.reduce((sum, group) => sum + group.items.length, 0);

  /** Closes the palette, runs the entry, and records a page in Recent; actions stay out of it. */
  const run = (entry: CommandEntry) => {
    onClose();
    entry.run();
    try {
      if (entry.group !== "Actions") {
        localStorage.setItem(
          RECENT_KEY,
          [entry.id, ...recent.filter((id) => id !== entry.id)].slice(0, RECENT_LIMIT).join("\n"),
        );
      }
    } catch {
      // A browser that blocks storage keeps no Recent group.
    }
  };

  return (
    <Autocomplete.Root
      open
      inline
      items={groups}
      filter={null}
      value={query}
      onValueChange={setQuery}
      itemToStringValue={(entry: CommandEntry) => entry.title}
      autoHighlight="always"
      keepHighlight
    >
      <div className="flex items-center gap-2.5 border-b border-border px-3.5 py-2.5">
        <Search className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        {/* Base UI ignores an Enter that commits an IME composition (key code 229). */}
        <Autocomplete.Input
          aria-label="Search commands"
          placeholder={PALETTE_PLACEHOLDER}
          className="w-full bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
        />
        <kbd className="sb-kbd pointer-coarse:hidden">Esc</kbd>
      </div>
      <Autocomplete.List className="sb-scroll max-h-[min(22rem,60svh)] overflow-y-auto p-1.5 empty:hidden">
        {(group: ResultGroup) => (
          <Autocomplete.Group key={group.value} items={group.items} className="not-first:mt-1.5">
            <Autocomplete.GroupLabel className="px-2.5 pt-1.5 pb-1 text-2xs font-medium text-muted-foreground">
              {group.value}
            </Autocomplete.GroupLabel>
            <Autocomplete.Collection>
              {(entry: CommandEntry) => {
                /** Icon component for this entry. */
                const Icon = entry.icon;
                return (
                  <Autocomplete.Item
                    key={entry.id}
                    value={entry}
                    onClick={() => run(entry)}
                    // The first item of a group follows the heading; its scroll margin keeps the heading in view.
                    className="flex min-h-9 w-full cursor-pointer items-center gap-3 rounded-xs px-2.5 py-1.5 text-left text-foreground outline-none nth-2:scroll-mt-7 data-highlighted:bg-accent data-highlighted:text-accent-foreground"
                  >
                    <span
                      className={cn(
                        "inline-flex size-6 shrink-0 items-center justify-center rounded-xs",
                        entry.group === "Attention"
                          ? "bg-warning-soft text-warning"
                          : "border border-border bg-muted text-ink-2",
                      )}
                    >
                      <Icon className="size-3.5" aria-hidden="true" />
                    </span>
                    <span className="flex min-w-0 flex-1 items-baseline gap-2">
                      <span className="max-w-full shrink-0 truncate text-sm font-medium">
                        {query.trim() ? markMatches(entry.title, query) : entry.title}
                      </span>
                      {entry.subtitle ? (
                        <span className="min-w-0 truncate text-xs text-muted-foreground">
                          {entry.subtitle}
                        </span>
                      ) : null}
                    </span>
                  </Autocomplete.Item>
                );
              }}
            </Autocomplete.Collection>
          </Autocomplete.Group>
        )}
      </Autocomplete.List>
      <Autocomplete.Status className="border-t border-border px-3.5 py-2 text-xs text-muted-foreground">
        {count === 0 ? "No matches." : count === 1 ? "1 result" : `${count} results`}
      </Autocomplete.Status>
    </Autocomplete.Root>
  );
}
