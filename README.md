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

Expose it publicly through a Cloudflare quick tunnel (requires
[cloudflared](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/) in `PATH`):

```
pik mcp --http :8080 --tunnel
```

`--tunnel` prints an ephemeral `*.trycloudflare.com` URL and, unless you pass
`--token`, generates a random one. Configure the MCP client with the token as
`Authorization: Bearer <token>` (or the `X-MCP-Token` header):

```
pik mcp --http :8080 --tunnel --token my-secret
```

A token is only enforced when `--http` is used. Without a token, the endpoint
is unauthenticated — do not expose it publicly.

Tunnels are quick tunnels: the URL changes on every run.
