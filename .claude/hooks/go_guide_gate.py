#!/usr/bin/env python3
"""Claude Code hook: Go changes need the Go backend guide, its review checklist and a full test run.

It does nothing on a computer that does not have the guide.
"""

import fcntl
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

GUIDE_PATH = Path.home() / "Projects/Tools/ai/go-backend-guide"
CHAPTERS_BEFORE_GO_CHANGES = [
    "11-reference/11.01-topic-finder.md",
    "01-foundations/01.02-naming.md",
    "01-foundations/01.03-formatting.md",
    "01-foundations/01.04-helper-functions.md",
]
REVIEW_CHECKLIST = "11-reference/11.02-review-checklist.md"
# Claude sees only a preview of a longer command output.
MAX_VISIBLE_BASH_OUTPUT = 30_000
# After this many refusals for the same code, the session may stop with a warning to the person.
MAX_STOP_REFUSALS_PER_CODE_STATE = 3
FULL_TEST_COMMAND = "go test -race -tags=integration,e2e -count=1 ./..."


def list_go_files(project_path):
    git_output = subprocess.run(
        ["git", "ls-files", "-co", "--exclude-standard", "-z", "*.go"],
        cwd=project_path, capture_output=True, text=True, check=True,
    ).stdout
    return sorted({name for name in git_output.split("\0") if name and (project_path / name).is_file()})


def fingerprint_go_code(project_path):
    code_hash = hashlib.sha256()
    for go_file_name in list_go_files(project_path):
        code_hash.update(go_file_name.encode() + b"\0" + (project_path / go_file_name).read_bytes() + b"\0")
    return code_hash.hexdigest()


def list_test_packages(project_path):
    module_name = re.search(r"^module (\S+)", (project_path / "go.mod").read_text(), re.M).group(1)
    return {
        f"{module_name}/{Path(name).parent.as_posix()}".removesuffix("/.")
        for name in list_go_files(project_path) if name.endswith("_test.go")
    }


def join_texts(json_value):
    if isinstance(json_value, str):
        return json_value
    if isinstance(json_value, dict):
        return "\n".join(join_texts(child) for child in json_value.values())
    if isinstance(json_value, list):
        return "\n".join(join_texts(child) for child in json_value)
    return ""


def record_opened_chapters(state, tool_name, tool_output, go_code_changed):
    if tool_name == "Bash" and len(tool_output) > MAX_VISIBLE_BASH_OUTPUT:
        return
    # The checklist counts only when there is a Go change to review.
    for chapter in [*CHAPTERS_BEFORE_GO_CHANGES, *([REVIEW_CHECKLIST] if go_code_changed else [])]:
        chapter_lines = [line for line in (GUIDE_PATH / chapter).read_text().splitlines() if line.strip()]
        # Three places in the chapter show that the whole chapter was printed.
        if all(line in tool_output for line in (chapter_lines[0], chapter_lines[len(chapter_lines) // 2], chapter_lines[-1])):
            state["opened_chapters"] = sorted({*state["opened_chapters"], chapter})


def record_passed_tests(state, command, tool_output, go_code_fingerprint):
    if "go test" not in command or "integration" not in command or re.search(r"^(--- )?FAIL\b", tool_output, re.M):
        return
    passed_packages = re.findall(r"^ok\s+(\S+)", tool_output, re.M)
    if state["tested_fingerprint"] != go_code_fingerprint:
        state["tested_fingerprint"] = go_code_fingerprint
        state["passed_packages"] = []
    state["passed_packages"] = sorted({*state["passed_packages"], *passed_packages})


def refuse(message):
    print(message, file=sys.stderr)
    sys.exit(2)


def main():
    hook_input = json.load(sys.stdin)
    project_path = Path(os.environ.get("CLAUDE_PROJECT_DIR") or hook_input["cwd"]).resolve()
    if not GUIDE_PATH.is_dir():
        return

    event = hook_input["hook_event_name"]
    tool_name = hook_input.get("tool_name", "")
    tool_input = hook_input.get("tool_input") or {}
    state_folder = Path(tempfile.gettempdir()) / f"go-guide-gate-{os.getuid()}"
    state_folder.mkdir(mode=0o700, exist_ok=True)
    state_path = state_folder / f"{hook_input['session_id']}.json"

    # Parallel tool calls run this hook at the same time.
    with open(state_folder / f"{hook_input['session_id']}.lock", "w") as lock_file:
        fcntl.flock(lock_file, fcntl.LOCK_EX)
        go_code_fingerprint = fingerprint_go_code(project_path)
        if state_path.exists():
            state = json.loads(state_path.read_text())
        else:
            state = {
                "start_fingerprint": go_code_fingerprint,
                "warned_fingerprint": "",
                "opened_chapters": [],
                "tested_fingerprint": "",
                "passed_packages": [],
                "refused_fingerprint": "",
                "refusal_count": 0,
            }

        go_code_changed = go_code_fingerprint != state["start_fingerprint"]

        # The shortened conversation does not hold the text of the chapters.
        if event == "SessionStart" and hook_input.get("source") == "compact":
            state["opened_chapters"] = []

        if event == "PostToolUse":
            tool_output = join_texts(hook_input.get("tool_response"))
            if tool_name in ("Read", "Bash"):
                record_opened_chapters(state, tool_name, tool_output, go_code_changed)
            if tool_name == "Bash":
                record_passed_tests(state, tool_input.get("command", ""), tool_output, go_code_fingerprint)

        missing_chapters = [chapter for chapter in CHAPTERS_BEFORE_GO_CHANGES if chapter not in state["opened_chapters"]]
        refusal = ""

        if event == "PreToolUse" and missing_chapters:
            edited_path = Path(hook_input.get("cwd", project_path), tool_input.get("file_path", "")).resolve()
            if edited_path.suffix == ".go" and edited_path.is_relative_to(project_path):
                refusal = "Read these chapters of the Go guide in full before you change Go code:"

        if event in ("PostToolUse", "PostToolUseFailure") and go_code_changed and missing_chapters:
            if state["warned_fingerprint"] != go_code_fingerprint:
                state["warned_fingerprint"] = go_code_fingerprint
                refusal = "Go files changed, but these chapters of the Go guide are not read. Read them in full now, and check your change against them:"

        if refusal:
            refusal += "".join(f"\n- {GUIDE_PATH / chapter}" for chapter in missing_chapters)

        if event == "Stop" and go_code_changed:
            open_steps = [f"Read {GUIDE_PATH / chapter}." for chapter in missing_chapters]
            if REVIEW_CHECKLIST not in state["opened_chapters"]:
                open_steps.append(f"Read {GUIDE_PATH / REVIEW_CHECKLIST}, and review the diff against it.")
            passed_packages = state["passed_packages"] if state["tested_fingerprint"] == go_code_fingerprint else []
            untested_packages = sorted(list_test_packages(project_path) - set(passed_packages))
            if untested_packages:
                open_steps.append(
                    f"Run the tests in the foreground, after the last Go change: {FULL_TEST_COMMAND}\n"
                    f"  Packages with no passed run: {', '.join(untested_packages)}"
                )
            if open_steps:
                if state["refused_fingerprint"] != go_code_fingerprint:
                    state["refused_fingerprint"] = go_code_fingerprint
                    state["refusal_count"] = 0
                state["refusal_count"] += 1
                step_list = "".join(f"\n- {step}" for step in open_steps)
                if state["refusal_count"] <= MAX_STOP_REFUSALS_PER_CODE_STATE:
                    refusal = f"The Go change is not done. Open steps:{step_list}"
                else:
                    print(json.dumps({"systemMessage": f"Claude stopped with open steps for the Go change:{step_list}"}))
            else:
                # The change is done, so the next Go change needs its own review.
                state["start_fingerprint"] = go_code_fingerprint
                state["opened_chapters"].remove(REVIEW_CHECKLIST)

        new_state_path = state_path.with_suffix(".new")
        new_state_path.write_text(json.dumps(state))
        new_state_path.replace(state_path)

    if refusal:
        refuse(refusal)


if __name__ == "__main__":
    main()
