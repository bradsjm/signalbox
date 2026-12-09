import { MoreHorizontal } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

/** Props of `RowActionsMenu`. */
type RowActionsMenuProps = {
  /** Accessible label naming the row, for example "Actions for Weather". */
  label: string;
  /** `DropdownMenuItem`s; put destructive items last, after a `DropdownMenuSeparator`. */
  children: ReactNode;
};

/**
 * The row-actions pattern of every table: the row name links to its detail page, and all other
 * actions sit in this `•••` menu in the last, right-aligned column.
 */
export function RowActionsMenu({ label, children }: RowActionsMenuProps) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-xs" aria-label={label} />}>
        <MoreHorizontal className="size-4" aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">{children}</DropdownMenuContent>
    </DropdownMenu>
  );
}
