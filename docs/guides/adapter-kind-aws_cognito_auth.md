---
page_title: "aws_cognito_auth adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_cognito_auth adapter kind verifies the JSON Web Tokens an Amazon Cognito user pool issues, such as for a lambda_http entry's auth.
---

# aws_cognito_auth adapter kind

The `aws_cognito_auth` kind generates an adapter that verifies the JSON Web Tokens an Amazon Cognito user pool issues. `Verify(token)` resolves to the token's claims, each as a string (other values as JSON), or to nothing when the token:

- is malformed,
- isn't signed with one of the user pool's keys (RS256),
- has expired,
- or isn't a `token_use` token of the user pool and app client.

It fetches the user pool's public keys (JWKS) with `fetch` and caches them, and verifies with `node:crypto`.

A `lambda_http` entry of [`arch_composition_root`](../resources/composition_root.md) whose `auth` names the adapter requires a bearer token: a request without a token the adapter verifies responds 401, with kind `unauthorized`, before the use case runs.

## Port

```terraform
resource "arch_port" "token_verifier" {
  name   = "TokenVerifier"
  domain = "members"
  methods = [
    {
      name             = "Verify"
      params           = [{ name = "token", type = "string" }]
      returns          = "map(string)"
      returns_optional = true
    },
  ]
}
```

## Configuration

| Setting     | Default | Allowed values                                 |
| ----------- | ------- | ---------------------------------------------- |
| `token_use` | `id`    | The kind of token to accept: `id` or `access`. |

## Environment

| Key            | Variable for the adapter `MemberAuth` | Value                                                          |
| -------------- | ------------------------------------- | -------------------------------------------------------------- |
| `user_pool_id` | `MEMBER_AUTH_USER_POOL_ID`            | The ID of the user pool, such as `us-west-2_aBc123`.           |
| `client_id`    | `MEMBER_AUTH_CLIENT_ID`               | The ID of the user pool's app client the tokens are issued to. |

The adapter needs no AWS credentials: the keys are public.

## Generated code

- `adapters/MemberAuth.ts`: `class MemberAuth extends UnimplementedTokenVerifier`, whose constructor takes `(env = process.env, fetchFn = fetch, now = Date.now)`.
- `adapters/MemberAuth.spec.ts`: tests valid, tampered, expired, foreign and malformed tokens, and the caching of the keys, offline, against a fake `fetch`.

The adapter uses `node:crypto`, so it doesn't run in browsers.

## Example

```terraform
resource "arch_adapter" "member_auth" {
  name   = "MemberAuth"
  domain = arch_port.token_verifier.domain
  port   = arch_port.token_verifier.name
  type   = "cognito"
  kind   = "aws_cognito_auth"
  config = { token_use = "id" }
}

resource "arch_composition_root" "members" {
  name      = "Members"
  use_cases = [{ name = arch_use_case.greet.name }]
  entry = {
    kind     = "lambda_http"
    use_case = arch_use_case.greet.name
    auth     = arch_adapter.member_auth.name
  }
}

resource "aws_lambda_function" "members" {
  # ...
  environment {
    variables = {
      (arch_adapter.member_auth.environment.user_pool_id) = aws_cognito_user_pool.members.id
      (arch_adapter.member_auth.environment.client_id)    = aws_cognito_user_pool_client.site.id
    }
  }
}
```

The tested example is [adapter_cognito_auth](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_cognito_auth).
