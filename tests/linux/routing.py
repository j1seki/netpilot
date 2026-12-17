"""Companion to routing.sh. All endpoints are in isolated network namespaces."""

import json
import os
import re
import socket
import struct
import subprocess
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

SERVER = "198.51.100.8"
SERVER6 = "2001:db8:abcd::8"
BASE = f"http://{SERVER}:8000"
API = "http://127.0.0.1:4545/api/"
FIRST, SECOND = "192.0.1.2", "192.0.2.2"
LOG = Path.home() / "requests.log"


def observed(kind, peer):
    with LOG.open("a") as output:
        print(kind, peer[0], file=output)


class Destination(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, body):
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.startswith("/down"):
            observed("download", self.client_address)
            self.reply(bytes(256 << 10))
        else:
            self.reply(self.client_address[0].encode())

    def do_POST(self):
        observed("upload", self.client_address)
        self.rfile.read(int(self.headers["Content-Length"]))
        self.reply(b"ok")


def game_server():
    # An echo service on the same isolated destination as the ping target.
    # Return the source address seen on the wire to verify application routing.
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as server:
        server.bind((SERVER, 7777))
        while True:
            data, peer = server.recvfrom(512)
            server.sendto(peer[0].encode() + b" " + data, peer)


def resolver():
    # Single A record, no other records. A private non-standard port lets
    # the test distinguish a rule's DNS from the address requested by the app.
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.bind((SERVER, 5353))
        while True:
            query, peer = sock.recvfrom(4096)
            observed("dns", peer)
            end = query.index(b"\x00", 12) + 5
            question = query[12:end]
            answer = b""
            if question[-4:] == b"\0\1\0\1":
                answer = struct.pack("!HHHIH", 0xC00C, 1, 1, 1, 4) + socket.inet_aton(SERVER)
            header = query[:2] + struct.pack("!HHHHH", 0x8180, 1, bool(answer), 0, 0)
            sock.sendto(header + question + answer, peer)


def api(path, data=None, method=None):
    req = Request(API + path, data=json.dumps(data).encode() if data is not None else None,
                  headers={"Origin": "wails://wails", "Content-Type": "application/json"},
                  method=method)
    try:
        with urlopen(req, timeout=16) as response:
            return json.load(response)
    except HTTPError as exc:
        raise AssertionError((path, exc.code, exc.read())) from exc


def wait_for(check, description):
    end = time.monotonic() + 14
    while time.monotonic() < end:
        try:
            if check():
                return
        except URLError:
            pass
        time.sleep(.15)
    raise AssertionError("Timed out waiting for " + description)


def source():
    with urlopen(BASE, timeout=4) as response:
        return response.read().decode()


def routes():
    return subprocess.check_output(["ip", "-4", "route", "show"])


def run_ping():
    wait_for(lambda: api("branding"), "headless API")
    ipv6 = os.environ.get("CHECK_IPV6") == "1"
    delay = os.environ.get("CHECK_DELAY") == "1"

    def measure(label, address, minimum):
        text = subprocess.check_output(["ping", "-n", "-c", "3", "-i", "0.2", "-W", "2", address], text=True)
        times = [float(ms) for ms in re.findall(r"time=([\d.]+) ms", text)]
        assert len(times) == 3 and (not delay or min(times) >= minimum), text
        print(f"PASS  {label} {address}  {sum(times) / len(times):.2f} ms")

    def silent(address):
        result = subprocess.run(["ping", "-n", "-c", "1", "-W", "1", address],
                                capture_output=True, text=True, timeout=4)
        assert result.returncode == 1 and "0 received" in result.stdout, result

    measure("Native", SERVER, 60)
    if ipv6:
        measure("Native IPv6", SERVER6, 60)
    api("mobile/settings", dict(mtu=1420, ipv6Mode="on" if ipv6 else "off",
        scheduling="balanced", adapter="link2", autoApply=False,
        probeTargetsV4=[f"{SERVER}:8000"], probeTargetsV6=[f"[{SERVER6}]:8000"] if ipv6 else []))
    api("netmerge/routing-mode", dict(mode="backup", primary="link1", secondary="link2"))
    api("netmerge/toggle", {"on": True})
    wait_for(lambda: api("netmerge/status").get("activeUplink") == "link1", "primary link")
    measure("Tunnel on primary", SERVER, 60)
    silent("198.51.100.99")
    if ipv6:
        wait_for(lambda: any(n["State6"] == "up" for n in api("netmerge/status")["nics"]), "IPv6 link")
        measure("IPv6 tunnel", SERVER6, 30)
        silent("2001:db8:abcd::99")
    api("netmerge/routing-mode", dict(mode="backup", primary="link2", secondary="link1"))
    wait_for(lambda: api("netmerge/status").get("activeUplink") == "link2", "secondary link")
    measure("Tunnel after switch", SERVER, 30)
    print("PASS  Unassigned destinations never answer locally")

    # Keep the fast link as the system default and pin this application's
    # game traffic to the slower one. A ping from a separate process should
    # follow the UDP flow, including after the application resumes sending.
    proc = next(p for p in api("applications") if p["pid"] == os.getpid())
    api("rules", dict(id="game", appPath=proc["executable"], enabled=True,
                      priority=20, preferredInterface="link1", fallbackInterface="link2"))
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as game:
        game.settimeout(4)
        game.connect((SERVER, 7777))
        for phase in ("active", "resumed"):
            if phase == "resumed":
                time.sleep(3.25)  # The engine expires idle peer affinity after 3 seconds.
            message = phase.encode()
            game.send(message)
            assert game.recv(512) == FIRST.encode() + b" " + message
            assert api("netmerge/status").get("activeUplink") == "link2"
            measure(f"Ping follows {phase} UDP over link1", SERVER, 60)

    api("netmerge/toggle", {"on": False})
    measure("Native after stop", SERVER, 60)


def run():
    wait_for(lambda: api("branding"), "headless API")
    wait_for(lambda: source() == FIRST, "first direct route")
    links = api("interfaces")
    assert {link["name"] for link in links if link["eligible"]} == {"link1", "link2"}, links
    assert all(not link["wanIp"] for link in links)
    mobile = dict(mtu=1420, ipv6Mode="off", scheduling="balanced", adapter="link2",
                  profile="hotspot-ipv4", autoApply=False, probeTargetsV4=[f"{SERVER}:8000"])
    api("mobile/settings", mobile)
    assert api("hotspot")["status"]["adapters"] == ["link2"]
    api("netmerge/routing-mode", dict(mode="backup", primary="link1", secondary="link2"))
    api("netmerge/toggle", {"on": True})
    status = lambda: api("netmerge/status")
    wait_for(lambda: len([s for s in status()["nics"] if s["State"] == "up"]) == 2, "both probes")
    assert status()["runningMtu"] == 1420 and status()["systemAppRules"]
    assert source() == FIRST
    api("netmerge/routing-mode", dict(mode="backup", primary="link2", secondary="link1"))
    wait_for(lambda: status()["activeAdapter"] == "link2 (Primary)", "live adapter switch")
    assert source() == SECOND
    print("PASS  Live switching, custom probes and Mobile MTU")

    proc = next(p for p in api("applications") if p["pid"] == os.getpid())
    assert "commandLine" not in proc
    rule = dict(id="qa", appPath=proc["executable"], enabled=True, priority=20,
                preferredInterface="link1", fallbackInterface="link2",
                customDns=f"{SERVER}:5353", dataQuotaMb=20)
    api("rules", rule)
    inspection = {field: proc[field] for field in ("pid", "name", "executable")}
    inspection["destination"] = f"{SERVER}:8000"
    inspect = lambda: api("applications/inspect", inspection)
    assert inspect()["ruleMatches"][0]["result"] == "selected"
    assert api("applications/test-route", inspection)["adapter"] == "link1"
    assert source() == FIRST
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as udp:
        udp.settimeout(4)
        question = struct.pack("!HHHHHH", 12, 256, 1, 0, 0, 0) + b"\6device\4test\0\0\1\0\1"
        udp.sendto(question, ("203.0.113.12", 53))
        reply, address = udp.recvfrom(256)
        assert address == ("203.0.113.12", 53) and reply.endswith(socket.inet_aton(SERVER))
    assert "dns " + FIRST in LOG.read_text()
    wait_for(lambda: any(event.get("dnsQuestion", "").startswith("device.test.")
                         and event["adapter"] == "link1" and event["ruleId"] == "qa"
                         for event in inspect()["activity"]), "per-process DNS activity")
    assert f"{SERVER}:5353" in inspect()["dnsEndpoints"]
    wait_for(lambda: next(r["dataUsedMb"] for r in api("rules") if r["id"] == "qa") > 0, "usage attribution")
    print("PASS  Real process pin, Inspect, DNS redirect and usage")

    api("netmerge/socks", dict(action="start", address="127.0.0.1:0"))
    socks = status()["socksAddress"]
    api("rules", {**rule, "id": "proxy", "appPath": "", "appName": "curl"})
    command = ["curl", "-q", "-fsS", "--max-time", "5", "--socks5-hostname", socks, "http://device.test:8000"]
    assert subprocess.check_output(command).decode() == FIRST
    assert LOG.read_text().count("dns " + FIRST) >= 2
    print("PASS  SOCKS5 hostname lookup through the pinned adapter")

    results = api("speedtest/run", dict(adapters=["link2"], maxMB=1, durationSec=2,
                  streams=2, pingUrl=BASE, downUrl=BASE + "/down", upUrl=BASE + "/up"))
    assert len(results) == 1 and results[0]["adapter"] == "link2" and results[0]["grade"], results
    for kind in ("download", "upload"):
        assert kind + " " + SECOND in LOG.read_text() and kind + " " + FIRST not in LOG.read_text()
    print("PASS  Selected-link benchmark, download and upload")

    api("netmerge/routing-mode", dict(mode="backup", primary="link1", secondary="link2"))
    subprocess.run(["ip", "link", "set", "link1", "down"], check=True)
    wait_for(lambda: not any(n["Present"] and n["Name"] == "link1" for n in status()["nics"]), "link loss")
    assert status()["activeAdapter"] == "link2 (Backup Active)"
    assert source() == SECOND
    current = next(p for p in api("applications") if p["pid"] == os.getpid())
    assert current["assignedNic"] == "link2", current
    api("rules", {**rule, "fallbackInterface": ""})
    try:
        source()
    except (OSError, URLError):
        pass
    else:
        raise AssertionError("A strict pin leaked traffic onto the other link")
    subprocess.run(["ip", "link", "set", "link1", "up"], check=True)
    # There is no DHCP client here. Bringing a link down removed its default
    # route, so provide its gateway again like the OS does on reconnect.
    subprocess.run(["ip", "route", "replace", "default", "via", "192.0.1.1",
                    "dev", "link1", "metric", "1"], check=True)
    wait_for(lambda: any(n["Present"] and n["Name"] == "link1" and n["State"] == "up"
                         for n in status()["nics"]), "link recovery")
    assert status()["activeAdapter"] == "link1 (Primary)"
    assert source() == FIRST
    print("PASS  Fallback, strict blocking and recovery")

    # A policy edit cannot erase usage. Once capped, new flows must stop.
    api("rules", {**rule, "dataQuotaMb": 0.000001})
    assert next(r["dataUsedMb"] for r in api("rules") if r["id"] == "qa") > 0.000001
    try:
        source()
    except OSError:
        pass
    else:
        raise AssertionError("A quota-exceeded flow was accepted")
    api("rules/reset-usage", {"id": "qa"})
    assert source() == FIRST
    api("rules?id=qa", method="DELETE")
    assert source() == FIRST
    print("PASS  Quota enforcement, selective reset, removal and immediate return to primary")

    api("netmerge/socks", dict(action="stop"))

    # Simulate a network blocking the configured TCP check. A user-selected
    # DNS server on that same link should restore health without a restart.
    unreachable = {**mobile, "probeTargetsV4": [f"{SERVER}:1"]}
    api("mobile/settings", unreachable)
    wait_for(lambda: status()["activeAdapter"] == "No healthy adapter", "failed TCP probes")
    api("mobile/settings", {**unreachable, "internetCheck": "custom", "checkDns": [f"{SERVER}:5353"]})
    wait_for(lambda: len([s for s in status()["nics"] if s["State"] == "up"]) == 2, "DNS probes")
    assert source() == FIRST and "dns " + SECOND in LOG.read_text()
    assert status()["activeUplink"] == "link1"
    print("PASS  Recovery with alternative DNS checks on both links")

    api("netmerge/toggle", {"on": False})
    assert not status()["isRunning"] and not status()["socksRunning"]


if __name__ == "__main__":
    host_ns = os.environ.get("ORIGINAL_NET_NS")
    if not __debug__ or not host_ns or os.readlink("/proc/self/ns/net") == host_ns:
        sys.exit("Use routing.sh with Python assertions enabled")
    if sys.argv[1] == "gateway":
        Thread(target=game_server, daemon=True).start()
        Thread(target=resolver, daemon=True).start()
        if os.environ.get("CHECK_IPV6") == "1":
            class IPv6Server(ThreadingHTTPServer):
                address_family = socket.AF_INET6
            Thread(target=IPv6Server((SERVER6, 8000), Destination).serve_forever, daemon=True).start()
        for probe in ("1.1.1.1", "8.8.8.8"):
            listener = ThreadingHTTPServer((probe, 443), Destination)
            Thread(target=listener.serve_forever, daemon=True).start()
        ThreadingHTTPServer((SERVER, 8000), Destination).serve_forever()
    else:
        before = routes()
        app = subprocess.Popen([sys.argv[1], "-headless", "-mode", "live"])
        try:
            if sys.argv[2:] == ["--ui"]:
                wait_for(lambda: api("branding"), "headless API")
                wait_for(lambda: source() == FIRST, "first direct route")
                subprocess.run(["node", Path(__file__).with_name("desktop.cjs")], check=True)
            elif sys.argv[2:] == ["--ping"]:
                run_ping()
            else:
                run()
        finally:
            app.terminate()
            app.wait(timeout=12)
        assert app.returncode == 0 and routes() == before, (before, routes())
        print("PASS  Clean stop and original routing table restored")
