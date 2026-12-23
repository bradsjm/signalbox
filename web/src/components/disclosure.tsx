import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

/** Props of `Disclosure`. */
type DisclosureProps = {
  /** Text of the header that opens and closes the section. */
  title: string;
  /** True while the section is open. */
  open: boolean;
  /** Called with the new state when the user opens or closes the section. */
  onOpenChange: (open: boolean) => void;
  /** Extra classes, for example a hairline above the header. */
  className?: string;
  /** Fields of the section; they stay mounted while it is closed. */
  children: ReactNode;
};

/** Section of a form that the user opens for the rarely changed fields, for example "Advanced". */
export function Disclosure({ title, open, onOpenChange, className, children }: DisclosureProps) {
  return (
    <details
      open={open}
      onToggle={(event) => onOpenChange(event.currentTarget.open)}
      className={cn("group/disclosure", className)}
    >
      <summary className="flex w-fit cursor-pointer list-none items-center gap-1.5 rounded-xs text-sm font-medium outline-none select-none focus-visible:ring-3 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
        <ChevronRight
          className="size-4 text-muted-foreground group-open/disclosure:rotate-90 motion-safe:transition-transform motion-safe:duration-150"
          aria-hidden="true"
        />
        {title}
      </summary>
      <div className="mt-4 grid gap-4">{children}</div>
    </details>
  );
}
