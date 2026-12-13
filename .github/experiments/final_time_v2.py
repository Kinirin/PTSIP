"""Second full-suite experiment, using B02 as the same-SHA control."""
import json
import os
import re
import unittest
from pathlib import Path
from urllib.parse import quote

import yaml
from final_time import (BRANCH, ORDER, PHASES, SelectionTests, api, require,
                        verify_baseline)

TITLE = "Windows final time v2 / baseline"
VARIANTS = {
    "baseline": {"worker": "reuse", "pipeline": False},
    "cli": {"worker": "cli-v2", "pipeline": False},
    "native": {"worker": "native-v2", "pipeline": False},
    "flow": {"worker": "flow-v2", "pipeline": True},
}


def parse_target(target):
    if target == "baseline":
        return target, None
    match = re.fullmatch(r"(cli|native|flow):([1-9][0-9]*)", target)
    require(match is not None, "target must be baseline or cli/native/flow:<baseline-run-id>")
    return match[1], int(match[2])


def matrix():
    return {"include": [{"scope": s, "shard": "all"} for s in ORDER]}


class V2Tests(unittest.TestCase):
    def test_selection(self):
        self.assertEqual(parse_target("baseline"), ("baseline", None))
        for variant in ("cli", "native", "flow"):
            self.assertEqual(parse_target(variant+":123"), (variant, 123))
        for value in ("reuse:123", "wide:123", "cli:0", "cli", "baseline:123"):
            with self.assertRaises(ValueError):
                parse_target(value)
        self.assertEqual(len(matrix()["include"]), 7)
        self.assertEqual({x["scope"] for x in matrix()["include"]}, set(ORDER))
        self.assertTrue(all(x["shard"] == "all" for x in matrix()["include"]))
        self.assertEqual([k for k, v in VARIANTS.items() if v["pipeline"]], ["flow"])

    def test_v2_baseline_title(self):
        # Existing verifier must reject old controls when v2 is requested.
        run = dict(id=1, head_sha="a"*40, head_branch=BRANCH, event="workflow_dispatch",
                   path=".github/workflows/tooling-test.yml",
                   display_title="Windows final time / baseline",
                   status="completed", conclusion="success", run_attempt=1)
        with self.assertRaisesRegex(ValueError, "not the new experiment baseline"):
            verify_baseline(run, [], "a"*40, 1, title=TITLE)


def main():
    suite = unittest.TestSuite()
    for case in (SelectionTests, V2Tests):
        suite.addTests(unittest.defaultTestLoader.loadTestsFromTestCase(case))
    require(unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful(),
            "selector self-tests failed")
    cfg = yaml.safe_load(Path(".github/test_modes.yaml").read_text(encoding="utf-8"))
    config = cfg["benchmark_final_time_v2"]
    native = cfg["work_modes"]["work-profile-native"]
    require(os.environ["GITHUB_REF"] == "refs/heads/" + BRANCH, "experiment branch only")
    require(not os.environ["OPTIONAL_PLATFORMS"] and not os.environ["ENGINE_VERIFICATION_RUN"],
            "publication/override forbidden")
    require(config["runner"] == "windows-2025" and tuple(config["phases"]) == PHASES
            and config["max_parallel"] == 7 and config["variants"] == VARIANTS,
            "v2 configuration mismatch")
    require(native["branch"] == "refs/heads/" + config["source_branch"]
            and native["publication_authorized"] is False
            and set(native["checks"]) == set(ORDER)-{"history", "profile"}
            and tuple(native["priority"]) == ORDER, "native scope/authority mismatch")
    source = api("/branches/" + quote(config["source_branch"], safe=""))["commit"]["sha"]
    require(source == config["source_sha"], "source HEAD changed; experiment must be reviewed")
    target = os.environ["BENCH_TARGET"]
    variant, run_id = parse_target(target)
    if run_id is not None:
        require(run_id != int(os.environ["GITHUB_RUN_ID"]), "cannot compare to current run")
        run = api("/actions/runs/" + str(run_id))
        page = api("/actions/runs/" + str(run_id) + "/jobs?filter=latest&per_page=100&page=1")
        require(page["total_count"] == len(page["jobs"]), "incomplete baseline job page")
        verify_baseline(run, page["jobs"], os.environ["GITHUB_SHA"], run_id, title=TITLE)
    choice = VARIANTS[variant]
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        print("matrix=" + json.dumps(matrix(), separators=(",", ":")), file=out)
        print("parallel=7", file=out)
        print("variant=" + choice["worker"], file=out)
        print("pipeline=" + str(choice["pipeline"]).lower(), file=out)
    print("PTSIP_FINAL_TIME_V2_SELECTION " + json.dumps(dict(
        target=target, source_sha=source, experiment_sha=os.environ["GITHUB_SHA"],
        matrix=matrix(), max_parallel=7, **choice), sort_keys=True))


if __name__ == "__main__":
    main()
