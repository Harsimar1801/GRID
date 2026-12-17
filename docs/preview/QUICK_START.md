# Run your first GRID workload

Use one Windows x64 test PC for this walkthrough. Physical multi-laptop testing remains pending. The two installers are unsigned. Verify the files against a trusted checksum manifest before opening them. Use a fresh account if you have used an internal GRID build.

1. **Prepare the PC.** Start Docker Desktop with its Linux engine and Compose v2. Check that .NET Framework 4.8, a browser and Microsoft Edge WebView2 are available. Unzip the examples to a temporary folder.
2. **Start the controller.** Install GRID Controller and open it from Start. Choose **This computer only** and **Create profile and TLS**. Approve **Prepare services** to download missing service images. Choose **Start controller**, then **Check services**.
3. **Connect the dashboard.** Click **Open dashboard**. In the browser at [127.0.0.1:3000](http://127.0.0.1:3000/), open **Settings**. Use **Show token** in the controller and enter that operator token in the browser. Click **Connect**. Keep the token private.
4. **Prepare the worker.** Install GRID Worker and open it from Start. Review the computer checks. Choose **Prepare bundled runtime** and wait for the local image to finish building.
5. **Pair.** In GRID Controller enter `demo-1` and click **Invite worker**. In GRID Worker enter `127.0.0.1:55051`, choose **Test connection**, then enter the one-use code and select **Pair and enroll**. The invitation lasts five minutes. Enrollment disconnects when complete.
6. **Start sharing.** Choose one CPU, 512 MiB RAM and one task if your computer can spare them. Finish setup and select **Allow datasets & start**. Confirm that the dashboard lists the worker online.
7. **Filter the sample.** Select **Create workload**, **Upload**, and **CSV**. Choose `data/regions.csv` from the extracted examples. Use the name `regions`, operation **Filter records**, field `region`, comparison **Equals**, and value `west`. Leave the other settings at their defaults and select **Submit workload**.
8. **Check the download.** Open the completed workload and download its result. Compare with `expected/regions-west.csv`. The file should contain the header and records 1 and 3, in order.

```csv
id,region,amount
1,west,2
3,west,4
```

Select **Stop** in GRID Worker, then **Stop services** in GRID Controller. The controller keeps its profile and data. See the guide ZIP for removal and backup instructions.
