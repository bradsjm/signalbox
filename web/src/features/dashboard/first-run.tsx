import { Link } from "@tanstack/react-router";
import { CircleCheck } from "lucide-react";
import type { ReactElement } from "react";
import type { Client, Server } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

/** One step of the first run. */
type Step = {
  /** Title of the step. */
  title: string;
  /** Effect of the step, or how it completes; it shows while the step is open. */
  hint: string;
  /** True when the step is complete. */
  done: boolean;
  /** Button text and link of the step. */
  action: { label: string; link: ReactElement };
};

/** Props of `FirstRun`. */
type FirstRunProps = {
  /** All servers. */
  servers: Server[];
  /** Clients that the UI shows; the anonymous client counts when authentication is off. */
  clients: Client[];
  /** True after a client sent a request. */
  connected: boolean;
};

/** Returns true when a server, a client, and a first request exist, so the dashboard has data. */
export function firstRunDone({ servers, clients, connected }: FirstRunProps): boolean {
  return servers.length > 0 && clients.length > 0 && connected;
}

/**
 * First-run steps in order: add a server, create a client, connect the client. Only the first open
 * step has a button, so the next action is clear.
 */
export function FirstRun({ servers, clients, connected }: FirstRunProps) {
  /** Newest client, whose setup snippets the last step opens. */
  const newest = clients.toSorted((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))[0];
  /** Steps in order. */
  const steps: Step[] = [
    {
      title: "Add a server",
      hint: "Signalbox exposes the tools of the server to your clients.",
      done: servers.length > 0,
      action: { label: "Add server", link: <Link to="/servers" search={{ add: true }} /> },
    },
    {
      title: "Create a client",
      hint: "Each client has a token and a profile that selects its tools.",
      done: clients.length > 0,
      action: { label: "New client", link: <Link to="/clients" search={{ add: true }} /> },
    },
    {
      title: "Connect your client",
      hint: "Completes when the client sends a request.",
      done: connected,
      action: {
        label: "Setup snippets",
        link: newest ? (
          <Link
            to="/clients/$clientId"
            params={{ clientId: newest.id }}
            search={{ tab: "connect" }}
          />
        ) : (
          <Link to="/clients" />
        ),
      },
    },
  ];
  /** Position of the first open step. */
  const current = steps.findIndex((step) => !step.done);
  return (
    <section aria-labelledby="onboarding-heading" className="grid max-w-2xl gap-2.5">
      <h2 id="onboarding-heading" className="sb-heading text-foreground">
        Get started
      </h2>
      <ol className="sb-inset-group m-0 list-none p-0">
        {steps.map((step, index) => (
          <li
            key={step.title}
            aria-current={index === current ? "step" : undefined}
            className="sb-inset-row flex min-h-14 flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3"
          >
            {step.done ? (
              <CircleCheck className="size-5 shrink-0 text-success" aria-hidden="true" />
            ) : (
              <span
                aria-hidden="true"
                className={cn(
                  "inline-flex size-5 shrink-0 items-center justify-center rounded-full border text-2xs font-semibold tabular-nums",
                  index === current
                    ? "border-selection text-link"
                    : "border-input text-muted-foreground",
                )}
              >
                {index + 1}
              </span>
            )}
            <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
              <span className={cn("font-medium", index > current && "text-muted-foreground")}>
                {step.title}
              </span>
              {step.done ? null : (
                <span className="text-xs text-muted-foreground">{step.hint}</span>
              )}
            </div>
            {step.done ? (
              <span className="text-xs font-medium text-success">Done</span>
            ) : index === current ? (
              <Button render={step.action.link}>{step.action.label}</Button>
            ) : null}
          </li>
        ))}
      </ol>
    </section>
  );
}
