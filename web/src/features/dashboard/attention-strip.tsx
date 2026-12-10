import { Link } from "@tanstack/react-router";
import { AlertTriangle, ChevronRight, CircleX, ShieldAlert } from "lucide-react";
import type { ReactNode } from "react";
import type { DockerStatus, Server, Settings } from "@/api/gen/signalbox";
import { BANNER_TITLE, bannerClass } from "@/components/banner";
import { Button } from "@/components/ui/button";
import { usesOAuth } from "@/features/server-detail/sign-in";
import { needsAttention } from "@/lib/state-display";

/** Most server rows that the strip lists; the rest are behind a link to the Servers filter. */
const MAX_SERVER_ROWS = 3;

/** Text after the server name that states its problem. */
const PROBLEM: Record<string, string> = {
  NeedsAuth: "requires authentication",
  NeedsConfig: "needs configuration",
  Failed: "failed",
  Ready: "failed its health check",
};

/** Props of `IssueRow`. */
type IssueRowProps = {
  /** Severity of the banner: `fail` for a failure, `caution` for a state that still works. */
  tone: "caution" | "fail";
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
 * One banner of the strip: icon, title with the subject and its problem, one detail line, and small
 * secondary buttons. Below `sm` the actions move under the text, aligned with it.
 */
function IssueRow({ tone, icon, subject, problem, detail, actions }: IssueRowProps) {
  return (
    <li
      className={bannerClass(
        tone,
        "grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-2 sm:grid-cols-[auto_minmax(0,1fr)_auto]",
      )}
    >
      <span aria-hidden="true" className={`inline-flex [&_svg]:size-4 ${BANNER_TITLE[tone]}`}>
        {icon}
      </span>
      <div className="min-w-0">
        <p className={`font-medium ${BANNER_TITLE[tone]}`}>
          {subject}
          {problem ? ` ${problem}` : null}
        </p>
        {detail ? (
          <p className="truncate text-ink-2" title={detail}>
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
    <section aria-label="Needs attention">
      <ul className="m-0 grid list-none gap-2 p-0">
        {dockerDown ? (
          <IssueRow
            tone="fail"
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
              tone={server.status.state === "Failed" ? "fail" : "caution"}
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
          <li>
            <Link
              to="/servers"
              search={{ state: "attention" }}
              className="inline-flex items-center gap-1 rounded-xs text-sm font-medium text-link outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring"
            >
              {/* The link opens every server that needs attention, so it counts all of them. */}
              Show all {attention.length} servers that need attention
              <ChevronRight className="size-4 shrink-0" aria-hidden="true" />
            </Link>
          </li>
        ) : null}

        {authOff ? (
          <IssueRow
            tone="caution"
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
