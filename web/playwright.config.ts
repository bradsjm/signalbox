import { defineConfig, devices } from "@playwright/test";

/**
 * Spec files in run order. Each spec needs the data of the earlier ones: setup creates the admin,
 * the leave guard spec edits a settings form without saving it, A4 creates the secret, A3 creates the servers, A6 creates the profile and client, A5 makes the
 * calls that fill the Activity page, the config spec exports and re-imports all of it, and the axe
 * spec visits all of them.
 */
const SPEC_ORDER = [
  "setup.spec.ts",
  "leave-guard.spec.ts",
  "a4-secrets.spec.ts",
  "a3-wizard.spec.ts",
  "a6-profiles.spec.ts",
  "a5-live.spec.ts",
  "try.spec.ts",
  "config.spec.ts",
  "a11y.spec.ts",
];

/**
 * Playwright configuration for the Signalbox end-to-end suite.
 * `scripts/e2e.sh` starts the gateway and sets `E2E_BASE_URL` and `E2E_REMOTE_URL`.
 */
export default defineConfig({
  /** Directory that holds the spec files. */
  testDir: "./e2e",
  /** The specs share one gateway and depend on each other's data, so they run one by one. */
  fullyParallel: false,
  /** One worker runs the tests one at a time. */
  workers: 1,
  /** No retries: a flaky test is a defect to fix, not to hide. */
  retries: 0,
  /** Reporter that prints one line per test. */
  reporter: "list",
  /** Generous per-test timeout because the wizard tests pull images and install packages. */
  timeout: 300_000,
  /** Default timeout of web-first assertions. */
  expect: { timeout: 15_000 },
  /** Shared options for every test. */
  use: {
    /** Address of the gateway under test. */
    baseURL: process.env.E2E_BASE_URL,
    /** Keeps a trace of a failed test for the first retry only. */
    trace: "on-first-retry",
    /** A click, fill, or check that cannot act within 30 s fails the test early. */
    actionTimeout: 30_000,
  },
  /**
   * One Chromium project per spec file, chained with `dependencies` so the files run in
   * `SPEC_ORDER` and a failure skips the later files. `E2E_CHROMIUM` points to a system Chromium
   * for machines where the bundled build cannot run.
   */
  projects: SPEC_ORDER.map((file, index) => ({
    name: file.replace(".spec.ts", ""),
    testMatch: file,
    ...(index > 0 ? { dependencies: [SPEC_ORDER[index - 1]?.replace(".spec.ts", "") ?? ""] } : {}),
    use: {
      ...devices["Desktop Chrome"],
      launchOptions: process.env.E2E_CHROMIUM ? { executablePath: process.env.E2E_CHROMIUM } : {},
    },
  })),
});
