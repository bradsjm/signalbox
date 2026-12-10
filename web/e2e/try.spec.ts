// Contract: the Try runner on the server page calls a tool of a real upstream with the entered
// arguments and shows its result, and reads a resource and shows its contents. A Run with an invalid
// value marks the field and moves focus to it, the fix clears the error at once, and Run keeps the
// focus while the call runs and after it ends.
// Defect it catches: a sheet that sends no or wrong arguments, a result panel that does not render
// the upstream content, a broken route between the UI, the admin API, and the supervisor session,
// an error that stays after the fix, or a Run button that drops the focus to the page.
// Why no stronger test covers it: Go tests cover the console operations without a browser, and
// Vitest covers the form model without the API, the DOM, and the focus; only this test runs the
// whole path.
// Contract: with payload capture turned on in Settings, Data, a tool call through /mcp stores its
// arguments and result, and the call details drawer on the Activity page shows both.
// Defect it catches: a switch that does not save the setting, a gateway that stores no payload, or
// a drawer that does not fetch the record or renders the wrong part.
// Why no stronger test covers it: Go tests cover capture and the API without a browser, and Vitest
// covers the payload view model without the API; only this test runs the whole path. The Try
// runner records no call, so the call goes through /mcp.
import { expect, test } from "@playwright/test";
import { LIMITED, login, SERVERS } from "./data";
import { McpSession } from "./mcp";

/** One server as the API lists it. */
type ApiServer = { id: string; slug: string };

/** One client as the API lists it. */
type ApiClient = { id: string; name: string; profileId: string };

/** Value that the echo tool returns; the test enters it, so it is test data. */
const ECHO_TEXT = "e2e-try-7c1";

/** Argument of the captured call; the echo tool returns it, so the result holds it too. */
const PAYLOAD_TEXT = "e2e-payload-4d2";

/** Name of the client that the payload test creates for its call. */
const PAYLOAD_CLIENT = "e2e-payload";

test("the Try runner calls a tool and reads a resource of the remote echo server", async ({
  page,
}) => {
  await login(page);
  const servers = (await (await page.request.get("/api/v1/servers")).json()) as ApiServer[];
  const server = servers.find((candidate) => candidate.slug === SERVERS.remote.slug);
  expect(server).toBeDefined();

  await page.goto(`/servers/${server?.id}?tab=tools`);
  await page.getByTestId("try-tool-echo").click();
  // The echo schema declares no properties, so the sheet shows one JSON field for all arguments.
  const sheet = page.getByRole("dialog");
  const json = sheet.getByRole("textbox");
  const run = sheet.getByTestId("try-run");
  await json.fill("{bad");
  await run.click();
  await expect(json).toHaveAttribute("aria-invalid", "true");
  await expect(json).toBeFocused();
  await json.fill(JSON.stringify({ text: ECHO_TEXT }));
  await expect(json).toHaveAttribute("aria-invalid", "false");
  await run.click();
  await expect(page.getByTestId("try-result")).toContainText(ECHO_TEXT);
  await expect(run).toBeFocused();
  await page.keyboard.press("Escape");

  await page.goto(`/servers/${server?.id}?tab=resources`);
  await page.getByTestId("read-resource-echo://info").click();
  // The echo fixture returns the fixed text "echo info" for this resource.
  await expect(page.getByTestId("try-result")).toContainText("echo info");
});

test("payload capture stores the arguments and result of a call and the drawer shows them", async ({
  page,
}) => {
  await login(page);
  const clients = (await (await page.request.get("/api/v1/clients")).json()) as ApiClient[];
  const limited = clients.find((candidate) => candidate.name === LIMITED.client);
  expect(limited).toBeDefined();

  await page.goto("/settings?section=data");
  const capture = page.getByTestId("payload-capture");
  await expect(capture).toHaveAttribute("aria-checked", "false");
  await capture.click();
  await expect(capture).toHaveAttribute("aria-checked", "true");
  const saved = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/v1/settings" &&
      response.request().method() === "PATCH",
  );
  await page.locator("form").filter({ has: capture }).locator('button[type="submit"]').click();
  expect((await saved).ok()).toBe(true);

  try {
    // A client of its own, so the Activity filter lists only the call of this test.
    const created = await page.request.post("/api/v1/clients", {
      data: { name: PAYLOAD_CLIENT, description: "", profileId: limited?.profileId },
    });
    expect(created.ok()).toBe(true);
    const { id: clientId, token } = (await created.json()) as { id: string; token: string };
    const session = new McpSession(new URL("/mcp", page.url()).toString(), token);
    expect((await session.initialize()).error).toBeUndefined();
    const reply = await session.callTool(`${SERVERS.remote.slug}__echo`, { text: PAYLOAD_TEXT });
    expect(reply.error).toBeUndefined();

    // The gateway stores finished calls a moment after the reply, so the page opens the call
    // only after the list returns it with its payload flag.
    await expect
      .poll(async () => {
        const response = await page.request.get(`/api/v1/calls?clientId=${clientId}&limit=50`);
        const body = (await response.json()) as { items: { hasPayload: boolean }[] | null };
        return body.items?.map((item) => item.hasPayload) ?? [];
      })
      .toEqual([true]);
    await page.goto(`/activity?client=${clientId}`);
    await page.locator('[data-testid^="feed-row-"] button').click();
    await expect(page.getByTestId("call-payload-arguments")).toContainText(PAYLOAD_TEXT);
    await expect(page.getByTestId("call-payload-result")).toContainText(PAYLOAD_TEXT);
  } finally {
    // Later specs run with the default setting.
    const restored = await page.request.patch("/api/v1/settings", {
      data: { payloadCapture: false },
    });
    expect(restored.ok()).toBe(true);
  }
});
