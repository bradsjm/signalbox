// Contract (A5): on a local deployment, the Dashboard shows a completed call on its client-to-server
// edge within 1 s (p95). The Dashboard shows each edge with calls as a row of its Active routes
// list, whose call count carries the edge-label test ID. The Activity page lists the newest call
// without a reload, and the System events tab lists the lifecycle events of the servers.
// Defect it catches: a live stream that arrives late or not at all, an edge counter that does not
// count a finished call, an Activity feed that needs a reload, or a gateway that writes no
// lifecycle event.
// Why no stronger test covers it: Go tests cover the live state and the stream without a browser,
// and Vitest covers the reducers without a gateway; only this test measures the whole path from
// a real MCP call through the gateway and the SSE stream to the rendered edge label.
import { expect, test } from "@playwright/test";
import { LIMITED, login, SERVERS } from "./data";
import { McpSession } from "./mcp";

test.describe.configure({ mode: "serial" });

/** Number of sequential tool calls that the latency check makes. */
const CALLS = 20;

/** Limit in milliseconds for the 95th percentile of the call-to-label delay. */
const P95_LIMIT_MS = 1000;

/** Name of the client that this spec creates for its calls. */
const A5_CLIENT = "e2e-a5";

/** One client as the API lists it. */
type ApiClient = { id: string; name: string; profileId: string };

/** One server as the API lists it. */
type ApiServer = { id: string; slug: string };

/** Returns the text that an edge call count shows. */
function labelText(calls: number): string {
  return calls === 1 ? "1 call" : `${calls} calls`;
}

test("a finished call shows on its edge within one second and on the Activity page", async ({
  page,
}) => {
  await login(page);
  const servers = (await (await page.request.get("/api/v1/servers")).json()) as ApiServer[];
  const clients = (await (await page.request.get("/api/v1/clients")).json()) as ApiClient[];
  const server = servers.find((candidate) => candidate.slug === SERVERS.remote.slug);
  const limited = clients.find((candidate) => candidate.name === LIMITED.client);
  expect(server).toBeDefined();
  expect(limited).toBeDefined();

  // A client of its own, with the profile that reaches the remote echo server, so the edge count
  // starts at 0 and no call of an earlier spec can leave the 5-minute window during the loop.
  const created = await page.request.post("/api/v1/clients", {
    data: { name: A5_CLIENT, description: "", profileId: limited?.profileId },
  });
  expect(created.ok()).toBe(true);
  const { id: clientId, token } = (await created.json()) as { id: string; token: string };

  // The new client has no call yet, so its route is not in the Active routes list. The list shows
  // at most 8 routes, busiest first, and a tie goes to the newest call, so this route shows from
  // its first call while the earlier specs leave fewer than 8 routes with calls in the window.
  await page.goto("/");
  await expect(page.getByTestId("live-chip")).toHaveAttribute("data-status", "live");
  await expect(page.getByTestId(`edge-label-${clientId}-${server?.id}`)).toHaveCount(0);
  let calls = 0;

  const session = new McpSession(new URL("/mcp", page.url()).toString(), token);
  expect((await session.initialize()).error).toBeUndefined();
  const toolName = `${SERVERS.remote.slug}__echo`;

  // Each call waits for its own count on the label; the delay runs from the reply to the label.
  const delays: number[] = [];
  for (let index = 0; index < CALLS; index++) {
    const reply = await session.callTool(toolName, { text: `a5-${index}` });
    expect(reply.error).toBeUndefined();
    const repliedAt = Date.now();
    calls += 1;
    // The page polls on every animation frame and reports the time at which the label matched.
    const seen = await page.waitForFunction(
      ([testId, text]) =>
        document.querySelector(`[data-testid="${testId}"]`)?.textContent === text
          ? Date.now()
          : false,
      [`edge-label-${clientId}-${server?.id}`, labelText(calls)] as const,
      { timeout: 10_000 },
    );
    delays.push(Math.max(0, ((await seen.jsonValue()) as number) - repliedAt));
  }
  // Nearest-rank 95th percentile of 20 values: the 19th smallest.
  const p95 = [...delays].sort((a, b) => a - b)[Math.ceil(0.95 * CALLS) - 1] ?? Infinity;
  console.log(`A5 delays (ms): ${delays.join(", ")}; p95 = ${p95} ms`);
  test.info().annotations.push({ type: "A5 p95 (ms)", description: String(p95) });
  expect(p95).toBeLessThan(P95_LIMIT_MS);

  // The Activity page lists a call that finishes while it is open, with no reload.
  // The gateway stores finished calls a moment after the reply, so the page loads them from the
  // log only when all of them are stored.
  await expect
    .poll(async () => {
      const response = await page.request.get(`/api/v1/calls?clientId=${clientId}&limit=50`);
      return ((await response.json()) as { items: unknown[] }).items.length;
    })
    .toBe(CALLS);
  await page.goto(`/activity?client=${clientId}`);
  const rows = page.locator('[data-testid^="feed-row-"]');
  await expect(rows).toHaveCount(CALLS);
  await expect(page.getByTestId("live-chip")).toHaveAttribute("data-status", "live");
  const reply = await session.callTool(toolName, { text: "a5-activity" });
  expect(reply.error).toBeUndefined();
  await expect(rows).toHaveCount(CALLS + 1);

  // The System events tab lists the lifecycle events of the servers.
  await page.goto("/activity?tab=events&type=lifecycle");
  await expect(page.getByRole("row").filter({ hasText: "server.ready" }).first()).toBeVisible();
});
