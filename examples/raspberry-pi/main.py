"""SmartIoT MQTT board example. Read configuration from stdin, never from command arguments."""
from collections import OrderedDict
import json
import re
import signal
import ssl
import sys
from threading import Event, Lock
import time

import paho.mqtt.client as mqtt


class Switch:
    """A virtual switch. Replace apply with a board-specific implementation for a connected output."""

    def __init__(self):
        self.value = False
        self.started = time.monotonic()
        self.seen = OrderedDict()

    def apply(self, value):
        self.value = value

    def properties(self):
        return {"sw": self.value, "uptime": int(time.monotonic() - self.started)}

    def receive(self, kind, payload):
        if len(payload) > 2048:
            return
        try:
            data = json.loads(payload.decode("utf-8"))
        except (UnicodeError, ValueError, RecursionError):
            return
        if not isinstance(data, dict):
            return
        no = data.get("no")
        if type(no) is not str or not 1 <= len(no) <= 64:
            return
        if no in self.seen:
            return self.seen[no]
        props = data.get("props")
        reply = {"no": no, "ok": False, "msg": "unsupported command"}
        if (kind == data.get("kind") == "property" and isinstance(props, dict)
                and set(props) == {"sw"} and type(props["sw"]) is bool):
            try:
                self.apply(props["sw"])
                reply = {"no": no, "ok": True}
            except OSError:
                reply["msg"] = "output failed"
        self.seen[no] = reply
        if len(self.seen) > 32:
            self.seen.popitem(last=False)
        return reply


def start(conf):
    product, device = conf["product"], conf["device"]
    if not all(re.fullmatch(r"[A-Za-z0-9_.:-]{1,64}", x) for x in (product, device)):
        raise ValueError()
    if not isinstance(conf["secret"], str) or not conf["secret"] or not conf["host"]:
        raise ValueError()
    host = conf["host"]
    lab = conf.get("lab") is True
    port = int(conf.get("port", 1883 if lab else 8883))
    if not 0 < port <= 65535:
        raise ValueError()
    prefix = f"iot/{product}/{device}/"
    api = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=device, protocol=mqtt.MQTTv311)
    api.username_pw_set(product + "/" + device, conf["secret"])
    if not lab:
        api.tls_set_context(ssl.create_default_context(cafile=conf.get("caFile")))
    api.reconnect_delay_set(min_delay=1, max_delay=60)
    api.max_queued_messages_set(24)

    output = Switch()
    stop = Event()
    lock = Lock()

    def send(kind, body):
        api.publish(prefix + "up/" + kind, json.dumps(body, separators=(",", ":")), qos=1)

    def connected(client, userdata, flags, reason, properties):
        if reason.is_failure:
            return
        client.subscribe(prefix + "down/#", qos=1)
        send("info", {"info": {"version": "1.0.0", "board": "Raspberry Pi"}})
        with lock:
            send("property", output.properties())

    def received(client, userdata, message):
        if message.retain or message.topic not in (prefix + "down/property", prefix + "down/service"):
            return
        with lock:
            result = output.receive(message.topic.rsplit("/", 1)[1], message.payload)
            if result:
                send("reply", result)
                if result["ok"]:
                    send("property", output.properties())

    api.on_connect = connected
    api.on_message = received
    signal.signal(signal.SIGINT, lambda *_: stop.set())
    signal.signal(signal.SIGTERM, lambda *_: stop.set())
    api.connect_async(host, port, keepalive=60)
    api.loop_start()
    try:
        while not stop.wait(30):
            if api.is_connected():
                with lock:
                    send("property", output.properties())
    finally:
        api.disconnect()
        api.loop_stop()


if __name__ == "__main__":
    try:
        start(json.load(sys.stdin))
    except (ValueError, KeyError, OSError, TypeError, OverflowError):
        sys.exit("Check the private configuration and the MQTT TLS certificate.")
