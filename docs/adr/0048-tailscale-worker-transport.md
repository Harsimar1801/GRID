# 0048 · Optional Tailscale worker transport

Prototype 2.5 extends the [private LAN worker listener](0025-private-lan-worker-listener.md) and [Windows distribution](0047-standalone-windows.md).

The controller selects one network mode per profile. Loopback stays the default. LAN mode accepts RFC 1918 IPv4. Tailscale mode requires a literal IPv4 in the Tailscale range that the local client reports while running and the OS has assigned to a local interface. GRID checks before certificate provisioning and startup. Workers use a detected local overlay source for pairing and gRPC. A shared-range IP alone grants no trust.

The tailnet administrator approves devices and restricts access to worker ports. The GRID operator authorizes each worker ID and, in Tailscale mode, its exact overlay source IPv4. The temporary pairing listener rejects other sources before responding. The matching device still needs the one-use invitation and verified TLS 1.3. Existing worker certificate approval, expiry, revocation, and explicit start consent apply.

Remote RPC requires a worker certificate and rejects operator calls. Dashboard, HTTP API and packaged storage dependencies remain on loopback. Overlay pairing uses manual address entry. It sends no LAN discovery broadcasts. Public proxies, Funnel, port forwarding, userspace-only networking, IPv6 and MagicDNS endpoints are outside this prototype.

The manager preserves existing profiles and certificates. It creates an overlay profile at initial setup. Switching the address of a saved profile and reissuing the controller identity are outside this phase. Workload authorization, state, recovery and task ownership are unchanged.
