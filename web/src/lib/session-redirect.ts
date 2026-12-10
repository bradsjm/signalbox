import type { AnyRouter } from "@tanstack/react-router";

/**
 * Sends the app to `/login` with the current path when the session is gone. It does nothing on
 * `/login`, so the `redirect` parameter never points at the login page itself and later 401s
 * from requests that were already in flight do not navigate twice. Without a session no form can
 * save, so the redirect skips the leave dialog of a form with unsaved changes.
 */
export function redirectToLogin(router: AnyRouter): void {
  if (router.state.location.pathname !== "/login") {
    void router.navigate({
      to: "/login",
      search: { redirect: router.state.location.href },
      ignoreBlocker: true,
    });
  }
}
