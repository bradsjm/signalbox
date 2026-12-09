import { ChevronDown, ChevronRight, Square, SquareCheck, SquareMinus } from "lucide-react";
import { type KeyboardEvent, useId, useMemo, useRef, useState } from "react";
import type { ToolInfo } from "@/api/gen/signalbox";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { cn } from "@/lib/utils";
import {
  type CheckState,
  checkedTools,
  checkTools,
  orphanTools,
  type ProfileTree,
  serverState,
  setServerChecked,
  setToolChecked,
} from "./profile-rules";
import { DestructiveCount, destructiveCount, ToolChips } from "./tool-chips";

/** Annotation filter of the tree: every tool, only read-only tools, or only destructive tools. */
type AnnotationFilter = "all" | "readOnly" | "destructive";

/** Options of the annotation filter. */
const ANNOTATION_FILTERS: SegmentedOption<AnnotationFilter>[] = [
  { value: "all", label: "All" },
  { value: "readOnly", label: "Read-only" },
  { value: "destructive", label: "Destructive" },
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

/** Server with the data that the tree shows. */
export type TreeNode = {
  /** Server ID. */
  id: string;
  /** Display name. */
  displayName: string;
  /** Number of resources, for a server without tools. */
  resources: number;
  /** Tools of the server with their annotations. */
  tools: ToolInfo[];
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

/** Fields that every visible row of the flat tree has. */
type RowBase = {
  /** Unique key of the row, also its element ID suffix. */
  key: string;
  /** Server that the row belongs to. */
  node: TreeNode;
  /** 1-based position among the rows of the same level and parent, for `aria-posinset`. */
  position: number;
  /** Number of rows of the same level and parent, for `aria-setsize`. */
  size: number;
};

/** One visible row of the flat tree: a server row or a tool row. */
type Row =
  | (RowBase & {
      /** Marks a server row. */
      kind: "server";
      /** True when the server has tool rows, listed or orphan, so the row can expand. */
      expandable: boolean;
    })
  | (RowBase & {
      /** Marks a tool row. */
      kind: "tool";
      /** Name of the tool. */
      name: string;
      /** Tool that the server lists, or undefined for an orphan tool rule. */
      tool: ToolInfo | undefined;
      /** Key of the server row above this row. */
      parentKey: string;
    });

/** Returns the key of a server row. */
const serverKey = (node: TreeNode) => `s:${node.id}`;

/** Returns the tree operations view of a node: its ID and tool names. */
const treeServer = (node: TreeNode) => ({
  id: node.id,
  tools: node.tools.map((tool) => tool.name),
});

/** Props of `CheckIcon`. */
type CheckIconProps = {
  /** Check state to draw. */
  state: CheckState;
};

/** Returns the checkbox icon of a check state; the state itself is on `aria-checked`. */
function CheckIcon({ state }: CheckIconProps) {
  if (state === "checked") {
    return <SquareCheck className="size-4 shrink-0 text-primary" aria-hidden="true" />;
  }
  if (state === "mixed") {
    return <SquareMinus className="size-4 shrink-0 text-primary" aria-hidden="true" />;
  }
  return <Square className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />;
}

/**
 * Editor for the rules of a profile as a WAI-ARIA tree with three-state checkboxes: one row per
 * server with its tool rows below it. Arrow Up and Down move between rows, Right expands or
 * enters a server, Left collapses or leaves one, and Space or Enter toggles the checkbox. The
 * all-servers box disables the tree and shows every row as included.
 */
export function ProfileTreeEditor({ tree, onChange, nodes }: ProfileTreeEditorProps) {
  /** Base ID for the tree row elements. */
  const baseId = useId();
  /** Text typed into the filter field. */
  const [filter, setFilter] = useState("");
  /** Annotation filter of the tool rows. */
  const [annotation, setAnnotation] = useState<AnnotationFilter>("all");
  /** Keys of the collapsed server rows; every server starts expanded. */
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  /** Key of the row that holds the tab stop. */
  const [activeKey, setActiveKey] = useState("");
  /** Row elements by key, for moving focus. */
  const elements = useRef(new Map<string, HTMLElement>());

  /** Visible rows after the filters and the collapsed state. */
  const rows = useMemo(() => {
    /** Lower-case filter text. */
    const needle = filter.trim().toLowerCase();
    /** True while the annotation filter hides tools. */
    const annotating = annotation !== "all";
    /** True while a filter narrows the tree. */
    const filtering = needle !== "" || annotating;
    /** Rows under construction. */
    const out: Row[] = [];
    /** Servers that pass the filters with their visible tool rows. */
    const shown = nodes
      .map((node) => {
        /** True when the server name matches the filter text. */
        const nameMatches = needle !== "" && node.displayName.toLowerCase().includes(needle);
        /** True when a tool name passes the filter text. */
        const textMatches = (name: string) =>
          needle === "" || nameMatches || name.toLowerCase().includes(needle);
        return {
          node,
          /** Tool rows: the listed tools first, then the orphan tool rules (unknown annotations hide them under an annotation filter). */
          tools: [
            ...node.tools
              .filter((tool) => passesAnnotation(tool, annotation) && textMatches(tool.name))
              .map((tool) => ({ name: tool.name, tool })),
            ...(annotating ? [] : orphanTools(tree, treeServer(node)))
              .filter(textMatches)
              .map((name) => ({ name, tool: undefined })),
          ],
          nameMatches,
        };
      })
      .filter(
        (entry) => !filtering || entry.tools.length > 0 || (entry.nameMatches && !annotating),
      );
    shown.forEach((entry, index) => {
      /** Key of the server row. */
      const key = serverKey(entry.node);
      out.push({
        kind: "server",
        key,
        node: entry.node,
        expandable: entry.tools.length > 0,
        position: index + 1,
        size: shown.length,
      });
      if (!collapsed.has(key)) {
        entry.tools.forEach((item, toolIndex) => {
          out.push({
            kind: "tool",
            key: `t:${entry.node.id}:${item.name}`,
            node: entry.node,
            name: item.name,
            tool: item.tool,
            parentKey: key,
            position: toolIndex + 1,
            size: entry.tools.length,
          });
        });
      }
    });
    return out;
  }, [nodes, tree, filter, annotation, collapsed]);

  /** Key of the row with the tab stop: the active row while it is visible, else the first row. */
  const stopKey = rows.some((row) => row.key === activeKey) ? activeKey : rows[0]?.key;

  /** Moves keyboard focus to the row with the key. */
  const focusRow = (key: string | undefined) => {
    if (key) {
      elements.current.get(key)?.focus();
    }
  };

  /** Toggles the checkbox of a row. */
  const toggle = (row: Row) => {
    if (tree.all) {
      return;
    }
    if (row.kind === "server") {
      /** Check state of the server before the toggle. */
      const state = serverState(tree, treeServer(row.node));
      onChange(setServerChecked(tree, row.node.id, state !== "checked"));
      return;
    }
    onChange(
      setToolChecked(
        tree,
        treeServer(row.node),
        row.name,
        // An orphan tool rule is always checked, so its toggle removes the rule.
        row.tool !== undefined && !checkedTools(tree, treeServer(row.node)).includes(row.name),
      ),
    );
  };

  /** Flips the collapsed state of a server row. */
  const toggleCollapsed = (key: string) =>
    setCollapsed((current) => {
      /** Copy of the collapsed set with the key toggled. */
      const next = new Set(current);
      if (!next.delete(key)) {
        next.add(key);
      }
      return next;
    });

  /** Handles the tree keys of one row. */
  const onKeyDown = (event: KeyboardEvent, row: Row) => {
    if (event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }
    /** Position of the row among the visible rows. */
    const index = rows.findIndex((candidate) => candidate.key === row.key);
    /** True for a server row that has tool rows. */
    const parent = row.kind === "server" && row.expandable;
    switch (event.key) {
      case "ArrowDown":
        focusRow(rows[index + 1]?.key);
        break;
      case "ArrowUp":
        focusRow(rows[index - 1]?.key);
        break;
      case "Home":
        focusRow(rows[0]?.key);
        break;
      case "End":
        focusRow(rows[rows.length - 1]?.key);
        break;
      case "ArrowRight":
        if (parent && collapsed.has(row.key)) {
          toggleCollapsed(row.key);
        } else if (parent) {
          focusRow(rows[index + 1]?.kind === "tool" ? rows[index + 1]?.key : undefined);
        }
        break;
      case "ArrowLeft":
        if (row.kind === "tool") {
          focusRow(row.parentKey);
        } else if (parent && !collapsed.has(row.key)) {
          toggleCollapsed(row.key);
        }
        break;
      case " ":
      case "Enter":
        toggle(row);
        break;
      default:
        return;
    }
    event.preventDefault();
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
          className="w-56"
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
        />
        <SegmentedControl
          aria-label="Tool annotation filter"
          size="sm"
          options={ANNOTATION_FILTERS}
          value={annotation}
          onValueChange={setAnnotation}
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
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {nodes.length === 0 ? "No servers yet." : "No servers or tools match the filter."}
        </p>
      ) : (
        <div role="tree" aria-label="Servers and tools" className="sb-surface p-1">
          {rows.map((row) => {
            /** Check state of the row. */
            const state: CheckState =
              row.kind === "server"
                ? serverState(tree, treeServer(row.node))
                : tree.all ||
                    row.tool === undefined ||
                    checkedTools(tree, treeServer(row.node)).includes(row.name)
                  ? "checked"
                  : "unchecked";
            /** Number of included tools of a server row. */
            const count =
              row.kind === "server" ? checkedTools(tree, treeServer(row.node)).length : 0;
            /** True for a server row that has tool rows. */
            const parent = row.kind === "server" && row.expandable;
            /** True for a server rule, which includes tools added later. */
            const full = row.kind === "server" && (tree.all || tree.servers[row.node.id]?.full);
            return (
              // The row is a tree item: it takes the focus and handles Space, Enter, and the arrows.
              <div
                key={row.key}
                id={`${baseId}-${row.key}`}
                ref={(element) => {
                  if (element) {
                    elements.current.set(row.key, element);
                  } else {
                    elements.current.delete(row.key);
                  }
                }}
                role="treeitem"
                aria-level={row.kind === "server" ? 1 : 2}
                aria-posinset={row.position}
                aria-setsize={row.size}
                aria-expanded={parent ? !collapsed.has(row.key) : undefined}
                aria-checked={state === "mixed" ? "mixed" : state === "checked"}
                aria-disabled={tree.all || undefined}
                tabIndex={row.key === stopKey ? 0 : -1}
                className={cn(
                  "flex min-h-8 cursor-pointer items-start gap-x-2 rounded-md px-2 py-1.5 text-sm outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50",
                  row.kind === "tool" && "ml-6",
                  tree.all && "cursor-default opacity-70",
                )}
                onFocus={() => setActiveKey(row.key)}
                onKeyDown={(event) => onKeyDown(event, row)}
                onClick={(event) => {
                  if (parent && (event.target as HTMLElement).closest("[data-chevron]")) {
                    toggleCollapsed(row.key);
                    return;
                  }
                  toggle(row);
                }}
              >
                {row.kind === "server" ? (
                  <span data-chevron className="grid size-5 place-items-center" aria-hidden="true">
                    {parent ? (
                      collapsed.has(row.key) ? (
                        <ChevronRight className="size-4" />
                      ) : (
                        <ChevronDown className="size-4" />
                      )
                    ) : null}
                  </span>
                ) : null}
                <span className="grid h-5 place-items-center">
                  <CheckIcon state={state} />
                </span>
                {/* Only the name and its chips wrap, so the checkbox keeps its own column. */}
                <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
                  {row.kind === "server" ? (
                    <>
                      <span className="font-medium">{row.node.displayName}</span>
                      {row.node.tools.length > 0 ? (
                        <span className="font-mono text-xs text-muted-foreground">
                          {count}/{row.node.tools.length}
                        </span>
                      ) : (
                        <span className="text-xs text-muted-foreground">
                          0 tools · {row.node.resources}{" "}
                          {row.node.resources === 1 ? "resource" : "resources"}
                        </span>
                      )}
                      {full && parent ? (
                        <span className="text-xs text-muted-foreground">(new tools included)</span>
                      ) : null}
                      <span className="ml-auto">
                        <DestructiveCount count={destructiveCount(row.node.tools)} />
                      </span>
                    </>
                  ) : (
                    <>
                      <span className="font-mono">{row.name}</span>
                      {row.tool ? (
                        <ToolChips tool={row.tool} />
                      ) : (
                        <Badge variant="outline">Not listed by the server</Badge>
                      )}
                    </>
                  )}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
