"""Credit outside contributors in the release pull request.

release-please can only list names through GitHub's generated notes, which
would drop the sections of release-please-config.json. This adds one section to
what release-please wrote: the pull request body, which becomes the GitHub
release, and CHANGELOG.md on the pull request's branch. release-please rewrites
both from scratch when the notes change, so this runs after it on every push to
main, whether or not release-please reports a pull request.

Inputs (environment):
  GH_TOKEN           token for gh (contents: write, pull-requests: write)
  GITHUB_REPOSITORY  owner/repo
  DRY_RUN            "1" prints both texts instead of saving them
"""

import base64
import json
import os
import re
import subprocess

BASE = "main"
RELEASE_BRANCH = f"release-please--branches--{BASE}"
HEADING = "### コントリビューター"
# An entry ends at the next version (CHANGELOG.md) or at the footer rule (pull request body).
ENTRY = re.compile(r"^## .*?(?=^## |^---$|\Z)", re.MULTILINE | re.DOTALL)
SECTION = re.compile(rf"^{HEADING}\n.*?(?=^### |\Z)", re.MULTILINE | re.DOTALL)


def gh(path, *flags, body=None):
    args = ["gh", "api", *flags, path] + (["--input", "-"] if body else [])
    result = subprocess.run(args, input=body and json.dumps(body), stdout=subprocess.PIPE, text=True, check=True)
    return json.loads(result.stdout)


def contributions(pulls, owner):
    """Map each author who is neither the owner nor a bot to their pull request numbers."""
    outside = {
        (pull["number"], pull["user"]["login"])
        for pull in pulls
        if pull["user"] and pull["user"]["type"] == "User" and pull["user"]["login"] != owner
    }
    credited = {}
    for number, login in sorted(outside):
        credited.setdefault(login, []).append(number)
    return credited


def section(credited, repo):
    def link(number):
        return f"[#{number}](https://github.com/{repo}/pull/{number})"

    lines = [
        f"* [@{login}](https://github.com/{login}) ({', '.join(map(link, numbers))})"
        for login, numbers in credited.items()
    ]
    return "\n".join([HEADING, "", *lines])


def credit(text, credits):
    """Put the credits at the end of the newest version's entry, replacing earlier ones."""
    def with_credits(entry):
        return f"{SECTION.sub('', entry.group()).rstrip()}\n\n\n{credits}\n\n"

    credited, count = ENTRY.subn(with_credits, text, count=1)
    if count == 0:
        raise SystemExit("no version entry to add the contributors to")
    return credited.rstrip("\n") + "\n"


def released_pulls(repo):
    # Up to the tip of main: the release is tagged there, whatever commit started this run.
    previous = gh(f"repos/{repo}/releases/latest")["tag_name"]
    pages = gh(f"repos/{repo}/compare/{previous}...{BASE}", "--paginate", "--slurp")
    return [
        pull
        for page in pages
        for commit in page["commits"]
        for pull in gh(f"repos/{repo}/commits/{commit['sha']}/pulls")
        if pull["merged_at"]
    ]


def main():
    repo = os.environ["GITHUB_REPOSITORY"]
    owner = repo.split("/")[0]
    release_pr = next(iter(gh(f"repos/{repo}/pulls?state=open&base={BASE}&head={owner}:{RELEASE_BRANCH}")), None)
    credited = contributions(released_pulls(repo), owner) if release_pr else {}
    if not credited:
        print("no release pull request, or no outside contributors in it")
        return
    credits = section(credited, repo)

    changelog = gh(f"repos/{repo}/contents/CHANGELOG.md?ref={RELEASE_BRANCH}")
    old_changelog = base64.b64decode(changelog["content"]).decode()
    new_changelog = credit(old_changelog, credits)
    old_body = release_pr["body"].replace("\r\n", "\n")
    new_body = credit(old_body, credits)
    if os.environ.get("DRY_RUN") == "1":
        print(new_body, new_changelog, sep="\n==== CHANGELOG.md ====\n")
        return

    if new_changelog != old_changelog:
        gh(f"repos/{repo}/contents/CHANGELOG.md", "--method=PUT", body={
            "message": "chore(main): credit contributors",
            "content": base64.b64encode(new_changelog.encode()).decode(),
            "sha": changelog["sha"],
            "branch": RELEASE_BRANCH,
        })
    if new_body.strip() != old_body.strip():
        gh(f"repos/{repo}/pulls/{release_pr['number']}", "--method=PATCH", body={"body": new_body})
    print(credits)


if __name__ == "__main__":
    main()
