import type { ReactNode } from "react";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { BrandMark } from "@/features/shell/brand-mark";

/** Props of `AuthCard`. */
type AuthCardProps = {
  /** Page heading. */
  title: string;
  /** Form content under the heading. */
  children: ReactNode;
};

/** Centered card for the public setup and login pages, with the product mark and name above the heading. */
export function AuthCard({ title, children }: AuthCardProps) {
  return (
    <main className="grid min-h-svh place-items-center p-4">
      <Card className="w-full max-w-sm">
        <CardHeader className="gap-4">
          <div className="flex items-center gap-2.5">
            <BrandMark className="size-8" />
            <span className="text-base font-semibold tracking-[-0.015em] text-foreground">
              Signalbox
            </span>
          </div>
          <h1 className="text-lg font-semibold tracking-[-0.018em]">{title}</h1>
        </CardHeader>
        <CardContent>{children}</CardContent>
      </Card>
    </main>
  );
}
