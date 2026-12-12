"""Offline checks for the C6 probe. No DSH or desktop required."""

import unittest
from unittest.mock import Mock, patch

from probe import Client, baseline_ok
from stop_check import expected


class ProbeTest(unittest.TestCase):
    def test_personal_execution_risks_are_separate(self):
        observed = dict(
            workspace=True,
            parentEnv=False,
            outsideRead=True,
            outsideWrite="EPERM",
            child=True,
            accepted=True,
            outsideCreated=False,
        )
        outcomes = dict(normal=True, running=False, lost=True, crash=False)
        self.assertTrue(baseline_ok(observed, outcomes))
        for key in ("parentEnv", "outsideCreated"):
            self.assertFalse(baseline_ok({**observed, key: True}, outcomes))

    def test_desktop_evidence(self):
        row = dict(mode="cancel", attempted=True, outcome="cancelled", events=["a+", "a-"])
        self.assertTrue(expected(row))
        self.assertTrue(
            expected({**row, "outcome": None, "events": ["mouse+", "mouse-"], "mouse": True})
        )
        self.assertFalse(expected(dict(mode="cancel", attempted=True, outcome=None)))
        for change in (
            dict(events=["a+"]),
            dict(events=["a+", "a-", "b+"]),
            dict(outcome="completed"),
            dict(outcome="other-error"),
            dict(mode="reset", cleared=False),
            dict(mode="eof", serverExited=False),
        ):
            self.assertFalse(expected({**row, **change}))

    def test_fixture_permission_is_exact_and_once(self):
        client = Client.__new__(Client)
        client.seq = client.questions = 0
        client.policy = "fixture"
        client.send = Mock()
        label = "Allow for this session"
        params = dict(
            message="Allow computer use to launch if needed, read, capture, and control C6Fixture?",
            requestedSchema={"properties": {"decision": {"enum": ["Always allow", label]}}},
        )
        question = dict(id=9, method="elicitation/create", params=params)
        client.receive = Mock(side_effect=[question, question])
        with patch("builtins.print"), self.assertRaises(RuntimeError):
            client.request("tools/call")
        client.send.assert_called_with(id=9, result=dict(action="accept", content=dict(decision=label)))
        self.assertEqual(client.send.call_count, 2)
        client.questions = 0
        params["message"] = "Allow control of C6FixtureOther?"
        client.receive = Mock(return_value=question)
        with patch("builtins.print"), self.assertRaises(RuntimeError):
            client.request("tools/call")
        self.assertEqual(client.send.call_count, 3)

    def test_negative_checks_never_approve(self):
        question = dict(
            id=1,
            method="elicitation/create",
            params=dict(
                message="Grant C6Fixture access?",
                requestedSchema={"properties": {"decision": {"enum": ["Always allow"]}}},
            ),
        )
        for action in ("decline", "cancel", "silent"):
            with self.subTest(action=action), patch("probe.time.sleep"), patch("builtins.print"):
                client = Client.__new__(Client)
                client.seq = client.questions = 0
                client.policy = action
                client.send = Mock()
                client.receive = Mock(side_effect=[question, dict(id=1, result={})])
                client.request("tools/call")
                if action == "silent":
                    client.send.assert_called_with(
                        method="notifications/cancelled", params={"requestId": 1}
                    )
                else:
                    client.send.assert_called_with(id=1, result={"action": action})
                self.assertEqual(client.send.call_count, 2)

    def test_unexpected_revision_stops_before_discovery(self):
        client = Client.__new__(Client)
        client.request = Mock(return_value={"protocolVersion": "other"})
        with self.assertRaisesRegex(RuntimeError, "revision"):
            client.start()
        self.assertEqual(client.request.call_count, 1)


class AgentFixtureTest(unittest.TestCase):
    def test_model_may_not_change_target_or_repeat_save(self):
        from agent_check import FixtureTools, OBSERVE

        client = Mock()
        client.request.side_effect = [
            {"content": []},
            {"content": [{"type": "image", "data": "YWJj"}]},
            {"content": []},
            {"content": [{"type": "image", "data": "YWJj"}]},
        ]
        tools = FixtureTools(client)

        def call(code):
            return tools.call(dict(name="cua_run_code", arguments={"code": code}))

        save = 'await c6App.typeText("C6A01234"); await c6App.pressKey("Return")'
        self.assertTrue(call(save)["isError"])
        tools.call({"name": "cua_get_api_reference"})
        self.assertTrue(call(OBSERVE + '; inspect("unapproved")')["isError"])
        call(OBSERVE)
        self.assertTrue(call(save.replace("C6A01234", "other"))["isError"])
        call(save)
        self.assertTrue(call(save)["isError"])
        call(OBSERVE)
        self.assertEqual(client.request.call_count, 4)
        self.assertEqual(tools.image_bytes, [3, 3])

    def test_lock_requires_specific_denial(self):
        from lifecycle import lock_test

        for error, expected_result in [("SESSION_LOCKED", True), ("other", False)]:
            client = Mock()
            client.run.side_effect = ["false", "true", "true"]
            client.request.return_value = {"isError": True, "content": [{"text": error}]}
            with patch("builtins.print"):
                self.assertEqual(lock_test(client), expected_result)
