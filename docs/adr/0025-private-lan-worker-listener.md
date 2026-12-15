# 0025 · Opt-in private LAN worker transport

Accepted 2026-12-15 for Prototype 1 physical trials. Extends [worker credentials](0006-worker-security.md) and the [security review](0023-prototype-security.md).

Loaders continue to require loopback HTTP and default to loopback gRPC. An operator can set GRID_LAN_WORKERS=true and bind gRPC to one literal RFC 1918 IPv4 address assigned to the controller. Wildcards, DNS names, IPv6 and public addresses are rejected in this mode. New trial certificates carry that IP as an exact server SAN. Certificate verification and TLS 1.3 apply to both ends. LAN gRPC requires a verified client certificate at handshake and rejects operator RPCs even if the caller also has the operator token. REST, database, Redis and object storage stay on loopback in the trial setup. Workers receive input through the existing authorized RPC; they need no object-store credentials.

A private IP describes the bind address. The local firewall and network configuration determine who can route to it. Use consenting test hosts, scope ingress to their addresses on the private interface, and keep router forwarding disabled. Scripts create no firewall rules, services, automatic startup or enrollment. Issuance is deliberate and retains certificate approval, expiry, exact fingerprint checks and revocation. Use account-restricted directories and a private bundle transfer.

One local opt-in test marker can simulate a drain decision on a test worker. The marker adds a restriction after evaluating real power settings. It cannot override a user pause, actual drain or charging restriction. Hardware telemetry retains actual readings. This exercises the same checkpoint handoff path as a low-battery drain. The device's battery and its OS/network configuration are untouched by the scripts.

Operator traffic, credential rotation after compromise, trusted worker computations, authorization scope, hostile networks and non-dataset work retain their existing prototype boundaries. Physical verification remains a separate gate.
