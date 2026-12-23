"""Read only the package and version from a local APK's compiled AndroidManifest.xml."""

from pathlib import Path
from struct import error as StructError
from struct import unpack_from
from zipfile import BadZipFile, ZipFile


def _pool_text(pool: bytes, index: int) -> str:
    # ResStringPool_header. UTF-8 strings have both a character count and a byte count.
    header_size = unpack_from("<H", pool, 2)[0]
    count, _, flags, start = unpack_from("<IIII", pool, 8)
    if index >= count:
        raise ValueError
    pos = start + unpack_from("<I", pool, header_size + index * 4)[0]
    if flags & 0x100:
        pos += 2 if pool[pos] & 0x80 else 1
        size = pool[pos]
        pos += 1
        if size & 0x80:
            size = ((size & 0x7F) << 8) | pool[pos]
            pos += 1
        return pool[pos : pos + size].decode("utf-8")
    size = unpack_from("<H", pool, pos)[0]
    pos += 2
    if size & 0x8000:
        size = ((size & 0x7FFF) << 16) | unpack_from("<H", pool, pos)[0]
        pos += 2
    return pool[pos : pos + size * 2].decode("utf-16-le")


def _manifest(data: bytes) -> tuple[str, int]:
    kind, pos, size = unpack_from("<HHI", data)
    if kind != 3 or size != len(data) or pos < 8:
        raise ValueError
    pool = b""
    while pos < size:
        kind, header, length = unpack_from("<HHI", data, pos)
        if header < 8 or length < header or pos + length > size:
            raise ValueError
        if kind == 1:  # RES_STRING_POOL_TYPE
            pool = data[pos : pos + length]
        elif kind == 0x102:  # RES_XML_START_ELEMENT_TYPE
            ext = pos + header
            name, start, stride, count = unpack_from("<IHHH", data, ext + 4)
            if _pool_text(pool, name) != "manifest" or stride < 20 or count > 256:
                raise ValueError
            package, versions = "", {}
            for i in range(count):
                off = ext + start + stride * i
                if off + 20 > pos + length:
                    raise ValueError
                ns, key, _, _, _, typ, val = unpack_from("<IIIHBBI", data, off)
                attr = _pool_text(pool, key)
                if ns == 0xFFFFFFFF and attr == "package" and typ == 3:
                    package = _pool_text(pool, val)
                if attr in ("versionCode", "versionCodeMajor") and typ in (16, 17):
                    versions[attr] = val
            if not package or "versionCode" not in versions:
                raise ValueError
            return package, (versions.get("versionCodeMajor", 0) << 32) | versions["versionCode"]
        pos += length
    raise ValueError


def apk_info(path: Path) -> tuple[str, int]:
    try:
        with ZipFile(path) as apk:
            info = apk.getinfo("AndroidManifest.xml")
            if info.file_size > 8 * 1024 * 1024:
                raise ValueError
            return _manifest(apk.read(info))
    except (OSError, KeyError, IndexError, BadZipFile, RuntimeError, StructError, ValueError) as exc:
        raise ValueError("Некоректний AndroidManifest.xml") from exc
