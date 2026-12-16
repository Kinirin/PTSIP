"""Follow-up experiment only. All existing native verification obligations stay enabled."""
import json
import os
from pathlib import Path
import re
import runpy
import subprocess
import sys

CFG = json.loads(Path(__file__).with_name("followup.json").read_text(encoding="utf-8"))
BASE = runpy.run_path(str(Path(__file__).with_name("cli-comparison.py")))
need = BASE["need"]
cmd = BASE["cmd"]
api = BASE["api"]
KINDS = {"context", "discovery", "projection", "validation"}
STAGES = {"rust_clean", "rust_build", "cli_prepare", "engine_install", "package_copy"}


def parse(value):
    match = re.fullmatch(r"(s0[0-6]|d01):(cold|warm|warm2)(?::([1-9][0-9]*))?", value)
    need(match is not None, "invalid follow-up target")
    scenario, phase, prior = match.groups()
    need(scenario in CFG["scenarios"], "unknown scenario")
    need((phase == "cold") == (prior is None), "invalid predecessor")
    need(scenario != "d01" or phase == "cold", "diagnostic uses a separate fresh run")
    return scenario, phase, prior


def predecessor(run_id, scenario, phase):
    run = api(f"actions/runs/{run_id}")
    env = os.environ
    need(run["head_sha"] == env["GITHUB_SHA"] and run["head_branch"] == CFG["branch"]
         and run["event"] == "workflow_dispatch" and run["path"] == ".github/workflows/tooling-test.yml"
         and run["run_attempt"] == 1 and run["status"] == "completed" and run["conclusion"] == "success",
         "predecessor identity or verdict mismatch")
    title = run["display_title"]
    need(title.startswith("Follow-up / "), "wrong predecessor title")
    s, p, prior = parse(title.removeprefix("Follow-up / "))
    need((s, p) == (scenario, phase), "wrong predecessor scenario or phase")
    page = api(f"actions/runs/{run_id}/jobs?per_page=100&filter=latest")
    need(page["total_count"] <= 100, "incomplete job inventory")
    jobs = [j for j in page["jobs"] if j["conclusion"] != "skipped"]
    expected = BASE["expected_jobs"]() - {"CLI comparison selection"} | {"Follow-up selection"}
    need(len(jobs) == 15 and {j["name"] for j in jobs} == expected, "required jobs missing or duplicated")
    for job in jobs:
        name = job["name"]
        steps = {"Verify snapshot and predecessor"} if name == "Follow-up selection" else (
            {"Verify the registered history implementation"} if name.startswith("Product contract history") else
            {"Verify official Profile contracts and reject retired Draft operations", "Check CLI comparison evidence",
             "Collect follow-up Profile timing evidence"} if name.startswith("Product Profile retirement") else
            {"Execute configured native work checks"})
        passed = {s["name"] for s in job["steps"] if s["conclusion"] == "success"}
        need(job["conclusion"] == "success" and steps <= passed, "required step did not pass")
    return prior


def main():
    env = os.environ
    need(env["GITHUB_REF"] == "refs/heads/" + CFG["branch"]
         and env["GITHUB_EVENT_NAME"] == "workflow_dispatch" and env["GITHUB_RUN_ATTEMPT"] == "1",
         "experiment dispatch only; use a new run")
    need(cmd("git", "rev-parse", "HEAD") == env["GITHUB_SHA"], "checkout mismatch")
    need(cmd("git", "rev-parse", CFG["source_sha"] + "^{tree}") == CFG["source_tree"], "source tree mismatch")
    for parent in (CFG["source_sha"], CFG["experiment_base"]):
        subprocess.run(["git", "merge-base", "--is-ancestor", parent, "HEAD"], check=True)
    need(set(cmd("git", "diff", "--name-only", CFG["source_sha"], "HEAD").splitlines()) == set(CFG["allowed_diff"]),
         "unexpected divergence from pinned active source")
    scenario, phase, prior = parse(env["CLI_TARGET"])
    settings = CFG["scenarios"][scenario]
    if phase == "cold":
        series = env["GITHUB_RUN_ID"]
    elif phase == "warm":
        predecessor(prior, scenario, "cold")
        series = prior
    else:
        series = predecessor(prior, scenario, "warm")
        predecessor(series, scenario, "cold")
    outputs = dict(series=series, phase=phase, scenario=scenario,
                   variant="on" if settings["reuse"] else "off",
                   reuse=str(settings["reuse"]).lower(),
                   go_cache=settings["go_cache"], rust_cache=settings["rust_cache"],
                   target_cache=settings["target_cache"], diagnostic=str(settings["diagnostic"]).lower())
    with open(env["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        for key, value in outputs.items():
            print(f"{key}={value}", file=out)
    print("PTSIP_FOLLOWUP " + json.dumps({"source": CFG["source_sha"], "sha": env["GITHUB_SHA"],
                                           "slots": CFG["slots"], **outputs}, sort_keys=True))


def timing_rows(log):
    return [(kind, stage, int(ms)) for kind, stage, ms in re.findall(
        r"^\s*\S+\.go:\d+: PTSIP_PROFILE_TIMING kind=(\w+) stage=(\w+) elapsed_ms=(\d+)\s*$", log, re.M)]


def timing_evidence():
    log = (Path(os.environ["RUNNER_TEMP"]) / "native-profile-verification.log").read_text(encoding="utf-8")
    passed = set(re.findall(r"^\s*--- PASS: (Test\S+) \(", log, re.M))
    skipped = re.findall(r"^\s*--- SKIP: (Test\S+) \(", log, re.M)
    expected = set(CFG["profile_pass_reference"]["names"])
    need(passed == expected and not skipped,
         "Profile coverage drift: missing=" + str(sorted(expected - passed))
         + " extra=" + str(sorted(passed - expected)) + " skipped=" + str(skipped))
    print(f"PTSIP_PROFILE_PASS_INVENTORY count={len(passed)} skips={len(skipped)}")
    rows = timing_rows(log)
    for stage in STAGES:
        actual = [kind for kind, name, _ in rows if name == stage]
        need(len(actual) == len(KINDS) and set(actual) == KINDS, "missing or repeated timing: " + stage)
    need(any(stage == "router_call" for _, stage, _ in rows), "missing router timings")
    need(all(kind in KINDS and stage in STAGES | {"router_call"} for kind, stage, _ in rows), "unknown timing")
    result = {}
    for kind, stage, ms in rows:
        item = result.setdefault(stage, {}).setdefault(kind, {"count": 0, "ms": 0})
        item["count"] += 1
        item["ms"] += ms
    print("PTSIP_PROFILE_STAGE_SUMMARY " + json.dumps(result, sort_keys=True))
    print("Timings are nested observations, not an additive Workflow total.")


def self_test():
    need(CFG["slots"] == {"windows": 6, "ubuntu": 6}, "slots must remain 6/6")
    need(set(CFG["scenarios"]) == {"s00", "s01", "s02", "s03", "s04", "s05", "s06", "d01"}, "scenario inventory")
    for key, value in CFG["scenarios"].items():
        need(set(value) == {"reuse", "go_cache", "rust_cache", "target_cache", "diagnostic"}, "scenario shape")
        need(type(value["reuse"]) is bool and type(value["diagnostic"]) is bool, "boolean settings")
        need(value["go_cache"] in {"all", "linux-off", "windows-off", "both-off"}, "Go cache setting")
        need(value["rust_cache"] in {"on", "off"} and value["target_cache"] in {"on", "off"}, "Rust cache setting")
        need(value["diagnostic"] == (key == "d01"), "diagnostic separation")
    for raw, expected in [("s00:cold", ("s00", "cold", None)), ("s06:warm:123", ("s06", "warm", "123")),
                          ("s02:warm2:456", ("s02", "warm2", "456")), ("d01:cold", ("d01", "cold", None))]:
        need(parse(raw) == expected, "parse regression")
    for raw in ("s01:cold:123", "s02:warm", "s03:warm2:1 2", "s06:warm:0", "s07:cold", "d01:warm:123"):
        try:
            parse(raw)
        except ValueError:
            continue
        raise AssertionError(raw)
    need(timing_rows("    sample.go:12: PTSIP_PROFILE_TIMING kind=discovery stage=rust_build elapsed_ms=123\n")
         == [("discovery", "rust_build", 123)], "timing parse regression")
    need(len(BASE["expected_jobs"]()) == 15, "job inventory")
    reference = CFG["profile_pass_reference"]
    need(len(reference["names"]) == len(set(reference["names"])) == 69, "Profile reference inventory")
    need(reference["sha"] == CFG["experiment_base"], "Profile reference source mismatch")
    need(len(reference["jobs"]) == 2, "Profile reference OS evidence")
    print("Follow-up selector self-test PASS")


if __name__ == "__main__":
    self_test() if sys.argv[1:] == ["--self-test"] else main()
