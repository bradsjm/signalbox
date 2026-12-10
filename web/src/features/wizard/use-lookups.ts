import { keepPreviousData } from "@tanstack/react-query";
import {
  type LookupItem,
  useLookupImages,
  useLookupImageTags,
  useLookupNpmPackages,
  useLookupPackageVersions,
} from "@/api/gen/signalbox";
import type { Suggestion } from "@/components/suggest-input";
import { useDebounced } from "@/lib/use-debounced";

/** Wait after the last keystroke before a lookup starts, in milliseconds. */
const DEBOUNCE_MS = 250;

/** Query options of every lookup: no retry, a 5 minute cache, and the last list while loading. */
const LOOKUP_QUERY = {
  retry: false,
  staleTime: 300_000,
  placeholderData: keepPreviousData,
} as const;

/** Lookup that the image field needs for its text, or null for no lookup. */
export type ImageLookup =
  | { kind: "images"; query: string }
  | { kind: "tags"; image: string; prefix: string }
  | null;

/**
 * Returns the lookup of an image reference: tags when a ":" follows the last "/", a Docker Hub
 * name search for 2 or more characters without a registry host, and null for a digest, a name
 * with a registry host, or a shorter text.
 */
export function imageLookup(text: string): ImageLookup {
  /** Reference without surrounding spaces. */
  const ref = text.trim();
  if (ref.includes("@")) {
    return null;
  }
  /** Position of the tag separator: a ":" after the last "/". */
  const colon = ref.indexOf(":", ref.lastIndexOf("/") + 1);
  if (colon > 0) {
    return { kind: "tags", image: ref.slice(0, colon), prefix: ref.slice(colon + 1) };
  }
  /** First path segment, which is a registry host when it has a "." or ":" or is localhost. */
  const first = ref.split("/")[0] ?? "";
  if (ref.includes("/") && (/[.:]/.test(first) || first === "localhost")) {
    return null;
  }
  return ref.length >= 2 ? { kind: "images", query: ref } : null;
}

/** Converts lookup results to suggestions that show their value. */
function suggestions(items: LookupItem[] | null | undefined): Suggestion[] {
  return (items ?? []).map((item) => ({
    value: item.value,
    label: item.value,
    detail: item.detail,
  }));
}

/**
 * Returns the suggestions of the image field: image names from Docker Hub, or the tags of the
 * typed image as full references. Lookups run only while `active` is true.
 */
export function useImageSuggestions(text: string, active: boolean): Suggestion[] {
  /** Lookup for the text after the debounce. */
  const lookup = imageLookup(useDebounced(text, DEBOUNCE_MS));
  /** Image name search. */
  const images = useLookupImages(
    { query: lookup?.kind === "images" ? lookup.query : "" },
    { query: { ...LOOKUP_QUERY, enabled: active && lookup?.kind === "images" } },
  );
  /** Tag list of the typed image. */
  const tags = useLookupImageTags(
    lookup?.kind === "tags" ? { image: lookup.image, prefix: lookup.prefix } : { image: "" },
    { query: { ...LOOKUP_QUERY, enabled: active && lookup?.kind === "tags" } },
  );
  if (!active) {
    return [];
  }
  if (lookup?.kind === "images") {
    return suggestions(images.data);
  }
  if (lookup?.kind === "tags") {
    return (tags.data ?? []).map((tag) => ({
      value: `${lookup.image}:${tag.value}`,
      label: tag.value,
      detail: tag.detail,
    }));
  }
  return [];
}

/**
 * Returns the suggestions of the package name field: an npm search for 2 or more characters. PyPI
 * has no search API, so a PyPI package gets none. Lookups run only while `active` is true.
 */
export function usePackageNameSuggestions(
  ecosystem: "npm" | "pypi",
  text: string,
  active: boolean,
): Suggestion[] {
  /** Search text after the debounce. */
  const query = useDebounced(text.trim(), DEBOUNCE_MS);
  /** True when the field needs a search. */
  const enabled = active && ecosystem === "npm" && query.length >= 2;
  /** npm search result. */
  const result = useLookupNpmPackages({ query }, { query: { ...LOOKUP_QUERY, enabled } });
  return enabled ? suggestions(result.data) : [];
}

/**
 * Returns the suggestions of the version field: the versions of the exact package name that
 * start with the typed text. Lookups run only while `active` is true.
 */
export function useVersionSuggestions(
  ecosystem: "npm" | "pypi",
  name: string,
  text: string,
  active: boolean,
): Suggestion[] {
  /** Package name and version prefix after the debounce. */
  const settledName = useDebounced(name.trim(), DEBOUNCE_MS);
  /** Version prefix after the debounce; "latest" lists every version. */
  const prefix = useDebounced(text.trim() === "latest" ? "" : text.trim(), DEBOUNCE_MS);
  /** True when the field needs a version list. */
  const enabled = active && settledName !== "";
  /** Version list. */
  const result = useLookupPackageVersions(
    { ecosystem, name: settledName, prefix },
    { query: { ...LOOKUP_QUERY, enabled } },
  );
  return enabled ? suggestions(result.data) : [];
}
