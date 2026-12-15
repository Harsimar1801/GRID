"""Check a worker connection with verified TLS, or inspect health on the controller."""
import argparse
import json
from pathlib import Path
import socket
import ssl
import sys
from uuid import UUID

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import API, address, api_options, docker_check, image_pin, main, now


def check_tls(args):
    host, port = address(args.rpc)
    context = ssl.create_default_context(cafile=str(args.bundle / "ca.pem"))
    context.minimum_version = ssl.TLSVersion.TLSv1_3
    context.set_alpn_protocols(["h2"])
    context.load_cert_chain(str(args.bundle / "worker.pem"), str(args.bundle / "worker.key"))
    with socket.create_connection((host, port), timeout=5) as stream:
        with context.wrap_socket(stream, server_hostname=host) as channel:
            if channel.selected_alpn_protocol() != "h2":
                raise ValueError("listener did not negotiate gRPC HTTP/2")
            # The HTTP/2 server preface starts with SETTINGS. Reading also
            # surfaces a server-side TLS alert after the client handshake.
            if not channel.recv(9):
                raise ValueError("controller closed before HTTP/2 setup")
            print(f"Verified {channel.version()} and HTTP/2 at {host}:{port}. Check registration on the controller.")


def cluster(args):
    api = API(args.http, args.token_file)
    state = {"at": now(), "ready": api.request("GET", "/readyz", handler=lambda r: r.status),
             "cluster": api.request("GET", "/v1/cluster"), "workers": api.request("GET", "/v1/workers"),
             "overview": api.request("GET", "/v1/console/overview")}
    if args.job:
        job = str(UUID(args.job))
        state.update(job=api.request("GET", "/v1/jobs/" + job),
                     eta=api.request("GET", "/v1/jobs/" + job + "/eta"),
                     activity=api.request("GET", "/v1/console/activity?job=" + job))
    print(json.dumps(state, indent=2))


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    local = sub.add_parser("cluster")
    api_options(local)
    local.add_argument("--job")
    worker = sub.add_parser("tls")
    worker.add_argument("--rpc", required=True)
    worker.add_argument("--bundle", required=True, type=Path)
    sub.add_parser("docker")
    args = parser.parse_args()
    if args.command == "tls":
        check_tls(args)
    elif args.command == "cluster":
        cluster(args)
    else:
        docker_check()
        print("Local Linux cgroup v2 runtime supports configured limits. Workload image:", image_pin())


if __name__ == "__main__":
    main(cli)
