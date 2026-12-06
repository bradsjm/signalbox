// Contract: a fresh gateway sends every route to /setup; completing setup logs the admin in;
// logout ends the session and protected routes then lead to /login; login with the password works.
// Defect it catches: a broken first-run redirect, a setup that does not create a session, a
// logout that keeps the session alive, or a login form that does not authenticate.
// Why no stronger test covers it: Go tests cover the API; only a browser run proves the routes,
// the cookie, and the forms work together.
import { expect, test } from "@playwright/test";
import { ADMIN_PASSWORD } from "./data";

test.describe.configure({ mode: "serial" });

test("setup completes and logs in, logout ends the session, login works again", async ({
  page,
}) => {
  await page.goto("/");
  await expect(page).toHaveURL(/\/setup$/);

  await page.getByLabel("Admin password", { exact: true }).fill(ADMIN_PASSWORD);
  await page.getByLabel("Confirm password", { exact: true }).fill(ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Complete setup" }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole("heading", { name: "Dashboard", level: 1 })).toBeVisible();
  expect((await page.request.get("/api/v1/auth/me")).status()).toBe(200);

  await page.getByRole("button", { name: "User menu" }).click();
  await page.getByRole("menuitem", { name: "Log out" }).click();
  await expect(page).toHaveURL(/\/login$/);
  expect((await page.request.get("/api/v1/auth/me")).status()).toBe(401);

  await page.goto("/servers");
  await expect(page).toHaveURL(/\/login\?redirect=/);

  await page.getByLabel("Password", { exact: true }).fill(ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Log in" }).click();
  await expect(page).toHaveURL(/\/servers$/);
  expect((await page.request.get("/api/v1/auth/me")).status()).toBe(200);
});
