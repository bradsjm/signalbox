import { ChevronRight } from "lucide-react";
import { useId, useMemo, useState } from "react";
import type { ToolInfo } from "@/api/gen/signalbox";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Switch } from "@/components/ui/switch";
import { annotationChips } from "@/features/server-detail/annotation-chips";
import { ServerIcon } from "@/features/servers/server-icon";
import { cn } from "@/lib/utils";
import {
  checkedTools,
  checkTools,
  orphanTools,
  type ProfileTree,
  type ServerScope,
  serverScope,
  setServerScope,
  setToolChecked,
} from "./profile-rules";

/** Annotation filter of the tool rows: every tool, only read-only tools, or only destructive tools. */
type AnnotationFilter = "all" | "readOnly" | "destructive";

/** Options of the annotation filter. */
const ANNOTATION_FILTERS: SegmentedOption<AnnotationFilter>[] = [
  { value: "all", label: "All" },
  { value: "readOnly", label: "Read-only" },
  { value: "destructive", label: "Destructive" },
];

/** Scope options of a server with tools. */
const SCOPES: SegmentedOption<ServerScope>[] = [
  { value: "off", label: "Off" },
  { value: "selected", label: "Selected" },
  { value: "all", label: "All" },
];

/** Scope options of a server without tools; with no tool to select, only off and all apply. */
const SCOPES_WITHOUT_TOOLS: SegmentedOption<ServerScope>[] = [
  { value: "off", label: "Off" },
  { value: "all", label: "All" },
];

/** Returns true when a tool passes the annotation filter. */
function passesAnnotation(tool: ToolInfo, filter: AnnotationFilter): boolean {
  if (filter === "readOnly") {
    return tool.readOnly;
  }
  if (filter === "destructive") {
    return tool.destructive;
  }
  return true;
}

/** Returns "1 tool" or "<n> tools". */
function toolCount(count: number): string {
  return count === 1 ? "1 tool" : `${count} tools`;
}

/**
 * Tool row data of the editor: a listed tool, or a parameter preset with the annotations of its
 * base tool. A tool rule names either by its name.
 */
export type TreeTool = ToolInfo & {
  /** Name of the base tool when the row is a preset; undefined for a listed tool. */
  presetOf?: string;
};

/** Server with the data that the editor shows. */
export type TreeNode = {
  /** Server ID. */
  id: string;
  /** Display name. */
  displayName: string;
  /** Stored icon name of the server. */
  icon: string;
  /** Number of resources, for a server without tools. */
  resources: number;
  /** Tools of the server with their annotations, then its presets. */
  tools: TreeTool[];
};

/** Props of `ProfileTreeEditor`. */
type ProfileTreeEditorProps = {
  /** Current tree. */
  tree: ProfileTree;
  /** Called with the new tree after each change. */
  onChange: (tree: ProfileTree) => void;
  /** Servers with their tools, in display order. */
  nodes: TreeNode[];
};

/** Returns the tree operations view of a node: its ID and tool names. */
const treeServer = (node: TreeNode) => ({
  id: node.id,
  tools: node.tools.map((tool) => tool.name),
});

/** One tool row: a listed tool, or an orphan tool rule (a name that the server no longer lists). */
type ToolItem = {
  /** Tool name. */
  name: string;
  /** Tool or preset that the server lists, or undefined for an orphan tool rule. */
  tool: TreeTool | undefined;
};

/**
 * Editor for the rules of a profile: one row per server with an Off / Selected / All scope
 * control, and a disclosure with one switch per tool. Servers start collapsed; choosing Selected
 * opens the tool list, and a filter opens every server with a match. All is the only scope that
 * includes the tools that a server adds later; its summary says so. The all-servers box puts
 * every server in All and locks the controls.
 */
export function ProfileTreeEditor({ tree, onChange, nodes }: ProfileTreeEditorProps) {
  /** Base ID for the element IDs of the editor. */
  const baseId = useId();
  /** Text typed into the filter field. */
  const [filter, setFilter] = useState("");
  /** Annotation filter of the tool rows. */
  const [annotation, setAnnotation] = useState<AnnotationFilter>("all");
  /** IDs of the servers whose tool list the user opened; every server starts collapsed. */
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  /** IDs of the servers that the user closed while a filter opens every match; a filter change resets it. */
  const [closedWhileFiltering, setClosedWhileFiltering] = useState<ReadonlySet<string>>(new Set());

  /** True while a filter narrows the list; matching servers then show their tools. */
  const filtering = filter.trim() !== "" || annotation !== "all";

  /** Servers that pass the filters, with their visible tool rows. */
  const shown = useMemo(() => {
    /** Lower-case filter text. */
    const needle = filter.trim().toLowerCase();
    /** True while the annotation filter hides tools. */
    const annotating = annotation !== "all";
    return nodes
      .map((node) => {
        /** True when the server name matches the filter text. */
        const nameMatches = needle !== "" && node.displayName.toLowerCase().includes(needle);
        /** True when a tool name passes the filter text. */
        const textMatches = (name: string) =>
          needle === "" || nameMatches || name.toLowerCase().includes(needle);
        /** Tool rows: the listed tools, then the orphan tool rules (hidden under an annotation filter, which they have no data for). */
        const items: ToolItem[] = [
          ...node.tools
            .filter((tool) => passesAnnotation(tool, annotation) && textMatches(tool.name))
            .map((tool) => ({ name: tool.name, tool })),
          ...(annotating ? [] : orphanTools(tree, treeServer(node)))
            .filter(textMatches)
            .map((name) => ({ name, tool: undefined })),
        ];
        return { node, items, nameMatches };
      })
      .filter(
        (entry) =>
          !filtering || entry.items.length > 0 || (entry.nameMatches && annotation === "all"),
      );
  }, [nodes, tree, filter, annotation, filtering]);

  /** Returns a copy of a set with one ID added or removed. */
  const flip = (current: ReadonlySet<string>, id: string) => {
    /** Copy of the set with the ID toggled. */
    const next = new Set(current);
    if (!next.delete(id)) {
      next.add(id);
    }
    return next;
  };

  /** Opens or closes the tool list of a server; while filtering it only changes the filtered view. */
  const toggleExpanded = (id: string) =>
    filtering
      ? setClosedWhileFiltering((current) => flip(current, id))
      : setExpanded((current) => flip(current, id));

  /** Sets the scope of a server; Selected also opens its tool list, so the user can pick tools. */
  const changeScope = (node: TreeNode, scope: ServerScope) => {
    if (scope === "selected") {
      setExpanded((current) => new Set(current).add(node.id));
    }
    onChange(setServerScope(tree, treeServer(node), scope));
  };

  return (
    <div className="grid gap-3">
      <div className="flex items-center gap-2">
        <Checkbox
          id={`${baseId}-all`}
          checked={tree.all}
          onCheckedChange={(checked) => onChange({ ...tree, all: checked === true })}
        />
        <Label htmlFor={`${baseId}-all`}>All servers (includes servers added later)</Label>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <Input
          type="search"
          aria-label="Filter tools"
          placeholder="Filter tools"
          data-testid="profile-tool-filter"
          className="w-full sm:w-56"
          value={filter}
          onChange={(event) => {
            setFilter(event.target.value);
            setClosedWhileFiltering(new Set());
          }}
        />
        <SegmentedControl
          aria-label="Tool annotation filter"
          size="sm"
          options={ANNOTATION_FILTERS}
          value={annotation}
          onValueChange={(value) => {
            setAnnotation(value);
            setClosedWhileFiltering(new Set());
          }}
        />
        {annotation === "readOnly" ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={tree.all}
            onClick={() =>
              onChange(
                nodes.reduce(
                  (current, node) =>
                    checkTools(
                      current,
                      treeServer(node),
                      node.tools.filter((tool) => tool.readOnly).map((tool) => tool.name),
                    ),
                  tree,
                ),
              )
            }
          >
            Select all read-only
          </Button>
        ) : null}
      </div>
      {shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {nodes.length === 0 ? "No servers yet." : "No servers or tools match the filter."}
        </p>
      ) : (
        <ul aria-label="Servers and tools" className="sb-inset-group m-0 list-none p-0">
          {shown.map(({ node, items }) => (
            <ServerRow
              key={node.id}
              baseId={baseId}
              node={node}
              items={items}
              tree={tree}
              open={
                items.length > 0 &&
                (filtering ? !closedWhileFiltering.has(node.id) : expanded.has(node.id))
              }
              onToggleOpen={() => toggleExpanded(node.id)}
              onScope={(scope) => changeScope(node, scope)}
              onTool={(name, checked) =>
                onChange(setToolChecked(tree, treeServer(node), name, checked))
              }
            />
          ))}
        </ul>
      )}
    </div>
  );
}

/** Props of `ServerRow`. */
type ServerRowProps = {
  /** Base ID of the editor, for unique element IDs. */
  baseId: string;
  /** Server of the row. */
  node: TreeNode;
  /** Visible tool rows after the filters. */
  items: ToolItem[];
  /** Current tree. */
  tree: ProfileTree;
  /** True while the tool list shows. */
  open: boolean;
  /** Opens or closes the tool list. */
  onToggleOpen: () => void;
  /** Sets the scope of the server. */
  onScope: (scope: ServerScope) => void;
  /** Checks or unchecks one tool. */
  onTool: (name: string, checked: boolean) => void;
};

/**
 * One server: a disclosure button with the icon, name, and access summary, the scope control, and
 * the tool list. The disclosure is a plain button with `aria-expanded`, so Tab reaches the
 * button, the scope radios (arrow keys), and each tool switch in reading order.
 */
function ServerRow({
  baseId,
  node,
  items,
  tree,
  open,
  onToggleOpen,
  onScope,
  onTool,
}: ServerRowProps) {
  /** Scope of the server. */
  const scope = serverScope(tree, node.id);
  /** Names of the listed tools that the profile includes. */
  const included = checkedTools(tree, treeServer(node));
  /** Number of included destructive tools; the summary flags them in the warning tone. */
  const destructive = node.tools.filter(
    (tool) => tool.destructive && included.includes(tool.name),
  ).length;
  /** Number of tools that the server lists. */
  const total = node.tools.length;
  /** Number of tool rules whose tool the server no longer lists. */
  const orphans = orphanTools(tree, treeServer(node)).length;
  /** Access summary under the server name. */
  const summary =
    total === 0
      ? orphans > 0
        ? `${toolCount(orphans)} no longer listed`
        : `No tools, ${node.resources} ${node.resources === 1 ? "resource" : "resources"}`
      : scope === "all"
        ? `${toolCount(total)}, new tools included`
        : scope === "selected"
          ? `${included.length} of ${toolCount(total)}`
          : toolCount(total);
  /** ID of the tool list, for `aria-controls`. */
  const listId = `${baseId}-${node.id}-tools`;
  /** True when the server has tool rows to show. */
  const expandable = items.length > 0;

  return (
    <li className="sb-inset-row">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5">
        <button
          type="button"
          aria-expanded={expandable ? open : undefined}
          aria-controls={expandable && open ? listId : undefined}
          disabled={!expandable}
          onClick={onToggleOpen}
          className="-m-1 flex min-w-[13rem] flex-1 items-center gap-3 rounded-sm p-1 text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/45 enabled:cursor-pointer disabled:cursor-default"
        >
          <span className="grid size-4 shrink-0 place-items-center text-muted-foreground">
            {expandable ? (
              <ChevronRight
                aria-hidden="true"
                className={cn("size-4 motion-safe:transition-[rotate]", open && "rotate-90")}
              />
            ) : null}
          </span>
          <span className="grid size-7 shrink-0 place-items-center rounded-sm bg-muted text-foreground">
            <ServerIcon name={node.icon} />
          </span>
          <span className="grid min-w-0">
            <span className="truncate font-medium">{node.displayName}</span>
            <span className="truncate text-xs text-muted-foreground">
              {summary}
              {destructive > 0 ? (
                <span className="text-warning"> · {destructive} destructive</span>
              ) : null}
            </span>
          </span>
        </button>
        <SegmentedControl
          aria-label={`Access to ${node.displayName}`}
          size="sm"
          // On a narrow row the control wraps under the server name (68px) instead of cutting the summary.
          className="ml-17 sm:ml-auto"
          // A server without tools offers Selected only while its orphan tool rules keep it selected.
          options={total === 0 && scope !== "selected" ? SCOPES_WITHOUT_TOOLS : SCOPES}
          value={scope}
          disabled={tree.all}
          onValueChange={onScope}
        />
      </div>
      {open ? (
        <ul
          id={listId}
          aria-label={`Tools of ${node.displayName}`}
          className="m-0 list-none border-t bg-[color-mix(in_oklab,var(--foreground)_2%,transparent)] p-0"
        >
          {items.map((item) => (
            <ToolRow
              key={item.name}
              id={`${baseId}-${node.id}-${item.name}`}
              item={item}
              checked={item.tool === undefined || included.includes(item.name)}
              disabled={tree.all}
              onChange={(checked) =>
                // An orphan tool rule is always on, so its switch only removes the rule.
                onTool(item.name, item.tool !== undefined && checked)
              }
            />
          ))}
        </ul>
      ) : null}
    </li>
  );
}

/** Props of `ToolRow`. */
type ToolRowProps = {
  /** Element ID prefix of the row. */
  id: string;
  /** Tool of the row. */
  item: ToolItem;
  /** True when the profile includes the tool. */
  checked: boolean;
  /** True while the all-servers box locks the switches. */
  disabled: boolean;
  /** Called with the new state of the switch. */
  onChange: (checked: boolean) => void;
};

/**
 * One tool: a warning dot for a destructive tool, the name in monospace, the annotations as quiet
 * text, and a switch. The name labels the switch and the annotations describe it, so a screen
 * reader hears "write_file, switch, on, Destructive, Idempotent". The name column lines up with
 * the server name above it: 60px padding, the 12px dot column, and the 8px gap reach the 80px at
 * which the server row puts its name.
 */
function ToolRow({ id, item, checked, disabled, onChange }: ToolRowProps) {
  /** Preset note and annotation words of the tool; an orphan rule has none and says so instead. */
  const notes = item.tool
    ? [
        ...(item.tool.presetOf ? [`Preset of ${item.tool.presetOf}`] : []),
        ...annotationChips(item.tool),
      ]
    : [];
  /** True for a tool that the server marks destructive. */
  const destructive = item.tool?.destructive ?? false;
  return (
    <li className="flex min-h-10 items-center gap-2 border-t py-1.5 pr-3 pl-15 first:border-t-0">
      <span className="grid w-3 shrink-0 place-items-center" aria-hidden="true">
        {destructive ? <span className="size-1.5 rounded-full bg-warning" /> : null}
      </span>
      <span className="grid min-w-0 flex-1">
        <span id={`${id}-name`} className="truncate font-mono text-[0.8125rem]">
          {item.name}
        </span>
        {item.tool?.description ? (
          <span className="truncate text-xs text-muted-foreground">{item.tool.description}</span>
        ) : null}
      </span>
      {item.tool ? (
        <span
          id={`${id}-notes`}
          className="hidden shrink-0 text-xs text-muted-foreground sm:inline"
        >
          {notes.map((note, index) => (
            <span key={note} className={cn(note === "Destructive" && "text-warning")}>
              {index > 0 ? " · " : ""}
              {note}
            </span>
          ))}
        </span>
      ) : (
        <Badge id={`${id}-notes`} variant="outline">
          Not listed by the server
        </Badge>
      )}
      <Switch
        size="sm"
        aria-labelledby={`${id}-name`}
        aria-describedby={`${id}-notes`}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
      />
    </li>
  );
}
