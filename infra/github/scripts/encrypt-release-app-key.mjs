#!/usr/bin/env node
// Copyright matttrach 2026

// Encrypts the release App's private key for the repository and writes it into
// release_app.auto.tfvars.json, keeping the client id and installation id already there. It
// writes two copies, because Actions and Dependabot secrets have different public keys:
// - private_key_encrypted and private_key_key_id, for the Actions secret the release and
//   auto-merge workflows read,
// - dependabot_private_key_encrypted and dependabot_private_key_key_id, for the Dependabot
//   secret that the auto-merge workflow reads when Dependabot starts it.
//
// Use it to add the Dependabot copy to an existing App, or after generating a new private key on
// the App's settings page. scripts/create-release-app.mjs writes both copies for a new App.
//
// Usage: node infra/github/scripts/encrypt-release-app-key.mjs --key <private key .pem>
//   [--owner matttrach] [--repository terraform-provider-arch]
//
// It needs Node 20 or later and the GitHub CLI, logged in as the repository owner. It only
// encrypts (gh secret set --no-store): nothing changes on GitHub until infra/github is applied.

import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { parseArgs } from "node:util";

const { values: args } = parseArgs({
  options: {
    key: { type: "string" },
    owner: { type: "string", default: "matttrach" },
    repository: { type: "string", default: "terraform-provider-arch" },
  },
});
if (!args.key) {
  console.error(
    "Usage: encrypt-release-app-key.mjs --key <private key .pem> [--owner o] [--repository r]",
  );
  process.exit(2);
}
const repo = `${args.owner}/${args.repository}`;
const tfvarsPath = new URL("../release_app.auto.tfvars.json", import.meta.url);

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

// encrypt returns the key encrypted with the public key of one kind of secret (actions or
// dependabot), and that public key's id.
const encrypt = (kind, pem) => ({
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
    pem,
  ),
  keyId: gh([
    "api",
    `repos/${repo}/${kind}/secrets/public-key`,
    "--jq",
    ".key_id",
  ]),
});

let tfvars;
try {
  tfvars = JSON.parse(readFileSync(tfvarsPath, "utf8"));
} catch (err) {
  console.error(
    `Can't read ${tfvarsPath.pathname} (${err.message}). Create the App with create-release-app.mjs first.`,
  );
  process.exit(1);
}
if (!tfvars.release_app?.client_id) {
  console.error(
    `${tfvarsPath.pathname} has no release_app.client_id. Create the App with create-release-app.mjs first.`,
  );
  process.exit(1);
}

const pem = readFileSync(args.key, "utf8");
const actions = encrypt("actions", pem);
const dependabot = encrypt("dependabot", pem);
tfvars.release_app = {
  ...tfvars.release_app,
  private_key_encrypted: actions.encrypted,
  private_key_key_id: actions.keyId,
  dependabot_private_key_encrypted: dependabot.encrypted,
  dependabot_private_key_key_id: dependabot.keyId,
};
writeFileSync(tfvarsPath, `${JSON.stringify(tfvars, null, 2)}\n`);
console.log(
  `Wrote ${tfvarsPath.pathname}. Review it, then run terraform plan and apply in infra/github.`,
);
