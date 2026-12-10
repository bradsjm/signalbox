// Contract (A6): a client sees only the tools in its profile; a call to a tool outside the profile
// fails, and the activity log records it as `denied` with the client and the exposed tool name.
// A parameter preset created on the Tools tab stores its fixed value with its JSON type, shows as
// a tool of its server in the profile editor, and its rule adds the preset tool to the preview.
// Defect it catches: a profile editor that saves wrong rules, a gateway that leaks tools of other
// profiles, a denied call that is allowed or not recorded, a preset form that sends a number as a
// string, or a profile editor that does not list presets or writes no rule for them.
// Why no stronger test covers it: Go tests cover profile views, presets, and denial without the UI,
// and Vitest covers the preset form model without the API; only this test builds the profile,
// client, and preset through the UI and checks the result through the API and MCP.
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
};

/** One client as the API lists it. */
type ApiClient = { id: string; name: string; profileId: string };

/** One call record as the API lists it. */
type ApiCall = { name: string; clientId: string; outcome: string };

/** One parameter preset as the API lists it. */
type ApiPreset = { toolName: string; name: string; arguments: Record<string, unknown> };

/** Name of the preset that this spec creates on the `slow` tool of the remote server. */
const PRESET = "slow_short";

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
