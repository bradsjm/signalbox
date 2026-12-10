import { useQueryClient } from "@tanstack/react-query";
import { ExternalLink, Loader, LogIn } from "lucide-react";
import { type FormEvent, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import {
  getGetServerQueryKey,
  getListServersQueryKey,
  type Server,
  useCompleteServerSignIn,
  useSignOutServer,
  useStartServerSignIn,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import { FieldShell } from "@/components/field-shell";
import { RelativeTime } from "@/components/relative-time";
import { StatePill } from "@/components/state-pill";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { returnFocusOf } from "@/lib/return-focus";
import { useLive } from "@/live/live-store";

/** Returns true when a server signs in to its upstream with OAuth (TDS 5.3.6). */
export function usesOAuth(server: Pick<Server, "spec">): boolean {
  return server.spec.remote?.auth.type === "oauth";
}

/**
 * Returns the state and health of a server from the live stream, or from the server record before
 * live data for the server arrives. The live stream reports a state change before the record
 * reloads.
 */
function useServerState(server: Server): { state: string; healthy: boolean } {
  /** Live state name of the server, if the stream has it. */
  const state = useLive((live) => live.servers[server.id]?.state);
  /** Live health flag of the server, if the stream has it. */
  const healthy = useLive((live) => live.servers[server.id]?.healthy);
  return { state: state ?? server.status.state, healthy: healthy ?? server.status.healthy };
}

/** Props of `CompleteSignInDialog`. */
type CompleteSignInDialogProps = {
  /** OAuth server that signs in. */
  server: Server;
  /** Authorization URL that the sign-in opened in a new tab. */
  authorizationUrl: string;
  /** Closes the dialog. */
  onClose: () => void;
  /** Focus target after the dialog closes; Sign in leaves the page once the server is ready. */
  finalFocus: () => HTMLElement | true;
};

/**
 * Dialog that waits for a started sign-in. The callback route completes the sign-in when the
 * browser reaches the gateway; else the admin pastes the final address of the approval tab. The
 * dialog shows the live server state and closes when the server is ready.
 */
function CompleteSignInDialog({
  server,
  authorizationUrl,
  onClose,
  finalFocus,
}: CompleteSignInDialogProps) {
  /** Live state and health of the server. */
  const { state, healthy } = useServerState(server);
  /** Mutation that completes the sign-in with the pasted address. */
  const complete = useCompleteServerSignIn();
  /** Pasted redirect URL. */
  const [redirectUrl, setRedirectUrl] = useState("");
  /** Error message of the redirect URL field. */
  const [error, setError] = useState<string>();
  /** True after the gateway accepted the pasted address; the server then restarts. */
  const [completed, setCompleted] = useState(false);

  // A sign-in restarts the server, so the Ready state means the new token works.
  useEffect(() => {
    if (state === "Ready") {
      // The ID keeps a second effect run from showing a second toast.
      toast.success(`Signed in to ${server.displayName}.`, { id: `signin-${server.id}` });
      onClose();
    }
  }, [state, server.displayName, server.id, onClose]);

  /** Sends the pasted address; a field problem shows under the field, any other failure in a toast. */
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // The dialog renders inside the Settings form in the React tree, so the submit stops here.
    event.stopPropagation();
    if (complete.isPending || completed) {
      return;
    }
    /** Address without surrounding space. */
    const address = redirectUrl.trim();
    if (address === "") {
      setError("Paste the full address from the browser address bar.");
      return;
    }
    try {
      await complete.mutateAsync({ id: server.id, data: { redirectUrl: address } });
      setCompleted(true);
    } catch (err) {
      reportSubmitError(err, "Sign-in", (fields) => setError(fields.redirectUrl), ["redirectUrl"]);
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent finalFocus={finalFocus}>
        <DialogHeader>
          <DialogTitle>Complete sign-in</DialogTitle>
          <DialogDescription>
            Approve access in the new tab. If the tab ends on an error page, paste its address.
          </DialogDescription>
        </DialogHeader>
        <a
          href={authorizationUrl}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex w-fit items-center gap-1.5 rounded-xs text-sm font-medium text-link outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/45"
        >
          Open sign-in page
          <ExternalLink className="size-3.5" aria-hidden="true" />
        </a>
        <form noValidate className="grid gap-5" onSubmit={(event) => void submit(event)}>
          <FieldShell id="signin-redirect-url" label="Redirect URL" error={error}>
            {(props) => (
              <Input
                {...props}
                type="url"
                name="redirectUrl"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                className="font-mono"
                // Read-only instead of disabled, so the focus stays in the field after Enter.
                readOnly={completed}
                value={redirectUrl}
                onChange={(event) => {
                  setError(undefined);
                  setRedirectUrl(event.target.value);
                }}
              />
            )}
          </FieldShell>
          <p role="status" className="flex items-center gap-2 text-muted-foreground">
            Server state
            <StatePill state={state} healthy={healthy} />
          </p>
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              Cancel
            </Button>
            {/* aria-disabled keeps the focus on the button; disabled would drop it. */}
            <Button
              type="submit"
              aria-disabled={complete.isPending || completed}
              className="aria-disabled:cursor-default aria-disabled:opacity-50"
            >
              Submit
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Props of `SignInAction`. */
type SignInActionProps = {
  /** OAuth server that the action signs in. */
  server: Server;
  /** Button size; the inspector uses the small size. */
  size?: "sm" | "default";
};

/**
 * "Sign in" button of an OAuth server in `NeedsAuth`, and the "Complete sign-in" dialog. The
 * button starts the sign-in and opens the authorization URL in a new tab. Render it for every
 * OAuth server, not only in `NeedsAuth`, so the dialog stays open while the server restarts.
 */
export function SignInAction({ server, size = "default" }: SignInActionProps) {
  /** Live state of the server. */
  const { state } = useServerState(server);
  /** Mutation that starts the sign-in. */
  const start = useStartServerSignIn();
  /** Started sign-in: its authorization URL and the focus target after its dialog; the dialog is open while it is set. */
  const [started, setStarted] = useState<{
    /** Authorization URL that the sign-in opened. */
    url: string;
    /** Focus target after the dialog closes. */
    finalFocus: () => HTMLElement | true;
  }>();

  /** Starts the sign-in, opens the approval tab, and opens the dialog. */
  const begin = async () => {
    if (start.isPending) {
      return;
    }
    /** Focus target after the dialog, recorded while Sign in is still on the page. */
    const finalFocus = returnFocusOf(document.activeElement);
    try {
      /** Start response with the authorization URL. */
      const response = await start.mutateAsync({ id: server.id });
      // A browser can block this tab after the request; the dialog then links to the page.
      window.open(response.authorizationUrl, "_blank", "noopener,noreferrer");
      setStarted({ url: response.authorizationUrl, finalFocus });
    } catch (error) {
      toast.error(`Sign-in failed. ${error instanceof Error ? error.message : String(error)}`);
    }
  };

  return (
    <>
      {state === "NeedsAuth" ? (
        // aria-disabled keeps the focus on the button, so closing the dialog returns it here.
        <Button
          size={size}
          aria-disabled={start.isPending}
          className="justify-self-start aria-disabled:cursor-default aria-disabled:opacity-50"
          onClick={() => void begin()}
        >
          {start.isPending ? (
            <Loader className="motion-safe:animate-spin" aria-hidden="true" />
          ) : (
            <LogIn aria-hidden="true" />
          )}
          Sign in
        </Button>
      ) : null}
      {started ? (
        <CompleteSignInDialog
          server={server}
          authorizationUrl={started.url}
          onClose={() => setStarted(undefined)}
          finalFocus={started.finalFocus}
        />
      ) : null}
    </>
  );
}

/** Props of `SignInSection`. */
type SignInSectionProps = {
  /** Stored OAuth server. */
  server: Server;
};

/**
 * Sign-in section of the server Settings tab: the stored token state, "Sign in" while the server
 * needs it, and "Sign out" with a confirmation while a token is stored.
 */
export function SignInSection({ server }: SignInSectionProps) {
  /** Query client that reloads the server after the sign-out. */
  const queryClient = useQueryClient();
  /** Mutation that deletes the stored token. */
  const signOut = useSignOutServer();
  /** True while the sign-out confirmation is open. */
  const [confirming, setConfirming] = useState(false);
  /** Token state text; it takes the focus after a sign-out, because Sign out leaves the page. */
  const statusRef = useRef<HTMLParagraphElement>(null);
  /** Stored token state; the gateway sets it for OAuth servers. */
  const oauth = server.status.oauth;

  /** Deletes the stored token and reloads the server; a failure shows a toast. */
  const confirmSignOut = async () => {
    try {
      await signOut.mutateAsync({ id: server.id });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: getGetServerQueryKey(server.id) }),
        queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
      ]);
      // The confirmation closed before the sign-out, so its focus went back to Sign out, which
      // the reload removed. After the next paint, a focus that fell to the body goes to the token
      // state, which now reads "Not signed in".
      requestAnimationFrame(() => {
        if (document.activeElement === document.body) {
          statusRef.current?.focus();
        }
      });
    } catch (error) {
      toast.error(`Sign-out failed. ${error instanceof Error ? error.message : String(error)}`);
    }
  };

  return (
    <section className="grid gap-4" aria-labelledby="settings-signin-heading">
      <h2 id="settings-signin-heading" className="sb-heading">
        Sign-in
      </h2>
      <div className="sb-inset-group flex flex-wrap items-center gap-3 px-4 py-2.5">
        <p
          ref={statusRef}
          tabIndex={-1}
          className="mr-auto rounded-xs outline-none focus-visible:ring-3 focus-visible:ring-ring/45"
        >
          {oauth?.signedIn ? (
            <>
              Signed in
              {oauth.updatedAt ? (
                <>
                  {" "}
                  <RelativeTime iso={oauth.updatedAt} />
                </>
              ) : null}
            </>
          ) : (
            <span className="text-muted-foreground">Not signed in</span>
          )}
        </p>
        <SignInAction server={server} size="sm" />
        {oauth?.signedIn ? (
          <Button
            variant="outline"
            size="sm"
            disabled={signOut.isPending}
            onClick={() => setConfirming(true)}
          >
            Sign out
          </Button>
        ) : null}
      </div>
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Sign out of {server.displayName}?</AlertDialogTitle>
            <AlertDialogDescription>
              Signalbox deletes the stored token and the server needs sign-in again.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void confirmSignOut()}>Sign out</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

/** Search parameters that `/oauth/callback` adds to a Servers page after a sign-in (TDS 5.3.6). */
export type SignInSearch = {
  /** Outcome of the sign-in. */
  signin?: "ok" | "error";
  /** Short failure text of the gateway. */
  message?: string;
};

/**
 * Shows the outcome of a finished sign-in from the search parameters as a toast, then calls
 * `clear`, which removes the parameters from the URL. An error without a message comes from an
 * unknown or expired sign-in.
 */
export function useSignInResult({ signin, message }: SignInSearch, clear: () => void): void {
  useEffect(() => {
    if (!signin) {
      return;
    }
    if (signin === "ok") {
      // The ID keeps a second effect run from showing a second toast.
      toast.success("Sign-in complete.", { id: "signin-result" });
    } else {
      toast.error(
        message
          ? `Sign-in failed. ${message}`
          : "The sign-in expired or is unknown. Start the sign-in again.",
        { id: "signin-result" },
      );
    }
    clear();
  }, [signin, message, clear]);
}
