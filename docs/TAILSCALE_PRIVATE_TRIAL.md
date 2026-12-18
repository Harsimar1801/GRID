# Prototype 2.5 private Tailscale trial

Use two consenting devices. This feature is optional. LAN and same-computer setup continue through their existing flows.

1. Install Tailscale separately on both devices and sign into the intended tailnet. Have the administrator enable device approval, approve both devices and grant only the intended workers access to the controller on TCP 55051 and temporary TCP 55053. Check the controller firewall as well. Keep router forwarding and Tailscale Funnel off for GRID. [Device approval](https://tailscale.com/docs/features/access-control/device-management/device-approval) · [Tailnet grants](https://tailscale.com/docs/features/access-control/grants)
2. On a fresh controller profile, click **Check Tailscale**, select **Tailscale (private)** with the detected IPv4, then click **Create profile and TLS**. Prepare and start local services. When reopening a saved overlay profile, reconnect and check Tailscale again. Existing LAN and offline profiles keep their data and certificates. Use a separate Windows account for the overlay trial if the usual account already has a controller profile.
3. In the worker setup wizard, click **Check Tailscale** at the pairing step. Share the displayed worker IPv4 privately with the operator. Enter the confirmed controller IPv4 with port 55051.
4. On the controller, enter the GRID worker ID and authorized worker IPv4. Click **Invite worker**, confirm the authorization and share the five-minute, one-use code privately. On the worker, click **Test connection**, then **Pair and enroll**. Before enrollment the diagnostic reports TCP reachability. After enrollment it checks GRID TLS.
5. Finish with sharing off. Review contribution limits and explicitly start participation. Run the sample CSV filter and compare its result. Revoke the worker in GRID and remove its tailnet grant when retiring it.

For source builds, use a fresh private configuration with disposable data. Run `grid-cert tailscale-status` followed by `grid-cert init-tailscale CONTROLLER_OVERLAY_IPV4`. Set `GRID_RPC_ADDR=CONTROLLER_OVERLAY_IPV4:55051`, `GRID_TAILSCALE_WORKERS=true`, and `GRID_LAN_WORKERS=false`. Leave HTTP on loopback. Follow the existing [bootstrap instructions](../README.md) for other settings. Start the controller and run `grid-cert invite WORKER_ID WORKER_OVERLAY_IPV4` in a private terminal for desktop pairing. Linux workers can use the documented manual certificate bundle workflow with the same approval and the controller's overlay address. Keep the CA private key and operator token on the controller.

| Symptom | Check |
| --- | --- |
| Tailscale unavailable | Check installation, login, device approval and the local IPv4 interface. |
| Worker RPC unreachable | Check the saved controller address, the directional tailnet grant, host firewall and TCP 55051. |
| Invitation unavailable | Check that the operator opened an invitation for the exact worker source address and allowed TCP 55053. Request a fresh code after expiry. |
| TLS failure | Check the exact address, clocks and the original controller profile and worker bundle. |
| Paired but idle | Review limits and explicitly start participation. |

## Interrupted transfers

Upgrade the controller first so migration 033 runs before the new scheduler starts. Then upgrade the worker and CLI. Reuse the existing certificates and review participation before starting. The new controller accepts older workers. Both ends need the new protocol for resumable worker transfers. Local CLI downloads of managed artifacts use authenticated HTTP ranges. Keep that API on the controller computer.

On a short interruption, check whether the original task attempt completes. Longer outages may cancel the local attempt. Wait for normal lease expiry and check recovery events, attempt count, the last compatible checkpoint and the final artifact hash. A workload without a safe retry budget can fail. See [WAN guarantees and limits](adr/0049-private-wan-transfers.md).

On real devices, repeat across two networks. Verify that one device outside the grant cannot reach GRID, an unapproved source cannot claim the invitation, operator endpoints stay local, and an enrolled worker reconnects after a Tailscale interruption. Loopback protocol tests simulate overlay source addresses. A live two-device trial remains pending.
