# Copyright 2026 anhao <im@alone88.cn>
# SPDX-License-Identifier: Apache-2.0

"""Pure-Python OpenHarmony / HarmonyOS PC ELF64 self-signing tool.

Writes a 4 KiB ``.codesign`` section carrying an fs-verity Merkle tree root
and self-sign descriptor (FLAG_SELF_SIGN = 0x10) compatible with HarmonyOS PC
HiShell and OpenHarmony ``binary-sign-tool sign -selfSign 1``.

Algorithm adapted from SwimmingTiger/ohos-bst-light (SPDX-License-Identifier: 0BSD).
Uses only the Python standard library so ``ohos-arm64`` release archives can be
built and verified on any host OS/architecture without bundled binaries.
"""
import hashlib
import os
import struct
import sys

DESC_SIZE = 256
PAGE_SIZE = 4096
FLAG_SELF_SIGN = 0x10
FS_VERITY_DESCRIPTOR_TYPE = 1
HASH_OUT = 32

# ELF64 header offsets
E_SHOFF = 0x28
E_SHENTSIZE = 0x3A
E_SHNUM = 0x3C
E_SHSTRNDX = 0x3E

CODESIGN_NAME = b".codesign\x00"


def _sha256(data: bytes) -> bytes:
    return hashlib.sha256(data).digest()


def _read_u16(buf: bytes, off: int) -> int:
    return struct.unpack_from("<H", buf, off)[0]


def _read_u32(buf: bytes, off: int) -> int:
    return struct.unpack_from("<I", buf, off)[0]


def _read_u64(buf: bytes, off: int) -> int:
    return struct.unpack_from("<Q", buf, off)[0]


def _write_u16(buf: bytearray, off: int, val: int) -> None:
    struct.pack_into("<H", buf, off, val)


def _write_u32(buf: bytearray, off: int, val: int) -> None:
    struct.pack_into("<I", buf, off, val)


def _write_u64(buf: bytearray, off: int, val: int) -> None:
    struct.pack_into("<Q", buf, off, val)


def _align_up(val: int, align: int) -> int:
    return (val + align - 1) // align * align


def parse_elf_header(elf: bytes) -> tuple[int, int, int]:
    """Validate and return (e_shoff, e_shnum, e_shstrndx) for a 64-bit little-endian ELF."""
    if len(elf) < 64 or elf[:4] != b"\x7fELF" or elf[4] != 2 or elf[5] != 1:
        raise ValueError("expected little-endian ELF64 binary")
    e_shoff = _read_u64(elf, E_SHOFF)
    e_shentsize = _read_u16(elf, E_SHENTSIZE)
    e_shnum = _read_u16(elf, E_SHNUM)
    e_shstrndx = _read_u16(elf, E_SHSTRNDX)
    if e_shentsize != 64 or e_shoff == 0 or e_shnum == 0 or e_shstrndx >= e_shnum:
        raise ValueError("ELF has no usable section header table")
    if e_shoff > len(elf) or e_shnum > (len(elf) - e_shoff) // 64:
        raise ValueError("section header table out of bounds")
    return e_shoff, e_shnum, e_shstrndx


def find_section_by_name(
    elf: bytes, e_shoff: int, e_shnum: int, e_shstrndx: int, name: bytes
) -> int:
    """Return file offset of matching SHT entry, or -1 if absent."""
    name_len = len(name)
    shstr_e = e_shoff + e_shstrndx * 64
    shstr_off = _read_u64(elf, shstr_e + 24)
    shstr_sz = _read_u64(elf, shstr_e + 32)
    if shstr_off + shstr_sz > len(elf):
        return -1
    for i in range(e_shnum):
        entry = e_shoff + i * 64
        name_off = _read_u32(elf, entry)
        if name_off + name_len <= shstr_sz:
            if elf[shstr_off + name_off : shstr_off + name_off + name_len] == name:
                return entry
    return -1


def has_codesign_section(elf: bytes) -> bool:
    """Return True if elf contains a .codesign section."""
    try:
        e_shoff, e_shnum, e_shstrndx = parse_elf_header(elf)
    except ValueError:
        return False
    return find_section_by_name(elf, e_shoff, e_shnum, e_shstrndx, CODESIGN_NAME) >= 0


def strip_codesign(buf: bytearray) -> tuple[bool, bytearray]:
    """Remove an existing .codesign section and rebuild shstrtab/SHT."""
    elf = bytes(buf)
    e_shoff, e_shnum, e_shstrndx = parse_elf_header(elf)
    cs_entry_off = find_section_by_name(elf, e_shoff, e_shnum, e_shstrndx, CODESIGN_NAME)
    if cs_entry_off < 0:
        return False, bytearray(elf)
    cs_idx = (cs_entry_off - e_shoff) // 64

    shstr_e = e_shoff + e_shstrndx * 64
    shstr_off = _read_u64(elf, shstr_e + 24)
    shstr_sz = _read_u64(elf, shstr_e + 32)
    if shstr_off + shstr_sz > len(elf):
        raise ValueError("shstrtab out of bounds")

    cs_name_off = _read_u32(elf, cs_entry_off)
    cs_name_len = len(CODESIGN_NAME)
    new_shstr = bytearray(elf[shstr_off : shstr_off + shstr_sz])
    if cs_name_off + cs_name_len <= shstr_sz:
        del new_shstr[cs_name_off : cs_name_off + cs_name_len]
    new_shstr_sz = len(new_shstr)

    new_shnum = e_shnum - 1
    new_sht = bytearray()
    for i in range(e_shnum):
        if i == cs_idx:
            continue
        entry = e_shoff + i * 64
        new_sht += elf[entry : entry + 64]

    cs_sec_off = _read_u64(elf, cs_entry_off + 24)
    keep_len = min(cs_sec_off, len(elf))
    new_shstr_off = keep_len
    new_sht_off = _align_up(new_shstr_off + new_shstr_sz, 8)
    new_total = new_sht_off + new_shnum * 64

    out = bytearray(new_total)
    out[0:keep_len] = elf[0:keep_len]
    out[new_shstr_off : new_shstr_off + new_shstr_sz] = new_shstr
    out[new_sht_off : new_sht_off + new_shnum * 64] = new_sht

    new_shstrndx = e_shstrndx - 1 if cs_idx < e_shstrndx else e_shstrndx
    shstr_entry_off = new_shstrndx * 64
    _write_u64(out, new_sht_off + shstr_entry_off + 24, new_shstr_off)
    _write_u64(out, new_sht_off + shstr_entry_off + 32, new_shstr_sz)

    for i in range(new_shnum):
        entry = new_sht_off + i * 64
        noff = _read_u32(out, entry)
        if noff > cs_name_off:
            _write_u32(out, entry, noff - cs_name_len)

    _write_u64(out, E_SHOFF, new_sht_off)
    _write_u16(out, E_SHNUM, new_shnum)
    if cs_idx < e_shstrndx:
        _write_u16(out, E_SHSTRNDX, new_shstrndx)
    return True, out


def inject_codesign_section(elf: bytes) -> tuple[bytes, int]:
    """Append a 4 KiB page-aligned .codesign SHT_PROGBITS section."""
    e_shoff, e_shnum, e_shstrndx = parse_elf_header(elf)
    shstr_e = e_shoff + e_shstrndx * 64
    shstr_off = _read_u64(elf, shstr_e + 24)
    shstr_sz = _read_u64(elf, shstr_e + 32)
    if shstr_off + shstr_sz > len(elf):
        raise ValueError("shstrtab out of bounds")

    cur_end = e_shoff + e_shnum * 64
    for i in range(e_shnum):
        entry = e_shoff + i * 64
        sh_type = _read_u32(elf, entry + 4)
        off = _read_u64(elf, entry + 24)
        sz = 0 if sh_type == 8 else _read_u64(elf, entry + 32)
        if off + sz > cur_end:
            cur_end = off + sz
    cs_off = _align_up(cur_end, PAGE_SIZE)

    new_shstr = bytearray(elf[shstr_off : shstr_off + shstr_sz])
    new_shstr += CODESIGN_NAME
    new_shstr_sz = len(new_shstr)
    cs_shname = shstr_sz

    new_shstr_off = cs_off + PAGE_SIZE
    new_sht_off = _align_up(new_shstr_off + new_shstr_sz, 8)
    new_shnum = e_shnum + 1
    new_total = new_sht_off + new_shnum * 64

    buf = bytearray(new_total)
    copy_len = min(len(elf), new_total, cs_off)
    buf[0:copy_len] = elf[0:copy_len]

    buf[new_shstr_off : new_shstr_off + new_shstr_sz] = new_shstr
    buf[new_sht_off : new_sht_off + e_shnum * 64] = elf[e_shoff : e_shoff + e_shnum * 64]

    cs_e = new_sht_off + e_shnum * 64
    _write_u32(buf, cs_e + 0, cs_shname)
    _write_u32(buf, cs_e + 4, 1)  # SHT_PROGBITS
    _write_u64(buf, cs_e + 24, cs_off)
    _write_u64(buf, cs_e + 32, PAGE_SIZE)
    _write_u64(buf, cs_e + 48, PAGE_SIZE)

    shstr_e_new = new_sht_off + e_shstrndx * 64
    _write_u64(buf, shstr_e_new + 24, new_shstr_off)
    _write_u64(buf, shstr_e_new + 32, new_shstr_sz)

    _write_u64(buf, E_SHOFF, new_sht_off)
    _write_u16(buf, E_SHNUM, new_shnum)
    return bytes(buf), cs_off


def merkle_root_hash(data: bytes, cs_off: int, cs_len: int) -> bytes:
    """Compute the 4 KiB fs-verity SHA-256 Merkle root, zeroing .codesign pages."""
    if len(data) == 0:
        return _sha256(bytes(PAGE_SIZE))

    npages = (len(data) + PAGE_SIZE - 1) // PAGE_SIZE
    cs_page_begin = cs_off // PAGE_SIZE
    cs_page_end = (cs_off + cs_len + PAGE_SIZE - 1) // PAGE_SIZE

    hashes = bytearray()
    for i in range(npages):
        if cs_len > 0 and cs_page_begin <= i < cs_page_end:
            hashes += bytes(HASH_OUT)
            continue
        page = data[i * PAGE_SIZE : (i + 1) * PAGE_SIZE]
        if len(page) < PAGE_SIZE:
            page = page + bytes(PAGE_SIZE - len(page))
        hashes += _sha256(page)

    if npages == 1:
        return bytes(hashes[:HASH_OUT])

    cur = bytes(hashes)
    while True:
        if len(cur) <= PAGE_SIZE:
            page = cur + bytes(PAGE_SIZE - len(cur))
            return _sha256(page)
        nxt = bytearray()
        for i in range(0, len(cur), PAGE_SIZE):
            page = cur[i : i + PAGE_SIZE]
            if len(page) < PAGE_SIZE:
                page = page + bytes(PAGE_SIZE - len(page))
            nxt += _sha256(page)
        cur = bytes(nxt)


def build_descriptor(sign_size: int, file_size: int, root: bytes, flags: int) -> bytes:
    """Build the 256-byte OpenHarmony fs-verity descriptor."""
    desc = bytearray(DESC_SIZE)
    desc[0] = 1  # version
    desc[1] = 1  # hashAlgorithm = SHA-256
    desc[2] = 12  # log2BlockSize = 4096
    desc[3] = 0  # saltSize
    desc[4:8] = sign_size.to_bytes(4, "little")
    desc[8:16] = file_size.to_bytes(8, "little")
    desc[16 : 16 + HASH_OUT] = root
    desc[112:116] = flags.to_bytes(4, "little")
    desc[255] = 3  # csVersion
    return bytes(desc)


def sign_elf(elf: bytes, force: bool = False) -> bytes:
    """Self-sign an ELF64 binary and return the signed bytes."""
    parse_elf_header(elf)
    buf = bytearray(elf)
    if has_codesign_section(buf):
        if not force:
            raise ValueError("ELF already has a .codesign section; strip first or pass force=True")
        _, buf = strip_codesign(buf)

    tmp, cs_off = inject_codesign_section(bytes(buf))
    file_size = len(tmp)
    root = merkle_root_hash(tmp, cs_off, PAGE_SIZE)

    desc_for_digest = build_descriptor(0, file_size, root, FLAG_SELF_SIGN)
    signature = _sha256(desc_for_digest)
    desc_on_disk = build_descriptor(HASH_OUT, file_size, root, FLAG_SELF_SIGN)

    payload = bytearray()
    payload += FS_VERITY_DESCRIPTOR_TYPE.to_bytes(4, "little")
    payload += (DESC_SIZE + HASH_OUT).to_bytes(4, "little")
    payload += desc_on_disk
    payload += signature

    out = bytearray(tmp)
    out[cs_off : cs_off + len(payload)] = payload
    return bytes(out)


def verify_selfsign(elf: bytes) -> None:
    """Verify that elf contains a valid self-signed .codesign section."""
    e_shoff, e_shnum, e_shstrndx = parse_elf_header(elf)
    cs_entry = find_section_by_name(elf, e_shoff, e_shnum, e_shstrndx, CODESIGN_NAME)
    if cs_entry < 0:
        raise ValueError("missing .codesign section")
    cs_off = _read_u64(elf, cs_entry + 24)
    cs_sz = _read_u64(elf, cs_entry + 32)
    if cs_sz < 8 + DESC_SIZE + HASH_OUT or cs_off + cs_sz > len(elf):
        raise ValueError("invalid .codesign section bounds")

    payload = elf[cs_off : cs_off + 8 + DESC_SIZE + HASH_OUT]
    desc_type = _read_u32(payload, 0)
    desc_len = _read_u32(payload, 4)
    if desc_type != FS_VERITY_DESCRIPTOR_TYPE or desc_len != DESC_SIZE + HASH_OUT:
        raise ValueError("unexpected ElfSignInfo header in .codesign")

    desc_on_disk = payload[8 : 8 + DESC_SIZE]
    stored_sig = payload[8 + DESC_SIZE : 8 + DESC_SIZE + HASH_OUT]
    flags = _read_u32(desc_on_disk, 112)
    if flags != FLAG_SELF_SIGN:
        raise ValueError(f"expected FLAG_SELF_SIGN ({FLAG_SELF_SIGN:#x}), got {flags:#x}")

    root = merkle_root_hash(elf, cs_off, cs_sz)
    expected_desc = build_descriptor(HASH_OUT, len(elf), root, FLAG_SELF_SIGN)
    expected_sig = _sha256(build_descriptor(0, len(elf), root, FLAG_SELF_SIGN))
    if desc_on_disk != expected_desc or stored_sig != expected_sig:
        raise ValueError("self-sign fs-verity descriptor or digest mismatch")


def is_selfsigned(elf: bytes) -> bool:
    """Return True when elf already carries a valid self-sign .codesign section."""
    try:
        verify_selfsign(elf)
    except ValueError:
        return False
    return True


def sign_or_reuse(elf: bytes) -> bytes:
    """Return a self-signed ELF, reusing an existing valid self-sign if present.

    Some Go toolchains (e.g. the HarmonyOS-patched Go linker) already add a
    self-sign .codesign section at link time; keep that signature untouched.
    Any other existing .codesign section is stripped and replaced.
    """
    if is_selfsigned(elf):
        return elf
    return sign_elf(elf, force=True)


def main() -> int:
    force = False
    verify_only = False
    positional: list[str] = []
    for arg in sys.argv[1:]:
        if arg in ("--force", "-f"):
            force = True
        elif arg == "--verify":
            verify_only = True
        else:
            positional.append(arg)
    if len(positional) < 1 or len(positional) > 2:
        sys.stderr.write(
            f"usage: {sys.argv[0]} <input_elf> [output_elf] [--force] [--verify]\n"
        )
        return 1

    in_path = positional[0]
    out_path = positional[1] if len(positional) == 2 else in_path
    try:
        with open(in_path, "rb") as f:
            raw = f.read()
        if verify_only:
            verify_selfsign(raw)
            print(f"self-sign verified: {in_path}")
            return 0
        signed = sign_elf(raw, force=force)
        verify_selfsign(signed)
        tmp_path = f"{out_path}.ohos-signing.{os.getpid()}.tmp"
        with open(tmp_path, "wb") as f:
            f.write(signed)
        try:
            mode = os.stat(in_path).st_mode & 0o7777
            os.chmod(tmp_path, mode)
        except OSError:
            pass
        os.replace(tmp_path, out_path)
        print(f"self-sign ok: {out_path} ({len(signed)} bytes)")
        return 0
    except (ValueError, OSError) as exc:
        sys.stderr.write(f"error: {exc}\n")
        return 2


if __name__ == "__main__":
    sys.exit(main())
