"""Rebaseline selector: pin the reconstructed source tree and successful predecessors."""
import json
import os
import re
import unittest
from pathlib import Path
from urllib.request import Request, urlopen
import yaml

BRANCH = "experiment/ptsip-verification-optimization"
SCOPES = ("execution-rust", "profile", "authority", "validation-rust",
          "discovery-rust", "projection-rust", "history")
RUNNERS = ("windows-2025", "ubuntu-24.04")
TITLE = "Rebaseline / "
SELECTOR = "Rebaseline selection"
VARIANTS = {"r00":[4,4,False,False],"r01":[6,6,False,False],"r02":[7,6,False,False],"r03":[4,4,True,False],"r04":[4,4,False,True],"r05":[4,4,True,True],"r06":[7,6,True,True]}


def need(ok, reason):
    if not ok:
        raise ValueError(reason)


def api(path):
    request = Request(os.environ["GITHUB_API_URL"] + "/repos/" +
                      os.environ["GITHUB_REPOSITORY"] + path,
                      headers={"Authorization": "Bearer " + os.environ["GH_TOKEN"],
                               "Accept": "application/vnd.github+json",
                               "X-GitHub-Api-Version": "2022-11-28"})
    with urlopen(request, timeout=40) as response:
        return json.load(response)


def parse(target):
    m = re.fullmatch(r"(r0[0-6]):(cold|warm|warm2)(?::([1-9][0-9]*))?", target)
    need(m is not None, "invalid benchmark target")
    v, p, prior = m.groups()
    need((prior is None) == (v == "r00" and p == "cold"), "invalid predecessor")
    return v, p, int(prior) if prior else None


def expected_jobs():
    result = {}
    for runner in RUNNERS:
        for scope in SCOPES:
            if scope == "history":
                name, step = "Product contract history / " + runner, "Verify the registered history implementation"
            elif scope == "profile":
                name, step = "Product Profile retirement / " + runner, "Verify official Profile contracts and reject retired Draft operations"
            else:
                name, step = "Native work verification / " + scope + " / " + runner, "Execute configured native work checks"
            result[name] = (runner, step)
    return result


def verify_run(run, jobs, run_id, sha, variant, phase):
    need(run.get("id") == run_id and run.get("head_sha") == sha
         and run.get("head_branch") == BRANCH and run.get("event") == "workflow_dispatch"
         and run.get("path", "").split("@")[0] == ".github/workflows/tooling-test.yml"
         and run.get("status") == "completed" and run.get("conclusion") == "success"
         and run.get("run_attempt") == 1, "predecessor identity or success mismatch")
    title = run.get("display_title", "")
    need(title.startswith(TITLE), "predecessor mode mismatch")
    v, p, prior = parse(title[len(TITLE):])
    need((v, p) == (variant, phase), "predecessor variant/phase mismatch")
    expected = expected_jobs()
    active = [j for j in jobs if j.get("conclusion") != "skipped"]
    names = [j["name"] for j in active]
    need(len(names) == 15 and set(names) == set(expected) | {SELECTOR},
         "missing or extra actual jobs")
    for job in active:
        need(job.get("conclusion") == "success" and job.get("status") == "completed",
             "predecessor job not successful")
        if job["name"] != SELECTOR:
            runner, step = expected[job["name"]]
            steps = {s["name"]: s["conclusion"] for s in job.get("steps", [])}
            need(runner in job.get("labels", []) and job.get("runner_name")
                 and steps.get(step) == "success", "actual verification proof missing")
    return prior


def predecessor(run_id, sha, variant, phase):
    need(run_id != int(os.environ["GITHUB_RUN_ID"]), "self reference")
    run = api("/actions/runs/" + str(run_id))
    page = api("/actions/runs/" + str(run_id) + "/jobs?per_page=100&filter=latest")
    need(page["total_count"] == len(page["jobs"]), "incomplete jobs")
    return verify_run(run, page["jobs"], run_id, sha, variant, phase)


def lineage(cfg, sha):
    source, sync = cfg["source_sha"], cfg["sync_sha"]
    need(all(re.fullmatch(r"[0-9a-f]{40}", x) for x in (source, sync, sha)),
         "invalid snapshot identity")
    original, snapshot = api("/git/commits/" + source), api("/git/commits/" + sync)
    need(original["tree"]["sha"] == snapshot["tree"]["sha"], "source tree mismatch")
    relation = api("/compare/" + sync + "..." + sha)
    need(relation["base_commit"]["sha"] == sync
         and relation["merge_base_commit"]["sha"] == sync and relation["behind_by"] == 0,
         "snapshot is not ancestor")


class Tests(unittest.TestCase):
    def test_parse(self):
        self.assertEqual(parse("r00:cold"), ("r00", "cold", None))
        self.assertEqual(parse("r06:cold:42"), ("r06", "cold", 42))
        self.assertEqual(parse("r04:warm2:10"), ("r04", "warm2", 10))
        for target in ("r01:cold", "r00:cold:1", "r00:warm", "r07:cold:1", "r00:warm:0"):
            with self.assertRaises(ValueError):
                parse(target)

    def test_evidence(self):
        run = dict(id=42, head_sha="a"*40, head_branch=BRANCH,
                   event="workflow_dispatch", path=".github/workflows/tooling-test.yml",
                   status="completed", conclusion="success", run_attempt=1,
                   display_title=TITLE+"r00:cold")
        jobs = [dict(name=SELECTOR, conclusion="success", status="completed")]
        for name, (runner, step) in expected_jobs().items():
            jobs.append(dict(name=name, conclusion="success", status="completed",
                             labels=[runner], runner_name="test", steps=[
                                 dict(name=step, conclusion="success")]))
        self.assertIsNone(verify_run(run, jobs, 42, "a"*40, "r00", "cold"))
        for bad in (jobs[:-1], jobs+[jobs[1]], [jobs[0], dict(jobs[1], steps=[]), *jobs[2:]]):
            with self.assertRaises(ValueError):
                verify_run(run, bad, 42, "a"*40, "r00", "cold")
        with self.assertRaises(ValueError):
            verify_run(dict(run, run_attempt=2), jobs, 42, "a"*40, "r00", "cold")


def main():
    need(unittest.TextTestRunner(verbosity=2).run(
        unittest.defaultTestLoader.loadTestsFromTestCase(Tests)).wasSuccessful(), "selector tests failed")
    env = os.environ
    need(env["GITHUB_REF"] == "refs/heads/" + BRANCH
         and env["BENCH_MODE"] == "benchmark-rebaseline"
         and not env["OPTIONAL_PLATFORMS"] and not env["ENGINE_VERIFICATION_RUN"],
         "experiment-only mode; no publication overrides")
    registry = yaml.safe_load(Path(".github/test_modes.yaml").read_text(encoding="utf-8"))
    cfg = registry["benchmark_rebaseline"]
    native = registry["work_modes"]["work-profile-native"]
    need(native["branch"] == "refs/heads/" + cfg["source_branch"]
         and native["publication_authorized"] is False
         and tuple(native["priority"]) == SCOPES
         and native["matrix_max_parallel"] == 4
         and set(native["checks"]) == set(SCOPES)-{"history", "profile"}, "native responsibilities mismatch")
    need(cfg["variants"] == {v: dict(zip(("windows", "ubuntu", "profile_target", "cli"), x))
                            for v, x in VARIANTS.items()}, "variant configuration mismatch")
    sha = env["GITHUB_SHA"]
    lineage(cfg, sha)
    variant, phase, prior = parse(env["BENCH_TARGET"])
    series = int(env["GITHUB_RUN_ID"])
    if phase == "cold":
        if variant != "r00":
            predecessor(prior, sha, "r00", "warm2")
    elif phase == "warm":
        predecessor(prior, sha, variant, "cold")
        series = prior
    else:
        series = predecessor(prior, sha, variant, "warm")
        predecessor(series, sha, variant, "cold")
    w, u, target, cli = VARIANTS[variant]
    outputs = dict(windows=w, ubuntu=u, profile_target=str(target).lower(),
                   cli=str(cli).lower(), series=series, variant=variant, phase=phase)
    with open(env["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        for k, v in outputs.items():
            print(f"{k}={v}", file=out)
    print("PTSIP_REBASELINE " + json.dumps(dict(outputs, source_sha=cfg["source_sha"],
          experiment_sha=sha, predecessor=prior), sort_keys=True))


if __name__ == "__main__":
    main()
