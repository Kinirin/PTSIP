"""Verify immutable experiment lineage without consulting a moving branch head."""
import re
import unittest


def verify_snapshot(config, experiment_sha, api):
    source_sha = config["source_sha"]
    if not all(isinstance(sha, str) and re.fullmatch(r"[0-9a-f]{40}", sha)
               for sha in (source_sha, experiment_sha)):
        raise ValueError("invalid pinned snapshot SHA")
    comparison = api("/compare/" + source_sha + "..." + experiment_sha)
    if (comparison.get("base_commit", {}).get("sha") != source_sha
            or comparison.get("merge_base_commit", {}).get("sha") != source_sha
            or comparison.get("behind_by") != 0
            or comparison.get("status") not in ("ahead", "identical")):
        raise ValueError("experiment does not descend from pinned source snapshot")
    return source_sha


class SnapshotTests(unittest.TestCase):
    def test_pinned_lineage(self):
        source = "a" * 40
        experiment = "b" * 40
        calls = []

        def api(path):
            calls.append(path)
            return dict(base_commit={"sha": source}, merge_base_commit={"sha": source},
                        behind_by=0, status="ahead")

        self.assertEqual(verify_snapshot({"source_sha": source}, experiment, api), source)
        self.assertEqual(calls, ["/compare/" + source + "..." + experiment])

    def test_reject_invalid_lineage(self):
        source = "a" * 40
        experiment = "b" * 40
        good = dict(base_commit={"sha": source}, merge_base_commit={"sha": source},
                    behind_by=0, status="ahead")
        for bad in (dict(good, base_commit={"sha": experiment}),
                    dict(good, merge_base_commit={"sha": experiment}),
                    dict(good, behind_by=1), dict(good, status="diverged"), {}):
            with self.assertRaises(ValueError):
                verify_snapshot({"source_sha": source}, experiment, lambda _: bad)
        with self.assertRaises(ValueError):
            verify_snapshot({"source_sha": "main"}, experiment, lambda _: good)
