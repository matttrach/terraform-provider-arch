---
page_title: "aws_cognito_srp adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_cognito_srp adapter kind signs users in to an Amazon Cognito user pool with SRP, in browsers too, so the password never leaves the device.
---

# aws_cognito_srp adapter kind

The `aws_cognito_srp` kind generates an adapter that signs users in to an Amazon Cognito user pool with the Secure Remote Password protocol (`USER_SRP_AUTH`), so the password never leaves the device. `SignIn(username, password)` resolves to the user's `token_use` token, or to nothing when the username or password is wrong. It rejects when the user pool asks for another step, such as a new password or MFA ("unsupported challenge"), and on any other error.

It calls the user pool's API with `fetch` and computes with `BigInt` and WebCrypto (`crypto.subtle`), with no npm dependency, so it runs in browsers. A `browser` entry of [`arch_composition_root`](../resources/composition_root.md) whose `sign_in` names the adapter shows a sign-in form, and gives the token to the use case as its `token` input.

## Port

```terraform
resource "arch_port" "uploader_sign_in" {
  name   = "UploaderSignIn"
  domain = "photos"
  methods = [
    {
      name = "SignIn"
      params = [
        { name = "username", type = "string" },
        { name = "password", type = "string" },
      ]
      returns          = "string"
      returns_optional = true
    },
  ]
}
```

## Configuration

| Setting     | Default | Allowed values                             |
| ----------- | ------- | ------------------------------------------ |
| `token_use` | `id`    | The token to resolve to: `id` or `access`. |

## Environment

| Key            | Variable for the adapter `UploaderSrp` | Value                                                 |
| -------------- | -------------------------------------- | ----------------------------------------------------- |
| `user_pool_id` | `UPLOADER_SRP_USER_POOL_ID`            | The ID of the user pool, such as `us-west-2_aBc123`.  |
| `client_id`    | `UPLOADER_SRP_CLIENT_ID`               | The ID of the user pool's app client to sign in with. |

The adapter needs no AWS credentials. The app client needs `ALLOW_USER_SRP_AUTH` in its `explicit_auth_flows` and no client secret.

## Generated code

- `adapters/UploaderSrp.ts`: `class UploaderSrp extends UnimplementedUploaderSignIn`, whose constructor takes `(env = process.env, fetchFn = fetch, random, now)`, where `random` fills bytes with `crypto.getRandomValues` and `now` returns `Date.now()`.
- `static readonly environment = ["UPLOADER_SRP_USER_POOL_ID", "UPLOADER_SRP_CLIENT_ID"]`, so a `browser` entry passes the variables from the page.
- `adapters/UploaderSrp.spec.ts`: tests the proof against a known answer, a wrong password, an unknown user and an unsupported challenge offline, against a fake `fetch`.

## Example

In a `browser` entry, the variables come from the environment of the page's build, such as an AWS CodeBuild project's, and the entry's `attributes(env)` carries them to the page.

```terraform
resource "arch_adapter" "uploader_srp" {
  name   = "UploaderSrp"
  domain = arch_port.uploader_sign_in.domain
  port   = arch_port.uploader_sign_in.name
  type   = "cognito"
  kind   = "aws_cognito_srp"
}

resource "aws_cognito_user_pool_client" "uploader" {
  # ...
  explicit_auth_flows = ["ALLOW_USER_SRP_AUTH", "ALLOW_REFRESH_TOKEN_AUTH"]
  generate_secret     = false
}

resource "aws_codebuild_project" "site" {
  # ...
  environment {
    # ...
    environment_variable {
      name  = arch_adapter.uploader_srp.environment.user_pool_id
      value = aws_cognito_user_pool.uploaders.id
    }
    environment_variable {
      name  = arch_adapter.uploader_srp.environment.client_id
      value = aws_cognito_user_pool_client.uploader.id
    }
  }
}
```

The tested example is [adapter_cognito_srp](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_cognito_srp).
