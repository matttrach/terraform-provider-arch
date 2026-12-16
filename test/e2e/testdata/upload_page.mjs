/**
 * Copyright matttrach 2026
 */

// Drives the bird_photography upload page in headless Chromium the way a photographer does, and
// prints the key of the uploaded JPEG and the requests the page made as JSON:
// { "key": "uploads/...", "requests": ["POST https://...", ...] }.
//
//   node upload_page.mjs <upload page URL> <username> <password> <jpeg path> <png path>
//
// It signs in with a wrong password first, then the right one, drops the PNG on the drop zone,
// which the page must refuse without asking the upload signer, and then picks the JPEG, which it
// must upload. Every request must go to the site, Cognito in AWS_REGION, the upload signer or
// the bucket the signer names, and succeed, except the wrong password's challenge response. On
// failure it saves a screenshot and a Playwright trace under $RUNNER_TEMP/playwright (or the
// system's temporary directory) and exits 1.

// The function passed to page.evaluateHandle runs in the page, with the browser's globals.
/* global atob, DataTransfer, File */
// cspell:ignore requestfailed
import { mkdirSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { chromium } from "playwright";

const [pageURL, username, password, jpegPath, pngPath] = process.argv.slice(2);
if (!pageURL || !username || !password || !jpegPath || !pngPath) {
  console.error(
    "usage: node upload_page.mjs <upload page URL> <username> <password> <jpeg path> <png path>",
  );
  process.exit(2);
}
const region = process.env.AWS_REGION;
if (!region) {
  console.error("AWS_REGION must be set");
  process.exit(2);
}
const outDir = join(process.env.RUNNER_TEMP || tmpdir(), "playwright");
const timeout = 60_000;
const siteHost = new URL(pageURL).host;
const cognitoHost = `cognito-idp.${region}.amazonaws.com`;

const browser = await chromium.launch();
const context = await browser.newContext();
await context.tracing.start({ screenshots: true, snapshots: true });
const page = await context.newPage();
page.setDefaultTimeout(timeout);

// What the page did, checked at the end. refusals are the Cognito calls that answered 400,
// which only the wrong password's RespondToAuthChallenge may.
const problems = [];
const requests = [];
const refusals = [];
const pending = [];
let signerHost = "";
let bucketHost = "";

page.on("pageerror", (err) => problems.push(`uncaught error: ${err.message}`));
// A response that failed is checked below, from the response itself.
page.on("console", (msg) => {
  if (
    msg.type() === "error" &&
    !msg.text().startsWith("Failed to load resource")
  ) {
    problems.push(`console error: ${msg.text()}`);
  }
});
page.on("request", (req) => {
  const url = new URL(req.url());
  if (url.protocol === "http:" || url.protocol === "https:") {
    requests.push(`${req.method()} ${url.origin}${url.pathname}`);
  }
});
page.on("requestfailed", (req) => {
  problems.push(
    `request failed: ${req.method()} ${req.url()}: ${req.failure()?.errorText}`,
  );
});
page.on("response", (resp) => {
  const url = new URL(resp.url());
  const req = resp.request();
  // The browser asks for a favicon, which the site doesn't have.
  if (url.host === siteHost && url.pathname === "/favicon.ico") {
    return;
  }
  if (url.host === cognitoHost && resp.status() === 400) {
    refusals.push(req.headers()["x-amz-target"] ?? "");
  } else if (resp.status() >= 400) {
    problems.push(`${req.method()} ${resp.url()} answered ${resp.status()}`);
  }
  // The signer answers the presigned POST form, whose URL is the originals bucket's.
  if (url.host === signerHost && req.method() === "POST" && resp.ok()) {
    pending.push(
      resp.json().then(
        (form) => {
          bucketHost = new URL(form.url).host;
        },
        (err) => problems.push(`the signer's answer isn't JSON: ${err}`),
      ),
    );
  }
});

// fail saves what the page looked like and its trace, and exits.
async function fail(message) {
  console.error(message);
  for (const problem of problems) {
    console.error(problem);
  }
  try {
    mkdirSync(outDir, { recursive: true });
    await page.screenshot({
      path: join(outDir, "upload-page.png"),
      fullPage: true,
    });
    await context.tracing.stop({ path: join(outDir, "upload-page-trace.zip") });
    console.error(`saved a screenshot and a trace in ${outDir}`);
  } catch (err) {
    console.error(`could not save the screenshot and trace: ${err}`);
  }
  await browser.close();
  process.exit(1);
}

// item is the list item of the file named name.
function item(name) {
  return page.locator(`li[data-file="${name}"]`);
}

// settled waits until the file named name is done or failed, and answers its status.
async function settled(name) {
  await page
    .locator(
      `li[data-file="${name}"][data-status="done"], li[data-file="${name}"][data-status="failed"]`,
    )
    .waitFor();
  return item(name).getAttribute("data-status");
}

let key = "";
try {
  const resp = await page.goto(pageURL);
  if (!resp?.ok()) {
    await fail(`GET ${pageURL} answered ${resp?.status()}`);
  }
  const root = page.locator('[data-arch-root="UploadPage"]');
  signerHost = new URL(
    await root.getAttribute("data-env-originals_sender_signer_url"),
  ).host;
  const form = root.locator("form");
  const zone = root.locator("label[data-drop-zone]");
  await form.waitFor();
  if (problems.length > 0) {
    await fail("the upload page didn't load cleanly");
  }

  // A wrong password keeps the form, with an alert.
  await form.locator('input[name="username"]').fill(username);
  await form.locator('input[name="password"]').fill(password + "-wrong");
  await form.getByRole("button", { name: "Sign in" }).click();
  await form
    .getByRole("alert")
    .filter({ hasText: "Wrong username or password" })
    .waitFor();
  if (await zone.isVisible()) {
    await fail("the drop zone shows after a wrong password");
  }
  await form
    .getByRole("button", { name: "Sign in", disabled: false })
    .waitFor();

  // The right one shows the drop zone instead of the form.
  await form.locator('input[name="username"]').fill(username);
  await form.locator('input[name="password"]').fill(password);
  await form.getByRole("button", { name: "Sign in" }).click();
  await zone.waitFor({ state: "visible" });
  await form.waitFor({ state: "hidden" });

  // A PNG dropped on the drop zone fails UploadPhoto's input validation in the page, before it
  // asks the signer for a form. Its .png name breaks jpeg_extension, the first invariant in name
  // order that doesn't hold.
  const png = basename(pngPath);
  const dataTransfer = await page.evaluateHandle(
    ({ name, base64 }) => {
      const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
      const transfer = new DataTransfer();
      transfer.items.add(new File([bytes], name, { type: "image/png" }));
      return transfer;
    },
    { name: png, base64: readFileSync(pngPath).toString("base64") },
  );
  await zone.dispatchEvent("drop", { dataTransfer });
  if ((await settled(png)) !== "failed") {
    await fail(`expected ${png} to fail, got it uploaded`);
  }
  const refusal = await item(png).textContent();
  if (!refusal?.includes("jpeg_extension")) {
    await fail(`expected ${png} to fail with jpeg_extension, got "${refusal}"`);
  }
  const asked = requests.filter(
    (r) => new URL(r.split(" ")[1]).host === signerHost,
  );
  if (asked.length > 0) {
    await fail(`expected the PNG not to reach the signer, got ${asked}`);
  }

  // A JPEG picked with the drop zone's file input is uploaded under a new key.
  const jpeg = basename(jpegPath);
  await zone.locator('input[type="file"]').setInputFiles(jpegPath);
  if ((await settled(jpeg)) !== "done") {
    await fail(
      `expected ${jpeg} to be uploaded, got "${await item(jpeg).textContent()}"`,
    );
  }
  key = (await item(jpeg).getAttribute("data-key")) ?? "";

  await Promise.all(pending);
  const allowed = new Set([siteHost, cognitoHost, signerHost, bucketHost]);
  for (const r of requests) {
    const host = new URL(r.split(" ")[1]).host;
    if (!allowed.has(host)) {
      problems.push(`unexpected request: ${r}`);
    }
  }
  if (
    bucketHost === "" ||
    !requests.some((r) => r.startsWith(`POST https://${bucketHost}/`))
  ) {
    problems.push("expected the page to post the JPEG to the originals bucket");
  }
  const challenge = "AWSCognitoIdentityProviderService.RespondToAuthChallenge";
  if (refusals.length !== 1 || refusals[0] !== challenge) {
    problems.push(
      `expected Cognito to refuse only the wrong password's ${challenge}, got ${refusals}`,
    );
  }
  if (problems.length > 0) {
    await fail("the upload page misbehaved");
  }
} catch (err) {
  await fail(`${err}`);
}

await context.tracing.stop();
await browser.close();
console.log(JSON.stringify({ key, requests }));
