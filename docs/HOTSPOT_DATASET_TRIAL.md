# GRID dataset trial over a phone hotspot

Connect the controller and both worker laptops to the same personal hotspot. On the controller, use Windows Settings to confirm the network name, then read the IPv4 address assigned to the Wi-Fi interface. Use that address throughout the trial. A changed address requires a fresh LAN profile and fresh pairing because the controller certificate covers the original address.

## Start the controller

Run from the repository root in PowerShell. Replace the placeholder with the controller's hotspot IPv4 address.

~~~powershell
$env:Path = (Resolve-Path '.tools\go\bin').Path + ';' + $env:Path
$controller = Join-Path $env:LOCALAPPDATA 'GRID-LAN\controller'
$ip = 'REPLACE_WITH_HOTSPOT_IPV4'
python scripts/demo/controller.py --profile $controller start --rpc "$($ip):55051"
~~~

Keep this terminal open. First startup builds the controller and issuer, generates private credentials and starts PostgreSQL, Redis and object storage. Reuse the same profile and address for restarts. Use a new profile path if the hotspot gives the controller a different IP. Check readiness at [the local readiness endpoint](http://127.0.0.1:55052/readyz).

In a separate terminal run npm run dev. Open [the dashboard](http://127.0.0.1:3000) on the controller. In Settings, enter the operator token from the controller profile's certs/operator.token file. Keep that token on the controller.

## Pair the laptops

1. Transfer only the GRID Worker_0.2.1_x64-setup.exe file from apps/desktop/target/release/bundle/nsis. On each worker, install it and open GRID Worker. Both laptops need WebView2 and Docker Desktop running Linux containers. Follow the wizard and approve preparation of the bundled dataset runtime.
2. Start one invitation per worker in a separate controller terminal. Use a distinct worker ID for the controller laptop if it also participates.

~~~powershell
$controller = Join-Path $env:LOCALAPPDATA 'GRID-LAN\controller'
python scripts/demo/controller.py --profile $controller invite laptop-02
# After pairing finishes, repeat for laptop-03.
~~~

3. Give each owner the hotspot address and their one-use code privately. They can type the address with port 55051 in the wizard, choose **Test connection**, then enter the code and choose **Pair and enroll**. The code expires in five minutes. Choose **Test connection** again to check TLS. Finish setup, review limits and choose **Allow datasets & start**.
4. Check the Workers view for each laptop's ID and a recent heartbeat. If TCP fails, confirm all devices are on the same hotspot. Some hotspots isolate connected clients. If discovery alone fails, type the address manually.

Controller inbound TCP 55051 is for workers. TCP 55053 is needed while an invitation is open. If firewall rules are required, obtain approval first and scope each rule to the controller's hotspot IPv4, the intended worker IPv4 addresses, and the corresponding controller or issuer executable. Use the trusted hotspot profile. Keep the firewall enabled and leave dashboard, database, Redis and storage local. Optional discovery uses UDP 55054 on workers. [Windows firewall scope guidance](https://learn.microsoft.com/en-us/windows/security/operating-system-security/network-security/windows-firewall/configure)

## Verify and stop

Run the warm-up in the [demo guide](DEMO_GUIDE.md#smoke-test-and-scaling-workload). Compare the downloaded result to the independent reference count and check the output checksum. Inspect the task attempts and verify that successful partitions were processed by workers on distinct physical laptops. A green dashboard and successful enrollment establish connectivity. The task history establishes where the work ran.

Choose **Stop** on each worker. Press Ctrl+C in the dashboard and controller terminals. From the repository root, stop the LAN stack while retaining its volumes.

~~~powershell
$controller = Join-Path $env:LOCALAPPDATA 'GRID-LAN\controller'
python scripts/demo/controller.py --profile $controller down
~~~

If the existing regression stack was stopped to free ports, it can be restarted after the LAN stack releases them.

~~~powershell
docker compose -p grid-p2-regression --env-file .tools/perf28/stack.env start
~~~
