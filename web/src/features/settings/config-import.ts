import type {
  ConfigImportError,
  ConfigImportItem,
  ConfigImportItemAction,
  ConfigImportPreview,
} from "@/api/gen/signalbox";

/** Item lists of an import preview, in display order. */
export const IMPORT_GROUPS = ["servers", "profiles", "clients", "registries", "secrets"] as const;

/** Key of one item list of an import preview. */
export type ImportGroupKey = (typeof IMPORT_GROUPS)[number];

/** One item list of an import preview with its items. */
export type ImportGroup = {
  /** Key of the list in the preview and in the configuration document. */
  key: ImportGroupKey;
  /** Items of the list: the created items, then the updated, then the unchanged ones. */
  items: ConfigImportItem[];
};

/** Display rank of each import action: the changes first. */
const ACTION_RANK: Record<ConfigImportItemAction, number> = { create: 0, update: 1, unchanged: 2 };

/** Returns the non-empty item lists of a preview in display order, each with its changes first. */
export function previewGroups(preview: ConfigImportPreview): ImportGroup[] {
  return IMPORT_GROUPS.map((key) => ({
    key,
    items: (preview[key] ?? []).toSorted((a, b) => ACTION_RANK[a.action] - ACTION_RANK[b.action]),
  })).filter((group) => group.items.length > 0);
}

/** Returns the number of items for each action over all item lists of a preview. */
export function actionCounts(preview: ConfigImportPreview): Record<ConfigImportItemAction, number> {
  /** Counts under construction. */
  const counts: Record<ConfigImportItemAction, number> = { create: 0, update: 0, unchanged: 0 };
  /** One item of any list. */
  for (const item of IMPORT_GROUPS.flatMap((key) => preview[key] ?? [])) {
    counts[item.action] += 1;
  }
  return counts;
}

/** Validation error of an import, attached to the item that it is about. */
export type ImportErrorRow = {
  /**
   * Item kind: one item list of the document, `settings` for the settings part, or `document` for
   * the file as a whole. A missing secret value (`body.secretValues.<name>`) is a `secrets` item.
   */
  kind: ImportGroupKey | "settings" | "document";
  /** Name of the item in the document: slug, name, registry, or secret name; empty when unknown. */
  name: string;
  /** Zero-based position of the item in its document list, or -1 when the error has no list item. */
  index: number;
  /** Field path inside the item, for example `spec.env[0].secretName`; empty for the whole item. */
  field: string;
  /** Message of the API, for example `appears more than once`. */
  message: string;
};

/** Field of a document list item that names the item. */
const NAME_FIELDS: Record<ImportGroupKey, string | undefined> = {
  servers: "slug",
  profiles: "name",
  clients: "name",
  registries: "registry",
  secrets: undefined,
};

/** Location of a list item under `body.document`, with the rest of the path after the index. */
const LIST_ITEM = /^\.(servers|profiles|clients|registries|secrets)\[(\d+)\](.*)$/;

/** Prefix of the location of a missing secret value. */
const SECRET_VALUE_PREFIX = "body.secretValues.";

/** Prefix of the locations inside the configuration document. */
const DOCUMENT_PREFIX = "body.document";

/** Returns the field path without its leading dot. */
function trimDot(path: string): string {
  return path.startsWith(".") ? path.slice(1) : path;
}

/**
 * Returns the name of one list item of a parsed document, or an empty string when the document,
 * the list, the item, or its name field is missing or not a string. The document comes from a
 * file, so it can have any shape.
 */
function itemName(document: unknown, key: ImportGroupKey, index: number): string {
  /** List of the document, when the document is an object. */
  const list =
    typeof document === "object" && document !== null
      ? (document as Record<string, unknown>)[key]
      : undefined;
  /** Item at the index, when the list is an array. */
  const item = Array.isArray(list) ? (list[index] as unknown) : undefined;
  /** Name field of the list, or undefined when the item itself is the name. */
  const field = NAME_FIELDS[key];
  /** Name value before the type check. */
  const name =
    field === undefined
      ? item
      : typeof item === "object" && item !== null
        ? (item as Record<string, unknown>)[field]
        : undefined;
  return typeof name === "string" ? name : "";
}

/**
 * Attaches each validation error of a preview or a rejected import to its item: the API location
 * `body.document.servers[2].spec.env[0]` becomes the server at index 2 with its slug from the
 * document and the field `spec.env[0]`. The order of the errors is kept.
 */
export function importErrorRows(document: unknown, errors: ConfigImportError[]): ImportErrorRow[] {
  return errors.map(({ location, message }) => {
    if (location.startsWith(SECRET_VALUE_PREFIX)) {
      return {
        kind: "secrets",
        name: location.slice(SECRET_VALUE_PREFIX.length),
        index: -1,
        field: "",
        message,
      };
    }
    if (location === DOCUMENT_PREFIX || location.startsWith(`${DOCUMENT_PREFIX}.`)) {
      /** Path after `body.document`, starting with a dot, or empty for the whole document. */
      const path = location.slice(DOCUMENT_PREFIX.length);
      /** List, index, and rest of a list item location. */
      const match = LIST_ITEM.exec(path);
      if (match) {
        /** List key of the item. */
        const key = match[1] as ImportGroupKey;
        /** Position of the item in its list. */
        const index = Number(match[2]);
        return {
          kind: key,
          name: itemName(document, key, index),
          index,
          field: trimDot(match[3] ?? ""),
          message,
        };
      }
      if (path === ".settings" || path.startsWith(".settings.")) {
        return {
          kind: "settings",
          name: "",
          index: -1,
          field: path.slice(".settings.".length),
          message,
        };
      }
      return { kind: "document", name: "", index: -1, field: trimDot(path), message };
    }
    return {
      kind: "document",
      name: "",
      index: -1,
      field: location === "body" ? "" : location.replace(/^body\./, ""),
      message,
    };
  });
}
