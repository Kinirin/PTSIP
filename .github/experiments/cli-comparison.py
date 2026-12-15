"""Pinned source and predecessor checks for the CLI comparison."""
import json
import os
import re
import subprocess
import sys

BRANCH = "experiment/ptsip-verification-optimization"
SOURCE = "4fad98e4175f69b42a65c1f4ba70833a0c1e8671"
SYNC = "54d7e5d4f37c66660b9559b2060c947586b721e1"
TREE = "bb35b4aee8feba3dac1a718c2bd08608ebc48625"
SCOPES = ("execution-rust", "profile", "authority", "validation-rust", "discovery-rust", "projection-rust", "history")
FILES = {".github/workflows/tooling-test.yml", ".github/test_modes.yaml",
         ".github/experiments/cli-comparison.py", "src/tests/ptsip/profile_engine_operations_test.go"}

def need(ok, message):
    if not ok:
        raise ValueError(message)

def parse(value):
    match = re.fullmatch(r"(off|on):(cold|warm|warm2)(?::([1-9][0-9]*))?", value)
    need(match is not None, "invalid comparison target")
    variant, phase, prior = match.groups()
    need((phase == "cold") == (prior is None), "invalid predecessor")
    return variant, phase, prior

def cmd(*args):
    return subprocess.check_output(args, text=True).strip()

def api(path):
    return json.loads(cmd("gh", "api", "repos/" + os.environ["GITHUB_REPOSITORY"] + "/" + path))

def expected_jobs():
    names = {"CLI comparison selection"}
    for runner in ("windows-2025", "ubuntu-24.04"):
        for scope in SCOPES:
            prefix = {"history": "Product contract history", "profile": "Product Profile retirement"}.get(scope)
            names.add(f"{prefix} / {runner}" if prefix else f"Native work verification / {scope} / {runner}")
    return names

def predecessor(run_id, variant, phase):
    run = api(f"actions/runs/{run_id}")
    need(run["head_sha"] == os.environ["GITHUB_SHA"] and run["head_branch"] == BRANCH
         and run["event"] == "workflow_dispatch" and run["path"] == ".github/workflows/tooling-test.yml"
         and run["run_attempt"] == 1 and run["status"] == "completed" and run["conclusion"] == "success",
         "predecessor identity or verdict mismatch")
    title = run["display_title"]
    need(title.startswith("CLI comparison / "), "wrong predecessor title")
    v, p, prior = parse(title.removeprefix("CLI comparison / "))
    need((v, p) == (variant, phase), "wrong predecessor variant or phase")
    page = api(f"actions/runs/{run_id}/jobs?per_page=100&filter=latest")
    need(page["total_count"] <= 100, "incomplete job inventory")
    jobs = [j for j in page["jobs"] if j["conclusion"] != "skipped"]
    need(len(jobs) == 15 and {j["name"] for j in jobs} == expected_jobs(), "required jobs missing or duplicated")
    for job in jobs:
        name = job["name"]
        step = ("Verify snapshot and predecessor" if name == "CLI comparison selection" else
                "Verify the registered history implementation" if name.startswith("Product contract history") else
                "Verify official Profile contracts and reject retired Draft operations" if name.startswith("Product Profile retirement") else
                "Execute configured native work checks")
        need(job["conclusion"] == "success" and any(s["name"] == step and s["conclusion"] == "success"
             for s in job["steps"]), "required step did not pass")
        if name.startswith("Product Profile retirement"):
            need(any(s["name"] == "Check CLI comparison evidence" and s["conclusion"] == "success"
                     for s in job["steps"]), "CLI proof missing")
    return prior

def main():
    env = os.environ
    need(env["GITHUB_REF"] == "refs/heads/" + BRANCH and env["GITHUB_EVENT_NAME"] == "workflow_dispatch"
         and env["GITHUB_RUN_ATTEMPT"] == "1", "experiment dispatch only; use a new run")
    need(cmd("git", "rev-parse", "HEAD") == env["GITHUB_SHA"], "checkout mismatch")
    need(cmd("git", "rev-parse", SYNC + "^{tree}") == TREE, "synchronized tree mismatch")
    subprocess.run(["git", "merge-base", "--is-ancestor", SYNC, "HEAD"], check=True)
    need(set(cmd("git", "diff", "--name-only", SYNC, "HEAD").splitlines()) == FILES, "unexpected source divergence")
    variant, phase, prior = parse(env["CLI_TARGET"])
    if phase == "cold":
        series = env["GITHUB_RUN_ID"]
    elif phase == "warm":
        predecessor(prior, variant, "cold")
        series = prior
    else:
        series = predecessor(prior, variant, "warm")
        predecessor(series, variant, "cold")
    with open(env["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        print(f"series={series}\nphase={phase}\nvariant={variant}\nreuse={'true' if variant == 'on' else 'false'}", file=out)
    print(f"PTSIP_CLI_EXPERIMENT source={SOURCE} sync={SYNC} sha={env['GITHUB_SHA']} series={series} phase={phase} variant={variant} slots=6/6")

def self_test():
    for value, expected in [("off:cold", ("off", "cold", None)),
                            ("on:warm:123", ("on", "warm", "123")),
                            ("off:warm2:456", ("off", "warm2", "456"))]:
        need(parse(value) == expected, "parse regression")
    for value in ("on:cold:123", "off:warm", "on:warm2:1 2", "on:warm:0", "x:cold"):
        try:
            parse(value)
        except ValueError:
            continue
        raise AssertionError(value)
    need(len(expected_jobs()) == 15, "required job count")
    print("CLI selector self-test PASS")

if __name__ == "__main__":
    self_test() if sys.argv[1:] == ["--self-test"] else main()
