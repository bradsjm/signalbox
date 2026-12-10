import { X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

/** Props of `SearchField`. */
type SearchFieldProps = {
  /** Accessible name and placeholder, for example "Search servers". */
  label: string;
  /** Search text. */
  value: string;
  /** Receives the new search text. */
  onChange: (value: string) => void;
  /** Classes of the `<search>` landmark; `*:` classes style the field. */
  className?: string;
};

/**
 * Page search field: a `search` landmark around a `type="search"` field, which has a native clear
 * button. The `/` key outside a text field focuses it; when two fields are on screen, the one that
 * mounted first takes the key.
 */
export function SearchField({ label, value, onChange, className }: SearchFieldProps) {
  /** Field that the `/` key focuses. */
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    /** Focuses the field for an unmodified `/` that no text field or earlier search field took. */
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.key === "/" &&
        !(event.ctrlKey || event.metaKey || event.altKey || event.defaultPrevented) &&
        !(event.target as Element).closest?.("input, textarea, select, [contenteditable]")
      ) {
        event.preventDefault();
        field.current?.focus();
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);
  return (
    // The landmark takes the label too, so two search fields on one screen stay distinct.
    <search aria-label={label} className={className}>
      <Input
        ref={field}
        type="search"
        aria-label={label}
        placeholder={label}
        aria-keyshortcuts="/"
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </search>
  );
}

/**
 * Returns the search text of a page that keeps it in the URL, and its setter, which also writes
 * the URL. The field reads this state, because the URL lags and would drop typed characters. A
 * URL text that the setter did not write, such as after a sidebar link drops it, replaces it.
 */
export function useSearchText(urlText: string | undefined, write: (text?: string) => void) {
  /** Search text that the field shows. */
  const [text, setText] = useState(urlText ?? "");
  /** Texts that the setter wrote and the URL has not shown yet, oldest first. */
  const written = useRef<(string | undefined)[]>([]);
  useEffect(() => {
    /** Position of the URL text among the written texts; -1 for a change from outside. */
    const at = written.current.indexOf(urlText);
    if (at === -1) {
      setText(urlText ?? "");
    }
    written.current = at === -1 ? [] : written.current.slice(at + 1);
  }, [urlText]);
  /** Shows a typed text and writes it to the URL. */
  const change = (next: string) => {
    setText(next);
    written.current.push(next || undefined);
    write(next || undefined);
  };
  return [text, change] as const;
}

/**
 * Returns the text of an empty filtered list: the no-match text and a "Clear filters" button while
 * `onClear` is set, else the plain text.
 */
export function emptyText(onClear: (() => void) | undefined, noMatch: string, plain: string) {
  return onClear ? (
    <>
      {noMatch} <ClearFilters onClick={onClear} />
    </>
  ) : (
    plain
  );
}

/** Ghost button that resets every filter of a filter bar or an empty result. */
export function ClearFilters({ onClick }: { onClick: () => void }) {
  return (
    <Button variant="ghost" size="sm" onClick={onClick}>
      <X aria-hidden="true" />
      Clear filters
    </Button>
  );
}
