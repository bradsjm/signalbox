// Contract (TDS 6.7): the main screens have no WCAG 2.2 AA axe violations in the light and the dark
// color scheme: login, Dashboard, Servers, the Servers inspector with the CPU and memory meters of
// a Ready container server, every server tab, every wizard step, Clients, every client tab,
// Profiles, the profile editor, every Settings tab, the registry credential dialog with its field
// errors, Topology (graph and table), both Activity tabs with the call details sheet, the call
// charts, and the top bar live chip in the states Live, Reconnecting, and Offline.
// Defect it catches: a missing label, heading, landmark, or accessible name, a low-contrast token,
// or a keyboard trap that axe detects on a real, populated page.
// Why no stronger test covers it: Vitest runs in Node without a browser; axe needs real layout,
// styles, and the data that the earlier specs created.
import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";
import { chooseSource, LIMITED, login, REMOTE_URL, SERVERS } from "./data";

/** Axe rule tags: WCAG 2.0, 2.1, and 2.2 levels A and AA. */
const TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

/** Color schemes that every screen is checked in. */
const SCHEMES = ["light", "dark"] as const;

/** Server detail tabs. */
const SERVER_TABS = ["overview", "tools", "prompts", "resources", "logs", "activity", "settings"];

/** Client detail tabs. */
const CLIENT_TABS = ["overview", "usage", "access", "connect", "activity", "settings"];

/** Settings tabs. */
const SETTINGS_SECTIONS = ["general", "security", "docker", "secrets", "data", "about"];

/** Waits until no loading skeleton remains, then fails the test when axe finds violations. */
async function audit(page: Page, screen: string): Promise<void> {
  await expect(page.locator('[data-slot="skeleton"]')).toHaveCount(0);
  const results = await new AxeBuilder({ page }).withTags(TAGS).analyze();
  const found = results.violations.map((violation) => ({
    screen,
    rule: violation.id,
    targets: violation.nodes.map(
      (node) => `${node.target.join(" ")} ${node.any[0]?.message ?? ""}`,
    ),
  }));
  expect.soft(found).toEqual([]);
}

/** Opens a page and waits for its level 1 heading. */
async function open(page: Page, path: string, heading: string | RegExp): Promise<void> {
  await page.goto(path);
  await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible();
}

for (const scheme of SCHEMES) {
  test.describe(`color scheme ${scheme}`, () => {
    test.beforeEach(async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme });
      // Registry lookups return no suggestions, so the audit needs no internet.
      await page.route("**/api/v1/lookup/**", (route) => route.fulfill({ json: [] }));
      // Animations off, so axe never samples a half-faded dialog or menu.
      await page.addInitScript(() => {
        document.addEventListener("DOMContentLoaded", () => {
          const style = document.createElement("style");
          style.textContent =
            "*,*::before,*::after{animation:none!important;transition:none!important}";
          document.head.append(style);
        });
      });
    });

    test("login", async ({ page }) => {
      await page.goto("/login");
      await expect(page.getByRole("button", { name: "Log in" })).toBeVisible();
      await audit(page, "login");
    });

    test("Dashboard, Servers, Clients, and Profiles lists", async ({ page }) => {
      await login(page);
      await open(page, "/", "Dashboard");
      await audit(page, "dashboard");
      await open(page, "/servers", "Servers");
      await expect(
        page.getByRole("link", { name: SERVERS.remote.displayName, exact: true }),
      ).toBeVisible();
      await audit(page, "servers");
      await open(page, "/clients", "Clients");
      await expect(page.getByRole("link", { name: LIMITED.client, exact: true })).toBeVisible();
      await audit(page, "clients");
      await open(page, "/profiles", "Profiles");
      await expect(page.getByRole("link", { name: LIMITED.profile, exact: true })).toBeVisible();
      await audit(page, "profiles");
    });

    test("Topology and Activity", async ({ page }) => {
      await login(page);
      await open(page, "/topology", "Topology");
      await audit(page, "topology graph");
      await open(page, "/topology?view=table", "Topology");
      await expect(page.getByRole("region", { name: "Topology edges" })).toBeVisible();
      await audit(page, "topology table");
      await open(page, "/activity", "Activity");
      await expect(page.locator('[data-testid^="feed-row-"]').first()).toBeVisible();
      await audit(page, "activity calls");
      await page.locator('[data-testid^="feed-row-"] button').first().click();
      await expect(page.getByRole("dialog", { name: "Call details" })).toBeVisible();
      await audit(page, "activity call details");
      await page.keyboard.press("Escape");
      await open(page, "/activity?tab=events", "Activity");
      await expect(page.locator('[data-testid^="feed-row-"]').first()).toBeVisible();
      await audit(page, "activity events");
    });

    test("top bar live chip", async ({ page }) => {
      await login(page);
      await open(page, "/", "Dashboard");
      const chip = page.getByTestId("live-chip");
      await expect(chip).toHaveAttribute("data-status", "live");
      await audit(page, "live chip live");

      // A blocked stream keeps the app reconnecting; the fake clock then passes the 30 s limit.
      await page.route("**/api/v1/live", (route) => route.abort());
      await page.clock.install();
      await open(page, "/", "Dashboard");
      await expect(chip).toHaveAttribute("data-status", "reconnecting");
      await audit(page, "live chip reconnecting");
      await page.clock.fastForward(31_000);
      await expect(chip).toHaveAttribute("data-status", "offline");
      await expect(page.getByRole("button", { name: "Reconnect live data" })).toBeVisible();
      await audit(page, "live chip offline");
    });

    test("server detail tabs", async ({ page }) => {
      await login(page);
      const servers = (await (await page.request.get("/api/v1/servers")).json()) as {
        id: string;
        slug: string;
      }[];
      const server = servers.find((candidate) => candidate.slug === SERVERS.stdio.slug);
      for (const tab of SERVER_TABS) {
        await open(page, `/servers/${server?.id}?tab=${tab}`, SERVERS.stdio.displayName);
        await expect(page.getByRole("tabpanel").first()).toBeVisible();
        await audit(page, `server ${tab}`);
      }
      // The stdio container has been Ready since the A3 spec, so the live state carries its
      // statistics; the gateway samples every 10 s, so the wait allows for a full sample pair.
      await open(page, `/servers?inspect=${server?.id}`, "Servers");
      const inspector = page.locator('aside[aria-labelledby^="inspector-title"]');
      await expect(inspector.getByRole("meter")).toHaveCount(2, { timeout: 30_000 });
      await audit(page, "servers inspector with meters");
      // The remote server has calls from the A5 spec, so its Overview shows the charts.
      const remote = servers.find((candidate) => candidate.slug === SERVERS.remote.slug);
      await open(page, `/servers/${remote?.id}`, SERVERS.remote.displayName);
      await expect(page.locator('[data-slot="chart"]').first()).toBeVisible();
      await audit(page, "server overview charts");
    });

    test("wizard steps", async ({ page }) => {
      await login(page);
      await open(page, "/servers", "Servers");
      await page.getByRole("button", { name: "Add server" }).click();
      const dialog = page.getByRole("dialog", { name: "Add server" });
      await expect(dialog).toBeVisible();
      await audit(page, "wizard source");

      await chooseSource(dialog, /^Docker image \(HTTP\)/);
      await expect(dialog.getByLabel("Image", { exact: true })).toBeVisible();
      await audit(page, "wizard configuration container");
      await dialog.getByRole("button", { name: "Back" }).click();

      await chooseSource(dialog, /^Remote server/);
      await dialog.getByLabel("URL", { exact: true }).fill(REMOTE_URL);
      await audit(page, "wizard configuration remote");
      await dialog.getByRole("button", { name: "Next" }).click();
      await dialog.getByLabel("Tool prefix", { exact: true }).fill("e2e-axe");
      await audit(page, "wizard identity");
      await dialog.getByRole("button", { name: "Next" }).click();
      await expect(
        dialog.getByRole("list", { name: "Discovered tools" }).getByText("echo", { exact: true }),
      ).toBeVisible();
      await audit(page, "wizard test");
      await dialog.getByRole("button", { name: "Cancel" }).click();
      // Past step 1 the wizard asks before it discards the entered values.
      await page.getByRole("alertdialog").getByRole("button", { name: "Discard" }).click();
      await expect(dialog).toBeHidden();
    });

    test("client detail tabs", async ({ page }) => {
      await login(page);
      const clients = (await (await page.request.get("/api/v1/clients")).json()) as {
        id: string;
        name: string;
      }[];
      const client = clients.find((candidate) => candidate.name === LIMITED.client);
      for (const tab of CLIENT_TABS) {
        await open(page, `/clients/${client?.id}?tab=${tab}`, LIMITED.client);
        await expect(page.getByRole("tabpanel").first()).toBeVisible();
        await audit(page, `client ${tab}`);
      }
      await open(page, `/clients/${client?.id}?tab=usage`, LIMITED.client);
      await expect(page.locator('[data-slot="chart"]').first()).toBeVisible();
      await audit(page, "client usage charts");
    });

    test("profile editor", async ({ page }) => {
      await login(page);
      const profiles = (await (await page.request.get("/api/v1/profiles")).json()) as {
        id: string;
        name: string;
      }[];
      const profile = profiles.find((candidate) => candidate.name === LIMITED.profile);
      await open(page, `/profiles/${profile?.id}`, LIMITED.profile);
      await expect(page.getByRole("list", { name: "Servers and tools" })).toBeVisible();
      await audit(page, "profile editor");
    });

    test("settings tabs", async ({ page }) => {
      await login(page);
      for (const section of SETTINGS_SECTIONS) {
        await open(page, `/settings?section=${section}`, "Settings");
        await expect(page.getByRole("tabpanel").first()).toBeVisible();
        await audit(page, `settings ${section}`);
      }
      // The registry credential dialog, submitted empty so that every field shows its error.
      await open(page, "/settings?section=docker", "Settings");
      await page.getByTestId("add-registry-credential").click();
      const dialog = page.getByRole("dialog");
      await dialog.locator('button[type="submit"]').click();
      await expect(dialog.locator('[aria-invalid="true"]')).toHaveCount(3);
      await audit(page, "settings docker registry dialog");
      await page.keyboard.press("Escape");
      await expect(dialog).toBeHidden();
    });
  });
}
