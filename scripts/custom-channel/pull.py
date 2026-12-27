"""Stage the newest signed public candidate. This service cannot request installation."""
import io
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

sys.path.insert(0, str(Path(__file__).resolve().parent))
import channel

REPO = "varrge/dujiao-next"
RELEASES = f"https://api.github.com/repos/{REPO}/releases?per_page=30"


class AssetRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        url = urlsplit(newurl)
        channel.require(url.scheme == "https" and url.netloc in {
            "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com",
        }, "unexpected asset host")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def download(url):
    request = Request(url, headers={"User-Agent": "dujiao-channel", "Accept-Encoding": "identity"})
    return build_opener(AssetRedirect()).open(request, timeout=60)


def small(url, limit):
    with download(url) as response:
        data = response.read(limit + 1)
    channel.require(0 < len(data) <= limit, "invalid metadata size")
    return data


def newest(releases):
    candidates = {}
    for release in releases:
        tag = release["tag_name"]
        match = re.fullmatch(r"custom-(\d+\.\d+\.\d+)-([1-9]\d*)", tag, re.ASCII)
        if match and not release["draft"] and not release["prerelease"]:
            version = f"v{match[1]}+custom.{match[2]}"
            candidates[channel.version_key(version)] = (tag, version)
    return candidates[max(candidates)] if candidates else None


class Stream:
    """Adapt the three assets to channel.publish without buffering the image."""
    def __init__(self, manifest, signature, archive):
        self.header = io.BytesIO(manifest + b"\n%d\n" % len(signature) + signature)
        self.archive = archive

    def readline(self, limit):
        return self.header.readline(limit)

    def read(self, size):
        return self.header.read(size) or self.archive.read(size)


def rotate(target):
    """Only expire our last download if it was superseded without being installed."""
    with channel.locked():
        latest = json.loads((channel.PUBLIC / "latest.json").read_bytes())["version"]
        if latest != target:
            return
        record = channel.ROOT / "last-download"
        if record.exists():
            previous = record.read_text()
            current = channel.version_key(channel.running_version())
            if current < channel.version_key(previous) < channel.version_key(target):
                release = channel.verify(channel.ROOT / "releases" / previous)
                channel.require(release["version"] == previous, "unexpected candidate")
                image = channel.tag(previous)
                found = subprocess.check_output(
                    ["docker", "image", "ls", "--no-trunc", "-q", image], timeout=10)
                if found.decode().strip() == release["image_id"]:
                    used = subprocess.check_output(
                        ["docker", "ps", "-aq", "--filter", "ancestor=" + release["image_id"]], timeout=10)
                    if not used.strip():
                        subprocess.run(["docker", "image", "rm", image], check=True, timeout=30)
        channel.atomic(record, target.encode())


def main():
    candidate = newest(json.loads(small(RELEASES, 4 * 1024**2)))
    if not candidate:
        return
    tag, target = candidate
    current = channel.version_key(channel.running_version())
    latest = channel.PUBLIC / "latest.json"
    if latest.exists():
        current = max(current, channel.version_key(json.loads(latest.read_bytes())["version"]))
    if channel.version_key(target) <= current:
        return
    prefix = f"https://github.com/{REPO}/releases/download/{tag}/"
    manifest = small(prefix + "release.json", 16383)
    signature = small(prefix + "release.sig", 4095)
    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        (directory / "release.json").write_bytes(manifest)
        (directory / "release.sig").write_bytes(signature)
        release = channel.verify(directory)
        channel.require(release["version"] == target, "unexpected signed version")
    with download(prefix + "image.tar.gz") as archive:
        channel.publish(Stream(manifest, signature, archive))
    rotate(target)


if __name__ == "__main__":
    main()
