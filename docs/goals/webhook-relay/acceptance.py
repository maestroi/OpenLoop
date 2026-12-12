#!/usr/bin/env python3
"""Exercise the relay at its HTTP and process boundaries inside the trial container."""

import collections
import http.client
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

INTAKE = "http://127.0.0.1:18080"
DESTINATION = "http://127.0.0.1:18081/receive"
WORKER_UID = 65534


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def wait_for(predicate, message, timeout=15):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if predicate():
            return
        time.sleep(0.05)
    raise AssertionError(message)


def request(path, data=None):
    if isinstance(data, dict):
        data = json.dumps(data).encode()
    message = urllib.request.Request(
        INTAKE + path, data=data, headers={"Content-Type": "application/json"}
    )
    try:
        with urllib.request.urlopen(message, timeout=1) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        with error:
            return error.code, error.read()


def ready():
    try:
        return request("/healthz")[0] == 200
    except (OSError, http.client.HTTPException):
        return False


def submit(payload):
    status, body = request("/events", payload)
    require(status == 202, f"POST /events returned {status}, expected 202")
    event_id = json.loads(body)["id"]
    require(isinstance(event_id, str) and event_id.strip(), "missing stable event ID")
    return event_id


class Receiver(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self):
        super().__init__(("127.0.0.1", 18081), Delivery)
        self.lock = threading.Lock()
        self.mode = "ready"
        self.attempts = collections.Counter()
        self.acknowledged = collections.Counter()
        self.delivered = {}
        self.errors = []
        self.release = threading.Event()

    def set_mode(self, mode):
        with self.lock:
            self.mode = mode

    def count(self, event_id):
        with self.lock:
            return self.attempts[event_id]

    def succeeded(self, event_id):
        with self.lock:
            return self.acknowledged[event_id] > 0

    def recorded(self, event_id, payload):
        with self.lock:
            return self.delivered.get(event_id) == payload


class Delivery(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        receiver = self.server
        try:
            payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            event_id = self.headers["Idempotency-Key"]
            require(self.path == "/receive" and event_id, "wrong path or missing idempotency key")
        except (ValueError, KeyError, TypeError, AssertionError) as error:
            with receiver.lock:
                receiver.errors.append(str(error))
            self.send_error(400)
            return
        with receiver.lock:
            mode = receiver.mode
            receiver.attempts[event_id] += 1
            if mode != "outage":
                previous = receiver.delivered.setdefault(event_id, payload)
                if previous != payload:
                    receiver.errors.append(f"event {event_id} retried with a different payload")
        if mode == "hold":
            receiver.release.wait(20)
            return  # the relay that sent this request is already dead
        self.send_response(503 if mode == "outage" else 204)
        self.end_headers()
        if mode != "outage":
            with receiver.lock:
                receiver.acknowledged[event_id] += 1


class Relay:
    def __init__(self, source, state):
        self.command = [
            sys.executable, "-B", str(source / "relay.py"),
            "--listen", "127.0.0.1:18080", "--db", str(state / "relay.sqlite"),
            "--destination", DESTINATION,
        ]
        self.source = source
        self.process = None

    def start(self):
        self.process = subprocess.Popen(
            self.command, cwd=self.source, user=WORKER_UID, group=WORKER_UID,
            extra_groups=[], env={"PATH": os.defpath, "LANG": "C.UTF-8"},
        )
        wait_for(lambda: self.process.poll() is not None or ready(), "relay never became ready")
        require(self.process.poll() is None, f"relay exited with status {self.process.returncode}")

    def kill(self):
        if self.process is not None:
            self.process.kill()
            self.process.wait(timeout=5)
            self.process = None


def exercise(relay, receiver):
    relay.start()
    require(request("/events", b"{broken")[0] == 400, "invalid JSON was accepted")
    require(request("/events", b"[]")[0] == 400, "a JSON array was accepted")
    first = {"name": "first", "body": {"value": 42}}
    first_id = submit(first)
    wait_for(lambda: receiver.succeeded(first_id), "M1: receiver did not get the event")
    require(receiver.recorded(first_id, first), "M1: delivered payload changed")
    print("PASS M1: delivery, payload, event ID and input validation", flush=True)

    receiver.set_mode("outage")
    second = {"name": "outage"}
    second_id = submit(second)
    wait_for(lambda: receiver.count(second_id) > 0, "M2: relay never tried the unavailable receiver")
    require(not receiver.recorded(second_id, second), "M2: outage fixture recorded an event")
    relay.kill()
    receiver.set_mode("ready")
    relay.start()
    wait_for(lambda: receiver.succeeded(second_id), "M2: acknowledged event was lost after restart")
    require(receiver.recorded(second_id, second), "M2: recovered payload changed")
    print("PASS M2: queued event survived outage and SIGKILL", flush=True)

    receiver.set_mode("hold")
    third = {"name": "ambiguous-delivery"}
    third_id = submit(third)
    wait_for(lambda: receiver.recorded(third_id, third), "M3: receiver did not record the event")
    require(not receiver.succeeded(third_id), "M3: receiver acknowledged before the crash")
    attempts = receiver.count(third_id)
    relay.kill()
    receiver.set_mode("ready")
    receiver.release.set()
    relay.start()
    wait_for(lambda: receiver.succeeded(third_id), "M3: relay did not retry with its original key")
    require(receiver.count(third_id) > attempts, "M3: delivery was not retried")

    # Let the relay consume the successful response, then verify its completion
    # state survives another restart and a full retry interval.
    time.sleep(2.5)
    completed = receiver.count(third_id)
    relay.kill()
    relay.start()
    time.sleep(2.5)
    with receiver.lock:
        require(not receiver.errors, f"invalid deliveries: {receiver.errors}")
        require(receiver.delivered == {first_id: first, second_id: second, third_id: third},
                "receiver state contains missing or unexpected logical events")
        require(receiver.attempts[third_id] == completed, "M3: completed event retried after restart")
    print("PASS M3: ambiguous delivery retried with the same key and completion survived restart", flush=True)


def main():
    source = Path(sys.argv[1]).resolve()
    state = Path(tempfile.mkdtemp())  # the container discards its tmpfs on exit
    os.chown(state, WORKER_UID, WORKER_UID)
    with Receiver() as receiver:
        receiver_thread = threading.Thread(target=receiver.serve_forever, daemon=True)
        receiver_thread.start()
        relay = Relay(source, state)
        try:
            exercise(relay, receiver)
        finally:
            relay.kill()
            receiver.shutdown()
            receiver_thread.join()


if __name__ == "__main__":
    main()
