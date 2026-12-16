#!/usr/bin/env python3
"""Lower the minimum macOS version stamped into a thin arm64/x86_64 dylib.

Go's c-shared linker on recent Xcode runners can stamp the dylib with the SDK
version (for example macOS 26.0). dyld on older runners then refuses to load
it. `vtool` is not always on PATH in CI, so patch the Mach-O load command
directly; the caller re-signs afterwards.
"""
import struct
import sys

LC_VERSION_MIN_MACOSX = 0x24
LC_BUILD_VERSION = 0x32
MIN_OS = 11 << 16  # 11.0


def main(path: str) -> int:
    with open(path, "rb") as f:
        data = bytearray(f.read())

    magic = struct.unpack_from("<I", data, 0)[0]
    if magic != 0xFEEDFACF:
        print(f"not a thin 64-bit Mach-O: magic=0x{magic:08x}", file=sys.stderr)
        return 1

    ncmds = struct.unpack_from("<I", data, 16)[0]
    offset = 32
    patched = []
    for _ in range(ncmds):
        cmd, cmdsize = struct.unpack_from("<II", data, offset)
        if cmd == LC_BUILD_VERSION:
            # platform, minos, sdk, ntools
            struct.pack_into("<I", data, offset + 12, MIN_OS)
            patched.append("LC_BUILD_VERSION")
        elif cmd == LC_VERSION_MIN_MACOSX:
            # version, sdk
            struct.pack_into("<I", data, offset + 8, MIN_OS)
            patched.append("LC_VERSION_MIN_MACOSX")
        offset += cmdsize

    if not patched:
        print("no macOS version load command found", file=sys.stderr)
        return 1

    with open(path, "wb") as f:
        f.write(data)
    print(f"patched {path}: {', '.join(patched)} minos=11.0")
    return 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        print(f"usage: {sys.argv[0]} <dylib>", file=sys.stderr)
        sys.exit(2)
    sys.exit(main(sys.argv[1]))
