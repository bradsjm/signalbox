import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { ExternalLink, LogIn } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import {
  getGetServerQueryKey,
  getListServersQueryKey,
  type Server,
  useCompleteServerSignIn,
  useGetSettings,
  useSignOutServer,
  useStartServerSignIn,
} from "@/api/gen/signalbox";
import { reportFailure, reportSubmitError } from "@/api/submit-error";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { TextField } from "@/components/form-fields";
import { RelativeTime } from "@/components/relative-time";
import { StatePill } from "@/components/state-pill";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
 * browser reaches the gateway; else the admin pastes the final address of the approval tab, and a
 * pasted address with a `code` or `error` parameter submits at once (A18). The dialog shows the
 * live server state and closes when the server is ready.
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
  /** Settings with the public URL that the callback address starts with. */
  const settings = useGetSettings();
  /** True after the gateway accepted the pasted address; the server then restarts. */
  const [completed, setCompleted] = useState(false);
  /** Form with the pasted address; a field problem shows under the field, any other failure in a toast. */
  const form = useForm({
    defaultValues: { redirectUrl: "" },
    onSubmit: async ({ value }) => {
      try {
        await complete.mutateAsync({
          id: server.id,
          data: { redirectUrl: value.redirectUrl.trim() },
        });
        setCompleted(true);
      } catch (error) {
        reportSubmitError(error, "Sign-in", form);
      }
    },
  });

  // A sign-in restarts the server, so the Ready state means the new token works.
  useEffect(() => {
    if (state === "Ready") {
      // The ID keeps a second effect run from showing a second toast.
      toast.success(`Signed in to ${server.displayName}.`, { id: `signin-${server.id}` });
      onClose();
    }
  }, [state, server.displayName, server.id, onClose]);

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
          className="inline-flex w-fit items-center gap-1.5 rounded-xs text-sm font-medium text-link outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring"
        >
          Open sign-in page
          <ExternalLink className="size-3.5" aria-hidden="true" />
        </a>
        {/* The dialog renders inside the Settings form in the React tree; FormRoot stops the submit. */}
        <FormRoot form={form} className="grid gap-5">
          <form.Field
            name="redirectUrl"
            validators={{
              onChange: ({ value }) =>
                value.trim() === ""
                  ? "Paste the full address from the browser address bar."
                  : undefined,
            }}
          >
            {(field) => (
              <TextField
                field={field}
                label="Redirect URL"
                hint={
                  settings.data ? (
                    <>
                      The address starts with{" "}
                      <span className="font-mono">{settings.data.publicURL}/oauth/callback</span>.
                    </>
                  ) : undefined
                }
                type="url"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                className="font-mono"
                // Read-only instead of disabled, so the focus stays in the field after Enter.
                readOnly={completed}
                onPaste={(event) => {
                  /** Form of the field; the paste event ends before the value changes. */
                  const element = event.currentTarget.form;
                  if (!completed && /[?&](code|error)=/.test(event.clipboardData.getData("text"))) {
                    requestAnimationFrame(() => element?.requestSubmit());
                  }
                }}
              />
            )}
          </form.Field>
          <p role="status" className="flex items-center gap-2 text-muted-foreground">
            Server state
            <StatePill state={state} healthy={healthy} />
          </p>
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <SubmitButton form={form} aria-disabled={completed}>
              Complete sign-in
            </SubmitButton>
          </DialogFooter>
        </FormRoot>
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
    /** Focus target after the dialog, recorded while Sign in is still on the page. */
    const finalFocus = returnFocusOf(document.activeElement);
    try {
      /** Start response with the authorization URL. */
      const response = await start.mutateAsync({ id: server.id });
      // A browser can block this tab after the request; the dialog then links to the page.
      window.open(response.authorizationUrl, "_blank", "noopener,noreferrer");
      setStarted({ url: response.authorizationUrl, finalFocus });
    } catch (error) {
      reportFailure(error, "Sign-in");
    }
  };

  return (
    <>
      {state === "NeedsAuth" ? (
        // A busy button keeps the focus, so closing the dialog returns it here.
        <Button
          size={size}
          busy={start.isPending}
          className="justify-self-start"
          onClick={() => void begin()}
        >
          <LogIn aria-hidden="true" />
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

  /** Deletes the stored token and reloads the server; a failure shows in the confirmation. */
  const confirmSignOut = async () => {
    await signOut.mutateAsync({ id: server.id });
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: getGetServerQueryKey(server.id) }),
      queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
    ]);
    // The reload removed Sign out, where the closed confirmation returns the focus. After the
    // next paint, a focus that fell to the body goes to the token state, which now reads "Not
    // signed in".
    requestAnimationFrame(() => {
      if (document.activeElement === document.body) {
        statusRef.current?.focus();
      }
    });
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
          className="mr-auto rounded-xs outline-none focus-visible:ring-3 focus-visible:ring-ring"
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
          <Button variant="outline" size="sm" onClick={() => setConfirming(true)}>
            Sign out
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={`Sign out of ${server.displayName}?`}
        description="Signalbox deletes the stored token and the server needs sign-in again."
        confirmLabel="Sign out"
        variant="default"
        onConfirm={confirmSignOut}
      />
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
