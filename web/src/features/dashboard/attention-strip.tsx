import { Link } from "@tanstack/react-router";
import { AlertTriangle, ShieldAlert } from "lucide-react";
import type { DockerStatus, Server, Settings } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";

/** Props of `AttentionStrip`. */
type AttentionStripProps = {
  /** All configured servers. */
  servers: Server[];
  /** Gateway settings for checking anonymous auth mode. */
  settings: Settings;
  /** Container runtime status, if loaded. */
  docker?: DockerStatus;
};

/**
 * Triage-first banner strip that renders only when an upstream server needs intervention,
 * Docker is disconnected, or client authentication is disabled.
 */
export function AttentionStrip({ servers, settings, docker }: AttentionStripProps) {
  /** Enabled servers currently requiring admin action. */
  const issues = servers.filter(
    (server) =>
      server.enabled &&
      (server.status.state === "Failed" ||
        server.status.state === "NeedsAuth" ||
        server.status.state === "NeedsConfig" ||
        (server.status.state === "Ready" && !server.status.healthy)),
  );
  /** True when Docker is configured but unreachable. */
  const dockerDown = Boolean(docker && docker.mode !== "none" && !docker.connected);
  /** True when `/mcp` accepts unauthenticated requests. */
  const authOff = settings.clientAuthMode === "none";

  if (issues.length === 0 && !dockerDown && !authOff) {
    return null;
  }

  return (
    <section aria-label="Needs attention" className="grid gap-2.5">
      {issues.map((server) => {
        /** True when the failure is a credential or configuration issue pointing to Secrets/Settings. */
        const needsSecret =
          server.status.state === "NeedsAuth" || server.status.state === "NeedsConfig";
        /** True when the server crashed or errored outright. */
        const failed = server.status.state === "Failed";
        return (
          <div
            key={server.id}
            className={
              failed
                ? "flex flex-wrap items-center gap-3 rounded-xl border border-[color-mix(in_oklab,var(--destructive)_32%,transparent)] bg-[color-mix(in_oklab,var(--destructive)_9%,var(--card))] px-4 py-3"
                : "flex flex-wrap items-center gap-3 rounded-xl border border-[color-mix(in_oklab,var(--warning)_32%,transparent)] bg-[color-mix(in_oklab,var(--warning)_9%,var(--card))] px-4 py-3"
            }
          >
            <span
              aria-hidden="true"
              className={
                failed
                  ? "inline-flex size-8 shrink-0 items-center justify-center rounded-sm bg-[color-mix(in_oklab,var(--destructive)_16%,transparent)] text-destructive"
                  : "inline-flex size-8 shrink-0 items-center justify-center rounded-sm bg-[color-mix(in_oklab,var(--warning)_16%,transparent)] text-warning"
              }
            >
              <AlertTriangle className="size-4" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="text-sm font-semibold text-foreground">
                {server.displayName}{" "}
                <span className="font-normal text-muted-foreground">
                  {server.status.state === "NeedsAuth"
                    ? "requires authentication"
                    : server.status.state === "NeedsConfig"
                      ? "needs configuration"
                      : server.status.state === "Failed"
                        ? "failed to start"
                        : "failed health check"}
                </span>
              </div>
              <p className="truncate text-xs text-muted-foreground">
                {server.status.reason || "Inspect server logs or settings to recover."}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {needsSecret ? (
                <Button
                  variant="outline"
                  size="sm"
                  render={<Link to="/settings" search={{ section: "secrets" }} />}
                >
                  Open secrets
                </Button>
              ) : null}
              <Button
                variant="outline"
                size="sm"
                render={
                  <Link
                    to="/servers/$serverId"
                    params={{ serverId: server.id }}
                    search={{ tab: server.spec.kind === "remote" ? "settings" : "logs" }}
                  />
                }
              >
                {server.spec.kind === "remote" ? "Inspect settings" : "View logs"}
              </Button>
            </div>
          </div>
        );
      })}

      {dockerDown ? (
        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-[color-mix(in_oklab,var(--destructive)_32%,transparent)] bg-[color-mix(in_oklab,var(--destructive)_9%,var(--card))] px-4 py-3">
          <span
            aria-hidden="true"
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-sm bg-[color-mix(in_oklab,var(--destructive)_16%,transparent)] text-destructive"
          >
            <AlertTriangle className="size-4" />
          </span>
          <div className="min-w-0 flex-1">
            <div className="text-sm font-semibold text-foreground">
              Docker daemon is not connected
            </div>
            <p className="text-xs text-muted-foreground">
              {docker?.lastError || `Configured mode ${docker?.mode} cannot reach the Docker API.`}
            </p>
          </div>
          <Button
            variant="outline"
            size="sm"
            render={<Link to="/settings" search={{ section: "docker" }} />}
          >
            Check Docker
          </Button>
        </div>
      ) : null}

      {authOff ? (
        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-[color-mix(in_oklab,var(--warning)_32%,transparent)] bg-[color-mix(in_oklab,var(--warning)_9%,var(--card))] px-4 py-3">
          <span
            aria-hidden="true"
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-sm bg-[color-mix(in_oklab,var(--warning)_16%,transparent)] text-warning"
          >
            <ShieldAlert className="size-4" />
          </span>
          <div className="min-w-0 flex-1">
            <div className="text-sm font-semibold text-foreground">
              Client authentication is disabled
            </div>
            <p className="text-xs text-muted-foreground">
              Requests to /mcp run as the Anonymous client with the Default profile.
            </p>
          </div>
          <Button
            variant="outline"
            size="sm"
            render={<Link to="/settings" search={{ section: "security" }} />}
          >
            Security settings
          </Button>
        </div>
      ) : null}
    </section>
  );
}
