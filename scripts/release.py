"""Build, assemble, and verify TS Inspector release archives."""

import argparse
from datetime import datetime, timezone
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import plistlib
import re
import shutil
import subprocess
import tarfile
from tempfile import TemporaryDirectory
import zipfile

from smoke_cli import smoke


ROOT = Path(__file__).resolve().parents[1]
GO = "go1.27.4"
WAILS = "v2.14.0"
GOVULNCHECK = "v1.10.0"
MACOS_MIN_VERSION = "13.0"
TARGETS = (("linux", "amd64"), ("linux", "arm64"), ("darwin", "amd64"), ("darwin", "arm64"))
ENV = dict(os.environ, GOTOOLCHAIN=GO, GOWORK="off", GOTELEMETRY="off")
SDK_LICENSE = "desktop/third_party/go-webview2/LICENSE-WebView2-SDK.txt"
SDK_LICENSE_SHA256 = "0af8f1b807512aae39c2ac1aa4d0cae65cabecb6fd554b8439a5162a0d6eca55"
MEDIA_DEPENDENCY = re.compile(r"^(ffmpeg|ffprobe|ffplay|(?:lib)?(?:avcodec|avformat|avutil|avdevice|swscale|swresample))(?=$|[._-])", re.I)


def run(*args, cwd=ROOT, env=ENV, capture=False):
    return subprocess.run(
        args, cwd=cwd, env=env, check=True, stdout=subprocess.PIPE if capture else None,
        encoding="utf-8", errors="replace",
    ).stdout


def digest(value):
    if isinstance(value, bytes):
        return hashlib.sha256(value).hexdigest()
    with value.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def require(condition, message):
    if not condition:
        raise ValueError(message)


def licenses(directory):
    names = sorted(file for file in directory.iterdir() if file.is_file() and
                   re.fullmatch(r"(licen[cs]e|notice|copying|copyright)([._-].*)?", file.name, re.I))
    require(names, f"Missing license files in {directory}")
    return names


def third_party_notices(desktop, executable, include_web=False):
    goroot, cache = map(Path, run("go", "env", "GOROOT", "GOMODCACHE", cwd=desktop, capture=True).splitlines())
    notices = [(f"Go standard library ({GO})", goroot / "LICENSE")]
    build = run("go", "version", "-m", executable, cwd=desktop, capture=True).splitlines()
    for index, line in enumerate(build):
        fields = line.split("\t")
        if len(fields) < 4 or fields[1] != "dep" or fields[2] == "ts-inspector":
            continue
        name, revision = fields[2:4]
        label = f"{name} {revision}"
        escaped = re.sub("[A-Z]", lambda match: "!" + match[0].lower(), name)
        directory = cache / f"{escaped}@{revision}"
        replacement = build[index + 1].split("\t") if index + 1 < len(build) else []
        if replacement[1:2] == ["=>"] and replacement[2].startswith("./"):
            directory = desktop / replacement[2]
            label += " (local patch)"
        notices.extend((label, file) for file in licenses(directory))
    if include_web:
        for name in ("react", "react-dom", "scheduler", "loose-envify", "js-tokens"):
            directory = desktop / "frontend" / "node_modules" / name
            metadata = json.loads((directory / "package.json").read_text(encoding="utf-8"))
            notices.extend((f"{name} {metadata['version']}", file) for file in licenses(directory))
    content = "\n\n".join(
        f"{label} — {file.name}\n{'=' * 72}\n{file.read_text(encoding='utf-8-sig').strip()}"
        for label, file in notices
    )
    return (content + "\n").encode("utf-8")


def sample_assets(samples):
    names = ("README.md", "sample.m3u8", "timestamps-discontinuity.m3u8", "segment_00.ts", "segment_01.ts")
    assets = {name: (samples / name).read_bytes() for name in names}
    source = assets["segment_00.ts"]
    packets = [source[i:i + 188] for i in range(0, len(source), 188)]
    require(all(len(packet) == 188 and packet[0] == 0x47 for packet in packets), "Invalid synthetic fixture")

    def pid(packet):
        return (packet[1] & 31) << 8 | packet[2]

    drop = next(i for i in range(len(packets) // 3, len(packets) // 2 - 1)
                if pid(packets[i]) == pid(packets[i + 1]) == 0x100 and packets[i][3] & 0x30 == 0x10
                and packets[i + 1][3] & 0x10)
    del packets[drop]
    error = next(i for i in range(len(packets) // 2, len(packets)) if pid(packets[i]) == 0x101)
    packets[error] = packets[error][:1] + bytes([packets[error][1] | 128]) + packets[error][2:]
    assets["segment_diagnostic.ts"] = b"".join(packets)
    assets["segments_clock_reset.ts"] = source + source
    return assets


def zip_add(archive, name, data, timestamp):
    entry = zipfile.ZipInfo(name, datetime.fromtimestamp(timestamp, timezone.utc).timetuple()[:6])
    entry.external_attr = 0o100644 << 16
    archive.writestr(entry, data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=7)


def write_cli_archive(path, cli, documents, timestamp):
    contents = [(f"{platform}-{arch}/ts-inspector", binary.read_bytes(), 0o755)
                for (platform, arch), binary in cli.items()]
    contents += [(name, data, 0o644) for name, data in documents.items()]
    write_tar_archive(path, contents, timestamp)


def write_tar_archive(path, contents, timestamp):
    with path.open("wb") as file, gzip.GzipFile(filename="", mode="wb", fileobj=file, mtime=timestamp) as stream:
        with tarfile.open(fileobj=stream, mode="w") as archive:
            for name, data, mode in contents:
                entry = tarfile.TarInfo(name)
                entry.mode, entry.size, entry.mtime = mode, len(data), timestamp
                archive.addfile(entry, io.BytesIO(data))


def release_inputs(output):
    require(not output.exists(), f"Output directory already exists: {output}")
    require(not run("git", "status", "--porcelain", "--untracked-files=all", capture=True).strip(),
            "Commit the source inputs before building a candidate")
    commit = run("git", "rev-parse", "HEAD", capture=True).strip()
    timestamp = int(run("git", "show", "-s", "--format=%ct", commit, capture=True).strip())
    require(WAILS in run("wails", "version", capture=True), f"Install Wails CLI {WAILS}")
    return commit, timestamp


def stage_source(stage, commit):
    source_zip = stage / "source.zip"
    run("git", "archive", "--format=zip", "--prefix=ts-inspector/", "-o", source_zip, commit)
    with zipfile.ZipFile(source_zip) as archive:
        archive.extractall(stage)
    project = stage / "ts-inspector"
    version = json.loads((project / "desktop" / "frontend" / "package.json").read_text(encoding="utf-8"))["version"]
    core = (project / "internal/analyzer/types.go").read_text(encoding="utf-8")
    require(re.search(r'\bVersion\s*=\s*"' + re.escape(version) + r'"', core), "CLI and desktop versions differ")
    return source_zip, project, version


def write_manifest(directory, info):
    record = directory / "BUILD-INFO.json"
    record.write_text(json.dumps(info, indent=2) + "\n", encoding="utf-8")
    hashes = {**info["artifacts"], record.name: digest(record)}
    (directory / "SHA256SUMS.txt").write_text(
        "".join(f"{sha}  {name}\n" for name, sha in sorted(hashes.items())), encoding="ascii",
    )


def build_candidate(output):
    require(os.name == "nt", "The Windows desktop candidate must be built on Windows")
    commit, timestamp = release_inputs(output)

    with TemporaryDirectory(prefix="ts-release-", dir=ROOT.parent) as temp:
        stage = Path(temp)
        files = stage / "artifacts"
        files.mkdir()
        source_zip, project, version = stage_source(stage, commit)
        desktop = project / "desktop"
        frontend = desktop / "frontend"
        prefix = f"TS-Inspector-v{version}"

        run("go", "test", "./...", cwd=project)
        run("wails", "build", "-nocolour", "-trimpath", "-webview2", "error", cwd=desktop)
        run("go", "test", "./...", cwd=desktop)
        run("go", "test", "github.com/wailsapp/go-webview2/pkg/edge", "-run", "^TestFocus", "-count=1", cwd=desktop)
        run("npm.cmd", "audit", "--registry=https://registry.npmjs.org", "--fetch-retries=1", cwd=frontend)
        scan = ("go", "run", f"golang.org/x/vuln/cmd/govulncheck@{GOVULNCHECK}")
        run(*scan, "-tags", "production", "./...", cwd=desktop)

        windows_app = desktop / "build" / "bin" / "TS Inspector.exe"
        cli = {}
        for platform, arch in (("windows", "amd64"), *TARGETS):
            name = "TS-Inspector-cli.exe" if platform == "windows" else f"ts-inspector-{platform}-{arch}"
            target = stage / name
            run("go", "build", "-trimpath", "-buildvcs=false", "-o", target, "./cmd/ts-inspector", cwd=project,
                env=dict(ENV, CGO_ENABLED="0", GOOS=platform, GOARCH=arch))
            cli[platform, arch] = target
        windows_cli = cli.pop(("windows", "amd64"))
        for binary in (windows_app, windows_cli, *cli.values()):
            run(*scan, "-mode", "binary", binary, cwd=desktop)

        cli_notices = third_party_notices(desktop, windows_cli)
        documents = {name: (project / name).read_bytes() for name in ("README.md", "README.zh-CN.md", "RELEASE.md", "LICENSE")}
        windows_zip = files / f"{prefix}-windows-x64.zip"
        windows_contents = {
            windows_app.name: windows_app.read_bytes(), windows_cli.name: windows_cli.read_bytes(),
            **documents,
            "THIRD-PARTY-NOTICES.txt": third_party_notices(desktop, windows_app, include_web=True),
            **{f"samples/{name}": data for name, data in sample_assets(project / "samples").items()},
        }
        with zipfile.ZipFile(windows_zip, "w") as archive:
            for name, data in sorted(windows_contents.items()):
                zip_add(archive, name, data, timestamp)
        with zipfile.ZipFile(windows_zip) as archive:
            archive.extractall(stage / "windows")
        smoke(stage / "windows" / windows_cli.name, stage / "windows" / "samples", version)

        with zipfile.ZipFile(source_zip, "a") as archive:
            zip_add(archive, "ts-inspector/THIRD-PARTY-CLI-NOTICES.txt", cli_notices, timestamp)
        source_output = files / f"{prefix}-source.zip"
        shutil.copyfile(source_zip, source_output)
        other_cli = files / f"{prefix}-macOS-Linux-CLI.tar.gz"
        write_cli_archive(other_cli, cli, {**documents, "THIRD-PARTY-CLI-NOTICES.txt": cli_notices}, timestamp)

        info = {
            "version": version, "sourceCommit": commit,
            "tools": {"go": GO, "wails": WAILS, "node": run("node", "--version", capture=True).strip(),
                      "govulncheck": GOVULNCHECK},
            "windowsDesktopSHA256": digest(windows_app), "windowsCLISHA256": digest(windows_cli),
            "artifacts": {path.name: digest(path) for path in (windows_zip, source_output, other_cli)},
            "checks": {"goTests": "pass", "webView2FocusTests": "pass", "npmAudit": "pass",
                       "goProductionSourceScan": "pass", "goBinaryScans": "pass", "windowsCLISmoke": "pass"},
            "crossCompiledCLI": [f"{platform}/{arch}" for platform, arch in TARGETS],
        }
        write_manifest(files, info)
        verify_candidate(files)
        shutil.copytree(files, output)
        print(f"Candidate {version} at {output}", flush=True)


def verify_candidate(directory):
    info = json.loads((directory / "BUILD-INFO.json").read_text(encoding="utf-8"))
    names = {**info["artifacts"], "BUILD-INFO.json": digest(directory / "BUILD-INFO.json")}
    expected = "".join(f"{sha}  {name}\n" for name, sha in sorted(names.items()))
    require((directory / "SHA256SUMS.txt").read_text(encoding="ascii") == expected, "Invalid checksum manifest")
    for name, sha in names.items():
        require(Path(name).name == name and digest(directory / name) == sha, f"Invalid or changed artifact: {name}")

    prefix = f"TS-Inspector-v{info['version']}"
    with zipfile.ZipFile(directory / f"{prefix}-windows-x64.zip") as archive:
        require(archive.testzip() is None, "Corrupt Windows archive")
        require(all(not MEDIA_DEPENDENCY.match(Path(name).name) for name in archive.namelist()), "FFmpeg files in package")
        require(digest(archive.read("TS Inspector.exe")) == info["windowsDesktopSHA256"], "Desktop EXE hash mismatch")
        require(digest(archive.read("TS-Inspector-cli.exe")) == info["windowsCLISHA256"], "CLI EXE hash mismatch")
    with zipfile.ZipFile(directory / f"{prefix}-source.zip") as archive:
        require(archive.testzip() is None, "Corrupt source archive")
        require(digest(archive.read(f"ts-inspector/{SDK_LICENSE}")) == SDK_LICENSE_SHA256, "WebView2 SDK license mismatch")
    with tarfile.open(directory / f"{prefix}-macOS-Linux-CLI.tar.gz", "r:gz") as archive:
        require(all(not MEDIA_DEPENDENCY.match(Path(name).name) for name in archive.getnames()), "FFmpeg files in CLI archive")
        for platform, arch in TARGETS:
            member = archive.getmember(f"{platform}-{arch}/ts-inspector")
            require(member.isfile() and member.mode == 0o755, f"Invalid CLI entry for {platform}/{arch}")
            with archive.extractfile(member) as file:
                magic = file.read(4)
            expected_magic = b"\x7fELF" if platform == "linux" else b"\xcf\xfa\xed\xfe"
            require(magic == expected_magic, f"Wrong executable format for {platform}/{arch}")
    for key, verify in (("linuxDesktop", verify_linux_archive), ("macosDesktop", verify_macos_archive)):
        if key in info:
            desktop = info[key]
            require((desktop["version"], desktop["sourceCommit"]) == (info["version"], info["sourceCommit"]),
                    f"{key} source or version differs from the release")
            require(names.get(desktop["archive"]) == desktop["archiveSHA256"], f"Missing {key} checksum")
            verify(directory, desktop)
    print(f"Verified {info['version']} archives and hashes against source {info['sourceCommit']}", flush=True)
    return info


def build_linux_candidate(output):
    require(platform.system() == "Linux" and platform.machine() == "x86_64",
            "The Linux x64 desktop package requires an x86-64 Linux builder")
    commit, timestamp = release_inputs(output)
    with TemporaryDirectory(prefix="ts-linux-release-", dir=ROOT.parent) as temp:
        stage = Path(temp)
        _, project, version = stage_source(stage, commit)
        desktop = project / "desktop"
        run("go", "test", "./...", cwd=project)
        run("wails", "build", "-nocolour", "-trimpath", "-tags", "webkit2_41", cwd=desktop)
        run("go", "test", "-tags", "webkit2_41", "./...", cwd=desktop)

        app = desktop / "build" / "bin" / "TS Inspector"
        cli = stage / "ts-inspector-cli"
        run("go", "build", "-trimpath", "-buildvcs=false", "-o", cli, "./cmd/ts-inspector", cwd=project,
            env=dict(ENV, CGO_ENABLED="0"))
        documents = {name: (project / name).read_bytes() for name in ("README.md", "README.zh-CN.md", "RELEASE.md", "LICENSE")}
        documents["THIRD-PARTY-NOTICES.txt"] = third_party_notices(desktop, app, include_web=True)
        samples = sample_assets(project / "samples")
        prefix = f"TS-Inspector-v{version}-linux-x64"
        contents = [(f"{prefix}/{name}", data, 0o644) for name, data in sorted(documents.items())]
        contents += [(f"{prefix}/samples/{name}", data, 0o644) for name, data in sorted(samples.items())]
        contents += [(f"{prefix}/TS Inspector", app.read_bytes(), 0o755),
                     (f"{prefix}/ts-inspector", cli.read_bytes(), 0o755)]
        files = stage / "artifacts"
        files.mkdir()
        package = files / f"{prefix}.tar.gz"
        write_tar_archive(package, contents, timestamp)

        with tarfile.open(package, "r:gz") as archive:
            archive.extractall(stage / "linux", filter="data")
        extracted = stage / "linux" / prefix
        smoke(extracted / "ts-inspector", extracted / "samples", version)
        info = {
            "version": version, "sourceCommit": commit, "platform": "linux/amd64",
            "tools": {"go": GO, "wails": WAILS, "node": run("node", "--version", capture=True).strip()},
            "archive": package.name, "archiveSHA256": digest(package),
            "desktopSHA256": digest(app), "cliSHA256": digest(cli),
            "checks": {"goTests": "pass", "desktopGoTests": "pass", "linuxCLISmoke": "pass"},
        }
        (files / "LINUX-BUILD-INFO.json").write_text(json.dumps(info, indent=2) + "\n", encoding="utf-8")
        verify_linux_candidate(files)
        shutil.copytree(files, output)
        print(f"Linux desktop {version} at {output}", flush=True)


def verify_linux_archive(directory, info):
    prefix = f"TS-Inspector-v{info['version']}-linux-x64"
    require(info["platform"] == "linux/amd64" and info["archive"] == f"{prefix}.tar.gz",
            "Unexpected Linux desktop target")
    package = directory / info["archive"]
    require(digest(package) == info["archiveSHA256"], "Linux desktop archive hash mismatch")
    with tarfile.open(package, "r:gz") as archive:
        require(all(not MEDIA_DEPENDENCY.match(Path(name).name) for name in archive.getnames()),
                "FFmpeg files in Linux desktop archive")
        for name, field in (("TS Inspector", "desktopSHA256"), ("ts-inspector", "cliSHA256")):
            member = archive.getmember(f"{prefix}/{name}")
            require(member.isfile() and member.mode == 0o755, f"Invalid executable entry: {name}")
            with archive.extractfile(member) as file:
                binary = file.read()
            require(binary.startswith(b"\x7fELF\x02\x01") and binary[18:20] == b"\x3e\x00",
                    f"Wrong executable format for Linux x64: {name}")
            require(digest(binary) == info[field], f"Linux executable hash mismatch: {name}")


def verify_linux_candidate(directory):
    info = json.loads((directory / "LINUX-BUILD-INFO.json").read_text(encoding="utf-8"))
    verify_linux_archive(directory, info)
    print(f"Verified Linux desktop {info['version']} from source {info['sourceCommit']}", flush=True)
    return info


def build_macos_candidate(output):
    require(platform.system() == "Darwin", "The macOS desktop package must be built on macOS")
    commit, _ = release_inputs(output)
    with TemporaryDirectory(prefix="ts-macos-release-", dir=ROOT.parent) as temp:
        stage = Path(temp)
        _, project, version = stage_source(stage, commit)
        desktop = project / "desktop"
        run("go", "test", "./...", cwd=project)
        run("wails", "build", "-nocolour", "-trimpath", "-platform", "darwin/universal", cwd=desktop,
            env=dict(ENV, MACOSX_DEPLOYMENT_TARGET=MACOS_MIN_VERSION,
                     CGO_LDFLAGS=f"-mmacosx-version-min={MACOS_MIN_VERSION}"))
        run("go", "test", "./...", cwd=desktop)

        prefix = f"TS-Inspector-v{version}-macOS-universal"
        contents = stage / prefix
        contents.mkdir()
        app = contents / "TS Inspector.app"
        shutil.move(desktop / "build" / "bin" / app.name, app)
        executable = app / "Contents" / "MacOS" / "TS Inspector"
        plist = app / "Contents" / "Info.plist"
        metadata = plistlib.loads(plist.read_bytes(), fmt=plistlib.FMT_XML)
        metadata["LSMinimumSystemVersion"] = MACOS_MIN_VERSION
        plist.write_bytes(plistlib.dumps(metadata))
        run("codesign", "--force", "--sign", "-", app)

        cli = contents / "ts-inspector"
        slices = []
        for arch in ("amd64", "arm64"):
            binary = stage / f"ts-inspector-{arch}"
            run("go", "build", "-trimpath", "-buildvcs=false", "-o", binary, "./cmd/ts-inspector", cwd=project,
                env=dict(ENV, CGO_ENABLED="0", GOOS="darwin", GOARCH=arch))
            slices.append(binary)
        run("lipo", "-create", "-output", cli, *slices)
        run("codesign", "--force", "--sign", "-", cli)

        for name in ("README.md", "README.zh-CN.md", "RELEASE.md", "LICENSE"):
            shutil.copyfile(project / name, contents / name)
        (contents / "THIRD-PARTY-NOTICES.txt").write_bytes(third_party_notices(desktop, executable, include_web=True))
        samples = contents / "samples"
        samples.mkdir()
        for name, data in sample_assets(project / "samples").items():
            (samples / name).write_bytes(data)

        files = stage / "artifacts"
        files.mkdir()
        package = files / f"{prefix}.zip"
        run("ditto", "-c", "-k", "--keepParent", contents, package)
        extracted = stage / "macos" / prefix
        run("ditto", "-x", "-k", package, extracted.parent)
        for binary in (extracted / executable.relative_to(contents), extracted / cli.name):
            run("lipo", binary, "-verify_arch", "x86_64", "arm64")
        run("codesign", "--verify", "--deep", "--strict", "--all-architectures", extracted / app.name)
        run("codesign", "--verify", "--strict", "--all-architectures", extracted / cli.name)
        smoke(extracted / cli.name, extracted / samples.name, version)

        info = {
            "version": version, "sourceCommit": commit, "platform": "darwin/universal",
            "minimumMacOS": MACOS_MIN_VERSION, "signing": "ad-hoc",
            "tools": {"go": GO, "wails": WAILS, "node": run("node", "--version", capture=True).strip()},
            "archive": package.name, "archiveSHA256": digest(package),
            "desktopSHA256": digest(executable), "cliSHA256": digest(cli),
            "checks": {"goTests": "pass", "desktopGoTests": "pass", "universalBinaries": "pass",
                       "codeSignVerification": "pass", "macosCLISmoke": "pass"},
        }
        (files / "MACOS-BUILD-INFO.json").write_text(json.dumps(info, indent=2) + "\n", encoding="utf-8")
        verify_macos_candidate(files)
        shutil.copytree(files, output)
        print(f"macOS desktop {version} at {output}", flush=True)


def verify_macos_archive(directory, info):
    prefix = f"TS-Inspector-v{info['version']}-macOS-universal"
    require(info["platform"] == "darwin/universal" and info["archive"] == f"{prefix}.zip",
            "Unexpected macOS desktop target")
    package = directory / info["archive"]
    require(digest(package) == info["archiveSHA256"], "macOS desktop archive hash mismatch")
    bundle = f"{prefix}/TS Inspector.app/Contents"
    with zipfile.ZipFile(package) as archive:
        require(archive.testzip() is None, "Corrupt macOS archive")
        require(all(not MEDIA_DEPENDENCY.match(Path(name).name) for name in archive.namelist()),
                "FFmpeg files in macOS desktop archive")
        metadata = plistlib.loads(archive.read(f"{bundle}/Info.plist"))
        require(metadata.get("CFBundleExecutable") == "TS Inspector" and
                metadata.get("CFBundleShortVersionString") == info["version"] and
                metadata.get("LSMinimumSystemVersion") == info["minimumMacOS"], "Invalid macOS bundle metadata")
        for name, field in ((f"{bundle}/MacOS/TS Inspector", "desktopSHA256"),
                            (f"{prefix}/ts-inspector", "cliSHA256")):
            entry = archive.getinfo(name)
            require(entry.external_attr >> 16 & 0o111, f"Invalid executable entry: {name}")
            binary = archive.read(entry)
            require(binary.startswith(b"\xca\xfe\xba\xbe"), f"Expected a universal Mach-O binary: {name}")
            require(digest(binary) == info[field], f"macOS executable hash mismatch: {name}")


def verify_macos_candidate(directory):
    info = json.loads((directory / "MACOS-BUILD-INFO.json").read_text(encoding="utf-8"))
    verify_macos_archive(directory, info)
    print(f"Verified macOS desktop {info['version']} from source {info['sourceCommit']}", flush=True)
    return info


def assemble_release(windows_directory, linux_directory, output, macos_directory=None):
    require(not output.exists(), f"Output directory already exists: {output}")
    info = verify_candidate(windows_directory)
    builds = [("linuxDesktop", linux_directory, verify_linux_candidate(linux_directory))]
    if macos_directory is not None:
        builds.append(("macosDesktop", macos_directory, verify_macos_candidate(macos_directory)))
    for key, _, desktop in builds:
        require((desktop["version"], desktop["sourceCommit"]) == (info["version"], info["sourceCommit"]),
                f"{key} source or version differs from the Windows candidate")
    with TemporaryDirectory(prefix="ts-release-assembly-", dir=output.parent) as temp:
        staged = Path(temp) / "release"
        shutil.copytree(windows_directory, staged)
        for key, directory, desktop in builds:
            archive = desktop["archive"]
            shutil.copyfile(directory / archive, staged / archive)
            info["artifacts"][archive] = desktop["archiveSHA256"]
            info[key] = desktop
        write_manifest(staged, info)
        verify_candidate(staged)
        staged.rename(output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="action", required=True)
    for action, function in (("build", build_candidate), ("verify", verify_candidate),
                             ("build-linux", build_linux_candidate), ("verify-linux", verify_linux_candidate),
                             ("build-macos", build_macos_candidate), ("verify-macos", verify_macos_candidate)):
        command = commands.add_parser(action)
        command.add_argument("directory", type=Path)
        command.set_defaults(function=function)
    assemble = commands.add_parser("assemble")
    assemble.add_argument("windows", type=Path)
    assemble.add_argument("linux", type=Path)
    assemble.add_argument("output", type=Path)
    assemble.add_argument("--macos", type=Path, help="include a verified macOS desktop candidate")
    args = parser.parse_args()
    if args.action == "assemble":
        assemble_release(args.windows.resolve(), args.linux.resolve(), args.output.resolve(),
                         args.macos.resolve() if args.macos is not None else None)
    else:
        args.function(args.directory.resolve())
