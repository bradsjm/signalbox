import type { ReactNode } from "react";
import { Card, CardContent, CardHeader } from "@/components/ui/card";

/** Props of `AuthCard`. */
type AuthCardProps = {
  /** Page heading. */
  title: string;
  /** Form content under the heading. */
  children: ReactNode;
};

/** Centered card for the public setup and login pages. */
export function AuthCard({ title, children }: AuthCardProps) {
  return (
    <main className="grid min-h-svh place-items-center p-4">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <h1 className="text-lg font-semibold">{title}</h1>
        </CardHeader>
        <CardContent>{children}</CardContent>
      </Card>
    </main>
  );
}
