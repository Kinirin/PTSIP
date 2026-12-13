"""Experiment-only selector. Each variant executes the entire original suite."""
import json
import os
import re
import unittest
from pathlib import Path
from urllib.request import Request, urlopen

import yaml
from snapshot import SnapshotTests, verify_snapshot

BRANCH = "experiment/ptsip-verification-optimization"
WORKFLOW = ".github/workflows/tooling-test.yml"
PHASES = ("cold", "warm", "warm2")
ORDER = ("execution-rust", "profile", "authority", "validation-rust",
         "discovery-rust", "projection-rust", "history")
VARIANTS = {
    "baseline": (6, False, ["all"]),
    "wide": (7, False, ["all"]),
    "reuse": (7, True, ["all"]),
    "split": (8, True, ["observation", "remaining"]),
}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def matrix(variant):
    return {"include": [
        {"scope": scope, "shard": shard}
        for scope in ORDER
        for shard in (VARIANTS[variant][2] if scope == "profile" else ["all"])
    ]}


def test_step(scope):
    if scope == "profile":
        return "Verify official Profile contracts and reject retired Draft operations"
    if scope == "history":
        return "Verify the registered history implementation"
    return "Execute configured native work checks"


def verify_baseline(run, jobs, sha, run_id, title="Windows final time / baseline"):
    require(run.get("id") == run_id and run.get("head_sha") == sha,
            "baseline run/SHA mismatch")
    require(run.get("head_branch") == BRANCH and run.get("event") == "workflow_dispatch",
            "baseline branch/event mismatch")
    require(run.get("path", "").split("@")[0] == WORKFLOW, "baseline workflow mismatch")
    require(run.get("display_title") == title,
            "not the new experiment baseline")
    require(run.get("status") == "completed" and run.get("conclusion") == "success"
            and run.get("run_attempt") == 1, "baseline must pass on attempt one")
    expected = {
        f"{p} / windows / final-time / {s} / all / {p} / {s} / windows-2025": s
        for p in PHASES for s in ORDER
    }
    seen = set()
    selectors = 0
    for job in jobs:
        name = job.get("name")
        if name == "Windows final time selection":
            require(job.get("conclusion") == "success", "selector failed")
            selectors += 1
        elif name in expected:
            require(name not in seen, "duplicate verification job")
            require(job.get("conclusion") == "success" and job.get("status") == "completed"
                    and "windows-2025" in job.get("labels", []) and job.get("runner_name"),
                    "baseline verification did not succeed on Windows")
            steps = {x["name"]: x["conclusion"] for x in job.get("steps", [])}
            require(steps.get(test_step(expected[name])) == "success"
                    and steps.get("Verify expected cache state after actual verification") == "success",
                    "baseline test/cache evidence missing")
            seen.add(name)
        else:
            require(job.get("conclusion") == "skipped", "unexpected active job")
    require(seen == set(expected) and selectors == 1, "incomplete baseline evidence")


class SelectionTests(unittest.TestCase):
    def test_matrix(self):
        for variant in VARIANTS:
            entries = matrix(variant)["include"]
            self.assertEqual(len(entries), 8 if variant == "split" else 7)
            self.assertEqual({e["scope"] for e in entries}, set(ORDER))
            self.assertEqual(len({(e["scope"], e["shard"]) for e in entries}), len(entries))
            self.assertEqual([e["shard"] for e in entries if e["scope"] == "profile"],
                             VARIANTS[variant][2])

    def test_baseline(self):
        run = dict(id=1, head_sha="a"*40, head_branch=BRANCH, event="workflow_dispatch",
                   path=WORKFLOW, display_title="Windows final time / baseline",
                   status="completed", conclusion="success", run_attempt=1)
        jobs = [dict(name="Windows final time selection", conclusion="success")]
        for p in PHASES:
            for s in ORDER:
                jobs.append(dict(
                    name=f"{p} / windows / final-time / {s} / all / {p} / {s} / windows-2025",
                    status="completed", conclusion="success", labels=["windows-2025"],
                    runner_name="synthetic",
                    steps=[dict(name=test_step(s), conclusion="success"),
                           dict(name="Verify expected cache state after actual verification",
                                conclusion="success")]))
        verify_baseline(run, jobs, "a"*40, 1)
        for invalid in (jobs[:-1], jobs+[jobs[1]],
                        [jobs[0], dict(jobs[1], conclusion="failure"), *jobs[2:]]):
            with self.assertRaises(ValueError):
                verify_baseline(run, invalid, "a"*40, 1)
        for invalid in (dict(run, head_sha="b"*40), dict(run, run_attempt=2),
                        dict(run, display_title="Windows p6 order / baseline")):
            with self.assertRaises(ValueError):
                verify_baseline(invalid, jobs, "a"*40, 1)


def api(path):
    url = os.environ["GITHUB_API_URL"] + "/repos/" + os.environ["GITHUB_REPOSITORY"] + path
    request = Request(url, headers={"Authorization": "Bearer " + os.environ["GH_TOKEN"],
                                   "Accept": "application/vnd.github+json",
                                   "X-GitHub-Api-Version": "2022-11-28"})
    with urlopen(request, timeout=40) as response:
        return json.load(response)


def main():
    suite = unittest.TestSuite()
    for case in (SelectionTests, SnapshotTests):
        suite.addTests(unittest.defaultTestLoader.loadTestsFromTestCase(case))
    require(unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful(),
            "selector self-tests failed")
    cfg = yaml.safe_load(Path(".github/test_modes.yaml").read_text(encoding="utf-8"))
    config = cfg["benchmark_final_time"]
    native = cfg["work_modes"]["work-profile-native"]
    require(os.environ["GITHUB_REF"] == "refs/heads/" + BRANCH, "experiment branch only")
    require(not os.environ["OPTIONAL_PLATFORMS"] and not os.environ["ENGINE_VERIFICATION_RUN"],
            "publication/override forbidden")
    require(config["runner"] == "windows-2025" and tuple(config["phases"]) == PHASES
            and tuple(config["default_order"]) == ORDER, "configuration mismatch")
    require(native["branch"] == "refs/heads/" + config["source_branch"]
            and native["publication_authorized"] is False
            and set(native["checks"]) == set(ORDER)-{"history", "profile"}
            and tuple(native["priority"]) == ORDER, "native scope/authority mismatch")
    require(set(config["variants"]) == set(VARIANTS), "variant set mismatch")
    for name, (parallel, reuse, shards) in VARIANTS.items():
        require(config["variants"][name] == dict(max_parallel=parallel, profile_target_cache=reuse,
                                                  profile_shards=shards), "variant mismatch")
    source = verify_snapshot(config, os.environ["GITHUB_SHA"], api)
    target = os.environ["BENCH_TARGET"]
    if target == "baseline":
        variant = "baseline"
    else:
        match = re.fullmatch(r"(wide|reuse|split):([1-9][0-9]*)", target)
        require(match is not None, "target must be baseline or wide/reuse/split:<baseline-run-id>")
        variant, run_id = match[1], int(match[2])
        require(run_id != int(os.environ["GITHUB_RUN_ID"]), "cannot compare to current run")
        run = api("/actions/runs/" + str(run_id))
        page = api("/actions/runs/" + str(run_id) + "/jobs?filter=latest&per_page=100&page=1")
        require(page["total_count"] == len(page["jobs"]), "incomplete baseline job page")
        verify_baseline(run, page["jobs"], os.environ["GITHUB_SHA"], run_id)
    parallel = VARIANTS[variant][0]
    selection = matrix(variant)
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        print("matrix=" + json.dumps(selection, separators=(",", ":")), file=out)
        print("parallel=" + str(parallel), file=out)
        print("variant=" + variant, file=out)
    print("PTSIP_FINAL_TIME_SELECTION " + json.dumps(dict(
        target=target, source_sha=source, experiment_sha=os.environ["GITHUB_SHA"],
        max_parallel=parallel, matrix=selection), sort_keys=True))


if __name__ == "__main__":
    main()
