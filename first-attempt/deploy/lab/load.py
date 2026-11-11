#!/usr/bin/env python3
"""Sends steady traffic to the lab's hosts and reports what a user would see.

Every few seconds it prints, for each host, how many requests were sent,
how many failed, the p95 latency and which versions answered. At the end it
prints the longest stretch during which a host was failing, which is the
outage a user would have felt during a release.

    ./load.py                       all four hosts, 10 requests a second each, for two minutes
    ./load.py -rate 50 -seconds 300 production
    ./load.py http://example.com/   any address
"""

import argparse
import json
import threading
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor

HOSTS = {
    "staging": "http://13-202-96-71.sslip.io/",
    "canary": "http://16-4-10-205.sslip.io/",
    "host-1": "http://43-205-223-21.sslip.io/",
    "host-2": "http://13-207-18-137.sslip.io/",
}
GROUPS = {"production": ["host-1", "host-2"], "all": list(HOSTS)}


def ask(url):
    """One request: (succeeded, milliseconds, version that answered)."""
    start = time.monotonic()
    try:
        with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "ras-lab-load"}), timeout=3) as res:
            body = res.read()
            ok = res.status < 400
        try:
            version = json.loads(body).get("version", "?")
        except ValueError:
            version = "?"
    except Exception:  # refused, timed out, reset or an error status: all are a failure to the user
        ok, version = False, "-"
    return ok, (time.monotonic() - start) * 1000, version


def p95(values):
    return sorted(values)[int(len(values) * 0.95)] if values else 0.0


def main():
    parser = argparse.ArgumentParser(description="Send steady traffic to the lab's hosts.")
    parser.add_argument("targets", nargs="*", default=["all"], help="host names, 'production', 'all', or addresses")
    parser.add_argument("-rate", type=float, default=10, help="requests a second to each host")
    parser.add_argument("-seconds", type=int, default=120, help="how long to run")
    parser.add_argument("-every", type=int, default=5, help="seconds between reports")
    args = parser.parse_args()

    targets = {}
    for name in args.targets:
        for host in GROUPS.get(name, [name]):
            targets[host if host in HOSTS else host.split("//")[-1].strip("/")] = HOSTS.get(host, host)

    lock = threading.Lock()
    results = {name: [] for name in targets}  # (seconds since start, ok, ms, version)
    began = time.monotonic()

    def record(name, at, future):
        ok, ms, version = future.result()
        with lock:
            results[name].append((at, ok, ms, version))

    pool = ThreadPoolExecutor(max_workers=64)
    reported, tick = 0, 0
    print(f"{args.rate:g} requests a second to each of: {', '.join(targets)}, for {args.seconds} s")
    while (now := time.monotonic() - began) < args.seconds:
        for name, url in targets.items():
            pool.submit(ask, url).add_done_callback(lambda f, name=name, at=now: record(name, at, f))
        tick += 1
        time.sleep(max(0, began + tick / args.rate - time.monotonic()))
        if now - reported >= args.every:
            with lock:
                line = []
                for name in targets:
                    recent = [r for r in results[name] if r[0] >= reported]
                    failed = sum(1 for r in recent if not r[1])
                    versions = sorted({r[3] for r in recent if r[1]})
                    line.append(f"{name} {len(recent) - failed}/{len(recent)} ok p95 {p95([r[2] for r in recent if r[1]]):.0f}ms {'+'.join(versions) or 'DOWN'}")
            print(f"{int(now):4d}s  " + "  |  ".join(line), flush=True)
            reported = now
    pool.shutdown(wait=True)

    print("\nWhat a user would have seen:")
    for name in targets:
        rows = sorted(results[name])
        failed = [r for r in rows if not r[1]]
        # The longest run of failures with no success in between.
        longest, start = 0.0, None
        for at, ok, _, _ in rows:
            if not ok:
                start = at if start is None else start
                longest = max(longest, at - start)
            else:
                start = None
        versions = []
        for r in rows:
            if r[1] and (not versions or versions[-1] != r[3]):
                versions.append(r[3])
        share = 100 * len(failed) / len(rows) if rows else 0
        print(f"  {name:8} {len(rows)} requests, {len(failed)} failed ({share:.2f}%), longest outage {longest:.1f} s, "
              f"p95 {p95([r[2] for r in rows if r[1]]):.0f} ms, versions in order: {' -> '.join(versions) or 'none'}")


if __name__ == "__main__":
    main()
