---
type: patch
---

Live reload in `alloy dev` now works when you open the site over HTTPS, such as through a reverse proxy, a tunnel or a hosted development environment. Before, the page loaded but never refreshed after a rebuild, and the browser logged:

```
Mixed Content: The page at 'https://alloy.test:8443/' was loaded over HTTPS, but attempted to connect to the insecure WebSocket endpoint 'ws://alloy.test:8443/_alloy/ws'. This request has been blocked; this endpoint must be available over WSS.
```

`alloy dev` still serves plain HTTP. Your proxy needs to pass WebSocket connections to `/_alloy/ws` through to it. On `http://localhost`, nothing changes.
