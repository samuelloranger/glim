# Serving & reverse proxy

glim serves previews itself. There is no separate web server — you either use the
loopback link directly, or put a reverse proxy in front for a public URL.

## The server

```sh
glim serve
```

It binds `bind:port` from config (default `127.0.0.1:8787`) and serves previews
from `root`. It serves each live preview's files and its `index.html`, never
lists a directory, never serves dot-prefixed paths (such as `.glim.json` or
`.env`), and returns 404 for a preview whose lifetime has elapsed, even before it
is garbage-collected. The server also prunes expired previews once a minute.
State is written to `~/.glim/serve.json` so a `--local` publish can find and
reuse it.

Every preview response carries
`Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads`.
Previews run as an isolated (opaque) origin: scripts, forms, pop-ups and
downloads work, but `localStorage`, `sessionStorage` and cookies are
unavailable — code that touches them without a `try`/`catch` will throw.

A request carrying `Origin: null` (a sandboxed page fetching its own files) gets
`Access-Control-Allow-Origin: null` on successful responses, and a `GET`/`HEAD`
preflight is answered with `204`; no other origin is allowed, credentials are
never allowed, and password-protected previews send no CORS headers.

The trade-off: `Origin: null` is sent by any opaque-origin context (a sandboxed
frame on another site, a `data:` URL, a local file), and browsers send no
`Referer` for them, so glim cannot tell a preview's own fetch from a foreign
one. Any such page that knows an unlocked preview's slug can read it. That only
matters when glim is reachable without credentials, for example on a LAN or
behind an IP allowlist; turn the headers off with `glim config --self-fetch false`
(config key `self_fetch`, env `GLIM_SELF_FETCH`), which makes own-file `fetch`
fail again. Password-protect previews that must stay private.

Previews are kept out of search engines: every preview response carries
`X-Robots-Tag: noindex, nofollow`, and `/robots.txt` serves `Disallow: /`.

## Link preview cards

When a preview's HTML page (`index.html` or any `.html` file, up to 5 MB) is
fetched, glim inserts Open Graph and Twitter tags before `</head>` so a pasted
link unfurls in chat and email: `og:title` (the preview's title, else its slug),
`og:description` (the project, when set, plus "expires in ..." or "pinned"),
`og:site_name`, `og:type`, `og:url`, `og:image` and `twitter:card`. The image is
a fixed card served at `/_glim/og.png`. A tag the page already declares is never
overridden or duplicated. Larger and non-HTML files are streamed unchanged, and
`HEAD` and `Range` requests keep working.

The same step adds `<meta name="viewport" content="width=device-width,
initial-scale=1">` to any page that declares no viewport, with or without its
own `<head>`. Without it, a phone lays the page out at a desktop width and
shrinks it to fit. A page that sets its own viewport keeps it, so a page built
for a fixed desktop width should declare one (for example `width=1200`) to keep
the zoomed-out layout.

## Live reload

Republishing a preview under the same name (`glim <file> --name X`, or an agent
calling `present` with `name`) refreshes any open tab of that preview. glim inserts a small inline script before `</body>` of each
served HTML page; it opens an `EventSource` to `/_glim/live/<slug>` and calls
`location.reload()` when the stream reports `changed`. It is wrapped in an IIFE,
reconnects with backoff, and stops after repeated failures or a `gone` event
(the preview was removed or expired). The password unlock page never gets it, and neither do the
dashboard's frames when it shows previews in frames (see
[Dashboard](dashboard.md)), since the dashboard reloads those itself. Pages that carry the script are served
with `Cache-Control: no-cache` and an `ETag` of the injected bytes, so a reload
after a pin, extend or lock change is never answered with a stale `304`.

The stream endpoint is public, needs no cookie for an unlocked preview, and answers with
`Access-Control-Allow-Origin: *` because previews run in an opaque origin. It
only ever says `changed` or `gone` for a slug the client already knows, never
content. For a locked preview it needs the unlock or owner cookie and answers
`401` without one. It sends a heartbeat comment
every 25 seconds and allows at most 200 concurrent streams, 20 per client;
beyond that it answers `429`. Turn the feature off with
`glim config --live-reload=false` (config key `live_reload`).

## Password-protected previews

A preview whose manifest has a `password_hash` (set with `glim <entry>
--password`, `glim lock`, the dashboard's **Lock** button, or the MCP `present`
tool's `password` or `lock` tool) is locked.
Every request without a valid unlock cookie is refused: the HTML page gets a
glim-owned unlock form with status `401`, and every other file gets a plain
`401`. The form needs no external assets, and its link card says only
"Password-protected preview", with no title, project or lifetime.

Submitting the form `POST`s to the page's own path. A correct password sets a
`glim_unlock_<slug>` cookie (`HttpOnly`, `Path=/<slug>/`) and redirects back
(`303`). Its value is an HMAC of the slug and the current password hash under
the server's secret, so changing or removing the password invalidates every
earlier unlock. Attempts are rate-limited per client and preview, and at most 30
distinct clients may be guessing at one preview at a time (excess attempts are
answered with `429` and `Retry-After`). That cap is a trade-off: someone guessing
from 30 IPv4 addresses or IPv6 `/64` networks blocks password entry on that
preview for new clients until 15 minutes after the guesses stop. Visitors who already unlocked it and the signed-in owner
are not affected. Every response for a locked preview carries
`Cache-Control: private, no-store`. Unlock attempts
never count as [views](./dashboard.md#seen-indicator), and a signed-in dashboard
owner (the `glim_owner` cookie, valid only while their session is live)
bypasses the lock. When the owner opens a locked page this way, glim also sets
that preview's unlock cookie so its scripts, styles and images load too.
Publishing, locking, unlocking, pinning and extending a preview are serialized,
and republishing a locked preview whose manifest cannot be read fails rather
than silently dropping the lock.

Previews run in a sandbox with an opaque origin, which browsers treat as
cross-site for their sub-resource requests. They only send the unlock cookie
there when it is `SameSite=None; Secure`, so glim sets those attributes when
the base URL is `https://` (set `--domain` behind a TLS proxy). Over plain
`http` the cookie is `SameSite=Lax`: a locked single-file preview works, but a
locked directory preview's scripts, styles and images will not load. Use https
for protected directory previews.

The site root serves the [dashboard](./dashboard.md). Its API lives under
`/_glim/`, and its live updates use Server-Sent Events. A standard reverse proxy
(including the `glim caddy` snippet) needs no extra configuration for them.

Set `--domain` to the public URL when you use a proxy. Sign-in and dashboard
actions check the browser's `Origin` against it, so they keep working behind
proxies that rewrite the `Host` header without sending `X-Forwarded-Host`.

When the domain is `https`, glim logs a one-line note at startup (and
`glim status` repeats it). It also logs a single warning the first time a request
arrives over plain http with no `X-Forwarded-Proto: https` (or `Forwarded:
proto=https`) header. That usually means the proxy isn't terminating TLS or isn't
forwarding the header, and browsers won't keep the `Secure` sign-in cookie over
plain http.

## Run it as a service

```sh
glim install service
```

On Linux this writes a systemd user unit to `~/.config/systemd/user/glim.service`,
enables it and restarts it. On macOS it writes a launchd agent to
`~/Library/LaunchAgents/glim.plist` (label `glim`) and loads it. The service runs
`<path to glim> serve` with no flags, so settings come from
[the config](/config) and apply on restart; the unit carries your `PATH` so the
server finds the same browser you do. Re-running the command is safe: it rewrites
the file for the current binary and restarts the service. A unit or plist you wrote
yourself is moved to `glim.service.bak` (or `glim.plist.bak`) first, and
`glim.service.d/` drop-ins are left alone.

The command finishes by checking that the server answers (using the address the
server recorded in `~/.glim/serve.json`) and printing its URL. If that check fails
the service stays installed; read the log and re-run it.

- **Linux:** the server stops when you log out unless lingering is on. The command
  warns when it is off; enable it with `loginctl enable-linger "$USER"`. Logs:
  `journalctl --user -u glim -n 50`. Without a systemd user session, run
  `glim serve` yourself or under your own supervisor.
- **macOS:** a LaunchAgent only runs while you are logged in. Logs:
  `~/Library/Logs/glim/serve.log`.

Manage it with:

```sh
systemctl --user status glim            # or: restart, stop
journalctl --user -u glim -n 50         # logs
launchctl kickstart -k gui/$(id -u)/glim   # macOS: restart
```

Remove the service with `glim uninstall service`. It refuses a unit or plist glim
did not write.

## Behind a reverse proxy

For a public URL, bind where the proxy can reach the server and set a domain:

```sh
glim config --domain https://glim.example.com --bind 0.0.0.0 --port 8787
```

Then point the proxy at `HOST:8787`. `glim caddy` prints a ready vhost:

```sh
glim caddy
```

```
glim.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

If the proxy runs in a container, `127.0.0.1` refers to the container, not the
host — use the host's reachable address as the upstream and bind the server to
`0.0.0.0`.

## A note on access

A preview's URL has a readable slug plus a short random suffix. That is enough to
avoid collisions and casual guessing, but it is **not a secret**. Keep the proxy
behind your usual access controls (a private network, an auth layer, or a
firewall) for anything you would not put on the open web.

The dashboard itself requires an account, but preview links stay public by
design. Anyone with a link can open that preview.

## Rate limiting

Public preview requests (pages, assets and live-reload streams) are limited to
300 GET/HEAD requests per minute per client address; beyond that the server
answers `429` with a `Retry-After` header. The address is the direct peer, or
the forwarded client when the peer is a loopback or private reverse proxy.
Loopback and private-network clients are not throttled.

Every per-client limit, here and on sign-in, unlock attempts and live-reload
streams, counts an IPv6 client by its `/64` network, because one host can use any
address in it.

A reverse proxy must set `X-Forwarded-For` (Caddy does by default); otherwise all traffic arrives from a private peer and is exempt from the limit.
