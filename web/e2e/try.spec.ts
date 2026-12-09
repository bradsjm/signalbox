// Contract: the Try runner on the server page calls a tool of a real upstream with the entered
// arguments and shows its result, and reads a resource and shows its contents.
// Defect it catches: a sheet that sends no or wrong arguments, a result panel that does not render
// the upstream content, or a broken route between the UI, the admin API, and the supervisor session.
// Why no stronger test covers it: Go tests cover the console operations without a browser, and
// Vitest covers the form model without the API; only this test runs the whole path.
import { expect, test } from "@playwright/test";
import { login, SERVERS } from "./data";

/** One server as the API lists it. */
type ApiServer = { id: string; slug: string };

/** Value that the echo tool returns; the test enters it, so it is test data. */
const ECHO_TEXT = "e2e-try-7c1";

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
  await page.getByTestId("try-arguments-json").fill(JSON.stringify({ text: ECHO_TEXT }));
  await page.getByTestId("try-run").click();
  await expect(page.getByTestId("try-result")).toContainText(ECHO_TEXT);
  await page.keyboard.press("Escape");

  await page.goto(`/servers/${server?.id}?tab=resources`);
  await page.getByTestId("read-resource-echo://info").click();
  // The echo fixture returns the fixed text "echo info" for this resource.
  await expect(page.getByTestId("try-result")).toContainText("echo info");
});
