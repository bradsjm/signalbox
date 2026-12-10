// Contract: an API error at `profileIds[i]` shows in the Profiles list of the add-server wizard.
// The checkbox of the i-th selected profile gets `aria-invalid` and an `aria-describedby` that
// points to the message, so the wizard can move focus to it. A selected ID that the profile list
// no longer has (a deleted profile) still renders as a checked checkbox, so the user can clear it.
// Defect: after a create failed with "unknown profile", the wizard returned to step 3 with no
// message, and a deleted profile stayed selected with no control to clear it.
// No stronger test covers it: the Go tests check the API error, and `server-form.test.ts` checks
// the form helpers, not the list that must render the error.
// The file is `.ts` because Vitest collects only `src/**/*.test.ts`, so it uses `createElement`.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { getListProfilesQueryKey, type Profile } from "@/api/gen/signalbox";
import { IdentityFields } from "./identity-fields";
import { defaultFormValues } from "./server-form";
import type { FieldErrors } from "./use-server-form";
import { useServerForm } from "./use-server-form";

/** Returns a profile of the list without rules. */
function profile(id: string, name: string): Profile {
  return {
    id,
    name,
    builtIn: false,
    description: "",
    rules: [],
    signalboxTools: "off",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  };
}

/** Wizard form with the selection and the field errors, as step 3 renders it. */
function Step3({ profileIds, errors }: { profileIds: string[]; errors: FieldErrors }) {
  const form = useServerForm({ ...defaultFormValues(), profileIds });
  return createElement(IdentityFields, { form, errors, clear: () => {} });
}

/** Renders the identity fields with the selected profile IDs and the field errors. */
function render(profileIds: string[], errors: FieldErrors): string {
  const client = new QueryClient();
  client.setQueryData(getListProfilesQueryKey(), [
    profile("p-alpha", "Alpha"),
    profile("p-beta", "Beta"),
  ]);
  return renderToStaticMarkup(
    createElement(QueryClientProvider, { client }, createElement(Step3, { profileIds, errors })),
  );
}

/** Returns the opening tag of the checkbox in the label that contains `text`. */
function checkboxOf(markup: string, text: string): string {
  const label = [...markup.matchAll(/<label\b[^>]*>(<button\b[^>]*>)[\s\S]*?<\/label>/g)].find(
    (match) => match[0].includes(text),
  );
  expect(label, `label with ${text}`).toBeDefined();
  return label?.[1] ?? "";
}

describe("IdentityFields profile errors", () => {
  it("marks the rejected selected profile and links it to the message", () => {
    // The second selected ID has no profile in the list, and the API rejected position 1.
    const markup = render(["p-alpha", "p-gone"], { "profileIds[1]": "unknown profile" });

    const gone = checkboxOf(markup, "p-gone");
    expect(gone).toContain('aria-checked="true"');
    expect(gone).toContain('aria-invalid="true"');
    const describedBy = /aria-describedby="([^"]+)"/.exec(gone)?.[1];
    expect(describedBy).toBeDefined();
    expect(markup).toMatch(new RegExp(`<p\\b[^>]*\\bid="${describedBy}"[^>]*>unknown profile</p>`));

    expect(checkboxOf(markup, "Alpha")).not.toContain('aria-invalid="true"');
    expect(checkboxOf(markup, "Beta")).not.toContain('aria-invalid="true"');
  });
});
