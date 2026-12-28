import json
import unittest
from main import Switch


class TestSwitch(unittest.TestCase):
    def test_duplicate_and_invalid(self):
        switch = Switch()
        command = {"no": "one", "kind": "property", "props": {"sw": True}}
        def send():
            return switch.receive("property", json.dumps(command).encode())
        self.assertTrue(send()["ok"])
        command["props"]["sw"] = False
        self.assertTrue(send()["ok"])
        self.assertTrue(switch.value)
        command["no"] = "two"
        command["props"]["sw"] = "false"
        self.assertFalse(send()["ok"])
        self.assertTrue(switch.value)
        command["props"]["sw"] = False
        self.assertFalse(send()["ok"])
        command["no"] = "three"
        self.assertTrue(send()["ok"])
        self.assertFalse(switch.value)
        for payload in (b"{", b"[]", b"{}", b"0", b"\xff", b" " * 3000):
            self.assertIsNone(switch.receive("property", payload))
