# Try GRID over private Tailscale

Use two trusted, consenting computers and synthetic data. The same-computer and private LAN options remain available with standard GRID setup.

1. Install Tailscale separately on each computer and connect both to the intended tailnet. Have the administrator approve both devices and grant only the intended worker access to the controller on TCP 55051 and temporarily TCP 55053. Keep the host firewall active and scope access to the intended worker. Keep Tailscale Funnel and router port forwarding disabled.
2. In a fresh controller profile, click **Check Tailscale** and select **Tailscale (private)** with the detected IPv4. Click **Create profile and TLS**, prepare the services and start the controller. Keep the dashboard on the controller PC. Use the saved address on later starts. Preserve existing profiles and use a separate test account for a new network mode.
3. In GRID Worker click **Check Tailscale**. Share the displayed worker IPv4 privately with the operator. Enter the controller's approved overlay IPv4 and TCP port 55051 manually.
4. On the controller, issue a one-use invitation for that worker ID and the exact worker overlay IPv4. Share the code privately. Within five minutes use **Test connection** and **Pair and enroll**. Repeat **Test connection** after enrollment to check GRID TLS. Finish setup with sharing off and review the contribution limits before starting.
5. Run the sample CSV filter and compare the output with the reference. Repeat on distinct networks. Interrupt only the consenting test worker's connection during a larger sample. Check whether it resumes under the original attempt or recovers after lease expiry. Check the final checksum. Confirm a device outside the grant cannot reach either worker port.
6. Stop sharing, revoke retired workers in GRID and remove their tailnet grants. Close temporary access to TCP 55053 after pairing.

If detection fails, confirm the Tailscale client is running, logged in and approved with a local IPv4 interface. For connection failures, check the exact endpoint, grant, Windows firewall and clocks. Request a new invitation when the code expires. Keep the controller CA key, operator token and storage credentials on the controller.

GRID verifies the controller TLS identity during pairing and checks worker credentials after enrollment. Hostname or address changes require a separately planned profile update. Use the same controller profile after a temporary link loss. Physical WAN verification remains pending.
