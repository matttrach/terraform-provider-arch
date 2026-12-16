#!/usr/bin/env node
// Copyright matttrach 2026

// Creates the release GitHub App from the manifest in release-app.json, waits for you to
// install it on the repository, and writes the values infra/github needs to
// release_app.auto.tfvars.json. GitHub can't create Apps through its API or Terraform, only
// through this manifest flow, which needs a browser: you confirm the App's creation and its
// installation on github.com, and the script does the rest. See infra/github/README.md.
//
// Usage: node infra/github/scripts/create-release-app.mjs [--owner matttrach]
//   [--repository terraform-provider-arch] [--name <app name>] [--key-dir <directory>]
//
// It needs Node 20 or later and the GitHub CLI, logged in as the repository owner. It writes:
// - <key-dir>/<app slug>.private-key.pem: the App's private key, readable only by you. Keep it
//   out of the repository. The tfvars file holds it encrypted for the repository instead, so
//   you can delete this file once infra/github is applied.
// - infra/github/release_app.auto.tfvars.json: the client id, the installation id, and the
//   private key encrypted with the repository's Actions public key and, separately, with its
//   Dependabot public key (gh secret set --no-store). Only GitHub can decrypt them. The file is
//   gitignored.

import { execFileSync, spawn } from "node:child_process";
import { createSign, randomBytes } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { homedir } from "node:os";
import { join } from "node:path";
import { parseArgs } from "node:util";

const { values: args } = parseArgs({
  options: {
    owner: { type: "string", default: "matttrach" },
    repository: { type: "string", default: "terraform-provider-arch" },
    name: { type: "string" },
    "key-dir": {
      type: "string",
      default: join(homedir(), ".config", "terraform-provider-arch"),
    },
  },
});
const owner = args.owner;
const repo = `${owner}/${args.repository}`;
const name = args.name ?? `${owner}-arch-release`;
const tfvarsPath = new URL("../release_app.auto.tfvars.json", import.meta.url);
const api = "https://api.github.com";
const installTimeoutMs = 15 * 60 * 1000;

// gh reads GITHUB_OWNER as a default owner, which would point it at another repository.
const ghEnv = { ...process.env };
delete ghEnv.GITHUB_OWNER;
const gh = (ghArgs, input) =>
  execFileSync("gh", ghArgs, {
    env: ghEnv,
    input,
    encoding: "utf8",
    stdio: ["pipe", "pipe", "inherit"],
  }).trim();

const html = (body) =>
  `<!doctype html><meta charset="utf-8"><title>${name}</title><body>${body}</body>`;

function openBrowser(url) {
  const [cmd, cmdArgs] =
    process.platform === "darwin"
      ? ["open", [url]]
      : process.platform === "win32"
        ? ["cmd", ["/c", "start", "", url]]
        : ["xdg-open", [url]];
  spawn(cmd, cmdArgs, { stdio: "ignore", detached: true })
    .on("error", () => {})
    .unref();
}

// A JWT that authenticates as the App, for listing its installations.
function appJWT(clientId, pem) {
  const b64 = (v) => Buffer.from(JSON.stringify(v)).toString("base64url");
  const now = Math.floor(Date.now() / 1000);
  const unsigned = `${b64({ alg: "RS256", typ: "JWT" })}.${b64({ iat: now - 60, exp: now + 540, iss: clientId })}`;
  const signature = createSign("RSA-SHA256")
    .update(unsigned)
    .sign(pem, "base64url");
  return `${unsigned}.${signature}`;
}

async function github(path, init = {}) {
  const res = await fetch(`${api}${path}`, {
    ...init,
    headers: {
      Accept: "application/vnd.github+json",
      "X-GitHub-Api-Version": "2022-11-28",
      ...init.headers,
    },
  });
  if (!res.ok)
    throw new Error(
      `${init.method ?? "GET"} ${path}: ${res.status} ${await res.text()}`,
    );
  return res.json();
}

// Serves the page that posts the manifest to GitHub, and receives GitHub's redirect back with
// the code that turns into the App's credentials.
async function createApp() {
  const state = randomBytes(16).toString("hex");
  const manifest = JSON.parse(
    readFileSync(new URL("release-app.json", import.meta.url), "utf8"),
  );
  return new Promise((resolve, reject) => {
    const server = createServer(async (req, res) => {
      const url = new URL(req.url, `http://${req.headers.host}`);
      try {
        if (url.pathname === "/") {
          const full = {
            ...manifest,
            name,
            url: `https://github.com/${repo}`,
            redirect_url: `${base}/created`,
          };
          full.hook_attributes = {
            ...full.hook_attributes,
            url: `https://github.com/${repo}`,
          };
          const value = JSON.stringify(full)
            .replaceAll("&", "&amp;")
            .replaceAll('"', "&quot;");
          res
            .writeHead(200, { "Content-Type": "text/html" })
            .end(
              html(
                `<form id="f" method="post" action="https://github.com/settings/apps/new?state=${state}">` +
                  `<input type="hidden" name="manifest" value="${value}"><button>Create ${name} on GitHub</button></form>` +
                  `<script>document.getElementById("f").submit()</script>`,
              ),
            );
          return;
        }
        if (url.pathname === "/created") {
          if (url.searchParams.get("state") !== state)
            throw new Error("the state GitHub sent back doesn't match");
          const app = await github(
            `/app-manifests/${url.searchParams.get("code")}/conversions`,
            { method: "POST" },
          );
          // Straight on to installing it, on this repository only.
          res
            .writeHead(302, {
              Location: `https://github.com/apps/${app.slug}/installations/new`,
            })
            .end();
          server.close();
          resolve(app);
          return;
        }
        res.writeHead(404).end();
      } catch (err) {
        res
          .writeHead(500, { "Content-Type": "text/html" })
          .end(html(`Failed: ${String(err.message).replaceAll("<", "&lt;")}`));
        server.close();
        reject(err);
      }
    });
    let base;
    server.listen(0, "127.0.0.1", () => {
      base = `http://127.0.0.1:${server.address().port}`;
      console.log(
        `Opening ${base}/ to create the App "${name}". Confirm it on GitHub.`,
      );
      openBrowser(`${base}/`);
    });
  });
}

async function waitForInstallation(app, pem) {
  console.log(
    `Install the App on ${repo} only ("Only select repositories"), in the page that opened:`,
  );
  console.log(`  https://github.com/apps/${app.slug}/installations/new`);
  const deadline = Date.now() + installTimeoutMs;
  while (Date.now() < deadline) {
    const installations = await github("/app/installations", {
      headers: { Authorization: `Bearer ${appJWT(app.client_id, pem)}` },
    });
    const installation = installations.find(
      (i) => i.account?.login?.toLowerCase() === owner.toLowerCase(),
    );
    if (installation) {
      if (installation.repository_selection === "all") {
        console.warn(
          `Warning: the App is installed on all of ${owner}'s repositories. Limit it to ${repo} in its installation settings.`,
        );
      }
      return installation.id;
    }
    await new Promise((r) => setTimeout(r, 3000));
  }
  throw new Error(
    `the App wasn't installed on ${owner} within ${installTimeoutMs / 60000} minutes`,
  );
}

const app = await createApp();
mkdirSync(args["key-dir"], { recursive: true, mode: 0o700 });
const keyPath = join(args["key-dir"], `${app.slug}.private-key.pem`);
writeFileSync(keyPath, app.pem, { mode: 0o600 });
console.log(
  `Created ${app.html_url} (client id ${app.client_id}). Private key: ${keyPath}`,
);

const installationId = await waitForInstallation(app, app.pem);
console.log(`Installed (installation ${installationId}).`);

// Encrypted once for the Actions secret and once for the Dependabot secret, which have different
// public keys (see encrypt-release-app-key.mjs, which does the same for an existing App).
const encrypt = (kind) => ({
  encrypted: gh(
    [
      "secret",
      "set",
      "RELEASE_APP_PRIVATE_KEY",
      "--app",
      kind,
      "--no-store",
      "--repo",
      repo,
    ],
    app.pem,
  ),
  keyId: gh([
    "api",
    `repos/${repo}/${kind}/secrets/public-key`,
    "--jq",
    ".key_id",
  ]),
});
const actions = encrypt("actions");
const dependabot = encrypt("dependabot");
const tfvars = {
  release_app: {
    client_id: app.client_id,
    installation_id: installationId,
    private_key_encrypted: actions.encrypted,
    private_key_key_id: actions.keyId,
    dependabot_private_key_encrypted: dependabot.encrypted,
    dependabot_private_key_key_id: dependabot.keyId,
  },
};
writeFileSync(tfvarsPath, `${JSON.stringify(tfvars, null, 2)}\n`);
console.log(
  `Wrote ${tfvarsPath.pathname}. Review it, then run terraform plan and apply in infra/github.`,
);
