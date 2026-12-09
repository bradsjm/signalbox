import { Link } from "@tanstack/react-router";
import { ArrowLeft, MoreHorizontal } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";

/** List pages that a detail page returns to. */
type BackTarget = "/servers" | "/clients" | "/profiles";

/** Props of `DetailHeader`. */
type DetailHeaderProps = {
  /** List page of the back link. */
  backTo: BackTarget;
  /** Text of the back link, the name of the list page, for example "Servers". */
  backLabel: string;
  /** Optional icon in front of the title. */
  icon?: ReactNode;
  /** Page title, the name of the item. */
  title: ReactNode;
  /** Optional monospace line under the title, for example the slug. */
  subtitle?: ReactNode;
  /** Optional status beside the title, for example a `StatePill` or presence dot. */
  status?: ReactNode;
  /** Primary actions as buttons, for example Stop and Restart. */
  actions?: ReactNode;
  /** `DropdownMenuItem`s of the overflow menu; destructive items such as Delete belong here. */
  menu?: ReactNode;
  /** Accessible label of the overflow menu button, for example "More actions for Weather". */
  menuLabel?: string;
};

/**
 * Header of every detail page (server, client, profile): back link, icon, title, status,
 * subtitle, primary actions, and an overflow menu. Delete sits in the menu, so it is never one
 * click away beside routine actions.
 */
export function DetailHeader({
  backTo,
  backLabel,
  icon,
  title,
  subtitle,
  status,
  actions,
  menu,
  menuLabel = "More actions",
}: DetailHeaderProps) {
  return (
    <header className="grid gap-3">
      <Link
        to={backTo}
        className="inline-flex w-fit items-center gap-1 rounded-xs text-sm text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/45"
      >
        <ArrowLeft className="size-4" aria-hidden="true" />
        {backLabel}
      </Link>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {icon ? <span className="flex size-6 items-center justify-center">{icon}</span> : null}
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <h1 className="sb-title max-w-full truncate">{title}</h1>
            {status}
          </div>
          {subtitle ? (
            <div className="truncate font-mono text-xs text-muted-foreground">{subtitle}</div>
          ) : null}
        </div>
        {actions || menu ? (
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {actions}
            {menu ? (
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={<Button variant="outline" size="icon" aria-label={menuLabel} />}
                >
                  <MoreHorizontal aria-hidden="true" />
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">{menu}</DropdownMenuContent>
              </DropdownMenu>
            ) : null}
          </div>
        ) : null}
      </div>
    </header>
  );
}

/** Loading placeholder with the shape of a detail header and a tab row, so the page does not jump. */
export function DetailHeaderSkeleton() {
  return (
    <div className="grid gap-3" aria-busy="true">
      <Skeleton className="h-4 w-20" />
      <div className="flex items-center gap-3">
        <Skeleton className="size-6 rounded-full" />
        <div className="grid gap-1.5">
          <Skeleton className="h-6 w-48" />
          <Skeleton className="h-3 w-28" />
        </div>
      </div>
      <Skeleton className="h-9 w-full max-w-lg" />
      <Skeleton className="h-48 w-full" />
    </div>
  );
}
