// Contract (A6): a client sees only the tools in its profile; a call to a tool outside the profile
// fails, and the activity log records it as `denied` with the client and the exposed tool name.
// A parameter preset created on the Tools tab stores its fixed value with its JSON type, shows as
// a tool of its server in the profile editor, and its rule adds the preset tool to the preview.
// The Signalbox tools level Read of the profile editor adds the 7 read tools to the preview count,
// saves with the profile, and lets a client of the profile call `signalbox__status` (TDS 5.11).
// Defect it catches: a profile editor that saves wrong rules, a gateway that leaks tools of other
// profiles, a denied call that is allowed or not recorded, a preset form that sends a number as a
// string, a profile editor that does not list presets or writes no rule for them, or a profile
// editor that previews or saves another Signalbox tools level than the selected one.
// Why no stronger test covers it: Go tests cover profile views, presets, denial, and the Signalbox
// tools without the UI, and Vitest covers the preset form model without the API; only this test
// builds the profile, client, preset, and level through the UI and checks the result through the
// API and MCP.
import { expect, test } from "@playwright/test";
import { LIMITED, login, SERVERS } from "./data";
import { McpSession } from "./mcp";

test.describe.configure({ mode: "serial" });

/** One server as the API lists it. */
type ApiServer = { id: string; slug: string };

/** One profile as the API lists it. */
type ApiProfile = {
  id: string;
  name: string;
  rules: { kind: string; serverId?: string; toolName?: string }[];
  signalboxTools: string;
};

/** One client as the API lists it. */
type ApiClient = { id: string; name: string; profileId: string };

/** One call record as the API lists it. */
type ApiCall = { name: string; clientId: string; outcome: string };

/** One parameter preset as the API lists it. */
type ApiPreset = { toolName: string; name: string; arguments: Record<string, unknown> };

/** Name of the preset that this spec creates on the `slow` tool of the remote server. */
const PRESET = "slow_short";

/** Name of the client that calls the Signalbox tools with the Limited profile. */
const SIGNALBOX_CLIENT = "e2e-signalbox";

/** Signalbox tools of the level Read, without the `signalbox__` prefix (TDS 5.11.1). */
const READ_TOOLS = [
  "status",
  "list_servers",
  "read_server_logs",
  "search_calls",
  "list_activity",
  "list_clients",
  "list_profiles",
];

test("a client sees only its profile tools and a denied call is recorded", async ({ page }) => {
  await login(page);
  const servers = (await (await page.request.get("/api/v1/servers")).json()) as ApiServer[];
  const remote = servers.find((server) => server.slug === SERVERS.remote.slug);
  expect(remote).toBeDefined();

  // Profile "Limited": only the echo tool of the remote server.
  await page.goto("/profiles/new");
  await page.getByLabel("Name", { exact: true }).fill(LIMITED.profile);
  await page.getByTestId("profile-tool-filter").fill(SERVERS.remote.displayName);
  // The filter opens the matching server, so its tool switches show without a click on it.
  const echo = page.getByRole("switch", { name: SERVERS.remote.tool, exact: true });
  await echo.click();
  await expect(echo).toHaveAttribute("aria-checked", "true");
  await page.getByRole("button", { name: "Save profile" }).click();
  await expect(page).toHaveURL(/\/profiles\/(?!new$)[^/]+$/);

  const profiles = (await (await page.request.get("/api/v1/profiles")).json()) as ApiProfile[];
  const limited = profiles.find((profile) => profile.name === LIMITED.profile);
  expect(limited?.rules).toEqual([
    { kind: "tool", serverId: remote?.id, toolName: SERVERS.remote.tool },
  ]);

  // Client "e2e-limited" with that profile; the token comes from the token dialog.
  await page.goto("/clients");
  await page.getByRole("button", { name: "New client" }).click();
  const form = page.getByRole("dialog", { name: "New client" });
  await form.getByLabel("Name", { exact: true }).fill(LIMITED.client);
  await form.getByRole("combobox", { name: "Profile" }).click();
  await page.getByRole("option", { name: LIMITED.profile, exact: true }).click();
  await form.getByRole("button", { name: "Create client" }).click();
  const tokenDialog = page.getByRole("dialog", { name: "Client token" });
  const token = await tokenDialog.getByLabel("Token", { exact: true }).inputValue();
  expect(token).toMatch(/^sb_/);
  await tokenDialog.getByRole("button", { name: "Done" }).click();
  // The test read the token without a copy, so the dialog asks before it closes.
  await page.getByRole("alertdialog").locator('[data-variant="destroy"]').click();
  await expect(tokenDialog).toBeHidden();

  const clients = (await (await page.request.get("/api/v1/clients")).json()) as ApiClient[];
  const client = clients.find((candidate) => candidate.name === LIMITED.client);
  expect(client?.profileId).toBe(limited?.id);

  // MCP over HTTP with that token: one tool, and a call outside the profile fails.
  const session = new McpSession(new URL("/mcp", page.url()).toString(), token);
  const init = await session.initialize();
  expect(init.error).toBeUndefined();
  expect(await session.listToolNames()).toEqual([`${SERVERS.remote.slug}__echo`]);

  const allowed = await session.callTool(`${SERVERS.remote.slug}__echo`, { text: "hello" });
  expect(allowed.error).toBeUndefined();
  const deniedName = `${SERVERS.stdio.slug}__echo`;
  const denied = await session.callTool(deniedName, { text: "hello" });
  expect(denied.error !== undefined || denied.result?.isError === true).toBe(true);

  await expect
    .poll(
      async () => {
        const response = await page.request.get("/api/v1/calls?outcome=denied");
        const page1 = (await response.json()) as { items: ApiCall[] };
        return page1.items.map((call) => ({ name: call.name, clientId: call.clientId }));
      },
      { timeout: 15_000 },
    )
    .toEqual([{ name: deniedName, clientId: client?.id }]);
});

test("a preset is a tool of its server in the profile editor and in the profile preview", async ({
  page,
}) => {
  await login(page);
  const servers = (await (await page.request.get("/api/v1/servers")).json()) as ApiServer[];
  const remote = servers.find((server) => server.slug === SERVERS.remote.slug);
  const profiles = (await (await page.request.get("/api/v1/profiles")).json()) as ApiProfile[];
  const limited = profiles.find((profile) => profile.name === LIMITED.profile);
  expect(remote).toBeDefined();
  expect(limited).toBeDefined();

  // The echo fixture tool `slow` has one integer parameter `ms`; the preset fixes it.
  await page.goto(`/servers/${remote?.id}?tab=tools`);
  await page.getByTestId("expand-tool-slow").click();
  await page.getByTestId("add-preset-slow").click();
  const sheet = page.getByRole("dialog");
  await sheet.getByTestId("preset-name").fill(PRESET);
  await sheet.getByLabel("ms", { exact: true }).fill("250");
  await sheet.getByTestId("preset-save").click();
  await expect(page.getByTestId(`preset-${PRESET}`)).toBeVisible();

  const presets = (await (
    await page.request.get(`/api/v1/servers/${remote?.id}/presets`)
  ).json()) as ApiPreset[];
  expect(
    presets.map((preset) => ({
      toolName: preset.toolName,
      name: preset.name,
      arguments: preset.arguments,
    })),
  ).toEqual([{ toolName: "slow", name: PRESET, arguments: { ms: 250 } }]);

  // The profile editor lists the preset as a tool of the remote server; its switch adds a tool
  // rule, and the preview of the unsaved rules exposes the preset tool after the echo tool.
  await page.goto(`/profiles/${limited?.id}`);
  await page.getByTestId("profile-tool-filter").fill(PRESET);
  const previewed = page.waitForResponse(
    (response) =>
      response.url().endsWith(`/api/v1/profiles/${limited?.id}/preview`) &&
      (response.request().postData() ?? "").includes(PRESET),
  );
  const presetSwitch = page.getByRole("switch", { name: PRESET, exact: true });
  await presetSwitch.click();
  await expect(presetSwitch).toHaveAttribute("aria-checked", "true");
  const preview = (await (await previewed).json()) as { tools: string[] };
  expect(preview.tools).toEqual([
    `${SERVERS.remote.slug}__${SERVERS.remote.tool}`,
    `${SERVERS.remote.slug}__${PRESET}`,
  ]);
});

test("the Signalbox tools level Read adds its tools to the preview and serves them on /mcp", async ({
  page,
}) => {
  await login(page);
  const profiles = (await (await page.request.get("/api/v1/profiles")).json()) as ApiProfile[];
  const limited = profiles.find((profile) => profile.name === LIMITED.profile);
  expect(limited?.signalboxTools).toBe("off");

  // The stored Limited profile exposes the remote echo tool only; Read adds the 7 read tools.
  await page.goto(`/profiles/${limited?.id}`);
  const count = page.getByTestId("profile-tool-count");
  await expect(count).toHaveAttribute("data-count", "1");
  const previewed = page.waitForResponse(
    (response) =>
      response.url().endsWith(`/api/v1/profiles/${limited?.id}/preview`) &&
      (response.request().postData() ?? "").includes('"signalboxTools":"read"'),
  );
  // The segment of a level is the radio beside the hidden input with the level value.
  const read = page.locator('#profile-signalbox-tools [role="radio"]:has(+ input[value="read"])');
  await read.click();
  await expect(read).toBeChecked();
  const preview = (await (await previewed).json()) as { tools: string[] };
  expect(preview.tools.filter((name) => name.startsWith("signalbox__")).sort()).toEqual(
    READ_TOOLS.map((name) => `signalbox__${name}`).sort(),
  );
  await expect(count).toHaveAttribute("data-count", "8");

  const saved = page.waitForResponse(
    (response) =>
      response.url().endsWith(`/api/v1/profiles/${limited?.id}`) &&
      response.request().method() === "PUT",
  );
  await page.locator('form button[type="submit"]').click();
  expect((await saved).ok()).toBe(true);
  const stored = (await (
    await page.request.get(`/api/v1/profiles/${limited?.id}`)
  ).json()) as ApiProfile;
  expect(stored.signalboxTools).toBe("read");
  expect(stored.rules).toEqual(limited?.rules);

  // A client of its own with the Limited profile, so its call list holds only this test's call.
  const created = await page.request.post("/api/v1/clients", {
    data: { name: SIGNALBOX_CLIENT, description: "", profileId: limited?.id },
  });
  expect(created.ok()).toBe(true);
  const { id: clientId, token } = (await created.json()) as { id: string; token: string };

  const session = new McpSession(new URL("/mcp", page.url()).toString(), token);
  expect((await session.initialize()).error).toBeUndefined();
  expect(
    (await session.listToolNames()).filter((name) => name.startsWith("signalbox__")).sort(),
  ).toEqual(READ_TOOLS.map((name) => `signalbox__${name}`).sort());
  const status = await session.callTool("signalbox__status", {});
  expect(status.error).toBeUndefined();
  expect(status.result?.isError).not.toBe(true);
  // The status window defaults to 1h (TDS 5.11.4).
  expect((status.result?.structuredContent as { window?: string } | undefined)?.window).toBe("1h");

  await expect
    .poll(
      async () => {
        const response = await page.request.get(
          `/api/v1/calls?clientId=${clientId}&serverId=signalbox`,
        );
        const page1 = (await response.json()) as { items: ApiCall[] };
        return page1.items.map((call) => ({ name: call.name, outcome: call.outcome }));
      },
      { timeout: 15_000 },
    )
    .toEqual([{ name: "signalbox__status", outcome: "ok" }]);
});
