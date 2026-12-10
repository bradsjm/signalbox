import { RefreshCw } from "lucide-react";
import type { ReactNode } from "react";
import { Pill } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

/** Props of `ListHeader`. */
type ListHeaderProps = {
  /** Page title; its lower-case form names the items in the count and in the Refresh label. */
  title: string;
  /** Item count of the title pill, for example 7, or "3 of 7" while a filter is set. */
  count: string | number;
  /** Reloads the list. */
  onRefresh: () => void;
  /** Primary action button. */
  children: ReactNode;
};

/** Title row of a list page: the title with its item count, then Refresh and the primary action. */
export function ListHeader({ title, count, onRefresh, children }: ListHeaderProps) {
  /** Lower-case name of the items. */
  const noun = title.toLowerCase();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <h1 className="sb-title">{title}</h1>
      <Pill aria-label={`${count} ${noun}`}>{count}</Pill>
      <div className="ml-auto flex items-center gap-2">
        <Button variant="outline" size="icon" aria-label={`Refresh ${noun}`} onClick={onRefresh}>
          <RefreshCw />
        </Button>
        {children}
      </div>
    </div>
  );
}
