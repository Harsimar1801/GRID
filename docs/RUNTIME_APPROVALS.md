# Runtime preparation and execution approval

Use the updated controller, console and desktop worker together. The previous 0.2.1 installer predates this workflow. Administrators should deploy the updated controller with migrations 031 and 032, the web export and a matching desktop build including its Go sidecar. Back up PostgreSQL first. Keep the operator token on the controller. Workers use their own enrolled certificates.

## Prepare the image

1. **Operator** · Open **Runtime registry** in the authenticated console. Check the profile, image ID and worker compatibility. If the profile is absent, open **Approve a runtime image**, choose a supported runtime and paste the independently reviewed Linux Docker image configuration ID, including the full `sha256:` prefix. Confirm the pin. This is a durable administrative decision. The form cannot replace a pin. A registry manifest digest can look identical in shape but represents different bytes.
2. **Worker owner** · Enroll through the ordinary setup wizard. With participation stopped, open **Runtimes**, set a nonzero **Runtime cache limit (MiB)** and save. Select **Check requests** to read the controller's approved images. Compare the image ID with a trusted source before consenting to **Prepare**. GRID checks the local Docker image, storage budget and isolated version probe. Tell the operator the version shown if there is no fresh inventory report.
3. **If the image is missing**, ask the administrator to provide the exact trusted Linux image through your existing Docker provisioning process. GRID does not pull tags or download an image from an untrusted registry. Preparation shows activity while probing. Package transfer shows measured bytes. There is no percentage estimate for a Docker probe.

No environment or file edits are needed for this flow. Existing private provisioning remains supported. Never dismiss a conflicting local image pin by accepting an unfamiliar replacement.

## Send and review a request

1. **Operator** · Open **Workload studio**. Select a category and adapter. For code and builds, upload a GRID ZIP up to 16 MiB with `grid.json` at the root. Review the validated manifest and package SHA-256. [Examples](../examples/README.md) show the supported layouts.
2. Choose the enrolled worker and exact runtime version. Set CPU share and RAM. Check **Exact configuration**. The GUI uses 60 seconds per stage, an empty Python argument list, Java heap of 64 MiB and C17 or C++17 with no additional flags. Use the correct qualified Java main class. Python requires a single-file dataset up to 8 MiB. For video, choose the MP4 for local hashing and specify an operation. For science, enter numerical inputs directly. Review the normalized values before confirming.
3. Choose **Request execution approval** and confirm the target. This authorizes the proposed configuration on the controller. The owner can still refuse. Only one open request or grant per category is supported. C and C++ share a slot, as do the five build profiles.
4. **Worker owner** · Stop participation, open **Runtimes → Check requests** and expand **Review manifest, inputs and limits**. Verify the project with its author independently. Compare the full package digest, entry point, inputs, dependencies, image, resource limits and timeouts. A checksum alone cannot establish that code is safe. Choose **Reject** or **Approve request**. Approval allows repeated matching tasks and persists across restarts. It does not start the worker.
5. Choose **Start approved work** and confirm dataset participation and this one invocation for the session. GRID downloads any project over authenticated TLS, shows byte progress, verifies the package and manifest, and checks Python dependencies against the offline image. It never installs submitted dependencies on the host. Wait for registration.
6. **Operator** · Select **Refresh approvals**. Recheck the approved settings. Reselect the matching Python dataset or upload the matching MP4 if needed. Select **Submit workload** and monitor the resulting job. Check **Runtime registry** and **Scheduler insights** if work remains queued.

## Stop, withdraw or revoke

- Stop participation on the worker to stop local work. After stopping, check requests again and use **Revoke approval** to withdraw the durable grant. A local session stop alone leaves the grant in place.
- In Studio use **Withdraw request** while pending or **Revoke approval** after authorization. Revoking an older configured invocation permanently retires that exact configured digest in this database. Review a fresh request to authorize it through the new flow.
- Revocation blocks future claims. Use workload cancellation separately for running or queued jobs. Already committed results remain intact. History shows recent decisions with worker IDs, timestamps and invocation hashes. A new request gets a distinct ID.
- If the inbox is empty, check enrollment, the selected worker and controller version. For version or architecture mismatches request a compatible configuration. For insufficient memory reduce the request or have the owner review contribution limits. For an invalid ZIP check its manifest and recreate it with GRID's packer. For a dependency mismatch use a reviewed image containing the declared versions.

See [the approval trust boundary](adr/0046-runtime-reviews.md) and [desktop setup](DESKTOP.md).
