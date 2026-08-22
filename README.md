# pik-mcp

CLI for searching OLX.ba listings and resolving filter IDs, exposed to AI agents via MCP.

## MCP server

Serve over stdio (default):

```
pik mcp
```

Serve streamable HTTP, e.g. for remote web clients:

```
pik mcp --http :8080
```

### OAuth (recommended for remote clients)

`--oauth` enables OAuth 2.0 (authorization code + PKCE) with dynamic client
registration — MCP clients that support remote servers (ChatGPT desktop,
Claude, Cursor, …) connect by pasting the server URL, then authorize in the
browser. No headers or tokens to configure on the client side.

```
pik mcp --http :8080 --tunnel --oauth
```

The printed token gates the consent page: whoever approves must enter it once
in the browser. A new token is generated on every run unless you pass
`--token`. Clients and tokens persist in the XDG config dir
(`~/.config/olx-ba/`), so re-authorizing is only needed when the URL changes.

The tunnel URL is ephemeral — it changes on every restart, and each new URL
requires re-authorizing connected clients. For a stable URL use a named
Cloudflare tunnel on your own domain.

Discovery: `<server-url>/.well-known/oauth-authorization-server`

### Static token (alternative)

Without `--oauth`, `--http` requests can be gated by a static token:

```
pik mcp --http :8080 --tunnel --token my-secret
```

`--tunnel` prints an ephemeral `*.trycloudflare.com` URL and, unless you pass
`--token`, generates a random one. Configure the MCP client with the token as
`Authorization: Bearer <token>` (or the `X-MCP-Token` header).

A token is only enforced when `--http` is used. Without `--oauth`/`--token`,
the endpoint is unauthenticated — do not expose it publicly.
