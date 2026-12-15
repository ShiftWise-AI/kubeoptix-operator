import argparse
import json
from pathlib import Path
import re
import subprocess
import time


REPOSITORY = "ShiftWise-AI/kubeoptix-operator"
BRANCH = "feature/components"
BASE_BRANCH = "develop"
SETTINGS = "internal/operands/settings.go"
FIELDS = {
    "analyzer": "Analyzer",
    "configurations": "Configurations",
    "core-ai": "CoreAI",
    "dashboard": "Dashboard",
    "harvester": "Harvester",
    "reporter": "Reporter",
}
VERSION = r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)"
DIGEST = r"sha256:[0-9a-f]{64}"


def run(*args):
    return subprocess.check_output(args, text=True).strip()


def api(path, method="GET", payload=None):
    command = ["gh", "api", path, "--method", method]
    if payload is not None:
        command += ["--input", "-"]
    return json.loads(subprocess.check_output(
        command, input=None if payload is None else json.dumps(payload), text=True,
    ))


def image(text, component):
    field = FIELDS[component]
    matches = re.findall(rf"(?m)^[ \t]*{field}Image:[ \t]+(.+),$", text)
    if len(matches) != 1:
        raise ValueError(f"Operator {field}Image contract changed")
    value = matches[0]
    if re.fullmatch(rf'"quay\.io/parraes/kubeoptix-{component}:{VERSION}@{DIGEST}"', value):
        return value
    defaults = (
        f"registryImage(constants.{field}Name)",
        f'constants.{field}Registry + "/" + constants.{field}Name + ":" + constants.ImageTag',
    )
    if value not in defaults:
        raise ValueError(f"Unexpected {field}Image reference")
    return value


def version(value):
    if not value.startswith('"'):
        return None
    return tuple(map(int, value.split("@")[0].rsplit(":", 1)[1].split(".")))


def newer(current, incoming):
    current_version = version(current)
    incoming_version = version(incoming)
    if incoming_version is None or (
        current_version is not None and current_version > incoming_version
    ):
        return current
    if current_version == incoming_version and current != incoming:
        raise ValueError("The same immutable version has conflicting digests")
    return incoming


def replace_image(text, component, value):
    field = FIELDS[component]
    return re.sub(
        rf"(?m)^([ \t]*{field}Image:[ \t]+).+,$",
        lambda match: f"{match[1]}{value},", text,
    )


def merge_settings(base, shared, component, reference):
    result = base
    for name in FIELDS:
        selected = newer(image(base, name), image(shared, name))
        if name == component:
            selected = newer(selected, reference)
        result = replace_image(result, name, selected)
    return result


def validate_settings(text):
    run("gofmt", "-w", SETTINGS)
    probe = Path("internal/operands/ci_components_release_test.go")
    if probe.exists():
        raise ValueError("Refusing to overwrite an existing Operator test")
    assertions = []
    for component, field in FIELDS.items():
        value = image(text, component)
        if version(value) is not None:
            assertions.append(
                f'if got := FromCR(newShiftWise()).{field}Image; got != {value} {{\n'
                f't.Fatalf("unexpected {field} image: %s", got)\n}}\n'
            )
    probe.write_text(
        'package operands\nimport "testing"\nfunc TestCIComponentPins(t *testing.T) {\n'
        + "".join(assertions) + "}\n", encoding="utf-8",
    )
    try:
        run("go", "test", "./internal/operands")
    finally:
        probe.unlink()


def remote_head():
    output = run("git", "ls-remote", "--heads", "origin", BRANCH)
    return output.split()[0] if output else None


def ensure_pr():
    path = f"repos/{REPOSITORY}/pulls?state=open&head=ShiftWise-AI:{BRANCH}&base={BASE_BRANCH}"
    existing = api(path)
    if existing:
        return
    try:
        api(f"repos/{REPOSITORY}/pulls", "POST", {
            "title": "feat: update verified component images",
            "head": BRANCH,
            "base": BASE_BRANCH,
            "body": (
                "Grouped, tested component image updates, pinned by immutable digest.\n\n"
                "Review the diff for the complete set of versions. This branch is updated "
                "by service releases; every push must pass the required checks again. "
                "The automation does not approve or merge this PR. After it is merged into "
                "develop, promote the Operator changes to main with a separate manual PR."
            ),
        })
    except subprocess.CalledProcessError:
        if not api(path):
            raise
        print("Another service created the shared PR; reusing it.")


def update(component, release_version, digest):
    if component not in FIELDS or not re.fullmatch(VERSION, release_version):
        raise ValueError("Invalid component or MAJOR.MINOR.PATCH version")
    if not re.fullmatch(DIGEST, digest):
        raise ValueError("Invalid registry digest")
    if run("git", "status", "--porcelain"):
        raise ValueError("Operator checkout must be clean")
    reference = f'"quay.io/parraes/kubeoptix-{component}:{release_version}@{digest}"'
    for attempt in range(6):
        run("git", "fetch", "origin", BASE_BRANCH)
        target_sha = run("git", "rev-parse", "FETCH_HEAD")
        shared_sha = remote_head()
        base_settings = run("git", "show", f"{target_sha}:{SETTINGS}") + "\n"
        shared = base_settings
        if shared_sha:
            run("git", "fetch", "origin", BRANCH)
            shared_sha = run("git", "rev-parse", "FETCH_HEAD")
            changed = run("git", "diff", "--name-only", f"{target_sha}...{shared_sha}").splitlines()
            if changed not in ([], [SETTINGS]):
                raise ValueError("Unexpected files in the shared component branch")
            shared = run("git", "show", f"{shared_sha}:{SETTINGS}") + "\n"
            # Only image pins may differ; preserve all other current develop changes.
            normalized = shared
            for name in FIELDS:
                normalized = replace_image(normalized, name, image(base_settings, name))
            merge_base = run("git", "merge-base", target_sha, shared_sha)
            merge_base_settings = run("git", "show", f"{merge_base}:{SETTINGS}") + "\n"
            normalized_base = merge_base_settings
            for name in FIELDS:
                normalized_base = replace_image(normalized_base, name, image(base_settings, name))
            if normalized not in (base_settings, normalized_base):
                raise ValueError("Unexpected non-image edits in the shared component branch")
        result = merge_settings(base_settings, shared, component, reference)
        run("git", "checkout", "--detach", target_sha)
        if result == base_settings:
            print("Component images are already present in develop; no update PR needed.")
            return
        if shared_sha and result == shared:
            merge_base = run("git", "merge-base", target_sha, shared_sha)
            if merge_base == target_sha:
                ensure_pr()
                return
        Path(SETTINGS).write_text(result, encoding="utf-8")
        validate_settings(result)
        run("git", "add", SETTINGS)
        tree = run("git", "write-tree")
        # Keep develop's tree and both parents so the shared ref advances without force-push.
        parents = ["-p", target_sha]
        if shared_sha and shared_sha != target_sha:
            parents += ["-p", shared_sha]
        commit = run("git", "-c", "user.name=github-actions[bot]",
                     "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com",
                     "commit-tree", tree, *parents, "-m",
                     f"feat: group verified component images ({component} {release_version})")
        run("git", "checkout", "--detach", commit)
        latest_target = api(
            f"repos/{REPOSITORY}/git/ref/heads/{BASE_BRANCH}"
        )["object"]["sha"]
        if latest_target != target_sha:
            print("Operator develop advanced; retrying the grouped update.")
            continue
        try:
            run("git", "push", "origin", f"{commit}:refs/heads/{BRANCH}")
        except subprocess.CalledProcessError:
            if remote_head() == shared_sha:
                raise
            print("Another service updated the shared branch; retrying without overwriting it.")
            time.sleep(attempt + 1)
            continue
        ensure_pr()
        return
    raise RuntimeError("Concurrent Operator updates exceeded the retry limit; resume the service release")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--component", choices=FIELDS, required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--digest", required=True)
    args = parser.parse_args()
    update(args.component, args.version, args.digest)
