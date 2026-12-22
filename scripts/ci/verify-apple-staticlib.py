#!/usr/bin/env python3
"""校验 Apple 二进制产物的目标平台 / 架构 / 最低版本。

为什么需要它：Go 用 cgo 交叉编译时，只要少传 `-target`，clang 就会按宿主 macOS 目标链接，
产出一个"名字叫 ios、实际是 macOS 平台"的库（LC_BUILD_VERSION.platform=1）。
这种产物在 Xcode 里链接会报 `building for iOS, but linking in ... built for macOS`，
而且从文件名 / build-info.json 完全看不出来。所以必须直接读 Mach-O 头。

用法：
  python3 scripts/ci/verify-apple-staticlib.py build/ios-static/ios-device/libaim_sdk.a \
      --expect-platform ios --expect-arch arm64 --min-ios 16.0
  python3 scripts/ci/verify-apple-staticlib.py build/AIMCore.xcframework --expect-platform xcframework
  python3 scripts/ci/verify-apple-staticlib.py some/libaim_sdk.dylib      # 裸 dylib 诊断

退出码：0 通过；2 文件缺失 / 不是 Mach-O；3 平台不符；4 架构不符；5 最低版本过低。
"""

import argparse
import json
import os
import plistlib
import struct
import sys

FAT_MAGIC = 0xCAFEBABE
FAT_MAGIC_64 = 0xCAFEBABF
MH_MAGIC = 0xFEEDFACE
MH_MAGIC_64 = 0xFEEDFACF
LC_BUILD_VERSION = 0x32
LC_VERSION_MIN_MACOSX = 0x24
LC_VERSION_MIN_IPHONEOS = 0x25

PLATFORM_NAMES = {
    1: "macOS",
    2: "iOS",
    3: "tvOS",
    4: "watchOS",
    5: "bridgeOS",
    6: "macCatalyst",
    7: "iOS Simulator",
    8: "tvOS Simulator",
    9: "watchOS Simulator",
    10: "DriverKit",
    11: "visionOS",
    12: "visionOS Simulator",
}

CPU_NAMES = {
    0x0000000C: "arm",
    0x0100000C: "arm64",
    0x01000007: "x86_64",
    0x00000007: "i386",
}

EXPECT_PLATFORM_ARG = {
    "ios": 2,
    "ios-simulator": 7,
    "macos": 1,
}


def arch_name(cputype):
    return CPU_NAMES.get(cputype & 0xFFFFFFFF, "cpu_0x%x" % (cputype & 0xFFFFFFFF))


def decode_version(value):
    return "%d.%d.%d" % ((value >> 16) & 0xFFFF, (value >> 8) & 0xFF, value & 0xFF)


def version_tuple(text):
    parts = [int(p) for p in text.split(".")[:2]] + [0]
    return (parts[0], parts[1])


def parse_macho(data):
    """返回 (platform, minos, cputype, filetype)；不是 Mach-O 时返回 None。"""
    if len(data) < 32:
        return None
    le_magic = struct.unpack_from("<I", data, 0)[0]
    if le_magic not in (MH_MAGIC, MH_MAGIC_64):
        return None
    is64 = le_magic == MH_MAGIC_64
    cputype = struct.unpack_from("<i", data, 4)[0]
    filetype = struct.unpack_from("<I", data, 12)[0]
    ncmds = struct.unpack_from("<I", data, 16)[0]
    offset = 32 if is64 else 28
    platform = None
    minos = None
    for _ in range(ncmds):
        if offset + 8 > len(data):
            break
        cmd, cmdsize = struct.unpack_from("<II", data, offset)
        if cmdsize < 8:
            break
        if cmd == LC_BUILD_VERSION and offset + 16 <= len(data):
            platform = struct.unpack_from("<I", data, offset + 8)[0]
            minos = decode_version(struct.unpack_from("<I", data, offset + 12)[0])
        elif cmd == LC_VERSION_MIN_IPHONEOS and offset + 16 <= len(data):
            platform = platform or 2
            minos = minos or decode_version(struct.unpack_from("<I", data, offset + 8)[0])
        elif cmd == LC_VERSION_MIN_MACOSX and offset + 16 <= len(data):
            platform = platform or 1
            minos = minos or decode_version(struct.unpack_from("<I", data, offset + 8)[0])
        offset += cmdsize
    return platform, minos, cputype, filetype


def iter_ar_members(blob):
    """遍历 ar 归档成员，兼容 GNU 与 BSD 两种长文件名编码。

    BSD ar（macOS `ar`/`libtool` 的默认格式）把长文件名放在成员数据开头，
    头部只写 `#1/<len>`；GNU ar 则把长文件名放进 `//` 字符串表并用 `/<offset>` 引用。
    只按 `!<arch>` 头部名字判断会把 BSD 成员误当成"不是 Mach-O"。
    """
    if not blob.startswith(b"!<arch>\n"):
        return
    pos = 8
    longnames = b""
    while pos + 60 <= len(blob):
        header = blob[pos:pos + 60]
        raw_name = header[0:16].decode("ascii", "replace").rstrip()
        size_field = header[48:58].decode("ascii", "replace").strip()
        if not size_field.isdigit():
            return
        size = int(size_field)
        start = pos + 60
        end = start + size
        if end > len(blob):
            return
        data = blob[start:end]
        pos = end + (size % 2)

        if raw_name == "//":            # GNU 长名表
            longnames = data
            continue
        if raw_name in ("/", "/SYM64/"):  # 符号表
            continue
        if raw_name.startswith("#1/"):   # BSD 扩展名：名字在数据开头
            try:
                name_len = int(raw_name[3:])
            except ValueError:
                name_len = 0
            name = data[:name_len].decode("utf-8", "replace").strip("\x00").strip()
            data = data[name_len:]
        elif raw_name.startswith("/") and raw_name[1:].isdigit() and longnames:
            offset = int(raw_name[1:])
            stop = longnames.find(b"\n", offset)
            name = longnames[offset:stop if stop >= 0 else len(longnames)].decode("utf-8", "replace").strip()
        else:
            name = raw_name.rstrip("/")
        yield name, data


MACHO_MAGICS = (b"\xcf\xfa\xed\xfe", b"\xce\xfa\xed\xfe")


def parse_macho_anywhere(data):
    """解析成员里的 Mach-O；容忍成员数据前带文件名等前缀。"""
    parsed = parse_macho(data)
    if parsed:
        return parsed
    limit = min(len(data), 512) - 4
    for offset in range(0, max(limit, 0) + 1):
        if data[offset:offset + 4] in MACHO_MAGICS:
            return parse_macho(data[offset:])
    return None


def split_slices(blob):
    """把文件拆成 [(arch_label, bytes)]：fat 多切片，thin 单切片。"""
    if len(blob) < 8:
        return []
    magic = struct.unpack_from(">I", blob, 0)[0]
    if magic in (FAT_MAGIC, FAT_MAGIC_64):
        count = struct.unpack_from(">I", blob, 4)[0]
        slices = []
        entry_size = 32 if magic == FAT_MAGIC_64 else 20
        base = 8
        for i in range(count):
            off = base + i * entry_size
            if off + entry_size > len(blob):
                break
            if magic == FAT_MAGIC_64:
                cputype, _sub, offset, size = struct.unpack_from(">iiQQ", blob, off)
            else:
                cputype, _sub, offset, size = struct.unpack_from(">iiII", blob, off)
            slices.append((arch_name(cputype), blob[offset:offset + size]))
        return slices
    return [("thin", blob)]


def inspect_slice(blob):
    """统计一个切片里所有 Mach-O 成员的平台 / 最低版本。"""
    stats = {"platforms": {}, "minos": {}, "cputype": {}, "macho_members": 0}
    candidates = []
    if blob.startswith(b"!<arch>\n"):
        candidates = list(iter_ar_members(blob))
    else:
        candidates = [("file", blob)]
    for _name, member in candidates:
        parsed = parse_macho_anywhere(member)
        if not parsed:
            continue
        platform, minos, cputype, _filetype = parsed
        stats["macho_members"] += 1
        label = PLATFORM_NAMES.get(platform, "unknown(%s)" % platform)
        stats["platforms"][label] = stats["platforms"].get(label, 0) + 1
        stats["cputype"][arch_name(cputype)] = stats["cputype"].get(arch_name(cputype), 0) + 1
        if minos:
            key = minos
            stats["minos"][key] = stats["minos"].get(key, 0) + 1
    return stats


def summarize(path):
    with open(path, "rb") as handle:
        blob = handle.read()
    result = {"path": os.path.abspath(path), "size": len(blob), "slices": []}
    for label, slice_blob in split_slices(blob):
        stats = inspect_slice(slice_blob)
        stats["slice"] = label
        result["slices"].append(stats)
    return result


def check_summary(summary, expect_platform, expect_arch, min_ios):
    problems = []
    macho_members = sum(s["macho_members"] for s in summary["slices"])
    if macho_members == 0:
        problems.append("没有找到任何 Mach-O 符号表成员")
        return problems, 2

    platforms = set()
    archs = set()
    lowest = None
    for s in summary["slices"]:
        platforms.update(s["platforms"].keys())
        archs.update(s["cputype"].keys())
        for ver in s["minos"]:
            major_minor = version_tuple(ver)
            if lowest is None or major_minor < lowest:
                lowest = major_minor

    expected_name = None
    if expect_platform in EXPECT_PLATFORM_ARG:
        expected_name = PLATFORM_NAMES[EXPECT_PLATFORM_ARG[expect_platform]]
        if platforms != {expected_name}:
            problems.append("平台不符：期望 %s，实际 %s" % (expected_name, sorted(platforms)))

    if expect_arch:
        wanted = {a.strip() for a in expect_arch.split(",") if a.strip()}
        missing = wanted - archs
        if missing:
            problems.append("架构缺失：期望包含 %s，实际 %s" % (sorted(wanted), sorted(archs)))

    if min_ios and expect_platform in ("ios", "ios-simulator"):
        if lowest is not None and lowest < version_tuple(min_ios):
            problems.append("最低系统版本过低：%d.%d < %s" % (lowest[0], lowest[1], min_ios))

    status = 0 if not problems else (4 if any("架构" in p for p in problems) else (5 if any("版本" in p for p in problems) else 3))
    return problems, status


def print_summary(summary):
    for s in summary["slices"]:
        print("  slice=%-6s macho_members=%-5d platforms=%s archs=%s minos=%s" % (
            s["slice"], s["macho_members"],
            s["platforms"] or "-", s["cputype"] or "-", s["minos"] or "-"))


def check_xcframework(path, min_ios=None):
    info_path = os.path.join(path, "Info.plist")
    if not os.path.isfile(info_path):
        print("FAIL: %s 缺少 Info.plist" % path)
        return 2
    with open(info_path, "rb") as handle:
        info = plistlib.load(handle)
    libs = info.get("AvailableLibraries", [])
    if not libs:
        print("FAIL: Info.plist 里没有 AvailableLibraries")
        return 2
    status = 0
    for lib in libs:
        rel = lib.get("LibraryPath", "")
        lib_path = os.path.join(path, lib.get("LibraryIdentifier", ""), rel)
        print("[%s] %s" % (lib.get("SupportedPlatform", "?"), lib.get("LibraryIdentifier", "")))
        if not os.path.isfile(lib_path):
            print("  FAIL: 缺少二进制 %s" % lib_path)
            status = status or 2
            continue
        summary = summarize(lib_path)
        print_summary(summary)
        for s in summary["slices"]:
            for platform in s["platforms"]:
                if platform in ("macOS", "macCatalyst"):
                    print("  FAIL: 该切片是 %s 目标，iOS 无法链接" % platform)
                    status = status or 3
        if min_ios:
            for s in summary["slices"]:
                for ver in s["minos"]:
                    if version_tuple(ver) < version_tuple(min_ios):
                        print("  FAIL: minos %s < %s" % (ver, min_ios))
                        status = status or 5
    return status


def main():
    parser = argparse.ArgumentParser(description="校验 Apple 二进制产物的平台/架构/最低版本")
    parser.add_argument("path")
    parser.add_argument("--expect-platform", choices=sorted(EXPECT_PLATFORM_ARG.keys()), default=None)
    parser.add_argument("--expect-arch", default=None, help="逗号分隔，例如 arm64 或 arm64,x86_64")
    parser.add_argument("--min-ios", default=None)
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args()

    target = args.path
    if not os.path.exists(target):
        print("FAIL: 文件不存在 %s" % target)
        return 2

    if os.path.isdir(target) and target.endswith(".xcframework"):
        status = check_xcframework(target, args.min_ios)
        print("RESULT: %s" % ("ok" if status == 0 else "failed"))
        return status

    summary = summarize(target)
    if args.json:
        print(json.dumps(summary, ensure_ascii=False, indent=2))
    else:
        print("file: %s (%d bytes)" % (summary["path"], summary["size"]))
        print_summary(summary)
    problems, status = check_summary(summary, args.expect_platform, args.expect_arch, args.min_ios)
    if args.json:
        for problem in problems:
            print("FAIL: %s" % problem, file=sys.stderr)
        print("RESULT: %s" % ("ok" if status == 0 else "failed"), file=sys.stderr)
        return status
    for problem in problems:
        print("FAIL: %s" % problem)
    print("RESULT: %s" % ("ok" if status == 0 else "failed"))
    return status


if __name__ == "__main__":
    sys.exit(main())
