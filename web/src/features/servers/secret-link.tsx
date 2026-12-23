import { Link } from "@tanstack/react-router";
import type { Server } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
import { usesOAuth } from "@/features/server-detail/sign-in";
import { neededSecret } from "./needed-secret";

/** Props of `SecretLink`. */
type SecretLinkProps = {
  /** Server that waits for a credential or a configuration value. */
  server: Server;
};

/**
 * Small button for a server that waits for a secret value: "Update secret" opens the value dialog
 * of the secret, and "Open secrets" opens the list when no single secret is known. It renders
 * nothing for another state, or when an OAuth sign-in is the fix.
 */
export function SecretLink({ server }: SecretLinkProps) {
  /** Supervisor state name. */
  const { state } = server.status;
  if (state !== "NeedsConfig" && (state !== "NeedsAuth" || usesOAuth(server))) {
    return null;
  }
  /** ID of the secret to update, when it is known. */
  const secret = neededSecret(server);
  return (
    <Button
      variant="outline"
      size="sm"
      render={
        <Link to="/settings" search={{ section: "secrets", ...(secret ? { secret } : {}) }} />
      }
    >
      {secret ? "Update secret" : "Open secrets"}
    </Button>
  );
}
