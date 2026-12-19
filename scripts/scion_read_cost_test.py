import unittest

from scion_read_cost import seconds, summarize, trace


def event(name, fields, assignment="a"):
    return (f"INFO collaboration {name} start_ms=1000 assignment={assignment} "
            f"revision=2 stage=finish {fields}")


class ReadCostTest(unittest.TestCase):
    def test_duration(self):
        self.assertAlmostEqual(seconds("1m1.25s"), 61.25)
        self.assertAlmostEqual(seconds("873.459µs"), .000873459)
        self.assertEqual(seconds("0s"), 0)
        with self.assertRaises(ValueError):
            seconds("1msjunk")

    def test_interleaved_steps(self):
        groups, coverage = summarize([
            event("platform", "kind=read operation=branch offset=0s elapsed=1s failed=false"),
            event("platform", "kind=read operation=branch offset=500ms elapsed=1s failed=true", "b"),
            event("dispatch", "elapsed=2s failed=true", "b"),
            event("platform", "kind=write operation=close_task offset=1s elapsed=1s failed=false"),
            event("platform", "kind=verify operation=branch offset=2s elapsed=1s failed=false"),
            event("dispatch", "elapsed=3s failed=false"),
            event("dispatch", "elapsed=1ms failed=true", "c"),
            "INFO collaboration scope elapsed=1s failed=false",
            "INFO collaboration ready_skipped",
        ])
        self.assertEqual(coverage, 2.5)
        self.assertEqual(len(groups["combined", "branch"]), 3)
        self.assertEqual(groups["kind", "read"], [(1, True), (1, False)])
        for side in ("before", "after"):
            self.assertEqual(groups["close_task", side, "branch"], [(1, False)])
        self.assertEqual(groups["failed_without_calls", "finish"], [(.001, True)])
        self.assertEqual(groups["loop", "scope"], [(1, False)])
        self.assertEqual(groups["loop", "ready_skipped"], [(0, False)])
        self.assertNotIn(("loop", "ready"), groups)

    def test_merge_base_overlap_is_per_dispatch(self):
        groups, _ = summarize([
            event("platform", "kind=read operation=merge-base offset=500ms elapsed=1s failed=false"),
            event("platform", "kind=read operation=merge-base offset=0s elapsed=1s failed=false", "b"),
            event("platform", "kind=read operation=merge-base offset=0s elapsed=1s failed=false"),
            event("dispatch", "elapsed=2s failed=false"),
            event("dispatch", "elapsed=1s failed=false", "b"),
        ])
        self.assertEqual(groups["merge_base_overlap", "finish"], [(.5, False), (0, False)])

    def test_sequence_counts_only_first_ancestor_call(self):
        groups, _ = summarize([
            event("platform", "kind=read operation=branch offset=0s elapsed=1s failed=false"),
            event("platform", "kind=read operation=merge-base offset=1s elapsed=2s failed=false"),
            event("platform", "kind=read operation=merge-base offset=3s elapsed=1s failed=false"),
            event("dispatch", "elapsed=4s failed=false"),
        ])
        self.assertEqual(groups["sequence", "finish/branch_then_merge-base"], [(2, False)])

    def test_review_sequence_and_explicit_purpose(self):
        def review_log(ops):
            lines = []
            for i, op in enumerate(ops):
                kind = "write" if op == "token_create" else "read"
                tag = "purpose=refresh " if i < 2 else ""
                lines.append(event("platform", f"{tag}kind={kind} operation={op} offset={i}s elapsed=1s failed=false"))
            lines.append(event("dispatch", "elapsed=20s failed=false"))
            return [line.replace("stage=finish", "stage=review_or_merge") for line in lines]

        pair = ["review_show", "branch"]
        ops = pair + ["branch"] + pair + ["inspect_claim"] + pair + ["token_create"]
        groups, _ = summarize(review_log(ops))
        self.assertEqual(groups["purpose", "review_or_merge", "refresh", "branch"], [(1, False)])
        for label in ("initial_pair", "candidate_pair", "guard_pair"):
            self.assertEqual(len(groups["sequence", "review_or_merge/" + label]), 2)
        groups, _ = summarize(review_log(pair))
        self.assertEqual(len(groups["sequence", "review_or_merge/refresh_only"]), 2)
        for unexpected in (ops[:-1], ["review_show"] + ops):
            groups, _ = summarize(review_log(unexpected))
            self.assertFalse(any(k[0] == "sequence" for k in groups))

    def test_trace_keeps_untimed_refusals_and_incomplete_calls(self):
        refusal, pending, wake = trace([
            event("begin", "wake=signal room=r control_revision=2"),
            event("gate", "reason=member_busy"),
            event("cleanup", "offset=1ms elapsed=1ms failed=false"),
            event("platform", "kind=read operation=branch offset=1ms elapsed=1s failed=true", "b"),
            event("dispatch", "elapsed=2ms failed=true wake=signal error_class=busy private=hidden"),
            "INFO collaboration wake room=r wake_ms=3000 source=ticker",
        ])
        self.assertEqual((refusal["gate"], refusal["end_ms"], refusal["calls"]), ("member_busy", 1002, []))
        self.assertEqual((refusal["room"], refusal["cleanup"][0]["elapsed_ms"]), ("r", 1))
        self.assertNotIn("private", refusal)
        self.assertNotIn("end_ms", pending)
        self.assertEqual(pending["calls"][0]["operation"], "branch")
        self.assertEqual(wake["source"], "ticker")

    def test_missing_dispatch(self):
        with self.assertRaisesRegex(ValueError, "incomplete"):
            summarize([event("platform", "kind=read operation=log offset=0s elapsed=1s failed=false")])


if __name__ == "__main__":
    unittest.main()
