import { Link } from "@tanstack/react-router";
import { AlertTriangle, ChevronRight, CircleX, ShieldAlert } from "lucide-react";
import type { ReactNode } from "react";
import type { DockerStatus, Server, Settings } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
import { usesOAuth } from "@/features/server-detail/sign-in";
import { needsAttention } from "@/lib/state-display";
import { cn } from "@/lib/utils";

/** Most server rows that the strip lists; the rest are behind a link to the Servers filter. */
const MAX_SERVER_ROWS = 3;

/** Tinted icon tile classes for each severity. */
const TILE = {
  danger:
    "bg-[color-mix(in_oklab,var(--destructive)_14%,transparent)] text-destructive border-[color-mix(in_oklab,var(--destructive)_28%,transparent)]",
  warning:
    "bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-warning border-[color-mix(in_oklab,var(--warning)_28%,transparent)]",
} as const;

/** Text after the server name that states its problem. */
const PROBLEM: Record<string, string> = {
  NeedsAuth: "requires authentication",
  NeedsConfig: "needs configuration",
  Failed: "failed",
  Ready: "failed its health check",
};

/** Props of `IssueRow`. */
type IssueRowProps = {
  /** Severity that colours the icon tile. */
  tone: keyof typeof TILE;
  /** Icon of the row. */
  icon: ReactNode;
  /** Bold subject, for example the server name. */
  subject: string;
  /** Muted text after the subject that states the problem. */
  problem?: string;
  /** Detail line, for example the reason that the gateway reported. */
  detail?: string;
  /** Buttons of the row. */
  actions: ReactNode;
};

/**
 * One row of the strip: icon tile, subject and problem, one detail line, and actions. Below `sm`
 * the actions move under the text, aligned with it.
 */
function IssueRow({ tone, icon, subject, problem, detail, actions }: IssueRowProps) {
  return (
    <li className="sb-inset-row grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-2 px-4 py-3 sm:grid-cols-[auto_minmax(0,1fr)_auto]">
      <span
        aria-hidden="true"
        className={cn(
          "inline-flex size-7 shrink-0 items-center justify-center rounded-sm border [&_svg]:size-3.5",
          TILE[tone],
        )}
      >
        {icon}
      </span>
      <div className="min-w-0">
        <p className="text-sm font-semibold text-foreground">
          {subject}
          {problem ? <span className="font-normal text-muted-foreground"> {problem}</span> : null}
        </p>
        {detail ? (
          <p className="truncate text-xs text-muted-foreground" title={detail}>
            {detail}
          </p>
        ) : null}
      </div>
      <div className="col-start-2 flex flex-wrap items-center gap-2 sm:col-start-auto">
        {actions}
      </div>
    </li>
  );
}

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
 * Triage list that renders only when something needs the admin: servers that need attention,
 * a disconnected Docker engine, or disabled client authentication. While Docker is offline, the
 * container servers count in the Docker row instead of one row each. Each failure reason shows
 * here once; the server fleet below shows only the state.
 */
export function AttentionStrip({ servers, settings, docker }: AttentionStripProps) {
  /** Enabled servers that need the admin. */
  const attention = servers.filter(needsAttention);
  /** True when Docker is configured but unreachable. */
  const dockerDown = Boolean(docker && docker.mode !== "none" && !docker.connected);
  /** Enabled container servers that cannot run while Docker is offline. */
  const dockerAffected = dockerDown
    ? servers.filter(
        (server) =>
          server.enabled &&
          server.spec.kind !== "remote" &&
          !(server.status.state === "Ready" && server.status.healthy),
      ).length
    : 0;
  /** Servers that get a row of their own; container servers move into the Docker row. */
  const serverIssues = dockerDown
    ? attention.filter((server) => server.spec.kind === "remote")
    : attention;
  /** Server rows that fit in the strip. */
  const shown = serverIssues.slice(0, MAX_SERVER_ROWS);
  /** Server rows that do not fit. */
  const hidden = serverIssues.length - shown.length;
  /** True when `/mcp` accepts unauthenticated requests. */
  const authOff = settings.clientAuthMode === "none";

  if (serverIssues.length === 0 && !dockerDown && !authOff) {
    return null;
  }

  return (
    <section aria-label="Needs attention" className="sb-inset-group">
      <ul className="m-0 list-none p-0">
        {dockerDown ? (
          <IssueRow
            tone="danger"
            icon={<CircleX />}
            subject="Docker offline"
            problem={
              dockerAffected > 0
                ? `${dockerAffected} ${dockerAffected === 1 ? "server" : "servers"} affected`
                : undefined
            }
            detail={docker?.lastError || `Mode ${docker?.mode} cannot reach the Docker API.`}
            actions={
              <Button
                variant="outline"
                size="sm"
                render={<Link to="/settings" search={{ section: "docker" }} />}
              >
                Docker settings
              </Button>
            }
          />
        ) : null}

        {shown.map((server) => {
          /** True when the fix is an OAuth sign-in, which the server Overview starts. */
          const needsSignIn = server.status.state === "NeedsAuth" && usesOAuth(server);
          /** True when the fix is a secret or a configuration value. */
          const needsSecret =
            !needsSignIn &&
            (server.status.state === "NeedsAuth" || server.status.state === "NeedsConfig");
          /** True when the server is a remote server, which has no logs. */
          const remote = server.spec.kind === "remote";
          return (
            <IssueRow
              key={server.id}
              tone={server.status.state === "Failed" ? "danger" : "warning"}
              icon={<AlertTriangle />}
              subject={server.displayName}
              problem={PROBLEM[server.status.state] ?? server.status.state}
              detail={server.status.reason || undefined}
              actions={
                <>
                  {needsSignIn ? (
                    <Button
                      variant="outline"
                      size="sm"
                      render={
                        <Link
                          to="/servers/$serverId"
                          params={{ serverId: server.id }}
                          search={{ tab: "overview" }}
                        />
                      }
                    >
                      Sign in
                    </Button>
                  ) : null}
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
                        search={{ tab: remote ? "settings" : "logs" }}
                      />
                    }
                  >
                    {remote ? "Server settings" : "View logs"}
                  </Button>
                </>
              }
            />
          );
        })}

        {hidden > 0 ? (
          <li className="sb-inset-row">
            <Link
              to="/servers"
              search={{ state: "attention" }}
              className="flex min-h-10 items-center justify-between gap-2 px-4 py-2 text-sm font-medium text-link outline-none transition-colors hover:bg-[color-mix(in_oklab,var(--foreground)_3%,transparent)] focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset"
            >
              {/* The link opens every server that needs attention, so it counts all of them. */}
              Show all {attention.length} servers that need attention
              <ChevronRight className="size-4 shrink-0" aria-hidden="true" />
            </Link>
          </li>
        ) : null}

        {authOff ? (
          <IssueRow
            tone="warning"
            icon={<ShieldAlert />}
            subject="Client authentication is off"
            detail="Requests to /mcp run as the Anonymous client with the Default profile."
            actions={
              <Button
                variant="outline"
                size="sm"
                render={<Link to="/settings" search={{ section: "security" }} />}
              >
                Security settings
              </Button>
            }
          />
        ) : null}
      </ul>
    </section>
  );
}
